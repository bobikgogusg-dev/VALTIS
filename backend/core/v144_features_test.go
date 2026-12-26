package core

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sagernet/sing-box/common/srs"
	"github.com/sagernet/sing-box/constant"
	"github.com/sagernet/sing-box/option"

	"valtis-next/backend/autoswitch"
	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

func TestV144_XHTTPTransportLabelAndHideIPLock(t *testing.T) {
	uri := "vless://11111111-2222-3333-4444-555555555555@203.0.113.42:443?type=xhttp&security=reality&sni=www.microsoft.com&fp=chrome&pbk=4v8q7c6r5t4y3u2i1o0p9a8s7d6f5g4h3j2k1l0m9n8&sid=a1b2c3d4&path=%2Fcdn&mode=auto#US-XHTTP"
	p, err := ParseURI(uri)
	if err != nil {
		t.Fatalf("ParseURI xhttp failed: %v", err)
	}
	tr, ok := p.Outbound["transport"].(map[string]any)
	if !ok || tr["type"] != "xhttp" {
		t.Fatalf("expected transport.type == xhttp (NOT httpupgrade), got %+v", p.Outbound["transport"])
	}
	if !RequiresXrayCore(p) {
		t.Fatalf("expected XHTTP VLESS profile to require Xray-core sidecar")
	}

	// Verify hide-server-ip locked subscription preserves transport.type == "xhttp" when RawURI is redacted
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.replaceSubscriptionProfiles(Subscription{
		ID:           "sub-lock",
		Name:         "Locked Sub",
		URL:          "https://example.invalid/locked",
		HideServerIP: true,
	}, []Profile{p})
	got := svc.GetProfiles()
	if len(got) != 1 {
		t.Fatalf("expected 1 profile, got %d", len(got))
	}
	if got[0].RawURI != "" || got[0].Address != "" {
		t.Fatalf("hide-server-ip failed to redact rawUri/address: %+v", got[0])
	}
	ltr, ok := got[0].Outbound["transport"].(map[string]any)
	if !ok || ltr["type"] != "xhttp" {
		t.Fatalf("locked outbound lost xhttp transport label: %+v", got[0].Outbound)
	}
}

func TestV144_SubscriptionDeduplicationAndURLRefresh(t *testing.T) {
	dupPayload := strings.Join([]string{
		"vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443?type=xhttp&security=reality&pbk=abc123456&sni=example.com#Node-A",
		"vless://11111111-1111-1111-1111-111111111111@203.0.113.10:443?type=xhttp&security=reality&pbk=abc123456&sni=example.com#Node-A",
		"vless://22222222-2222-2222-2222-222222222222@203.0.113.11:443?type=grpc&security=reality&pbk=abc123456&sni=example.com#Node-B",
	}, "\n")
	profs, skipped, err := ParseSubscriptionWithStats(dupPayload)
	if err != nil {
		t.Fatalf("ParseSubscriptionWithStats failed: %v", err)
	}
	if skipped != 0 || len(profs) != 2 {
		t.Fatalf("expected exact dedup to 2 unique profiles (skipped=0), got len=%d skipped=%d", len(profs), skipped)
	}

	// Re-importing the same URL even with a changed sub.ID MUST NOT double profiles!
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-orig", Name: "Sub 1", URL: "https://example.invalid/sub"}, profs)
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-new-id", Name: "Sub 1", URL: "https://example.invalid/sub"}, profs)
	all := svc.GetProfiles()
	if len(all) != 2 {
		t.Fatalf("expected 2 profiles after URL refresh (zero duplication), got %d", len(all))
	}
	for _, p := range all {
		if p.SubID != "sub-orig" {
			t.Fatalf("expected preserved original SubID=sub-orig, got %q", p.SubID)
		}
	}
}

