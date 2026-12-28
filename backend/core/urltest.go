package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	box "github.com/sagernet/sing-box"
	"github.com/sagernet/sing-box/option"
	sjson "github.com/sagernet/sing/common/json"
	M "github.com/sagernet/sing/common/metadata"
	"golang.org/x/net/proxy"
	"golang.org/x/sync/semaphore"

	"valtis-next/backend/probe"
	"valtis-next/backend/protocols/registry"
	"valtis-next/backend/tunnel"
)

const (
	DefaultURLTestPrimary       = "http://cp.cloudflare.com/generate_204"
	DefaultURLTestFallback      = "http://www.gstatic.com/generate_204"
	DefaultURLTestHTTPSFallback = "https://www.gstatic.com/generate_204"
	DefaultURLTestTrace         = "http://1.1.1.1/cdn-cgi/trace"
	DefaultURLTestIpify         = "http://api.ipify.org"
	DefaultURLTestTimeout       = 4500 * time.Millisecond
	ActiveVPNURLTestTimeout     = 6500 * time.Millisecond
	DefaultURLTestConcurrency   = 12
	ActiveVPNMaxConcurrency     = 6
	MaxURLTestConcurrency       = 16
	DefaultURLTestProbes        = 1 // Matches Happ/v2rayN/Karing 1-probe speed (avoids 2nd-request timeout inflation)
	DefaultURLTestRetries       = 1 // Initial attempt + 1 clean retry on transient timeout
)

type probeEndpoint struct {
	label string
	url   string
}

var defaultURLTestEndpoints = []probeEndpoint{
	{label: "cloudflare", url: DefaultURLTestPrimary},
	{label: "gstatic", url: DefaultURLTestFallback},
	{label: "trace", url: DefaultURLTestTrace},
	{label: "ipify", url: DefaultURLTestIpify},
}

// URLTestOptions configures real per-protocol Quick Ping & Availability batches.
type URLTestOptions struct {
	Concurrency      int
	Timeout          time.Duration
	Probes           int                  // Default 3 (median of up to 3 probes + jitter); 1 in availability_only
	Retries          int                  // Default 2 (3 attempts total before timeout); 0 in availability_only
	NoRetries        bool                 // Explicitly disable retries when true (distinguishes intentional 0 from unset default)
	ProviderEndpoint string               // Provider remote config ping_endpoint override (highest priority)
	CustomPingURL    string               // Optional user Cloudflare Worker / custom 204 URL
	QuickMode        probe.QuickPingMode  // clash_unified (default #2) | smart_universal | happ_proxy | cloudflare_204 | ...
	PingOrder        probe.PingOrder      // top_down (default) | bottom_up | fastest_first | interleaved
	LoadMode         probe.PingLoadMode   // default (balanced) | blocks (sequential lag-free chunks) | medium | all_at_once
	Seed             int64                // Deterministic seed for native VALTIS handshakes
	Registry         *registry.Registry   // Optional custom provider protocol registry
	Cache            *probe.QuickTTLCache // Optional 15s live TTL cache
	Force            bool                 // Bypass cache when true (manual Test all / Force refresh)
	DisableHostPace  bool                           // Disable inter-probe same-host pacing in unit tests if needed
	OwnVPNActive     bool                           // True when VALTIS itself is currently connected
	LockedIPs        map[string]bool                // Profile IDs under owner hide-server-ip lock
	SubPingModes     map[string]probe.QuickPingMode // Optional per-subscription ping mode overrides (subscriptionID -> mode)
	SubPingEndpoints map[string]string              // Optional per-subscription owner/user custom ping URLs (subscriptionID -> URL)
	SubPingLocked    map[string]bool                // Subscriptions with owner LockPing (suppresses conflicting global CustomPingURL!)
	PrevLatencies    map[string]int                 // Previous positive latency per profile ID for ping spike detection
	SpikeSettings    probe.Settings                 // Spike detection & auto-recheck settings (defaults applied if zero)
}

func profileCacheEndpointKey(mode probe.QuickPingMode, customURL, providerEP string, ownVPN, externalTUN, ipLocked bool) string {
	return fmt.Sprintf("%s|own=%v|ext=%v|lock=%v", quickCacheEndpointKey(mode, customURL, providerEP), ownVPN, externalTUN, ipLocked)
}

func (o URLTestOptions) effectivePingForProfile(p Profile) (mode probe.QuickPingMode, customURL, providerEP string) {
	mode = probe.NormalizeQuickPingMode(string(o.QuickMode))
	customURL = strings.TrimSpace(o.CustomPingURL)
	providerEP = strings.TrimSpace(o.ProviderEndpoint)
	if p.SubID != "" {
		if sm, ok := o.SubPingModes[p.SubID]; ok && sm != "" {
			mode = probe.NormalizeQuickPingMode(string(sm))
		}
		if o.SubPingLocked[p.SubID] {
			// Owner LockPing isolates BOTH global CustomPingURL and global ProviderEndpoint so neither can leak into a locked sub!
			customURL = ""
			providerEP = ""
		}
		if se, ok := o.SubPingEndpoints[p.SubID]; ok && strings.TrimSpace(se) != "" {
			cleanSE := strings.TrimSpace(se)
			providerEP = cleanSE
			if !o.SubPingLocked[p.SubID] {
				customURL = cleanSE
			}
		}
	}
	return mode, customURL, providerEP
}

// applySpikePolicy evaluates whether res is a latency spike relative to prevMs or intra-probe jitter,
// and optionally executes 1 fast confirmation recheck over recheckFn when SpikeAction == recheck.
func applySpikePolicy(
	ctx context.Context,
	res probe.QuickResult,
	prevMs int,
	opts URLTestOptions,
	recheckFn func(rctx context.Context) (int, bool),
) probe.QuickResult {
	if res.AvailabilityOnly || res.LatencyMs <= 0 || (res.Status != probe.QuickStatusOK && res.Status != probe.QuickStatusDegraded) {
		return res
	}
	cfg := opts.SpikeSettings
	if cfg.SpikeAction == "" {
		cfg = probe.DefaultSettings()
	}
	cfg.Normalize()
	if cfg.SpikeAction == probe.SpikeActionOff {
		return res
	}
	det := probe.DetectPingSpike(prevMs, res.LatencyMs, res.RawProbes, res.JitterMs, cfg)
	if !det.Detected {
		return res
	}
	res.SpikeDetected = true
	res.SpikePrevMs = det.BaselineMs
	res.SpikePeakMs = det.PeakMs
	res.SpikeDeltaMs = det.DeltaMs
	res.SpikeReason = det.Reason

	if cfg.SpikeAction == probe.SpikeActionRecheck && recheckFn != nil && ctx.Err() == nil {
		recheckTimeout := opts.Timeout
		if recheckTimeout <= 0 || recheckTimeout > 3500*time.Millisecond {
			recheckTimeout = 3500 * time.Millisecond
		}
		// Run up to 2 fast confirmation probes (taking the lower healthy latency) so a single noisy recheck
		// cannot misclassify a spike or inject a worse outlier.
		var recheckSamples []int
		for attempt := 0; attempt < 2 && ctx.Err() == nil; attempt++ {
			if attempt > 0 {
				t := time.NewTimer(120 * time.Millisecond)
				select {
				case <-t.C:
				case <-ctx.Done():
					t.Stop()
					return res
				}
			}
			rctx, cancel := context.WithTimeout(ctx, recheckTimeout)
			ms, ok := recheckFn(rctx)
			cancel()
			if ctx.Err() != nil {
				return res
			}
			if ok && ms > 0 {
				recheckSamples = append(recheckSamples, ms)
				// If first confirmation probe already dropped clearly back to baseline, skip 2nd probe for speed.
				if det.BaselineMs > 0 && ms < res.LatencyMs && (ms-det.BaselineMs) < cfg.SpikeDeltaMs {
					break
				}
			}
		}
		recheckMs := -1
		ok := len(recheckSamples) > 0
		if ok {
			recheckMs = recheckSamples[0]
			for _, s := range recheckSamples[1:] {
				if s < recheckMs {
					recheckMs = s
				}
			}
		}
		out := probe.EvaluateSpikeRecheck(det, res.LatencyMs, recheckMs, ok, cfg)
		res.SpikeRechecked = true
		res.SpikeRecovered = out.Recovered
		res.SpikePeakMs = out.PeakMs
		res.SpikeDeltaMs = out.DeltaMs
		res.SpikeReason = out.Reason
		if out.FinalMs > 0 {
			res.LatencyMs = out.FinalMs
			res.Slow = res.LatencyMs >= probe.SlowLatencyThresholdMs
			if res.LatencyMs > probe.DegradedLatencyMs {
				res.Status = probe.QuickStatusDegraded
			} else {
				res.Status = probe.QuickStatusOK
			}
			if ok && len(recheckSamples) > 0 {
				res.RawProbes = append(append([]int(nil), res.RawProbes...), recheckSamples...)
				res.JitterMs = probe.StdevInt(res.RawProbes)
			}
		}
	}
	return res
}

type xrayRouteGroup struct {
	rep      Profile
	siblings []Profile
}

func modeMethodLabel(mode probe.QuickPingMode, proto, providerEP string) string {
	short := shortProtocolLabel(proto)
	switch probe.NormalizeQuickPingMode(string(mode)) {
	case probe.QuickModeSmartUniversal:
		if strings.TrimSpace(providerEP) != "" {
			return "Умный (Владелец) · " + short
		}
		return "VALTIS Smart · " + short
	case probe.QuickModeClashUnified:
		return "Clash Unified · " + short
	case probe.QuickModeHappProxy:
		return "Happ Proxy · " + short
	case probe.QuickModeAvailability:
		return "Доступность · " + short
	case probe.QuickModeCloudflareTrace:
		return "CF Trace · " + short
	case probe.QuickModeGstatic204:
		return "Google 204 · " + short
	case probe.QuickModeDualReal:
		return "CF+Google · " + short
	case probe.QuickModeCustomCF:
		return "Свой URL · " + short
	case probe.QuickModeProtoHandshake:
		return "Handshake · " + short
	case probe.QuickModeTCPOnly:
		return "TCP порт · " + short
	default:
		if strings.TrimSpace(providerEP) != "" {
			return "Owner URLTest · " + short
		}
		return "CF 204 · " + short
	}
}

