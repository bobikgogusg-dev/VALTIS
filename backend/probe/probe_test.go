package probe

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	crand "crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"errors"
	"math/big"
	mrand "math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/protocols/ghost"
	"valtis-next/backend/protocols/registry"
)

func TestScoringAllTransitions(t *testing.T) {
	if h, _ := Score(true, 45, 100, 0); h != HealthGreen {
		t.Fatalf("expected GREEN for 45ms/100%%, got %s", h)
	}
	if h, _ := Score(true, 150, 100, 0); h != HealthYellow {
		t.Fatalf("expected YELLOW for 150ms/100%%, got %s", h)
	}
	if h, _ := Score(true, 50, 80, 0); h != HealthYellow {
		t.Fatalf("expected YELLOW for 50ms/80%%, got %s", h)
	}
	if h, reason := Score(false, 40, 100, 0); h != HealthRed || reason != "protocol_fail" {
		t.Fatalf("expected RED protocol_fail when protocol fails despite 40ms ping, got %s (%s)", h, reason)
	}
	if h, _ := Score(true, 350, 100, 0); h != HealthRed {
		t.Fatalf("expected RED for >300ms latency, got %s", h)
	}
	if h, _ := Score(true, 40, 60, 0); h != HealthRed {
		t.Fatalf("expected RED for <70%% success rate, got %s", h)
	}
	if h, reason := Score(true, 40, 100, 3); h != HealthRed || reason != "3_consecutive_failures" {
		t.Fatalf("expected RED 3_consecutive_failures, got %s (%s)", h, reason)
	}
}

func TestAliveTCPButDeadProtocolIsREDNeverGreen(t *testing.T) {
	cfg := DefaultSettings()
	cfg.RateLimitSec = 0
	cfg.CacheTTLSec = 0
	orch := NewOrchestrator(cfg)

	orch.SetHooks(LayerRunnerHooks{
		ICMPEcho: func(_ string, _ time.Duration) (int, bool, string, error) {
			return 0, true, "access_denied", errors.New("skipped (no admin)")
		},
		TCPDial: func(_ context.Context, _ string) (int, error) { return 42, nil },
		TLSDial: func(_ context.Context, _, _ string) (int, error) { return 48, nil },
		ProtoRun: func(_ context.Context, _ TargetSpec, _ time.Duration, _ int64) LayerResult {
			return LayerResult{Layer: LayerProtocol, Success: false, ErrorCode: "protocol_fail", ErrorMsg: "ghost token rejected", Detail: "GHOST fail"}
		},
		DataGet: func(_ context.Context, _ string, _ int64) (int, int64, error) {
			return 0, 0, context.DeadlineExceeded
		},
	})

	target := TargetSpec{
		LocationID: "pl-1",
		Name:       "Warsaw #1",
		Protocol:   "valtis-ghost",
		Address:    "198.51.100.1",
		Port:       443,
		SNI:        "www.microsoft.com",
		DataURL:    "https://probe.example/100k",
	}

	// Run 3 consecutive probes -> must be RED with reason="protocol_fail", and AutoDisabled=true on #3!
	var res ProbeResult
	for i := 0; i < 3; i++ {
		res = orch.ProbeLocation(context.Background(), target, true)
		if res.Health != HealthRed || res.HealthReason != "protocol_fail" {
			t.Fatalf("attempt %d: expected RED/protocol_fail when TCP=OK but GHOST=FAIL, got %s/%s", i+1, res.Health, res.HealthReason)
		}
		if !res.LocationAlive || res.ProtocolWorking {
			t.Fatalf("expected LocationAlive=true & ProtocolWorking=false, got alive=%v proto=%v", res.LocationAlive, res.ProtocolWorking)
		}
	}
	if !res.AutoDisabled || res.ConsecutiveFails != 3 {
		t.Fatalf("expected AutoDisabled=true after 3 RED, got autoDisabled=%v fails=%d", res.AutoDisabled, res.ConsecutiveFails)
	}
	// Verify ICMP layer was cleanly marked Skipped, not failed
	if res.Layers[0].Layer != LayerICMP || !res.Layers[0].Skipped || res.Layers[0].ErrorCode != "access_denied" {
		t.Fatalf("expected ICMP skipped(access_denied), got %+v", res.Layers[0])
	}
}

