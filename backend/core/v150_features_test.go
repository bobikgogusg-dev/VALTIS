package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/automation"
	"valtis-next/backend/custom"
	"valtis-next/backend/probe"
	"valtis-next/backend/state"
)

func TestV150_LegacyXHTTPMigrationOnLoad(t *testing.T) {
	dir := t.TempDir()
	storeFile := filepath.Join(dir, "state.dat")

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storeFile); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}
	// Simulate a pre-1.4.4 saved profile that had Outbound.transport.type = "httpupgrade" despite RawURI type=xhttp
	legacy := Profile{
		ID:       "legacy-xhttp-1",
		SubID:    "sub-1",
		Name:     "США · 25Гб/с | XHTTP",
		Protocol: "vless",
		Address:  "203.0.113.50",
		Port:     443,
		RawURI:   "vless://11111111-1111-1111-1111-111111111111@203.0.113.50:443?type=xhttp&security=reality&pbk=abc123456&sni=example.com#US-XHTTP",
		Outbound: map[string]any{
			"type":      "vless",
			"transport": map[string]any{"type": "httpupgrade", "path": "/cdn"},
		},
	}
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-1", Name: "Sub 1", URL: "https://example.invalid/s1"}, []Profile{legacy})

	// Reload into a fresh CoreService -> automatic migration must repair transport.type to "xhttp"!
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storeFile); err != nil {
		t.Fatalf("reload AttachStorage failed: %v", err)
	}
	profs := svc2.GetProfiles()
	if len(profs) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(profs))
	}
	tr, _ := profs[0].Outbound["transport"].(map[string]any)
	if tr["type"] != "xhttp" {
		t.Fatalf("legacy XHTTP profile was NOT auto-migrated from httpupgrade -> xhttp: %+v", tr)
	}
}

func TestV150_ClashUnifiedKeepAliveAndClientCatalog(t *testing.T) {
	cat := probe.PingModeCatalog()
	if len(cat) < 11 {
		t.Fatalf("expected >= 11 ping modes including Clash Unified & Happ Proxy, got %d", len(cat))
	}
	foundClash, foundHapp := false, false
	for _, item := range cat {
		if item.ClientOrigin == "" {
			t.Fatalf("mode %s missing ClientOrigin label", item.ID)
		}
		if item.ID == probe.QuickModeClashUnified {
			foundClash = true
		}
		if item.ID == probe.QuickModeHappProxy {
			foundHapp = true
		}
	}
	if !foundClash || !foundHapp {
		t.Fatalf("missing official client ping modes: clash=%v happ=%v", foundClash, foundHapp)
	}

	// Verify runClashUnifiedKeepAliveProbe executes 2 HTTP 204 requests on ONE single TCP connection (true keep-alive!)
	var dialCount atomic.Int32
	var reqCount atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reqCount.Add(1)
		if n == 1 {
			time.Sleep(15 * time.Millisecond) // Simulate slow 1st-request warmup
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	dialFn := func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialCount.Add(1)
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, addr)
	}
	ms, err := runClashUnifiedKeepAliveProbe(context.Background(), dialFn, srv.URL, 3*time.Second)
	if err != nil || ms < 1 {
		t.Fatalf("runClashUnifiedKeepAliveProbe failed: ms=%d err=%v", ms, err)
	}
	if reqCount.Load() != 2 {
		t.Fatalf("expected 2 requests (warmup + measured), got %d", reqCount.Load())
	}
	if dialCount.Load() != 1 {
		t.Fatalf("expected keep-alive socket reuse (1 TCP dial), got %d dials", dialCount.Load())
	}
}

