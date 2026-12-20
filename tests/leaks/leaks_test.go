package leaks_test

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"math/rand"
	"testing"

	"valtis-next/backend/core"
	"valtis-next/backend/leaks"
	"valtis-next/backend/state"
)

// TestEndToEndDNSLeakTriggersFailClosedDisconnect simulates a DNS query bypassing the VPN tunnel
// right after connection and verifies that the client aborts fail-closed back to IDLE.
func TestEndToEndDNSLeakTriggersFailClosedDisconnect(t *testing.T) {
	stSvc := state.NewStateService()
	eng := core.NewSingBoxEngine(stSvc)
	coreSvc := core.NewCoreService(eng)
	cfg := coreSvc.GetSettings()
	cfg.Mode = "proxy"
	cfg.MixedPort = 29681
	cfg.KillSwitch = false
	coreSvc.UpdateSettings(cfg)

	guard := leaks.NewGuard(leaks.DefaultPolicy())
	// Simulate an ISP DNS resolver answering outside the tunnel!
	guard.SetDNSProbe(func(_ context.Context) (string, bool, error) {
		return "195.208.4.1", false, nil
	})

	// Attach fail-closed DNS leak guard directly to SingBoxEngine StateConnected transition
	eng.AddStateHook(func(st state.ConnectionState, _ core.RuntimeConfig) error {
		if st == state.StateConnecting {
			_, err := guard.Evaluate(context.Background(), true)
			return err
		}
		return nil
	})

	k, _ := ecdh.X25519().GenerateKey(rand.New(rand.NewSource(42)))
	pub := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	uri := "valtis-aegis://11111111-2222-3333-4444-555555555555@127.0.0.1:443?pbk=" + pub + "&psk=" + psk + "&seed=42&gear=vision-reality#DE-LeakTest"

	_, err := coreSvc.StartProfile(uri)
	if !errors.Is(err, leaks.ErrDNSLeakDetected) {
		t.Fatalf("expected fail-closed ErrDNSLeakDetected on StartProfile, got %v", err)
	}
	st, err := coreSvc.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if st.State != state.StateIdle {
		t.Fatalf("FAIL-CLOSED VIOLATION: state=%s after DNS leak (must be IDLE)", st.State)
	}
}