func TestAliveGHOSTGreenAndRateLimitNoSpam(t *testing.T) {
	cfg := DefaultSettings()
	cfg.RateLimitSec = 30
	cfg.CacheTTLSec = 60
	orch := NewOrchestrator(cfg)

	now := time.Unix(1700000000, 0)
	orch.nowFn = func() time.Time { return now }

	var tcpCalls int32
	orch.SetHooks(LayerRunnerHooks{
		ICMPEcho: func(_ string, _ time.Duration) (int, bool, string, error) {
			return 0, true, "access_denied", errors.New("skipped (no admin)")
		},
		TCPDial: func(_ context.Context, _ string) (int, error) {
			atomic.AddInt32(&tcpCalls, 1)
			return 42, nil
		},
		TLSDial: func(_ context.Context, _, _ string) (int, error) { return 48, nil },
		ProtoRun: func(_ context.Context, _ TargetSpec, _ time.Duration, _ int64) LayerResult {
			return LayerResult{Layer: LayerProtocol, Success: true, LatencyMs: 45, Detail: "GHOST token OK", Probes: []int{45}}
		},
		DataGet: func(_ context.Context, _ string, maxBytes int64) (int, int64, error) {
			return 340, maxBytes, nil
		},
	})

	target := TargetSpec{
		LocationID: "pl-green",
		Name:       "Warsaw #1",
		Protocol:   "valtis-ghost",
		Address:    "198.51.100.2",
		Port:       443,
		DataURL:    "https://probe.example/100k",
	}

	// Simulate 5 user clicks on "Test" within 10 seconds -> MUST trigger <= 1 probe (3 TCP calls for 1 probe)!
	for i := 0; i < 5; i++ {
		r := orch.ProbeLocation(context.Background(), target, true)
		if r.Health != HealthGreen || r.LatencyMs != 45 || r.LatencyLayer != LayerProtocol || !r.ProtocolWorking {
			t.Fatalf("click %d: expected GREEN 45ms Protocol, got %+v", i, r)
		}
		if i == 0 && r.FromCache {
			t.Fatal("first probe must not be from cache")
		}
		if i > 0 && !r.FromCache {
			t.Fatalf("click %d within 10s should be served from rate-limit cache", i)
		}
		now = now.Add(2 * time.Second)
	}
	if got := atomic.LoadInt32(&tcpCalls); got != int32(cfg.ProbesPerLayer) {
		t.Fatalf("rate limit failed: expected exactly 1 probe (%d TCP calls), got %d", cfg.ProbesPerLayer, got)
	}
	if len(orch.AllResults()) != 1 || orch.GetResult("pl-green") == nil {
		t.Fatal("expected cached result stored in AllResults/GetResult")
	}
}

func TestAPEXLadderStep2AnchorPass(t *testing.T) {
	cfg := DefaultSettings()
	cfg.RateLimitSec = 0
	cfg.CacheTTLSec = 0
	orch := NewOrchestrator(cfg)

	orch.SetHooks(LayerRunnerHooks{
		ICMPEcho: func(_ string, _ time.Duration) (int, bool, string, error) {
			return 0, true, "access_denied", errors.New("skipped (no admin)")
		},
		TCPDial: func(_ context.Context, _ string) (int, error) { return 38, nil },
		TLSDial: func(_ context.Context, _, _ string) (int, error) { return 44, nil },
		DataGet: func(_ context.Context, _ string, _ int64) (int, int64, error) { return 200, 102400, nil },
	})
	orch.SetAPEXStepProbe(func(_ context.Context, tier string, _ TargetSpec, _ time.Duration, _ int64) (int, string, error) {
		if tier == "valtis-ghost" {
			return 0, "", errors.New("udp drop")
		}
		if tier == "valtis-anchor" {
			return 51, "ANCHOR", nil
		}
		return 0, "", errors.New("unused")
	})

	res := orch.ProbeLocation(context.Background(), TargetSpec{
		LocationID: "apex-1",
		Name:       "APEX Auto",
		Protocol:   "valtis-apex",
		Address:    "198.51.100.3",
		Port:       443,
	}, true)

	if res.Health != HealthGreen || !res.ProtocolWorking {
		t.Fatalf("expected GREEN APEX on step 2 ANCHOR, got %+v", res)
	}
	if !strings.Contains(res.ProtocolDetail, "step 2/5: ANCHOR ✓") {
		t.Fatalf("expected 'step 2/5: ANCHOR ✓' in ProtocolDetail, got %q", res.ProtocolDetail)
	}

	// Exhausted APEX ladder -> RED protocol_fail
	orch.SetAPEXStepProbe(func(_ context.Context, _ string, _ TargetSpec, _ time.Duration, _ int64) (int, string, error) {
		return 0, "", errors.New("blocked")
	})
	deadRes := orch.ProbeLocation(context.Background(), TargetSpec{
		LocationID: "apex-dead",
		Protocol:   "valtis-apex",
		Address:    "198.51.100.4",
		Port:       443,
	}, true)
	if deadRes.Health != HealthRed || deadRes.HealthReason != "protocol_fail" {
		t.Fatalf("expected RED protocol_fail on exhausted APEX ladder, got %+v", deadRes)
	}
}

