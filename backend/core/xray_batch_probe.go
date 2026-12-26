package core

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"
	"golang.org/x/sync/semaphore"

	"valtis-next/backend/probe"
)

const (
	DefaultCloudflareTraceURL = "https://www.cloudflare.com/cdn-cgi/trace"
	AvailabilityFastTimeout   = 2000 * time.Millisecond
	xrayBatchChunkSize        = 48
)

type httpDialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

type httpProbeOutcome struct {
	LatencyMs      int
	EndpointLabel  string
	EndpointURL    string
	Expectation    probeStatusExpectation
	CloudflareColo string
	ExitIP         string
}

type probeStatusExpectation int

const (
	expectStrict204 probeStatusExpectation = iota
	expectTrace200
	expect200Or204
)

// quickCacheEndpointKey returns a canonical cache key suffix binding a QuickResult
// strictly to the active mode + effective custom/provider URLs so mode or endpoint edits
// can never serve stale results from a different destination.
func quickCacheEndpointKey(mode probe.QuickPingMode, customURL, providerEP string) string {
	m := probe.NormalizeQuickPingMode(string(mode))
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	c, _ := probe.ValidateProbeURL(customURL, true, allowLB)
	p, _ := probe.ValidateProbeURL(providerEP, false, allowLB)
	return string(m) + "|" + c + "|" + p
}

// buildModeEndpoints returns the exact honest endpoint chain for the selected QuickPingMode.
// Strict modes (cloudflare_204, cloudflare_trace, gstatic_204, custom_cloudflare) NEVER silently substitute
// another provider when their target fails; only smart_universal and availability_only perform honest fallback.
func buildModeEndpoints(mode probe.QuickPingMode, customURL, providerEP string) []probeEndpoint {
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	cleanCustom, _ := probe.ValidateProbeURL(customURL, true, allowLB)
	cleanProv, _ := probe.ValidateProbeURL(providerEP, false, allowLB)
	switch mode {
	case probe.QuickModeSmartUniversal:
		out := make([]probeEndpoint, 0, 5)
		if cleanCustom != "" {
			out = append(out, probeEndpoint{label: "custom", url: cleanCustom})
		}
		if cleanProv != "" && cleanProv != cleanCustom {
			out = append(out, probeEndpoint{label: "owner", url: cleanProv})
		}
		out = append(out,
			probeEndpoint{label: "cloudflare", url: DefaultURLTestPrimary},
			probeEndpoint{label: "gstatic", url: DefaultURLTestFallback},
			probeEndpoint{label: "gstatic-https", url: DefaultURLTestHTTPSFallback},
		)
		return out
	case probe.QuickModeCloudflareTrace:
		// Strict HTTPS-only Cloudflare Trace (never silently downgrade to plaintext HTTP).
		return []probeEndpoint{
			{label: "cf-trace", url: DefaultCloudflareTraceURL},
		}
	case probe.QuickModeGstatic204:
		// Strict Google 204 check (never mask Google outage with Cloudflare).
		return []probeEndpoint{
			{label: "gstatic", url: DefaultURLTestFallback},
		}
	case probe.QuickModeHappProxy:
		return []probeEndpoint{
			{label: "happ-cf", url: DefaultURLTestPrimary},
			{label: "happ-google", url: DefaultURLTestHTTPSFallback},
			{label: "happ-google-http", url: DefaultURLTestFallback},
		}
	case probe.QuickModeClashUnified:
		return []probeEndpoint{
			{label: "mihomo-cf", url: DefaultURLTestPrimary},
			{label: "mihomo-google", url: DefaultURLTestHTTPSFallback},
		}
	case probe.QuickModeDualReal:
		return []probeEndpoint{
			{label: "cloudflare", url: DefaultURLTestPrimary},
			{label: "gstatic", url: DefaultURLTestFallback},
		}
	case probe.QuickModeCustomCF:
		// Strict custom/owner URL check when configured (never mask broken custom URL with Cloudflare).
		if cleanCustom != "" {
			return []probeEndpoint{{label: "custom-cf", url: cleanCustom}}
		}
		if cleanProv != "" {
			return []probeEndpoint{{label: "owner", url: cleanProv}}
		}
		return []probeEndpoint{{label: "cloudflare", url: DefaultURLTestPrimary}}
	case probe.QuickModeAvailability:
		if cleanProv != "" {
			return []probeEndpoint{
				{label: "owner", url: cleanProv},
				{label: "cloudflare", url: DefaultURLTestPrimary},
			}
		}
		return []probeEndpoint{
			{label: "cloudflare", url: DefaultURLTestPrimary},
			{label: "gstatic", url: DefaultURLTestFallback},
		}
	default: // QuickModeCloudflare204 (strict Cloudflare 204, or provider override when set explicitly)
		if cleanProv != "" {
			return []probeEndpoint{{label: "owner", url: cleanProv}}
		}
		return []probeEndpoint{{label: "cloudflare", url: DefaultURLTestPrimary}}
	}
}

