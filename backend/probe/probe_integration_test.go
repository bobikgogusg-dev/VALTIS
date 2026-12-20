//go:build integration

package probe

import (
	"context"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	mrand "math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"valtis-next/backend/protocols/aegis"
)

func startTestTLSServer(t *testing.T) (string, int, func()) {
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
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: priv}},
	})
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
	h, pStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(pStr)
	return h, port, func() { _ = ln.Close() }
}

func startTestAegisServer(t *testing.T, psk []byte) (string, int, func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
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
				var buf [128]byte
				n, err := conn.Read(buf[:])
				if err != nil || n < 112 {
					return
				}
				if _, ok := aegis.VerifyClientHello(buf[:n], psk, "www.microsoft.com", time.Now().Unix()); ok {
					_, _ = conn.Write([]byte("AEGIS-ACK-OK"))
				}
			}(c)
		}
	}()
	h, pStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(pStr)
	return h, port, func() { _ = ln.Close() }
}

func TestProbeIntegrationLocalTCPTLSAegisDataAndDeadEndpoint(t *testing.T) {
	// 1. Local TLS server -> TCP + TLS layers PASS
	tlsHost, tlsPort, stopTLS := startTestTLSServer(t)
	defer stopTLS()

	// 2. Local VALTIS-Aegis server validating real ClientHello token -> Protocol layer PASS
	pskRaw := []byte("0123456789abcdef0123456789abcdef")
	pskB64 := base64.RawURLEncoding.EncodeToString(pskRaw)
	k, _ := ecdh.X25519().GenerateKey(mrand.New(mrand.NewSource(42)))
	pubB64 := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	aegisHost, aegisPort, stopAegis := startTestAegisServer(t, pskRaw)
	defer stopAegis()

	// 3. Local 100 KB Data probe server
	dataPayload := make([]byte, 128*1024)
	dataSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(dataPayload)
	}))
	defer dataSrv.Close()

	cfg := DefaultSettings()
	cfg.RateLimitSec = 0
	cfg.CacheTTLSec = 0
	cfg.TimeoutMs = 1500
	orch := NewOrchestrator(cfg)

	// A) TLS + TCP + Data + VLESS check on local TLS server
	tlsRes := orch.ProbeLocation(context.Background(), TargetSpec{
		LocationID: "int-tls",
		Protocol:   "vless",
		Address:    tlsHost,
		Port:       tlsPort,
		SNI:        "www.microsoft.com",
		DataURL:    dataSrv.URL,
	}, true)
	if !tlsRes.LocationAlive || !tlsRes.ProtocolWorking || tlsRes.Health != HealthGreen {
		t.Fatalf("local TLS/VLESS integration failed: %+v", tlsRes)
	}
	// On Windows without admin, ICMP is cleanly marked Skipped (never hard-fails the location)
	if len(tlsRes.Layers) > 0 && tlsRes.Layers[0].Layer == LayerICMP {
		t.Logf("ICMP layer on host: success=%v skipped=%v code=%s msg=%s",
			tlsRes.Layers[0].Success, tlsRes.Layers[0].Skipped, tlsRes.Layers[0].ErrorCode, tlsRes.Layers[0].ErrorMsg)
	}

	// B) Real VALTIS-Aegis handshake probe against local token server -> GREEN!
	cfgAegis := cfg
	cfgAegis.LayersMask = LayerBitICMP | LayerBitTCP | LayerBitProtocol | LayerBitData
	orchAegis := NewOrchestrator(cfgAegis)
	aegisRes := orchAegis.ProbeLocation(context.Background(), TargetSpec{
		LocationID: "int-aegis",
		Protocol:   "valtis-aegis",
		Address:    aegisHost,
		Port:       aegisPort,
		SNI:        "www.microsoft.com",
		PublicKey:  pubB64,
		PSK:        pskB64,
		DataURL:    dataSrv.URL,
	}, true)
	if !aegisRes.ProtocolWorking || aegisRes.Health != HealthGreen || aegisRes.ProtocolDetail != "VALTIS-Aegis OK" {
		t.Fatalf("local VALTIS-Aegis integration failed: %+v", aegisRes)
	}

	// C) Dead endpoint (closed ephemeral port) -> ALL non-skipped layers FAIL, Health=RED!
	deadLn, _ := net.Listen("tcp", "127.0.0.1:0")
	_, deadPortStr, _ := net.SplitHostPort(deadLn.Addr().String())
	deadPort, _ := strconv.Atoi(deadPortStr)
	_ = deadLn.Close()

	deadRes := orch.ProbeLocation(context.Background(), TargetSpec{
		LocationID: "int-dead",
		Protocol:   "valtis-aegis",
		Address:    "127.0.0.1",
		Port:       deadPort,
		SNI:        "www.microsoft.com",
		PSK:        pskB64,
	}, true)
	if deadRes.Health != HealthRed || deadRes.LocationAlive || deadRes.ProtocolWorking {
		t.Fatalf("expected dead endpoint RED/alive=false/proto=false, got %+v", deadRes)
	}
}
