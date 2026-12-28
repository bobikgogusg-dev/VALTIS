package tunnel

import (
	"errors"
	"net"
	"reflect"
	"runtime"
	"testing"
)

type memProxyStore struct {
	snap       ProxySnapshot
	writeCalls int
	failWrite  bool
}

func (m *memProxyStore) Read() (ProxySnapshot, error) { return m.snap, nil }
func (m *memProxyStore) Write(s ProxySnapshot) error {
	if m.failWrite {
		return errors.New("registry denied")
	}
	m.writeCalls++
	m.snap = s
	return nil
}

func TestModesMetadataParsingAndValidation(t *testing.T) {
	modes := AllModes()
	if len(modes) != 6 || len(AllModeIDs()) != 6 {
		t.Fatalf("expected 6 tunnel modes, got %d", len(modes))
	}
	for _, tc := range []struct {
		in   string
		want TunnelMode
	}{
		{"tun", ModeTUN},
		{"tproxy", ModeTProxy},
		{"socks5", ModeSOCKS5},
		{"socks", ModeSOCKS5},
		{"http", ModeHTTP},
		{"system_proxy", ModeSystemProxy},
		{"proxy", ModeSystemProxy},
		{"mixed", ModeMixed},
	} {
		got, err := ParseMode(tc.in)
		if err != nil || got != tc.want {
			t.Fatalf("ParseMode(%q) = (%q, %v), want %q", tc.in, got, err, tc.want)
		}
		if !IsValidMode(got) {
			t.Fatalf("expected valid mode %q", got)
		}
	}
	if _, err := ParseMode("invalid"); err == nil {
		t.Fatal("expected error for invalid mode")
	}

	// Config validation errors
	badCases := []TunnelConfig{
		{Mode: "bad"},
		{Mode: ModeSOCKS5, SOCKS5Port: 70000},
		{Mode: ModeHTTP, HTTPPort: -1},
		{Mode: ModeTProxy, TProxyPort: 99999},
		{Mode: ModeTUN, MTU: 100},
		{Mode: ModeMixed, Mixed: MixedOptions{}},
		{Mode: ModeMixed, SOCKS5Port: 8080, HTTPPort: 8080, Mixed: MixedOptions{EnableSOCKS5: true, EnableHTTP: true}},
	}
	for _, bad := range badCases {
		if err := bad.NormalizeAndValidate(); err == nil {
			t.Fatalf("expected validation error for %+v", bad)
		}
	}
}