func endpointStatusExpectation(mode probe.QuickPingMode, ep probeEndpoint) probeStatusExpectation {
	switch mode {
	case probe.QuickModeCloudflareTrace:
		return expectTrace200
	case probe.QuickModeHappProxy, probe.QuickModeClashUnified:
		return expectStrict204
	case probe.QuickModeCloudflare204, probe.QuickModeGstatic204, probe.QuickModeDualReal, probe.QuickModeSmartUniversal:
		if ep.label == "cloudflare" || ep.label == "gstatic" || ep.label == "gstatic-https" {
			return expectStrict204
		}
		return expect200Or204
	case probe.QuickModeCustomCF:
		if ep.label == "cloudflare" {
			return expectStrict204
		}
		return expect200Or204
	default:
		if ep.label == "cloudflare" || ep.label == "gstatic" {
			return expectStrict204
		}
		return expect200Or204
	}
}

// parseCloudflareTrace extracts validated 3-letter IATA `colo=XXX` and real `ip=...` from Cloudflare `/cdn-cgi/trace`.
func parseCloudflareTrace(body string) (colo, exitIP string) {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "colo=") {
			cand := strings.TrimSpace(strings.TrimPrefix(line, "colo="))
			if len(cand) == 3 && cand[0] >= 'A' && cand[0] <= 'Z' && cand[1] >= 'A' && cand[1] <= 'Z' && cand[2] >= 'A' && cand[2] <= 'Z' {
				colo = cand
			}
		} else if strings.HasPrefix(line, "ip=") {
			ipStr := strings.TrimSpace(strings.TrimPrefix(line, "ip="))
			if net.ParseIP(ipStr) != nil {
				exitIP = ipStr
			}
		}
	}
	return colo, exitIP
}

// parseCloudflareTraceColo remains exported/usable for existing unit tests.
func parseCloudflareTraceColo(body string) string {
	colo, _ := parseCloudflareTrace(body)
	return colo
}

// isBuiltInPublicProbeHost returns true only for hardcoded, immutable public probe hosts.
// Built-in hosts dial by hostname through the VPN proxy so ISP DNS blocking never breaks probes;
// untrusted custom/provider hostnames are DNS-resolved and IP-pinned locally to defeat DNS rebinding SSRF.
func isBuiltInPublicProbeHost(host string) bool {
	switch strings.ToLower(strings.TrimSpace(host)) {
	case "cp.cloudflare.com", "www.cloudflare.com", "www.gstatic.com", "api.ipify.org":
		return true
	default:
		return false
	}
}

// runSingleHTTPProbe executes one strict HTTP(S) GET over dialFn, rejecting redirects,
// SSRF/private/rebinding targets, truncated bodies, HTML captive portals on 200, and unexpected HTTP status codes.
func runSingleHTTPProbe(ctx context.Context, dialFn httpDialFunc, targetURL string, timeout time.Duration, expect probeStatusExpectation) (int, string, string, error) {
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	if _, verr := probe.ValidateProbeURL(targetURL, false, allowLB); verr != nil {
		return -1, "", "", verr
	}
	parsedTarget, perr := url.Parse(targetURL)
	if perr != nil {
		return -1, "", "", perr
	}
	targetHost := parsedTarget.Hostname()

	safeDial := func(c context.Context, network, addr string) (net.Conn, error) {
		host, port, herr := net.SplitHostPort(addr)
		if herr != nil {
			return nil, errors.New("invalid_probe_addr")
		}
		if ip := net.ParseIP(host); ip != nil {
			if probe.IsPrivateOrRestrictedIP(ip) && !(allowLB && ip.IsLoopback()) {
				return nil, errors.New("ssrf_target_blocked")
			}
			return dialFn(c, network, addr)
		}
		// Built-in immutable public endpoints resolve through the exit tunnel (survives ISP DNS poisoning).
		if isBuiltInPublicProbeHost(host) {
			return dialFn(c, network, addr)
		}
		// Untrusted custom/provider hostnames: resolve and pin approved public IPs (preferring IPv4 then IPv6)
		// so a broken IPv6 record never causes false timeouts and DNS rebinding to private IPs is blocked.
		ips, lerr := net.DefaultResolver.LookupIP(c, "ip", host)
		if lerr != nil || len(ips) == 0 {
			return nil, errors.New("ssrf_dns_lookup_failed")
		}
		var v4List, v6List []net.IP
		for _, ip := range ips {
			if probe.IsPrivateOrRestrictedIP(ip) && !(allowLB && ip.IsLoopback()) {
				return nil, errors.New("ssrf_dns_rebinding_blocked")
			}
			if ip.To4() != nil {
				v4List = append(v4List, ip)
			} else {
				v6List = append(v6List, ip)
			}
		}
		orderedIPs := append(v4List, v6List...)
		if len(orderedIPs) == 0 {
			return nil, errors.New("ssrf_dns_no_public_ip")
		}
		var lastDialErr error
		for _, ip := range orderedIPs {
			conn, derr := dialFn(c, network, net.JoinHostPort(ip.String(), port))
			if derr == nil {
				return conn, nil
			}
			lastDialErr = derr
			if c.Err() != nil {
				break
			}
		}
		return nil, lastDialErr
	}

	tr := &http.Transport{
		DisableKeepAlives: true,
		DialContext:       safeDial,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: targetHost,
		},
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return -1, "", "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return -1, "", "", err
	}
	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, 4097))
	_ = resp.Body.Close()
	if readErr != nil {
		return -1, "", "", fmt.Errorf("truncated response body: %w", readErr)
	}
	if len(bodyBytes) > 4096 {
		return -1, "", "", errors.New("probe response body exceeded 4096 bytes")
	}

	colo := ""
	exitIP := ""
	bodyText := string(bodyBytes)
	switch expect {
	case expectStrict204:
		if resp.StatusCode != http.StatusNoContent {
			return -1, "", "", fmt.Errorf("expected HTTP 204, got %d", resp.StatusCode)
		}
	case expectTrace200:
		if resp.StatusCode != http.StatusOK {
			return -1, "", "", fmt.Errorf("expected trace HTTP 200, got %d", resp.StatusCode)
		}
		colo, exitIP = parseCloudflareTrace(bodyText)
		if colo == "" {
			return -1, "", "", errors.New("invalid cloudflare trace payload")
		}
	default: // expect200Or204 (custom Worker / owner ping URL: never populate untrusted ExitIP/colo!)
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
			return -1, "", "", fmt.Errorf("unexpected HTTP %d", resp.StatusCode)
		}
		if resp.StatusCode == http.StatusOK {
			ct := strings.ToLower(resp.Header.Get("Content-Type"))
			if strings.Contains(ct, "text/html") || looksLikeHTML(bodyText) {
				return -1, "", "", errors.New("rejected HTML page on custom 200/204 probe endpoint")
			}
		}
	}

	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, colo, exitIP, nil
}

