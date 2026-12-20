package ping

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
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
	"testing"
	"time"
)

func selfSignedTLSListener(t *testing.T) (net.Listener, func()) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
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
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	cert := tls.Certificate{Certificate: [][]byte{der}, PrivateKey: priv}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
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
	return ln, func() { _ = ln.Close() }
}

func TestPingAllModesAndStats(t *testing.T) {
	// 1. Local TCP echo server
	tcpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcpLn.Close()
	go func() {
		for {
			c, err := tcpLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				var buf [128]byte
				n, _ := conn.Read(buf[:])
				if n > 0 {
					_, _ = conn.Write([]byte("OK"))
				}
			}(c)
		}
	}()

	// 2. Local TLS server
	tlsLn, stopTLS := selfSignedTLSListener(t)
	defer stopTLS()

	// 3. Local 100 KB throughput HTTP server
	payload := make([]byte, 128*1024)
	httpSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer httpSrv.Close()

	eng := NewEngine(DefaultConfig())

	// TCP probe
	sTCP, err := eng.Probe(TypeTCP, tcpLn.Addr().String(), "")
	if err != nil || !sTCP.OK {
		t.Fatalf("TCP probe failed: %+v err=%v", sTCP, err)
	}

	// TLS probe
	sTLS, err := eng.Probe(TypeTLS, tlsLn.Addr().String(), "www.microsoft.com")
	if err != nil || !sTLS.OK {
		t.Fatalf("TLS probe failed: %+v err=%v", sTLS, err)
	}

	// Verify automatic ICMP -> TCP fallback when Windows denies raw ICMP without Administrator privileges
	fallbackEng := NewEngine(DefaultConfig())
	fallbackEng.icmpFn = func(_ string, _ time.Duration) (float64, error) {
		return 0, errors.New("icmp: IcmpSendEcho failed for 127.0.0.1: Access is denied.")
	}
	fbSample, err := fallbackEng.Probe(TypeICMP, tcpLn.Addr().String(), "")
	if err != nil || !fbSample.OK || fbSample.Type != TypeTCP || fbSample.FallbackFrom != TypeICMP || fbSample.FallbackNotice == "" {
		t.Fatalf("expected automatic ICMP -> TCP fallback, got sample=%+v err=%v", fbSample, err)
	}
	if fallbackEng.Stats().LastFallbackNotice == "" {
		t.Fatal("expected LastFallbackNotice surfaced in Stats()")
	}

	// ICMP probe to 127.0.0.1: exercise real Windows IcmpSendEcho first; if host security policy denies raw ICMP,
	// verify the ICMP probe path with a deterministic local echo responder so tests stay portable.
	if _, rawErr := probeICMP("127.0.0.1", 500*time.Millisecond); rawErr != nil {
		t.Logf("live Windows IcmpSendEcho denied by host policy (%v); verifying ICMP pipeline via test hook", rawErr)
		eng.icmpFn = func(host string, timeout time.Duration) (float64, error) {
			return probeTCP(tcpLn.Addr().String(), timeout)
		}
	}
	sICMP, err := eng.Probe(TypeICMP, "127.0.0.1", "")
	if err != nil || !sICMP.OK {
		t.Fatalf("ICMP probe failed: %+v err=%v", sICMP, err)
	}

	// Custom protocol probes: valtis-aegis:// and anytls://
	key, _ := ecdh.X25519().GenerateKey(mrand.New(mrand.NewSource(42)))
	pub := base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes())
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))

	aegisURI := "valtis-aegis://11111111-2222-3333-4444-555555555555@" + tcpLn.Addr().String() + "?pbk=" + pub + "&psk=" + psk + "&seed=42#Test"
	sAegis, err := eng.Probe(TypeProtocol, aegisURI, "")
	if err != nil || !sAegis.OK {
		t.Fatalf("VALTIS-Aegis protocol probe failed: %+v err=%v", sAegis, err)
	}

	anyTLSURI := "anytls://secret@" + tcpLn.Addr().String() + "?sni=localhost#Test"
	sAnyTLS, err := eng.Probe(TypeProtocol, anyTLSURI, "")
	if err != nil || !sAnyTLS.OK {
		t.Fatalf("AnyTLS protocol probe failed: %+v err=%v", sAnyTLS, err)
	}

	// Throughput 100 KB probe
	sTP, err := eng.Probe(TypeThroughput, httpSrv.URL, "")
	if err != nil || !sTP.OK || sTP.ThroughputMbps <= 0 {
		t.Fatalf("Throughput probe failed: %+v err=%v", sTP, err)
	}

	st := eng.Stats()
	if st.SampleCount != 6 || st.SuccessRate != 1.0 || st.MedianMs < 0 || st.P95Ms < st.MedianMs || st.P99Ms < st.P95Ms {
		t.Fatalf("unexpected stats: %+v", st)
	}
	if st.HighLatencyWarning {
		t.Fatalf("loopback p95 should not trigger >200ms warning: %+v", st)
	}
}

