//go:build windows

package winplatform

import (
	"crypto/ecdh"
	"encoding/base64"
	"math/rand"
	"testing"

	"valtis-next/backend/core"
	"valtis-next/backend/state"
)

func TestSleepWakeNoFalseKillSwitch(t *testing.T) {
	coreSvc := core.NewCoreService(core.NewSingBoxEngine(state.NewStateService()))
	cfg := coreSvc.GetSettings()
	cfg.Mode = "proxy"
	cfg.MixedPort = 29211
	cfg.KillSwitch = true
	coreSvc.UpdateSettings(cfg)

	pm := NewPlatformManager(coreSvc, &spyFirewallBackend{})

	k, _ := ecdh.X25519().GenerateKey(rand.New(rand.NewSource(42)))
	pub := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	uri := "valtis-aegis://11111111-2222-3333-4444-555555555555@127.0.0.1:443?pbk=" + pub + "&psk=" + psk + "&seed=42&gear=vision-reality#DE-Test"

	if _, err := coreSvc.StartProfile(uri); err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	if !pm.KillSwitch().IsActive() {
		t.Fatal("expected WFP kill switch active after connect")
	}

	// Simulate WM_POWERBROADCAST PBT_APMSUSPEND -> PBT_APMRESUMEAUTOMATIC
	pm.PowerWatcher().DispatchPowerEvent(0x0004)
	if !pm.KillSwitch().IsSuspended() {
		t.Fatal("expected kill switch in sleep grace mode during suspend")
	}
	pm.PowerWatcher().DispatchPowerEvent(0x0012)
	if pm.KillSwitch().IsSuspended() || !pm.KillSwitch().IsActive() {
		t.Fatal("expected kill switch cleanly restored on wake")
	}
	if pm.KillSwitch().FalseTriggerCount() != 0 {
		t.Fatalf("expected 0 false kill-switch triggers, got %d", pm.KillSwitch().FalseTriggerCount())
	}
	if pm.ReconnectCount() != 1 {
		t.Fatalf("expected 1 wake reconnect trigger, got %d", pm.ReconnectCount())
	}
	if len(pm.KillSwitch().Events()) < 3 {
		t.Fatalf("expected >=3 WFP lifecycle events, got %v", pm.KillSwitch().Events())
	}

	if err := pm.KillSwitch().Enable("", "valtis-tun0"); err == nil {
		t.Fatal("expected error for empty server ip in WFP Enable")
	}

	_ = coreSvc.Stop()
	pm.Stop()
	if pm.KillSwitch().IsActive() {
		t.Fatal("expected WFP kill switch disabled after Stop")
	}
	// Verify native PowerWatcher Start/Stop lifecycle without hanging
	if err := pm.Start(); err != nil {
		t.Fatalf("PowerWatcher Start failed: %v", err)
	}
	pm.Stop()
	// Idempotent disable on already-disabled kill switch
	if err := pm.KillSwitch().Disable(); err != nil {
		t.Fatalf("idempotent Disable failed: %v", err)
	}
}
