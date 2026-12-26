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
	CloudflareColo string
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

// buildModeEndpoints returns the exact endpoint chain for the selected QuickPingMode.
func buildModeEndpoints(mode probe.QuickPingMode, customURL, providerEP string) []probeEndpoint {
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	cleanCustom, _ := probe.ValidateProbeURL(customURL, true, allowLB)
	cleanProv, _ := probe.ValidateProbeURL(providerEP, false, allowLB)
	switch mode {
	case probe.QuickModeCloudflareTrace:
		return []probeEndpoint{
			{label: "cf-trace", url: DefaultCloudflareTraceURL},
			{label: "trace", url: DefaultURLTestTrace},
		}
	case probe.QuickModeGstatic204:
		return []probeEndpoint{
			{label: "gstatic", url: DefaultURLTestFallback},
			{label: "cloudflare", url: DefaultURLTestPrimary},
		}
	case probe.QuickModeDualReal:
		return []probeEndpoint{
			{label: "cloudflare", url: DefaultURLTestPrimary},
			{label: "gstatic", url: DefaultURLTestFallback},
		}
	case probe.QuickModeCustomCF:
		out := make([]probeEndpoint, 0, 3)
		if cleanCustom != "" {
			out = append(out, probeEndpoint{label: "custom-cf", url: cleanCustom})
		}
		if cleanProv != "" {
			out = append(out, probeEndpoint{label: "provider", url: cleanProv})
		}
		out = append(out, probeEndpoint{label: "cloudflare", url: DefaultURLTestPrimary})
		return out
	case probe.QuickModeAvailability:
		if cleanProv != "" {
			return []probeEndpoint{
				{label: "provider", url: cleanProv},
				{label: "cloudflare", url: DefaultURLTestPrimary},
			}
		}
		return []probeEndpoint{
			{label: "cloudflare", url: DefaultURLTestPrimary},
			{label: "gstatic", url: DefaultURLTestFallback},
		}
	default: // QuickModeCloudflare204
		return buildEndpointChain(cleanProv)
	}
}

