//go:build windows

package winplatform

import (
	"crypto/ecdh"
	"encoding/base64"
	"errors"
	"math/rand"
	"reflect"
	"testing"

	"golang.org/x/sys/windows"

	"valtis-next/backend/core"
	"valtis-next/backend/state"
)

type spyFirewallBackend struct {
	ops        []string
	installErr error
	removeErr  error
}

func (s *spyFirewallBackend) InstallKillSwitch(allowedServerIP, tunInterface string) error {
	s.ops = append(s.ops, "add:"+allowedServerIP+":"+tunInterface)
	return s.installErr
}

func (s *spyFirewallBackend) RemoveKillSwitch() error {
	s.ops = append(s.ops, "delete")
	return s.removeErr
}

func testAegisURI(t *testing.T) string {
	t.Helper()
	k, _ := ecdh.X25519().GenerateKey(rand.New(rand.NewSource(42)))
	pub := base64.RawURLEncoding.EncodeToString(k.PublicKey().Bytes())
	psk := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
	return "valtis-aegis://11111111-2222-3333-4444-555555555555@127.0.0.1:443?pbk=" + pub + "&psk=" + psk + "&seed=42&gear=vision-reality#DE-WFP"
}

func TestWFPOrderAddOnConnectDeleteOnDisconnect(t *testing.T) {
	coreSvc := core.NewCoreService(core.NewSingBoxEngine(state.NewStateService()))
	cfg := coreSvc.GetSettings()
	cfg.Mode = "proxy"
	cfg.MixedPort = 29301
	cfg.KillSwitch = true
	coreSvc.UpdateSettings(cfg)

	spy := &spyFirewallBackend{}
	pm := NewPlatformManager(coreSvc, spy)

	if _, err := coreSvc.StartProfile(testAegisURI(t)); err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	if !pm.KillSwitch().IsActive() {
		t.Fatal("expected kill switch active after connect")
	}
	if err := coreSvc.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if pm.KillSwitch().IsActive() {
		t.Fatal("expected kill switch inactive after stop")
	}

	wantOps := []string{"add:127.0.0.1:valtis-tun0", "delete"}
	if !reflect.DeepEqual(spy.ops, wantOps) {
		t.Fatalf("WFP operation order mismatch: got %v, want %v", spy.ops, wantOps)
	}
}

func TestWFPFailClosedWhenFilterInstallFails(t *testing.T) {
	coreSvc := core.NewCoreService(core.NewSingBoxEngine(state.NewStateService()))
	cfg := coreSvc.GetSettings()
	cfg.Mode = "proxy"
	cfg.MixedPort = 29302
	cfg.KillSwitch = true
	coreSvc.UpdateSettings(cfg)

	spy := &spyFirewallBackend{installErr: ErrElevationRequired}
	pm := NewPlatformManager(coreSvc, spy)

	_, err := coreSvc.StartProfile(testAegisURI(t))
	if err == nil {
		t.Fatal("expected fail-closed error when WFP filter installation fails")
	}
	st, err := coreSvc.GetState()
	if err != nil {
		t.Fatal(err)
	}
	if st.State == state.StateConnected {
		t.Fatalf("FAIL-CLOSED VIOLATION: entered CONNECTED despite WFP failure (state=%s)", st.State)
	}
	if st.State != state.StateIdle {
		t.Fatalf("expected IDLE after fail-closed rejection, got %s", st.State)
	}
	if st.LastError == "" {
		t.Fatal("expected explicit WFP error surfaced in CoreService.GetState().LastError")
	}
	if pm.KillSwitch().IsActive() {
		t.Fatal("kill switch must remain inactive after failed install")
	}

	// Verify resume error increments FalseTriggerCount safely
	spy2 := &spyFirewallBackend{}
	km := NewKillSwitchManager(spy2)
	if err := km.Enable("1.1.1.1", ""); err != nil {
		t.Fatal(err)
	}
	km.SuspendForSleep()
	spy2.installErr = errors.New("wfp resume denied")
	if err := km.ResumeFromWake(); err == nil {
		t.Fatal("expected resume error")
	}
	if km.FalseTriggerCount() != 1 {
		t.Fatalf("expected FalseTriggerCount=1, got %d", km.FalseTriggerCount())
	}
}

