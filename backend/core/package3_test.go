package core

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"valtis-next/backend/routing"
)

func TestPackage3SRSRuleSetsMultiHopAndPerSubRouting(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	svc := NewCoreService(nil)

	// 1. Validate sing-box 1.14 ParseSingBoxOptions with local binary .srs rule_sets + Multi-Hop detour
	srsDir := t.TempDir()
	for _, e := range routing.SRSCatalog() {
		if err := os.WriteFile(filepath.Join(srsDir, e.Tag+".srs"), []byte{'S', 'R', 'S', 0x01, 0x00}, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	toggles := routing.DefaultServiceRoutingToggles()

	exitURI := "vless://11111111-2222-3333-4444-555555555555@198.51.100.30:443?encryption=none&security=tls&sni=exit.example.com#Netherlands%20Exit"
	entryURI := "vless://22222222-2222-3333-4444-555555555555@198.51.100.31:443?encryption=none&security=tls&sni=entry.example.com#RU%20Entry"
	exitP, err := ParseURI(exitURI)
	if err != nil {
		t.Fatal(err)
	}
	entryP, err := ParseURI(entryURI)
	if err != nil {
		t.Fatal(err)
	}

	rawJSON, err := BuildSingBoxJSON(RuntimeConfig{
		Profile:              exitP,
		Mode:                 "mixed",
		MixedPort:            20820,
		DNSMode:              "default",
		ChainEntryOutbound:   entryP.Outbound,
		SRSCacheDir:          srsDir,
		ServiceToggles:       &toggles,
		ActiveRoutingProfile: routing.ProfileSmart,
	})
	if err != nil {
		t.Fatalf("BuildSingBoxJSON multi-hop + SRS failed: %v", err)
	}
	if _, err := ParseSingBoxOptions(context.Background(), rawJSON); err != nil {
		t.Fatalf("sing-box 1.14 rejected Multi-Hop + SRS JSON: %v\n%s", err, string(rawJSON))
	}
	txt := string(rawJSON)
	if !strings.Contains(txt, `"detour": "hop-entry"`) || !strings.Contains(txt, `"tag": "hop-entry"`) {
		t.Fatalf("expected Multi-Hop detour -> hop-entry in JSON: %s", txt)
	}
	if !strings.Contains(txt, `"rule_set"`) || !strings.Contains(txt, `"geosite-youtube"`) || !strings.Contains(txt, `"geosite-category-ads-all"`) {
		t.Fatalf("expected binary SRS rule_set entries in JSON: %s", txt)
	}

	// 2. Test per-subscription routing profile override & SetProfileChainHop
	sub := Subscription{ID: "sub-work", Name: "Work Sub", URL: "https://work.example.com/sub"}
	exitP.SubID = sub.ID
	entryP.SubID = sub.ID
	svc.replaceSubscriptionProfiles(sub, []Profile{exitP, entryP})

	subs, err := svc.SetSubscriptionRoutingProfile(sub.ID, "global")
	if err != nil || len(subs) != 1 || subs[0].Policy == nil || subs[0].Policy.RoutingProfile != "global" {
		t.Fatalf("SetSubscriptionRoutingProfile failed: subs=%+v err=%v", subs, err)
	}
	if _, err := svc.SetProfileChainHop(exitP.ID, entryP.ID); err != nil {
		t.Fatalf("SetProfileChainHop failed: %v", err)
	}
	// Resolve for exitP: should receive Global routing profile & entryP outbound without mutating global routingEng!
	_, effProf, chainOb, _, chainName, _, chainErr := svc.resolveProfileRoutingAndChain(svc.GetProfiles()[0])
	if chainErr != nil {
		t.Fatalf("unexpected chain error: %v", chainErr)
	}
	if effProf != routing.ProfileGlobal {
		t.Fatalf("expected per-subscription override ProfileGlobal, got %s", effProf)
	}
	if chainOb == nil || chainName != entryP.Name {
		t.Fatalf("expected Multi-Hop chainOb=%v chainName=%q", chainOb != nil, chainName)
	}
	if svc.GetRoutingState().ActiveProfile == routing.ProfileGlobal {
		t.Fatalf("per-subscription override must NOT mutate global active routing profile")
	}

	// 3. Test Exit IP + Service Availability Checker via mock endpoints
	mockSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ip":
			_, _ = w.Write([]byte(`{"status":"success","query":"185.199.108.1","country":"Netherlands","countryCode":"NL","isp":"VALTIS Test"}`))
		case "/yt", "/dc", "/ai":
			w.WriteHeader(http.StatusNoContent)
		case "/tg":
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer mockSrv.Close()

	rep, err := svc.checkServicesWithEndpoints(context.Background(), mockSrv.URL+"/ip", []serviceTarget{
		{ID: "youtube", Name: "YouTube", URL: mockSrv.URL + "/yt"},
		{ID: "discord", Name: "Discord", URL: mockSrv.URL + "/dc"},
		{ID: "chatgpt", Name: "ChatGPT", URL: mockSrv.URL + "/ai"},
		{ID: "telegram", Name: "Telegram", URL: mockSrv.URL + "/tg"},
	})
	if err != nil {
		t.Fatalf("checkServicesWithEndpoints failed: %v", err)
	}
	if rep.ExitIP != "185.199.108.1" || rep.CountryCode != "NL" || len(rep.Services) != 4 {
		t.Fatalf("unexpected service check report: %+v", rep)
	}
	for _, item := range rep.Services {
		if !item.OK || item.LatencyMs <= 0 {
			t.Fatalf("expected OK probe for %s, got %+v", item.Name, item)
		}
	}
}
