package ghost

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"flag"
	"io"
	"net"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter/outbound"
	M "github.com/sagernet/sing/common/metadata"
)

func validTestConfig(t *testing.T, server string, port uint16) Config {
	t.Helper()
	rng := deterministicReader(101)
	key, err := ecdh.X25519().GenerateKey(rng)
	if err != nil {
		t.Fatal(err)
	}
	return Config{
		Server:        server,
		ServerPort:    port,
		PublicKey:     base64.RawURLEncoding.EncodeToString(key.PublicKey().Bytes()),
		PSK:           base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef")),
		Seed:          42,
		BudgetPadding: 0.10,
		UDPFirst:      false,
	}
}

func TestGhostConfigFlagsAndValidation(t *testing.T) {
	var cfg Config
	fs := flag.NewFlagSet("ghost", flag.ContinueOnError)
	cfg.RegisterFlags(fs)
	if err := fs.Parse([]string{"--seed=123", "--budget-padding=0.14", "--battery-mode=true"}); err != nil {
		t.Fatal(err)
	}
	if cfg.Seed != 123 || cfg.BudgetPadding != 0.14 || !cfg.BatteryMode {
		t.Fatalf("unexpected parsed flags: %+v", cfg)
	}

	if err := cfg.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for missing server")
	}
	bad := validTestConfig(t, "127.0.0.1", 443)
	bad.BudgetPadding = 0.25
	if err := bad.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for budget_padding > 0.15")
	}
	bad.BudgetPadding = 0.10
	bad.MTU = 200
	if err := bad.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for mtu < 576")
	}
	bad.MTU = 1380
	bad.PSK = "short"
	if err := bad.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for short psk")
	}
	bad.PSK = "0123456789abcdef0123456789abcdef"
	bad.PublicKey = "invalid"
	if err := bad.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for invalid pubkey")
	}
}

func TestGhostStateMachineCompleteness(t *testing.T) {
	sm := NewStateMachine(true)
	if sm.Current() != StateInit {
		t.Fatalf("expected INIT, got %s", sm.Current())
	}
	// INIT -> HANDSHAKE_UDP -> timeout -> HANDSHAKE_TLS -> success -> ESTABLISHED
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateHandshakeUDP {
		t.Fatalf("expected HANDSHAKE_UDP, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeTimeout, "udp blocked"); err != nil || s != StateHandshakeTLS {
		t.Fatalf("expected HANDSHAKE_TLS, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateEstablished {
		t.Fatalf("expected ESTABLISHED, got %s %v", s, err)
	}
	// ESTABLISHED -> anomaly -> ROTATING -> success -> ESTABLISHED (epoch=1)
	if s, err := sm.Step(OutcomeAnomaly, "ks"); err != nil || s != StateRotating {
		t.Fatalf("expected ROTATING, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateEstablished || sm.Epoch() != 1 {
		t.Fatalf("expected ESTABLISHED epoch 1, got %s epoch=%d err=%v", s, sm.Epoch(), err)
	}
	// ROTATING timeout -> DEGRADED -> success -> ESTABLISHED
	_, _ = sm.Step(OutcomeAnomaly, "")
	if s, err := sm.Step(OutcomeTimeout, "rot timeout"); err != nil || s != StateDegraded {
		t.Fatalf("expected DEGRADED, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateEstablished {
		t.Fatalf("expected ESTABLISHED, got %s %v", s, err)
	}
	// ESTABLISHED timeout -> DEGRADED -> error -> CLOSED -> reset -> INIT
	_, _ = sm.Step(OutcomeTimeout, "idle")
	if s, err := sm.Step(OutcomeError, "eof"); err != nil || s != StateClosed || sm.LastError() != "eof" {
		t.Fatalf("expected CLOSED eof, got %s %q %v", s, sm.LastError(), err)
	}
	if s, err := sm.Step(OutcomeReset, ""); err != nil || s != StateInit {
		t.Fatalf("expected INIT, got %s %v", s, err)
	}
	// INIT error -> CLOSED
	if s, err := sm.Step(OutcomeError, "bad key"); err != nil || s != StateClosed {
		t.Fatalf("expected CLOSED, got %s %v", s, err)
	}
}

func TestGhostOutboundRegisterAndCamouflageRelay(t *testing.T) {
	reg := outbound.NewRegistry()
	RegisterOutbound(reg)
	if _, ok := reg.CreateOptions(TypeName); !ok {
		t.Fatalf("expected %s registered in sing-box outbound registry", TypeName)
	}

	// Mock SNI donor server returning distinct banner
	donorLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer donorLn.Close()
	go func() {
		for {
			c, err := donorLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 64)
				_, _ = conn.Read(buf)
				_, _ = conn.Write([]byte("HTTP/1.1 200 OK\r\nServer: DonorMock\r\n\r\n"))
			}(c)
		}
	}()

	// Mock GHOST server with Camouflage handler
	ghostLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ghostLn.Close()
	psk := []byte("0123456789abcdef0123456789abcdef")
	authedCh := make(chan bool, 1)
	go func() {
		for {
			c, err := ghostLn.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = HandleCamouflageConnection(conn, psk, "www.microsoft.com", donorLn.Addr().String(), time.Now().UTC().Unix(), func(c net.Conn, pub []byte) error {
					authedCh <- (len(pub) == 32)
					return nil
				})
			}(c)
		}
	}()

	// 1. Active probe without token must receive SNI donor response
	probeConn, err := net.DialTimeout("tcp", ghostLn.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = probeConn.Write([]byte("GET / HTTP/1.1\r\nHost: www.microsoft.com\r\n\r\n"))
	resp, _ := io.ReadAll(probeConn)
	_ = probeConn.Close()
	if !containsBytes(resp, []byte("DonorMock")) {
		t.Fatalf("active probe was not deflected to SNI donor, got: %q", string(resp))
	}

	// 2. Legitimate GHOST Outbound.DialContext must authenticate cleanly
	addr := ghostLn.Addr().(*net.TCPAddr)
	cfg := validTestConfig(t, "127.0.0.1", uint16(addr.Port))
	cfg.SNIDonors = []string{"www.microsoft.com"}
	ob, err := NewOutbound(context.Background(), nil, nil, "ghost-out", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ob.Type() != TypeName || ob.Tag() != "ghost-out" || len(ob.Network()) != 2 {
		t.Fatalf("unexpected outbound metadata: %s %s %v", ob.Type(), ob.Tag(), ob.Network())
	}

	conn, err := ob.DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("DialContext failed: %v", err)
	}
	_ = conn.Close()

	select {
	case ok := <-authedCh:
		if !ok {
			t.Fatal("authenticated callback received invalid pubkey")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for authenticated GHOST handshake")
	}

	pc, err := ob.ListenPacket(context.Background(), M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("ListenPacket failed: %v", err)
	}
	_ = pc.Close()
}

func containsBytes(haystack, needle []byte) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		match := true
		for j := range needle {
			if haystack[i+j] != needle[j] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
