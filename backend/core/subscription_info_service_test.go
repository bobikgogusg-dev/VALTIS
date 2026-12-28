package core

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"valtis-next/backend/custom"
	"valtis-next/backend/probe"
)

func TestGetKeyAndLocationSummary(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(nil))
	now := time.Date(2026, 12, 13, 18, 0, 0, 0, time.UTC)

	svc.mu.Lock()
	svc.subscriptions = []Subscription{
		{
			ID:           "sub-1",
			Name:         "Main VPN",
			URL:          "https://sub.example.com/key/abc",
			Upload:       1 << 30,
			Download:     4 << 30,
			Total:        10 << 30,
			Expire:       now.Add(15 * 24 * time.Hour).Unix(),
			UpdatedAt:    now.Add(-25 * time.Minute).Unix(),
			ProfileCount: 3,
		},
		{
			ID:        "sub-expired",
			Name:      "Old Sub",
			URL:       "https://expired.example.com/sub",
			Expire:    now.Add(-48 * time.Hour).Unix(),
			UpdatedAt: now.Add(-3 * time.Hour).Unix(),
		},
	}
	svc.profiles = []Profile{
		{ID: "p1", SubID: "sub-1", Name: "Warsaw Fast", Protocol: "valtis-aegis", Address: "1.2.3.4", Port: 443, LatencyMs: 42},
		{ID: "p2", SubID: "sub-1", Name: "Timeout Node", Protocol: "vless", Address: "192.0.2.1", Port: 443, LatencyMs: -1},
		{ID: "p3", SubID: "sub-1", Name: "Fresh Node", Protocol: "anytls", Address: "5.6.7.8", Port: 443, LatencyMs: 0},
		{ID: "p4", SubID: "sub-1", Name: "Confirmed Refused", Protocol: "vless", Address: "192.0.2.9", Port: 443, LatencyMs: -1},
	}
	svc.mu.Unlock()
	svc.ensureProbeEngine()
	// Timeout without refusal MUST be classified as inconclusive (NEVER "dead" / "мертва")
	svc.probeOrch.RecordQuickResult(probe.QuickResult{
		LocationID: "p2",
		Status:     probe.QuickStatusTimeout,
		LatencyMs:  -1,
		ErrorCode:  "timeout",
	})
	// Confirmed connection refused MUST be classified as dead with concrete evidence reason
	svc.probeOrch.RecordQuickResult(probe.QuickResult{
		LocationID: "p4",
		Status:     probe.QuickStatusError,
		LatencyMs:  -1,
		ErrorCode:  "connection refused",
	})

	if _, err := svc.SetLocationOverride("p1", custom.LocationOverride{
		CustomName: "Варшава VIP",
		Tags:       []string{"#VIP", "#4K"},
		Group:      "Европа",
	}); err != nil {
		t.Fatalf("SetLocationOverride: %v", err)
	}

	sum := svc.buildKeyAndLocationSummary(now)
	if len(sum.Keys) != 2 {
		t.Fatalf("expected 2 keys, got %d", len(sum.Keys))
	}
	if sum.Keys[0].Host != "sub.example.com" || sum.Keys[0].IsExpired || sum.Keys[0].DaysRemaining < 15 || sum.Keys[0].UsedPercent < 49.9 || sum.Keys[0].UsedPercent > 50.1 {
		t.Fatalf("unexpected key[0]: %+v", sum.Keys[0])
	}
	if !sum.Keys[1].IsExpired || sum.Keys[1].DaysRemaining != 0 {
		t.Fatalf("expected key[1] expired, got %+v", sum.Keys[1])
	}
	if sum.TotalLocations != 4 || sum.AliveLocations != 1 || sum.InconclusiveLocations != 1 || sum.DeadLocations != 1 || sum.UnknownLocations != 1 {
		t.Fatalf("unexpected health breakdown: total=%d alive=%d inconclusive=%d dead=%d unknown=%d",
			sum.TotalLocations, sum.AliveLocations, sum.InconclusiveLocations, sum.DeadLocations, sum.UnknownLocations)
	}
	if sum.Locations[0].Name != "Варшава VIP" || sum.Locations[0].Status != "alive" || sum.Locations[0].StatusLabel != "работает" {
		t.Fatalf("expected custom rename + alive status, got %+v", sum.Locations[0])
	}
	if sum.Locations[1].Status != "inconclusive" || strings.Contains(sum.Locations[1].StatusLabel, "мертв") {
		t.Fatalf("timeout node MUST be inconclusive, never dead/мертва: %+v", sum.Locations[1])
	}
	if sum.Locations[2].Status != "unknown" {
		t.Fatalf("expected fresh node unknown, got %+v", sum.Locations[2])
	}
	if sum.Locations[3].Status != "dead" || sum.Locations[3].StatusReason == "" {
		t.Fatalf("expected confirmed refused node dead with concrete reason, got %+v", sum.Locations[3])
	}
}