func TestMonitorJitterDeterminismAndDegradeEvent(t *testing.T) {
	cfg := DefaultSettings()
	cfg.IntervalSec = 60
	cfg.Seed = 42
	cfg.RateLimitSec = 0
	cfg.CacheTTLSec = 0

	o1 := NewOrchestrator(cfg)
	o2 := NewOrchestrator(cfg)
	m1 := NewHealthMonitor(o1, nil, nil)
	m2 := NewHealthMonitor(o2, nil, nil)

	// 10 jittered ticks: deterministic for seed=42, all within [42s..78s], NOT identical
	distinct := map[time.Duration]bool{}
	for i := 0; i < 10; i++ {
		d1 := m1.NextInterval()
		d2 := m2.NextInterval()
		if d1 != d2 {
			t.Fatalf("non-deterministic monitor interval at tick %d: %v != %v", i, d1, d2)
		}
		if d1 < 42*time.Second || d1 > 78*time.Second {
			t.Fatalf("jitter out of +/-30%% bounds: %v", d1)
		}
		distinct[d1] = true
	}
	if len(distinct) < 6 {
		t.Fatalf("intervals appear fixed/non-jittered (distinct=%d)", len(distinct))
	}

	// Verify GREEN -> RED transition emits HealthTransitionEvent
	protoOK := true
	o1.SetHooks(LayerRunnerHooks{
		ICMPEcho: func(_ string, _ time.Duration) (int, bool, string, error) {
			return 0, true, "access_denied", errors.New("skipped (no admin)")
		},
		TCPDial: func(_ context.Context, _ string) (int, error) { return 30, nil },
		TLSDial: func(_ context.Context, _, _ string) (int, error) { return 35, nil },
		ProtoRun: func(_ context.Context, _ TargetSpec, _ time.Duration, _ int64) LayerResult {
			if protoOK {
				return LayerResult{Layer: LayerProtocol, Success: true, LatencyMs: 40, Detail: "GHOST token OK"}
			}
			return LayerResult{Layer: LayerProtocol, Success: false, ErrorCode: "protocol_fail", ErrorMsg: "drop"}
		},
	})

	var events []HealthTransitionEvent
	mon := NewHealthMonitor(
		o1,
		func() []TargetSpec {
			return []TargetSpec{{LocationID: "node-1", Protocol: "valtis-ghost", Address: "198.51.100.9", Port: 443}}
		},
		func(ev HealthTransitionEvent) { events = append(events, ev) },
	)

	mon.RunOnce(context.Background()) // GREEN
	if len(events) != 0 {
		t.Fatalf("unexpected degrade event on initial GREEN: %+v", events)
	}
	protoOK = false
	mon.RunOnce(context.Background()) // GREEN -> RED!
	if len(events) != 1 || events[0].FromHealth != HealthGreen || events[0].ToHealth != HealthRed {
		t.Fatalf("expected GREEN -> RED transition event, got %+v", events)
	}

	// Start/Stop background loop cleanly without leaking goroutines
	mon.Start(context.Background())
	mon.Start(context.Background()) // idempotent
	mon.Stop()
}