// orderProfilesForPing orders profiles strictly according to the user's chosen PingOrder.
// Default PingOrderFastPriority checks fast single-outbound nodes first (known fast -> unchecked),
// then heavy multi-outbound JSON balancers, then previously slow/dead nodes, completing 100% of the list.
func orderProfilesForPing(profiles []Profile, order probe.PingOrder) []Profile {
	n := len(profiles)
	if n <= 1 {
		return append([]Profile(nil), profiles...)
	}
	switch probe.NormalizePingOrder(string(order)) {
	case probe.PingOrderFastPriority:
		var fastKnown []Profile
		var fastUnchecked []Profile
		var heavyBalancers []Profile
		var prevFailed []Profile
		for _, p := range profiles {
			isHeavy := strings.TrimSpace(p.RawXrayJSON) != "" && !isSingleProxyXrayJSON(p.RawXrayJSON)
			if p.LatencyMs < 0 {
				prevFailed = append(prevFailed, p)
			} else if isHeavy {
				heavyBalancers = append(heavyBalancers, p)
			} else if p.LatencyMs > 0 {
				fastKnown = append(fastKnown, p)
			} else {
				fastUnchecked = append(fastUnchecked, p)
			}
		}
		for i := 1; i < len(fastKnown); i++ {
			cur := fastKnown[i]
			j := i - 1
			for j >= 0 && fastKnown[j].LatencyMs > cur.LatencyMs {
				fastKnown[j+1] = fastKnown[j]
				j--
			}
			fastKnown[j+1] = cur
		}
		out := make([]Profile, 0, n)
		out = append(out, fastKnown...)
		out = append(out, fastUnchecked...)
		out = append(out, heavyBalancers...)
		out = append(out, prevFailed...)
		return out
	case probe.PingOrderBottomUp:
		out := make([]Profile, n)
		for i := range profiles {
			out[i] = profiles[n-1-i]
		}
		return out
	case probe.PingOrderFastestFirst:
		out := append([]Profile(nil), profiles...)
		rank := func(ms int) int {
			if ms > 0 {
				return ms
			}
			if ms == 0 {
				return 1_000_000 // unchecked
			}
			return 2_000_000 // dead
		}
		for i := 1; i < len(out); i++ {
			cur := out[i]
			r := rank(cur.LatencyMs)
			j := i - 1
			for j >= 0 && rank(out[j].LatencyMs) > r {
				out[j+1] = out[j]
				j--
			}
			out[j+1] = cur
		}
		return out
	case probe.PingOrderInterleaved:
		return interleaveByHost(profiles)
	default: // PingOrderTopDown
		return append([]Profile(nil), profiles...)
	}
}

func isNativeValtisProtocol(proto string, reg *registry.Registry) bool {
	p := strings.ToLower(strings.TrimSpace(proto))
	switch p {
	case "valtis-aegis", "aegis":
		return true
	}
	if reg != nil {
		for _, cs := range reg.List() {
			if strings.EqualFold(cs.Name, p) {
				b := strings.ToLower(strings.TrimSpace(cs.Base))
				if b == "valtis-aegis" || b == "aegis" {
					return true
				}
			}
		}
	}
	return false
}

func shortProtocolLabel(proto string) string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "valtis-aegis", "aegis":
		return "Aegis"
	case "anytls":
		return "AnyTLS"
	case "vless":
		return "VLESS"
	case "vmess":
		return "VMess"
	case "trojan":
		return "Trojan"
	case "shadowsocks", "ss":
		return "SS"
	case "hysteria2", "hy2":
		return "HY2"
	case "tuic":
		return "TUIC"
	case "wireguard":
		return "WG"
	case "amneziawg":
		return "AWG"
	case "socks", "socks5":
		return "SOCKS5"
	case "http", "https":
		return "HTTP"
	default:
		if strings.TrimSpace(proto) == "" {
			return "PROXY"
		}
		return strings.ToUpper(strings.TrimSpace(proto))
	}
}

func nativeMethodLabel(proto string) string {
	switch strings.ToLower(strings.TrimSpace(proto)) {
	case "valtis-aegis", "aegis":
		return "VALTIS-Aegis adaptive"
	case "anytls":
		return "AnyTLS"
	default:
		return shortProtocolLabel(proto) + " handshake"
	}
}

func urlTestMethodLabel(proto, providerEndpoint string) string {
	short := shortProtocolLabel(proto)
	if strings.TrimSpace(providerEndpoint) != "" {
		return "Provider URLTest via " + short
	}
	return "URLTest via " + short
}

// shouldUseRealURLTest returns true for native VALTIS protocols (always real handshake, never bare TCP)
// and for all real WAN VPN profiles that have a sing-box outbound.
// Non-native loopback direct unit-test targets fall back cleanly to TCP quick ping.
func shouldUseRealURLTest(p Profile) bool {
	if isNativeValtisProtocol(p.Protocol, nil) {
		return true
	}
	if p.Outbound == nil {
		return false
	}
	typ, _ := p.Outbound["type"].(string)
	if typ == "" || typ == "direct" || typ == "block" {
		return false
	}
	return probe.ClassifyHost(p.Address) != probe.HostKindLoopback
}

// RunRealProxyURLTestBatch tests every real VPN profile end-to-end through its actual sing-box outbound
// or native VALTIS handshake using bounded concurrency (<=8), 3s timeout, 2x retries, and fallback endpoints.
func RunRealProxyURLTestBatch(
	ctx context.Context,
	profiles []Profile,
	concurrency int,
	timeout time.Duration,
	onResult func(probe.QuickResult),
) {
	RunRealProxyURLTestBatchWithOpts(ctx, profiles, URLTestOptions{
		Concurrency: concurrency,
		Timeout:     timeout,
		Probes:      DefaultURLTestProbes,
		Retries:     DefaultURLTestRetries,
		Force:       true,
	}, onResult)
}

// interleaveByHost reorders profiles round-robin by host:port so distinct servers finish first
// (<500ms first results) and multi-profile shared bridges (e.g. 54 profiles on one RU bridge IP)
// are never hammered simultaneously.
func interleaveByHost(profiles []Profile) []Profile {
	if len(profiles) <= 2 {
		return profiles
	}
	order := make([]string, 0, len(profiles))
	buckets := make(map[string][]Profile)
	for _, p := range profiles {
		key := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(p.Address), p.Port))
		if _, ok := buckets[key]; !ok {
			order = append(order, key)
		}
		buckets[key] = append(buckets[key], p)
	}
	out := make([]Profile, 0, len(profiles))
	for len(out) < len(profiles) {
		progressed := false
		for _, k := range order {
			b := buckets[k]
			if len(b) == 0 {
				continue
			}
			out = append(out, b[0])
			buckets[k] = b[1:]
			progressed = true
		}
		if !progressed {
			break
		}
	}
	return out
}

type hostPacer struct {
	mu           sync.Mutex
	locks        map[string]chan struct{}
	lastDone     map[string]time.Time
	minInterval  time.Duration
	heavyDelay   time.Duration
	heavyHosts   map[string]bool
	deadFailCnt  map[string]int
	deadHosts    map[string]bool
}

func newHostPacer(minInterval, heavyDelay time.Duration, heavyHosts map[string]bool) *hostPacer {
	return &hostPacer{
		locks:       make(map[string]chan struct{}),
		lastDone:    make(map[string]time.Time),
		minInterval: minInterval,
		heavyDelay:  heavyDelay,
		heavyHosts:  heavyHosts,
		deadFailCnt: make(map[string]int),
		deadHosts:   make(map[string]bool),
	}
}

func (hp *hostPacer) isDeadHost(key string) bool {
	// Never short-circuit sibling routes on shared RU->EU bridge IPs: 2 dead exit UUIDs/SNIs
	// on a multi-tenant bridge MUST NOT falsely fail the remaining healthy locations on that IP!
	return false
}

func (hp *hostPacer) recordOutcome(key string, res probe.QuickResult) {
	// Intentionally kept as pacing hook only (no shared-IP circuit breaker false timeouts).
}

