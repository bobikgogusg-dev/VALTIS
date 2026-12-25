package core

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/routing"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

func TestV119PerSubIPLockUnlimitedDescAndClientSpoof(t *testing.T) {
	var lastUA atomic.Value
	var lastHWID atomic.Value

	longDesc := strings.Repeat("Инструкция по подключению, правила поддержки и описание тарифа без ограничений длины. ", 30) +
		"\nСтрока 2: https://example.com/help и https://t.me/valtis_support"

	// Subscription 1: Owner FORBIDS viewing server IPs (`hide-server-ip: 1`) + long unlimited description
	srvLocked := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastUA.Store(r.Header.Get("User-Agent"))
		lastHWID.Store(r.Header.Get("x-hwid"))
		w.Header().Set("profile-title", "LockedSub")
		w.Header().Set("hide-server-ip", "1")
		w.Header().Set("hide-server-ip-reason", "Защита узлов владельцем ключа")
		w.Header().Set("announce", longDesc)
		_, _ = w.Write([]byte("vless://11111111-2222-3333-4444-555555555551@198.51.100.11:443?security=tls&sni=example.com#Node-Locked\n"))
	}))
	defer srvLocked.Close()

	// Subscription 2: Owner ALLOWS viewing server IPs
	srvOpen := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("profile-title", "OpenSub")
		_, _ = w.Write([]byte("vless://11111111-2222-3333-4444-555555555552@198.51.100.22:443?security=tls&sni=example.com#Node-Open\n"))
	}))
	defer srvOpen.Close()

	svc := NewCoreService(nil)
	storePath := filepath.Join(t.TempDir(), "v119_store.json")
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	// Test Client Identity spoof preset (Happ) and custom client name
	svc.SetClientIdentity("happ", "")
	if _, err := svc.ImportProfiles(srvLocked.URL + "/sub/1"); err != nil {
		t.Fatalf("Import locked sub failed: %v", err)
	}
	if ua, _ := lastUA.Load().(string); ua != "Happ/2.4.0/Windows" {
		t.Fatalf("expected spoofed Happ User-Agent, got %q", ua)
	}
	if hw, _ := lastHWID.Load().(string); hw == "" {
		t.Fatal("mandatory HWID header was not sent")
	}

	svc.SetClientIdentity("custom", "MyCustomProxy/3.2")
	if _, err := svc.ImportProfiles(srvLocked.URL + "/sub/1"); err != nil {
		t.Fatalf("Import locked sub with custom UA failed: %v", err)
	}
	if ua, _ := lastUA.Load().(string); ua != "MyCustomProxy/3.2" {
		t.Fatalf("expected custom spoofed User-Agent, got %q", ua)
	}

	if _, err := svc.ImportProfiles(srvOpen.URL + "/sub/2"); err != nil {
		t.Fatalf("Import open sub failed: %v", err)
	}

	subs := svc.GetSubscriptions()
	if len(subs) != 2 {
		t.Fatalf("expected 2 subscriptions, got %d", len(subs))
	}
	var lockedSub, openSub *Subscription
	for i := range subs {
		if subs[i].Name == "LockedSub" {
			lockedSub = &subs[i]
		}
		if subs[i].Name == "OpenSub" {
			openSub = &subs[i]
		}
	}
	if lockedSub == nil || openSub == nil {
		t.Fatalf("missing expected subscriptions: %+v", subs)
	}
	if !lockedSub.HideServerIP {
		t.Fatal("LockedSub must have HideServerIP=true from owner header")
	}
	if lockedSub.HideServerIPReason != "Защита узлов владельцем ключа" {
		t.Fatalf("unexpected HideServerIPReason: %q", lockedSub.HideServerIPReason)
	}
	if openSub.HideServerIP {
		t.Fatal("OpenSub must have HideServerIP=false when owner allowed IP visibility")
	}
	if len(lockedSub.Description) < 2000 || !strings.Contains(lockedSub.Description, "Строка 2:") {
		t.Fatalf("unlimited multiline description was truncated: len=%d", len(lockedSub.Description))
	}

	// Verify BACKEND-ENFORCED IP & URI redaction for LockedSub vs intact data for OpenSub!
	visibleProfs := svc.GetProfiles()
	var lockedProf, openProf *Profile
	for i := range visibleProfs {
		if visibleProfs[i].SubID == lockedSub.ID {
			lockedProf = &visibleProfs[i]
		}
		if visibleProfs[i].SubID == openSub.ID {
			openProf = &visibleProfs[i]
		}
	}
	if lockedProf == nil || openProf == nil {
		t.Fatalf("missing expected profiles: %+v", visibleProfs)
	}
	if lockedProf.Address != "" || lockedProf.Port != 0 || lockedProf.RawURI != "" {
		t.Fatalf("backend MUST redact Address/Port/RawURI on owner-locked sub, got addr=%q port=%d uri=%q",
			lockedProf.Address, lockedProf.Port, lockedProf.RawURI)
	}
	if openProf.Address != "198.51.100.22" || openProf.RawURI == "" {
		t.Fatalf("unlocked subscription profile must retain Address/RawURI, got addr=%q", openProf.Address)
	}
	if _, err := svc.GetProfileOutboundJSON(lockedProf.ID); err == nil {
		t.Fatal("GetProfileOutboundJSON must reject owner-locked profile")
	}
	if _, err := svc.GenerateProfileQR(lockedProf.ID); err == nil {
		t.Fatal("GenerateProfileQR must reject owner-locked profile")
	}

	// Verify xrayCanonicalKey does NOT collapse profiles with differing uTLS fingerprints
	pChrome := Profile{ID: "x1", Protocol: "vless", RawURI: "vless://11111111-2222-3333-4444-555555555551@198.51.100.1:443?type=xhttp&security=tls&sni=example.com&fp=chrome#A"}
	pFirefox := Profile{ID: "x2", Protocol: "vless", RawURI: "vless://11111111-2222-3333-4444-555555555551@198.51.100.1:443?type=xhttp&security=tls&sni=example.com&fp=firefox#B"}
	if xrayCanonicalKey(pChrome) == xrayCanonicalKey(pFirefox) {
		t.Fatal("xrayCanonicalKey must NOT collapse differing uTLS fingerprints")
	}
}