func TestAllSixModesInboundsSystemProxyRestoreAndReload(t *testing.T) {
	store := &memProxyStore{
		snap: ProxySnapshot{Enable: 0, Server: "corp-proxy:3128", Override: "localhost"},
	}
	eng := NewEngine(t.TempDir(), store)
	eng.SetDetectors(
		func() []string { return nil }, // no TUN conflict
		func(string, int) error { return nil },
	)

	// 1. TUN mode
	cfg := DefaultConfig()
	cfg.Mode = ModeTUN
	if _, err := eng.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig TUN: %v", err)
	}
	eff, inb, err := eng.Prepare("", true)
	if err != nil || len(inb) != 1 || inb[0]["type"] != "tun" {
		t.Fatalf("TUN prepare mismatch: inb=%v err=%v", inb, err)
	}
	if err := eng.ApplyPostStart(eff, true); err != nil {
		t.Fatalf("TUN post-start: %v", err)
	}
	st := eng.Status()
	if !st.Active || !st.KillSwitchActive || st.KillSwitchSupport != KillSwitchFull {
		t.Fatalf("expected active TUN with full kill switch: %+v", st)
	}

	// 2. TProxy mode (partial kill switch + WFP spec)
	cfg.Mode = ModeTProxy
	cfg.TProxyPort = 1081
	if _, err := eng.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig TProxy: %v", err)
	}
	eff, inb, err = eng.Prepare("", true)
	if err != nil || len(inb) != 1 || inb[0]["tag"] != "tproxy-in" {
		t.Fatalf("TProxy prepare mismatch: %v %v", inb, err)
	}
	spec := BuildTProxyRedirectSpec(eff)
	wantUDP := runtime.GOOS != "darwin"
	if spec.ListenPort != 1081 || spec.RedirectUDP != wantUDP {
		t.Fatalf("unexpected TProxy spec (os=%s): %+v", runtime.GOOS, spec)
	}

	// 3. SOCKS5 with auth + AllowLAN
	cfg.Mode = ModeSOCKS5
	cfg.SOCKS5Port = 1080
	cfg.AllowLAN = true
	cfg.Username = "alice"
	cfg.Password = "secret"
	if _, err := eng.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig SOCKS5: %v", err)
	}
	eff, inb, err = eng.Prepare("", true)
	if err != nil || inb[0]["type"] != "socks" || inb[0]["listen"] != "0.0.0.0" || inb[0]["users"] == nil {
		t.Fatalf("SOCKS5 prepare mismatch: %+v %v", inb, err)
	}
	_ = eng.ApplyPostStart(eff, true)
	if eng.Status().KillSwitchActive || eng.Status().KillSwitchSupport != KillSwitchNone {
		t.Fatalf("SOCKS5 must NOT claim active kill switch: %+v", eng.Status())
	}

	// 4. HTTP proxy
	cfg.Mode = ModeHTTP
	cfg.AllowLAN = false
	cfg.HTTPPort = 8080
	_, _ = eng.UpdateConfig(cfg)
	eff, inb, err = eng.Prepare("", false)
	if err != nil || inb[0]["type"] != "http" || inb[0]["listen"] != "127.0.0.1" {
		t.Fatalf("HTTP prepare mismatch: %+v %v", inb, err)
	}

	// 5. System Proxy -> applies WinINET and restores exact pre-existing snapshot on Stop()!
	cfg.Mode = ModeSystemProxy
	cfg.HTTPPort = 8088
	_, _ = eng.UpdateConfig(cfg)
	eff, _, err = eng.Prepare("", false)
	if err != nil {
		t.Fatalf("SystemProxy prepare: %v", err)
	}
	if err := eng.ApplyPostStart(eff, false); err != nil {
		t.Fatalf("SystemProxy ApplyPostStart: %v", err)
	}
	if store.snap.Enable != 1 || store.snap.Server != "127.0.0.1:8088" {
		t.Fatalf("expected WinINET proxy applied, got %+v", store.snap)
	}
	if !eng.Status().SystemProxyApplied {
		t.Fatal("expected SystemProxyApplied=true")
	}
	if err := eng.Stop(); err != nil {
		t.Fatalf("Stop failed: %v", err)
	}
	if store.snap.Enable != 0 || store.snap.Server != "corp-proxy:3128" || store.snap.Override != "localhost" {
		t.Fatalf("WinINET snapshot was NOT restored on Stop: %+v", store.snap)
	}

	// 6. Mixed mode: TUN + SOCKS5 + HTTP simultaneously
	cfg.Mode = ModeMixed
	cfg.Mixed = MixedOptions{EnableTUN: true, EnableSOCKS5: true, EnableHTTP: true, EnableSystemProxy: false}
	_, _ = eng.UpdateConfig(cfg)
	eff, inb, err = eng.Prepare("", true)
	if err != nil || len(inb) != 3 {
		t.Fatalf("Mixed mode expected 3 inbounds (tun+socks+http), got %d err=%v", len(inb), err)
	}
	_ = eng.ApplyPostStart(eff, true)
	if !eng.Status().KillSwitchActive || eng.Status().ActivePorts["socks5"] != 1080 || eng.Status().ActivePorts["http"] != 8088 {
		t.Fatalf("unexpected Mixed status: %+v", eng.Status())
	}

	// Persistence reload verification
	eng2 := NewEngine(eng.storagePath[:len(eng.storagePath)-len("tunnel_config.json")], store)
	if eng2.Config().Mode != ModeMixed || eng2.Config().HTTPPort != 8088 {
		t.Fatalf("config did not persist across reload: %+v", eng2.Config())
	}
}

