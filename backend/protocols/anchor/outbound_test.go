package anchor

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"flag"
	"io"
	"math/rand"
	"net"
	"testing"
	"time"

	"github.com/sagernet/sing-box/adapter/outbound"
	M "github.com/sagernet/sing/common/metadata"
)

func TestAnchorConfigAndFlags(t *testing.T) {
	var cfg Config
	fs := flag.NewFlagSet("anchor", flag.ContinueOnError)
	cfg.RegisterFlags(fs)
	if err := fs.Parse([]string{"--seed=55", "--budget-padding=0.05", "--battery-mode=true"}); err != nil {
		t.Fatal(err)
	}
	if cfg.Seed != 55 || cfg.BudgetPadding != 0.05 || !cfg.EffectiveBatterySaver() {
		t.Fatalf("unexpected flags: %+v", cfg)
	}
	cfg.BatteryMode = false
	cfg.BatteryPercent = 15
	if !cfg.EffectiveBatterySaver() {
		t.Fatal("expected EffectiveBatterySaver true when battery < 20%")
	}

	if err := cfg.NormalizeAndValidate(); err == nil {
		t.Fatal("expected missing server error")
	}
	cfg.Server = "127.0.0.1"
	cfg.Transport = "ftp"
	if err := cfg.NormalizeAndValidate(); err == nil {
		t.Fatal("expected unsupported transport error")
	}
	cfg.Transport = "tcp"
	cfg.BudgetPadding = 0.5
	if err := cfg.NormalizeAndValidate(); err == nil {
		t.Fatal("expected budget overflow error")
	}
	cfg.BudgetPadding = 0.06
	cfg.ServerPublicKey = "bad"
	if err := cfg.NormalizeAndValidate(); err == nil {
		t.Fatal("expected invalid pubkey error")
	}
}

func TestAnchorStateMachineCompleteness(t *testing.T) {
	sm := NewStateMachine()
	if s, err := sm.Step(OutcomeTimeout, ""); err != nil || s != StateIdle {
		t.Fatalf("IDLE timeout should stay IDLE, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateHandshake {
		t.Fatalf("expected HANDSHAKE, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateActive {
		t.Fatalf("expected ACTIVE, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeMigrate, ""); err != nil || s != StateMigrating {
		t.Fatalf("expected MIGRATING, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateActive {
		t.Fatalf("expected ACTIVE after migrate, got %s %v", s, err)
	}
	// Migrate timeout -> RESUMING -> error (first retry -> HANDSHAKE) -> timeout -> FAILED -> reset -> IDLE
	_, _ = sm.Step(OutcomeMigrate, "")
	if s, err := sm.Step(OutcomeTimeout, "mig timeout"); err != nil || s != StateResuming {
		t.Fatalf("expected RESUMING, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeError, "ticket expired"); err != nil || s != StateHandshake {
		t.Fatalf("expected fallback HANDSHAKE on first resume error, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeTimeout, "hs timeout"); err != nil || s != StateFailed || sm.LastError() != "hs timeout" {
		t.Fatalf("expected FAILED, got %s %q %v", s, sm.LastError(), err)
	}
	if s, err := sm.Step(OutcomeReset, ""); err != nil || s != StateIdle {
		t.Fatalf("expected IDLE after reset, got %s %v", s, err)
	}
}

func TestAnchorOutboundAndClosedPortDefense(t *testing.T) {
	reg := outbound.NewRegistry()
	RegisterOutbound(reg)
	if _, ok := reg.CreateOptions(TypeName); !ok {
		t.Fatalf("expected %s registered", TypeName)
	}

	rng := rand.New(rand.NewSource(88))
	srvStatic, _ := ecdh.X25519().GenerateKey(rng)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	authedCh := make(chan bool, 1)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				_ = HandleClosedPortConnection(conn, srvStatic, time.Now().UTC().Unix(), [8]byte{1, 2, 3, 4, 5, 6, 7, 8}, func(c net.Conn, s *TransportSession) error {
					authedCh <- (s != nil)
					return nil
				})
			}(c)
		}
	}()

	// 1. Active probe without Noise_NK key must receive ZERO bytes
	probe, err := net.DialTimeout("tcp", ln.Addr().String(), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = probe.Write([]byte("GET / HTTP/1.1\r\nHost: example.com\r\n\r\n"))
	got, _ := io.ReadAll(probe)
	_ = probe.Close()
	if len(got) != 0 {
		t.Fatalf("closed-port defense violated: server sent %d bytes to active probe", len(got))
	}

	// 2. Real ANCHOR Outbound.DialContext succeeds
	addr := ln.Addr().(*net.TCPAddr)
	cfg := Config{
		Server:          "127.0.0.1",
		ServerPort:      uint16(addr.Port),
		ServerPublicKey: base64.RawURLEncoding.EncodeToString(srvStatic.PublicKey().Bytes()),
		Transport:       "tcp",
		Seed:            42,
		BudgetPadding:   0.06,
	}
	ob, err := NewOutbound(context.Background(), nil, nil, "anchor-out", cfg)
	if err != nil {
		t.Fatal(err)
	}
	if ob.Type() != TypeName || ob.Tag() != "anchor-out" {
		t.Fatalf("unexpected outbound meta: %s %s", ob.Type(), ob.Tag())
	}
	conn, err := ob.DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("DialContext failed: %v", err)
	}
	_ = conn.Close()

	select {
	case ok := <-authedCh:
		if !ok {
			t.Fatal("expected authenticated session")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for ANCHOR handshake")
	}

	pc, err := ob.ListenPacket(context.Background(), M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatal(err)
	}
	_ = pc.Close()
}
