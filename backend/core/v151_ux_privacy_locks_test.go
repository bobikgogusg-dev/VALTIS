package core

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/custom"
	"valtis-next/backend/state"
)

func TestV151_UpgradeMigratesLegacyAutoDefaultAlwaysConnect(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "legacy_v150_48.dat")
	// Simulate an existing user upgrading in-place from 1.5.0.48 where "always_connect" was auto-saved as default.
	legacy := persistedData{
		Settings: ClientSettings{
			ClientIdentityMode:  "valtis",
			LocationClickAction: "always_connect",
		},
	}
	raw, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy: %v", err)
	}
	if err := os.WriteFile(storePath, raw, 0o600); err != nil {
		t.Fatalf("write legacy: %v", err)
	}

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage legacy: %v", err)
	}
	if got := svc.GetSettings().LocationClickAction; got != "switch_when_connected" {
		t.Fatalf("expected legacy auto-saved always_connect to migrate to switch_when_connected on upgrade, got %q", got)
	}

	// Explicit user choice afterward MUST survive both UpdateSettings and full restarts.
	svc.SetLocationClickAction("always_connect")
	st := svc.GetSettings()
	st.LocationClickActionExplicit = false // simulate frontend payload omitting explicit flag
	svc.UpdateSettings(st)
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload after explicit choice: %v", err)
	}
	if got := svc2.GetSettings().LocationClickAction; got != "always_connect" {
		t.Fatalf("expected explicit always_connect to persist after reload, got %q", got)
	}
}

func TestV151_DefaultValtisIdentityAndClickActionPersistence(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v151_click.dat")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	cfg := svc.GetSettings()
	if cfg.ClientIdentityMode != "valtis" {
		t.Fatalf("expected default ClientIdentityMode=valtis, got %q", cfg.ClientIdentityMode)
	}
	if ua, strict := ResolveClientUserAgent(cfg.ClientIdentityMode, cfg.CustomClientName); ua != "Valtis/1.5.0" || strict {
		t.Fatalf("expected default pure Valtis/1.5.0 UA, got %q strict=%v", ua, strict)
	}
	if cfg.LocationClickAction != "switch_when_connected" {
		t.Fatalf("expected default LocationClickAction=switch_when_connected, got %q", cfg.LocationClickAction)
	}

	svc.SetLocationClickAction("always_connect")
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got := svc2.GetSettings().LocationClickAction; got != "always_connect" {
		t.Fatalf("LocationClickAction did not persist: got %q", got)
	}
}