func TestV119TrafficCountersPersistenceAndLimit(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v119_traffic.json")
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	st, err := svc.CreateCustomTrafficCounter("Мобильный LTE")
	if err != nil || len(st.Custom) != 1 {
		t.Fatalf("create counter 1 failed: %v", err)
	}
	st, err = svc.CreateCustomTrafficCounter("Работа")
	if err != nil || len(st.Custom) != 2 {
		t.Fatalf("create counter 2 failed: %v", err)
	}
	st, err = svc.CreateCustomTrafficCounter("Месячный лимит")
	if err != nil || len(st.Custom) != 3 {
		t.Fatalf("create counter 3 failed: %v", err)
	}
	if _, err := svc.CreateCustomTrafficCounter("Лишний 4-й"); err == nil {
		t.Fatal("expected error when creating 4th custom counter (max 3)")
	}

	// Pause counter #2, accumulate 10 MB down / 2 MB up
	c2ID := st.Custom[1].ID
	_, _ = svc.ToggleCustomTrafficCounterPause(c2ID)
	svc.accumulateTrafficDelta(2*1024*1024, 10*1024*1024, 128000, 1024000, true)
	// Simulate stale/out-of-order lower sample within same session generation: MUST NOT double-count!
	svc.accumulateTrafficDelta(1*1024*1024, 5*1024*1024, 64000, 512000, false)

	snap := svc.GetTrafficCounters()
	if snap.TotalDownloadBytes != 10*1024*1024 || snap.TotalUploadBytes != 2*1024*1024 {
		t.Fatalf("unexpected main totals (possible double-count on stale read): down=%d up=%d", snap.TotalDownloadBytes, snap.TotalUploadBytes)
	}
	if snap.Custom[0].DownloadBytes != 10*1024*1024 || snap.Custom[1].DownloadBytes != 0 || snap.Custom[2].DownloadBytes != 10*1024*1024 {
		t.Fatalf("custom counter accumulation mismatch (c2 paused): %+v", snap.Custom)
	}

	// Rename & reload from encrypted disk
	if _, err := svc.RenameCustomTrafficCounter(snap.Custom[0].ID, "LTE 5G"); err != nil {
		t.Fatalf("rename failed: %v", err)
	}
	svc2 := NewCoreService(nil)
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	reloaded := svc2.GetTrafficCounters()
	if reloaded.TotalDownloadBytes != 10*1024*1024 || len(reloaded.Custom) != 3 || reloaded.Custom[0].Name != "LTE 5G" {
		t.Fatalf("traffic counters did not survive DPAPI disk reload: %+v", reloaded)
	}

	// Reset & Delete
	reloaded, err = svc2.ResetTrafficCounter(reloaded.Custom[0].ID)
	if err != nil || reloaded.Custom[0].DownloadBytes != 0 {
		t.Fatalf("reset custom counter failed: %v", err)
	}
	reloaded, err = svc2.DeleteCustomTrafficCounter(reloaded.Custom[2].ID)
	if err != nil || len(reloaded.Custom) != 2 {
		t.Fatalf("delete custom counter failed: %v", err)
	}
}