func endpointStatusExpectation(mode probe.QuickPingMode, ep probeEndpoint) probeStatusExpectation {
	switch mode {
	case probe.QuickModeCloudflareTrace:
		return expectTrace200
	case probe.QuickModeCloudflare204, probe.QuickModeGstatic204, probe.QuickModeDualReal:
		if ep.label == "cloudflare" || ep.label == "gstatic" {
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

// parseCloudflareTraceColo extracts `colo=XXX` from Cloudflare `/cdn-cgi/trace` plain text output.
func parseCloudflareTraceColo(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "colo=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "colo="))
		}
	}
	return ""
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
// SSRF/private/rebinding targets, and unexpected HTTP status codes (e.g. captive portal 200 on 204 URLs).
func runSingleHTTPProbe(ctx context.Context, dialFn httpDialFunc, targetURL string, timeout time.Duration, expect probeStatusExpectation) (int, string, error) {
	allowLB := probe.IsLoopbackProbeURLAllowedForTest()
	if _, verr := probe.ValidateProbeURL(targetURL, false, allowLB); verr != nil {
		return -1, "", verr
	}
	parsedTarget, perr := url.Parse(targetURL)
	if perr != nil {
		return -1, "", perr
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
		// Untrusted custom/provider hostnames: resolve and pin an approved public IP per connection
		// so a malicious domain cannot DNS-rebind to RFC1918 / loopback / 169.254.169.254 behind the exit VPS.
		ips, lerr := net.DefaultResolver.LookupIP(c, "ip", host)
		if lerr != nil || len(ips) == 0 {
			return nil, errors.New("ssrf_dns_lookup_failed")
		}
		var pinned net.IP
		for _, ip := range ips {
			if probe.IsPrivateOrRestrictedIP(ip) && !(allowLB && ip.IsLoopback()) {
				return nil, errors.New("ssrf_dns_rebinding_blocked")
			}
			if pinned == nil {
				pinned = ip
			}
		}
		if pinned == nil {
			return nil, errors.New("ssrf_dns_no_public_ip")
		}
		return dialFn(c, network, net.JoinHostPort(pinned.String(), port))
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
		return -1, "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/131.0.0.0 Safari/537.36")

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return -1, "", err
	}
	bodyBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	_ = resp.Body.Close()

	colo := ""
	switch expect {
	case expectStrict204:
		if resp.StatusCode != http.StatusNoContent {
			return -1, "", fmt.Errorf("expected HTTP 204, got %d", resp.StatusCode)
		}
	case expectTrace200:
		if resp.StatusCode != http.StatusOK {
			return -1, "", fmt.Errorf("expected trace HTTP 200, got %d", resp.StatusCode)
		}
		colo = parseCloudflareTraceColo(string(bodyBytes))
		if colo == "" {
			return -1, "", errors.New("invalid cloudflare trace payload")
		}
	default: // expect200Or204
		if resp.StatusCode != http.StatusNoContent && resp.StatusCode != http.StatusOK {
			return -1, "", fmt.Errorf("unexpected HTTP %d", resp.StatusCode)
		}
		if resp.StatusCode == http.StatusOK {
			colo = parseCloudflareTraceColo(string(bodyBytes))
		}
	}

	ms := int(time.Since(start).Milliseconds())
	if ms < 1 {
		ms = 1
	}
	return ms, colo, nil
}

func deadlineOr(ctx context.Context, fallback time.Time) time.Time {
	if d, ok := ctx.Deadline(); ok {
		return d
	}
	return fallback
}

// runHTTPProbeOverDialer runs mode-specific HTTP verification over any proxy dialer (sing-box outbound OR Xray SOCKS5).
func runHTTPProbeOverDialer(
	ctx context.Context,
	dialFn httpDialFunc,
	mode probe.QuickPingMode,
	customURL, providerEP string,
	timeout time.Duration,
) (httpProbeOutcome, error) {
	if mode == probe.QuickModeAvailability {
		if timeout <= 0 {
			timeout = AvailabilityFastTimeout
		}
		// Share ONE bounded per-profile deadline across fallback endpoints so availability checks stay fast.
		availCtx, availCancel := context.WithTimeout(ctx, timeout)
		defer availCancel()
		eps := buildModeEndpoints(mode, customURL, providerEP)
		var lastErr error
		for i, ep := range eps {
			if availCtx.Err() != nil {
				break
			}
			rem := time.Until(deadlineOr(availCtx, time.Now().Add(timeout)))
			if rem < 250*time.Millisecond {
				break
			}
			// Give first endpoint up to 65% of the shared budget so endpoint #2 still gets a fair shot if #1 stalls.
			stepTimeout := rem
			if i == 0 && len(eps) > 1 {
				stepTimeout = (rem * 65) / 100
				if stepTimeout < 600*time.Millisecond {
					stepTimeout = rem
				}
			}
			ms, _, err := runSingleHTTPProbe(availCtx, dialFn, ep.url, stepTimeout, endpointStatusExpectation(mode, ep))
			if err == nil {
				return httpProbeOutcome{LatencyMs: ms, EndpointLabel: ep.label}, nil
			}
			lastErr = err
			code := classifyURLTestError(err)
			if isHardProtocolError(code) {
				break
			}
		}
		if lastErr == nil {
			if availCtx.Err() != nil {
				lastErr = availCtx.Err()
			} else {
				lastErr = context.DeadlineExceeded
			}
		}
		return httpProbeOutcome{}, lastErr
	}

	if mode == probe.QuickModeDualReal {
		ms1, _, err1 := runSingleHTTPProbe(ctx, dialFn, DefaultURLTestPrimary, timeout, expectStrict204)
		if err1 != nil {
			return httpProbeOutcome{}, fmt.Errorf("cloudflare: %w", err1)
		}
		ms2, _, err2 := runSingleHTTPProbe(ctx, dialFn, DefaultURLTestFallback, timeout, expectStrict204)
		if err2 != nil {
			return httpProbeOutcome{}, fmt.Errorf("gstatic: %w", err2)
		}
		avg := (ms1 + ms2) / 2
		if avg < 1 {
			avg = 1
		}
		return httpProbeOutcome{LatencyMs: avg, EndpointLabel: "cf+google"}, nil
	}

	eps := buildModeEndpoints(mode, customURL, providerEP)
	var lastErr error
	for _, ep := range eps {
		if ctx.Err() != nil {
			return httpProbeOutcome{}, ctx.Err()
		}
		ms, colo, err := runSingleHTTPProbe(ctx, dialFn, ep.url, timeout, endpointStatusExpectation(mode, ep))
		if err == nil {
			return httpProbeOutcome{
				LatencyMs:      ms,
				EndpointLabel:  ep.label,
				CloudflareColo: colo,
			}, nil
		}
		lastErr = err
		code := classifyURLTestError(err)
		if code == "refused" || code == "tls_handshake_fail" || code == "unsupported_transport" {
			break
		}
	}
	if lastErr == nil {
		lastErr = errors.New("probe timeout")
	}
	return httpProbeOutcome{}, lastErr
}

// sharedXrayBatch launches ONE headless xray.exe process for up to xrayBatchChunkSize unique XHTTP profiles,
// eliminating per-profile OS process spawn storms (5-10x faster, ~10x less RAM, fewer AV heuristics).
type sharedXrayBatch struct {
	cmd    *exec.Cmd
	user   string
	pass   string
	ports  map[int]int // item index -> local loopback SOCKS5 port
	doneCh chan struct{}
}

func startSharedXrayBatch(profiles []Profile) (*sharedXrayBatch, error) {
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

	for i, p := range profiles {
		port, err := allocateLocalPort()
		if err != nil {
			return nil, err
		}
		singleRaw, err := BuildXrayConfigJSONWithAuth(p, port, user, pass)
		if err != nil {
			return nil, fmt.Errorf("profile %d: %w", i, err)
		}
		var doc map[string]any
		if err := json.Unmarshal(singleRaw, &doc); err != nil {
			return nil, err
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
			if tag == "proxy" {
				proxyOb = m
			} else if tag == "frag" {
				fragOb = m
			}
		}
		if proxyOb == nil {
			return nil, fmt.Errorf("profile %d missing proxy outbound", i)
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
	}
	outbounds = append(outbounds, map[string]any{"tag": "direct", "protocol": "freedom"})

	batchDoc := map[string]any{
		"log":       map[string]any{"loglevel": "error"},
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

	firstPort := ports[0]
	deadline := time.Now().Add(3500 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case <-doneCh:
			return nil, fmt.Errorf("shared xray exited: %s", strings.TrimSpace(stderr.String()))
		default:
		}
		if c, derr := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", firstPort), 120*time.Millisecond); derr == nil {
			_ = c.Close()
			return &sharedXrayBatch{cmd: cmd, user: user, pass: pass, ports: ports, doneCh: doneCh}, nil
		}
		time.Sleep(40 * time.Millisecond)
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
// (preserving strict top-down worker order and falling back to single-profile execution if any chunk fails to boot).
func runXrayGroupsShared(
	ctx context.Context,
	groups []*xrayRouteGroup,
	opts URLTestOptions,
	tunActive bool,
	emit func(*xrayRouteGroup, probe.QuickResult),
) {
	mode := probe.NormalizeQuickPingMode(string(opts.QuickMode))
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

		batch, berr := startSharedXrayBatch(reps)
		if berr != nil {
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
		if conc <= 0 || conc > 10 {
			conc = 10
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
					label := modeMethodLabel(mode, g.rep.Protocol, opts.ProviderEndpoint)
					if ctx.Err() != nil {
						emit(g, makeURLTestCancelledResult(g.rep, label))
						continue
					}
					var out httpProbeOutcome
					var err error
					maxAttempts := 1
					if mode != probe.QuickModeAvailability && opts.Retries > 0 {
						maxAttempts = opts.Retries + 1
						if maxAttempts > 2 {
							maxAttempts = 2
						}
					}
					for attempt := 0; attempt < maxAttempts; attempt++ {
						if ctx.Err() != nil {
							break
						}
						out, err = batch.probeItem(ctx, idx, mode, opts.CustomPingURL, opts.ProviderEndpoint, opts.Timeout)
						if err == nil && out.LatencyMs > 0 {
							break
						}
						code := classifyURLTestError(err)
						if code == "refused" || code == "tls_handshake_fail" || code == "unsupported_transport" {
							break
						}
					}
					epKey := quickCacheEndpointKey(mode, opts.CustomPingURL, opts.ProviderEndpoint)
					if err == nil && out.LatencyMs > 0 {
						st := probe.QuickStatusOK
						if mode != probe.QuickModeAvailability && out.LatencyMs >= probe.SlowLatencyThresholdMs {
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
							QuickMode:        string(mode),
							AvailabilityOnly: mode == probe.QuickModeAvailability,
							CloudflareColo:   out.CloudflareColo,
							OutboundUsed:     "xray-batch",
							TUNActive:        tunActive,
							Slow:             mode != probe.QuickModeAvailability && out.LatencyMs >= probe.SlowLatencyThresholdMs,
							LatencyMs:        out.LatencyMs,
							RawProbes:        []int{out.LatencyMs},
							Status:           st,
							HostKind:         probe.ClassifyHost(g.rep.Address),
							CacheSource:      probe.CacheSourceLive,
							Timestamp:        time.Now(),
						}
						res = applySpikePolicy(ctx, res, opts.PrevLatencies[g.rep.ID], opts, func(rctx context.Context) (int, bool) {
							rout, rerr := batch.probeItem(rctx, idx, mode, opts.CustomPingURL, opts.ProviderEndpoint, opts.Timeout)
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
					res := makeURLTestErrorResult(g.rep, label, errCode)
					res.TUNActive = tunActive || opts.OwnVPNActive
					res.QuickMode = string(mode)
					res.EndpointKey = epKey
					res.AvailabilityOnly = mode == probe.QuickModeAvailability
					// On ambiguous timeouts only (never masking hard protocol/config errors and respecting LockedIPs),
					// verify physical-NIC TCP/TLS reachability so reachable servers show as "TCP OK · ping n/a".
					if !opts.LockedIPs[g.rep.ID] && errCode == "timeout" && ctx.Err() == nil && probe.ClassifyHost(g.rep.Address) == probe.HostKindWAN {
						if tcpOK, _ := probe.CheckDirectTCPReachable(ctx, g.rep.Address, g.rep.Port, extractProfileSNI(g.rep), 1200*time.Millisecond); tcpOK {
							res.TCPFallbackOK = true
							res.Status = probe.QuickStatusDegraded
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
