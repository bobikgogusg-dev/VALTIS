package apex

import (
	"bytes"
	"fmt"
	"testing"
	"time"
)

func TestApexDeterminismAndAntiProbingHysteresis(t *testing.T) {
	runScenario := func() []byte {
		ctrl, err := NewController(Config{Mode: ModeNative, Seed: 42, BudgetPadding: 0.10})
		if err != nil {
			t.Fatal(err)
		}
		var logBuf bytes.Buffer
		d0 := ctrl.Start(true)
		fmt.Fprintf(&logBuf, "start:%s->%s:%s\n", d0.FromTier, d0.ToTier, d0.State)

		// Single drop must NOT switch (anti-probing quorum K_fail >= 3)
		d1 := ctrl.ObserveTelemetry(DPIProfileSample{UDPSilentDrop: true})
		if d1.State != StateActive || d1.Switched {
			t.Fatalf("switched prematurely on single drop: %+v", d1)
		}
		d2 := ctrl.ObserveTelemetry(DPIProfileSample{UDPSilentDrop: true})
		if d2.State != StateActive || d2.Switched {
			t.Fatalf("switched prematurely on 2nd drop: %+v", d2)
		}
		// 3rd anomalous window hits quorum -> SWITCH_WAIT with deterministic dwell [1.5s..5.0s]
		d3 := ctrl.ObserveTelemetry(DPIProfileSample{UDPSilentDrop: true, TCPRstObserved: true, LossRatio: 0.4})
		if d3.State != StateSwitchWait || d3.Dwell < 1500*time.Millisecond || d3.Dwell > 5000*time.Millisecond {
			t.Fatalf("unexpected switch wait decision: %+v", d3)
		}
		tlvType, seq, flags, err := DecodeProbeTLV(d3.ProbeWire)
		if err != nil || tlvType != TLVProbeReq || seq != 1 || (flags&FlagUDPDrop) == 0 {
			t.Fatalf("DecodeProbeTLV mismatch: type=%d seq=%d flags=%d err=%v", tlvType, seq, flags, err)
		}
		fmt.Fprintf(&logBuf, "dwell1:%v:%x\n", d3.Dwell, d3.ProbeWire)

		// Complete dwell -> switch to valtis-anchor
		d4 := ctrl.CompleteDwell(true)
		if !d4.Switched || d4.ToTier != "valtis-anchor" || d4.State != StateActive {
			t.Fatalf("expected switch to valtis-anchor, got %+v", d4)
		}
		fmt.Fprintf(&logBuf, "sw1:%s->%s:%s\n", d4.FromTier, d4.ToTier, d4.State)

		// Walk remaining tiers down to cascade and cooldown
		for step := 0; step < 4; step++ {
			for k := 0; k < 3; k++ {
				ctrl.ObserveTelemetry(DPIProfileSample{HandshakeFailed: true, TCPRstObserved: true, UDPSilentDrop: true})
			}
			ds := ctrl.CompleteDwell(step < 3)
			fmt.Fprintf(&logBuf, "step%d:%s->%s:%s:%v\n", step, ds.FromTier, ds.ToTier, ds.State, ds.Dwell)
		}
		return logBuf.Bytes()
	}

	b1 := runScenario()
	b2 := runScenario()
	if !bytes.Equal(b1, b2) {
		t.Fatalf("APEX determinism failed for seed=42:\n--- run1 ---\n%s\n--- run2 ---\n%s", b1, b2)
	}
}

func TestApexCompatModeAndRecovery(t *testing.T) {
	ctrl, err := NewController(Config{
		Mode:   ModeCompat,
		Ladder: []string{"valtis-ghost", "valtis-anchor", "vless-reality", "hysteria2"},
		Seed:   42,
	})
	if err != nil {
		t.Fatal(err)
	}
	if ctrl.CurrentTier() != "vless-reality" {
		t.Fatalf("compat mode should start on vless-reality, got %s", ctrl.CurrentTier())
	}

	// Start failed -> enters SWITCH_WAIT -> healthy sample cancels switch cleanly
	dFail := ctrl.Start(false)
	if dFail.State != StateSwitchWait {
		t.Fatalf("expected SWITCH_WAIT on initial failure, got %s", dFail.State)
	}
	dRec := ctrl.ObserveTelemetry(DPIProfileSample{})
	if dRec.State != StateActive || dRec.Switched {
		t.Fatalf("expected recovery to ACTIVE, got %+v", dRec)
	}

	if _, _, _, err := DecodeProbeTLV([]byte{1, 2}); err == nil {
		t.Fatal("expected error for short probe tlv")
	}
	if _, _, _, err := DecodeProbeTLV([]byte{0x10, 0, 0, 0, 1, 0, 0, 99}); err == nil {
		t.Fatal("expected error for bad probe tlv length")
	}
}
