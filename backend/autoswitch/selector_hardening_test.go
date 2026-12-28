package autoswitch

import (
	"math"
	"testing"
	"time"

	"valtis-next/backend/probe"
)

func TestEvaluateDegradationFiltersBySubID(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	ctrl := NewController(Config{AutoSelect: true, SwitchMode: ModeSwitchPush, TriggerTimeoutSec: 1})
	ctrl.nowFn = func() time.Time { return now }

	cands := []Candidate{
		{ID: "sub1-cur", SubID: "sub-1", Name: "DE #1", Protocol: "vless", Health: probe.HealthRed, LatencyMs: -1, SuccessRatePct: 0},
		{ID: "sub2-fast", SubID: "sub-2", Name: "NL #1 Other Sub", Protocol: "vless", Health: probe.HealthGreen, LatencyMs: 12, SuccessRatePct: 100},
	}

	_ = ctrl.EvaluateDegradation("sub1-cur", probe.HealthRed, cands, "wifi")
	now = now.Add(2 * time.Second)
	dec := ctrl.EvaluateDegradation("sub1-cur", probe.HealthRed, cands, "wifi")
	if dec.ShouldSwitch || dec.TargetID == "sub2-fast" {
		t.Fatalf("09m2: EvaluateDegradation jumped across subscriptions to %+v", dec)
	}
}

func TestManualSelectionProtectedInSwitchPushAndPushModes(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	ctrl := NewController(Config{AutoSelect: true, SwitchMode: ModeSwitchPush, TriggerTimeoutSec: 1})
	ctrl.nowFn = func() time.Time { return now }
	ctrl.SetManualSelection(true)

	cands := []Candidate{
		{ID: "cur", SubID: "sub-1", Name: "Germany Manual", Protocol: "vless", Health: probe.HealthYellow, LatencyMs: 250, SuccessRatePct: 80},
		{ID: "alt", SubID: "sub-1", Name: "Sweden Alt", Protocol: "vless", Health: probe.HealthGreen, LatencyMs: 40, SuccessRatePct: 100},
	}

	_ = ctrl.EvaluateDegradation("cur", probe.HealthYellow, cands, "wifi")
	now = now.Add(2 * time.Second)
	dec := ctrl.EvaluateDegradation("cur", probe.HealthYellow, cands, "wifi")
	if dec.ShouldSwitch {
		t.Fatalf("09m1: manual selection MUST NOT auto-switch in switch_push mode, got %+v", dec)
	}
	if !dec.ShouldNotify {
		t.Fatalf("09m1: manual selection in switch_push should still notify user of degradation, got %+v", dec)
	}
}

func TestUntestedAndDeadNodesNeverBeatWorkingHighLatencyNodes(t *testing.T) {
	working450 := Candidate{
		ID: "work-450", SubID: "sub-1", Name: "US 450ms", Protocol: "vless",
		Health: probe.HealthYellow, LatencyMs: 450, JitterMs: 15, SuccessRatePct: 100,
	}
	untested := Candidate{
		ID: "untested", SubID: "sub-1", Name: "DE Untested", Protocol: "vless",
		Health: probe.HealthGreen, LatencyMs: 0, JitterMs: 0, SuccessRatePct: 0,
	}
	dead := Candidate{
		ID: "dead", SubID: "sub-1", Name: "FR Dead", Protocol: "vless",
		Health: probe.HealthGreen, LatencyMs: -1, JitterMs: 0, SuccessRatePct: 0,
	}

	if sDead := ScoreCandidate(dead, "wifi"); sDead != math.MaxFloat64 {
		t.Fatalf("09m4: dead node (LatencyMs=-1) must return MaxFloat64, got %v", sDead)
	}
	if ScoreCandidate(untested, "wifi") <= ScoreCandidate(working450, "wifi") {
		t.Fatalf("09m4: untested node (score=%v) MUST NOT beat verified working 450ms node (score=%v)",
			ScoreCandidate(untested, "wifi"), ScoreCandidate(working450, "wifi"))
	}
}
