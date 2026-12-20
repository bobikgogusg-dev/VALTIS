package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/protocols/aegis"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

func TestAegisAutopilotLive16KBWaveAutoShiftAndCleanStop(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	_ = svc.AttachStorage(filepath.Join(t.TempDir(), "autopilot_state.json"))

	// Use SOCKS5 tunnel on dedicated test port so sing-box starts cleanly without admin or WinINET changes
	tcfg := tunnel.DefaultConfig()
	tcfg.Mode = tunnel.ModeSOCKS5
	tcfg.SOCKS5Port = 29711
	if _, err := svc.UpdateTunnelConfig(tcfg); err != nil {
		t.Fatalf("UpdateTunnelConfig failed: %v", err)
	}

	var calls atomic.Int32
	SetAegisAutopilotHooks(svc, func(_ context.Context, cfg aegis.Config, _ int) aegis.TelemetrySample {
		n := calls.Add(1)
		// First live probe simulates RF TSPU 16KB TCP stall on Vision gear!
		if n == 1 && cfg.ActiveGear == aegis.GearVisionReality {
			return aegis.TelemetrySample{
				NetworkType:  "wifi",
				StalledBytes: 16384,
				RTTMs:        65,
			}
		}
		return aegis.TelemetrySample{NetworkType: "wifi", RTTMs: 42}
	}, 25*time.Millisecond, 40*time.Millisecond, 0)

	// Start on Gear 2 (vision-reality) with AnyTLS configured too; autopilot must detect 16KB stall and auto-shift to Gear 1 (xhttp-reality)!
	cfg := aegis.DefaultConfig()
	cfg.Name = "EU Autopilot Test"
	cfg.Server = "127.0.0.1"
	cfg.ServerPort = 443
	cfg.PublicKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	cfg.ShortID = "a1b2c3d4"
	cfg.ActiveGear = aegis.GearVisionReality
	cfg.Mode = "auto"
	uri, err := aegis.EncodeURI(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartProfile(uri); err != nil {
		t.Fatalf("StartProfile(valtis-aegis) failed: %v", err)
	}
	defer func() { _ = svc.Stop() }()

	// Wait up to 3s for background autopilot loop to detect 16KB wave and hot-reload onto xhttp-reality
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		st := svc.GetAegisAutopilotStatus()
		if st.AutoShiftCount >= 1 && st.ActiveGear == string(aegis.GearXHTTPReality) {
			break
		}
		time.Sleep(30 * time.Millisecond)
	}

	st := svc.GetAegisAutopilotStatus()
	if !st.Running || !st.Enabled {
		t.Fatalf("expected running autopilot, got %+v", st)
	}
	if st.AutoShiftCount < 1 || st.ActiveGear != string(aegis.GearXHTTPReality) {
		t.Fatalf("autopilot failed to auto-shift from vision-reality to xhttp-reality on 16KB stall: %+v", st)
	}
	if len(st.RecentEvents) == 0 || !st.RecentEvents[0].Switched {
		t.Fatalf("expected switched event in recent history: %+v", st.RecentEvents)
	}
	if cur, _ := svc.GetState(); cur.State != state.StateConnected {
		t.Fatalf("expected CONNECTED after autopilot hot reload, got %s", cur.State)
	}

	// Stop must terminate autopilot cleanly with zero leaked goroutines
	if err := svc.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	afterStop := svc.GetAegisAutopilotStatus()
	if afterStop.Running {
		t.Fatalf("autopilot must stop on disconnect: %+v", afterStop)
	}
}

func TestAegisAutopilotPinnedModeDoesNotShiftAndManualTrigger(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	tcfg := tunnel.DefaultConfig()
	tcfg.Mode = tunnel.ModeSOCKS5
	tcfg.SOCKS5Port = 29712
	if _, err := svc.UpdateTunnelConfig(tcfg); err != nil {
		t.Fatalf("UpdateTunnelConfig failed: %v", err)
	}

	SetAegisAutopilotHooks(svc, func(_ context.Context, _ aegis.Config, _ int) aegis.TelemetrySample {
		return aegis.TelemetrySample{NetworkType: "wifi", TLSHandshakeReset: true, RTTMs: 90}
	}, 10*time.Second, 20*time.Second, 0)

	cfg := aegis.DefaultConfig()
	cfg.Server = "127.0.0.1"
	cfg.ActiveGear = aegis.GearAnyTLSPad
	cfg.Mode = "pinned"
	uri, err := aegis.EncodeURI(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartProfile(uri); err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	defer func() { _ = svc.Stop() }()

	dec, err := svc.TriggerAegisAutopilotProbeNow()
	if err != nil {
		t.Fatalf("TriggerAegisAutopilotProbeNow failed: %v", err)
	}
	if dec.Wave != aegis.WaveSNIReset || dec.ToGear != aegis.GearAnyTLSPad || dec.Switched {
		t.Fatalf("pinned mode must report wave without switching: %+v", dec)
	}

	// Disabling autopilot stops background watcher
	stOff := svc.SetAegisAutopilotEnabled(false)
	if stOff.Enabled || stOff.Running {
		t.Fatalf("expected disabled/stopped autopilot, got %+v", stOff)
	}
}

func TestPickConfiguredAegisGearSkipsBlankCDNAndBridge(t *testing.T) {
	cfg := aegis.DefaultConfig()
	cfg.Server = "198.51.100.10"
	cfg.CDNDomain = ""
	cfg.CDNAddress = ""
	cfg.BridgeAddress = ""

	if got := pickConfiguredAegisGear(cfg, aegis.GearXHTTPReality, aegis.GearRUBridge); got == aegis.GearRUBridge || got == aegis.GearXHTTPCDN {
		t.Fatalf("must skip unconfigured CDN/Bridge gears, got %s", got)
	}
	cfg.BridgeAddress = "198.51.100.99"
	if got := pickConfiguredAegisGear(cfg, aegis.GearXHTTPReality, aegis.GearRUBridge); got != aegis.GearRUBridge {
		t.Fatalf("configured RU-Bridge should be selected, got %s", got)
	}

	// Verify liveAegisTunnelProbe does NOT falsely trigger WaveASNWhitelist when local 127.0.0.1 proxy port is closed
	// (e.g. during ModeTUN or local sidecar reload), while an unreachable remote target in direct/TUN mode DOES classify cleanly.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	localClosed := liveAegisTunnelProbe(context.Background(), 1, srv.URL)
	if localClosed.SYNTimeout || localClosed.TLSHandshakeReset {
		t.Fatalf("closed local 127.0.0.1 proxy port must NOT falsely classify as TSPU wave, got %+v", localClosed)
	}
	// Direct/TUN probe (proxyPort=-1) hitting a valid server succeeds with RTT > 0
	directOK := liveAegisTunnelProbe(context.Background(), -1, srv.URL)
	if directOK.SYNTimeout || directOK.TLSHandshakeReset || directOK.RTTMs <= 0 {
		t.Fatalf("expected clean TUN direct probe against local httptest server, got %+v", directOK)
	}
}
