package routing

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestSmartRoutingProfilesRUDirectSmartGlobalDirectAndCustom(t *testing.T) {
	dir := t.TempDir()
	userPath := filepath.Join(dir, "user-rules.json")
	eng := NewEngine(userPath)

	// 1. Default = Smart: RU banks/gov/marketplaces direct, YouTube proxy, Ads blocked
	if eng.ActiveProfileID() != ProfileSmart {
		t.Fatalf("expected default profile Smart, got %s", eng.ActiveProfileID())
	}
	ctx := context.Background()

	check := func(pkt Packet, want OutboundRef) {
		t.Helper()
		dec := eng.Evaluate(ctx, pkt)
		if dec.Outbound != want {
			t.Fatalf("profile=%s pkt=%+v -> got %s (rule=%s), want %s", eng.ActiveProfileID(), pkt, dec.Outbound, dec.RuleID, want)
		}
	}

	// Smart mode checks
	check(Packet{Domain: "online.sberbank.ru"}, OutboundDirect)
	check(Packet{Domain: "gosuslugi.ru"}, OutboundDirect)
	check(Packet{Domain: "www.ozon.ru"}, OutboundDirect)
	check(Packet{Domain: "www.wildberries.ru"}, OutboundDirect)
	check(Packet{Domain: "www.youtube.com"}, OutboundProxy)
	check(Packet{Domain: "doubleclick.net"}, OutboundBlock)
	check(Packet{Domain: "mc.yandex.ru"}, OutboundBlock)
	check(Packet{IP: "77.88.8.8"}, OutboundDirect) // geoip:ru

	// 2. RU Direct: bank direct, YouTube via VPN
	if err := eng.SetProfile(ProfileRUDirect); err != nil {
		t.Fatalf("set ru_direct: %v", err)
	}
	check(Packet{Domain: "tbank.ru"}, OutboundDirect)
	check(Packet{Domain: "www.youtube.com"}, OutboundProxy)

	// 3. Global: everything via VPN except private RFC1918
	if err := eng.SetProfile(ProfileGlobal); err != nil {
		t.Fatalf("set global: %v", err)
	}
	check(Packet{Domain: "gosuslugi.ru"}, OutboundProxy)
	check(Packet{IP: "192.168.1.50"}, OutboundDirect)

	// 4. Direct: everything direct
	if err := eng.SetProfile(ProfileDirect); err != nil {
		t.Fatalf("set direct: %v", err)
	}
	check(Packet{Domain: "www.youtube.com"}, OutboundDirect)

	// 5. Custom: user-rules.json persistence + port + process hierarchy
	customRules := []Rule{
		{ID: "u-proc", Type: RuleProcess, Value: "steam.exe", Action: ActionDirect},
		{ID: "u-port", Type: RulePort, Value: "25565", Action: ActionDirect},
		{ID: "u-dom", Type: RuleFixedDomain, Value: "corp.example.com", Action: ActionProxy},
	}
	if err := eng.SetUserRules(customRules); err != nil {
		t.Fatalf("SetUserRules: %v", err)
	}
	if err := eng.SetProfile(ProfileCustom); err != nil {
		t.Fatalf("set custom: %v", err)
	}
	check(Packet{Process: "steam.exe", Domain: "corp.example.com"}, OutboundDirect) // process > domain
	check(Packet{Domain: "mc.server.net", Port: 25565}, OutboundDirect)           // port rule
	check(Packet{Domain: "corp.example.com"}, OutboundProxy)

	// Reload from disk and verify user-rules.json persisted
	eng2 := NewEngine(userPath)
	if len(eng2.UserRules()) != 3 {
		t.Fatalf("expected 3 persisted user rules, got %d", len(eng2.UserRules()))
	}
}