func TestWFPRealBackendAndServiceHelpers(t *testing.T) {
	// DefaultServiceConfig and non-elevated Install/Uninstall checks
	sc := DefaultServiceConfig()
	if sc.Name != WindowsServiceName {
		t.Fatalf("unexpected service name: %q", sc.Name)
	}
	_ = IsRunningAsWindowsService()

	// Real WFP backend refuses unprivileged execution cleanly (never silent no-op)
	realWFP := NewWFPFirewallBackend()
	if !IsElevated() {
		if err := realWFP.InstallKillSwitch("1.1.1.1", "valtis-tun0"); !errors.Is(err, ErrElevationRequired) {
			t.Fatalf("expected ErrElevationRequired when not elevated, got %v", err)
		}
		if err := InstallWindowsService(sc); !errors.Is(err, ErrElevationRequired) {
			t.Fatalf("expected ErrElevationRequired on InstallWindowsService, got %v", err)
		}
		if err := UninstallWindowsService(sc.Name); !errors.Is(err, ErrElevationRequired) {
			t.Fatalf("expected ErrElevationRequired on UninstallWindowsService, got %v", err)
		}
	}
	if err := realWFP.RemoveKillSwitch(); err != nil {
		t.Fatalf("RemoveKillSwitch on closed handle failed: %v", err)
	}

	// Verify helper IPv4 conversion and interface lookup
	if v := resolveIPv4Uint32("127.0.0.1"); v != 0x7f000001 {
		t.Fatalf("resolveIPv4Uint32(127.0.0.1) = 0x%x, want 0x7f000001", v)
	}
	if v := resolveIPv4Uint32(""); v != 0 {
		t.Fatalf("expected 0 for empty ip, got 0x%x", v)
	}
	if _, ok := lookupInterfaceLUID("nonexistent-valtis-iface-999"); ok {
		t.Fatal("expected false for nonexistent interface")
	}
	if _, ok := lookupInterfaceLUID(""); ok {
		t.Fatal("expected false for empty interface")
	}
	// NewKillSwitchManager(nil) defaults to real WFP backend
	km := NewKillSwitchManager(nil)
	if !IsElevated() {
		if err := km.Enable("1.1.1.1", "valtis-tun0"); !errors.Is(err, ErrElevationRequired) {
			t.Fatalf("expected nil-backend manager to fail with ErrElevationRequired, got %v", err)
		}
	}

	// Verify dev flag selector helper
	devFW := NewFirewallBackend(true)
	if err := devFW.InstallKillSwitch("1.1.1.1", "valtis-tun0"); err != nil {
		t.Fatalf("dev firewall install failed: %v", err)
	}
	if err := devFW.RemoveKillSwitch(); err != nil {
		t.Fatalf("dev firewall remove failed: %v", err)
	}
	_ = NewFirewallBackend(false)
}

func TestWFPFilterAssemblyAndRollback(t *testing.T) {
	var nextID uint64 = 100
	var added, deleted []uint64
	var subAdded, subDeleted, closed bool
	var failOnFilter int

	w := &WFPFirewallBackend{
		api: wfpAPI{
			isElevated: func() bool { return true },
			engineOpen: func(_ *fwpmSession0) (uintptr, uint32) { return 0xCAFE, 0 },
			engineClose: func(_ uintptr) {
				closed = true
			},
			subLayerAdd: func(_ uintptr, _ *fwpmSubLayer0) uint32 {
				subAdded = true
				return 0
			},
			subLayerDelete: func(_ uintptr, _ *windows.GUID) {
				subDeleted = true
			},
			filterAdd: func(_ uintptr, _ *fwpmFilter0) (uint64, uint32) {
				if failOnFilter > 0 && len(added)+1 == failOnFilter {
					return 0, 0x80320001
				}
				nextID++
				added = append(added, nextID)
				return nextID, 0
			},
			filterDelete: func(_ uintptr, id uint64) {
				deleted = append(deleted, id)
			},
			lookupLUID: func(_ string) (uint64, bool) { return 0x12345678, true },
		},
	}

	// Full install: 4 loopback + 1 VPN server V4 + 2 TUN LUID + 2 block V4/V6 = 9 filters
	// (RFC1918 local-router DNS permits are intentionally omitted to block plaintext LAN DNS leaks).
	if err := w.InstallKillSwitch("198.51.100.10", "valtis-tun0"); err != nil {
		t.Fatalf("InstallKillSwitch failed: %v", err)
	}
	if !subAdded || len(added) != 9 || w.ActiveFilterCount() != 9 {
		t.Fatalf("expected sublayer + 9 WFP filters, got sub=%v count=%d active=%d", subAdded, len(added), w.ActiveFilterCount())
	}
	// Re-install with IPv6 endpoint triggers clean replacement (9 filters: V6 endpoint instead of V4)
	if err := w.InstallKillSwitch("2001:db8::1", "valtis-tun0"); err != nil {
		t.Fatalf("re-InstallKillSwitch (IPv6) failed: %v", err)
	}
	if err := w.RemoveKillSwitch(); err != nil {
		t.Fatalf("RemoveKillSwitch failed: %v", err)
	}
	if !subDeleted || !closed || len(deleted) != 18 {
		t.Fatalf("expected clean delete of all 18 filters + sublayer + engine close, got del=%d subDel=%v closed=%v", len(deleted), subDeleted, closed)
	}

	// Test every partial filter rollback (1..9)
	for fIdx := 1; fIdx <= 9; fIdx++ {
		added = nil
		deleted = nil
		closed = false
		failOnFilter = fIdx
		if err := w.InstallKillSwitch("198.51.100.12", "valtis-tun0"); err == nil {
			t.Fatalf("expected error when filter %d fails", fIdx)
		}
		if !closed || len(deleted) != fIdx-1 {
			t.Fatalf("filter %d rollback mismatch: got del=%d want=%d closed=%v", fIdx, len(deleted), fIdx-1, closed)
		}
	}
	// Also test IPv6 server filter failure rollback (filter #5 on IPv6 endpoint)
	added = nil
	deleted = nil
	closed = false
	failOnFilter = 5
	if err := w.InstallKillSwitch("2001:db8::2", "valtis-tun0"); err == nil {
		t.Fatal("expected error when IPv6 server filter fails")
	}
	if !closed || len(deleted) != 4 {
		t.Fatalf("IPv6 rollback mismatch: got del=%d want=4 closed=%v", len(deleted), closed)
	}

	failOnFilter = 0
	w.api.subLayerAdd = func(_ uintptr, _ *fwpmSubLayer0) uint32 { return 0x80320002 }
	if err := w.InstallKillSwitch("198.51.100.12", "valtis-tun0"); err == nil {
		t.Fatal("expected subLayerAdd error")
	}
	w.api.engineOpen = func(_ *fwpmSession0) (uintptr, uint32) { return 0, 0x80320003 }
	if err := w.InstallKillSwitch("198.51.100.12", "valtis-tun0"); err == nil {
		t.Fatal("expected engineOpen error")
	}
}

