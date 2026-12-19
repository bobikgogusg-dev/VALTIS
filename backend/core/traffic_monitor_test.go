package core

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"valtis-next/backend/routing"
	"valtis-next/backend/state"
)

func TestLiveTrafficTrackerCountsBytesAndQuickRule(t *testing.T) {
	echoSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, 16384))
	}))
	defer echoSrv.Close()

	st := state.NewStateService()
	eng := NewSingBoxEngine(st)
	svc := NewCoreService(eng)

	// Start local HTTP proxy inbound routing directly to localhost echo server
	cfg := RuntimeConfig{
		Profile: Profile{
			ID:       "direct-test",
			Name:     "Direct Test",
			Protocol: "direct",
			Address:  "127.0.0.1",
			Port:     80,
			Outbound: map[string]any{"type": "direct", "tag": "proxy"},
		},
		Mode:      "proxy",
		MixedPort: 29481,
		DNSMode:   "default",
		RuleSet:   routing.DefaultRuleSet(),
	}
	if err := eng.Start(cfg); err != nil {
		t.Fatalf("eng.Start failed: %v", err)
	}
	defer func() { _ = eng.Stop() }()

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", cfg.MixedPort))
	client := &http.Client{
		Transport: &http.Transport{
			Proxy:             http.ProxyURL(proxyURL),
			DisableKeepAlives: true,
			DialContext:       (&net.Dialer{Timeout: 3 * time.Second}).DialContext,
		},
		Timeout: 5 * time.Second,
	}

	resp, err := client.Get(echoSrv.URL)
	if err != nil {
		t.Fatalf("HTTP via sing-box proxy failed: %v", err)
	}
	n, _ := io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	if n < 16384 {
		t.Fatalf("expected >=16384 bytes read, got %d", n)
	}

	time.Sleep(500 * time.Millisecond)
	snap := svc.GetTrafficSnapshot()
	if snap.TotalDownBytes < 16384 {
		t.Fatalf("expected live tracker TotalDownBytes >= 16384, got %d", snap.TotalDownBytes)
	}
	if snap.DownBps <= 0 {
		t.Fatalf("expected live DownBps > 0 after transfer, got %d", snap.DownBps)
	}
	m := svc.GetMetrics()
	if m.TotalDown < 16384 {
		t.Fatalf("expected Metrics.TotalDown >= 16384, got %d", m.TotalDown)
	}

	// Verify 1-click QuickAddRoutingRule works cleanly
	if err := svc.QuickAddRoutingRule("domain", "example.org", "direct"); err != nil {
		t.Fatalf("QuickAddRoutingRule failed: %v", err)
	}
	found := false
	for _, r := range svc.GetRoutingState().UserRules {
		if r.Value == "example.org" && r.Action == routing.ActionDirect {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("QuickAddRoutingRule did not persist example.org -> direct")
	}
}