func TestV144_AutoSwitchSubScopedAndNeverAutoLTE(t *testing.T) {
	// Verify LTE token detector catches numbered LTE labels too and avoids false positives on regular words
	for _, shouldBeLTE := range []string{"LTE-AUTO", "LTE1", "LTE15GB", "РФ · LTE 15 ГБ", "Белые списки (Мобильный)", "4G+ / 5G Резерв", "Mobile Only"} {
		if !autoswitch.IsLTELocationName(shouldBeLTE) {
			t.Fatalf("expected %q to be detected as LTE/mobile location", shouldBeLTE)
		}
	}
	for _, regular := range []string{"Германия · Быстрый Wi-Fi", "Польша · Elite 25G", "Нидерланды · Complete XHTTP", "США · 4GB Plan"} {
		if autoswitch.IsLTELocationName(regular) {
			t.Fatalf("false positive LTE detection on %q", regular)
		}
	}

	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	pSub1LTE := Profile{ID: "s1-lte", SubID: "sub-1", Name: "LTE-AUTO · Мобильный", Protocol: "vless", LatencyMs: 12}
	pSub1Reg := Profile{ID: "s1-reg", SubID: "sub-1", Name: "Германия · Wi-Fi", Protocol: "vless", LatencyMs: 85}
	pSub2Fast := Profile{ID: "s2-fast", SubID: "sub-2", Name: "Финляндия · Другой ключ", Protocol: "vless", LatencyMs: 15}
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-1", Name: "Key 1", URL: "https://sub1.invalid"}, []Profile{pSub1LTE, pSub1Reg})
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-2", Name: "Key 2", URL: "https://sub2.invalid"}, []Profile{pSub2Fast})
	_ = svc.SelectProfile("s1-reg")

	// Auto-Select MUST stay in sub-1 AND MUST NOT pick s1-lte (even though 12ms < 85ms) or s2-fast (15ms < 85ms)!
	chosenID, err := svc.SelectAutoBestServer()
	if err != nil {
		t.Fatalf("SelectAutoBestServer failed: %v", err)
	}
	if chosenID != "s1-reg" {
		t.Fatalf("AutoSelect violated sub-scope or no-auto-LTE rule: picked %q instead of s1-reg", chosenID)
	}

	// If a subscription ONLY contains LTE locations, Auto-Select must refuse instead of silently activating LTE.
	svcLTEOnly := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svcLTEOnly.replaceSubscriptionProfiles(Subscription{ID: "sub-lte", Name: "LTE Only", URL: "https://lte.invalid"}, []Profile{
		{ID: "only-lte", SubID: "sub-lte", Name: "РФ · LTE", Protocol: "vless", LatencyMs: 20},
	})
	if id, err := svcLTEOnly.SelectAutoBestServer(); err == nil {
		t.Fatalf("expected error when only LTE locations exist in active sub, but got id=%q", id)
	}
}

func TestV144_SubscriptionIconAndExpiryPersistence(t *testing.T) {
	dir := t.TempDir()
	storeFile := filepath.Join(dir, "state.dat")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storeFile); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}
	sub := Subscription{
		ID:     "sub-exp",
		Name:   "Demo Sub",
		URL:    "https://demo.invalid/sub",
		Expire: time.Now().Add(15 * 24 * time.Hour).Unix(),
	}
	svc.replaceSubscriptionProfiles(sub, []Profile{{ID: "p1", SubID: "sub-exp", Name: "DE", Protocol: "vless"}})

	// Valid transparent 1x1 PNG data URL
	png1x1 := "img:data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="
	if _, err := svc.SetSubscriptionIcon("sub-exp", png1x1); err != nil {
		t.Fatalf("SetSubscriptionIcon valid PNG failed: %v", err)
	}
	// Reject unsafe remote HTTP tracking pixel & active SVG script
	if _, err := svc.SetSubscriptionIcon("sub-exp", "https://evil.invalid/track.png"); err == nil {
		t.Fatalf("expected remote http icon URL to be rejected")
	}
	badSVG := "img:data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString([]byte(`<svg onload="alert(1)"><script>x</script></svg>`))
	if _, err := svc.SetSubscriptionIcon("sub-exp", badSVG); err == nil {
		t.Fatalf("expected SVG with script/onload to be rejected")
	}

	// Custom per-subscription expiry display + global appearance expiry defaults
	if _, err := svc.SetSubscriptionExpiryDisplay("sub-exp", "countdown", "Осталось", 10); err != nil {
		t.Fatalf("SetSubscriptionExpiryDisplay failed: %v", err)
	}
	app := svc.GetAppearanceSettings()
	app.ExpiryFormat = "days_only"
	app.ExpiryBadgeStyle = "pill"
	app.ExpiryWarnDays = 5
	app.ExpiryLabel = "Ключ"
	svc.UpdateAppearanceSettings(app)

	// Refresh subscription and verify custom icon + expiry display survive refresh AND DPAPI restart
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-exp", Name: "Demo Sub v2", URL: "https://demo.invalid/sub", Expire: sub.Expire}, []Profile{{ID: "p1", SubID: "sub-exp", Name: "DE", Protocol: "vless"}})

	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storeFile); err != nil {
		t.Fatalf("reload AttachStorage failed: %v", err)
	}
	subs2 := svc2.GetSubscriptions()
	if len(subs2) != 1 || subs2[0].CustomIcon != png1x1 || subs2[0].ExpiryFormat != "countdown" || subs2[0].ExpiryLabel != "Осталось" || subs2[0].ExpiryWarnDays != 10 {
		t.Fatalf("subscription icon/expiry did not survive refresh+reload: %+v", subs2)
	}
	app2 := svc2.GetAppearanceSettings()
	if app2.ExpiryFormat != "days_only" || app2.ExpiryBadgeStyle != "pill" || app2.ExpiryWarnDays != 5 || app2.ExpiryLabel != "Ключ" {
		t.Fatalf("appearance expiry settings did not persist: %+v", app2)
	}
}