func deadlineOr(ctx context.Context, fallback time.Time) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return fallback
}

// runClashUnifiedKeepAliveProbe implements Clash Meta / Mihomo's `unified-delay: true` algorithm:
// sends a 1st HTTP/1.1 keep-alive GET to warm up TCP/TLS/proxy handshake, then times a 2nd GET
// over the EXACT SAME warm keep-alive socket for pure post-handshake RTT!
func runClashUnifiedKeepAliveProbe(
	ctx context.Context,
	dialFn httpDialFunc,
	targetURL string,
	timeout time.Duration,
) (int, error) {
	u, err := url.Parse(targetURL)
	if err != nil || u.Host == "" {
		return -1, errors.New("invalid probe url")
	}
	targetHost := u.Hostname()
	tr := &http.Transport{
		DisableKeepAlives:   false,
		MaxIdleConns:        1,
		MaxIdleConnsPerHost: 1,
		DialContext:         dialFn,
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS12,
			ServerName: targetHost,
		},
	}
	defer tr.CloseIdleConnections()

	client := &http.Client{
		Transport: tr,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	budgetCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Step 1: Warm-up request (establishes TCP + proxy tunnel + upstream HTTP keep-alive socket)
	req1, err := http.NewRequestWithContext(budgetCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return -1, err
	}
	req1.Header.Set("Connection", "keep-alive")
	req1.Header.Set("User-Agent", "ClashMeta/Mihomo UnifiedDelay")
	resp1, err := client.Do(req1)
	if err != nil {
		return -1, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp1.Body, 4096))
	_ = resp1.Body.Close()
	if resp1.StatusCode != http.StatusNoContent {
		return -1, fmt.Errorf("expected HTTP 204 on warmup, got %d", resp1.StatusCode)
	}

	// Step 2: Measured keep-alive request (pure warm RTT without 1st-packet handshake inflation!)
	req2, err := http.NewRequestWithContext(budgetCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return -1, err
	}
	req2.Header.Set("Connection", "keep-alive")
	req2.Header.Set("User-Agent", "ClashMeta/Mihomo UnifiedDelay")
	start := time.Now()
	resp2, err := client.Do(req2)
	if err != nil {
		return -1, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp2.Body, 4096))
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusNoContent {
		return -1, fmt.Errorf("expected HTTP 204 on unified probe, got %d", resp2.StatusCode)
	}
	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, nil
}