func (hp *hostPacer) acquire(ctx context.Context, key string) (func(), error) {
	hp.mu.Lock()
	ch, ok := hp.locks[key]
	if !ok {
		// Allow 2 concurrent probes per shared bridge IP (2-3x faster on multi-location RU->EU bridges
		// while staying safely below bridge connection/sec rate limits).
		ch = make(chan struct{}, 2)
		hp.locks[key] = ch
	}
	delay := hp.minInterval
	if hp.heavyHosts[key] && hp.heavyDelay > delay {
		delay = hp.heavyDelay
	}
	hp.mu.Unlock()

	select {
	case ch <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	if delay > 0 && !hp.isDeadHost(key) {
		hp.mu.Lock()
		last := hp.lastDone[key]
		hp.mu.Unlock()
		if !last.IsZero() {
			if wait := delay - time.Since(last); wait > 0 {
				tm := time.NewTimer(wait)
				select {
				case <-tm.C:
				case <-ctx.Done():
					tm.Stop()
					<-ch
					return nil, ctx.Err()
				}
			}
		}
	}

	return func() {
		hp.mu.Lock()
		hp.lastDone[key] = time.Now()
		hp.mu.Unlock()
		<-ch
	}, nil
}

// canonicalRouteKey hashes the exact canonical outbound configuration (preserving case-sensitive
// UUIDs, paths, service names, headers, ALPN, TLS/Reality settings, and RawXrayJSON) so ONLY
// truly equivalent network routes share a probe result.
func canonicalRouteKey(p Profile) string {
	if p.Outbound == nil && strings.TrimSpace(p.RawXrayJSON) == "" {
		return "id:" + p.ID
	}
	payload := struct {
		Protocol    string         `json:"protocol"`
		Address     string         `json:"address"`
		Port        int            `json:"port"`
		Outbound    map[string]any `json:"outbound,omitempty"`
		RawXrayJSON string         `json:"rawXrayJson,omitempty"`
	}{
		Protocol:    strings.ToLower(strings.TrimSpace(p.Protocol)),
		Address:     strings.TrimSpace(p.Address),
		Port:        p.Port,
		Outbound:    p.Outbound,
		RawXrayJSON: strings.TrimSpace(p.RawXrayJSON),
	}
	raw, err := json.Marshal(payload)
	if err != nil || len(raw) == 0 {
		return "id:" + p.ID
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// xrayCanonicalKey hashes the exact effective Xray-core JSON config so ONLY byte-for-byte identical
// Xray profiles (same auth, uTLS fingerprint, SNI, ALPN, transport, headers, extra/xmux) share a probe.
func xrayCanonicalKey(p Profile) string {
	raw, err := BuildXrayConfigJSONWithAuth(p, 10808, "", "")
	if err != nil || len(raw) == 0 {
		return "id:" + p.ID
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// RunRealProxyURLTestBatchWithOpts runs per-protocol Quick Ping across all given profiles with:
//   - Bounded global concurrency (<= 8) + per-host pacing (max 1 active probe per host:port)
//   - Round-robin interleaving across hosts so distinct servers stream results in < 500ms
//   - 3s timeout + 2x retry (3 attempts) + 4-endpoint fallback chain (provider -> cloudflare -> gstatic -> trace -> ipify)
//   - Explicit DNS (local + 1.1.1.1 + 8.8.8.8) & explicit outbound tag verification (never direct)
//   - Active external TUN detection (e.g. happ-xray) & full logging to %TEMP%/valtis-probe.log
func RunRealProxyURLTestBatchWithOpts(
	ctx context.Context,
	profiles []Profile,
	opts URLTestOptions,
	onResult func(probe.QuickResult),
) {
	if len(profiles) == 0 || onResult == nil {
		return
	}
	var cbMu sync.Mutex
	rawOnResult := onResult
	onResult = func(res probe.QuickResult) {
		if opts.LockedIPs[res.LocationID] {
			res.Target = ""
			res.ExitIP = ""
			res.CloudflareColo = ""
		}
		cbMu.Lock()
		rawOnResult(res)
		cbMu.Unlock()
	}
	mode := probe.NormalizeQuickPingMode(string(opts.QuickMode))
	opts.QuickMode = mode
	order := probe.NormalizePingOrder(string(opts.PingOrder))
	opts.PingOrder = order
	loadMode := probe.NormalizePingLoadMode(string(opts.LoadMode))
	opts.LoadMode = loadMode

	activeTUNs := tunnel.DetectActiveExternalTUNAdapters()
	tunActive := len(activeTUNs) > 0
	vpnRunning := opts.OwnVPNActive || tunActive

	// Apply user-selected PingLoadMode (default stays balanced; blocks/medium/all_at_once tailor speed vs lag).
	switch loadMode {
	case probe.PingLoadBlocks:
		opts.Concurrency = 5
		if vpnRunning {
			opts.Concurrency = 4
		}
	case probe.PingLoadMedium:
		opts.Concurrency = 6
		if vpnRunning {
			opts.Concurrency = 4
		}
	case probe.PingLoadAllAtOnce:
		opts.Concurrency = MaxURLTestConcurrency
		if vpnRunning {
			opts.Concurrency = 8
		}
	default:
		if opts.Concurrency <= 0 {
			opts.Concurrency = DefaultURLTestConcurrency
		}
		if opts.Concurrency > MaxURLTestConcurrency {
			opts.Concurrency = MaxURLTestConcurrency
		}
		if vpnRunning && opts.Concurrency > ActiveVPNMaxConcurrency {
			opts.Concurrency = ActiveVPNMaxConcurrency
		}
	}

	if opts.Timeout <= 0 {
		if mode == probe.QuickModeAvailability {
			if vpnRunning {
				opts.Timeout = 4500 * time.Millisecond
			} else {
				opts.Timeout = AvailabilityFastTimeout
			}
		} else if vpnRunning {
			opts.Timeout = ActiveVPNURLTestTimeout
		} else {
			opts.Timeout = DefaultURLTestTimeout
		}
	} else if vpnRunning && mode != probe.QuickModeAvailability && opts.Timeout == DefaultURLTestTimeout {
		opts.Timeout = ActiveVPNURLTestTimeout
	}
	if opts.Probes <= 0 {
		if mode == probe.QuickModeAvailability {
			opts.Probes = 1
		} else {
			opts.Probes = DefaultURLTestProbes
		}
	}
	if opts.NoRetries || mode == probe.QuickModeAvailability {
		opts.Retries = 0
	} else if opts.Retries <= 0 {
		opts.Retries = DefaultURLTestRetries
	}
	if opts.Force && opts.Cache != nil {
		// Invalidate ONLY the targeted profiles so scoped per-subscription ping preserves other keys' caches!
		for _, p := range profiles {
			opts.Cache.Delete(p.ID)
		}
	}

	probe.LogDebug("[quick] mode=%s order=%s load=%s own_vpn=%v active_tun=%v concurrent_probes=%d timeout=%s total=%d",
		mode, order, loadMode, opts.OwnVPNActive, activeTUNs, opts.Concurrency, opts.Timeout, len(profiles))

	ordered := orderProfilesForPing(profiles, order)

	// Ordered result sequencer: for top_down / bottom_up / fastest_first, buffers finished results
	// so healthy locations emit strictly in exact selected list order (including deduplicated siblings),
	// with a 450ms head-of-line timer so a slow/dead top node never stalls first results past 500ms.
	strictOrdered := order == probe.PingOrderTopDown || order == probe.PingOrderBottomUp || order == probe.PingOrderFastestFirst
	emit := onResult
	var flushOrdered func()
	if strictOrdered && len(ordered) > 1 {
		seqOf := make(map[string]int, len(ordered))
		for i, p := range ordered {
			seqOf[p.ID] = i
		}
		var omu sync.Mutex
		var emitMu sync.Mutex
		var timerWG sync.WaitGroup
		sendOrdered := func(items []probe.QuickResult) {
			if len(items) == 0 {
				return
			}
			emitMu.Lock()
			for _, r := range items {
				onResult(r)
			}
			emitMu.Unlock()
		}
		pending := make(map[int]probe.QuickResult, len(ordered))
		emitted := make([]bool, len(ordered))
		nextIdx := 0
		var holTimer *time.Timer
		holTargetIdx := -1
		sequencerClosed := false

		var flushLocked func(forceSkip bool) []probe.QuickResult
		flushLocked = func(forceSkip bool) []probe.QuickResult {
			var ready []probe.QuickResult
			if forceSkip && holTimer != nil {
				holTimer.Stop()
				holTimer = nil
				holTargetIdx = -1
			}
			for nextIdx < len(ordered) {
				if emitted[nextIdx] {
					nextIdx++
					continue
				}
				if res, ok := pending[nextIdx]; ok {
					delete(pending, nextIdx)
					emitted[nextIdx] = true
					nextIdx++
					ready = append(ready, res)
					continue
				}
				if !forceSkip {
					break
				}
				// Flush any ready out-of-order entries when head-of-line exceeds 700ms
				for k := nextIdx + 1; k < len(ordered); k++ {
					if res, ok := pending[k]; ok && !emitted[k] {
						delete(pending, k)
						emitted[k] = true
						ready = append(ready, res)
					}
				}
				break
			}
			// If head advanced past the armed target, clear the old timer
			if holTimer != nil && (nextIdx != holTargetIdx || len(pending) == 0 || nextIdx >= len(ordered)) {
				holTimer.Stop()
				holTimer = nil
				holTargetIdx = -1
			}
			// Arm HOL timer ONCE per missing head index (never postpone on subsequent out-of-order completions!)
			// 700ms keeps strict top-down step-by-step cadence while preventing a single dead top node from stalling the list.
			if !sequencerClosed && holTimer == nil && len(pending) > 0 && nextIdx < len(ordered) && !emitted[nextIdx] {
				holTargetIdx = nextIdx
				armedFor := nextIdx
				holTimer = time.AfterFunc(700*time.Millisecond, func() {
					omu.Lock()
					if sequencerClosed {
						omu.Unlock()
						return
					}
					timerWG.Add(1)
					var toSend []probe.QuickResult
					if holTargetIdx == armedFor && nextIdx == armedFor {
						toSend = flushLocked(true)
					}
					omu.Unlock()
					defer timerWG.Done()
					sendOrdered(toSend)
				})
			}
			return ready
		}

		emit = func(res probe.QuickResult) {
			omu.Lock()
			idx, ok := seqOf[res.LocationID]
			if !ok {
				omu.Unlock()
				sendOrdered([]probe.QuickResult{res})
				return
			}
			if emitted[idx] {
				omu.Unlock()
				return
			}
			pending[idx] = res
			toSend := flushLocked(false)
			omu.Unlock()
			sendOrdered(toSend)
		}
		flushOrdered = func() {
			omu.Lock()
			sequencerClosed = true
			if holTimer != nil {
				holTimer.Stop()
				holTimer = nil
			}
			var toSend []probe.QuickResult
			for k := 0; k < len(ordered); k++ {
				if res, ok := pending[k]; ok && !emitted[k] {
					delete(pending, k)
					emitted[k] = true
					toSend = append(toSend, res)
				}
			}
			omu.Unlock()
			// Wait for any in-flight HOL timer callback to finish emitting before returning (guarantees complete after ALL partials!).
			timerWG.Wait()
			sendOrdered(toSend)
		}
	}

	// Partition profiles by EACH profile's effective mode (respecting per-sub LockPing & SubPingModes!)
	// so global tcp_only/protocol_handshake NEVER bypasses a locked subscription's real URLTest mode.
	var lightProfs []Profile
	var nativeProfs []Profile
	var xrayProfs []Profile
	var singBoxProfs []Profile

	for _, p := range ordered {
		pMode, pCustom, pProv := opts.effectivePingForProfile(p)
		pEPKey := profileCacheEndpointKey(pMode, pCustom, pProv, opts.OwnVPNActive, tunActive, opts.LockedIPs[p.ID])
		if !opts.Force && opts.Cache != nil {
			if cached, ok := opts.Cache.Get(p.ID); ok && cached.QuickMode == string(pMode) && cached.EndpointKey == pEPKey {
				emit(cached)
				continue
			}
		}
		if pMode == probe.QuickModeTCPOnly || pMode == probe.QuickModeProtoHandshake {
			lightProfs = append(lightProfs, p)
		} else if isNativeValtisProtocol(p.Protocol, opts.Registry) {
			nativeProfs = append(nativeProfs, p)
		} else if RequiresXrayCore(p) {
			xrayProfs = append(xrayProfs, p)
		} else {
			singBoxProfs = append(singBoxProfs, p)
		}
	}

	if len(lightProfs) > 0 && len(nativeProfs) == 0 && len(xrayProfs) == 0 && len(singBoxProfs) == 0 {
		runDirectLightModeBatch(ctx, lightProfs, opts, tunActive, emit)
		if flushOrdered != nil {
			flushOrdered()
		}
		return
	}

	sem := semaphore.NewWeighted(int64(opts.Concurrency))
	var wg sync.WaitGroup

	if len(lightProfs) > 0 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runDirectLightModeBatch(ctx, lightProfs, opts, tunActive, emit)
		}()
	}

	// 1. Unified VALTIS-Aegis protocol: real protocol handshake / adaptive gear check
	for _, p := range nativeProfs {
		if ctx.Err() != nil {
			emit(makeURLTestCancelledResult(p, nativeMethodLabel(p.Protocol)))
			continue
		}
		if err := sem.Acquire(ctx, 1); err != nil {
			emit(makeURLTestCancelledResult(p, nativeMethodLabel(p.Protocol)))
			continue
		}
		wg.Add(1)
		go func(prof Profile) {
			defer wg.Done()
			defer sem.Release(1)
			pMode, pCustom, pProv := opts.effectivePingForProfile(prof)
			epKey := profileCacheEndpointKey(pMode, pCustom, pProv, opts.OwnVPNActive, tunActive, opts.LockedIPs[prof.ID])
			// Strict Custom URL mode requires a genuine HTTP request to the user's URL:
			// native handshakes (e.g. VALTIS-Aegis) do NOT fetch HTTP URLs and MUST NEVER return false OK!
			if pMode == probe.QuickModeCustomCF {
				res := makeURLTestErrorResult(prof, modeMethodLabel(pMode, prof.Protocol, pProv), "urltest_unsupported")
				res.QuickMode = string(pMode)
				res.EndpointKey = epKey
				res.TUNActive = tunActive
				res.OwnVPNActive = opts.OwnVPNActive
				res.ExternalTUNActive = tunActive
				emit(res)
				return
			}
			res := runNativeProtocolQuickPing(ctx, prof, opts, tunActive)
			res.QuickMode = string(pMode)
			res.EndpointKey = epKey
			res.AvailabilityOnly = pMode == probe.QuickModeAvailability
			res = applySpikePolicy(ctx, res, opts.PrevLatencies[prof.ID], opts, func(rctx context.Context) (int, bool) {
				lr := probe.RunProtocolHandshake(rctx, profileToProbeTarget(prof, opts.Registry), opts.Timeout, opts.Seed)
				if lr.Success && lr.LatencyMs > 0 {
					return lr.LatencyMs, true
				}
				return -1, false
			})
			if opts.Cache != nil && res.Status != probe.QuickStatusUnknown {
				opts.Cache.Set(prof.ID, res)
			}
			emit(res)
		}(p)
	}

	// 1b. Dual-Core Xray profiles (XHTTP / SplitHTTP / ML-KEM-768):
	// Uses ONE shared multi-inbound xray.exe process per chunk (5-10x faster, ~10x less RAM).
	if len(xrayProfs) > 0 {
		var xGroups []*xrayRouteGroup
		xByRoute := make(map[string]*xrayRouteGroup, len(xrayProfs))
		for _, p := range xrayProfs {
			if len(xrayProfs) > 1 {
				pMode, pCustom, pProv := opts.effectivePingForProfile(p)
				rk := fmt.Sprintf("%s|sub=%s|lock=%v|mode=%s|ep=%s",
					xrayCanonicalKey(p), p.SubID, opts.LockedIPs[p.ID], pMode, quickCacheEndpointKey(pMode, pCustom, pProv))
				if existing, ok := xByRoute[rk]; ok {
					existing.siblings = append(existing.siblings, p)
					continue
				}
				g := &xrayRouteGroup{rep: p}
				xByRoute[rk] = g
				xGroups = append(xGroups, g)
			} else {
				xGroups = append(xGroups, &xrayRouteGroup{rep: p})
			}
		}
		emitXGroup := func(g *xrayRouteGroup, res probe.QuickResult) {
			pMode, pCustom, pProv := opts.effectivePingForProfile(g.rep)
			res.EndpointKey = profileCacheEndpointKey(pMode, pCustom, pProv, opts.OwnVPNActive, tunActive, opts.LockedIPs[g.rep.ID])
			if opts.Cache != nil && res.Status != probe.QuickStatusUnknown {
				opts.Cache.Set(g.rep.ID, res)
			}
			emit(res)
			for _, sib := range g.siblings {
				cp := res
				cp.LocationID = sib.ID
				cp.Name = sib.Name
				cp.Protocol = sib.Protocol
				cp.SpikeDetected = false
				cp.SpikeRechecked = false
				cp.SpikeRecovered = false
				cp.SpikePrevMs = 0
				cp.SpikePeakMs = 0
				cp.SpikeDeltaMs = 0
				cp.SpikeReason = ""
				var reuseRecheck func(context.Context) (int, bool)
				if res.SpikeRechecked && res.LatencyMs > 0 {
					reuseRecheck = func(context.Context) (int, bool) { return res.LatencyMs, true }
				}
				cp = applySpikePolicy(ctx, cp, opts.PrevLatencies[sib.ID], opts, reuseRecheck)
				if opts.Cache != nil && cp.Status != probe.QuickStatusUnknown {
					opts.Cache.Set(sib.ID, cp)
				}
				emit(cp)
			}
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			runXrayGroupsShared(ctx, xGroups, opts, tunActive, sem, emitXGroup)
		}()
	}

	// 2. Standard sing-box protocols: shared headless sing-box instance respecting PingOrder (default top-down)
	if len(singBoxProfs) > 0 {
		runSingBoxURLTestGroup(ctx, singBoxProfs, opts, tunActive, sem, &wg, emit)
	}

	wg.Wait()
	if flushOrdered != nil {
		flushOrdered()
	}
}

// runDirectLightModeBatch executes TCP-only or direct TLS/Protocol Handshake probes strictly in PingOrder.
func runDirectLightModeBatch(
	ctx context.Context,
	ordered []Profile,
	opts URLTestOptions,
	tunActive bool,
	onResult func(probe.QuickResult),
) {
	jobs := make(chan Profile, len(ordered))
	for _, p := range ordered {
		jobs <- p
	}
	close(jobs)

	conc := opts.Concurrency
	if conc <= 0 {
		conc = DefaultURLTestConcurrency
	}
	var wg sync.WaitGroup
	for w := 0; w < conc && w < len(ordered); w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for p := range jobs {
				pMode, pCustom, pProv := opts.effectivePingForProfile(p)
				label := modeMethodLabel(pMode, p.Protocol, pProv)
				epKey := profileCacheEndpointKey(pMode, pCustom, pProv, opts.OwnVPNActive, tunActive, opts.LockedIPs[p.ID])
				if ctx.Err() != nil {
					onResult(makeURLTestCancelledResult(p, label))
					continue
				}
				if pMode == probe.QuickModeTCPOnly {
					if opts.LockedIPs[p.ID] {
						res := makeURLTestErrorResult(p, label, "blocked_by_ip_policy")
						res.Method = probe.LayerTCP
						res.QuickMode = string(pMode)
						res.EndpointKey = epKey
						res.TUNActive = tunActive
						res.OwnVPNActive = opts.OwnVPNActive
						res.ExternalTUNActive = tunActive
						onResult(res)
						continue
					}
					t0 := time.Now()
					d := net.Dialer{Timeout: opts.Timeout}
					conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(p.Address, fmt.Sprintf("%d", p.Port)))
					if err == nil {
						_ = conn.Close()
						ms := int(time.Since(t0).Milliseconds())
						if ms < 1 {
							ms = 1
						}
						st := probe.QuickStatusOK
						if ms > probe.DegradedLatencyMs {
							st = probe.QuickStatusDegraded
						}
						now := time.Now()
						res := probe.QuickResult{
							LocationID:        p.ID,
							Name:              p.Name,
							Protocol:          p.Protocol,
							Target:            p.Address,
							Method:            probe.LayerTCP,
							MethodLabel:       label,
							EndpointLabel:     "tcp-port",
							EndpointKey:       epKey,
							QuickMode:         string(pMode),
							TUNActive:         tunActive,
							OwnVPNActive:      opts.OwnVPNActive,
							ExternalTUNActive: tunActive,
							Slow:              ms >= probe.SlowLatencyThresholdMs,
							LatencyMs:         ms,
							ResponseKind:      "tcp_port",
							RawProbes:         []int{ms},
							Status:            st,
							HostKind:          probe.ClassifyHost(p.Address),
							CacheSource:       probe.CacheSourceLive,
							Timestamp:         now,
							TimestampUnixMs:   now.UnixMilli(),
						}
						res = applySpikePolicy(ctx, res, opts.PrevLatencies[p.ID], opts, func(rctx context.Context) (int, bool) {
							rt0 := time.Now()
							rd := net.Dialer{Timeout: opts.Timeout}
							rc, rerr := rd.DialContext(rctx, "tcp", net.JoinHostPort(p.Address, fmt.Sprintf("%d", p.Port)))
							if rerr != nil {
								return -1, false
							}
							_ = rc.Close()
							rms := int(time.Since(rt0).Milliseconds())
							if rms < 1 {
								rms = 1
							}
							return rms, true
						})
						if opts.Cache != nil {
							opts.Cache.Set(p.ID, res)
						}
						onResult(res)
					} else if ctx.Err() != nil {
						onResult(makeURLTestCancelledResult(p, label))
					} else {
						code := classifyURLTestError(err)
						res := makeURLTestErrorResult(p, label, code)
						if code == "timeout" {
							res.Status = probe.QuickStatusTimeout
						}
						res.Method = probe.LayerTCP
						res.QuickMode = string(pMode)
						res.EndpointKey = epKey
						res.TUNActive = tunActive
						res.OwnVPNActive = opts.OwnVPNActive
						res.ExternalTUNActive = tunActive
						onResult(res)
					}
					continue
				}

				// QuickModeProtoHandshake: TLS SNI / QUIC UDP / native VALTIS-Aegis handshake
				if opts.LockedIPs[p.ID] {
					res := makeURLTestErrorResult(p, label, "blocked_by_ip_policy")
					res.Method = probe.LayerTLS
					res.QuickMode = string(pMode)
					res.EndpointKey = epKey
					res.TUNActive = tunActive
					res.OwnVPNActive = opts.OwnVPNActive
					res.ExternalTUNActive = tunActive
					onResult(res)
					continue
				}
				spec := profileToProbeTarget(p, opts.Registry)
				lr := probe.RunProtocolHandshake(ctx, spec, opts.Timeout, opts.Seed)
				if ctx.Err() != nil {
					onResult(makeURLTestCancelledResult(p, label))
					continue
				}
				respKind := "tls_handshake"
				lowProto := strings.ToLower(strings.TrimSpace(p.Protocol))
				if lowProto == "hysteria2" || lowProto == "tuic" {
					respKind = "quic_udp"
				} else if lowProto == "shadowsocks" || lowProto == "socks5" || lowProto == "socks" {
					respKind = "tcp_port"
				}
				if lr.Success {
					ms := lr.LatencyMs
					if ms < 1 {
						ms = 1
					}
					st := probe.QuickStatusOK
					if ms > probe.DegradedLatencyMs {
						st = probe.QuickStatusDegraded
					}
					now := time.Now()
					res := probe.QuickResult{
						LocationID:        p.ID,
						Name:              p.Name,
						Protocol:          p.Protocol,
						Target:            p.Address,
						Method:            probe.LayerTLS,
						MethodLabel:       label,
						EndpointLabel:     "handshake",
						EndpointKey:       epKey,
						QuickMode:         string(pMode),
						TUNActive:         tunActive,
						OwnVPNActive:      opts.OwnVPNActive,
						ExternalTUNActive: tunActive,
						Slow:              ms >= probe.SlowLatencyThresholdMs,
						LatencyMs:         ms,
						ResponseKind:      respKind,
						RawProbes:         []int{ms},
						Status:            st,
						HostKind:          probe.ClassifyHost(p.Address),
						CacheSource:       probe.CacheSourceLive,
						Timestamp:         now,
						TimestampUnixMs:   now.UnixMilli(),
					}
					res = applySpikePolicy(ctx, res, opts.PrevLatencies[p.ID], opts, func(rctx context.Context) (int, bool) {
						rlr := probe.RunProtocolHandshake(rctx, spec, opts.Timeout, opts.Seed)
						if rlr.Success && rlr.LatencyMs > 0 {
							return rlr.LatencyMs, true
						}
						return -1, false
					})
					if opts.Cache != nil {
						opts.Cache.Set(p.ID, res)
					}
					onResult(res)
				} else {
					res := makeURLTestErrorResult(p, label, firstNonEmpty(lr.ErrorCode, "handshake_fail"))
					res.Method = probe.LayerTLS
					res.QuickMode = string(pMode)
					res.EndpointKey = epKey
					res.TUNActive = tunActive
					res.OwnVPNActive = opts.OwnVPNActive
					res.ExternalTUNActive = tunActive
					onResult(res)
				}
			}
		}()
	}
	wg.Wait()
}