func TestConflictDetectionPortTUNProviderAndPerProfileMode(t *testing.T) {
	store := &memProxyStore{}
	eng := NewEngine(t.TempDir(), store)

	// 1. Live busy port -> ConflictKind="port" + valid SuggestedPort
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	busyPort := ln.Addr().(*net.TCPAddr).Port

	cfg := DefaultConfig()
	cfg.Mode = ModeSOCKS5
	cfg.SOCKS5Port = busyPort
	_, _ = eng.UpdateConfig(cfg)
	_, _, err = eng.Prepare("", false)
	var ce *ConflictError
	if !errors.As(err, &ce) || ce.Kind != "port" || ce.SuggestedPort == 0 || ce.SuggestedPort == busyPort {
		t.Fatalf("expected port conflict with suggested free port, got err=%v", err)
	}
	if eng.Status().ConflictKind != "port" || eng.Status().SuggestedPort != ce.SuggestedPort {
		t.Fatalf("status missing port conflict metadata: %+v", eng.Status())
	}

	// 2. Active external TUN adapter (e.g. happ-xray) -> ConflictKind="tun" + SuggestedMode=SOCKS5
	eng.SetDetectors(func() []string { return []string{"happ-xray"} }, func(string, int) error { return nil })
	cfg.Mode = ModeTUN
	_, _ = eng.UpdateConfig(cfg)
	_, _, err = eng.Prepare("", true)
	if !errors.As(err, &ce) || ce.Kind != "tun" || ce.SuggestedMode != ModeSOCKS5 {
		t.Fatalf("expected TUN conflict suggesting SOCKS5, got err=%v", err)
	}

	// 3. Per-profile tunnel mode override (Invariant #19)
	eng.SetDetectors(func() []string { return nil }, func(string, int) error { return nil })
	if _, err := eng.SetProfileMode("prof-telegram", ModeSOCKS5); err != nil {
		t.Fatalf("SetProfileMode: %v", err)
	}
	if eng.EffectiveConfig("prof-telegram").Mode != ModeSOCKS5 || eng.EffectiveConfig("other").Mode != ModeTUN {
		t.Fatal("per-profile mode override failed")
	}
	// Clear per-profile override
	if _, err := eng.SetProfileMode("prof-telegram", ""); err != nil {
		t.Fatalf("clear SetProfileMode: %v", err)
	}

	// 4. Provider Policy enforcement (Invariant #20)
	eng.SetProviderPolicy(ProviderPolicy{
		AllowedModes: []TunnelMode{ModeSOCKS5, ModeHTTP},
		DefaultMode:  ModeSOCKS5,
		Locked:       false,
	})
	if eng.Config().Mode != ModeSOCKS5 {
		t.Fatalf("expected auto-switch to provider default SOCKS5, got %s", eng.Config().Mode)
	}
	cfg.Mode = ModeTUN
	if _, err := eng.UpdateConfig(cfg); err == nil {
		t.Fatal("expected provider policy rejection for disallowed TUN mode")
	}
	if _, err := eng.SetProfileMode("p1", ModeTUN); err == nil {
		t.Fatal("expected provider policy rejection for per-profile TUN")
	}

	// 5. Locked policy rejects switching even to allowed mode
	eng.SetProviderPolicy(ProviderPolicy{
		AllowedModes: []TunnelMode{ModeSOCKS5, ModeHTTP},
		DefaultMode:  ModeSOCKS5,
		Locked:       true,
	})
	cfg.Mode = ModeHTTP
	if _, err := eng.UpdateConfig(cfg); err == nil {
		t.Fatal("expected locked provider policy rejection")
	}

	// 6. System proxy write & restore error handling
	store.failWrite = true
	if err := eng.sysProxy.Apply("127.0.0.1:8080"); err == nil {
		t.Fatal("expected error when proxy store write fails")
	}
	store.failWrite = false
	_ = eng.sysProxy.Apply("127.0.0.1:8080")
	store.failWrite = true
	if err := eng.sysProxy.Restore(); err == nil {
		t.Fatal("expected error when proxy store restore fails")
	}
	store.failWrite = false
	if err := eng.sysProxy.Restore(); err != nil {
		t.Fatalf("expected clean restore: %v", err)
	}
	if err := eng.sysProxy.Restore(); err != nil {
		t.Fatalf("second restore should be no-op: %v", err)
	}

	// 7. Additional branch coverage: read-only OS probes, TProxy/Mixed-no-TUN KillSwitchSupport, error formatting
	_ = DetectActiveExternalTUNAdapters()
	wantTProxyKS := KillSwitchNone
	if runtime.GOOS == "linux" {
		wantTProxyKS = KillSwitchPartial
	}
	if (TunnelConfig{Mode: ModeTProxy}).KillSwitchSupport() != wantTProxyKS {
		t.Fatalf("expected %s kill switch for TProxy on %s", wantTProxyKS, runtime.GOOS)
	}
	if (TunnelConfig{Mode: ModeMixed, Mixed: MixedOptions{EnableSOCKS5: true}}).KillSwitchSupport() != KillSwitchNone {
		t.Fatal("expected none kill switch for Mixed without TUN")
	}
	if (TunnelConfig{}).EffectiveListenAddr() != "127.0.0.1" {
		t.Fatal("expected default 127.0.0.1 listen addr")
	}
	if ce.Error() == "" {
		t.Fatal("expected non-empty ConflictError string")
	}
	// Prepare with provider-disallowed profile override
	eng.SetProviderPolicy(ProviderPolicy{AllowedModes: []TunnelMode{ModeHTTP}, DefaultMode: ModeHTTP})
	eng.mu.Lock()
	eng.cfg.ProfileModes["p-bad"] = ModeTUN
	eng.mu.Unlock()
	if _, _, err := eng.Prepare("p-bad", false); err == nil {
		t.Fatal("expected Prepare error for disallowed per-profile mode")
	}
	if _, err := eng.SetProfileMode("", ModeHTTP); err == nil {
		t.Fatal("expected error for empty profileID")
	}
	if _, err := eng.SetProfileMode("p1", "nope"); err == nil {
		t.Fatal("expected error for invalid profile mode")
	}
	// Mixed with SystemProxy enabled applies & cleans up WinINET
	eng3 := NewEngine("", store)
	eng3.SetDetectors(func() []string { return nil }, func(string, int) error { return nil })
	mcfg := DefaultConfig()
	mcfg.Mode = ModeMixed
	mcfg.Mixed = MixedOptions{EnableTUN: false, EnableSOCKS5: true, EnableHTTP: false, EnableSystemProxy: true}
	_, _ = eng3.UpdateConfig(mcfg)
	eff, inb, err := eng3.Prepare("", false)
	if err != nil || len(inb) != 2 {
		t.Fatalf("expected 2 inbounds (socks+http) for Mixed+SysProxy, got %d err=%v", len(inb), err)
	}
	if err := eng3.ApplyPostStart(eff, false); err != nil {
		t.Fatalf("ApplyPostStart Mixed+SysProxy: %v", err)
	}
	if !eng3.Status().SystemProxyApplied {
		t.Fatal("expected SystemProxyApplied in Mixed+SysProxy")
	}
	// Switching to TProxy restores SystemProxy cleanly
	tcfg := DefaultConfig()
	tcfg.Mode = ModeTProxy
	_, _ = eng3.UpdateConfig(tcfg)
	eff, _, _ = eng3.Prepare("", true)
	_ = eng3.ApplyPostStart(eff, true)
	if eng3.Status().SystemProxyApplied || eng3.Status().KillSwitchSupport != wantTProxyKS {
		t.Fatalf("expected SystemProxy restored on switch to TProxy: %+v", eng3.Status())
	}
}