func TestLayerErrorsSettingsBoundsAndCustomProtocol(t *testing.T) {
	// Settings normalization & provider override
	s := Settings{IntervalSec: 1, LayersMask: 0, DataProbeKB: 9999, TimeoutMs: 10, ProbesPerLayer: 99, RateLimitSec: -1, CacheTTLSec: -1, Seed: 0}
	s.Normalize()
	if s.IntervalSec != MinIntervalSec || s.DataProbeKB != MaxDataProbeKB || s.TimeoutMs != 300 || s.ProbesPerLayer != 5 || s.Seed != 42 {
		t.Fatalf("Settings.Normalize failed: %+v", s)
	}
	sHi := Settings{IntervalSec: 9999, TimeoutMs: 99999, ProbesPerLayer: 0}
	sHi.Normalize()
	if sHi.IntervalSec != MaxIntervalSec || sHi.TimeoutMs != 15000 || sHi.ProbesPerLayer != DefaultProbes {
		t.Fatalf("Settings.Normalize high bounds failed: %+v", sHi)
	}
	prov := s.ApplyProviderOverride("https://prov.example/probe", false)
	if prov.ProviderEndpoint != "https://prov.example/probe" || prov.HasLayer(LayerBitICMP) {
		t.Fatalf("ApplyProviderOverride failed: %+v", prov)
	}

	// Layer error/timeout/empty cases
	if r := RunICMPLayer("", 3, time.Second, nil); r.Success || r.ErrorCode != "invalid_target" {
		t.Fatalf("expected invalid_target for empty ICMP host, got %+v", r)
	}
	if r := RunICMPLayer("1.2.3.4", 3, time.Second, func(_ string, _ time.Duration) (int, bool, string, error) {
		return 0, false, "timeout", context.DeadlineExceeded
	}); r.Success || r.LossPct != 100 || r.ErrorCode != "timeout" {
		t.Fatalf("expected ICMP timeout 100%% loss, got %+v", r)
	}
	if r := RunICMPLayer("1.2.3.4", 3, time.Second, func(_ string, _ time.Duration) (int, bool, string, error) {
		return 25, false, "", nil
	}); !r.Success || r.LatencyMs != 25 || r.LossPct != 0 {
		t.Fatalf("expected ICMP success 25ms, got %+v", r)
	}

	if r := RunTCPLayer(context.Background(), "", 443, 3, time.Second, nil); r.Success {
		t.Fatal("expected TCP failure for empty host")
	}
	if r := RunTCPLayer(context.Background(), "1.2.3.4", 443, 2, time.Second, func(_ context.Context, _ string) (int, error) {
		return 0, errors.New("connection refused")
	}); r.Success || r.ErrorCode != "connection_refused" {
		t.Fatalf("expected TCP connection_refused, got %+v", r)
	}

	if r := RunTLSLayer(context.Background(), "", 443, "", 2, time.Second, nil); r.Success {
		t.Fatal("expected TLS failure for empty host")
	}
	if r := RunTLSLayer(context.Background(), "1.2.3.4", 443, "sni.test", 2, time.Second, func(_ context.Context, _, _ string) (int, error) {
		return 0, errors.New("tls handshake failure")
	}); r.Success || r.ErrorCode != "tls_fail" {
		t.Fatalf("expected TLS tls_fail, got %+v", r)
	}

	if r := RunDataLayer(context.Background(), "", 100, time.Second, nil); !r.Skipped {
		t.Fatalf("expected Data layer skipped when no endpoint, got %+v", r)
	}
	if r := RunDataLayer(context.Background(), "https://x.test/100k", 100, time.Second, func(_ context.Context, _ string, _ int64) (int, int64, error) {
		return 0, 0, context.DeadlineExceeded
	}); r.Success || r.ErrorCode != "timeout" {
		t.Fatalf("expected Data timeout, got %+v", r)
	}

	// Custom protocol registry spec uses base + SNI override (dead port fails cleanly)
	customRes := runProtocolHandshakeLayer(context.Background(), TargetSpec{
		LocationID: "acme-1",
		Protocol:   "acme-stealth-v1",
		Address:    "127.0.0.1",
		Port:       1, // closed port
		CustomSpec: &registry.CustomProtocolSpec{
			Name:      "acme-stealth-v1",
			URIPrefix: "acme-vpn://",
			Base:      "valtis-ghost",
			Overrides: registry.ProtocolOverrides{SNIPool: []string{"cdn.acme.com"}, Seed: 99},
		},
	}, 250*time.Millisecond, 42)
	if customRes.Success || customRes.ErrorCode != "protocol_fail" {
		t.Fatalf("expected protocol_fail for closed custom protocol port, got %+v", customRes)
	}

	// ProbeAll progress callback check
	orch := NewOrchestrator(DefaultSettings())
	orch.UpdateSettings(Settings{LayersMask: LayerBitTCP | LayerBitProtocol, RateLimitSec: 0, CacheTTLSec: 0, ProbesPerLayer: 1})
	orch.SetHooks(LayerRunnerHooks{
		TCPDial: func(_ context.Context, _ string) (int, error) { return 20, nil },
		ProtoRun: func(_ context.Context, _ TargetSpec, _ time.Duration, _ int64) LayerResult {
			return LayerResult{Layer: LayerProtocol, Success: true, LatencyMs: 22, Detail: "OK"}
		},
	})
	var progressHits int32
	all := orch.ProbeAll(context.Background(), []TargetSpec{
		{LocationID: "a", Protocol: "vless", Address: "198.51.100.1", Port: 443},
		{LocationID: "b", Protocol: "vless", Address: "198.51.100.2", Port: 443},
	}, true, func(_, _ int, _ ProbeResult) {
		atomic.AddInt32(&progressHits, 1)
	})
	if len(all) != 2 || atomic.LoadInt32(&progressHits) != 2 {
		t.Fatalf("ProbeAll progress mismatch: len=%d hits=%d", len(all), progressHits)
	}
}