func TestLRUCache1000CapAndHit(t *testing.T) {
	eng := NewEngine("")
	ctx := context.Background()

	first := eng.Evaluate(ctx, Packet{Domain: "www.youtube.com"})
	if first.Cached {
		t.Fatalf("first lookup should not be cached")
	}
	second := eng.Evaluate(ctx, Packet{Domain: "www.youtube.com"})
	if !second.Cached || second.Outbound != first.Outbound {
		t.Fatalf("second lookup should hit LRU cache: %+v", second)
	}

	// Fill > 1000 unique entries and ensure LRU stays capped at 1000
	for i := 0; i < 1200; i++ {
		_ = eng.Evaluate(ctx, Packet{Domain: fmt.Sprintf("host-%d.example.org", i)})
	}
	if eng.CacheSize() != DefaultLRUCapacity {
		t.Fatalf("expected LRU cache size %d, got %d", DefaultLRUCapacity, eng.CacheSize())
	}
}

func TestProviderCustomRoutingProfileAndLock(t *testing.T) {
	eng := NewEngine("")
	prov := RoutingProfile{
		ID:          "corp-isp",
		Name:        "ISP Gaming",
		Description: "Provider supplied profile",
		RuleSet: RuleSet{
			Default: ActionProxy,
			Rules: []Rule{
				{ID: "p1", Type: RuleDomainSuffix, Value: "isp-portal.local", Action: ActionDirect},
			},
		},
	}
	if err := eng.RegisterProviderProfile(prov, true); err != nil {
		t.Fatalf("register provider profile: %v", err)
	}
	if !eng.IsProfileLocked() || eng.ActiveProfileID() != "corp-isp" {
		t.Fatalf("expected locked corp-isp profile")
	}
	// User cannot override locked provider profile (Invariant #11/#14)
	if err := eng.SetProfile(ProfileGlobal); err == nil {
		t.Fatalf("expected error switching away from provider-locked profile")
	}
	dec := eng.Evaluate(context.Background(), Packet{Domain: "api.isp-portal.local"})
	if dec.Outbound != OutboundDirect {
		t.Fatalf("expected provider rule direct, got %s", dec.Outbound)
	}
	if len(eng.Profiles()) < 6 {
		t.Fatalf("expected 5 built-in + 1 provider profile")
	}

	rules, finalOb := eng.ExportSingBoxRules("proxy")
	if len(rules) < 4 || finalOb != "proxy" {
		t.Fatalf("unexpected sing-box export: %d rules, final=%s", len(rules), finalOb)
	}

	eng.ClearProviderLock()
	if eng.IsProfileLocked() {
		t.Fatalf("expected provider lock cleared")
	}
	if err := eng.SetProfile(ProfileRUDirect); err != nil {
		t.Fatalf("set ru_direct after unlock: %v", err)
	}
}

func TestGeoDatSyncAndCustomOverlay(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("fake-dat-payload"))
	}))
	defer srv.Close()

	db := NewGeoDatabase()
	dir := t.TempDir()
	if err := db.SyncDatFiles(context.Background(), dir, srv.URL+"/geosite.dat", srv.URL+"/geoip.dat"); err != nil {
		t.Fatalf("SyncDatFiles: %v", err)
	}
	gs, gi, synced := db.Status()
	if gs == "" || gi == "" || synced.IsZero() {
		t.Fatalf("expected synced paths and timestamp")
	}

	customJSON := filepath.Join(dir, "custom_geo.json")
	_ = os.WriteFile(customJSON, []byte(`{"geosites":{"mycat":["mybank.test"]},"geoips":{"myip":["203.0.113.0/24"]}}`), 0o600)
	if err := db.LoadCustomJSON(customJSON); err != nil {
		t.Fatalf("LoadCustomJSON: %v", err)
	}
	if cats := db.LookupGeosites("app.mybank.test"); len(cats) == 0 {
		t.Fatalf("expected mycat match")
	}
	if ips := db.LookupGeoIPs("203.0.113.42"); len(ips) == 0 {
		t.Fatalf("expected myip match")
	}
	if len(db.CategoryDomains("geosite:category-ru")) == 0 || len(db.CategoryCIDRs("geoip:ru")) == 0 {
		t.Fatalf("expected non-empty curated RU domains/CIDRs")
	}
}
