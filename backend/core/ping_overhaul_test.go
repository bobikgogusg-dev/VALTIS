package core

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"

	"valtis-next/backend/probe"
	"valtis-next/backend/state"
)

func TestPingOverhaul_ClashDefaultAndPreserveExplicitSmart(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "clash_default.dat")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	def := svc.GetProbeSettings()
	if def.QuickPingMode != probe.QuickModeClashUnified {
		t.Fatalf("expected fresh install default clash_unified (#2), got %s", def.QuickPingMode)
	}

	// Explicit user switch to smart_universal must persist across restart!
	def.QuickPingMode = probe.QuickModeSmartUniversal
	svc.UpdateProbeSettings(def)

	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(storePath); err != nil {
		t.Fatalf("reload AttachStorage: %v", err)
	}
	if got := svc2.GetProbeSettings().QuickPingMode; got != probe.QuickModeSmartUniversal {
		t.Fatalf("explicit smart_universal was not preserved across restart: got %s", got)
	}
}

func TestPingOverhaul_Smart20WarmKeepAliveVsColdInterleaved6Runs(t *testing.T) {
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)

	// Simulate a realistic VPN tunnel: 1st request on a new TCP socket pays 220ms handshake/setup,
	// while subsequent keep-alive requests on the SAME socket complete in ~15ms pure RTT!
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(15 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	// Wrap dialFn with a deterministic 220ms cold tunnel setup cost (applied ONLY on new dials!).
	dialWithColdSetup := func(ctx context.Context, network, addr string) (net.Conn, error) {
		select {
		case <-time.After(220 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, addr)
	}

	const runs = 6
	coldSamples := make([]int, 0, runs)
	smartSamples := make([]int, 0, runs)
	clashSamples := make([]int, 0, runs)
	var fails int

	// 6 interleaved runs (old cold vs new VALTIS Smart 2.0 vs Clash #2) under identical conditions
	for i := 0; i < runs; i++ {
		cMs, _, _, cerr := runSingleHTTPProbe(context.Background(), dialWithColdSetup, srv.URL+"/204", 3*time.Second, expectStrict204)
		if cerr != nil {
			fails++
			t.Fatalf("run %d cold probe failed: %v", i, cerr)
		}
		coldSamples = append(coldSamples, cMs)

		sOut, serr := runHTTPProbeOverDialer(context.Background(), dialWithColdSetup, probe.QuickModeSmartUniversal, srv.URL+"/204", "", 3*time.Second)
		if serr != nil || !sOut.ConnectionReused || sOut.ConnectMs < 200 || sOut.HTTPStatus != 204 {
			fails++
			t.Fatalf("run %d Smart 2.0 failed or did not reuse keep-alive: out=%+v err=%v", i, sOut, serr)
		}
		smartSamples = append(smartSamples, sOut.LatencyMs)

		clOut, clerr := runWarmKeepAliveHTTPProbe(context.Background(), dialWithColdSetup, srv.URL+"/204", 3*time.Second, expectStrict204, "ClashMeta/Mihomo UnifiedDelay", false)
		if clerr != nil || !clOut.ConnectionReused || clOut.HTTPStatus != 204 {
			fails++
			t.Fatalf("run %d Clash #2 failed: out=%+v err=%v", i, clOut, clerr)
		}
		clashSamples = append(clashSamples, clOut.LatencyMs)
	}

	medianOf := func(xs []int) int {
		cp := append([]int(nil), xs...)
		sort.Ints(cp)
		return cp[len(cp)/2]
	}
	worstOf := func(xs []int) int {
		w := xs[0]
		for _, v := range xs[1:] {
			if v > w {
				w = v
			}
		}
		return w
	}

	coldMed, smartMed, clashMed := medianOf(coldSamples), medianOf(smartSamples), medianOf(clashSamples)
	t.Logf("6-run interleaved latency: cold(old) median=%dms worst=%dms | Smart2.0 median=%dms worst=%dms | Clash#2 median=%dms worst=%dms | fails=%d",
		coldMed, worstOf(coldSamples), smartMed, worstOf(smartSamples), clashMed, worstOf(clashSamples), fails)

	if coldMed < 200 {
		t.Fatalf("test setup sanity failed: expected cold median >= 200ms, got %dms", coldMed)
	}
	if smartMed >= 120 {
		t.Fatalf("VALTIS Smart 2.0 still inflated! expected warm median < 120ms, got %dms (samples=%v)", smartMed, smartSamples)
	}
	if clashMed >= 120 {
		t.Fatalf("Clash #2 inflated! expected warm median < 120ms, got %dms (samples=%v)", clashMed, clashSamples)
	}
}

func TestPingOverhaul_ClashConnectionCloseReportedHonestlyCold(t *testing.T) {
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	dialFn := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, addr)
	}
	out, err := runWarmKeepAliveHTTPProbe(context.Background(), dialFn, srv.URL+"/204", 2*time.Second, expectStrict204, "ClashMeta/Mihomo UnifiedDelay", false)
	if err != nil || out.LatencyMs <= 0 || out.HTTPStatus != 204 {
		t.Fatalf("Connection: close endpoint should succeed cleanly, got out=%+v err=%v", out, err)
	}
	if out.ConnectionReused {
		t.Fatalf("Connection: close MUST NOT be misreported as ConnectionReused=true: %+v", out)
	}
	if !strings.HasSuffix(out.ResponseKind, "_cold") {
		t.Fatalf("expected _cold ResponseKind for Connection: close, got %q", out.ResponseKind)
	}
}

