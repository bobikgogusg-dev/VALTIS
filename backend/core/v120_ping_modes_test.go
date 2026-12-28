package core

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"valtis-next/backend/probe"
)

func TestV120PingModeCatalogOrderAndPersistence(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "v120_probe_store.json")
	svc := NewCoreService(nil)
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage failed: %v", err)
	}

	modes := svc.GetPingModeCatalog()
	if len(modes) < 8 {
		t.Fatalf("expected >= 8 ping modes, got %d", len(modes))
	}
	topCount := 0
	hasAvail := false
	tcpFlaggedDishonest := false
	for _, m := range modes {
		if m.TopRank >= 1 && m.TopRank <= 5 {
			topCount++
			if !m.Honest {
				t.Fatalf("Top-%d mode %s must be honest", m.TopRank, m.ID)
			}
		}
		if m.ID == probe.QuickModeAvailability && m.IsAvailabilityOnly && m.Honest {
			hasAvail = true
		}
		if m.ID == probe.QuickModeTCPOnly && !m.Honest {
			tcpFlaggedDishonest = true
		}
		if m.WhatItChecks == "" || m.Pros == "" || m.Cons == "" {
			t.Fatalf("mode %s missing honest info text", m.ID)
		}
	}
	if topCount != 5 || !hasAvail || !tcpFlaggedDishonest {
		t.Fatalf("catalog check failed: top=%d avail=%v tcpFlag=%v", topCount, hasAvail, tcpFlaggedDishonest)
	}

	orders := svc.GetPingOrderCatalog()
	if len(orders) != 5 || orders[0].ID != probe.PingOrderFastPriority {
		t.Fatalf("expected 5 ping orders starting with fast_priority, got %+v", orders)
	}

	// Default settings: Clash Unified (#2) + Fast-Priority
	def := svc.GetProbeSettings()
	if def.QuickPingMode != probe.QuickModeClashUnified || def.PingOrder != probe.PingOrderFastPriority {
		t.Fatalf("unexpected defaults: mode=%s order=%s", def.QuickPingMode, def.PingOrder)
	}

	// Persist custom mode, order, and custom Cloudflare Worker URL across restart
	def.QuickPingMode = probe.QuickModeCustomCF
	def.PingOrder = probe.PingOrderFastestFirst
	def.CustomPingURL = "https://ping-demo.workers.dev/204"
	svc.UpdateProbeSettings(def)

	svc2 := NewCoreService(nil)
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload failed: %v", err)
	}
	got := svc2.GetProbeSettings()
	if got.QuickPingMode != probe.QuickModeCustomCF || got.PingOrder != probe.PingOrderFastestFirst || got.CustomPingURL != "https://ping-demo.workers.dev/204" {
		t.Fatalf("ProbeSettings did not persist across DPAPI reload: %+v", got)
	}
}

func TestV120OrderProfilesForPing(t *testing.T) {
	profs := []Profile{
		{ID: "1", Address: "198.51.100.1", Port: 443, LatencyMs: 120},
		{ID: "2", Address: "198.51.100.1", Port: 443, LatencyMs: -1},
		{ID: "3", Address: "198.51.100.2", Port: 443, LatencyMs: 45},
		{ID: "4", Address: "198.51.100.3", Port: 443, LatencyMs: 0},
	}

	td := orderProfilesForPing(profs, probe.PingOrderTopDown)
	if td[0].ID != "1" || td[1].ID != "2" || td[2].ID != "3" || td[3].ID != "4" {
		t.Fatalf("top_down mutated order: %+v", td)
	}
	bu := orderProfilesForPing(profs, probe.PingOrderBottomUp)
	if bu[0].ID != "4" || bu[1].ID != "3" || bu[2].ID != "2" || bu[3].ID != "1" {
		t.Fatalf("bottom_up wrong order: %+v", bu)
	}
	ff := orderProfilesForPing(profs, probe.PingOrderFastestFirst)
	if ff[0].ID != "3" || ff[1].ID != "1" || ff[2].ID != "4" || ff[3].ID != "2" {
		t.Fatalf("fastest_first wrong order: %+v", ff)
	}
	il := orderProfilesForPing(profs, probe.PingOrderInterleaved)
	if il[0].Address == il[1].Address {
		t.Fatalf("interleaved did not separate duplicate host: %+v", il)
	}
}