type pacMemStore struct {
	snap    ProxySnapshot
	failRd  bool
	writes  []ProxySnapshot
}

func (p *pacMemStore) Read() (ProxySnapshot, error) {
	if p.failRd {
		return ProxySnapshot{}, errors.New("registry read failed")
	}
	return p.snap, nil
}
func (p *pacMemStore) Write(s ProxySnapshot) error {
	p.snap = s
	p.writes = append(p.writes, s)
	return nil
}

func TestSystemProxyPreservesPACAndAutoDetectAndFailsOnReadError(t *testing.T) {
	// 1. Pre-existing corporate PAC + AutoDetect must be byte-for-byte restored on disconnect
	orig := ProxySnapshot{
		Enable:        0,
		Server:        "",
		Override:      "*.corp.local;<local>",
		AutoConfigURL: "http://proxy.corp.local/wpad.pac",
		AutoDetect:    true,
		RawFlags:      1 | 4 | 8,
	}
	st := &pacMemStore{snap: orig}
	mgr := NewSystemProxyManager(st)
	if err := mgr.Apply("127.0.0.1:20809"); err != nil {
		t.Fatalf("Apply failed: %v", err)
	}
	if st.snap.Enable != 1 || st.snap.Server != "127.0.0.1:20809" {
		t.Fatalf("proxy not applied: %+v", st.snap)
	}
	if err := mgr.Restore(); err != nil {
		t.Fatalf("Restore failed: %v", err)
	}
	if !reflect.DeepEqual(st.snap, orig) {
		t.Fatalf("PAC / AutoDetect not restored identically:\ngot:  %+v\nwant: %+v", st.snap, orig)
	}

	// 2. If initial Read fails, Apply must refuse to overwrite unknown OS proxy settings
	stErr := &pacMemStore{failRd: true}
	mgrErr := NewSystemProxyManager(stErr)
	if err := mgrErr.Apply("127.0.0.1:20809"); err == nil {
		t.Fatal("expected Apply to fail when initial proxy snapshot Read fails")
	}
	if len(stErr.writes) != 0 {
		t.Fatalf("expected zero writes when snapshot Read failed, got %d", len(stErr.writes))
	}
}