func TestWFPFailClosedWhenTUNAdapterMissing(t *testing.T) {
	var nextID uint64 = 500
	var added, deleted []uint64
	var sawBlockAll, closed bool

	w := &WFPFirewallBackend{
		luidRetries: 0,
		api: wfpAPI{
			isElevated:     func() bool { return true },
			engineOpen:     func(_ *fwpmSession0) (uintptr, uint32) { return 0xBEEF, 0 },
			engineClose:    func(_ uintptr) { closed = true },
			subLayerAdd:    func(_ uintptr, _ *fwpmSubLayer0) uint32 { return 0 },
			subLayerDelete: func(_ uintptr, _ *windows.GUID) {},
			filterAdd: func(_ uintptr, f *fwpmFilter0) (uint64, uint32) {
				if f != nil && f.Action.Type == fwpActionBlock {
					sawBlockAll = true
				}
				nextID++
				added = append(added, nextID)
				return nextID, 0
			},
			filterDelete: func(_ uintptr, id uint64) { deleted = append(deleted, id) },
			lookupLUID:   func(_ string) (uint64, bool) { return 0, false },
		},
	}

	err := w.InstallKillSwitch("198.51.100.12", "valtis-tun0")
	if err == nil {
		t.Fatal("expected fail-closed error when requested TUN adapter LUID is missing")
	}
	if sawBlockAll {
		t.Fatal("FAIL-CLOSED VIOLATION: BLOCK-ALL filter was installed without permitting TUN adapter")
	}
	// Pre-resolving TUN LUID before touching WFP means zero filters added and zero sessions opened (or full rollback if opened).
	if (len(added) > 0 && (!closed || len(deleted) != len(added))) || w.ActiveFilterCount() != 0 {
		t.Fatalf("expected clean fail-closed abort on missing TUN LUID: added=%d deleted=%d closed=%v active=%d",
			len(added), len(deleted), closed, w.ActiveFilterCount())
	}
}

func TestWFPMultiHopPermitsChainEntryIP(t *testing.T) {
	spy := &spyFirewallBackend{}
	pm := NewPlatformManager(nil, spy)
	cfg := core.RuntimeConfig{
		Profile:    core.Profile{Address: "203.0.113.99"},
		KillSwitch: true,
		ChainEntryOutbound: map[string]any{
			"type":   "vless",
			"tag":    "chain-entry",
			"server": "198.51.100.55",
		},
		Inbounds: []map[string]any{
			{"type": "tun", "interface_name": "valtis-tun0"},
		},
	}
	if err := pm.onCoreStateChange(state.StateConnecting, cfg); err != nil {
		t.Fatalf("onCoreStateChange failed: %v", err)
	}
	want := []string{"add:198.51.100.55:valtis-tun0"}
	if !reflect.DeepEqual(spy.ops, want) {
		t.Fatalf("Multi-Hop WFP must permit ChainEntryOutbound server IP: got %v, want %v", spy.ops, want)
	}
}

func TestClampWindowToWorkAreaAcrossResolutionsAndDPI(t *testing.T) {
	cases := []struct {
		name         string
		workW, workH int
	}{
		{"1280x720@100%", 1280, 680},
		{"1366x768@125%", 1093, 574},
		{"1920x1080@150%", 1280, 680},
		{"2560x1440@150%", 1707, 912},
		{"3840x2160@200%", 1920, 1032},
		{"compact-700x500", 700, 500},
	}
	for _, tc := range cases {
		w, h, minW, minH := clampWindowToWorkArea(tc.workW, tc.workH, 1100, 720, 680, 480)
		if w > tc.workW || h > tc.workH {
			t.Fatalf("%s: window %dx%d exceeds work area %dx%d", tc.name, w, h, tc.workW, tc.workH)
		}
		if minW > w || minH > h {
			t.Fatalf("%s: min size %dx%d exceeds initial window %dx%d", tc.name, minW, minH, w, h)
		}
	}
}