func runXrayQuickPing(ctx context.Context, p Profile, opts URLTestOptions, tunActive bool) probe.QuickResult {
	effMode, effCustom, effProv := opts.effectivePingForProfile(p)
	label := modeMethodLabel(effMode, p.Protocol, effProv)
	hostKind := probe.ClassifyHost(p.Address)
	vpnRunning := tunActive || opts.OwnVPNActive
	epKey := profileCacheEndpointKey(effMode, effCustom, effProv, opts.OwnVPNActive, tunActive, opts.LockedIPs[p.ID])
	logTarget := fmt.Sprintf("%s:%d", p.Address, p.Port)
	if opts.LockedIPs[p.ID] {
		logTarget = "<redacted>"
	}
	effTimeout := opts.Timeout
	if effMode == probe.QuickModeAvailability {
		effTimeout = AvailabilityFastTimeout
		if vpnRunning {
			effTimeout = 4500 * time.Millisecond
		}
	} else if vpnRunning && effTimeout < ActiveVPNURLTestTimeout {
		effTimeout = ActiveVPNURLTestTimeout
	} else if effTimeout <= 0 {
		effTimeout = DefaultURLTestTimeout
	}

	sc, err := StartXraySidecar(p)
	if err == nil {
		defer sc.Stop()
		var auth *proxy.Auth
		if sc.Username() != "" && sc.Password() != "" {
			auth = &proxy.Auth{User: sc.Username(), Password: sc.Password()}
		}
		var dialer proxy.Dialer
		dialer, err = proxy.SOCKS5("tcp", fmt.Sprintf("127.0.0.1:%d", sc.Port()), auth, proxy.Direct)
		if err == nil {
			cd, hasCtx := dialer.(proxy.ContextDialer)
			dialFn := func(c context.Context, network, addr string) (net.Conn, error) {
				if hasCtx {
					return cd.DialContext(c, network, addr)
				}
				return dialer.Dial(network, addr)
			}
			out, perr := runHTTPProbeOverDialer(ctx, dialFn, effMode, effCustom, effProv, effTimeout)
			code1 := classifyURLTestError(perr)
			if perr != nil && ctx.Err() == nil && opts.Retries > 0 && effMode != probe.QuickModeAvailability &&
				(code1 == "timeout" || code1 == "eof_closed" || code1 == "reset_by_dpi") {
				waitDelay := 200 * time.Millisecond
				if strings.TrimSpace(p.RawXrayJSON) != "" {
					// Give multi-outbound burstObservatory a brief beat to finish initial selection before retrying.
					waitDelay = 350 * time.Millisecond
				}
				rt := time.NewTimer(waitDelay)
				select {
				case <-ctx.Done():
					rt.Stop()
					return makeURLTestCancelledResult(p, label)
				case <-rt.C:
				}
				retryBudget := effTimeout
				if retryBudget < DefaultURLTestTimeout {
					retryBudget = DefaultURLTestTimeout
				}
				if out2, err2 := runHTTPProbeOverDialer(ctx, dialFn, effMode, effCustom, effProv, retryBudget); err2 == nil && out2.LatencyMs > 0 {
					out, perr = out2, nil
				} else if err2 != nil {
					perr = err2
				}
			}
			if perr == nil && out.LatencyMs > 0 {
				st := probe.QuickStatusOK
				if effMode != probe.QuickModeAvailability && out.LatencyMs > probe.DegradedLatencyMs {
					st = probe.QuickStatusDegraded
				}
				exitIP := out.ExitIP
				if opts.LockedIPs[p.ID] {
					exitIP = ""
				}
				probe.LogDebug("[quick-xray] loc=%s target=%s latency=%dms endpoint=%s status=ok",
					p.Name, logTarget, out.LatencyMs, out.EndpointLabel)
				now := time.Now()
				res := probe.QuickResult{
					LocationID:        p.ID,
					Name:              p.Name,
					Protocol:          p.Protocol,
					Target:            p.Address,
					Method:            probe.LayerProtocol,
					MethodLabel:       label,
					EndpointLabel:     out.EndpointLabel,
					EndpointKey:       epKey,
					QuickMode:         string(effMode),
					AvailabilityOnly:  effMode == probe.QuickModeAvailability,
					CloudflareColo:    out.CloudflareColo,
					ExitIP:            exitIP,
					OutboundUsed:      "xray-sidecar",
					TUNActive:         tunActive,
					OwnVPNActive:      opts.OwnVPNActive,
					ExternalTUNActive: tunActive,
					Slow:              effMode != probe.QuickModeAvailability && out.LatencyMs >= probe.SlowLatencyThresholdMs,
					LatencyMs:         out.LatencyMs,
					ConnectMs:         out.ConnectMs,
					HTTPStatus:        out.HTTPStatus,
					ConnectionReused:  out.ConnectionReused,
					ResponseKind:      out.ResponseKind,
					RawProbes:         []int{out.LatencyMs},
					Status:            st,
					HostKind:          hostKind,
					CacheSource:       probe.CacheSourceLive,
					Timestamp:         now,
					TimestampUnixMs:   now.UnixMilli(),
				}
				return applySpikePolicy(ctx, res, opts.PrevLatencies[p.ID], opts, func(rctx context.Context) (int, bool) {
					rout, rerr := runHTTPProbeOverDialer(rctx, dialFn, effMode, effCustom, effProv, effTimeout)
					if rerr == nil && rout.LatencyMs > 0 {
						return rout.LatencyMs, true
					}
					return -1, false
				})
			}
			err = perr
		}
	}
	if ctx.Err() != nil {
		return makeURLTestCancelledResult(p, label)
	}
	errCode := classifyURLTestError(err)
	httpStatus := extractHTTPStatus(err)
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "xray.exe") {
		errCode = "xray_missing"
	}
	// Check raw TCP reachability ONLY on ambiguous timeouts (NEVER masking xray_missing/config_invalid/HTTP errors!).
	tcpOK := false
	if !opts.LockedIPs[p.ID] && errCode == "timeout" && p.Address != "" && p.Port > 0 && probe.ClassifyHost(p.Address) == probe.HostKindWAN {
		if okTCP, _ := probe.CheckDirectTCPReachable(ctx, p.Address, p.Port, extractProfileSNI(p), 1200*time.Millisecond); okTCP {
			tcpOK = true
		}
	}
	res := makeURLTestErrorResult(p, label, errCode)
	if errCode == "timeout" {
		res.Status = probe.QuickStatusTimeout
	}
	res.HTTPStatus = httpStatus
	res.TUNActive = tunActive
	res.OwnVPNActive = opts.OwnVPNActive
	res.ExternalTUNActive = tunActive
	res.QuickMode = string(effMode)
	res.EndpointKey = epKey
	res.AvailabilityOnly = effMode == probe.QuickModeAvailability
	res.TCPFallbackOK = tcpOK
	probe.LogDebug("[quick-xray] loc=%s target=%s status=%s http=%d tcp_ok=%v", p.Name, logTarget, errCode, httpStatus, tcpOK)
	return res
}

