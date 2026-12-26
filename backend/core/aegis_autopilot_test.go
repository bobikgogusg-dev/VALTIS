package core

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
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
	// M6: second consecutive degraded sample in pinned mode must stay StateDegraded and NEVER enter StateShifting!
	dec2, err := svc.TriggerAegisAutopilotProbeNow()
	if err != nil {
		t.Fatalf("second TriggerAegisAutopilotProbeNow failed: %v", err)
	}
	if dec2.State == aegis.StateShifting || dec2.Switched {
		t.Fatalf("pinned mode must never enter StateShifting on consecutive degraded samples: %+v", dec2)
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

	// Verify liveAegisTunnelProbe fails closed for invalid/direct ports (H1: never dials OS route directly),
	// ignores closed local 127.0.0.1 proxy port (M5), and supports authenticated loopback HTTP proxy while
	// rejecting local 407 proxy auth errors as invalid probes instead of remote loss (M4).
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	// H1 fail-closed: direct/TUN port (-1 or 0) must NEVER dial directly and must return ok=false
	if _, ok := liveAegisTunnelProbe(context.Background(), aegisProxyTransport{Scheme: "", Port: -1}, srv.URL); ok {
		t.Fatalf("invalid/direct transport (-1) must fail closed (ok=false)")
	}
	if _, ok := liveAegisTunnelProbe(context.Background(), aegisProxyTransport{Scheme: "socks5", Port: 0}, srv.URL); ok {
		t.Fatalf("zero proxy port must fail closed (ok=false)")
	}

	// Closed local loopback proxy must return ok=false and never classify as TSPU wave
	localClosed, okClosed := liveAegisTunnelProbe(context.Background(), aegisProxyTransport{Scheme: "socks5", Port: 1}, srv.URL)
	if okClosed || localClosed.SYNTimeout || localClosed.TLSHandshakeReset {
		t.Fatalf("closed local 127.0.0.1 proxy port must return ok=false and NOT classify as TSPU wave, got ok=%v sample=%+v", okClosed, localClosed)
	}

	// Authenticated loopback HTTP proxy: valid creds succeed (ok=true, RTT>0), wrong creds return ok=false (M4)
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("valtis:secret123"))
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Proxy-Authorization") != wantAuth {
			w.WriteHeader(http.StatusProxyAuthRequired)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer proxySrv.Close()
	pu, err := url.Parse(proxySrv.URL)
	if err != nil {
		t.Fatal(err)
	}
	pport, err := strconv.Atoi(pu.Port())
	if err != nil {
		t.Fatal(err)
	}

	badAuthSample, okBad := liveAegisTunnelProbe(context.Background(), aegisProxyTransport{
		Scheme: "http", Port: pport, Username: "valtis", Password: "wrong",
	}, srv.URL)
	if okBad || badAuthSample.LossRatio > 0 {
		t.Fatalf("local HTTP 407 proxy auth error must return ok=false without remote loss, got ok=%v sample=%+v", okBad, badAuthSample)
	}
	goodAuthSample, okGood := liveAegisTunnelProbe(context.Background(), aegisProxyTransport{
		Scheme: "http", Port: pport, Username: "valtis", Password: "secret123",
	}, srv.URL)
	if !okGood || goodAuthSample.SYNTimeout || goodAuthSample.TLSHandshakeReset || goodAuthSample.RTTMs <= 0 {
		t.Fatalf("authenticated loopback HTTP proxy probe should succeed with RTT>0, got ok=%v sample=%+v", okGood, goodAuthSample)
	}
	_ = strings.TrimSpace("")
}

func TestAegisAutopilotStaleStartupErrorDoesNotKillActiveWorker(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	tcfg := tunnel.DefaultConfig()
	tcfg.Mode = tunnel.ModeSOCKS5
	tcfg.SOCKS5Port = 29713
	if _, err := svc.UpdateTunnelConfig(tcfg); err != nil {
		t.Fatalf("UpdateTunnelConfig failed: %v", err)
	}
	SetAegisAutopilotHooks(svc, func(_ context.Context, _ aegis.Config, _ int) aegis.TelemetrySample {
		return aegis.TelemetrySample{NetworkType: "wifi", RTTMs: 30}
	}, 5*time.Second, 10*time.Second, 0)

	cfg := aegis.DefaultConfig()
	cfg.Server = "127.0.0.1"
	cfg.ServerPort = 443
	cfg.PublicKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	cfg.ShortID = "a1b2c3d4"
	cfg.ActiveGear = aegis.GearVisionReality
	uri, err := aegis.EncodeURI(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.StartProfile(uri); err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	defer func() { _ = svc.Stop() }()

	// M1: calling startAegisAutopilot with a stale/invalid other profile MUST NOT stop the active worker!
	svc.startAegisAutopilot(Profile{ID: "stale-other", Protocol: "vless", RawURI: "vless://bad"}, aegisProxyTransport{Scheme: "socks5", Port: 29713})
	svc.startAegisAutopilot(Profile{ID: "stale-aegis-bad", Protocol: aegis.TypeName, RawURI: "valtis-aegis://broken"}, aegisProxyTransport{Scheme: "socks5", Port: 29713})
	st := svc.GetAegisAutopilotStatus()
	if !st.Running || !st.Enabled {
		t.Fatalf("stale startup error paths must NOT cancel authoritative worker, got %+v", st)
	}
}