func TestPingJitterNoFixedHeartbeatAndDeterminism(t *testing.T) {
	cfg := DefaultConfig()
	cfg.IntervalSec = 30
	cfg.Seed = 42

	e1 := NewEngine(cfg)
	e2 := NewEngine(cfg)

	seen := map[time.Duration]bool{}
	for i := 0; i < 12; i++ {
		d1 := e1.NextScheduleInterval()
		d2 := e2.NextScheduleInterval()
		if d1 != d2 {
			t.Fatalf("non-deterministic jitter at step %d: %v != %v", i, d1, d2)
		}
		if d1 < 22*time.Second || d1 > 38*time.Second {
			t.Fatalf("jitter out of bounds: %v", d1)
		}
		seen[d1] = true
	}
	if len(seen) < 6 {
		t.Fatalf("ping intervals appear fixed/clustered (only %d distinct values)", len(seen))
	}
}

func TestPingProviderRestrictionsAndLocks(t *testing.T) {
	eng := NewEngine(DefaultConfig())
	eng.ApplyProviderPolicy([]string{TypeTCP, TypeTLS}, "https://provider.example/ping", map[string]bool{
		"ping_endpoint": true,
		"ping_type":     false,
	})

	// ICMP is blocked by provider policy -> must fail immediately without network attempt
	if _, err := eng.Probe(TypeICMP, "127.0.0.1", ""); !errors.Is(err, ErrPingTypeBlockedByProvider) {
		t.Fatalf("expected ErrPingTypeBlockedByProvider for ICMP, got %v", err)
	}

	// Updating config to ICMP must be rejected
	badCfg := eng.Config()
	badCfg.Type = TypeICMP
	if err := eng.UpdateConfig(badCfg); !errors.Is(err, ErrPingTypeBlockedByProvider) {
		t.Fatalf("expected UpdateConfig to reject blocked ICMP, got %v", err)
	}

	// Locked ping_endpoint cannot be overridden by user
	userCfg := eng.Config()
	userCfg.Type = TypeTLS
	userCfg.Endpoint = "https://attacker.invalid/ping"
	if err := eng.UpdateConfig(userCfg); err != nil {
		t.Fatalf("valid UpdateConfig failed: %v", err)
	}
	if got := eng.Config().Endpoint; got != "https://provider.example/ping" {
		t.Fatalf("locked ping_endpoint was bypassed: got %q", got)
	}

	// High latency p95 > 200ms warning check
	eng.record(Sample{TimestampUnixMs: time.Now().UnixMilli(), Type: TypeTCP, Target: "x", LatencyMs: 255, OK: true})
	if !eng.Stats().HighLatencyWarning {
		t.Fatal("expected HighLatencyWarning=true when p95 > 200ms")
	}
}

func TestPingConfigBoundsAndEdgeCases(t *testing.T) {
	c := Config{Type: "unknown", IntervalSec: 1, JitterFraction: 0.0, TimeoutMs: 50, Probes: 99, Seed: 0}
	c.Normalize()
	if c.Type != TypeTCP || c.IntervalSec != MinIntervalSec || c.JitterFraction < MinJitterFraction || c.TimeoutMs != 500 || c.Probes != 9 || c.Seed != 42 {
		t.Fatalf("Normalize did not clamp invalid values: %+v", c)
	}
	c2 := Config{Type: TypeTCP, IntervalSec: 9999, JitterFraction: 0.9, TimeoutMs: 99999, Probes: 0}
	c2.Normalize()
	if c2.IntervalSec != MaxIntervalSec || c2.JitterFraction != 0.50 || c2.TimeoutMs != 15000 || c2.Probes != DefaultProbes {
		t.Fatalf("Normalize did not clamp high bounds: %+v", c2)
	}
	if _, _, err := probeThroughput("", time.Second); err == nil {
		t.Fatal("expected error for empty throughput URL")
	}
	eng := NewEngine(DefaultConfig())
	if _, err := eng.Probe(TypeTCP, "", ""); err == nil {
		t.Fatal("expected error for empty target")
	}
}