func runNativeProtocolQuickPing(ctx context.Context, p Profile, opts URLTestOptions, tunActive bool) probe.QuickResult {
	label := nativeMethodLabel(p.Protocol)
	spec := profileToProbeTarget(p, opts.Registry)
	hostKind := probe.ClassifyHost(p.Address)
	logTarget := fmt.Sprintf("%s:%d", p.Address, p.Port)
	if opts.LockedIPs[p.ID] {
		logTarget = "<redacted>"
	}
	samples := make([]int, 0, opts.Probes)
	var lastErrCode string
	var lastDetail string
	maxAttempts := opts.Retries + 1
	if maxAttempts < opts.Probes {
		maxAttempts = opts.Probes
	}

	for attempt := 0; attempt < maxAttempts && len(samples) < opts.Probes; attempt++ {
		if ctx.Err() != nil {
			return makeURLTestCancelledResult(p, label)
		}
		lr := probe.RunProtocolHandshake(ctx, spec, opts.Timeout, opts.Seed+int64(attempt))
		if ctx.Err() != nil {
			return makeURLTestCancelledResult(p, label)
		}
		if !lr.Success {
			lastErrCode = lr.ErrorCode
			if lastErrCode == "" {
				lastErrCode = "protocol_fail"
			}
			probe.LogDebug("[quick] loc=%s target=%s timeout=%s attempt=%d/%d result=-1 status=%s",
				p.Name, logTarget, opts.Timeout, attempt+1, maxAttempts, lastErrCode)
			// Hard refused/reset errors don't benefit from 3x retries; transient timeouts retry cleanly
			if lastErrCode == "connection_refused" {
				break
			}
			continue
		}
		ms := lr.LatencyMs
		if ms < 1 {
			ms = 1
		}
		samples = append(samples, ms)
		if lr.Detail != "" {
			lastDetail = lr.Detail
		}
		probe.LogDebug("[quick] loc=%s target=%s timeout=%s attempt=%d/%d result=%dms status=ok",
			p.Name, logTarget, opts.Timeout, attempt+1, maxAttempts, ms)
	}

	if len(samples) == 0 {
		tcpOK := false
		if !opts.LockedIPs[p.ID] && hostKind == probe.HostKindWAN {
			tcpOK, _ = probe.CheckDirectTCPReachable(ctx, p.Address, p.Port, spec.SNI, 1500*time.Millisecond)
		}
		probe.LogDebug("[quick] loc=%s final median=-1 jitter=0 tcp_fallback=%v cache=live source=native status=timeout err=%s",
			p.Name, tcpOK, lastErrCode)
		now := time.Now()
		return probe.QuickResult{
			LocationID:        p.ID,
			Name:              p.Name,
			Protocol:          p.Protocol,
			Target:            p.Address,
			Method:            probe.LayerProtocol,
			MethodLabel:       label,
			EndpointLabel:     "native",
			OutboundUsed:      p.Protocol,
			TUNActive:         tunActive,
			OwnVPNActive:      opts.OwnVPNActive,
			ExternalTUNActive: tunActive,
			TCPFallbackOK:     tcpOK,
			LatencyMs:         -1,
			Status:            probe.QuickStatusTimeout,
			HostKind:          hostKind,
			CacheSource:       probe.CacheSourceLive,
			ErrorCode:         lastErrCode,
			Timestamp:         now,
			TimestampUnixMs:   now.UnixMilli(),
		}
	}

	med := probe.MedianInt(samples)
	jit := probe.StdevInt(samples)
	if med < 1 {
		med = 1
	}
	st := probe.QuickStatusOK
	if med > probe.DegradedLatencyMs {
		st = probe.QuickStatusDegraded
	}
	methodLabel := label
	if strings.EqualFold(p.Protocol, "valtis-aegis") && strings.HasPrefix(lastDetail, "gear ") {
		methodLabel = "Aegis " + lastDetail
	}
	probe.LogDebug("[quick] loc=%s final median=%dms jitter=%dms cache=live source=native", p.Name, med, jit)

	now := time.Now()
	return probe.QuickResult{
		LocationID:        p.ID,
		Name:              p.Name,
		Protocol:          p.Protocol,
		Target:            p.Address,
		Method:            probe.LayerProtocol,
		MethodLabel:       methodLabel,
		EndpointLabel:     "native",
		OutboundUsed:      p.Protocol,
		TUNActive:         tunActive,
		OwnVPNActive:      opts.OwnVPNActive,
		ExternalTUNActive: tunActive,
		Slow:              med >= probe.SlowLatencyThresholdMs,
		LatencyMs:         med,
		ResponseKind:      "native_handshake",
		JitterMs:          jit,
		RawProbes:         samples,
		Status:            st,
		HostKind:          hostKind,
		CacheSource:       probe.CacheSourceLive,
		Timestamp:         now,
		TimestampUnixMs:   now.UnixMilli(),
	}
}