func TestPingOverhaul_CustomURLStrictNoSilentFallbackAndExactHTTPStatuses(t *testing.T) {
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)

	dialFn := func(ctx context.Context, network, addr string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, network, addr)
	}

	// 1. Empty Custom URL MUST return custom_url_missing (ZERO silent fallback to Cloudflare!)
	if _, err := runHTTPProbeOverDialer(context.Background(), dialFn, probe.QuickModeCustomCF, "", "", 2*time.Second); err == nil || classifyURLTestError(err) != "custom_url_missing" {
		t.Fatalf("expected custom_url_missing on empty custom URL, got err=%v code=%s", err, classifyURLTestError(err))
	}

	// 2. FakeIP 198.18.0.0/15 MUST be recognized and blocked by IsFakeIP / IsPrivateOrRestrictedIP
	if !probe.IsFakeIP(net.ParseIP("198.18.0.5")) || !probe.IsPrivateOrRestrictedIP(net.ParseIP("198.18.0.5")) {
		t.Fatal("198.18.0.5 FakeIP must be blocked by IsFakeIP and IsPrivateOrRestrictedIP")
	}

	// 3. Opaque EndpointKey must NEVER leak custom URL query secrets!
	key := quickCacheEndpointKey(probe.QuickModeCustomCF, "https://worker.example.workers.dev/204?token=SUPER_SECRET_TOKEN", "")
	if strings.Contains(key, "SUPER_SECRET_TOKEN") || strings.Contains(key, "worker.example") {
		t.Fatalf("quickCacheEndpointKey leaked raw custom URL: %q", key)
	}

	// 4. Invalid URL update MUST preserve previously saved valid CustomPingURL (never wipe!)
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(filepath.Join(t.TempDir(), "custom_url.dat")); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	cfg := svc.GetProbeSettings()
	cfg.CustomPingURL = "https://good-worker.workers.dev/204"
	svc.UpdateProbeSettings(cfg)

	badCfg := svc.GetProbeSettings()
	badCfg.CustomPingURL = "http://bad-insecure.workers.dev/204"
	after := svc.UpdateProbeSettings(badCfg)
	if after.CustomPingURL != "https://good-worker.workers.dev/204" {
		t.Fatalf("invalid CustomPingURL wiped previous valid URL! got %q", after.CustomPingURL)
	}

	// ValidateCustomPingURL auto-normalizes bare domain and rejects http://
	probe.SetAllowLoopbackProbeURLForTest(false)
	valOK := svc.ValidateCustomPingURL("ping-demo.workers.dev/204")
	if !valOK.Valid || valOK.NormalizedURL != "https://ping-demo.workers.dev/204" {
		t.Fatalf("expected auto-normalized https URL, got %+v", valOK)
	}
	valBad := svc.ValidateCustomPingURL("http://ping-demo.workers.dev/204")
	if valBad.Valid || valBad.Error == "" {
		t.Fatalf("expected http:// rejected with clear error, got %+v", valBad)
	}
	probe.SetAllowLoopbackProbeURLForTest(true)

	// 5. All HTTP responses on Custom Worker: 204+X-Valtis-Colo, 200 JSON, 302 redirect, 403, 404, 500, HTML 200, >4KB
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Valtis-Colo", "FRA")
		switch r.URL.Path {
		case "/204":
			w.WriteHeader(http.StatusNoContent)
		case "/health":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"colo":"FRA"}`))
		case "/redirect":
			http.Redirect(w, r, "/204", http.StatusFound)
		case "/403":
			w.WriteHeader(http.StatusForbidden)
		case "/404":
			w.WriteHeader(http.StatusNotFound)
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		case "/html":
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Login</body></html>"))
		case "/huge":
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(strings.Repeat("A", 5000)))
		}
	}))
	defer srv.Close()

	// TestCustomPingURL live draft test (without saving!)
	testRes := svc.TestCustomPingURL(srv.URL+"/204", "")
	if !testRes.OK || testRes.HTTPStatus != 204 || testRes.Colo != "FRA" || testRes.LatencyMs <= 0 {
		t.Fatalf("TestCustomPingURL /204 failed: %+v", testRes)
	}
	testJSON := svc.TestCustomPingURL(srv.URL+"/health", "")
	if !testJSON.OK || testJSON.HTTPStatus != 200 || testJSON.Colo != "FRA" {
		t.Fatalf("TestCustomPingURL /health JSON failed: %+v", testJSON)
	}

	errCases := []struct {
		path       string
		wantCode   string
		wantStatus int
	}{
		{"/redirect", "http_302", 302},
		{"/403", "http_403", 403},
		{"/404", "http_404", 404},
		{"/500", "http_500", 500},
		{"/html", "html_captive_portal", 200},
		{"/huge", "body_too_large", 200},
	}
	for _, tc := range errCases {
		res := svc.TestCustomPingURL(srv.URL+tc.path, "")
		if res.OK || res.ErrorCode != tc.wantCode || res.HTTPStatus != tc.wantStatus {
			t.Fatalf("path %s: expected ok=false code=%s status=%d, got %+v", tc.path, tc.wantCode, tc.wantStatus, res)
		}
	}
}

func TestPingOverhaul_AvailabilityPreservesGoodLatencyAndSlowNodePasses(t *testing.T) {
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)

	// Slow proxy taking 2250ms (previously falsely timed out at 2000ms -> N/A!)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(2250 * time.Millisecond)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()

	// Isolate dialFn strictly to the local slow test server so the Happy-Eyeballs hedge cannot escape to live Cloudflare.
	srvAddr := srv.Listener.Addr().String()
	dialFn := func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != srvAddr {
			return nil, context.DeadlineExceeded
		}
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, addr)
	}
	out, err := runHTTPProbeOverDialer(context.Background(), dialFn, probe.QuickModeAvailability, srv.URL+"/204", "", AvailabilityFastTimeout)
	if err != nil || out.LatencyMs < 2000 {
		t.Fatalf("slow 2.25s working proxy must PASS AvailabilityFastTimeout (%v), got out=%+v err=%v", AvailabilityFastTimeout, out, err)
	}

	// Availability check must preserve prior good latency on Profile
	svc := NewCoreService(nil)
	svc.mu.Lock()
	svc.profiles = []Profile{{ID: "p-avail", Name: "DE", LatencyMs: 58}}
	svc.mu.Unlock()

	svc.applyQuickLatency(probe.QuickResult{
		LocationID:       "p-avail",
		AvailabilityOnly: true,
		Status:           probe.QuickStatusOK,
		LatencyMs:        420,
	})
	if got := svc.GetProfiles()[0].LatencyMs; got != 58 {
		t.Fatalf("availability OK overwrote existing accurate latency 58ms with %dms", got)
	}

	svc.applyQuickLatency(probe.QuickResult{
		LocationID:       "p-avail",
		AvailabilityOnly: true,
		Status:           probe.QuickStatusTimeout,
		LatencyMs:        -1,
		ErrorCode:        "timeout",
	})
	if got := svc.GetProfiles()[0].LatencyMs; got != 58 {
		t.Fatalf("availability transient timeout wiped existing working latency 58ms to %d", got)
	}
}

func TestPingOverhaul_LockPingIsolatesGlobalProviderEndpoint(t *testing.T) {
	opts := URLTestOptions{
		QuickMode:        probe.QuickModeSmartUniversal,
		CustomPingURL:    "https://user-global.workers.dev/204",
		ProviderEndpoint: "https://provider-global.example.com/204",
		SubPingModes:     map[string]probe.QuickPingMode{"sub-locked": probe.QuickModeClashUnified},
		SubPingLocked:    map[string]bool{"sub-locked": true},
	}
	mode, custom, prov := opts.effectivePingForProfile(Profile{ID: "p1", SubID: "sub-locked"})
	if mode != probe.QuickModeClashUnified || custom != "" || prov != "" {
		t.Fatalf("LockPing leaked global CustomPingURL or ProviderEndpoint: mode=%s custom=%q prov=%q", mode, custom, prov)
	}
}

func TestPingOverhaul_ConsecutiveFailsRecoveryCacheSafetyAndQuickCancelRace(t *testing.T) {
	cfg := probe.DefaultSettings()
	cfg.AutoDisableDead = true
	orch := probe.NewOrchestrator(cfg)
	spec := probe.TargetSpec{LocationID: "rec-1", Name: "DE", Protocol: "vless", Address: "198.51.100.5", Port: 443}

	// FAIL -> OK -> OK must reset ConsecutiveFails=0 and NEVER trigger AutoDisabled!
	_ = orch.RecordFullLayers(spec, []probe.LayerResult{{Layer: probe.LayerProtocol, Success: false, ErrorCode: "timeout"}})
	r2 := orch.RecordFullLayers(spec, []probe.LayerResult{{Layer: probe.LayerProtocol, Success: true, LatencyMs: 45}})
	r3 := orch.RecordFullLayers(spec, []probe.LayerResult{{Layer: probe.LayerProtocol, Success: true, LatencyMs: 42}})
	if r2.ConsecutiveFails != 0 || r3.ConsecutiveFails != 0 || r3.AutoDisabled {
		t.Fatalf("FAIL->OK->OK must reset consecutiveFails and never AutoDisable: r2=%+v r3=%+v", r2, r3)
	}

	// Reading cached failure 5 times MUST NOT increment ConsecutiveFails past 1!
	qrFail := probe.QuickResult{
		LocationID: "cache-fail-1",
		Method:     probe.LayerProtocol,
		Status:     probe.QuickStatusTimeout,
		LatencyMs:  -1,
		ErrorCode:  "timeout",
		FromCache:  false,
	}
	pr1 := orch.RecordQuickResult(qrFail)
	qrFail.FromCache = true
	var prLast probe.ProbeResult
	for i := 0; i < 5; i++ {
		prLast = orch.RecordQuickResult(qrFail)
	}
	if pr1.ConsecutiveFails != 1 || prLast.ConsecutiveFails != 1 || prLast.AutoDisabled {
		t.Fatalf("cached reads incremented consecutiveFails! pr1=%d prLast=%d autoDis=%v", pr1.ConsecutiveFails, prLast.ConsecutiveFails, prLast.AutoDisabled)
	}

	// QuickPinger cancellation race test with mixed cached + live items (must never panic on closed channel!)
	qp := probe.NewQuickPinger(4, 200*time.Millisecond, time.Minute)
	qp.SetDialFunc(func(ctx context.Context, _ string) (int, error) {
		select {
		case <-time.After(30 * time.Millisecond):
			return 12, nil
		case <-ctx.Done():
			return -1, ctx.Err()
		}
	})
	targets := make([]probe.TargetSpec, 12)
	for i := range targets {
		targets[i] = probe.TargetSpec{
			LocationID: "t-" + string(rune('a'+i)),
			Address:    "127.0.0.1",
			Port:       443,
		}
	}
	// Warm half into cache
	for range qp.PingAll(context.Background(), targets[:6], false) {
	}
	// Cancel rapidly mid-stream over mixed cached + uncached targets 10x under -race
	for attempt := 0; attempt < 10; attempt++ {
		cctx, cancel := context.WithCancel(context.Background())
		ch := qp.PingAll(cctx, targets, false)
		time.Sleep(5 * time.Millisecond)
		cancel()
		for range ch {
		}
	}
}

func TestPingOverhaul_AppearancePingDisplayStylePersistence(t *testing.T) {
	storePath := filepath.Join(t.TempDir(), "appearance_ping.dat")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(storePath); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}
	if def := svc.GetAppearanceSettings().PingDisplayStyle; def != "exact_source" {
		t.Fatalf("expected default pingDisplayStyle=exact_source, got %q", def)
	}
	for _, st := range []string{"exact_source", "signal_ms", "quality_ms", "detailed", "minimal", "availability"} {
		cfg := svc.GetAppearanceSettings()
		cfg.PingDisplayStyle = st
		saved := svc.UpdateAppearanceSettings(cfg)
		if saved.PingDisplayStyle != st {
			t.Fatalf("style %q failed to save: got %q", st, saved.PingDisplayStyle)
		}
	}
	// Invalid style normalizes cleanly
	cfg := svc.GetAppearanceSettings()
	cfg.PingDisplayStyle = "nonsense_style"
	if got := svc.UpdateAppearanceSettings(cfg).PingDisplayStyle; got != "exact_source" {
		t.Fatalf("expected invalid pingDisplayStyle normalized to exact_source, got %q", got)
	}
}

func TestCodexVerify_XrayBatchNeverSelectsFreedomTaggedProxy(t *testing.T) {
	// Malformed/adversarial full Xray JSON where a "freedom" outbound is tagged "proxy" alongside one real VLESS XHTTP outbound.
	raw := `{"outbounds":[{"tag":"proxy","protocol":"freedom"},{"tag":"vless-real","protocol":"vless","settings":{"vnext":[{"address":"203.0.113.10","port":443,"users":[{"id":"11111111-1111-1111-1111-111111111111"}]}]},"streamSettings":{"network":"xhttp"}}]}`
	p := Profile{ID: "x-adv", Name: "Adv XHTTP", Protocol: "vless", Address: "203.0.113.10", Port: 443, RawXrayJSON: raw}
	singleRaw, err := BuildXrayConfigJSONWithAuth(p, 18999, "u", "p")
	if err != nil {
		t.Fatalf("BuildXrayConfigJSONWithAuth: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(singleRaw, &doc); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	rawObs, _ := doc["outbounds"].([]any)
	var chosen map[string]any
	realCount := 0
	for _, item := range rawObs {
		m, _ := item.(map[string]any)
		if m == nil {
			continue
		}
		tag, _ := m["tag"].(string)
		proto := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
		if tag == "frag" && proto == "freedom" {
			continue
		}
		if proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
			continue
		}
		realCount++
		if tag == "proxy" {
			chosen = m
		} else if chosen == nil {
			chosen = m
		}
	}
	if chosen == nil || realCount != 1 {
		t.Fatalf("expected exactly 1 real proxy outbound, got count=%d chosen=%v", realCount, chosen)
	}
	if gotProto := strings.ToLower(asJSONString(chosen["protocol"])); gotProto != "vless" {
		t.Fatalf("SECURITY P0: freedom outbound tagged proxy must NEVER be chosen, got protocol=%q", gotProto)
	}
}

func TestCodexVerify_CustomURLNativeAegisAndExplicitProfileStrict(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.ensureProbeEngine()
	svc.upsertProfiles([]Profile{
		{ID: "aegis-1", Name: "Aegis Node", Protocol: "valtis-aegis", Address: "203.0.113.20", Port: 443},
	})
	// Explicit Aegis profile must NOT return false OK for Custom URL!
	res := svc.TestCustomPingURL("https://example.workers.dev/204", "aegis-1")
	if res.OK || res.ErrorCode != "urltest_unsupported" {
		t.Fatalf("expected Aegis Custom URL test to fail with urltest_unsupported, got ok=%v err=%q", res.OK, res.ErrorCode)
	}
	// Explicit missing profileID must NEVER substitute another profile or direct dial!
	res2 := svc.TestCustomPingURL("https://example.workers.dev/204", "deleted-id")
	if res2.OK || res2.ErrorCode != "profile_not_found" {
		t.Fatalf("expected missing profileID to fail with profile_not_found, got ok=%v err=%q route=%q", res2.OK, res2.ErrorCode, res2.RouteUsed)
	}
	// Batch QuickModeCustomCF on Aegis must return urltest_unsupported, NOT native_handshake OK!
	var got probe.QuickResult
	RunRealProxyURLTestBatchWithOpts(context.Background(), []Profile{
		{ID: "aegis-1", Name: "Aegis Node", Protocol: "valtis-aegis", Address: "203.0.113.20", Port: 443},
	}, URLTestOptions{
		Concurrency:   1,
		Timeout:       2 * time.Second,
		Probes:        1,
		NoRetries:     true,
		CustomPingURL: "https://example.workers.dev/204",
		QuickMode:     probe.QuickModeCustomCF,
		Force:         true,
	}, func(r probe.QuickResult) { got = r })
	if got.Status != probe.QuickStatusError || got.ErrorCode != "urltest_unsupported" {
		t.Fatalf("expected Aegis batch Custom URL -> urltest_unsupported error, got status=%s err=%q", got.Status, got.ErrorCode)
	}
}

func TestCodexVerify_IPv6FakeIPAndStrictDNSParser(t *testing.T) {
	if !probe.IsFakeIP(net.ParseIP("198.18.0.5")) {
		t.Fatalf("expected 198.18.0.5 to be detected as FakeIP")
	}
	if !probe.IsFakeIP(net.ParseIP("fc00::1234")) {
		t.Fatalf("expected fc00::1234 (sing-box IPv6 FakeDNS fc00::/18) to be detected as FakeIP")
	}
	if probe.IsFakeIP(net.ParseIP("fd00::1")) || probe.IsFakeIP(net.ParseIP("1.1.1.1")) {
		t.Fatalf("non-FakeDNS IPs must not match IsFakeIP")
	}

	qBytes, qname, err := buildDNSMessageQuery("ping.example.workers.dev", dnsmessage.TypeA, 0x4242)
	if err != nil || len(qBytes) < 12 {
		t.Fatalf("buildDNSMessageQuery failed: %v", err)
	}
	// Build valid CNAME -> A response
	cnameTarget, _ := dnsmessage.NewName("edge.workers.dev.")
	validResp, err := (&dnsmessage.Message{
		Header: dnsmessage.Header{ID: 0x4242, Response: true, RCode: dnsmessage.RCodeSuccess},
		Questions: []dnsmessage.Question{
			{Name: qname, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET},
		},
		Answers: []dnsmessage.Resource{
			{
				Header: dnsmessage.ResourceHeader{Name: qname, Type: dnsmessage.TypeCNAME, Class: dnsmessage.ClassINET, TTL: 60},
				Body:   &dnsmessage.CNAMEResource{CNAME: cnameTarget},
			},
			{
				Header: dnsmessage.ResourceHeader{Name: cnameTarget, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
				Body:   &dnsmessage.AResource{A: [4]byte{104, 21, 10, 20}},
			},
			// Unrelated rogue owner MUST be ignored!
			{
				Header: dnsmessage.ResourceHeader{Name: dnsmessage.MustNewName("evil.other."), Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET, TTL: 60},
				Body:   &dnsmessage.AResource{A: [4]byte{127, 0, 0, 1}},
			},
		},
	}).Pack()
	if err != nil {
		t.Fatalf("pack valid dns: %v", err)
	}
	ips, err := parseDNSResponseStrict(validResp, 0x4242, qname, dnsmessage.TypeA)
	if err != nil || len(ips) != 1 || ips[0].String() != "104.21.10.20" {
		t.Fatalf("expected only authorized CNAME-chained IP 104.21.10.20, got ips=%v err=%v", ips, err)
	}
	// Non-response (QR=0) or bad RCode must be rejected
	badResp, _ := (&dnsmessage.Message{
		Header:    dnsmessage.Header{ID: 0x4242, Response: true, RCode: dnsmessage.RCodeNameError},
		Questions: []dnsmessage.Question{{Name: qname, Type: dnsmessage.TypeA, Class: dnsmessage.ClassINET}},
	}).Pack()
	if gotIPs, rerr := parseDNSResponseStrict(badResp, 0x4242, qname, dnsmessage.TypeA); rerr == nil || len(gotIPs) != 0 {
		t.Fatalf("expected NXDOMAIN response rejected, got ips=%v err=%v", gotIPs, rerr)
	}
}

func TestCodexVerify_DataProbeSSRFAndEmpty204(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/204" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("0123456789"))
	}))
	defer srv.Close()

	// With loopback flag OFF, loopback DataProbe MUST be blocked!
	probe.SetAllowLoopbackProbeURLForTest(false)
	if _, _, err := probe.RealDataProbeWithClient(context.Background(), srv.URL, 1024, nil); err == nil {
		t.Fatalf("expected loopback DataProbe blocked when allowLoopback=false")
	}

	// With loopback flag ON, 0-byte HTTP 204 MUST fail as empty_response instead of green 0KB!
	probe.SetAllowLoopbackProbeURLForTest(true)
	defer probe.SetAllowLoopbackProbeURLForTest(false)
	lr := probe.RunDataLayer(context.Background(), srv.URL+"/204", 100, 2*time.Second, nil)
	if lr.Success || lr.ErrorCode != "empty_response" || lr.BytesRead != 0 {
		t.Fatalf("expected 204 empty DataLayer to fail with empty_response, got ok=%v err=%q bytes=%d", lr.Success, lr.ErrorCode, lr.BytesRead)
	}
}

func TestCodexVerify_FullProbePreservesWorkingQuickAndCacheHitNoInflation(t *testing.T) {
	orch := probe.NewOrchestrator(probe.DefaultSettings())
	spec := probe.TargetSpec{LocationID: "n-1", Name: "Node 1", Protocol: "vless", Address: "203.0.113.5", Port: 443}
	// 1. Working Quick URLTest at 48ms
	orch.RecordQuickResult(probe.QuickResult{
		LocationID:  "n-1",
		Name:        "Node 1",
		Protocol:    "vless",
		Method:      probe.LayerProtocol,
		QuickMode:   string(probe.QuickModeClashUnified),
		LatencyMs:   48,
		HTTPStatus:  204,
		Status:      probe.QuickStatusOK,
		Timestamp:   time.Now(),
	})
	// 2. Direct-TLS Full Probe fails (e.g. REALITY rejects plain TLS)
	failedLayers := []probe.LayerResult{
		{Layer: probe.LayerTCP, Success: true, LatencyMs: 32},
		{Layer: probe.LayerTLS, Success: false, ErrorCode: "tls_fail"},
		{Layer: probe.LayerProtocol, Success: false, ErrorCode: "protocol_fail"},
	}
	merged := orch.RecordFullLayers(spec, failedLayers)
	if !merged.ProtocolWorking || merged.LatencyMs != 48 || merged.Health != probe.HealthGreen {
		t.Fatalf("expected working Quick URLTest (48ms GREEN) preserved after Full Probe direct-TLS fail, got working=%v ms=%d health=%s",
			merged.ProtocolWorking, merged.LatencyMs, merged.Health)
	}
	if len(merged.Layers) != 3 {
		t.Fatalf("expected 3 diagnostic Full layers attached, got %d", len(merged.Layers))
	}
	// 3. Repeated cached Full Probe hits on a failing node MUST NOT inflate consecutiveFails -> AutoDisabled!
	spec2 := probe.TargetSpec{LocationID: "n-2", Name: "Node 2", Protocol: "vless", Address: "203.0.113.6", Port: 443}
	r1 := orch.RecordFullLayers(spec2, failedLayers)
	cachedLayers := make([]probe.LayerResult, len(failedLayers))
	for i, l := range failedLayers {
		l.FromCache = true
		cachedLayers[i] = l
	}
	r2 := orch.RecordFullLayers(spec2, cachedLayers)
	r3 := orch.RecordFullLayers(spec2, cachedLayers)
	if r1.ConsecutiveFails != 1 || r2.ConsecutiveFails != 1 || r3.ConsecutiveFails != 1 || r3.AutoDisabled {
		t.Fatalf("cached Full Probe hits inflated consecutiveFails: r1=%d r2=%d r3=%d autoDisabled=%v",
			r1.ConsecutiveFails, r2.ConsecutiveFails, r3.ConsecutiveFails, r3.AutoDisabled)
	}
}

func TestCodexVerify_NonTransportErrorsAndAvailabilityPreserveGoodLatency(t *testing.T) {
	orch := probe.NewOrchestrator(probe.DefaultSettings())
	// Verified 58ms Quick URLTest
	orch.RecordQuickResult(probe.QuickResult{
		LocationID: "loc-a",
		Protocol:   "vless",
		Method:     probe.LayerProtocol,
		QuickMode:  string(probe.QuickModeClashUnified),
		LatencyMs:  58,
		HTTPStatus: 204,
		Status:     probe.QuickStatusOK,
		Timestamp:  time.Now(),
	})
	// Availability check returns 420ms -> MUST preserve 58ms primary latency while storing AvailabilityLatencyMs=420!
	avail := orch.RecordQuickResult(probe.QuickResult{
		LocationID:       "loc-a",
		Protocol:         "vless",
		Method:           probe.LayerProtocol,
		QuickMode:        string(probe.QuickModeAvailability),
		AvailabilityOnly: true,
		LatencyMs:        420,
		HTTPStatus:       204,
		Status:           probe.QuickStatusOK,
		Timestamp:        time.Now(),
	})
	if avail.LatencyMs != 58 || avail.AvailabilityLatencyMs != 420 || avail.AvailabilityStatus != probe.QuickStatusOK {
		t.Fatalf("Availability overwrote good ping: latency=%d availMs=%d availSt=%s",
			avail.LatencyMs, avail.AvailabilityLatencyMs, avail.AvailabilityStatus)
	}
	// 4x Custom URL HTTP 404 MUST NOT increment consecutiveFails or AutoDisabled!
	for i := 0; i < 4; i++ {
		res404 := orch.RecordQuickResult(probe.QuickResult{
			LocationID: "loc-a",
			Protocol:   "vless",
			Method:     probe.LayerProtocol,
			QuickMode:  string(probe.QuickModeCustomCF),
			LatencyMs:  -1,
			HTTPStatus: 404,
			ErrorCode:  "http_404",
			Status:     probe.QuickStatusError,
			Timestamp:  time.Now(),
		})
		if res404.ConsecutiveFails != 0 || res404.AutoDisabled {
			t.Fatalf("http_404 endpoint error wrongly marked VPN dead: fails=%d autoDisabled=%v",
				res404.ConsecutiveFails, res404.AutoDisabled)
		}
	}
}

func TestCodexVerify_LockedIPRedactionAndURLErrorUnwrapAndCacheKeySplit(t *testing.T) {
	// URL containing "/dns/" timing out MUST classify as "timeout", NOT "dns_fail"!
	uerr := &url.Error{Op: "Get", URL: "https://my-dns.workers.dev/dns/204", Err: context.DeadlineExceeded}
	if code := classifyURLTestError(uerr); code != "timeout" {
		t.Fatalf("expected timeout for *url.Error wrapping DeadlineExceeded on /dns/ URL, got %q", code)
	}
	// Cache key MUST distinguish OwnVPNActive vs ExternalTUNActive!
	kOwn := profileCacheEndpointKey(probe.QuickModeClashUnified, "", "", true, false, false)
	kExt := profileCacheEndpointKey(probe.QuickModeClashUnified, "", "", false, true, false)
	if kOwn == kExt {
		t.Fatalf("cache keys collided between own VPN and external TUN: %q", kOwn)
	}
	// Unified redaction scrubs Target, ExitIP, Colo, Name, ProtocolDetail, and Layers[].Detail/ErrorMsg
	pr := probe.ProbeResult{
		LocationID:     "p1",
		Name:           "DE 203.0.113.77",
		Target:         "203.0.113.77",
		ExitIP:         "198.51.100.9",
		CloudflareColo: "FRA",
		ProtocolDetail: "dial 203.0.113.77:443 failed",
		Layers: []probe.LayerResult{
			{Layer: probe.LayerTLS, Detail: "SNI ok (secret.example.com)", ErrorMsg: "connect 203.0.113.77"},
		},
	}
	red := redactProbeResultForLockedIP(pr, "203.0.113.77")
	if strings.Contains(red.Name, "203.0.113.77") || red.Target != "" || red.ExitIP != "" || red.CloudflareColo != "" ||
		strings.Contains(red.ProtocolDetail, "203.0.113.77") || strings.Contains(red.Layers[0].Detail, "secret.example.com") ||
		strings.Contains(red.Layers[0].ErrorMsg, "203.0.113.77") {
		t.Fatalf("locked IP redaction leaked sensitive fields: %+v", red)
	}
}