// runHTTPProbeOverDialer runs mode-specific HTTP verification over any proxy dialer (sing-box outbound OR Xray SOCKS5)
// under ONE unified per-profile timeout budget (never stacking 3x timeouts into 18-27s stalls).
func runHTTPProbeOverDialer(
	ctx context.Context,
	dialFn httpDialFunc,
	mode probe.QuickPingMode,
	customURL, providerEP string,
	timeout time.Duration,
) (httpProbeOutcome, error) {
	if timeout <= 0 {
		if mode == probe.QuickModeAvailability {
			timeout = AvailabilityFastTimeout
		} else {
			timeout = DefaultURLTestTimeout
		}
	}

	if mode == probe.QuickModeClashUnified {
		budgetCtx, budgetCancel := context.WithTimeout(ctx, timeout)
		defer budgetCancel()
		eps := buildModeEndpoints(mode, customURL, providerEP)
		var lastErr error
		for i, ep := range eps {
			if budgetCtx.Err() != nil {
				break
			}
			rem := time.Until(deadlineOr(budgetCtx, time.Now().Add(timeout)))
			if rem < 250*time.Millisecond {
				break
			}
			stepTimeout := rem
			if len(eps) > 1 && i < len(eps)-1 {
				if share := (rem * 65) / 100; share >= 750*time.Millisecond {
					stepTimeout = share
				}
			}
			ms, err := runClashUnifiedKeepAliveProbe(budgetCtx, dialFn, ep.url, stepTimeout)
			if err == nil && ms > 0 {
				return httpProbeOutcome{
					LatencyMs:     ms,
					EndpointLabel: ep.label,
					EndpointURL:   ep.url,
					Expectation:   expectStrict204,
				}, nil
			}
			lastErr = err
			if isHardProtocolError(classifyURLTestError(err)) {
				break
			}
		}
		if lastErr == nil {
			lastErr = context.DeadlineExceeded
		}
		return httpProbeOutcome{}, lastErr
	}

	if mode == probe.QuickModeDualReal {
		// Execute Cloudflare 204 and Google gstatic 204 IN PARALLEL under one shared timeout budget!
		dualCtx, dualCancel := context.WithTimeout(ctx, timeout)
		defer dualCancel()
		type dualRes struct {
			ms  int
			err error
		}
		chCF := make(chan dualRes, 1)
		chGG := make(chan dualRes, 1)
		go func() {
			ms, _, _, err := runSingleHTTPProbe(dualCtx, dialFn, DefaultURLTestPrimary, timeout, expectStrict204)
			chCF <- dualRes{ms: ms, err: err}
		}()
		go func() {
			ms, _, _, err := runSingleHTTPProbe(dualCtx, dialFn, DefaultURLTestFallback, timeout, expectStrict204)
			chGG <- dualRes{ms: ms, err: err}
		}()
		r1 := <-chCF
		r2 := <-chGG
		if r1.err != nil {
			return httpProbeOutcome{}, fmt.Errorf("cloudflare: %w", r1.err)
		}
		if r2.err != nil {
			return httpProbeOutcome{}, fmt.Errorf("gstatic: %w", r2.err)
		}
		avg := (r1.ms + r2.ms) / 2
		if avg < 1 {
			avg = 1
		}
		return httpProbeOutcome{LatencyMs: avg, EndpointLabel: "cf+google"}, nil
	}

	// Shared bounded deadline across all endpoints in the chain (prevents multi-endpoint stalls).
	budgetCtx, budgetCancel := context.WithTimeout(ctx, timeout)
	defer budgetCancel()
	eps := buildModeEndpoints(mode, customURL, providerEP)

	// Staggered Happy-Eyeballs hedge for SmartUniversal, HappProxy, and Availability:
	// Start primary endpoint immediately; if primary errors OR has not answered within hedgeDelay (~950ms),
	// launch fallback endpoint(s) IN PARALLEL so slow/throttled Cloudflare NEVER starves gstatic 204!
	if (mode == probe.QuickModeSmartUniversal || mode == probe.QuickModeHappProxy || mode == probe.QuickModeAvailability) && len(eps) > 1 {
		hedgeDelay := timeout / 4
		if hedgeDelay < 450*time.Millisecond {
			hedgeDelay = 450 * time.Millisecond
		}
		if hedgeDelay > 1100*time.Millisecond {
			hedgeDelay = 1100 * time.Millisecond
		}
		type epRes struct {
			idx int
			out httpProbeOutcome
			err error
		}
		resCh := make(chan epRes, len(eps))
		launched := 0
		completed := 0
		var lastErr error

		launch := func(idx int) {
			ep := eps[idx]
			exp := endpointStatusExpectation(mode, ep)
			launched++
			go func() {
				rem := time.Until(deadlineOr(budgetCtx, time.Now().Add(timeout)))
				if rem < 200*time.Millisecond {
					resCh <- epRes{idx: idx, err: context.DeadlineExceeded}
					return
				}
				ms, colo, exitIP, err := runSingleHTTPProbe(budgetCtx, dialFn, ep.url, rem, exp)
				if err != nil {
					resCh <- epRes{idx: idx, err: err}
					return
				}
				epLabel := ep.label
				if idx > 0 && (mode == probe.QuickModeSmartUniversal || mode == probe.QuickModeAvailability) {
					epLabel = ep.label + " (резерв)"
				}
				resCh <- epRes{
					idx: idx,
					out: httpProbeOutcome{
						LatencyMs:      ms,
						EndpointLabel:  epLabel,
						EndpointURL:    ep.url,
						Expectation:    exp,
						CloudflareColo: colo,
						ExitIP:         exitIP,
					},
				}
			}()
		}

		launch(0)
		var hedgeTimer *time.Timer
		armHedge := func() {
			if launched < len(eps) {
				if hedgeTimer != nil {
					hedgeTimer.Stop()
				}
				hedgeTimer = time.NewTimer(hedgeDelay)
			}
		}
		armHedge()
		defer func() {
			if hedgeTimer != nil {
				hedgeTimer.Stop()
			}
		}()

		for completed < len(eps) {
			var timerCh <-chan time.Time
			if hedgeTimer != nil && launched < len(eps) {
				timerCh = hedgeTimer.C
			}
			select {
			case r := <-resCh:
				completed++
				if r.err == nil && r.out.LatencyMs > 0 {
					return r.out, nil
				}
				lastErr = r.err
				if isHardProtocolError(classifyURLTestError(r.err)) {
					return httpProbeOutcome{}, lastErr
				}
				// Primary failed quickly -> immediately fire next fallback without waiting for hedgeTimer!
				if launched < len(eps) {
					launch(launched)
					armHedge()
				}
			case <-timerCh:
				if launched < len(eps) {
					launch(launched)
					armHedge()
				}
			case <-budgetCtx.Done():
				if lastErr == nil {
					lastErr = budgetCtx.Err()
				}
				return httpProbeOutcome{}, lastErr
			}
		}
		if lastErr == nil {
			lastErr = context.DeadlineExceeded
		}
		return httpProbeOutcome{}, lastErr
	}

	var lastErr error
	for i, ep := range eps {
		if budgetCtx.Err() != nil {
			break
		}
		rem := time.Until(deadlineOr(budgetCtx, time.Now().Add(timeout)))
		if rem < 250*time.Millisecond {
			break
		}
		stepTimeout := rem
		if len(eps) > 1 && i < len(eps)-1 {
			share := (rem * 55) / 100
			if share >= 750*time.Millisecond {
				stepTimeout = share
			}
		}
		exp := endpointStatusExpectation(mode, ep)
		ms, colo, exitIP, err := runSingleHTTPProbe(budgetCtx, dialFn, ep.url, stepTimeout, exp)
		if err == nil {
			epLabel := ep.label
			if i > 0 && (mode == probe.QuickModeSmartUniversal || mode == probe.QuickModeAvailability) {
				epLabel = ep.label + " (резерв)"
			}
			return httpProbeOutcome{
				LatencyMs:      ms,
				EndpointLabel:  epLabel,
				EndpointURL:    ep.url,
				Expectation:    exp,
				CloudflareColo: colo,
				ExitIP:         exitIP,
			}, nil
		}
		lastErr = err
		code := classifyURLTestError(err)
		if isHardProtocolError(code) {
			break
		}
	}
	if lastErr == nil {
		if budgetCtx.Err() != nil {
			lastErr = budgetCtx.Err()
		} else {
			lastErr = context.DeadlineExceeded
		}
	}
	return httpProbeOutcome{}, lastErr
}