func TestV144_CustomRoutingGitHubHappAndSRS(t *testing.T) {
	// 1. GitHub blob -> raw URL normalization
	gotRaw := routing.NormalizeGitHubURL("https://github.com/SagerNet/sing-geosite/blob/rule-set/geosite-netflix.srs")
	wantRaw := "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-netflix.srs"
	if gotRaw != wantRaw {
		t.Fatalf("NormalizeGitHubURL mismatch: got %q want %q", gotRaw, wantRaw)
	}

	// 2. Import Happ deep link (`happ://routing/onadd/...`), remote .srs, and domain list
	routing.SetAllowLoopbackCustomRuleSetForTest(true)
	defer routing.SetAllowLoopbackCustomRuleSetForTest(false)

	// Build a REAL binary sing-box .srs file using srs.Write so real srs.Read validation is exercised!
	var validSRSBuf bytes.Buffer
	if err := srs.Write(&validSRSBuf, option.PlainRuleSet{
		Rules: []option.HeadlessRule{
			{
				Type: constant.RuleTypeDefault,
				DefaultOptions: option.DefaultHeadlessRule{
					DomainSuffix: []string{"netflix.com"},
				},
			},
		},
	}, constant.RuleSetVersion2); err != nil {
		t.Fatalf("srs.Write failed: %v", err)
	}
	validSRSBytes := validSRSBuf.Bytes()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/test.srs":
			_, _ = w.Write(validSRSBytes)
		case "/corrupt.srs":
			_, _ = w.Write([]byte{'S', 'R', 'S', 0xFF, 0xFF, 0xFF})
		case "/list.txt":
			_, _ = w.Write([]byte("# comment\nDOMAIN-SUFFIX,netflix.com\nIP-CIDR,198.51.100.0/24\n||tracker.example^\n"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(filepath.Join(dir, "state.dat")); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	// Corrupt .srs MUST be rejected by sing-box srs.Read before touching disk!
	if _, err := svc.ImportCustomRuleSet(srv.URL+"/corrupt.srs", "Bad SRS", "proxy"); err == nil {
		t.Fatalf("expected corrupt binary .srs to be rejected by srs.Read")
	}

	// 2a. Valid remote binary .srs
	sets, err := svc.ImportCustomRuleSet(srv.URL+"/test.srs", "Custom SRS", "proxy")
	if err != nil || len(sets) != 1 || sets[0].Format != "srs" {
		t.Fatalf("ImportCustomRuleSet .srs failed: err=%v sets=%+v", err, sets)
	}

	// 2b. Remote plain/Clash/AdGuard list
	sets, err = svc.ImportCustomRuleSet(srv.URL+"/list.txt", "Custom List", "direct")
	if err != nil || len(sets) != 2 || sets[1].Format != "domains" || sets[1].RuleCount != 3 {
		t.Fatalf("ImportCustomRuleSet list failed: err=%v sets=%+v", err, sets)
	}

	// 2c. Happ routing deep link pasted directly via ImportProfiles
	happJSON, _ := json.Marshal(map[string]any{
		"Name":        "Happ Smart Pack",
		"DirectSites": []string{"domain:sberbank.ru", "gosuslugi.ru"},
		"ProxySites":  []string{"domain:youtube.com", "198.51.100.10"},
		"BlockSites":  []string{"full:ads.example.net"},
	})
	happLink := "happ://routing/onadd/" + base64.StdEncoding.EncodeToString(happJSON)
	if _, err := svc.ImportProfiles(happLink); err != nil {
		t.Fatalf("ImportProfiles(happ://routing/onadd/...) failed: %v", err)
	}
	sets = svc.GetCustomRuleSets()
	if len(sets) != 3 || sets[2].Format != "happ" || sets[2].Name != "Happ Smart Pack" || sets[2].RuleCount != 5 {
		t.Fatalf("Happ routing import mismatch: %+v", sets)
	}

	// 2d. Verify BuildSingBoxJSON includes all enabled custom rule_sets & rules!
	cfgJSON, err := BuildSingBoxJSON(RuntimeConfig{
		Profile: Profile{
			ID:       "p-out",
			Name:     "DE",
			Protocol: "vless",
			Address:  "203.0.113.5",
			Port:     443,
			Outbound: map[string]any{"type": "vless", "server": "203.0.113.5", "server_port": 443, "uuid": "11111111-1111-1111-1111-111111111111"},
		},
		Mode:                 "proxy",
		MixedPort:            2080,
		RuleSet:              routing.DefaultRuleSet(),
		CustomRuleSets:       sets,
		ActiveRoutingProfile: routing.ProfileSmart,
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON with custom rule-sets failed: %v", err)
	}
	txt := string(cfgJSON)
	if !strings.Contains(txt, `"custom-`+sets[0].ID+`"`) || !strings.Contains(txt, `"custom-`+sets[2].ID+`-direct"`) || !strings.Contains(txt, `"custom-`+sets[2].ID+`-proxy"`) || !strings.Contains(txt, `"custom-`+sets[2].ID+`-reject"`) {
		t.Fatalf("BuildSingBoxJSON missing custom rule_set tags: %s", txt)
	}

	// 2d-global. ProfileGlobal MUST preserve 100% full-tunnel guarantee (exclude custom direct rules!)
	globalJSON, err := BuildSingBoxJSON(RuntimeConfig{
		Profile: Profile{
			ID:       "p-out",
			Name:     "DE",
			Protocol: "vless",
			Address:  "203.0.113.5",
			Port:     443,
			Outbound: map[string]any{"type": "vless", "server": "203.0.113.5", "server_port": 443, "uuid": "11111111-1111-1111-1111-111111111111"},
		},
		Mode:                 "proxy",
		MixedPort:            2080,
		RuleSet:              routing.DefaultRuleSet(),
		CustomRuleSets:       sets,
		ActiveRoutingProfile: routing.ProfileGlobal,
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON ProfileGlobal failed: %v", err)
	}
	if strings.Contains(string(globalJSON), `"custom-`) {
		t.Fatalf("ProfileGlobal must NOT include custom rule-sets (full-tunnel guarantee violated)")
	}

	// 2e. Verify VPN-ON timeout & concurrency constants
	if ActiveVPNURLTestTimeout < 6000*time.Millisecond || ActiveVPNMaxConcurrency > 6 {
		t.Fatalf("unexpected VPN-ON ping defaults: timeout=%v maxConc=%d", ActiveVPNURLTestTimeout, ActiveVPNMaxConcurrency)
	}
	if probe.NormalizeQuickPingMode("") == "" {
		t.Fatalf("unexpected empty default ping mode")
	}
}
