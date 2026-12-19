package apex

import (
	"context"
	"errors"
	"flag"
	"net"
	"testing"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
)

type stubChild struct {
	tag       string
	dialErr   error
	packetErr error
}

func (s *stubChild) Type() string           { return "stub" }
func (s *stubChild) Tag() string            { return s.tag }
func (s *stubChild) Network() []string      { return []string{N.NetworkTCP, N.NetworkUDP} }
func (s *stubChild) Dependencies() []string { return nil }
func (s *stubChild) DialContext(_ context.Context, _ string, _ M.Socksaddr) (net.Conn, error) {
	if s.dialErr != nil {
		return nil, s.dialErr
	}
	c1, c2 := net.Pipe()
	_ = c2.Close()
	return c1, nil
}
func (s *stubChild) ListenPacket(_ context.Context, _ M.Socksaddr) (net.PacketConn, error) {
	if s.packetErr != nil {
		return nil, s.packetErr
	}
	return net.ListenPacket("udp", "127.0.0.1:0")
}

var _ adapter.Outbound = (*stubChild)(nil)

func TestApexConfigFlagsAndValidation(t *testing.T) {
	var cfg Config
	fs := flag.NewFlagSet("apex", flag.ContinueOnError)
	cfg.RegisterFlags(fs)
	if err := fs.Parse([]string{"--seed=77", "--budget-padding=0.12", "--battery-mode=true"}); err != nil {
		t.Fatal(err)
	}
	if cfg.Seed != 77 || cfg.BudgetPadding != 0.12 || !cfg.BatteryMode {
		t.Fatalf("unexpected flags: %+v", cfg)
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		t.Fatal(err)
	}

	badMode := Config{Mode: "alien"}
	if err := badMode.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for invalid mode")
	}
	badPad := Config{BudgetPadding: 0.9}
	if err := badPad.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error for budget_padding > 0.15")
	}
	emptyCompat := Config{Mode: ModeCompat, Ladder: []string{"valtis-ghost"}}
	if err := emptyCompat.NormalizeAndValidate(); err == nil {
		t.Fatal("expected error when compat ladder has no standard transports")
	}
}

func TestApexStateMachineCompleteness(t *testing.T) {
	sm := NewStateMachine()
	if s, err := sm.Step(OutcomeTimeout, ""); err != nil || s != StateIdle {
		t.Fatalf("expected IDLE, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeSuccess, ""); err != nil || s != StateProbing {
		t.Fatalf("expected PROBING, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeTimeout, "probe timeout"); err != nil || s != StateSwitchWait {
		t.Fatalf("expected SWITCH_WAIT, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeLadderExhaust, "exhausted"); err != nil || s != StateCooldown {
		t.Fatalf("expected COOLDOWN, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeTimeout, "all blocked"); err != nil || s != StateFailed || sm.LastError() != "all blocked" {
		t.Fatalf("expected FAILED, got %s %q %v", s, sm.LastError(), err)
	}
	if s, err := sm.Step(OutcomeReset, ""); err != nil || s != StateIdle {
		t.Fatalf("expected IDLE after reset, got %s %v", s, err)
	}
	// COOLDOWN -> success -> PROBING -> success -> ACTIVE -> error -> SWITCH_WAIT -> error -> IDLE
	_, _ = sm.Step(OutcomeSuccess, "")
	_, _ = sm.Step(OutcomeSuccess, "")
	if s, err := sm.Step(OutcomeError, "fatal"); err != nil || s != StateSwitchWait {
		t.Fatalf("expected SWITCH_WAIT, got %s %v", s, err)
	}
	if s, err := sm.Step(OutcomeError, "disconnect"); err != nil || s != StateIdle {
		t.Fatalf("expected IDLE on disconnect, got %s %v", s, err)
	}
}

func TestApexOutboundDelegation(t *testing.T) {
	reg := outbound.NewRegistry()
	RegisterOutbound(reg)
	if _, ok := reg.CreateOptions(TypeName); !ok {
		t.Fatalf("expected %s registered", TypeName)
	}

	raw, err := NewOutbound(context.Background(), nil, nil, "apex-main", Config{Mode: ModeNative, Seed: 42})
	if err != nil {
		t.Fatal(err)
	}
	ob := raw.(*Outbound)
	if ob.Type() != TypeName || ob.Tag() != "apex-main" || len(ob.Dependencies()) != 5 {
		t.Fatalf("unexpected outbound meta: %s %s %v", ob.Type(), ob.Tag(), ob.Dependencies())
	}

	// Missing child error
	if _, err := ob.DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443")); err == nil {
		t.Fatal("expected error without attached child")
	}
	if _, err := ob.ListenPacket(context.Background(), M.ParseSocksaddr("1.1.1.1:443")); err == nil {
		t.Fatal("expected error without attached child")
	}

	// Attach working child
	ob.AttachChild("valtis-ghost", &stubChild{tag: "ghost"})
	conn, err := ob.DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("DialContext failed: %v", err)
	}
	_ = conn.Close()
	if ob.Controller().State() != StateActive {
		t.Fatalf("expected ACTIVE after successful dial, got %s", ob.Controller().State())
	}

	pc, err := ob.ListenPacket(context.Background(), M.ParseSocksaddr("1.1.1.1:443"))
	if err != nil {
		t.Fatalf("ListenPacket failed: %v", err)
	}
	_ = pc.Close()

	// Failing child propagates error into telemetry
	ob.AttachChild("valtis-ghost", &stubChild{tag: "ghost", dialErr: errors.New("rst"), packetErr: errors.New("udp drop")})
	if _, err := ob.DialContext(context.Background(), "tcp", M.ParseSocksaddr("1.1.1.1:443")); err == nil {
		t.Fatal("expected dial error")
	}
	if _, err := ob.ListenPacket(context.Background(), M.ParseSocksaddr("1.1.1.1:443")); err == nil {
		t.Fatal("expected packet error")
	}
}