func TestV119BackgroundSubRefreshWhileVPNConnected(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := hits.Add(1)
		w.Header().Set("profile-title", "LiveSub")
		if n == 1 {
			_, _ = w.Write([]byte("ss://YWVzLTI1Ni1nY206c2VjcmV0@127.0.0.1:8388#Node-A\n"))
		} else {
			_, _ = w.Write([]byte("ss://YWVzLTI1Ni1nY206c2VjcmV0@127.0.0.1:8388#Node-A\nss://YWVzLTI1Ni1nY206c2VjcmV0@127.0.0.1:8389#Node-B\n"))
		}
	}))
	defer srv.Close()

	eng := NewSingBoxEngine(state.NewStateService())
	svc := NewCoreService(eng)
	_ = svc.AttachStorage(filepath.Join(t.TempDir(), "bg_sub.json"))

	profs, err := svc.ImportProfiles(srv.URL + "/sub/live")
	if err != nil || len(profs) != 1 {
		t.Fatalf("initial import failed: len=%d err=%v", len(profs), err)
	}
	// Customize icon on Node-A and connect VPN in local SOCKS5 mode
	if _, err := svc.SetProfileIcon(profs[0].ID, "flag:FI"); err != nil {
		t.Fatalf("SetProfileIcon failed: %v", err)
	}
	tcfg := tunnel.DefaultConfig()
	tcfg.Mode = tunnel.ModeSOCKS5
	tcfg.SOCKS5Port = 29781
	_, _ = svc.UpdateTunnelConfig(tcfg)
	if _, err := svc.StartProfile(profs[0].ID); err != nil {
		t.Fatalf("StartProfile failed: %v", err)
	}
	defer func() { _ = svc.Stop() }()

	// Trigger background subscription refresh WHILE VPN is connected!
	bgSt, err := svc.TriggerBackgroundSubRefreshNow()
	if err != nil {
		t.Fatalf("background refresh while VPN connected failed: %v", err)
	}
	if !bgSt.RefreshedWhileV {
		t.Fatal("expected RefreshedWhileVpnConnected=true")
	}
	// Active VPN tunnel MUST stay connected without dropping!
	if cur, _ := svc.GetState(); cur.State != state.StateConnected {
		t.Fatalf("VPN tunnel dropped during background subscription refresh: state=%s", cur.State)
	}
	// New profile Node-B added AND Node-A custom icon preserved!
	updated := svc.GetProfiles()
	if len(updated) != 2 {
		t.Fatalf("expected 2 profiles after background refresh, got %d", len(updated))
	}
	foundIcon := false
	for _, p := range updated {
		if p.ID == profs[0].ID && p.CustomIcon == "flag:FI" {
			foundIcon = true
		}
	}
	if !foundIcon {
		t.Fatal("custom icon was lost during background subscription refresh")
	}
}

func TestV119AntiSpywareRoutingAndSettingsPersistence(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v119_settings.json")
	svc := NewCoreService(nil)
	_ = svc.AttachStorage(storePath)

	svc.SetAnimationsEnabled(false)
	svc.SetHideServerIPs(false)
	svc.SaveWindowSize(1340, 820)

	svc2 := NewCoreService(nil)
	_ = svc2.AttachStorage(storePath)
	st := svc2.GetSettings()
	if st.AnimationsEnabled == nil || *st.AnimationsEnabled {
		t.Fatal("AnimationsEnabled=false did not persist")
	}
	if st.HideServerIPs == nil || *st.HideServerIPs {
		t.Fatal("HideServerIPs=false did not persist")
	}
	if st.WindowWidth != 1340 || st.WindowHeight != 820 {
		t.Fatalf("window size did not persist: %dx%d", st.WindowWidth, st.WindowHeight)
	}
	if !st.SendHWID {
		t.Fatal("SendHWID must remain strictly true after reload")
	}

	// Verify anti-spyware telemetry reject rules in built sing-box JSON & DNS config
	toggles := routing.DefaultServiceRoutingToggles()
	if !toggles.BlockSpyware {
		t.Fatal("BlockSpyware must default to true")
	}
	dnsCfg := dnsconfig.DefaultConfig()
	rawJSON, err := BuildSingBoxJSON(RuntimeConfig{
		Profile: Profile{
			ID:       "spy-test",
			Name:     "SpyGuard",
			Protocol: "vless",
			Address:  "198.51.100.77",
			Port:     443,
			Outbound: map[string]any{
				"type":        "vless",
				"tag":         "proxy",
				"server":      "198.51.100.77",
				"server_port": 443,
				"uuid":        "11111111-2222-3333-4444-555555555555",
			},
		},
		Mode:                 "proxy",
		DNSConfig:            &dnsCfg,
		ServiceToggles:       &toggles,
		ActiveRoutingProfile: routing.ProfileSmart,
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON failed: %v", err)
	}
	txt := string(rawJSON)
	for _, tracker := range []string{"telemetry.microsoft.com", "app-measurement.com", "appsflyer.com", "clarity.ms"} {
		if !strings.Contains(txt, tracker) {
			t.Fatalf("missing anti-spyware/tracker block domain %q in sing-box config", tracker)
		}
	}
}
