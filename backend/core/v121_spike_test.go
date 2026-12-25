package core

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/probe"
)

func TestV121SpikeDetectionRecheckAndPolicies(t *testing.T) {
	cfg := probe.DefaultSettings()
	if cfg.SpikeAction != probe.SpikeActionRecheck || cfg.SpikeDeltaMs != 80 || cfg.SpikeRatio != 2.0 {
		t.Fatalf("unexpected spike defaults: %+v", cfg)
	}

	// Tiny absolute latency jump (5ms -> 12ms = x2.4 but only +7ms) must NOT trigger a false spike
	if det := probe.DetectPingSpike(5, 12, []int{12}, 0, cfg); det.Detected {
		t.Fatalf("tiny 5ms->12ms jump must not trigger spike: %+v", det)
	}

	// Genuine jump (50ms -> 185ms, +135ms) MUST trigger spike
	det := probe.DetectPingSpike(50, 185, []int{185}, 0, cfg)
	if !det.Detected || det.BaselineMs != 50 || det.PeakMs != 185 || det.DeltaMs != 135 {
		t.Fatalf("expected spike detection for 50->185ms, got %+v", det)
	}

	// Intra-probe jitter spike (median 60ms, one probe 210ms): recheck returning same healthy 60ms MUST recover!
	intra := probe.DetectPingSpike(0, 60, []int{55, 60, 210}, 72, cfg)
	if !intra.Detected || intra.Source != "intra_probe" || intra.PeakMs != 210 || intra.DeltaMs != 150 {
		t.Fatalf("expected intra-probe spike detection, got %+v", intra)
	}
	intraRec := probe.EvaluateSpikeRecheck(intra, 60, 60, true, cfg)
	if !intraRec.Recovered || intraRec.FinalMs != 60 {
		t.Fatalf("intra-probe spike with healthy recheck=60 must recover, got %+v", intraRec)
	}

	// Mode 1: Recheck recovers transient spike (185ms -> 56ms)
	var recheckCalls atomic.Int32
	baseRes := probe.QuickResult{
		LocationID: "loc-1",
		LatencyMs:  185,
		RawProbes:  []int{185},
		Status:     probe.QuickStatusOK,
	}
	opts := URLTestOptions{Timeout: time.Second, SpikeSettings: cfg}
	smoothed := applySpikePolicy(context.Background(), baseRes, 50, opts, func(ctx context.Context) (int, bool) {
		recheckCalls.Add(1)
		return 56, true
	})
	if recheckCalls.Load() != 1 {
		t.Fatalf("expected exactly 1 recheck call, got %d", recheckCalls.Load())
	}
	if !smoothed.SpikeDetected || !smoothed.SpikeRechecked || !smoothed.SpikeRecovered {
		t.Fatalf("expected smoothed recovered spike, got %+v", smoothed)
	}
	if smoothed.LatencyMs != 56 || smoothed.SpikePeakMs != 185 || smoothed.SpikePrevMs != 50 {
		t.Fatalf("unexpected smoothed spike numbers: %+v", smoothed)
	}

	// Mode 1b: Recheck confirms sustained spike (185ms -> 210ms)
	confirmed := applySpikePolicy(context.Background(), baseRes, 50, opts, func(ctx context.Context) (int, bool) {
		return 210, true
	})
	if !confirmed.SpikeDetected || !confirmed.SpikeRechecked || confirmed.SpikeRecovered {
		t.Fatalf("expected confirmed spike (SpikeRecovered=false), got %+v", confirmed)
	}
	if confirmed.LatencyMs != 210 || confirmed.SpikePeakMs != 210 {
		t.Fatalf("unexpected confirmed spike numbers: %+v", confirmed)
	}

	// Mode 2: mark_only MUST mark without running any recheck network request
	recheckCalls.Store(0)
	markCfg := cfg
	markCfg.SpikeAction = probe.SpikeActionMark
	marked := applySpikePolicy(context.Background(), baseRes, 50, URLTestOptions{Timeout: time.Second, SpikeSettings: markCfg}, func(ctx context.Context) (int, bool) {
		recheckCalls.Add(1)
		return 55, true
	})
	if recheckCalls.Load() != 0 {
		t.Fatalf("mark_only must NOT execute recheckFn, calls=%d", recheckCalls.Load())
	}
	if !marked.SpikeDetected || marked.SpikeRechecked || marked.LatencyMs != 185 {
		t.Fatalf("unexpected mark_only result: %+v", marked)
	}

	// Mode 3: off MUST not detect or recheck
	offCfg := cfg
	offCfg.SpikeAction = probe.SpikeActionOff
	ignored := applySpikePolicy(context.Background(), baseRes, 50, URLTestOptions{Timeout: time.Second, SpikeSettings: offCfg}, func(ctx context.Context) (int, bool) {
		recheckCalls.Add(1)
		return 55, true
	})
	if recheckCalls.Load() != 0 || ignored.SpikeDetected {
		t.Fatalf("off mode must skip spike detection completely: %+v", ignored)
	}

	// availability_only MUST skip spike detection/recheck
	availRes := baseRes
	availRes.AvailabilityOnly = true
	availOut := applySpikePolicy(context.Background(), availRes, 50, opts, func(ctx context.Context) (int, bool) {
		recheckCalls.Add(1)
		return 55, true
	})
	if recheckCalls.Load() != 0 || availOut.SpikeDetected {
		t.Fatalf("availability_only must skip spike logic: %+v", availOut)
	}
}

func TestV121SpikeSettingsCatalogAndDPAPIPersistence(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v121_spike_store.json")
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}
	cat := svc.GetSpikeActionCatalog()
	if len(cat) != 3 || cat[0].ID != probe.SpikeActionRecheck || !cat[0].Recommended {
		t.Fatalf("unexpected spike catalog: %+v", cat)
	}
	cfg := svc.GetProbeSettings()
	cfg.SpikeAction = probe.SpikeActionMark
	cfg.SpikeDeltaMs = 150
	cfg.SpikeRatio = 3.0
	svc.UpdateProbeSettings(cfg)

	svc2 := NewCoreService(nil)
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	got := svc2.GetProbeSettings()
	if got.SpikeAction != probe.SpikeActionMark || got.SpikeDeltaMs != 150 || got.SpikeRatio != 3.0 {
		t.Fatalf("spike settings did not persist across DPAPI reload: %+v", got)
	}
}