func runSingBoxURLTestGroup(
	ctx context.Context,
	profiles []Profile,
	opts URLTestOptions,
	tunActive bool,
	sem *semaphore.Weighted,
	wg *sync.WaitGroup,
	onResult func(probe.QuickResult),
) {
	bctx := BuildCoreContext(ctx)

	type routeGroup struct {
		rep      Profile
		tag      string
		ob       map[string]any
		isWG     bool
		siblings []Profile
	}

	validOutbounds := make([]map[string]any, 0, len(profiles)+1)
	validEndpoints := make([]map[string]any, 0)
	groups := make([]*routeGroup, 0, len(profiles))
	groupByRoute := make(map[string]*routeGroup, len(profiles))
	hostUniqueRoutes := make(map[string]int, len(profiles))

	for i, p := range profiles {
		label := urlTestMethodLabel(p.Protocol, opts.ProviderEndpoint)
		if p.Outbound == nil {
			onResult(makeURLTestErrorResult(p, label, "config_invalid"))
			continue
		}
		ob := cloneMap(p.Outbound)
		tag := fmt.Sprintf("ut-%d", i)
		ob["tag"] = tag
		isWG := strings.EqualFold(fmt.Sprintf("%v", ob["type"]), "wireguard")
		if isWG {
			ob = normalizeWireGuardEndpoint(ob, tag)
		}
		rawOb, err := json.Marshal(ob)
		if err != nil {
			onResult(makeURLTestErrorResult(p, label, "config_invalid"))
			continue
		}
		if isWG {
			if _, uerr := sjson.UnmarshalExtendedContext[option.Endpoint](bctx, rawOb); uerr != nil {
				onResult(makeURLTestErrorResult(p, label, "config_invalid"))
				continue
			}
		} else {
			if _, uerr := sjson.UnmarshalExtendedContext[option.Outbound](bctx, rawOb); uerr != nil {
				onResult(makeURLTestErrorResult(p, label, "config_invalid"))
				continue
			}
		}

		// In multi-profile batches, collapse profiles with identical tunnel route AND identical subscription/lock/ping policy
		if len(profiles) > 1 {
			pMode, pCustom, pProv := opts.effectivePingForProfile(p)
			rk := fmt.Sprintf("%s|sub=%s|lock=%v|mode=%s|ep=%s",
				canonicalRouteKey(p), p.SubID, opts.LockedIPs[p.ID], pMode, quickCacheEndpointKey(pMode, pCustom, pProv))
			if existing, ok := groupByRoute[rk]; ok {
				existing.siblings = append(existing.siblings, p)
				continue
			}
			grp := &routeGroup{rep: p, tag: tag, ob: ob, isWG: isWG}
			groupByRoute[rk] = grp
			groups = append(groups, grp)
		} else {
			groups = append(groups, &routeGroup{rep: p, tag: tag, ob: ob, isWG: isWG})
		}

		if isWG {
			validEndpoints = append(validEndpoints, ob)
		} else {
			validOutbounds = append(validOutbounds, ob)
		}
		hk := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(p.Address), p.Port))
		hostUniqueRoutes[hk]++
	}

	if len(groups) == 0 {
		return
	}

	emitGroup := func(grp *routeGroup, res probe.QuickResult) {
		if opts.Cache != nil && res.Status != probe.QuickStatusUnknown {
			opts.Cache.Set(grp.rep.ID, res)
		}
		onResult(res)
		for _, sib := range grp.siblings {
			cp := res
			cp.LocationID = sib.ID
			cp.Name = sib.Name
			cp.Protocol = sib.Protocol
			cp.MethodLabel = modeMethodLabel(opts.QuickMode, sib.Protocol, opts.ProviderEndpoint)
			cp.SpikeDetected = false
			cp.SpikeRechecked = false
			cp.SpikeRecovered = false
			cp.SpikePrevMs = 0
			cp.SpikePeakMs = 0
			cp.SpikeDeltaMs = 0
			cp.SpikeReason = ""
			var reuseRecheck func(context.Context) (int, bool)
			if res.SpikeRechecked && res.LatencyMs > 0 {
				reuseRecheck = func(context.Context) (int, bool) { return res.LatencyMs, true }
			}
			cp = applySpikePolicy(ctx, cp, opts.PrevLatencies[sib.ID], opts, reuseRecheck)
			if opts.Cache != nil && cp.Status != probe.QuickStatusUnknown {
				opts.Cache.Set(sib.ID, cp)
			}
			onResult(cp)
		}
	}

	validOutbounds = append(validOutbounds, map[string]any{
		"type": "direct",
		"tag":  "direct",
	})

	runCtx, cancelBox := context.WithCancel(BuildCoreContext(context.Background()))
	defer cancelBox()

	// When an external VPN TUN (e.g. Happ) is actively routing traffic (NOT VALTIS's own TUN):
	// Pass 1 routes natively via OS/external-VPN (`auto_detect_interface: false`, `dns-local`).
	// Pass 2 retries ALL Pass-1 timeouts AND transient network/DNS errors via physical NIC (`auto_detect_interface: true`) + DoH (`8.8.8.8`).
	// When VPN is completely OFF (`!tunActive && !opts.OwnVPNActive`): Pass 1 uses `dns-local` (OS/ISP DNS, immune to RU ISP UDP 1.1.1.1 blocks!),
	// and Pass 2 automatically retries any `dns_fail` / `fakeip_dns_detected` over DoH (`https://8.8.8.8/dns-query`).
	// When VALTIS's own TUN is active (`opts.OwnVPNActive`): Pass 1 uses `auto_detect_interface: true` + `dns-doh-google` (zero self-loop & zero FakeDNS leak).
	externalTUNFallback := tunActive && !opts.OwnVPNActive
	pass1DNSFinal := "dns-local"
	if opts.OwnVPNActive {
		pass1DNSFinal = "dns-doh-google"
	}
	doc := map[string]any{
		"log": map[string]any{
			"level": "error",
		},
		"dns": map[string]any{
			"servers": []map[string]any{
				{"type": "local", "tag": "dns-local"},
				{"type": "https", "tag": "dns-doh-google", "server": "8.8.8.8", "path": "/dns-query"},
				{"type": "udp", "tag": "dns-google", "server": "8.8.8.8"},
			},
			"final": pass1DNSFinal,
		},
		"inbounds":  []map[string]any{},
		"outbounds": validOutbounds,
		"route": map[string]any{
			"final":                   "direct",
			"auto_detect_interface":   !externalTUNFallback,
			"default_domain_resolver": pass1DNSFinal,
		},
	}
	if len(validEndpoints) > 0 {
		doc["endpoints"] = validEndpoints
	}
	rawDoc, err := json.Marshal(doc)
	if err != nil {
		for _, grp := range groups {
			emitGroup(grp, makeURLTestErrorResult(grp.rep, urlTestMethodLabel(grp.rep.Protocol, opts.ProviderEndpoint), "batch_marshal_error"))
		}
		return
	}
	boxOpts, err := sjson.UnmarshalExtendedContext[option.Options](runCtx, rawDoc)
	if err != nil {
		for _, grp := range groups {
			emitGroup(grp, makeURLTestErrorResult(grp.rep, urlTestMethodLabel(grp.rep.Protocol, opts.ProviderEndpoint), "batch_parse_error"))
		}
		return
	}
	// Guarantee zero shared ./cache.db lock file usage in headless probe instances
	boxOpts.Experimental = nil

	inst, err := box.New(box.Options{
		Context: runCtx,
		Options: boxOpts,
	})
	if err != nil {
		probe.LogDebug("[quick] core_init_error err=%v", err)
		for _, grp := range groups {
			emitGroup(grp, makeURLTestErrorResult(grp.rep, urlTestMethodLabel(grp.rep.Protocol, opts.ProviderEndpoint), "core_init_error"))
		}
		return
	}
	if err := inst.Start(); err != nil {
		probe.LogDebug("[quick] core_start_error err=%v", err)
		_ = inst.Close()
		for _, grp := range groups {
			emitGroup(grp, makeURLTestErrorResult(grp.rep, urlTestMethodLabel(grp.rep.Protocol, opts.ProviderEndpoint), "core_start_error"))
		}
		return
	}

	// Pass-1 DNS/network errors are retried cleanly in Pass 2 over DoH (`https://8.8.8.8/dns-query`).

	heavyHosts := make(map[string]bool)
	for hk, cnt := range hostUniqueRoutes {
		if cnt >= 5 {
			heavyHosts[hk] = true
		}
	}
	paceDelay := 60 * time.Millisecond
	heavyDelay := 160 * time.Millisecond
	if opts.DisableHostPace {
		paceDelay = 0
		heavyDelay = 0
	}
	pacer := newHostPacer(paceDelay, heavyDelay, heavyHosts)

	// External TUN pass-2 tracker: only nodes that timed out via OS/external-VPN route in Pass 1
	// get retried over the physical NIC (`auto_detect_interface: true`) in Pass 2.
	type deferredTimeout struct {
		grp      *routeGroup
		firstRes probe.QuickResult
	}
	var fallbackMu sync.Mutex
	var deferredTimeouts []deferredTimeout

	var groupWG sync.WaitGroup
	for _, grp := range groups {
		label := urlTestMethodLabel(grp.rep.Protocol, opts.ProviderEndpoint)
		if ctx.Err() != nil {
			emitGroup(grp, makeURLTestCancelledResult(grp.rep, label))
			continue
		}
		if err := sem.Acquire(ctx, 1); err != nil {
			emitGroup(grp, makeURLTestCancelledResult(grp.rep, label))
			continue
		}
		wg.Add(1)
		groupWG.Add(1)
		go func(item *routeGroup) {
			defer wg.Done()
			defer groupWG.Done()
			defer sem.Release(1)

			hostKey := strings.ToLower(fmt.Sprintf("%s:%d", strings.TrimSpace(item.rep.Address), item.rep.Port))
			uniqueOnHost := hostUniqueRoutes[hostKey]
			isSharedHost := uniqueOnHost > 1 && !opts.DisableHostPace
			isHeavyHost := uniqueOnHost >= 5 && !opts.DisableHostPace

			var releaseHost func()
			if isSharedHost {
				var perr error
				releaseHost, perr = pacer.acquire(ctx, hostKey)
				if perr != nil {
					emitGroup(item, makeURLTestCancelledResult(item.rep, urlTestMethodLabel(item.rep.Protocol, opts.ProviderEndpoint)))
					return
				}
			}

			var res probe.QuickResult
			if isSharedHost && pacer.isDeadHost(hostKey) {
				// Host already verified unreachable (2 consecutive full timeouts + TCP unreachable)
				logTarget := fmt.Sprintf("%s:%d", item.rep.Address, item.rep.Port)
				resTarget := item.rep.Address
				if opts.LockedIPs[item.rep.ID] {
					logTarget = "<redacted>"
					resTarget = ""
				}
				probe.LogDebug("[quick] loc=%s target=%s host_circuit_open=true status=timeout",
					item.rep.Name, logTarget)
				res = probe.QuickResult{
					LocationID:    item.rep.ID,
					Name:          item.rep.Name,
					Protocol:      item.rep.Protocol,
					Target:        resTarget,
					Method:        probe.LayerProtocol,
					MethodLabel:   urlTestMethodLabel(item.rep.Protocol, opts.ProviderEndpoint),
					EndpointLabel: buildEndpointChain(opts.ProviderEndpoint)[0].label,
					OutboundUsed:  item.tag,
					TUNActive:     tunActive,
					TCPFallbackOK: false,
					LatencyMs:     -1,
					Status:        probe.QuickStatusTimeout,
					HostKind:      probe.ClassifyHost(item.rep.Address),
					CacheSource:   probe.CacheSourceLive,
					ErrorCode:     "timeout",
					Timestamp:     time.Now(),
				}
			} else {
				pass1Opts := opts
				if externalTUNFallback {
					// Pass 1 routes through the active OS/external-VPN route with a brisk timeout;
					// Pass 2 immediately retries any remaining timeouts over the physical NIC (e.g. RU-only bridges).
					pass1Opts.Retries = 0
					if pass1Opts.Timeout > 4000*time.Millisecond {
						pass1Opts.Timeout = 4000 * time.Millisecond
					}
				}
				res = runOneOutboundURLTest(ctx, inst, item.rep, item.tag, pass1Opts, tunActive, isSharedHost, isHeavyHost)
				if isSharedHost {
					pacer.recordOutcome(hostKey, res)
				}
			}
			if releaseHost != nil {
				releaseHost()
			}
			isTransientPass1Err := res.Status == probe.QuickStatusTimeout ||
				(res.Status == probe.QuickStatusError && (res.ErrorCode == "dns_fail" || res.ErrorCode == "fakeip_dns_detected" ||
					res.ErrorCode == "eof_closed" || res.ErrorCode == "reset_by_dpi" || res.ErrorCode == "proxy_unreachable"))
			isVPNOffDNSErr := !opts.OwnVPNActive && !tunActive && !externalTUNFallback && res.Status == probe.QuickStatusError &&
				(res.ErrorCode == "dns_fail" || res.ErrorCode == "fakeip_dns_detected")
			if ((externalTUNFallback && isTransientPass1Err) || isVPNOffDNSErr) && ctx.Err() == nil {
				fallbackMu.Lock()
				deferredTimeouts = append(deferredTimeouts, deferredTimeout{grp: item, firstRes: res})
				fallbackMu.Unlock()
				return
			}
			emitGroup(item, res)
		}(grp)
	}
	groupWG.Wait()
	cancelBox()
	closeDone := make(chan struct{})
	go func() {
		_ = inst.Close()
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(2 * time.Second):
	}

	// Pass 2: retry deferred Pass-1 failures over physical NIC (`auto_detect_interface: true`) with DoH (`https://8.8.8.8/dns-query`)
	// covering BOTH external-TUN fallback (RU-only bridges) AND VPN-OFF DNS failures (ISP/FakeDNS hijacks)!
	if len(deferredTimeouts) > 0 {
		if ctx.Err() != nil {
			for _, dt := range deferredTimeouts {
				emitGroup(dt.grp, makeURLTestCancelledResult(dt.grp.rep, urlTestMethodLabel(dt.grp.rep.Protocol, opts.ProviderEndpoint)))
			}
			return
		}
		probe.LogDebug("[quick] pass2_fallback retrying=%d external_tun=%v dns=doh_google", len(deferredTimeouts), externalTUNFallback)
		fbOutbounds := make([]map[string]any, 0, len(deferredTimeouts)+1)
		fbEndpoints := make([]map[string]any, 0)
		for _, dt := range deferredTimeouts {
			if dt.grp.isWG {
				fbEndpoints = append(fbEndpoints, cloneMap(dt.grp.ob))
			} else {
				fbOutbounds = append(fbOutbounds, cloneMap(dt.grp.ob))
			}
		}
		fbOutbounds = append(fbOutbounds, map[string]any{"type": "direct", "tag": "direct"})
		fbCtx, cancelFb := context.WithCancel(BuildCoreContext(context.Background()))
		fbDoc := map[string]any{
			"log": map[string]any{"level": "error"},
			"dns": map[string]any{
				"servers": []map[string]any{
					{"type": "https", "tag": "dns-doh-google", "server": "8.8.8.8", "path": "/dns-query"},
					{"type": "udp", "tag": "dns-google", "server": "8.8.8.8"},
					{"type": "local", "tag": "dns-local"},
				},
				"final": "dns-doh-google",
			},
			"inbounds":  []map[string]any{},
			"outbounds": fbOutbounds,
			"route": map[string]any{
				"final":                   "direct",
				"auto_detect_interface":   true,
				"default_domain_resolver": "dns-doh-google",
			},
		}
		if len(fbEndpoints) > 0 {
			fbDoc["endpoints"] = fbEndpoints
		}
		fbRaw, fbMarshalErr := json.Marshal(fbDoc)
		var fbInst *box.Box
		if fbMarshalErr == nil {
			if fbOpts, fbParseErr := sjson.UnmarshalExtendedContext[option.Options](fbCtx, fbRaw); fbParseErr == nil {
				fbOpts.Experimental = nil
				if bi, biErr := box.New(box.Options{Context: fbCtx, Options: fbOpts}); biErr == nil {
					if startErr := bi.Start(); startErr == nil {
						fbInst = bi
					} else {
						_ = bi.Close()
					}
				}
			}
		}
		if fbInst == nil {
			cancelFb()
			for _, dt := range deferredTimeouts {
				emitGroup(dt.grp, dt.firstRes)
			}
			return
		}
		fbOptsRun := opts
		fbOptsRun.Retries = 0
		fbOptsRun.Probes = 1
		if fbOptsRun.Timeout > 4000*time.Millisecond {
			fbOptsRun.Timeout = 4000 * time.Millisecond
		}
		var fbWG sync.WaitGroup
		for _, dt := range deferredTimeouts {
			if ctx.Err() != nil {
				emitGroup(dt.grp, makeURLTestCancelledResult(dt.grp.rep, urlTestMethodLabel(dt.grp.rep.Protocol, opts.ProviderEndpoint)))
				continue
			}
			if err := sem.Acquire(ctx, 1); err != nil {
				emitGroup(dt.grp, makeURLTestCancelledResult(dt.grp.rep, urlTestMethodLabel(dt.grp.rep.Protocol, opts.ProviderEndpoint)))
				continue
			}
			wg.Add(1)
			fbWG.Add(1)
			go func(item deferredTimeout) {
				defer wg.Done()
				defer fbWG.Done()
				defer sem.Release(1)
				res2 := runOneOutboundURLTest(ctx, fbInst, item.grp.rep, item.grp.tag, fbOptsRun, tunActive, false, false)
				emitGroup(item.grp, res2)
			}(dt)
		}
		fbWG.Wait()
		cancelFb()
		fbCloseDone := make(chan struct{})
		go func() {
			_ = fbInst.Close()
			close(fbCloseDone)
		}()
		select {
		case <-fbCloseDone:
		case <-time.After(2 * time.Second):
		}
	}
}