func TestV151_MaximumAnonymityBlocksUnsafeLocationsAndAutoModes(t *testing.T) {
	cases := []struct {
		name    string
		profile Profile
		allowed bool
		code    string
	}{
		{
			name:    "Clean German VLESS REALITY direct",
			profile: Profile{ID: "de-1", Name: "Германия · напрямую", Protocol: "vless", Address: "198.51.100.10", Port: 443, Country: "DE"},
			allowed: true,
		},
		{
			name:    "Auto #1 balancer",
			profile: Profile{ID: "auto-1", Name: "Авто #1 | Быстрый Wi-Fi", Protocol: "vless", Address: "198.51.100.11", Port: 443, Country: "EU"},
			allowed: false,
			code:    "auto_mode_blocked",
		},
		{
			name:    "JSON balancer outbound",
			profile: Profile{ID: "json-bal", Name: "Европа", Protocol: "vless", Address: "198.51.100.12", Port: 443, Country: "DE", RawXrayJSON: `{"routing":{"balancers":[{"tag":"b"}]},"observatory":{"subjectSelector":["p"]}}`},
			allowed: false,
			code:    "auto_mode_blocked",
		},
		{
			name:    "RU bridge cascade",
			profile: Profile{ID: "de-ru", Name: "Германия · через РФ", Protocol: "vless", Address: "198.51.100.13", Port: 443, Country: "DE"},
			allowed: false,
			code:    "domestic_bridge_whitelist",
		},
		{
			name:    "Whitelist LTE node",
			profile: Profile{ID: "lte-1", Name: "Белые списки #1 · Франция", Protocol: "vless", Address: "198.51.100.14", Port: 443, Country: "FR"},
			allowed: false,
			code:    "domestic_bridge_whitelist",
		},
		{
			name:    "Russian domestic exit",
			profile: Profile{ID: "ru-1", Name: "YouTube без рекламы", Protocol: "vless", Address: "198.51.100.15", Port: 443, Country: "RU"},
			allowed: false,
			code:    "domestic_exit",
		},
		{
			name:    "Plain unencrypted HTTP proxy",
			profile: Profile{ID: "http-1", Name: "Нидерланды HTTP", Protocol: "http", Address: "198.51.100.16", Port: 8080, Country: "NL"},
			allowed: false,
			code:    "unencrypted_or_direct",
		},
	}

	for _, tc := range cases {
		got := EvaluateProfileForMaxAnonymity(tc.profile)
		if got.Allowed != tc.allowed || (tc.code != "" && got.Code != tc.code) {
			t.Fatalf("%s: expected allowed=%v code=%q, got allowed=%v code=%q reason=%q",
				tc.name, tc.allowed, tc.code, got.Allowed, got.Code, got.Reason)
		}
	}

	// End-to-end enforcement on CoreService
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.upsertProfiles([]Profile{
		{ID: "auto-1", Name: "Авто #1", Protocol: "vless", Address: "198.51.100.11", Port: 443, Country: "EU"},
		{ID: "de-1", Name: "Германия · напрямую", Protocol: "vless", Address: "198.51.100.10", Port: 443, Country: "DE"},
	})
	summary, err := svc.SetPrivacyMode("maximum")
	if err != nil {
		t.Fatalf("SetPrivacyMode(maximum): %v", err)
	}
	if !summary.Enabled || summary.BlockedLocations != 1 || summary.TotalLocations != 2 {
		t.Fatalf("unexpected max anonymity summary: %+v", summary)
	}
	// StartProfile on blocked Auto profile must fail with honest guidance
	if _, serr := svc.StartProfile("auto-1"); serr == nil || !strings.Contains(serr.Error(), "Максимальной анонимности") {
		t.Fatalf("expected StartProfile(auto-1) blocked in Max Anonymity, got %v", serr)
	}
	// SelectAutoBestServer must fail in Max Anonymity
	if _, aerr := svc.SelectAutoBestServer(); aerr == nil || !strings.Contains(aerr.Error(), "Максимальной анонимности") {
		t.Fatalf("expected SelectAutoBestServer blocked in Max Anonymity, got %v", aerr)
	}
	// Split Tunneling bypass must fail in Max Anonymity
	if _, sperr := svc.UpdateSplitTunnel(SplitTunnelState{Mode: "bypass", Processes: []string{"chrome.exe"}}); sperr == nil {
		t.Fatalf("expected Split Tunneling blocked in Max Anonymity")
	}
	// Switching back to standard lifts restrictions cleanly
	stdSum, err := svc.SetPrivacyMode("standard")
	if err != nil || stdSum.Enabled {
		t.Fatalf("SetPrivacyMode(standard) failed: sum=%+v err=%v", stdSum, err)
	}
}

