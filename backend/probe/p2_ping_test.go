package probe

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestP2DeadRequiresThreeConsecutiveTimeoutsAndTCPFallbackIsDegraded(t *testing.T) {
	orch := NewOrchestrator(DefaultSettings())

	// 1. URLTest timeout with TCPFallbackOK=true => NOT falsely alive/working, NOT auto-disabled
	degraded := orch.RecordQuickResult(QuickResult{
		LocationID:    "tcp-ok-urltest-fail",
		Name:          "Whitelist-3",
		Protocol:      "vless",
		Target:        "198.51.100.28",
		Method:        LayerProtocol,
		MethodLabel:   "URLTest via VLESS",
		EndpointLabel: "cloudflare",
		OutboundUsed:  "ut-3",
		TUNActive:     true,
		TCPFallbackOK: true,
		LatencyMs:     -1,
		Status:        QuickStatusTimeout,
		ErrorCode:     "timeout",
		CacheSource:   CacheSourceLive,
		Timestamp:     time.Now(),
	})
	if degraded.LocationAlive || degraded.ProtocolWorking || degraded.QuickStatus != QuickStatusTimeout || degraded.AutoDisabled {
		t.Fatalf("TCP OK + URLTest timeout must NOT be marked alive/working or auto-disabled, got %+v", degraded)
	}
	if !strings.Contains(degraded.ProtocolDetail, "TCP") {
		t.Fatalf("expected TCP diagnostic detail, got %q", degraded.ProtocolDetail)
	}

	// 2. Real unreachable host: fail #1 and #2 => NOT AutoDisabled; fail #3 => AutoDisabled
	failQR := QuickResult{
		LocationID:    "dead-node",
		Name:          "Dead Node",
		Protocol:      "vless",
		Target:        "192.0.2.1",
		Method:        LayerProtocol,
		MethodLabel:   "URLTest via VLESS",
		EndpointLabel: "cloudflare",
		OutboundUsed:  "ut-0",
		LatencyMs:     -1,
		Status:        QuickStatusTimeout,
		ErrorCode:     "timeout",
		CacheSource:   CacheSourceLive,
		Timestamp:     time.Now(),
	}
	r1 := orch.RecordQuickResult(failQR)
	r2 := orch.RecordQuickResult(failQR)
	r3 := orch.RecordQuickResult(failQR)
	if r1.AutoDisabled || r1.ConsecutiveFails != 1 {
		t.Fatalf("1st timeout must not auto-disable: %+v", r1)
	}
	if r2.AutoDisabled || r2.ConsecutiveFails != 2 {
		t.Fatalf("2nd timeout must not auto-disable: %+v", r2)
	}
	if !r3.AutoDisabled || r3.ConsecutiveFails != 3 {
		t.Fatalf("3rd consecutive timeout must auto-disable: %+v", r3)
	}

	// 3. Recovery resets consecutive fails and flags slow nodes (>= 1000ms)
	slowOK := orch.RecordQuickResult(QuickResult{
		LocationID:    "dead-node",
		Name:          "Japan Slow",
		Protocol:      "vless",
		Target:        "198.51.100.41",
		Method:        LayerProtocol,
		MethodLabel:   "URLTest via VLESS",
		EndpointLabel: "gstatic",
		OutboundUsed:  "ut-0",
		LatencyMs:     1695,
		JitterMs:      12,
		RawProbes:     []int{1680, 1695, 1710},
		Status:        QuickStatusOK,
		CacheSource:   CacheSourceLive,
		Timestamp:     time.Now(),
	})
	if slowOK.AutoDisabled || slowOK.ConsecutiveFails != 0 || !slowOK.Slow || slowOK.EndpointLabel != "gstatic" {
		t.Fatalf("expected recovery + Slow=true + gstatic label, got %+v", slowOK)
	}
}