func TestV150_SubscriptionRefreshDiffAndResetToKeyDefaults(t *testing.T) {
	dir := t.TempDir()
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(filepath.Join(dir, "state.dat")); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}
	p1 := Profile{ID: "p1", SubID: "sub-a", Name: "DE #1", Protocol: "vless"}
	p2 := Profile{ID: "p2", SubID: "sub-a", Name: "PL #2", Protocol: "vless"}
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-a", Name: "Alpha", URL: "https://a.invalid/sub", OwnerTags: []string{"OwnerTag"}}, []Profile{p1, p2})

	// User renames p1 and sets custom icon on p1 + custom sub icon
	_, _ = svc.SetLocationOverride("p1", custom.LocationOverride{CustomName: "Моя Германия"})
	_, _ = svc.SetProfileIcon("p1", "flag:DE")
	_, _ = svc.SetSubscriptionIcon("sub-a", "flag:EU")

	// Refresh removes p2 and adds p3
	p3 := Profile{ID: "p3", SubID: "sub-a", Name: "FI #3", Protocol: "vless"}
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-a", Name: "Alpha", URL: "https://a.invalid/sub", OwnerTags: []string{"OwnerTag"}}, []Profile{p1, p3})

	subs := svc.GetSubscriptions()
	if len(subs) != 1 || subs[0].LastRefreshDiff == nil {
		t.Fatalf("expected LastRefreshDiff on refresh, got %+v", subs)
	}
	diff := subs[0].LastRefreshDiff
	if len(diff.AddedNames) != 1 || diff.AddedNames[0] != "FI #3" || len(diff.RemovedNames) != 1 || diff.RemovedNames[0] != "PL #2" {
		t.Fatalf("unexpected added/removed diff: %+v", diff)
	}
	if diff.UserRenamedCount != 1 || diff.UserIconCount != 1 {
		t.Fatalf("expected 1 user rename & 1 user icon preserved, got %+v", diff)
	}

	// ResetSubscriptionCustomizations ("Вернуть всё как в ключе") must clear custom name, icon, sub icon, and diff!
	profsAfter, err := svc.ResetSubscriptionCustomizations("sub-a")
	if err != nil {
		t.Fatalf("ResetSubscriptionCustomizations failed: %v", err)
	}
	for _, p := range profsAfter {
		if p.CustomIcon != "" {
			t.Fatalf("expected profile customIcon cleared, got %q", p.CustomIcon)
		}
	}
	if ov := svc.GetLocationCustomizations().Overrides["p1"]; ov.CustomName != "" {
		t.Fatalf("expected custom location name cleared, got %+v", ov)
	}
	subsAfter := svc.GetSubscriptions()
	if subsAfter[0].CustomIcon != "" || subsAfter[0].LastRefreshDiff != nil {
		t.Fatalf("expected sub custom icon & diff cleared, got %+v", subsAfter[0])
	}
}

func TestV150_UserPresetsRespectOwnerLocksAndPersistUI(t *testing.T) {
	dir := t.TempDir()
	storeFile := filepath.Join(dir, "state.dat")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storeFile); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	// Persist 2D map mode, collapsed map, custom filter bar, and startup auto-tasks
	app := svc.GetAppearanceSettings()
	app.RouteMapMode = "2d"
	app.RouteMapCollapsed = true
	app.TrafficBarStyle = "compact"
	app.ProtocolFilters = []ProtocolFilterChip{
		{ID: "ALL", Label: "Все", MatchType: "all", MatchValue: "all"},
		{ID: "tr:xhttp", Label: "Мой XHTTP", MatchType: "transport", MatchValue: "xhttp"},
	}
	svc.UpdateAppearanceSettings(app)

	autoCfg := automation.DefaultConfig()
	autoCfg.AutoRefreshOnOpen = true
	autoCfg.AutoPingOnOpen = true
	autoCfg.AutoPingAfterRefresh = true
	autoCfg.StartMinimized = true
	if _, err := svc.UpdateAutomationConfig(autoCfg); err != nil {
		t.Fatalf("UpdateAutomationConfig failed: %v", err)
	}

	// Save named preset
	presets, err := svc.SaveUserPreset("Рабочий профиль", "2D карта + XHTTP")
	if err != nil || len(presets) != 1 {
		t.Fatalf("SaveUserPreset failed: err=%v presets=%+v", err, presets)
	}

	// Add subscription whose owner LOCKED Ping, Routing, and TSPU 16KB
	svc.replaceSubscriptionProfiles(Subscription{
		ID:       "sub-locked",
		Name:     "Locked Key",
		URL:      "https://locked.invalid/sub",
		LockTSPU: true,
		OwnerPolicy: &SubscriptionOwnerPolicy{
			LockPing:    true,
			LockRouting: true,
		},
	}, []Profile{{ID: "lp1", SubID: "sub-locked", Name: "DE", Protocol: "vless"}})

	// Apply preset to locked subscription -> MUST skip locked Ping, Routing, TSPU while applying allowed sections!
	rep, err := svc.ApplyUserPreset(presets[0].ID, "sub-locked")
	if err != nil {
		t.Fatalf("ApplyUserPreset failed: %v", err)
	}
	if len(rep.Applied) == 0 || len(rep.SkippedLocked) < 2 {
		t.Fatalf("expected applied sections AND skipped owner-locked sections, got %+v", rep)
	}

	// Reload DPAPI storage and verify 2D map, filters, automation flags, and presets survive restart!
	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storeFile); err != nil {
		t.Fatalf("reload AttachStorage failed: %v", err)
	}
	app2 := svc2.GetAppearanceSettings()
	if app2.RouteMapMode != "2d" || !app2.RouteMapCollapsed || app2.TrafficBarStyle != "compact" || len(app2.ProtocolFilters) != 2 {
		t.Fatalf("appearance 2D/filters did not persist: %+v", app2)
	}
	auto2 := svc2.GetAutomationConfig()
	if !auto2.AutoRefreshOnOpen || !auto2.StartMinimized || !auto2.AutoPingAfterRefresh {
		t.Fatalf("automation startup flags did not persist: %+v", auto2)
	}
	if len(svc2.GetUserPresets()) != 1 {
		t.Fatalf("user presets did not persist across restart")
	}
}