func buildEndpointChain(providerEP string) []probeEndpoint {
	trimmed, err := probe.ValidateProbeURL(providerEP, false, probe.IsLoopbackProbeURLAllowedForTest())
	if err == nil && trimmed != "" {
		// Provider ping_endpoint takes strict top priority, followed by standard fallback chain
		out := make([]probeEndpoint, 0, 1+len(defaultURLTestEndpoints))
		out = append(out, probeEndpoint{label: "provider", url: trimmed})
		out = append(out, defaultURLTestEndpoints...)
		return out
	}
	return defaultURLTestEndpoints
}

func extractProfileSNI(p Profile) string {
	if p.Outbound != nil {
		if t, ok := p.Outbound["tls"].(map[string]any); ok {
			if sn, ok := t["server_name"].(string); ok && sn != "" {
				return sn
			}
		}
	}
	return p.Address
}

func runOneOutboundURLTest(
	ctx context.Context,
	inst *box.Box,
	p Profile,
	tag string,
	opts URLTestOptions,
	tunActive bool,
	isSharedHost bool,
	isHeavyHost bool,
) probe.QuickResult {
	mode, customURL, providerEP := opts.effectivePingForProfile(p)
	label := modeMethodLabel(mode, p.Protocol, providerEP)
	vpnRunning := tunActive || opts.OwnVPNActive
	epKey := profileCacheEndpointKey(mode, customURL, providerEP, opts.OwnVPNActive, tunActive, opts.LockedIPs[p.ID])

	if ctx.Err() != nil {
		return makeURLTestCancelledResult(p, label)
	}
	// Strictly resolve profile outbound tag (NEVER "direct"!)
	if tag == "" || tag == "direct" {
		return makeURLTestErrorResult(p, label, "invalid_outbound_tag")
	}
	ob, ok := inst.Outbound().Outbound(tag)
	if !ok || ob == nil {
		return makeURLTestErrorResult(p, label, "outbound_missing")
	}

	// Unified strict HTTP probe path across ALL HTTP modes (smart_universal, cloudflare_204, cloudflare_trace,
	// gstatic_204, dual_real, custom_cloudflare, availability_only) over the profile's sing-box outbound.
	dialFn := func(c context.Context, network, addr string) (net.Conn, error) {
		return ob.DialContext(c, network, M.ParseSocksaddr(addr))
	}

	targetProbes := opts.Probes
	if targetProbes < 1 {
		targetProbes = DefaultURLTestProbes
	}
	if mode == probe.QuickModeAvailability || mode == probe.QuickModeDualReal || mode == probe.QuickModeCloudflareTrace || mode == probe.QuickModeClashUnified || isHeavyHost {
		targetProbes = 1
	} else if isSharedHost && targetProbes > 2 {
		targetProbes = 2
	}

	samples := make([]int, 0, targetProbes)
	var winningOut httpProbeOutcome
	var lastErr error
	logTarget := fmt.Sprintf("%s:%d", p.Address, p.Port)
	if opts.LockedIPs[p.ID] {
		logTarget = "<redacted>"
	}
	// Compute per-profile effective timeout based on THIS profile's effective mode (respecting per-sub LockPing/SubPingModes!)
	effTimeout := opts.Timeout
	if mode == probe.QuickModeAvailability {
		if effTimeout <= 0 || effTimeout == DefaultURLTestTimeout || effTimeout == ActiveVPNURLTestTimeout {
			effTimeout = AvailabilityFastTimeout
			if vpnRunning {
				effTimeout = 4500 * time.Millisecond
			}
		}
	} else if effTimeout <= 0 || effTimeout == AvailabilityFastTimeout {
		effTimeout = DefaultURLTestTimeout
		if vpnRunning {
			effTimeout = ActiveVPNURLTestTimeout
		}
	}

	// Bind ALL samples of this profile to ONE bounded deadline and pin subsequent samples to the winning endpoint!
	profBudget := effTimeout
	if targetProbes > 1 {
		profBudget = effTimeout + 1500*time.Millisecond
	}
	profCtx, profCancel := context.WithTimeout(ctx, profBudget)
	defer profCancel()

	// Attempt #1: under ONE unified per-profile budget.
	out1, err1 := runHTTPProbeOverDialer(profCtx, dialFn, mode, customURL, providerEP, effTimeout)
	if ctx.Err() != nil {
		return makeURLTestCancelledResult(p, label)
	}
	if err1 == nil && out1.LatencyMs > 0 {
		samples = append(samples, out1.LatencyMs)
		winningOut = out1
		probe.LogDebug("[quick] loc=%s target=%s mode=%s endpoint=%s outbound=%s result=%dms connect=%dms reused=%v http=%d status=ok",
			p.Name, logTarget, mode, out1.EndpointLabel, tag, out1.LatencyMs, out1.ConnectMs, out1.ConnectionReused, out1.HTTPStatus)
	} else {
		lastErr = err1
		code1 := classifyURLTestError(err1)
		probe.LogDebug("[quick] loc=%s target=%s mode=%s outbound=%s result=fail status=%s http=%d",
			p.Name, logTarget, mode, tag, code1, extractHTTPStatus(err1))
		// Single clean retry on transient timeout/reset/EOF (eliminates VPN-ON / burst handshake flake without slowing dead nodes)
		if (code1 == "timeout" || code1 == "eof_closed" || code1 == "reset_by_dpi") && opts.Retries > 0 && mode != probe.QuickModeAvailability && ctx.Err() == nil {
			retryTimer := time.NewTimer(150 * time.Millisecond)
			select {
			case <-ctx.Done():
				retryTimer.Stop()
				return makeURLTestCancelledResult(p, label)
			case <-retryTimer.C:
			}
			retryBudget := effTimeout
			if retryBudget < DefaultURLTestTimeout {
				retryBudget = DefaultURLTestTimeout
			}
			retryCtx, retryCancel := context.WithTimeout(ctx, retryBudget)
			outR, errR := runHTTPProbeOverDialer(retryCtx, dialFn, mode, customURL, providerEP, retryBudget)
			retryCancel()
			if ctx.Err() != nil {
				return makeURLTestCancelledResult(p, label)
			}
			if errR == nil && outR.LatencyMs > 0 {
				samples = append(samples, outR.LatencyMs)
				winningOut = outR
				lastErr = nil
				probe.LogDebug("[quick] loc=%s target=%s mode=%s endpoint=%s outbound=%s retry=1 result=%dms status=ok",
					p.Name, logTarget, mode, outR.EndpointLabel, tag, outR.LatencyMs)
			} else if errR != nil {
				lastErr = errR
			}
		}
	}

	// Pin additional samples strictly to the winning endpoint URL under the remaining profile deadline
	// so Smart Universal NEVER mixes latencies from two different endpoints!
	for len(samples) > 0 && len(samples) < targetProbes && samples[0] < 1200 {
		rem := time.Until(deadlineOr(profCtx, time.Now().Add(effTimeout)))
		if rem < 250*time.Millisecond || ctx.Err() != nil {
			break
		}
		var out2 httpProbeOutcome
		var err2 error
		if winningOut.EndpointURL != "" {
			if mode == probe.QuickModeSmartUniversal || mode == probe.QuickModeClashUnified || mode == probe.QuickModeCustomCF {
				out2, err2 = runWarmKeepAliveHTTPProbe(profCtx, dialFn, winningOut.EndpointURL, rem, winningOut.Expectation, "VALTIS/1.5 Probe", mode == probe.QuickModeCustomCF)
			} else {
				ms2, _, _, serr := runSingleHTTPProbe(profCtx, dialFn, winningOut.EndpointURL, rem, winningOut.Expectation)
				if serr == nil && ms2 > 0 {
					out2 = httpProbeOutcome{LatencyMs: ms2}
				} else {
					err2 = serr
				}
			}
		} else {
			out2, err2 = runHTTPProbeOverDialer(profCtx, dialFn, mode, customURL, providerEP, rem)
		}
		if ctx.Err() != nil {
			return makeURLTestCancelledResult(p, label)
		}
		if err2 == nil && out2.LatencyMs > 0 {
			samples = append(samples, out2.LatencyMs)
		} else {
			break
		}
	}

	if len(samples) == 0 {
		code := classifyURLTestError(lastErr)
		httpStatus := extractHTTPStatus(lastErr)
		status := probe.QuickStatusError
		if code == "timeout" {
			status = probe.QuickStatusTimeout
		}
		// Run physical-NIC TCP/TLS reachability check ONLY on ambiguous timeout errors in full ping modes
		// (skip in availability_only to stay strictly inside the 3.5s/4.5s budget, and strictly respect LockedIPs!).
		tcpOK := false
		if mode != probe.QuickModeAvailability && !opts.LockedIPs[p.ID] && code == "timeout" && ctx.Err() == nil && probe.ClassifyHost(p.Address) == probe.HostKindWAN {
			tcpOK, _ = probe.CheckDirectTCPReachable(ctx, p.Address, p.Port, extractProfileSNI(p), 1200*time.Millisecond)
		}
		eps := buildModeEndpoints(mode, customURL, providerEP)
		epLabel := "cloudflare"
		if len(eps) > 0 {
			epLabel = eps[0].label
		} else if mode == probe.QuickModeCustomCF {
			epLabel = "custom-cf"
		}
		probe.LogDebug("[quick] loc=%s final median=-1 jitter=0 outbound=%s tcp_fallback=%v status=%s http=%d err=%s",
			p.Name, tag, tcpOK, status, httpStatus, code)
		now := time.Now()
		return probe.QuickResult{
			LocationID:        p.ID,
			Name:              p.Name,
			Protocol:          p.Protocol,
			Target:            p.Address,
			Method:            probe.LayerProtocol,
			MethodLabel:       label,
			EndpointLabel:     epLabel,
			EndpointKey:       epKey,
			QuickMode:         string(mode),
			AvailabilityOnly:  mode == probe.QuickModeAvailability,
			OutboundUsed:      tag,
			TUNActive:         tunActive,
			OwnVPNActive:      opts.OwnVPNActive,
			ExternalTUNActive: tunActive,
			TCPFallbackOK:     tcpOK,
			LatencyMs:         -1,
			HTTPStatus:        httpStatus,
			Status:            status,
			HostKind:          probe.ClassifyHost(p.Address),
			CacheSource:       probe.CacheSourceLive,
			ErrorCode:         code,
			Timestamp:         now,
			TimestampUnixMs:   now.UnixMilli(),
		}
	}

	med := probe.MedianInt(samples)
	jit := probe.StdevInt(samples)
	if med < 1 {
		med = 1
	}
	status := probe.QuickStatusOK
	if mode != probe.QuickModeAvailability && med > probe.DegradedLatencyMs {
		status = probe.QuickStatusDegraded
	}
	probe.LogDebug("[quick] loc=%s final median=%dms connect=%dms reused=%v jitter=%dms endpoint=%s outbound=%s",
		p.Name, med, winningOut.ConnectMs, winningOut.ConnectionReused, jit, winningOut.EndpointLabel, tag)

	now := time.Now()
	res := probe.QuickResult{
		LocationID:        p.ID,
		Name:              p.Name,
		Protocol:          p.Protocol,
		Target:            p.Address,
		Method:            probe.LayerProtocol,
		MethodLabel:       label,
		EndpointLabel:     winningOut.EndpointLabel,
		EndpointKey:       epKey,
		QuickMode:         string(mode),
		AvailabilityOnly:  mode == probe.QuickModeAvailability,
		CloudflareColo:    winningOut.CloudflareColo,
		ExitIP:            winningOut.ExitIP,
		OutboundUsed:      tag,
		TUNActive:         tunActive,
		OwnVPNActive:      opts.OwnVPNActive,
		ExternalTUNActive: tunActive,
		Slow:              mode != probe.QuickModeAvailability && med >= probe.SlowLatencyThresholdMs,
		LatencyMs:         med,
		ConnectMs:         winningOut.ConnectMs,
		HTTPStatus:        winningOut.HTTPStatus,
		ConnectionReused:  winningOut.ConnectionReused,
		ResponseKind:      winningOut.ResponseKind,
		JitterMs:          jit,
		RawProbes:         samples,
		Status:            status,
		HostKind:          probe.ClassifyHost(p.Address),
		CacheSource:       probe.CacheSourceLive,
		Timestamp:         now,
		TimestampUnixMs:   now.UnixMilli(),
	}
	// Pin spike recheck strictly to the exact winning endpoint URL & measurement method (never switches endpoints!).
	return applySpikePolicy(ctx, res, opts.PrevLatencies[p.ID], opts, func(rctx context.Context) (int, bool) {
		if winningOut.EndpointURL != "" {
			if mode == probe.QuickModeClashUnified || mode == probe.QuickModeSmartUniversal || mode == probe.QuickModeCustomCF {
				rout, rerr := runWarmKeepAliveHTTPProbe(rctx, dialFn, winningOut.EndpointURL, effTimeout, winningOut.Expectation, "VALTIS/1.5 Recheck", mode == probe.QuickModeCustomCF)
				if rerr == nil && rout.LatencyMs > 0 {
					return rout.LatencyMs, true
				}
				return -1, false
			}
			rms, _, _, rerr := runSingleHTTPProbe(rctx, dialFn, winningOut.EndpointURL, effTimeout, winningOut.Expectation)
			if rerr == nil && rms > 0 {
				return rms, true
			}
			return -1, false
		}
		rout, rerr := runHTTPProbeOverDialer(rctx, dialFn, mode, customURL, providerEP, effTimeout)
		if rerr == nil && rout.LatencyMs > 0 {
			return rout.LatencyMs, true
		}
		return -1, false
	})
}