func TestV151_PaidKeyPermissionsAndMandatoryAnnouncements(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("profile-title", "ProKey")
		h.Set("valtis-plan", "PRO")
		h.Set("valtis-owner", "AcmeVPN")
		h.Set("lock-export", "1")
		h.Set("lock-speedtest", "1")
		h.Set("lock-customization", "1")
		h.Set("lock-autoswitch", "1")
		h.Set("lock-split", "1")
		h.Set("lock-updates-hide", "1")
		h.Set("allowed-protocols", "vless")
		h.Set("valtis-updates", `[{"id":"m1","title":"Важное обновление","body":"Обновите ключ до 01.01","badge":"ВАЖНО","tone":"warn","priority":"mandatory","accentColor":"#F59E0B","icon":"exclamation","buttonLabel":"Открыть кабинет","url":"https://example.com/news"}]`)
		_, _ = w.Write([]byte(
			"vless://11111111-1111-1111-1111-111111111111@198.51.100.20:443?security=tls&sni=example.com#DE%20VLESS\n" +
				"trojan://secretpass@198.51.100.21:443?sni=example.com#NL%20Trojan\n",
		))
	}))
	defer srv.Close()

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	storePath := filepath.Join(t.TempDir(), "paid_key.dat")
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	profs, err := svc.ImportProfiles(srv.URL + "/sub/pro")
	if err != nil {
		t.Fatalf("ImportProfiles: %v", err)
	}
	if len(profs) != 2 {
		t.Fatalf("expected 2 profiles, got %d", len(profs))
	}

	subs := svc.GetSubscriptions()
	if len(subs) != 1 {
		t.Fatalf("expected 1 sub, got %d", len(subs))
	}
	sub := subs[0]
	if sub.OwnerPolicy == nil || sub.OwnerPolicy.PlanLabel != "PRO" || sub.OwnerPolicy.OwnerName != "AcmeVPN" {
		t.Fatalf("expected PRO / AcmeVPN owner policy, got %+v", sub.OwnerPolicy)
	}
	if len(sub.Updates) != 1 || !sub.Updates[0].Mandatory || sub.Updates[0].Priority != "mandatory" || sub.Updates[0].AccentColor != "#F59E0B" || sub.Updates[0].Icon != "exclamation" {
		t.Fatalf("unexpected mandatory announcement card: %+v", sub.Updates)
	}

	// Mandatory unread announcement CANNOT be hidden without acknowledging (markRead=false)
	afterHideAttempt := svc.SetSubscriptionUpdatesState(sub.ID, true, false)
	if afterHideAttempt[0].UpdatesHidden {
		t.Fatalf("mandatory unread update must NOT hide when markRead=false")
	}
	// Acknowledging marks read and permits hiding
	afterAck := svc.SetSubscriptionUpdatesState(sub.ID, true, true)
	if !afterAck[0].UpdatesHidden || afterAck[0].UpdatesReadHash != afterAck[0].UpdatesHash {
		t.Fatalf("expected acknowledged mandatory update marked read and hidden, got %+v", afterAck[0])
	}

	// LockExport must strip RawURI in GetProfiles and block ExportProfileStyledURI
	for _, p := range profs {
		if p.RawURI != "" {
			t.Fatalf("LockExport leaked RawURI on %s", p.Name)
		}
	}
	vlessID := profs[0].ID
	trojanID := profs[1].ID
	if _, eerr := svc.ExportProfileStyledURI(vlessID); eerr == nil || !strings.Contains(eerr.Error(), "AcmeVPN") {
		t.Fatalf("expected LockExport error naming AcmeVPN, got %v", eerr)
	}
	// LockSpeedTest must block RunSpeedTest
	if _, serr := svc.RunSpeedTest(vlessID); serr == nil || !strings.Contains(serr.Error(), "AcmeVPN") {
		t.Fatalf("expected LockSpeedTest error naming AcmeVPN, got %v", serr)
	}
	// LockCustomization must block rename, icon, and card style
	if _, cerr := svc.SetLocationOverride(vlessID, custom.LocationOverride{CustomName: "Hacked"}); cerr == nil || !strings.Contains(cerr.Error(), "AcmeVPN") {
		t.Fatalf("expected LockCustomization error naming AcmeVPN, got %v", cerr)
	}
	if _, ierr := svc.SetProfileIcon(vlessID, "flag:US"); ierr == nil || !strings.Contains(ierr.Error(), "AcmeVPN") {
		t.Fatalf("expected SetProfileIcon blocked by LockCustomization, got %v", ierr)
	}
	// LockAutoSwitch must block SelectAutoBestServerForSub
	if _, aerr := svc.SelectAutoBestServerForSub(sub.ID); aerr == nil || !strings.Contains(aerr.Error(), "AcmeVPN") {
		t.Fatalf("expected LockAutoSwitch error naming AcmeVPN, got %v", aerr)
	}
	// AllowedProtocols=["vless"] must block starting Trojan node with honest error
	if _, perr := svc.StartProfile(trojanID); perr == nil || !strings.Contains(perr.Error(), "AcmeVPN") {
		t.Fatalf("expected AllowedProtocols to block trojan with AcmeVPN message, got %v", perr)
	}
}

func TestV151_ExpandedAppearanceNormalizationAndPersistence(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v151_app.dat")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	def := svc.GetAppearanceSettings()
	if def.ThemePreset != "obsidian" || def.CornerRadius != "rounded" || def.PingErrorStyle != "question" || def.AnnouncementBadgeStyle != "exclamation" {
		t.Fatalf("unexpected expanded appearance defaults: %+v", def)
	}
	falseVal := false
	def.ThemePreset = "amoled"
	def.CornerRadius = "sharp"
	def.ShowProtocolColumn = &falseVal
	def.ShowFlags = &falseVal
	def.PingErrorStyle = "na"
	def.AnnouncementBadgeStyle = "count"
	saved := svc.UpdateAppearanceSettings(def)
	if saved.ThemePreset != "amoled" || saved.CornerRadius != "sharp" || *saved.ShowProtocolColumn || *saved.ShowFlags || saved.PingErrorStyle != "na" || saved.AnnouncementBadgeStyle != "count" {
		t.Fatalf("expanded appearance did not save properly: %+v", saved)
	}
}