func TestSubscriptionPinCollapsePreservationAndDelete(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(nil))
	sub1 := Subscription{ID: "sub-a", Name: "Alpha Sub", URL: "https://a.example/sub", ProfileCount: 1}
	sub2 := Subscription{ID: "sub-b", Name: "Beta Sub", URL: "https://b.example/sub", ProfileCount: 1}

	svc.replaceSubscriptionProfiles(sub1, []Profile{
		{ID: "a1", SubID: "sub-a", Name: "DE Alpha", Protocol: "vless", Address: "1.1.1.1", Port: 443, RawURI: "vless://u@1.1.1.1:443#DE"},
	})
	svc.replaceSubscriptionProfiles(sub2, []Profile{
		{ID: "b1", SubID: "sub-b", Name: "NL Beta", Protocol: "vless", Address: "2.2.2.2", Port: 443, RawURI: "vless://u@2.2.2.2:443#NL"},
	})
	svc.upsertProfiles([]Profile{
		{ID: "m1", SubID: "", Name: "Manual Key", Protocol: "vless", Address: "3.3.3.3", Port: 443, RawURI: "vless://u@3.3.3.3:443#Manual"},
	})

	// Pinning Beta moves it ahead of Alpha
	subs := svc.ToggleSubscriptionPin("sub-b")
	if len(subs) != 2 || subs[0].ID != "sub-b" || !subs[0].Pinned || subs[1].Pinned {
		t.Fatalf("expected pinned sub-b first, got %+v", subs)
	}
	subs = svc.ToggleSubscriptionCollapse("sub-b")
	if !subs[0].Collapsed {
		t.Fatalf("expected sub-b collapsed, got %+v", subs[0])
	}

	// Refreshing Beta preserves both Pinned and Collapsed state
	svc.replaceSubscriptionProfiles(Subscription{ID: "sub-b", Name: "Beta Sub v2", URL: "https://b.example/sub", ProfileCount: 1}, []Profile{
		{ID: "b1", SubID: "sub-b", Name: "NL Beta v2", Protocol: "vless", Address: "2.2.2.2", Port: 443, RawURI: "vless://u@2.2.2.2:443#NL2"},
	})
	subs = svc.GetSubscriptions()
	if subs[0].ID != "sub-b" || !subs[0].Pinned || !subs[0].Collapsed || subs[0].Name != "Beta Sub v2" {
		t.Fatalf("refresh lost pin/collapse state: %+v", subs[0])
	}

	// Collapse/expand all + manual section toggle
	svc.SetAllSubscriptionsCollapsed(true)
	if !svc.GetSettings().ManualCollapsed {
		t.Fatal("expected manual group collapsed")
	}
	svc.ToggleSubscriptionPin("__manual__")
	if !svc.GetSettings().ManualPinned {
		t.Fatal("expected manual group pinned")
	}
	svc.ToggleSubscriptionCollapse("__manual__")
	if svc.GetSettings().ManualCollapsed {
		t.Fatal("expected manual group expanded after toggle")
	}

	// Delete Alpha removes only Alpha's profiles and archives them; Beta + Manual remain intact
	profs, err := svc.DeleteSubscription("sub-a")
	if err != nil {
		t.Fatalf("DeleteSubscription failed: %v", err)
	}
	if len(profs) != 2 {
		t.Fatalf("expected 2 remaining profiles (Beta + Manual), got %d", len(profs))
	}
	if len(svc.GetLocationCustomizations().Deleted) == 0 {
		t.Fatal("expected deleted subscription profile archived into 7-day cache")
	}
	if _, err := svc.DeleteSubscription("missing"); err == nil {
		t.Fatal("expected error deleting unknown subscription")
	}
}

func TestFetchSubscriptionDescriptionAndQuickLinks(t *testing.T) {
	descText := "Обход белых списков РФ · новости https://status.provider.example"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("profile-title", "base64:"+base64.StdEncoding.EncodeToString([]byte("Example Proxy")))
		w.Header().Set("announce", "base64:"+base64.StdEncoding.EncodeToString([]byte(descText)))
		w.Header().Set("profile-web-page-url", "https://provider.example/cabinet")
		w.Header().Set("support-url", "https://t.me/provider_support_example")
		w.Header().Set("announce-url", "https://provider.example/news")
		w.Header().Set("subscription-userinfo", "upload=1073741824; download=2147483648; total=10737418240; expire=1797724800")
		_, _ = w.Write([]byte("vless://11111111-1111-1111-1111-111111111111@198.51.100.103:443?security=reality&pbk=testkey123456789012345678901234567890123456&sni=www.microsoft.com#FI%20WhiteList\n"))
	}))
	defer srv.Close()

	sub, profs, err := FetchSubscription(srv.URL+"/sub/demo", FetchOptions{})
	if err != nil {
		t.Fatalf("FetchSubscription failed: %v", err)
	}
	if len(profs) != 1 || sub.Name != "Example Proxy" {
		t.Fatalf("unexpected sub/profs: %+v %d", sub, len(profs))
	}
	if sub.Description != descText {
		t.Fatalf("expected decoded description %q, got %q", descText, sub.Description)
	}
	if sub.WebPageURL != "https://provider.example/cabinet" || sub.SupportURL != "https://t.me/provider_support_example" || sub.AnnounceURL != "https://provider.example/news" {
		t.Fatalf("unexpected metadata URLs: %+v", sub)
	}
	if len(sub.QuickLinks) < 4 {
		t.Fatalf("expected >= 4 deduplicated quick links (cabinet, support TG, announce, embedded status), got %+v", sub.QuickLinks)
	}
	hasTG := false
	for _, ql := range sub.QuickLinks {
		if ql.Kind == "support" && strings.Contains(ql.Label, "TG") {
			hasTG = true
		}
	}
	if !hasTG {
		t.Fatalf("expected Telegram support label inferred, got %+v", sub.QuickLinks)
	}

	// Unsafe URL schemes must be rejected strictly
	svc := NewCoreService(NewSingBoxEngine(nil))
	for _, bad := range []string{"javascript:alert(1)", "file:///C:/Windows/System32/cmd.exe", "cmd://calc", ""} {
		if sanitizeMetaURL(bad) != "" {
			t.Fatalf("expected unsafe url %q to be rejected", bad)
		}
		if err := svc.OpenExternalURL(bad); err == nil {
			t.Fatalf("expected OpenExternalURL to reject %q", bad)
		}
	}
}