// sharedXrayBatch launches ONE headless xray.exe process for up to xrayBatchChunkSize unique XHTTP profiles,
// eliminating per-profile OS process spawn storms (5-10x faster, ~10x less RAM, fewer AV heuristics).
type sharedXrayBatch struct {
	cmd      *exec.Cmd
	user     string
	pass     string
	ports    map[int]int    // item index -> local loopback SOCKS5 port
	badItems map[int]string // item index -> config build error (isolated so 1 bad profile never fails the chunk!)
	doneCh   chan struct{}
}

func startSharedXrayBatch(ctx context.Context, profiles []Profile) (*sharedXrayBatch, error) {
	bin := FindXrayBinary()
	if bin == "" {
		return nil, errors.New("xray.exe не найден")
	}
	user := "vb-" + randomSidecarCred()[:10]
	pass := randomSidecarCred()

	inbounds := make([]map[string]any, 0, len(profiles))
	outbounds := make([]map[string]any, 0, len(profiles)*2+1)
	rules := make([]map[string]any, 0, len(profiles))
	ports := make(map[int]int, len(profiles))
	badItems := make(map[int]string)
	var validPortList []int

	for i, p := range profiles {
		port, err := allocateLocalPort()
		if err != nil {
			badItems[i] = "port_alloc_failed"
			continue
		}
		singleRaw, err := BuildXrayConfigJSONWithAuth(p, port, user, pass)
		if err != nil {
			badItems[i] = "config_invalid"
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(singleRaw, &doc); err != nil {
			badItems[i] = "config_invalid"
			continue
		}
		rawObs, _ := doc["outbounds"].([]any)
		var proxyOb map[string]any
		var fragOb map[string]any
		for _, item := range rawObs {
			m, _ := item.(map[string]any)
			if m == nil {
				continue
			}
			tag, _ := m["tag"].(string)
			proto := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
			if tag == "frag" {
				fragOb = m
				continue
			}
			if tag == "proxy" {
				proxyOb = m
			} else if proxyOb == nil && proto != "" && proto != "freedom" && proto != "blackhole" && proto != "dns" && proto != "loopback" {
				// Accept single-outbound Happ JSON profiles regardless of custom outbound tag (e.g. "vless-out", "hy2-fi")
				proxyOb = m
			}
		}
		if proxyOb == nil {
			badItems[i] = "config_invalid"
			continue
		}
		inTag := fmt.Sprintf("socks-%d", i)
		outTag := fmt.Sprintf("out-%d", i)
		proxyOb["tag"] = outTag
		if fragOb != nil {
			fragTag := fmt.Sprintf("frag-%d", i)
			fragOb["tag"] = fragTag
			if ss, ok := proxyOb["streamSettings"].(map[string]any); ok {
				if so, ok := ss["sockopt"].(map[string]any); ok {
					so["dialerProxy"] = fragTag
				}
			}
			outbounds = append(outbounds, fragOb)
		}
		outbounds = append(outbounds, proxyOb)
		inbounds = append(inbounds, map[string]any{
			"tag":      inTag,
			"listen":   "127.0.0.1",
			"port":     port,
			"protocol": "socks",
			"settings": map[string]any{
				"auth": "password",
				"udp":  true,
				"accounts": []map[string]any{
					{"user": user, "pass": pass},
				},
			},
		})
		rules = append(rules, map[string]any{
			"type":        "field",
			"inboundTag":  []string{inTag},
			"outboundTag": outTag,
		})
		ports[i] = port
		validPortList = append(validPortList, port)
	}
	if len(validPortList) == 0 {
		return nil, errors.New("no valid xray profiles in batch")
	}
	outbounds = append(outbounds, map[string]any{"tag": "direct", "protocol": "freedom"})

	batchDoc := map[string]any{
		"log": map[string]any{"loglevel": "error"},
		"dns": map[string]any{
			"servers": []any{"localhost", "1.1.1.1", "8.8.8.8"},
		},
		"inbounds":  inbounds,
		"outbounds": outbounds,
		"routing": map[string]any{
			"domainStrategy": "AsIs",
			"rules":          rules,
		},
	}
	cfgBytes, err := json.Marshal(batchDoc)
	if err != nil {
		return nil, err
	}

	cmd := exec.Command(bin, "run", "-c", "stdin:")
	cmd.Dir = filepath.Dir(bin)
	hideChildWindow(cmd)
	cmd.Stdin = bytes.NewReader(cfgBytes)
	var stderr bytes.Buffer
	cmd.Stdout = io.Discard
	cmd.Stderr = &stderr

	doneCh := make(chan struct{})
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() {
		_ = cmd.Wait()
		close(doneCh)
	}()

	// Wait until BOTH first and last inbound listeners are accepting TCP connections (eliminates startup race refused errors).
	checkPorts := []int{validPortList[0]}
	if lastP := validPortList[len(validPortList)-1]; lastP != validPortList[0] {
		checkPorts = append(checkPorts, lastP)
	}
	deadline := time.Now().Add(4000 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return nil, ctx.Err()
		case <-doneCh:
			return nil, fmt.Errorf("shared xray exited: %s", strings.TrimSpace(stderr.String()))
		default:
		}
		allReady := true
		for _, cp := range checkPorts {
			c, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", cp), 120*time.Millisecond)
			if derr != nil {
				allReady = false
				break
			}
			_ = c.Close()
		}
		if allReady {
			return &sharedXrayBatch{cmd: cmd, user: user, pass: pass, ports: ports, badItems: badItems, doneCh: doneCh}, nil
		}
		select {
		case <-ctx.Done():
			_ = cmd.Process.Kill()
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
	}
	_ = cmd.Process.Kill()
	return nil, errors.New("shared xray startup timeout")
}

func (b *sharedXrayBatch) Stop() {
	if b == nil || b.cmd == nil || b.cmd.Process == nil {
		return
	}
	_ = b.cmd.Process.Kill()
	if b.doneCh != nil {
		select {
		case <-b.doneCh:
		case <-time.After(1500 * time.Millisecond):
		}
	}
}

func (b *sharedXrayBatch) probeItem(ctx context.Context, idx int, mode probe.QuickPingMode, customURL, providerEP string, timeout time.Duration) (httpProbeOutcome, error) {
	port := b.ports[idx]
	auth := &proxy.Auth{User: b.user, Password: b.pass}
	dialer, err := proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", port), auth, proxy.Direct)
	if err != nil {
		return httpProbeOutcome{}, err
	}
	cd, hasCtx := dialer.(proxy.ContextDialer)
	dialFn := func(c context.Context, network, addr string) (net.Conn, error) {
		if hasCtx {
			return cd.DialContext(c, network, addr)
		}
		return dialer.Dial(network, addr)
	}
	return runHTTPProbeOverDialer(ctx, dialFn, mode, customURL, providerEP, timeout)
}

// runXrayGroupsShared probes unique Xray profiles using shared multi-inbound xray.exe chunks
// for single-outbound profiles, and dedicated hardened sidecar probes for full multi-outbound Xray JSON balancers
// (such as AUTO / LTE-AUTO configs), sharing the global semaphore and per-host pacing so active VPN TUNs are never flooded.
func runXrayGroupsShared(
	ctx context.Context,
	groups []*xrayRouteGroup,
	opts URLTestOptions,
	tunActive bool,
	sem *semaphore.Weighted,
	emit func(*xrayRouteGroup, probe.QuickResult),
) {
	mode := probe.NormalizeQuickPingMode(string(opts.QuickMode))
	vpnRunning := tunActive || opts.OwnVPNActive
	var batchGroups []*xrayRouteGroup
	var fullJSONGroups []*xrayRouteGroup
	for _, g := range groups {
		// Single-outbound Happ JSON configs (XHTTP / Hysteria2 without balancers/chains) share ONE fast xray.exe batch!
		// Only multi-outbound balancers / dialerProxy chains (AUTO / LTE-AUTO) require dedicated full-JSON sidecars.
		if strings.TrimSpace(g.rep.RawXrayJSON) != "" && !isSingleProxyXrayJSON(g.rep.RawXrayJSON) {
			fullJSONGroups = append(fullJSONGroups, g)
		} else {
			batchGroups = append(batchGroups, g)
		}
	}

	// Launch heavy multi-outbound JSON balancers (AUTO / LTE-AUTO) concurrently in the background
	// so lightweight single-outbound XHTTP nodes NEVER wait behind fwg.Wait()!
	var fwg sync.WaitGroup
	if len(fullJSONGroups) > 0 {
		maxConc := 3
		if vpnRunning {
			// Full-JSON balancers run internal burstObservatory pings to multiple sub-outbounds;
			// cap to 2 under active VPN TUN so we never flood the tunnel.
			maxConc = 2
		}
		if opts.Concurrency > 0 && opts.Concurrency < maxConc {
			maxConc = opts.Concurrency
		}
		jobs := make(chan *xrayRouteGroup, len(fullJSONGroups))
		for _, g := range fullJSONGroups {
			jobs <- g
		}
		close(jobs)
		for w := 0; w < maxConc && w < len(fullJSONGroups); w++ {
			fwg.Add(1)
			go func() {
				defer fwg.Done()
				for g := range jobs {
					if ctx.Err() != nil {
						emit(g, makeURLTestCancelledResult(g.rep, modeMethodLabel(mode, g.rep.Protocol, opts.ProviderEndpoint)))
						continue
					}
					if sem != nil {
						if err := sem.Acquire(ctx, 1); err != nil {
							emit(g, makeURLTestCancelledResult(g.rep, modeMethodLabel(mode, g.rep.Protocol, opts.ProviderEndpoint)))
							continue
						}
					}
					res := runXrayQuickPing(ctx, g.rep, opts, tunActive)
					if sem != nil {
						sem.Release(1)
					}
					emit(g, res)
				}
			}()
		}
	}
	defer fwg.Wait()

	groups = batchGroups
	if len(groups) == 0 {
		return
	}
	hostCounts := make(map[string]int, len(groups))
	heavyHosts := make(map[string]bool)
	for _, g := range groups {
		hk := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(g.rep.Address), g.rep.Port))
		hostCounts[hk]++
		if hostCounts[hk] >= 4 {
			heavyHosts[hk] = true
		}
	}
	paceDelay := 80 * time.Millisecond
	heavyDelay := 180 * time.Millisecond
	if opts.DisableHostPace {
		paceDelay = 0
		heavyDelay = 0
	}
	pacer := newHostPacer(paceDelay, heavyDelay, heavyHosts)

	for start := 0; start < len(groups); start += xrayBatchChunkSize {
		if ctx.Err() != nil {
			for i := start; i < len(groups); i++ {
				emit(groups[i], makeURLTestCancelledResult(groups[i].rep, modeMethodLabel(mode, groups[i].rep.Protocol, opts.ProviderEndpoint)))
			}
			return
		}
		end := start + xrayBatchChunkSize
		if end > len(groups) {
			end = len(groups)
		}
		chunk := groups[start:end]
		reps := make([]Profile, len(chunk))
		for i, g := range chunk {
			reps[i] = g.rep
		}

		batch, berr := startSharedXrayBatch(ctx, reps)
		if berr != nil {
			probe.LogDebug("[quick-xray-batch] shared batch start failed (%v); falling back to per-profile sidecar", berr)
			// Safe fallback: if a malformed URI prevented batch startup, probe items individually so valid ones still succeed.
			for _, g := range chunk {
				if ctx.Err() != nil {
					emit(g, makeURLTestCancelledResult(g.rep, modeMethodLabel(mode, g.rep.Protocol, opts.ProviderEndpoint)))
					continue
				}
				emit(g, runXrayQuickPing(ctx, g.rep, opts, tunActive))
			}
			continue
		}

		conc := opts.Concurrency
		maxConc := 8
		switch probe.NormalizePingLoadMode(string(opts.LoadMode)) {
		case probe.PingLoadBlocks:
			maxConc = 4
			if vpnRunning {
				maxConc = 3
			}
		case probe.PingLoadMedium:
			maxConc = 6
			if vpnRunning {
				maxConc = 4
			}
		case probe.PingLoadAllAtOnce:
			maxConc = 14
			if vpnRunning {
				maxConc = 8
			}
		default:
			if vpnRunning {
				maxConc = 4
			}
		}
		if conc <= 0 || conc > maxConc {
			conc = maxConc
		}
		jobs := make(chan int, len(chunk))
		for i := range chunk {
			jobs <- i
		}
		close(jobs)

		var cwg sync.WaitGroup
		for w := 0; w < conc && w < len(chunk); w++ {
			cwg.Add(1)
			go func() {
				defer cwg.Done()
				for idx := range jobs {
					g := chunk[idx]
					effMode, effCustom, effProv := opts.effectivePingForProfile(g.rep)
					label := modeMethodLabel(effMode, g.rep.Protocol, effProv)
					if ctx.Err() != nil {
						emit(g, makeURLTestCancelledResult(g.rep, label))
						continue
					}
					if badCode, isBad := batch.badItems[idx]; isBad {
						res := makeURLTestErrorResult(g.rep, label, badCode)
						res.TUNActive = vpnRunning
						res.QuickMode = string(effMode)
						res.EndpointKey = quickCacheEndpointKey(effMode, effCustom, effProv)
						emit(g, res)
						continue
					}
					if sem != nil {
						if err := sem.Acquire(ctx, 1); err != nil {
							emit(g, makeURLTestCancelledResult(g.rep, label))
							continue
						}
					}
					hk := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(g.rep.Address), g.rep.Port))
					var releaseHost func()
					if hostCounts[hk] > 1 && !opts.DisableHostPace {
						if rel, perr := pacer.acquire(ctx, hk); perr == nil {
							releaseHost = rel
						} else {
							if sem != nil {
								sem.Release(1)
							}
							emit(g, makeURLTestCancelledResult(g.rep, label))
							continue
						}
					}

					probeTimeout := opts.Timeout
					if vpnRunning && effMode != probe.QuickModeAvailability && probeTimeout < ActiveVPNURLTestTimeout {
						probeTimeout = ActiveVPNURLTestTimeout
					}
					out, err := batch.probeItem(ctx, idx, effMode, effCustom, effProv, probeTimeout)
					// Single clean retry on transient timeout with FULL timeout budget (never shrink below opts.Timeout!)
					if err != nil && ctx.Err() == nil && opts.Retries > 0 && effMode != probe.QuickModeAvailability && classifyURLTestError(err) == "timeout" {
						retryTimer := time.NewTimer(180 * time.Millisecond)
						select {
						case <-ctx.Done():
							retryTimer.Stop()
							if releaseHost != nil {
								releaseHost()
							}
							if sem != nil {
								sem.Release(1)
							}
							emit(g, makeURLTestCancelledResult(g.rep, label))
							continue
						case <-retryTimer.C:
						}
						if out2, err2 := batch.probeItem(ctx, idx, effMode, effCustom, effProv, probeTimeout); err2 == nil && out2.LatencyMs > 0 {
							out, err = out2, nil
						} else if err2 != nil {
							err = err2
						}
					}
					if releaseHost != nil {
						releaseHost()
					}
					if sem != nil {
						sem.Release(1)
					}

					epKey := quickCacheEndpointKey(effMode, effCustom, effProv)
					if err == nil && out.LatencyMs > 0 {
						st := probe.QuickStatusOK
						if effMode != probe.QuickModeAvailability && out.LatencyMs > probe.DegradedLatencyMs {
							st = probe.QuickStatusDegraded
						}
						res := probe.QuickResult{
							LocationID:       g.rep.ID,
							Name:             g.rep.Name,
							Protocol:         g.rep.Protocol,
							Target:           g.rep.Address,
							Method:           probe.LayerProtocol,
							MethodLabel:      label,
							EndpointLabel:    out.EndpointLabel,
							EndpointKey:      epKey,
							QuickMode:        string(effMode),
							AvailabilityOnly: effMode == probe.QuickModeAvailability,
							CloudflareColo:   out.CloudflareColo,
							ExitIP:           out.ExitIP,
							OutboundUsed:     "xray-batch",
							TUNActive:        vpnRunning,
							Slow:             effMode != probe.QuickModeAvailability && out.LatencyMs >= probe.SlowLatencyThresholdMs,
							LatencyMs:        out.LatencyMs,
							RawProbes:        []int{out.LatencyMs},
							Status:           st,
							HostKind:         probe.ClassifyHost(g.rep.Address),
							CacheSource:      probe.CacheSourceLive,
							Timestamp:        time.Now(),
						}
						res = applySpikePolicy(ctx, res, opts.PrevLatencies[g.rep.ID], opts, func(rctx context.Context) (int, bool) {
							rout, rerr := batch.probeItem(rctx, idx, effMode, effCustom, effProv, probeTimeout)
							if rerr == nil && rout.LatencyMs > 0 {
								return rout.LatencyMs, true
							}
							return -1, false
						})
						emit(g, res)
						continue
					}
					if ctx.Err() != nil {
						emit(g, makeURLTestCancelledResult(g.rep, label))
						continue
					}
					errCode := classifyURLTestError(err)
					probe.LogDebug("[quick-xray-batch] loc=%s mode=%s status=%s err=%v", g.rep.Name, effMode, errCode, err)
					// If shared-batch XHTTP timed out, verify once via an isolated clean xray.exe sidecar
					// (under the shared semaphore) before concluding timeout to eliminate shared-process xmux/HTTP2 stalls.
					if errCode == "timeout" && ctx.Err() == nil && effMode != probe.QuickModeAvailability {
						acquiredIso := true
						if sem != nil {
							if aerr := sem.Acquire(ctx, 1); aerr != nil {
								acquiredIso = false
							}
						}
						if acquiredIso {
							isoOpts := opts
							isoOpts.Retries = 0
							isoOpts.Timeout = probeTimeout
							isoRes := runXrayQuickPing(ctx, g.rep, isoOpts, tunActive)
							if sem != nil {
								sem.Release(1)
							}
							if isoRes.LatencyMs > 0 && (isoRes.Status == probe.QuickStatusOK || isoRes.Status == probe.QuickStatusDegraded) {
								emit(g, isoRes)
								continue
							}
						}
					}
					res := makeURLTestErrorResult(g.rep, label, errCode)
					if errCode == "timeout" {
						res.Status = probe.QuickStatusTimeout
					}
					res.TUNActive = vpnRunning
					res.QuickMode = string(effMode)
					res.EndpointKey = epKey
					res.AvailabilityOnly = effMode == probe.QuickModeAvailability
					// On ambiguous timeouts only (never masking hard protocol/config errors and respecting LockedIPs),
					// record physical-NIC TCP reachability strictly as diagnostic metadata (NEVER upgrade status to Degraded/working!).
					if !opts.LockedIPs[g.rep.ID] && errCode == "timeout" && ctx.Err() == nil && probe.ClassifyHost(g.rep.Address) == probe.HostKindWAN {
						if tcpOK, _ := probe.CheckDirectTCPReachable(ctx, g.rep.Address, g.rep.Port, extractProfileSNI(g.rep), 1200*time.Millisecond); tcpOK {
							res.TCPFallbackOK = true
						}
					}
					emit(g, res)
				}
			}()
		}
		cwg.Wait()
		batch.Stop()
	}
}