func TestV120ProbeURLSSRFHardeningAndStrictStatuses(t *testing.T) {
	// Production SSRF rules (allowLoopback = false) must block metadata, private IPs, userinfo, non-HTTPS, custom ports
	badURLs := []string{
		"http://169.254.169.254/latest/meta-data",
		"http://127.0.0.1:8080/admin",
		"https://10.0.0.1/204",
		"https://[::1]/204",
		"https://user:pass@my-worker.workers.dev/204",
		"https://my-worker.workers.dev:8443/204",
		"https://localhost/204",
		"https://metadata.google.internal/204",
		"http://my-worker.workers.dev/204",
		"https://my-worker.workers.dev/204#frag",
	}
	for _, u := range badURLs {
		if _, err := probe.ValidateProbeURL(u, true, false); err == nil {
			t.Fatalf("ValidateProbeURL MUST reject unsafe URL %q", u)
		}
	}
	if _, err := probe.ValidateProbeURL("https://my-worker.workers.dev/204", true, false); err != nil {
		t.Fatalf("ValidateProbeURL rejected valid Cloudflare Worker URL: %v", err)
	}

	if got := parseCloudflareTraceColo("fl=123\nh=www.cloudflare.com\ncolo=FRA\nloc=DE\n"); got != "FRA" {
		t.Fatalf("parseCloudflareTraceColo failed: got %q", got)
	}

	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect":
			http.Redirect(w, r, "/204", http.StatusFound)
		case "/captive200":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<html>login</html>"))
		case "/trace":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("fl=1\ncolo=AMS\nloc=NL\n"))
		default:
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	dialFn := func(ctx context.Context, network, addr string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, addr)
	}

	// Custom Worker 204 works
	out, err := runHTTPProbeOverDialer(context.Background(), dialFn, probe.QuickModeCustomCF, srv.URL+"/204", "", 2*time.Second)
	if err != nil || out.LatencyMs <= 0 || out.EndpointLabel != "custom-cf" {
		t.Fatalf("custom_cloudflare 204 probe failed: out=%+v err=%v", out, err)
	}

	// Captive-portal 302 redirect MUST be rejected strictly
	if _, _, _, rerr := runSingleHTTPProbe(context.Background(), dialFn, srv.URL+"/redirect", 2*time.Second, expect200Or204); rerr == nil {
		t.Fatal("runSingleHTTPProbe must reject HTTP 302 redirects")
	}

	// Strict 204 mode MUST reject HTTP 200 captive portal pages
	if _, _, _, cerr := runSingleHTTPProbe(context.Background(), dialFn, srv.URL+"/captive200", 2*time.Second, expectStrict204); cerr == nil {
		t.Fatal("expectStrict204 must reject HTTP 200 captive portal HTML")
	}

	// Trace mode requires valid colo= payload
	if _, _, _, berr := runSingleHTTPProbe(context.Background(), dialFn, srv.URL+"/captive200", 2*time.Second, expectTrace200); berr == nil {
		t.Fatal("expectTrace200 must reject HTML lacking colo=")
	}
	if ms, colo, _, terr := runSingleHTTPProbe(context.Background(), dialFn, srv.URL+"/trace", 2*time.Second, expectTrace200); terr != nil || ms <= 0 || colo != "AMS" {
		t.Fatalf("expectTrace200 failed on valid trace: ms=%d colo=%q err=%v", ms, colo, terr)
	}
}

func TestV120OwnerIPLockBlocksDirectTCPProbeAndCacheInvalidatesOnSettingsChange(t *testing.T) {
	profs := []Profile{
		{ID: "locked-1", Name: "Locked Node", Protocol: "vless", Address: "198.51.100.10", Port: 443},
	}
	var got []probe.QuickResult
	RunRealProxyURLTestBatchWithOpts(context.Background(), profs, URLTestOptions{
		QuickMode: probe.QuickModeTCPOnly,
		PingOrder: probe.PingOrderTopDown,
		Timeout:   500 * time.Millisecond,
		LockedIPs: map[string]bool{"locked-1": true},
	}, func(qr probe.QuickResult) {
		got = append(got, qr)
	})
	if len(got) != 1 || got[0].ErrorCode != "blocked_by_ip_policy" || got[0].Status != probe.QuickStatusError {
		t.Fatalf("owner-locked profile must block direct tcp_only probe: got=%+v", got)
	}

	svc := NewCoreService(nil)
	svc.ensureProbeEngine()
	svc.urlTestCache.Set("p1", probe.QuickResult{
		LocationID:  "p1",
		QuickMode:   string(probe.QuickModeCloudflare204),
		EndpointKey: quickCacheEndpointKey(probe.QuickModeCloudflare204, "", ""),
		LatencyMs:   55,
		Status:      probe.QuickStatusOK,
		CacheSource: probe.CacheSourceLive,
	})
	if _, ok := svc.urlTestCache.Get("p1"); !ok {
		t.Fatal("expected cached entry before settings change")
	}
	cfg := svc.GetProbeSettings()
	cfg.QuickPingMode = probe.QuickModeCustomCF
	cfg.CustomPingURL = "https://worker-a.workers.dev/204"
	svc.UpdateProbeSettings(cfg)
	if _, ok := svc.urlTestCache.Get("p1"); ok {
		t.Fatal("UpdateProbeSettings must invalidate quick cache on mode/URL change")
	}
}
