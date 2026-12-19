package autoswitch

import (
	"testing"
	"time"

	"valtis-next/backend/probe"
)

func TestAutoSelectBestByHealthLatencyJitterAndProtocol(t *testing.T) {
	ctrl := NewController(DefaultConfig())
	candidates := []Candidate{
		{ID: "dead", Name: "Dead", Protocol: "valtis-ghost", Health: probe.HealthRed, LatencyMs: 20, SuccessRatePct: 10, AutoDisabled: true},
		{ID: "slow", Name: "Slow", Protocol: "vless", Health: probe.HealthYellow, LatencyMs: 140, JitterMs: 20, SuccessRatePct: 85},
		{ID: "ghost-wifi", Name: "EU Wi-Fi", Protocol: "valtis-ghost", Health: probe.HealthGreen, LatencyMs: 42, JitterMs: 2, SuccessRatePct: 100},
		{ID: "anchor-mob", Name: "EU Mobile", Protocol: "valtis-anchor", Health: probe.HealthGreen, LatencyMs: 48, JitterMs: 1, SuccessRatePct: 100},
	}

	bestWiFi, ok := ctrl.SelectBest(candidates, "", "wifi")
	if !ok || bestWiFi.ID != "ghost-wifi" {
		t.Fatalf("expected ghost-wifi on Wi-Fi, got %+v", bestWiFi)
	}
	bestLTE, ok := ctrl.SelectBest(candidates, "", "lte")
	if !ok || bestLTE.ID != "anchor-mob" {
		t.Fatalf("expected anchor-mob on LTE, got %+v", bestLTE)
	}
}

func TestAutoSwitch4ModesTriggerTimeoutManualLockAndProviderLock(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	ctrl := NewController(Config{AutoSelect: true, SwitchMode: ModeSwitchPush, TriggerTimeoutSec: 5})
	ctrl.nowFn = func() time.Time { return now }

	cands := []Candidate{
		{ID: "cur", Name: "Cur", Protocol: "valtis-ghost", Health: probe.HealthYellow, LatencyMs: 250, SuccessRatePct: 80},
		{ID: "alt", Name: "Warsaw #2", Protocol: "valtis-ghost", Health: probe.HealthGreen, LatencyMs: 45, JitterMs: 2, SuccessRatePct: 100},
	}

	// First degraded observation -> pending timeout
	d1 := ctrl.EvaluateDegradation("cur", probe.HealthYellow, cands, "wifi")
	if d1.ShouldSwitch || d1.Reason != "trigger_timeout_pending" {
		t.Fatalf("expected trigger_timeout_pending, got %+v", d1)
	}

	// Advance 6s past 5s trigger -> switch + push
	now = now.Add(6 * time.Second)
	d2 := ctrl.EvaluateDegradation("cur", probe.HealthYellow, cands, "wifi")
	if !d2.ShouldSwitch || !d2.ShouldNotify || d2.TargetID != "alt" || ctrl.SwitchCount() != 1 {
		t.Fatalf("expected switch_push to alt, got %+v count=%d", d2, ctrl.SwitchCount())
	}

	// ModePush -> notify only, no switch
	_, _ = ctrl.UpdateConfig(Config{AutoSelect: true, SwitchMode: ModePush, TriggerTimeoutSec: 1})
	ctrl.SetManualSelection(false)
	_ = ctrl.EvaluateDegradation("cur", probe.HealthRed, cands, "wifi")
	now = now.Add(2 * time.Second)
	dPush := ctrl.EvaluateDegradation("cur", probe.HealthRed, cands, "wifi")
	if dPush.ShouldSwitch || !dPush.ShouldNotify || dPush.TargetID != "alt" {
		t.Fatalf("expected push-only, got %+v", dPush)
	}

	// ModeSwitch -> switch silently
	_, _ = ctrl.UpdateConfig(Config{AutoSelect: true, SwitchMode: ModeSwitch, TriggerTimeoutSec: 1})
	_ = ctrl.EvaluateDegradation("cur", probe.HealthRed, cands, "wifi")
	now = now.Add(2 * time.Second)
	dSilent := ctrl.EvaluateDegradation("cur", probe.HealthRed, cands, "wifi")
	if !dSilent.ShouldSwitch || dSilent.ShouldNotify {
		t.Fatalf("expected silent switch, got %+v", dSilent)
	}

	// Manual selection + ModeOff blocks switching
	_, _ = ctrl.UpdateConfig(Config{AutoSelect: false, SwitchMode: ModeOff, TriggerTimeoutSec: 1})
	ctrl.SetManualSelection(true)
	if !ctrl.IsManualSelection() {
		t.Fatalf("expected manual selection true")
	}
	dOff := ctrl.EvaluateDegradation("cur", probe.HealthRed, cands, "wifi")
	if dOff.ShouldSwitch || dOff.ShouldNotify {
		t.Fatalf("mode=off must block switch/notify, got %+v", dOff)
	}

	// Recovery to GREEN clears timer
	dGreen := ctrl.EvaluateDegradation("cur", probe.HealthGreen, cands, "wifi")
	if dGreen.ShouldSwitch {
		t.Fatalf("GREEN should not trigger switch")
	}

	// Provider lock prevents user update (Invariant #11/#14)
	ctrl.ApplyProviderPolicy(Config{AutoSelect: true, SwitchMode: ModeSwitch, TriggerTimeoutSec: 3}, true)
	if _, err := ctrl.UpdateConfig(Config{SwitchMode: ModeOff}); err == nil {
		t.Fatalf("expected provider lock error")
	}
	if ctrl.Config().TriggerTimeoutSec != 3 {
		t.Fatalf("expected locked trigger timeout 3")
	}
}