func TestProviderPolicyRevokesActiveSessionAndFailedCleanupRejectsActivation(t *testing.T) {
	store := &memProxyStore{}
	eng := NewEngine("", store)
	eng.SetDetectors(func() []string { return nil }, func(string, int) error { return nil })

	// Activate SystemProxy session
	cfg := DefaultConfig()
	cfg.Mode = ModeSystemProxy
	if _, err := eng.UpdateConfig(cfg); err != nil {
		t.Fatalf("UpdateConfig failed: %v", err)
	}
	eff, _, err := eng.Prepare("", false)
	if err != nil {
		t.Fatalf("Prepare failed: %v", err)
	}
	if err := eng.ApplyPostStart(eff, false); err != nil {
		t.Fatalf("ApplyPostStart failed: %v", err)
	}
	if !eng.Status().Active || !eng.Status().SystemProxyApplied {
		t.Fatalf("expected active SystemProxy session, got %+v", eng.Status())
	}

	// M6: Provider policy revoking ModeSystemProxy MUST immediately terminate the active session and restore OS proxy!
	eng.SetProviderPolicy(ProviderPolicy{
		AllowedModes: []TunnelMode{ModeSOCKS5},
		DefaultMode:  ModeSOCKS5,
		Locked:       true,
	})
	st := eng.Status()
	if st.Active || st.SystemProxyApplied || st.ActiveMode != ModeSOCKS5 {
		t.Fatalf("expected SetProviderPolicy to revoke prohibited active SystemProxy session, got %+v", st)
	}

	// M7: Failed OS proxy Restore when switching to non-SystemProxy mode MUST fail ApplyPostStart (never advertise active!)
	eng2 := NewEngine("", store)
	eng2.SetDetectors(func() []string { return nil }, func(string, int) error { return nil })
	cfg2 := DefaultConfig()
	cfg2.Mode = ModeSystemProxy
	_, _ = eng2.UpdateConfig(cfg2)
	eff2, _, _ := eng2.Prepare("", false)
	if err := eng2.ApplyPostStart(eff2, false); err != nil {
		t.Fatalf("ApplyPostStart(SystemProxy) failed: %v", err)
	}
	// Mark active false first via switching config to SOCKS5 while store.failWrite breaks Restore()
	cfg2.Mode = ModeSOCKS5
	_, _ = eng2.UpdateConfig(cfg2)
	effSocks, _, _ := eng2.Prepare("", false)
	store.failWrite = true
	if err := eng2.ApplyPostStart(effSocks, false); err == nil {
		t.Fatal("expected ApplyPostStart to fail when restoring prior System Proxy fails")
	}
	store.failWrite = false
	_ = eng2.Stop()

	// H5: entirely invalid nonempty provider allowlist MUST fail closed (DenyAll), never open!
	eng3 := NewEngine("", &memProxyStore{})
	eng3.SetDetectors(func() []string { return nil }, func(string, int) error { return nil })
	eng3.SetProviderPolicy(ProviderPolicy{
		AllowedModes: []TunnelMode{"bogus_mode_1", "bogus_mode_2"},
	})
	if _, _, err := eng3.Prepare("", false); err == nil {
		t.Fatal("expected Prepare to fail closed when provider supplied only invalid AllowedModes")
	}

	// H4: Windows TProxy mixed inbound must carry configured auth users when Username is set
	tcfg := DefaultConfig()
	tcfg.Mode = ModeTProxy
	tcfg.AllowLAN = true
	tcfg.Username = "lanuser"
	tcfg.Password = "lanpass"
	inb := BuildSingBoxInbounds(tcfg, false)
	if len(inb) == 1 && inb[0]["type"] == "mixed" {
		if _, ok := inb[0]["users"]; !ok {
			t.Fatal("expected Windows TProxy mixed inbound to include auth users when Username is configured")
		}
	}
}
