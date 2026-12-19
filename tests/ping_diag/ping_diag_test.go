package ping_diag

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/common/urltest"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"

	"valtis-next/backend/core"
	"valtis-next/backend/probe"
	"valtis-next/backend/state"
	"valtis-next/backend/tunnel"
)

type localStoreFile struct {
	Profiles []core.Profile `json:"profiles"`
}

func loadRealUserProfiles(t *testing.T) ([]core.Profile, string) {
	t.Helper()
	path := filepath.Join(os.Getenv("LOCALAPPDATA"), "VALTIS_NEXT", "valtis_next_data.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("no local user profiles at %s: %v", path, err)
	}
	var st localStoreFile
	if err := json.Unmarshal(b, &st); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	if len(st.Profiles) == 0 {
		t.Skipf("0 profiles in %s", path)
	}
	return st.Profiles, path
}

func tcpHandshakeMs(host string, port int, timeout time.Duration) (int, string) {
	if port <= 0 {
		port = 443
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	start := time.Now()
	conn, err := net.DialTimeout("tcp", addr, timeout)
	if err != nil {
		return -1, err.Error()
	}
	_ = conn.Close()
	return int(time.Since(start).Milliseconds()), ""
}

func tlsHandshakeMs(host string, port int, sni string, timeout time.Duration) (int, string) {
	if port <= 0 {
		port = 443
	}
	if sni == "" {
		sni = host
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	start := time.Now()
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := tls.DialWithDialer(dialer, "tcp", addr, &tls.Config{
		ServerName:         sni,
		InsecureSkipVerify: true,
	})
	if err != nil {
		return -1, err.Error()
	}
	_ = conn.Close()
	return int(time.Since(start).Milliseconds()), ""
}

func extractSNI(p core.Profile) string {
	if p.Outbound != nil {
		if t, ok := p.Outbound["tls"].(map[string]any); ok {
			if sn, ok := t["server_name"].(string); ok && sn != "" {
				return sn
			}
		}
	}
	return p.Address
}

func probeEndpointsDirectOnOutbound(ctx context.Context, p core.Profile, timeout time.Duration) (map[string]int, map[string]string, bool, string) {
	results := make(map[string]int)
	errs := make(map[string]string)

	bctx, boxCancel := context.WithCancel(core.BuildCoreContext(ctx))
	defer boxCancel()

	obMap := make(map[string]any, len(p.Outbound))
	for k, v := range p.Outbound {
		obMap[k] = v
	}
	tag := "diag-ob"
	obMap["tag"] = tag

	doc := map[string]any{
		"log": map[string]any{"level": "error"},
		"dns": map[string]any{
			"servers": []map[string]any{
				{"type": "local", "tag": "dns-direct"},
			},
			"final": "dns-direct",
		},
		"inbounds": []map[string]any{},
		"outbounds": []map[string]any{
			obMap,
			{"type": "direct", "tag": "direct"},
		},
		"route": map[string]any{
			"final":                   "direct",
			"auto_detect_interface":   true,
			"default_domain_resolver": "dns-direct",
		},
	}
	rawDoc, _ := json.Marshal(doc)
	boxOpts, err := sjson.UnmarshalExtendedContext[option.Options](bctx, rawDoc)
	if err != nil {
		errs["init"] = err.Error()
		return results, errs, false, tag
	}
	inst, err := box.New(box.Options{Context: bctx, Options: boxOpts})
	if err != nil {
		errs["new"] = err.Error()
		return results, errs, false, tag
	}
	if err := inst.Start(); err != nil {
		errs["start"] = err.Error()
		_ = inst.Close()
		return results, errs, false, tag
	}
	defer func() {
		boxCancel()
		done := make(chan struct{})
		go func() {
			_ = inst.Close()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
	}()

	dnsCtx, dnsCancel := context.WithTimeout(ctx, 2*time.Second)
	ips, dnsErr := net.DefaultResolver.LookupHost(dnsCtx, "cp.cloudflare.com")
	dnsCancel()
	dnsOK := dnsErr == nil && len(ips) > 0

	ob, ok := inst.Outbound().Outbound(tag)
	if !ok || ob == nil {
		errs["outbound"] = "missing"
		return results, errs, dnsOK, tag
	}

	endpoints := []struct {
		name string
		url  string
	}{
		{"cloudflare", "http://cp.cloudflare.com/generate_204"},
		{"gstatic", "http://www.gstatic.com/generate_204"},
		{"trace", "http://1.1.1.1/cdn-cgi/trace"},
		{"ipify", "http://api.ipify.org"},
	}

	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, ep := range endpoints {
		wg.Add(1)
		go func(name, u string) {
			defer wg.Done()
			pCtx, cancel := context.WithTimeout(ctx, timeout)
			delay, uerr := urltest.URLTest(pCtx, u, ob)
			cancel()
			mu.Lock()
			if uerr != nil {
				results[name] = -1
				errs[name] = uerr.Error()
			} else {
				results[name] = int(delay)
			}
			mu.Unlock()
		}(ep.name, ep.url)
	}
	wg.Wait()
	return results, errs, dnsOK, tag
}

func realConnectViaHTTPProxy(p core.Profile, httpPort int) (int, string, string) {
	st := state.NewStateService()
	eng := core.NewSingBoxEngine(st)
	svc := core.NewCoreService(eng)
	svc.EnableUnprivilegedDesktopDefaults()
	_, err := svc.ImportProfiles(p.RawURI)
	if err != nil {
		return -1, "", "import: " + err.Error()
	}
	profs := svc.GetProfiles()
	if len(profs) == 0 {
		return -1, "", "empty profiles"
	}
	_, _ = svc.UpdateTunnelConfig(tunnel.TunnelConfig{
		Mode:       tunnel.ModeHTTP,
		SOCKS5Port: httpPort - 1,
		HTTPPort:   httpPort,
	})

	proxyURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", httpPort))
	tr := &http.Transport{
		Proxy:             http.ProxyURL(proxyURL),
		DisableKeepAlives: true,
	}
	defer func() {
		tr.CloseIdleConnections()
		done := make(chan struct{})
		go func() {
			_ = svc.Stop()
			svc.CleanupTunnelOnExit()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(1500 * time.Millisecond):
		}
	}()

	if _, err := svc.StartProfile(profs[0].ID); err != nil {
		return -1, "", "start: " + err.Error()
	}
	time.Sleep(100 * time.Millisecond)

	client := &http.Client{
		Timeout:   4 * time.Second,
		Transport: tr,
	}

	start := time.Now()
	resp, err := client.Get("http://api.ipify.org")
	if err != nil {
		return -1, "", "get: " + err.Error()
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		return -1, "", fmt.Sprintf("http_%d", resp.StatusCode)
	}
	ms := int(time.Since(start).Milliseconds())
	return ms, strings.TrimSpace(string(body)), ""
}

func runBatchAndCollect(ctx context.Context, profiles []core.Profile, concurrency int, timeout time.Duration, force bool, cache *probe.QuickTTLCache) (map[string]probe.QuickResult, time.Duration) {
	var mu sync.Mutex
	out := make(map[string]probe.QuickResult, len(profiles))
	start := time.Now()
	core.RunRealProxyURLTestBatchWithOpts(ctx, profiles, core.URLTestOptions{
		Concurrency: concurrency,
		Timeout:     timeout,
		Probes:      3,
		Cache:       cache,
		Force:       force,
	}, func(qr probe.QuickResult) {
		mu.Lock()
		out[qr.LocationID] = qr
		mu.Unlock()
	})
	return out, time.Since(start)
}

func TestPingDiagnosticsP1(t *testing.T) {
	if os.Getenv("VALTIS_RUN_PING_DIAG") != "1" {
		t.Skip("set VALTIS_RUN_PING_DIAG=1 to run live P1/P3 ping diagnostics")
	}

	profiles, storePath := loadRealUserProfiles(t)
	tuns := tunnel.DetectActiveExternalTUNAdapters()
	t.Logf("=== P1 DIAGNOSTIC CONTEXT ===")
	t.Logf("STORE=%s TOTAL_PROFILES=%d ACTIVE_EXTERNAL_TUNS=%v", storePath, len(profiles), tuns)

	ctx := context.Background()
	cache := probe.NewQuickTTLCache(15 * time.Second)

	// 1A. Full batch across ALL 128 profiles at conc=15, timeout=4.5s (current default)
	resAll15, durAll15 := runBatchAndCollect(ctx, profiles, 15, 4500*time.Millisecond, true, cache)
	ok15, to15, err15 := 0, 0, 0
	var failedAt15 []core.Profile
	errCodes15 := make(map[string]int)
	hostFailCount := make(map[string]int)
	hostOKCount := make(map[string]int)
	for _, p := range profiles {
		r := resAll15[p.ID]
		if r.Status == probe.QuickStatusOK || r.Status == probe.QuickStatusDegraded {
			ok15++
			hostOKCount[p.Address]++
		} else {
			if r.Status == probe.QuickStatusTimeout {
				to15++
			} else {
				err15++
			}
			errCodes15[r.ErrorCode]++
			hostFailCount[p.Address]++
			failedAt15 = append(failedAt15, p)
		}
	}
	t.Logf("FULL_BATCH_ALL_%d (conc=15, timeout=4.5s): elapsed=%v ok=%d timeout=%d err=%d errCodes=%v",
		len(profiles), durAll15.Round(time.Millisecond), ok15, to15, err15, errCodes15)

	// Check how many profiles share a host where SOME profiles succeeded and SOME timed out (smoking gun for burst/flake!)
	mixedHosts := 0
	for host, fc := range hostFailCount {
		if oc := hostOKCount[host]; oc > 0 && fc > 0 {
			mixedHosts++
			t.Logf("MIXED_HOST (same IP succeeded AND failed in batch!): host=%s ok=%d fail=%d", host, oc, fc)
		}
	}
	t.Logf("MIXED_HOSTS_COUNT=%d (hosts where identical IP succeeded on some rows and timed out on others)", mixedHosts)

	// 1B. Re-test the FAILED profiles at lower concurrency (conc=6, timeout=4.5s) to measure false-timeout recovery!
	if len(failedAt15) > 0 {
		resRetry6, durRetry6 := runBatchAndCollect(ctx, failedAt15, 6, 4500*time.Millisecond, true, nil)
		recovered := 0
		var recoveredNames []string
		for _, p := range failedAt15 {
			r := resRetry6[p.ID]
			if r.Status == probe.QuickStatusOK || r.Status == probe.QuickStatusDegraded {
				recovered++
				if len(recoveredNames) < 10 {
					recoveredNames = append(recoveredNames, fmt.Sprintf("%s=%dms", p.Name, r.LatencyMs))
				}
			}
		}
		t.Logf("RETEST_FAILED_%d_AT_CONC6: elapsed=%v recovered_fake_timeouts=%d/%d examples=%v",
			len(failedAt15), durRetry6.Round(time.Millisecond), recovered, len(failedAt15), recoveredNames)
	}

	// 1C. Immediate cache hit vs Force refresh check on 5 working profiles
	sample5 := make([]core.Profile, 0, 5)
	for _, p := range profiles {
		if resAll15[p.ID].Status == probe.QuickStatusOK {
			sample5 = append(sample5, p)
			if len(sample5) == 5 {
				break
			}
		}
	}
	freshCache := probe.NewQuickTTLCache(15 * time.Second)
	_, _ = runBatchAndCollect(ctx, sample5, 5, 3*time.Second, false, freshCache)
	resCached, _ := runBatchAndCollect(ctx, sample5, 5, 3*time.Second, false, freshCache)
	cachedHits := 0
	for _, r := range resCached {
		if r.FromCache {
			cachedHits++
		}
	}
	resForced, _ := runBatchAndCollect(ctx, sample5, 5, 3*time.Second, true, freshCache)
	forcedLive := 0
	for _, r := range resForced {
		if !r.FromCache {
			forcedLive++
		}
	}
	t.Logf("CACHE_CHECK (immediate 5): cachedHits=%d/5 forcedLive=%d/5", cachedHits, forcedLive)

	// 2. Build 16-server diagnostic comparison panel (diverse regions + failed nodes + dead RFC5737)
	picked := make([]core.Profile, 0, 18)
	seen := make(map[string]bool)
	addPick := func(p core.Profile) {
		if seen[p.ID] {
			return
		}
		seen[p.ID] = true
		picked = append(picked, p)
	}

	regionKeywords := []string{"Германия", "Финляндия", "Франция", "Чехия", "Белые списки", "Казахстан", "США", "Корея", "Япония", "Нидерланды"}
	for _, kw := range regionKeywords {
		for _, p := range profiles {
			if strings.Contains(p.Name, kw) {
				addPick(p)
				break
			}
		}
	}
	// Add 5 distinct-host failures from batch128 to see if they are real dead or fake timeout
	seenFailHost := make(map[string]bool)
	for _, p := range failedAt15 {
		if len(picked) >= 15 {
			break
		}
		if seenFailHost[p.Address] {
			continue
		}
		seenFailHost[p.Address] = true
		addPick(p)
	}
	deadProf := core.Profile{
		ID:       "dead-192-0-2-1",
		Name:     "Dead Test (192.0.2.1)",
		Protocol: "vless",
		Address:  "192.0.2.1",
		Port:     443,
		RawURI:   "vless://11111111-1111-1111-1111-111111111111@192.0.2.1:443?encryption=none&type=tcp#DeadTest",
		Outbound: map[string]any{
			"type":        "vless",
			"tag":         "proxy",
			"server":      "192.0.2.1",
			"server_port": 443,
			"uuid":        "11111111-1111-1111-1111-111111111111",
		},
	}
	addPick(deadProf)

	res1500, _ := runBatchAndCollect(ctx, picked, 8, 1500*time.Millisecond, true, nil)
	res3000, _ := runBatchAndCollect(ctx, picked, 8, 3000*time.Millisecond, true, nil)
	res5000, _ := runBatchAndCollect(ctx, picked, 8, 5000*time.Millisecond, true, nil)

	sort.SliceStable(picked, func(i, j int) bool {
		return picked[i].Name < picked[j].Name
	})

	t.Logf("=== PER-SERVER COMPARISON TABLE (%d servers) ===", len(picked))
	t.Logf("NAME | HOST | PROTO | BATCH128_C15 | Q_1.5s | Q_3s | Q_5s | CF | GSTATIC | TRACE | IPIFY | TCP | TLS | REAL_CONNECT | EXIT_IP | DNS_OK | OUTBOUND | TUN")

	httpPort := 23810
	for _, p := range picked {
		b128 := resAll15[p.ID]
		r15 := res1500[p.ID]
		r30 := res3000[p.ID]
		r50 := res5000[p.ID]

		fmtRes := func(r probe.QuickResult) string {
			if r.LocationID == "" {
				return "n/a"
			}
			if r.LatencyMs >= 0 && (r.Status == probe.QuickStatusOK || r.Status == probe.QuickStatusDegraded) {
				return fmt.Sprintf("%dms%v", r.LatencyMs, r.RawProbes)
			}
			return fmt.Sprintf("%s(%s)", r.Status, r.ErrorCode)
		}

		eps, epErrs, dnsOK, tag := probeEndpointsDirectOnOutbound(ctx, p, 3500*time.Millisecond)
		tcpMs, _ := tcpHandshakeMs(p.Address, p.Port, 2*time.Second)
		tlsMs, _ := tlsHandshakeMs(p.Address, p.Port, extractSNI(p), 2500*time.Millisecond)

		httpPort += 2
		realMs, exitIP, realErr := -1, "", ""
		if p.RawURI != "" {
			realMs, exitIP, realErr = realConnectViaHTTPProxy(p, httpPort)
		}

		fmtMs := func(v int, errStr string) string {
			if v >= 0 {
				return fmt.Sprintf("%dms", v)
			}
			if errStr != "" {
				if len(errStr) > 36 {
					errStr = errStr[:36]
				}
				return "FAIL(" + errStr + ")"
			}
			return "FAIL"
		}

		t.Logf("ROW: %s | %s:%d | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %s | %v | %s | %v",
			p.Name, p.Address, p.Port, p.Protocol,
			fmtRes(b128), fmtRes(r15), fmtRes(r30), fmtRes(r50),
			fmtMs(eps["cloudflare"], epErrs["cloudflare"]),
			fmtMs(eps["gstatic"], epErrs["gstatic"]),
			fmtMs(eps["trace"], epErrs["trace"]),
			fmtMs(eps["ipify"], epErrs["ipify"]),
			fmtMs(tcpMs, ""),
			fmtMs(tlsMs, ""),
			fmtMs(realMs, realErr),
			exitIP,
			dnsOK,
			tag,
			len(tuns) > 0,
		)
	}
}

func TestPingVerificationP3(t *testing.T) {
	if os.Getenv("VALTIS_RUN_PING_DIAG") != "1" {
		t.Skip("set VALTIS_RUN_PING_DIAG=1 to run live P3 ping verification")
	}

	profiles, storePath := loadRealUserProfiles(t)
	tuns := tunnel.DetectActiveExternalTUNAdapters()
	t.Logf("=== P3 VERIFICATION CONTEXT ===")
	t.Logf("STORE=%s TOTAL_PROFILES=%d ACTIVE_EXTERNAL_TUNS=%v", storePath, len(profiles), tuns)

	ctx := context.Background()
	cache := probe.NewQuickTTLCache(60 * time.Second)

	// 1. Full 128-profile batch using P2 defaults (Concurrency=8, Timeout=3s, Retries=2, hostPacer ON)
	var mu sync.Mutex
	resAll := make(map[string]probe.QuickResult, len(profiles))
	startAll := time.Now()
	core.RunRealProxyURLTestBatchWithOpts(ctx, profiles, core.URLTestOptions{
		Concurrency: core.DefaultURLTestConcurrency,
		Timeout:     core.DefaultURLTestTimeout,
		Probes:      core.DefaultURLTestProbes,
		Retries:     core.DefaultURLTestRetries,
		Cache:       cache,
		Force:       true,
	}, func(qr probe.QuickResult) {
		mu.Lock()
		resAll[qr.LocationID] = qr
		mu.Unlock()
	})
	durAll := time.Since(startAll)

	okAll, tcpFallbackAll, toAll, errAll := 0, 0, 0, 0
	begetTotal, begetOK := 0, 0
	most1Total, most1OK := 0, 0
	errCodes := make(map[string]int)
	epCounts := make(map[string]int)
	for _, p := range profiles {
		r := resAll[p.ID]
		if p.Address == "198.51.100.16" {
			begetTotal++
		}
		if p.Address == "198.51.100.15" {
			most1Total++
		}
		if r.Status == probe.QuickStatusOK || r.Status == probe.QuickStatusDegraded {
			okAll++
			epCounts[r.EndpointLabel]++
			if p.Address == "198.51.100.16" {
				begetOK++
			}
			if p.Address == "198.51.100.15" {
				most1OK++
			}
		} else {
			if r.TCPFallbackOK {
				tcpFallbackAll++
			}
			if r.Status == probe.QuickStatusTimeout {
				toAll++
			} else {
				errAll++
			}
			errCodes[r.ErrorCode]++
		}
	}
	t.Logf("P3_FULL_BATCH_%d (conc=%d, timeout=%v, retries=%d): elapsed=%v ok=%d timeout=%d err=%d tcp_fallback_degraded=%d errCodes=%v endpoints=%v",
		len(profiles), core.DefaultURLTestConcurrency, core.DefaultURLTestTimeout, core.DefaultURLTestRetries,
		durAll.Round(time.Millisecond), okAll, toAll, errAll, tcpFallbackAll, errCodes, epCounts)
	t.Logf("P3_BEGET_BRIDGE (198.51.100.16): ok=%d/%d (was 0/54 in P1!)", begetOK, begetTotal)
	t.Logf("P3_MOST1_DEAD_HOST (198.51.100.15): ok=%d/%d (expected 0/%d genuinely dead)", most1OK, most1Total, most1Total)

	// 2. Compare the exact 15 real host panel from P1 + Dead RFC5737 192.0.2.1
	targetHosts := []string{
		"198.51.100.11",
		"198.51.100.12",
		"198.51.100.103",
		"198.51.100.13",
		"198.51.100.101",
		"198.51.100.102",
		"198.51.100.14",
		"198.51.100.15",
		"198.51.100.16",
		"198.51.100.17",
		"198.51.100.18",
		"198.51.100.19",
		"198.51.100.20",
		"198.51.100.21",
		"198.51.100.22",
	}
	t.Logf("=== P3 PANEL RESULTS (AFTER FIX) ===")
	for _, host := range targetHosts {
		for _, p := range profiles {
			if p.Address == host {
				r := resAll[p.ID]
				t.Logf("P3_ROW: %s | %s:%d | status=%s | latency=%dms | raw=%v | ep=%s | ob=%s | tcpFB=%v | slow=%v | tun=%v | err=%s | cache=%s",
					p.Name, p.Address, p.Port, r.Status, r.LatencyMs, r.RawProbes,
					r.EndpointLabel, r.OutboundUsed, r.TCPFallbackOK, r.Slow, r.TUNActive, r.ErrorCode, r.CacheSource)
				break
			}
		}
	}

	// 3. Dead server 192.0.2.1:443 check (must timeout honestly after 3s+retries, never 0ms/5ms)
	deadProf := core.Profile{
		ID:       "dead-192-0-2-1",
		Name:     "Dead Test (192.0.2.1)",
		Protocol: "vless",
		Address:  "192.0.2.1",
		Port:     443,
		RawURI:   "vless://11111111-1111-1111-1111-111111111111@192.0.2.1:443?encryption=none&type=tcp#DeadTest",
		Outbound: map[string]any{
			"type":        "vless",
			"tag":         "proxy",
			"server":      "192.0.2.1",
			"server_port": 443,
			"uuid":        "11111111-1111-1111-1111-111111111111",
		},
	}
	deadStart := time.Now()
	var deadRes probe.QuickResult
	core.RunRealProxyURLTestBatchWithOpts(ctx, []core.Profile{deadProf}, core.URLTestOptions{
		Concurrency: 1,
		Timeout:     core.DefaultURLTestTimeout,
		Probes:      3,
		Retries:     core.DefaultURLTestRetries,
		Force:       true,
	}, func(qr probe.QuickResult) {
		deadRes = qr
	})
	deadElapsed := time.Since(deadStart)
	t.Logf("P3_DEAD_192_0_2_1: elapsed=%v status=%s latency=%d tcpFB=%v err=%s tun=%v",
		deadElapsed.Round(time.Millisecond), deadRes.Status, deadRes.LatencyMs, deadRes.TCPFallbackOK, deadRes.ErrorCode, deadRes.TUNActive)
	if deadRes.LatencyMs >= 0 {
		t.Fatalf("dead 192.0.2.1 must NOT return positive latency, got %dms", deadRes.LatencyMs)
	}
	if deadElapsed < 6*time.Second {
		t.Fatalf("dead 192.0.2.1 should take >=6s across 3s timeout + retries, took %v", deadElapsed)
	}

	// 4. Force refresh & OnNetworkChange cache invalidation verification
	sample3 := make([]core.Profile, 0, 3)
	for _, p := range profiles {
		if resAll[p.ID].Status == probe.QuickStatusOK {
			sample3 = append(sample3, p)
			if len(sample3) == 3 {
				break
			}
		}
	}
	if len(sample3) > 0 {
		cachedRes := make(map[string]probe.QuickResult)
		core.RunRealProxyURLTestBatchWithOpts(ctx, sample3, core.URLTestOptions{
			Concurrency: 3,
			Timeout:     3 * time.Second,
			Cache:       cache,
			Force:       false,
		}, func(qr probe.QuickResult) {
			mu.Lock()
			cachedRes[qr.LocationID] = qr
			mu.Unlock()
		})
		time.Sleep(50 * time.Millisecond)
		forcedRes := make(map[string]probe.QuickResult)
		core.RunRealProxyURLTestBatchWithOpts(ctx, sample3, core.URLTestOptions{
			Concurrency: 3,
			Timeout:     3 * time.Second,
			Cache:       cache,
			Force:       true,
		}, func(qr probe.QuickResult) {
			mu.Lock()
			forcedRes[qr.LocationID] = qr
			mu.Unlock()
		})
		cachedHits, forcedLive, fresherTS := 0, 0, 0
		for _, p := range sample3 {
			if cachedRes[p.ID].FromCache {
				cachedHits++
			}
			if !forcedRes[p.ID].FromCache && forcedRes[p.ID].CacheSource == probe.CacheSourceLive {
				forcedLive++
			}
			if forcedRes[p.ID].Timestamp.After(cachedRes[p.ID].Timestamp) {
				fresherTS++
			}
		}
		t.Logf("P3_CACHE_FORCE_REFRESH: cachedHits=%d/%d forcedLive=%d/%d fresherTS=%d/%d",
			cachedHits, len(sample3), forcedLive, len(sample3), fresherTS, len(sample3))
		if cachedHits != len(sample3) || forcedLive != len(sample3) || fresherTS != len(sample3) {
			t.Fatalf("cache/force refresh check failed: cached=%d forced=%d fresher=%d", cachedHits, forcedLive, fresherTS)
		}
	}

	// 5. Verify %TEMP%/valtis-probe.log has real P2 entries
	logPath := probe.DebugLogPath()
	logData, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatalf("expected probe log at %s: %v", logPath, err)
	}
	logStr := string(logData)
	lines := strings.Split(strings.TrimSpace(logStr), "\n")
	hasEndpoint := strings.Contains(logStr, "endpoint=")
	hasOutbound := strings.Contains(logStr, "outbound=")
	hasFinal := strings.Contains(logStr, "final median=")
	t.Logf("P3_PROBE_LOG: path=%s total_lines=%d has_endpoint=%v has_outbound=%v has_final=%v",
		logPath, len(lines), hasEndpoint, hasOutbound, hasFinal)
	if !hasEndpoint || !hasOutbound || !hasFinal {
		t.Fatalf("probe log missing expected structured fields")
	}
}

func TestMost2UUIDCheck(t *testing.T) {
	if os.Getenv("VALTIS_RUN_PING_DIAG") != "1" {
		t.Skip("set VALTIS_RUN_PING_DIAG=1")
	}
	profiles, _ := loadRealUserProfiles(t)
	seenUUID := make(map[string]bool)
	var sample []core.Profile
	for _, p := range profiles {
		if p.Address != "198.51.100.16" {
			continue
		}
		uid, _ := p.Outbound["uuid"].(string)
		if seenUUID[uid] {
			continue
		}
		seenUUID[uid] = true
		sample = append(sample, p)
	}
	ctx := context.Background()
	for i, p := range sample {
		eps, errs, _, _ := probeEndpointsDirectOnOutbound(ctx, p, 3500*time.Millisecond)
		t.Logf("[%02d/%d] %s (uuid=%v) | CF=%dms (%s) | gstatic=%dms | trace=%dms",
			i+1, len(sample), p.Name, p.Outbound["uuid"], eps["cloudflare"], errs["cloudflare"], eps["gstatic"], eps["trace"])
		time.Sleep(1500 * time.Millisecond)
	}
}