func TestP2QuickPingerRetriesTransientTimeoutAndDirectTCPReachable(t *testing.T) {
	qp := NewQuickPinger(8, 300*time.Millisecond, 15*time.Second)
	var attempts atomic.Int32
	qp.SetDialFunc(func(ctx context.Context, _ string) (int, error) {
		n := attempts.Add(1)
		if n == 1 {
			return -1, context.DeadlineExceeded
		}
		return 64, nil
	})

	var got QuickResult
	for r := range qp.PingAll(context.Background(), []TargetSpec{
		{LocationID: "flaky-1", Name: "Flaky", Address: "198.51.100.10", Port: 443},
	}, true) {
		got = r
	}
	if got.Status != QuickStatusOK || got.LatencyMs != 64 || len(got.RawProbes) != 2 {
		t.Fatalf("expected retry recovery with median of 2 ok probes (64ms), got %+v", got)
	}

	// Verify exported MedianInt / StdevInt / LogDebug / CheckDirectTCPReachable
	if MedianInt([]int{90, 50, 70}) != 70 {
		t.Fatalf("MedianInt failed")
	}
	if StdevInt([]int{50, 50, 50}) != 0 {
		t.Fatalf("StdevInt failed")
	}
	LogDebug("[test] p2 coverage log line")

	// Verify NewQuickTTLCache default TTL fallback & Delete
	c := NewQuickTTLCache(0)
	c.Set("k1", QuickResult{LocationID: "k1", LatencyMs: 42, CacheSource: CacheSourceLive})
	c.Delete("k1")
	if _, ok := c.Get("k1"); ok {
		t.Fatalf("expected k1 deleted")
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			_ = c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	ok, ms := CheckDirectTCPReachable(context.Background(), "127.0.0.1", port, "", time.Second)
	if !ok || ms < 0 {
		t.Fatalf("expected CheckDirectTCPReachable true on loopback listener, got ok=%v ms=%d", ok, ms)
	}
	if okEmpty, _ := CheckDirectTCPReachable(context.Background(), "", 443, "", time.Second); okEmpty {
		t.Fatalf("empty host must return false")
	}
	if _, err := realTCPDial(context.Background(), ln.Addr().String()); err != nil {
		t.Fatalf("realTCPDial failed: %v", err)
	}

	// Exercise RunProtocolHandshake exported wrapper on loopback listener across protocol families
	for _, proto := range []string{"vless", "vmess", "trojan", "ss", "hysteria2", "anytls", "valtis-aegis"} {
		lr := RunProtocolHandshake(context.Background(), TargetSpec{
			LocationID: "proto-" + proto,
			Protocol:   proto,
			Address:    "127.0.0.1",
			Port:       port,
		}, 350*time.Millisecond, 42)
		if lr.Layer != LayerProtocol {
			t.Fatalf("expected LayerProtocol for %s, got %+v", proto, lr)
		}
	}

	// Exercise realDataProbe & realTLSDial against local httptest TLS server
	SetAllowLoopbackProbeURLForTest(true)
	defer SetAllowLoopbackProbeURLForTest(false)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(make([]byte, 8192))
	}))
	defer srv.Close()
	if _, n, err := realDataProbe(context.Background(), srv.URL, 4); err != nil || n == 0 {
		t.Fatalf("realDataProbe failed: n=%d err=%v", n, err)
	}

	// Self-signed local TLS server for realTLSDial coverage
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, _ := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	tlsLn, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}},
	})
	if err == nil {
		defer tlsLn.Close()
		go func() {
			for {
				c, aerr := tlsLn.Accept()
				if aerr != nil {
					return
				}
				go func(conn net.Conn) {
					defer conn.Close()
					_ = conn.(*tls.Conn).Handshake()
				}(c)
			}
		}()
		if _, err := realTLSDial(context.Background(), tlsLn.Addr().String(), "localhost"); err != nil {
			t.Fatalf("realTLSDial failed: %v", err)
		}
	}

	// Exercise VALTIS-Aegis ladder exhaustion & recovery branches
	aegisFail := probeAegisLadder(context.Background(), TargetSpec{Protocol: "valtis-aegis", Address: "127.0.0.1", Port: port}, 200*time.Millisecond, 42,
		func(context.Context, string, TargetSpec, time.Duration, int64) (int, string, error) {
			return 0, "", errors.New("step blocked")
		})
	if aegisFail.Success {
		t.Fatalf("expected aegis ladder fail when all gears fail")
	}
	if classifyIP(nil) != HostKindWAN {
		t.Fatalf("nil ip should classify as WAN")
	}
	if len(decode32OrDefault("invalid-hex", "0123456789abcdef0123456789abcdef")) != 32 {
		t.Fatalf("decode32OrDefault fallback must be 32 bytes")
	}
}
