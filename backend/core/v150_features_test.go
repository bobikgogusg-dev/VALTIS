package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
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
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)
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

func TestV150_OwnerUpdateCardsBellBadgeAndResetToKeyDefaults(t *testing.T) {
	dir := t.TempDir()
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(filepath.Join(dir, "state.dat")); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}
	// 1. Parse owner update cards from HTTP header (JSON array with 2 cards)
	hdr := http.Header{}
	hdr.Set("valtis-updates", `[{"id":"u1","title":"Добавили LTE-AUTO","body":"Теперь есть автовыбор для белых списков","badge":"NEW","tone":"success","date":"26.12.2026","url":"https://example.com/news"},{"id":"u2","title":"Защита ТСПУ","body":"Включен анти-16КБ профиль","badge":"ВАЖНО","tone":"warn"}]`)
	subParsed := &Subscription{ID: "sub-a", Name: "Alpha", URL: "https://a.invalid/sub", OwnerTags: []string{"OwnerTag"}}
	parseSubMetadata(hdr, "", subParsed)
	if len(subParsed.Updates) != 2 || subParsed.UpdatesHash == "" {
		t.Fatalf("expected 2 parsed owner update cards + hash, got %+v", subParsed.Updates)
	}

	p1 := Profile{ID: "p1", SubID: "sub-a", Name: "DE #1", Protocol: "vless"}
	p2 := Profile{ID: "p2", SubID: "sub-a", Name: "PL #2", Protocol: "vless"}
	svc.replaceSubscriptionProfiles(*subParsed, []Profile{p1, p2})

	// User renames p1 and sets custom icon on p1 + custom sub icon
	_, _ = svc.SetLocationOverride("p1", custom.LocationOverride{CustomName: "Моя Германия"})
	_, _ = svc.SetProfileIcon("p1", "flag:DE")
	_, _ = svc.SetSubscriptionIcon("sub-a", "flag:EU")

	// Hide update card & mark read -> unread dot must clear, hidden stays persisted!
	subs := svc.SetSubscriptionUpdatesState("sub-a", true, true)
	if !subs[0].UpdatesHidden || subs[0].UpdatesReadHash != subParsed.UpdatesHash {
		t.Fatalf("expected updates hidden & read hash persisted, got %+v", subs[0])
	}

	// Refresh with rotated profiles + a BRAND NEW owner update -> noisy LastRefreshDiff stays nil,
	// hidden stays true, AND UpdatesHash != UpdatesReadHash so unread bell glows!
	hdr2 := http.Header{}
	hdr2.Set("valtis-updates", `[{"id":"u3","title":"Новые узлы Hysteria2","body":"Финляндия и Швеция доступны","badge":"NEW","tone":"info"}]`)
	subParsed2 := &Subscription{ID: "sub-a", Name: "Alpha", URL: "https://a.invalid/sub", OwnerTags: []string{"OwnerTag"}}
	parseSubMetadata(hdr2, "", subParsed2)
	p3 := Profile{ID: "p3", SubID: "sub-a", Name: "FI #3", Protocol: "vless"}
	svc.replaceSubscriptionProfiles(*subParsed2, []Profile{p1, p3})

	subs2 := svc.GetSubscriptions()
	if subs2[0].LastRefreshDiff != nil {
		t.Fatalf("expected noisy auto location diff to stay nil, got %+v", subs2[0].LastRefreshDiff)
	}
	if !subs2[0].UpdatesHidden || subs2[0].UpdatesHash == subs2[0].UpdatesReadHash {
		t.Fatalf("expected new owner update to trigger unread state while preserving hidden flag: hash=%q read=%q hidden=%v",
			subs2[0].UpdatesHash, subs2[0].UpdatesReadHash, subs2[0].UpdatesHidden)
	}

	// ResetSubscriptionCustomizations ("Вернуть всё как в ключе") must clear custom name, icon, sub icon!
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
	if subsAfter[0].CustomIcon != "" {
		t.Fatalf("expected sub custom icon cleared, got %+v", subsAfter[0])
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

func TestV150HappJSONHysteria2LTEAutoAndDefaultUA(t *testing.T) {
	// 1. Default VALTIS User-Agent identifies cleanly as Valtis/1.5.0; valtis_compat carries Happ/sing-box compatibility.
	ua, strict := ResolveClientUserAgent("valtis", "")
	if strict || ua != "Valtis/1.5.0" {
		t.Fatalf("expected non-strict pure Valtis/1.5.0 default UA, got ua=%q strict=%v", ua, strict)
	}
	compatUA, compatStrict := ResolveClientUserAgent("valtis_compat", "")
	if compatStrict || !strings.Contains(compatUA, "Valtis/1.5.0") || !strings.Contains(compatUA, "Happ/") {
		t.Fatalf("expected valtis_compat UA advertising Happ compatibility, got ua=%q strict=%v", compatUA, compatStrict)
	}

	// 2. Parse Happ-style Xray 26.x JSON array containing:
	//    - Multi-outbound LTE-AUTO balancer with TLS + XHTTP + pinnedPeerCertSha256
	//    - Xray 26.x Hysteria2 outbound (protocol="hysteria", network="hysteria", hysteriaSettings, finalmask salamander)
	//    - Flat Xray 26.x VLESS outbound (settings.address + settings.id without vnext)
	payload := `[
		{
			"remarks": "⚡ Авто · LTE (Белые списки)",
			"burstObservatory": {"subjectSelector": ["lte-"], "pingConfig": {"destination": "https://cp.cloudflare.com/generate_204", "interval": "30s"}},
			"routing": {"balancers": [{"tag": "lte-bal", "selector": ["lte-"], "strategy": {"type": "leastPing"}}]},
			"outbounds": [
				{
					"tag": "lte-1",
					"protocol": "vless",
					"settings": {"vnext": [{"address": "203.0.113.20", "port": 443, "users": [{"id": "11111111-1111-1111-1111-111111111111", "encryption": "none"}]}]},
					"streamSettings": {
						"network": "xhttp",
						"security": "tls",
						"tlsSettings": {"serverName": "cdn.example.com", "pinnedPeerCertSha256": "deadbeef"},
						"xhttpSettings": {"path": "/lte", "mode": "auto"}
					}
				},
				{
					"tag": "lte-2",
					"protocol": "trojan",
					"settings": {"servers": [{"address": "203.0.113.21", "port": 443, "password": "secret"}]},
					"streamSettings": {
						"network": "xhttp",
						"security": "tls",
						"tlsSettings": {"serverName": "cdn2.example.com"},
						"xhttpSettings": {"path": "/lte2", "mode": "auto"}
					}
				}
			]
		},
		{
			"remarks": "Финляндия · Хельсинки | Hysteria2",
			"outbounds": [
				{
					"tag": "hy2-fi",
					"protocol": "hysteria",
					"settings": {"version": 2, "address": "198.51.100.88", "port": 8443},
					"streamSettings": {
						"network": "hysteria",
						"security": "tls",
						"tlsSettings": {"serverName": "hy2.example.com", "alpn": ["h3"]},
						"hysteriaSettings": {"version": 2, "auth": "hy2-pass-123"},
						"finalmask": {"udp": [{"type": "salamander", "settings": {"password": "obfs-pass"}}]}
					}
				}
			]
		},
		{
			"remarks": "Нидерланды · Flat VLESS 26",
			"outbounds": [
				{
					"tag": "nl-flat",
					"protocol": "vless",
					"settings": {"address": "198.51.100.99", "port": 443, "id": "22222222-2222-2222-2222-222222222222", "encryption": "none"},
					"streamSettings": {
						"network": "grpc",
						"security": "reality",
						"realitySettings": {"serverName": "example.org", "publicKey": "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "shortId": "abcd"},
						"grpcSettings": {"serviceName": "grpc-nl"}
					}
				}
			]
		}
	]`
	profs, skipped, err := ParseSubscriptionWithStats(payload)
	if err != nil {
		t.Fatalf("ParseSubscriptionWithStats failed: %v", err)
	}
	if skipped != 0 || len(profs) != 3 {
		t.Fatalf("expected 3 profiles and 0 skipped, got len=%d skipped=%d", len(profs), skipped)
	}
	if !strings.Contains(profs[0].Name, "Авто · LTE") || profs[0].RawXrayJSON == "" || !RequiresXrayCore(profs[0]) {
		t.Fatalf("LTE-AUTO JSON profile not preserved properly: %+v", profs[0])
	}
	if profs[1].Protocol != "hysteria2" || profs[1].Port != 8443 || profs[1].RawXrayJSON == "" {
		t.Fatalf("Hysteria2 Xray JSON profile not parsed properly: %+v", profs[1])
	}
	if tlsMap, ok := profs[1].Outbound["tls"].(map[string]any); ok {
		if _, hasUTLS := tlsMap["utls"]; hasUTLS {
			t.Fatalf("hysteria2 outbound must not emit sing-box uTLS field: %+v", tlsMap)
		}
	}
	if profs[2].Protocol != "vless" || profs[2].Address != "198.51.100.99" {
		t.Fatalf("flat Xray 26.x VLESS JSON profile not parsed properly: %+v", profs[2])
	}
	// Verify both LTE-AUTO and Hysteria2 build clean Xray sidecar configs!
	if _, err := BuildXrayConfigJSONWithAuth(profs[0], 19001, "u", "p"); err != nil {
		t.Fatalf("BuildXrayConfigJSONWithAuth(LTE-AUTO) failed: %v", err)
	}
	if _, err := BuildXrayConfigJSONWithAuth(profs[1], 19002, "u", "p"); err != nil {
		t.Fatalf("BuildXrayConfigJSONWithAuth(Hysteria2) failed: %v", err)
	}
}