func makeURLTestErrorResult(p Profile, label, code string) probe.QuickResult {
	return probe.QuickResult{
		LocationID:  p.ID,
		Name:        p.Name,
		Protocol:    p.Protocol,
		Target:      p.Address,
		Method:      probe.LayerProtocol,
		MethodLabel: label,
		LatencyMs:   -1,
		Status:      probe.QuickStatusError,
		HostKind:    probe.ClassifyHost(p.Address),
		CacheSource: probe.CacheSourceLive,
		ErrorCode:   code,
		Timestamp:   time.Now(),
	}
}

func makeURLTestCancelledResult(p Profile, label string) probe.QuickResult {
	return probe.QuickResult{
		LocationID:  p.ID,
		Name:        p.Name,
		Protocol:    p.Protocol,
		Target:      p.Address,
		Method:      probe.LayerProtocol,
		MethodLabel: label,
		LatencyMs:   -1,
		Status:      probe.QuickStatusUnknown,
		HostKind:    probe.ClassifyHost(p.Address),
		CacheSource: probe.CacheSourceLive,
		ErrorCode:   "cancelled",
		Timestamp:   time.Now(),
	}
}

func isHardProtocolError(code string) bool {
	switch code {
	case "refused", "tls_handshake_fail", "config_invalid", "unsupported_transport", "xray_missing", "outbound_missing", "invalid_outbound_tag":
		return true
	default:
		return false
	}
}

func classifyURLTestError(err error) string {
	if err == nil {
		return "timeout"
	}
	var pe *httpProbeError
	if errors.As(err, &pe) && pe != nil && strings.TrimSpace(pe.Code) != "" {
		return pe.Code
	}
	// Unwrap *url.Error first so path segments like "/dns/204" in the URL never hijack error classification!
	inner := err
	var ue *url.Error
	if errors.As(err, &ue) && ue != nil && ue.Err != nil {
		inner = ue.Err
	}
	if errors.Is(inner, context.DeadlineExceeded) {
		return "timeout"
	}
	var dnsErr *net.DNSError
	if errors.As(inner, &dnsErr) {
		if dnsErr.IsTimeout {
			return "timeout"
		}
		return "dns_fail"
	}
	var netErr net.Error
	if errors.As(inner, &netErr) && netErr.Timeout() {
		return "timeout"
	}
	l := strings.ToLower(inner.Error())
	switch {
	case strings.Contains(l, "fakeip_dns_detected"):
		return "fakeip_dns_detected"
	case strings.Contains(l, "custom_url_missing"):
		return "custom_url_missing"
	case strings.Contains(l, "no such host"), strings.Contains(l, "server misbehaving"), strings.Contains(l, "lookup "):
		return "dns_fail"
	case strings.Contains(l, "v2ray-http-upgrade"), strings.Contains(l, "unexpected status"):
		return "unsupported_transport"
	case strings.Contains(l, "timeout"), strings.Contains(l, "deadline exceeded"):
		return "timeout"
	case strings.Contains(l, "refused"):
		return "refused"
	case strings.Contains(l, "reset"):
		return "reset_by_dpi"
	case strings.Contains(l, "tls"), strings.Contains(l, "handshake"), strings.Contains(l, "certificate"), strings.Contains(l, "reality"):
		return "tls_handshake_fail"
	case strings.Contains(l, "eof"):
		return "eof_closed"
	default:
		return "proxy_unreachable"
	}
}