func TestRealLocalLayersGhostAnchorTLSDataUDPAndHelpers(t *testing.T) {
	// 1. Local self-signed TLS server -> covers realTCPDial, realTLSDial, VLESS/Trojan compat, default APEX step
	priv, err := ecdsa.GenerateKey(elliptic.P256(), crand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "localhost"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"localhost", "www.microsoft.com"},
	}
	der, _ := x509.CreateCertificate(crand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	tlsLn, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer tlsLn.Close()
	go func() {
		for {
			c, err := tlsLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				var b [1]byte
				_, _ = conn.Read(b[:])
			}(c)
		}
	}()
	tlsHost, tlsPortStr, _ := net.SplitHostPort(tlsLn.Addr().String())
	tlsPort, _ := strconv.Atoi(tlsPortStr)

	// 2. Local GHOST + ANCHOR responder server
	pskRaw := []byte("0123456789abcdef0123456789abcdef")
	pskB64 := base64.RawURLEncoding.EncodeToString(pskRaw)
	k, _ := ecdh.X25519().GenerateKey(mrand.New(mrand.NewSource(42)))
	pubB64 := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())

	protoLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer protoLn.Close()
	go func() {
		for {
			c, err := protoLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				var buf [256]byte
				n, err := conn.Read(buf[:])
				if err != nil || n == 0 {
					return
				}
				if n >= 48 {
					if _, ok := ghost.ParseClientHello(buf[:n], pskRaw, "www.microsoft.com", time.Now().Unix()); ok {
						_, _ = conn.Write([]byte("GHOST-ACK"))
						return
					}
				}
				_, _ = conn.Write([]byte("NOISE-NK-RESP"))
			}(c)
		}
	}()
	pHost, pPortStr, _ := net.SplitHostPort(protoLn.Addr().String())
	pPort, _ := strconv.Atoi(pPortStr)

	// 3. Local HTTP Data probe server (200 OK and 500 error)
	payload := make([]byte, 128*1024)
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer okSrv.Close()
	errSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer errSrv.Close()

	// 4. Local UDP echo server for Hysteria2 UDP path
	udpConn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udpConn.Close()
	go func() {
		var buf [128]byte
		for {
			n, addr, err := udpConn.ReadFrom(buf[:])
			if err != nil {
				return
			}
			if n > 0 {
				_, _ = udpConn.WriteTo([]byte("QUIC-ACK"), addr)
			}
		}
	}()
	uHost, uPortStr, _ := net.SplitHostPort(udpConn.LocalAddr().String())
	uPort, _ := strconv.Atoi(uPortStr)

	ctx := context.Background()
	// Exercise real GHOST, ANCHOR, APEX default, VLESS, Hysteria2 (UDP), Shadowsocks, and Data layers
	rGhost := runProtocolHandshakeLayer(ctx, TargetSpec{Protocol: "valtis-ghost", Address: pHost, Port: pPort, SNI: "www.microsoft.com", PSK: pskB64, PublicKey: pubB64}, time.Second, 42)
	if !rGhost.Success || rGhost.Detail != "GHOST token OK" {
		t.Fatalf("real GHOST handshake failed: %+v", rGhost)
	}
	rAnchor := runProtocolHandshakeLayer(ctx, TargetSpec{Protocol: "valtis-anchor", Address: pHost, Port: pPort, PublicKey: pubB64}, time.Second, 42)
	if !rAnchor.Success || rAnchor.Detail != "Noise_NK OK" {
		t.Fatalf("real ANCHOR handshake failed: %+v", rAnchor)
	}
	rApex := runProtocolHandshakeLayer(ctx, TargetSpec{Protocol: "valtis-apex", Address: pHost, Port: pPort, SNI: "www.microsoft.com", PSK: pskB64, PublicKey: pubB64}, time.Second, 42)
	if !rApex.Success || !strings.Contains(rApex.Detail, "step 1/5: GHOST ✓") {
		t.Fatalf("real APEX default step 1 failed: %+v", rApex)
	}
	rVLESS := runProtocolHandshakeLayer(ctx, TargetSpec{Protocol: "vless", Address: tlsHost, Port: tlsPort, SNI: "www.microsoft.com"}, time.Second, 42)
	if !rVLESS.Success {
		t.Fatalf("real VLESS TLS probe failed: %+v", rVLESS)
	}
	rHy2 := runProtocolHandshakeLayer(ctx, TargetSpec{Protocol: "hysteria2", Address: uHost, Port: uPort}, time.Second, 42)
	if !rHy2.Success {
		t.Fatalf("real Hysteria2 UDP probe failed: %+v", rHy2)
	}
	rSS := runProtocolHandshakeLayer(ctx, TargetSpec{Protocol: "shadowsocks", Address: pHost, Port: pPort}, time.Second, 42)
	if !rSS.Success {
		t.Fatalf("real Shadowsocks TCP probe failed: %+v", rSS)
	}
	rDataOK := RunDataLayer(ctx, okSrv.URL, 100, 2*time.Second, nil)
	if !rDataOK.Success || rDataOK.BytesRead != 100*1024 || rDataOK.ThroughputMbps <= 0 {
		t.Fatalf("real Data probe failed: %+v", rDataOK)
	}
	rDataErr := RunDataLayer(ctx, errSrv.URL, 100, 2*time.Second, nil)
	if rDataErr.Success {
		t.Fatal("expected Data probe failure on HTTP 500")
	}

	// Exercise ICMP non-admin path on Windows (gracefully skipped or succeeds cleanly)
	rICMP := RunICMPLayer("127.0.0.1", 1, 500*time.Millisecond, nil)
	if !rICMP.Skipped && !rICMP.Success {
		t.Fatalf("expected ICMP on loopback to either skip (no admin) or succeed, got %+v", rICMP)
	}

	// Cover helper utilities & error classification
	if medianInt([]int{10, 20, 30, 40}) != 25 || medianInt(nil) != 0 {
		t.Fatal("medianInt even/empty mismatch")
	}
	if stdevInt([]int{10, 20, 30}) <= 0 || stdevInt([]int{10}) != 0 {
		t.Fatal("stdevInt mismatch")
	}
	for _, sampleErr := range []string{"connection reset by peer", "no such host", "deadline exceeded", "weird error"} {
		if classifyNetErr(errors.New(sampleErr)) == "" {
			t.Fatalf("classifyNetErr empty for %q", sampleErr)
		}
	}
	for _, tier := range []string{"valtis-ghost", "valtis-anchor", "vless", "hysteria2", "cascade", "other"} {
		if shortTierName(tier) == "" {
			t.Fatalf("shortTierName empty for %q", tier)
		}
	}
	if portOr443(0) != 443 || portOr443(8443) != 8443 {
		t.Fatal("portOr443 mismatch")
	}
}
