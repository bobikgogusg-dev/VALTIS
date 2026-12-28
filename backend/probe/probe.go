package probe

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

const (
	rollingWindowSize = 10
	graphWindow       = 5 * time.Minute
	maxGraphPoints    = 120
)

// GraphPoint stores one timestamped latency measurement for the 5-minute modal chart.
type GraphPoint struct {
	TimestampUnixMs int64     `json:"timestampUnixMs"`
	LatencyMs       int       `json:"latencyMs"`
	Layer           LayerName `json:"layer"`
	OK              bool      `json:"ok"`
}

// ProbeResult is the authoritative evaluation for one location (Quick TCP or Full 4-layer + optional Speed Test).
type ProbeResult struct {
	LocationID       string        `json:"locationId"`
	Name             string        `json:"name,omitempty"`
	Protocol         string        `json:"protocol"`
	Target           string        `json:"target,omitempty"`
	Mode             ProbeMode     `json:"mode,omitempty"`        // "quick" | "full" | "speed"
	QuickStatus      QuickStatus   `json:"quickStatus,omitempty"` // "ok" | "timeout" | "error" | "degraded" | "unknown"
	Layers            []LayerResult `json:"layers"`
	LatencyMs         int           `json:"latencyMs"`        // >=0 on ok (0 only when SubMs=true on loopback), -1 on timeout/error
	ConnectMs         int           `json:"connectMs,omitempty"`
	HTTPStatus        int           `json:"httpStatus,omitempty"`
	ConnectionReused  bool          `json:"connectionReused,omitempty"`
	ResponseKind      string        `json:"responseKind,omitempty"`
	LastGoodLatencyMs int           `json:"lastGoodLatencyMs,omitempty"` // Preserved positive latency across availability checks / transient timeouts
	SubMs             bool          `json:"subMs,omitempty"`             // true when real elapsed < 1ms
	JitterMs          int           `json:"jitterMs,omitempty"`
	RawProbes         []int         `json:"rawProbes,omitempty"`
	LatencyLayer      LayerName     `json:"latencyLayer"`            // Explicit layer that produced LatencyMs (never ambiguous!)
	MethodLabel       string        `json:"methodLabel,omitempty"`   // Human-readable probe method label (e.g. "Clash Unified · VLESS")
	EndpointLabel     string        `json:"endpointLabel,omitempty"` // Winning probe endpoint: "cloudflare" | "gstatic" | "trace" | "custom" | "owner"
	QuickMode             string        `json:"quickMode,omitempty"` // Active QuickPingMode ID
	AvailabilityOnly      bool          `json:"availabilityOnly,omitempty"`
	AvailabilityStatus    QuickStatus   `json:"availabilityStatus,omitempty"`
	AvailabilityLatencyMs int           `json:"availabilityLatencyMs,omitempty"`
	AvailabilityCheckedAt int64         `json:"availabilityCheckedAt,omitempty"`
	CloudflareColo        string        `json:"cloudflareColo,omitempty"`
	ExitIP            string        `json:"exitIp,omitempty"`
	SpikeDetected     bool          `json:"spikeDetected,omitempty"`
	SpikeRechecked    bool          `json:"spikeRechecked,omitempty"`
	SpikeRecovered    bool          `json:"spikeRecovered,omitempty"`
	SpikePrevMs       int           `json:"spikePrevMs,omitempty"`
	SpikePeakMs       int           `json:"spikePeakMs,omitempty"`
	SpikeDeltaMs      int           `json:"spikeDeltaMs,omitempty"`
	SpikeReason       string        `json:"spikeReason,omitempty"`
	OutboundUsed      string        `json:"outboundUsed,omitempty"`
	TUNActive         bool          `json:"tunActive,omitempty"`
	OwnVPNActive      bool          `json:"ownVpnActive,omitempty"`
	ExternalTUNActive bool          `json:"externalTunActive,omitempty"`
	TCPFallbackOK     bool          `json:"tcpFallbackOk,omitempty"`
	Slow              bool          `json:"slow,omitempty"`
	HostKind         HostKind      `json:"hostKind,omitempty"`
	Suspicious       bool          `json:"suspicious,omitempty"`
	CacheSource      CacheSource   `json:"cacheSource,omitempty"` // "live" | "bench" | "unknown"
	LocationAlive    bool          `json:"locationAlive"`         // Question B: TCP/TLS reachability
	ProtocolWorking  bool          `json:"protocolWorking"`       // Question C: Protocol handshake verified (only true after Full probe)
	ProtocolTested   bool          `json:"protocolTested"`        // True only when Full probe ran Protocol layer
	ProtocolDetail   string        `json:"protocolDetail"`
	Health           Health        `json:"health"`
	HealthReason     string        `json:"healthReason"`
	SuccessRatePct   float64       `json:"successRatePct"`
	ConsecutiveFails int           `json:"consecutiveFails"`
	AutoDisabled     bool          `json:"autoDisabled"`
	FromCache        bool          `json:"fromCache"`
	Timestamp        time.Time     `json:"timestamp"`
	TimestampUnixMs  int64         `json:"timestampUnixMs"`
	History          []GraphPoint  `json:"history,omitempty"`
}

type locationTracker struct {
	lastProbeAt      time.Time
	lastResult       *ProbeResult
	lastQuickResult  *ProbeResult
	lastFullResult   *ProbeResult
	recentOK         []bool // rolling last 10 runs
	consecutiveFails int
	graph            []GraphPoint
}

// IsNonTransportProbeError returns true for errors caused by probe configuration, test endpoint HTTP status,
// policy locks, SSRF blocks, or local DNS/FakeIP failures rather than a dead VPN server transport.
// Such errors MUST NOT increment consecutiveFails, set AutoDisabled, or wipe working servers out of autoswitch.
func IsNonTransportProbeError(code string) bool {
	c := strings.ToLower(strings.TrimSpace(code))
	if c == "" {
		return false
	}
	if strings.HasPrefix(c, "http_") || strings.HasPrefix(c, "ssrf_") || strings.HasPrefix(c, "dual_") {
		return true
	}
	switch c {
	case "custom_url_missing", "html_captive_portal", "body_too_large", "urltest_unsupported",
		"blocked_by_policy", "blocked_by_ip_policy", "profile_not_found", "fakeip_dns_detected", "dns_fail":
		return true
	default:
		return false
	}
}

// Orchestrator executes 5-layer probes with rate limiting (max 1/location/30s), caching (60s),
// rolling success rates, 5-minute latency history, and 3-RED auto-disable tracking.
type Orchestrator struct {
	mu          sync.Mutex
	settings    Settings
	hooks       LayerRunnerHooks
	aegisStepFn AegisStepProbeFunc
	trackers    map[string]*locationTracker
	nowFn       func() time.Time
}

// NewOrchestrator constructs a 5-layer Probe Orchestrator.
func NewOrchestrator(cfg Settings) *Orchestrator {
	cfg.Normalize()
	return &Orchestrator{
		settings: cfg,
		hooks:    defaultHooks(),
		trackers: make(map[string]*locationTracker),
		nowFn:    time.Now,
	}
}

// Settings returns active probe settings.
func (o *Orchestrator) Settings() Settings {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.settings
}

// UpdateSettings updates probe settings safely.
func (o *Orchestrator) UpdateSettings(next Settings) Settings {
	next.Normalize()
	o.mu.Lock()
	defer o.mu.Unlock()
	o.settings = next
	return o.settings
}

// SetHooks injects test hooks for deterministic unit/integration testing.
func (o *Orchestrator) SetHooks(h LayerRunnerHooks) {
	o.mu.Lock()
	defer o.mu.Unlock()
	def := defaultHooks()
	if h.ICMPEcho == nil {
		h.ICMPEcho = def.ICMPEcho
	}
	if h.TCPDial == nil {
		h.TCPDial = def.TCPDial
	}
	if h.TLSDial == nil {
		h.TLSDial = def.TLSDial
	}
	if h.ProtoRun == nil {
		h.ProtoRun = def.ProtoRun
	}
	if h.DataGet == nil {
		h.DataGet = def.DataGet
	}
	o.hooks = h
}

// SetAegisStepProbe injects a deterministic VALTIS-Aegis gear stepper for testing.
func (o *Orchestrator) SetAegisStepProbe(fn AegisStepProbeFunc) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.aegisStepFn = fn
}

// InvalidateAll clears all cached probe trackers (called on network change).
func (o *Orchestrator) InvalidateAll() {
	o.mu.Lock()
	o.trackers = make(map[string]*locationTracker)
	o.mu.Unlock()
}

// InvalidateLocation removes cached state for one location (called when profile/subscription changes).
func (o *Orchestrator) InvalidateLocation(locationID string) {
	o.mu.Lock()
	delete(o.trackers, locationID)
	o.mu.Unlock()
}

// GetResult returns the latest cached ProbeResult for locationID (nil if never probed).
func (o *Orchestrator) GetResult(locationID string) *ProbeResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	tr, ok := o.trackers[locationID]
	if !ok || tr.lastResult == nil {
		return nil
	}
	cp := cloneProbeResult(*tr.lastResult)
	return &cp
}

// AllResults returns a map of all cached ProbeResults keyed by LocationID.
func (o *Orchestrator) AllResults() map[string]ProbeResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := make(map[string]ProbeResult, len(o.trackers))
	for id, tr := range o.trackers {
		if tr.lastResult != nil {
			out[id] = cloneProbeResult(*tr.lastResult)
		}
	}
	return out
}

// ProbeLocation runs enabled layers for target while enforcing rate limit (max 1 probe/30s) and cache (60s).
// Pass bypassCache=true to refresh past cache TTL, though rate-limit still protects servers from spam clicks.
func (o *Orchestrator) ProbeLocation(ctx context.Context, target TargetSpec, bypassCache bool) ProbeResult {
	o.mu.Lock()
	now := o.nowFn()
	cfg := o.settings
	hooks := o.hooks
	aegisFn := o.aegisStepFn

	tr, ok := o.trackers[target.LocationID]
	if !ok {
		tr = &locationTracker{}
		o.trackers[target.LocationID] = tr
	}

	// Anti-spam protection: enforce rate limit (30s) unconditionally, and cache TTL (60s) unless bypassed.
	if tr.lastResult != nil {
		age := now.Sub(tr.lastProbeAt)
		rateWindow := time.Duration(cfg.RateLimitSec) * time.Second
		cacheWindow := time.Duration(cfg.CacheTTLSec) * time.Second
		if (rateWindow > 0 && age < rateWindow) || (!bypassCache && cacheWindow > 0 && age < cacheWindow) {
			cp := cloneProbeResult(*tr.lastResult)
			cp.FromCache = true
			o.mu.Unlock()
			return cp
		}
	}
	o.mu.Unlock()

	timeout := time.Duration(cfg.TimeoutMs) * time.Millisecond
	layers := make([]LayerResult, 0, 5)

	var icmpRes, tcpRes, tlsRes, protoRes, dataRes LayerResult
	hasTCP, hasTLS, hasProto := false, false, false

	// Layer 1: ICMP (optional; gracefully skipped on Windows without admin)
	if cfg.HasLayer(LayerBitICMP) {
		icmpRes = RunICMPLayer(target.Address, cfg.ProbesPerLayer, timeout, hooks.ICMPEcho)
		layers = append(layers, icmpRes)
	}

	// Layer 2: TCP handshake
	if cfg.HasLayer(LayerBitTCP) {
		tcpRes = RunTCPLayer(ctx, target.Address, target.Port, cfg.ProbesPerLayer, timeout, hooks.TCPDial)
		hasTCP = true
		layers = append(layers, tcpRes)
	}

	// Layer 3: TLS handshake (SNI from profile)
	if cfg.HasLayer(LayerBitTLS) {
		tlsRes = RunTLSLayer(ctx, target.Address, target.Port, target.SNI, cfg.ProbesPerLayer, timeout, hooks.TLSDial)
		hasTLS = true
		layers = append(layers, tlsRes)
	}

	// Layer 4: Protocol handshake (VALTIS-Aegis adaptive 5-gear ladder / AnyTLS / custom / compat)
	if cfg.HasLayer(LayerBitProtocol) {
		protoRes = runProtocolLayerWithHook(ctx, target, timeout, cfg.Seed, hooks.ProtoRun, aegisFn)
		hasProto = true
		layers = append(layers, protoRes)
	}

	// Layer 5: Data probe (100 KB download)
	if cfg.HasLayer(LayerBitData) {
		dataURL := firstNonEmpty(target.DataURL, cfg.ProviderEndpoint)
		dataRes = RunDataLayer(ctx, dataURL, cfg.DataProbeKB, timeout*2, hooks.DataGet)
		layers = append(layers, dataRes)
	}

	// Separate Answers to A (Latency + explicit layer), B (Location Alive), C (Protocol Working)
	locationAlive := (hasTCP && tcpRes.Success) || (hasTLS && tlsRes.Success) || (hasProto && protoRes.Success)
	protocolWorking := hasProto && protoRes.Success
	if !hasProto {
		// If protocol layer was explicitly disabled by user/provider bitmask, fall back to TLS/TCP workability
		protocolWorking = locationAlive
	}

	latencyMs := -1
	var latencyLayer LayerName
	switch {
	case hasProto && protoRes.Success && protoRes.LatencyMs >= 0:
		latencyMs = protoRes.LatencyMs
		latencyLayer = LayerProtocol
	case hasTLS && tlsRes.Success && tlsRes.LatencyMs >= 0:
		latencyMs = tlsRes.LatencyMs
		latencyLayer = LayerTLS
	case hasTCP && tcpRes.Success && tcpRes.LatencyMs >= 0:
		latencyMs = tcpRes.LatencyMs
		latencyLayer = LayerTCP
	case !icmpRes.Skipped && icmpRes.Success && icmpRes.LatencyMs >= 0:
		latencyMs = icmpRes.LatencyMs
		latencyLayer = LayerICMP
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	tr = o.trackers[target.LocationID]
	if tr == nil {
		tr = &locationTracker{}
		o.trackers[target.LocationID] = tr
	}

	// Update rolling last-10 success window and consecutive RED counter
	tr.recentOK = append(tr.recentOK, protocolWorking)
	if len(tr.recentOK) > rollingWindowSize {
		tr.recentOK = tr.recentOK[len(tr.recentOK)-rollingWindowSize:]
	}
	okCnt := 0
	for _, b := range tr.recentOK {
		if b {
			okCnt++
		}
	}
	successRatePct := round2(float64(okCnt) / float64(len(tr.recentOK)) * 100.0)

	// Only increment consecutiveFails on an actual protocol failure; a working probe always resets it to 0
	// (prevents FAIL -> OK -> OK from hitting AutoDisabled while rolling successRate is still climbing past 70%).
	if !protocolWorking {
		tr.consecutiveFails++
	} else {
		tr.consecutiveFails = 0
	}
	health, reason := Score(protocolWorking, latencyMs, successRatePct, tr.consecutiveFails)

	// Record 5-minute latency graph history
	cutoff := now.Add(-graphWindow).UnixMilli()
	pruned := tr.graph[:0]
	for _, gp := range tr.graph {
		if gp.TimestampUnixMs >= cutoff {
			pruned = append(pruned, gp)
		}
	}
	pruned = append(pruned, GraphPoint{
		TimestampUnixMs: now.UnixMilli(),
		LatencyMs:       latencyMs,
		Layer:           latencyLayer,
		OK:              protocolWorking,
	})
	if len(pruned) > maxGraphPoints {
		pruned = pruned[len(pruned)-maxGraphPoints:]
	}
	tr.graph = pruned

	result := ProbeResult{
		LocationID:       target.LocationID,
		Name:             target.Name,
		Protocol:         target.Protocol,
		Mode:             ModeFull,
		QuickStatus:      quickStatusFromAlive(locationAlive),
		Layers:           layers,
		LatencyMs:        latencyMs,
		LatencyLayer:     latencyLayer,
		HostKind:         ClassifyHost(target.Address),
		CacheSource:      CacheSourceLive,
		LocationAlive:    locationAlive,
		ProtocolWorking:  protocolWorking,
		ProtocolTested:   hasProto,
		ProtocolDetail:   firstNonEmpty(protoRes.Detail, protoRes.ErrorMsg),
		Health:           health,
		HealthReason:     reason,
		SuccessRatePct:   successRatePct,
		ConsecutiveFails: tr.consecutiveFails,
		AutoDisabled:     cfg.AutoDisableDead && tr.consecutiveFails >= 3,
		FromCache:        false,
		Timestamp:        now,
		TimestampUnixMs:  now.UnixMilli(),
		History:          append([]GraphPoint(nil), tr.graph...),
	}
	tr.lastProbeAt = now
	cpStored := cloneProbeResult(result)
	tr.lastResult = &cpStored
	return result
}

// ProbeAll tests all targets concurrently with bounded parallelism and invokes optional progress callback.
func (o *Orchestrator) ProbeAll(ctx context.Context, targets []TargetSpec, bypassCache bool, onProgress func(done, total int, res ProbeResult)) []ProbeResult {
	total := len(targets)
	results := make([]ProbeResult, total)
	if total == 0 {
		return results
	}

	sem := make(chan struct{}, 6)
	var wg sync.WaitGroup
	var doneMu sync.Mutex
	doneCount := 0

	for i, t := range targets {
		wg.Add(1)
		go func(idx int, spec TargetSpec) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r := o.ProbeLocation(ctx, spec, bypassCache)
			results[idx] = r
			if onProgress != nil {
				doneMu.Lock()
				doneCount++
				cur := doneCount
				doneMu.Unlock()
				onProgress(cur, total, r)
			}
		}(i, t)
	}
	wg.Wait()
	return results
}

func cloneProbeResult(r ProbeResult) ProbeResult {
	cp := r
	cp.Layers = make([]LayerResult, len(r.Layers))
	for i, l := range r.Layers {
		lcp := l
		lcp.Probes = append([]int(nil), l.Probes...)
		cp.Layers[i] = lcp
	}
	cp.RawProbes = append([]int(nil), r.RawProbes...)
	cp.History = append([]GraphPoint(nil), r.History...)
	return cp
}

func runProtocolLayerWithHook(
	ctx context.Context,
	target TargetSpec,
	timeout time.Duration,
	seed int64,
	protoHook func(context.Context, TargetSpec, time.Duration, int64) LayerResult,
	aegisFn AegisStepProbeFunc,
) LayerResult {
	if (strings.EqualFold(target.Protocol, "valtis-aegis") || strings.EqualFold(target.Protocol, "aegis")) && aegisFn != nil {
		return probeAegisLadder(ctx, target, timeout, seed, aegisFn)
	}
	if protoHook == nil {
		protoHook = runProtocolHandshakeLayer
	}
	return protoHook(ctx, target, timeout, seed)
}

func quickStatusFromAlive(alive bool) QuickStatus {
	if alive {
		return QuickStatusOK
	}
	return QuickStatusTimeout
}

// RecordQuickResult stores a fast TCP-only quick ping without claiming Protocol verification.
// Cancelled probes (QuickStatusUnknown) are never treated as failures.
func (o *Orchestrator) RecordQuickResult(qr QuickResult) ProbeResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := qr.Timestamp
	if now.IsZero() {
		now = o.nowFn()
	}
	tr, ok := o.trackers[qr.LocationID]
	if !ok {
		tr = &locationTracker{}
		o.trackers[qr.LocationID] = tr
	}

	// If cancelled/unknown, preserve existing measured result intact (never wipe prior good ping!).
	if qr.Status == QuickStatusUnknown {
		if tr.lastResult != nil {
			return cloneProbeResult(*tr.lastResult)
		}
		res := ProbeResult{
			LocationID:      qr.LocationID,
			Name:            qr.Name,
			Protocol:        qr.Protocol,
			Target:          qr.Target,
			Mode:            ModeQuick,
			QuickStatus:     QuickStatusUnknown,
			LatencyMs:       -1,
			LatencyLayer:    firstLayerNonEmpty(qr.Method, LayerTCP),
			HostKind:        qr.HostKind,
			CacheSource:     firstCacheSource(qr.CacheSource, CacheSourceLive),
			LocationAlive:   false,
			ProtocolTested:  false,
			ProtocolWorking: false,
			Timestamp:       now,
			TimestampUnixMs: now.UnixMilli(),
		}
		cp := cloneProbeResult(res)
		tr.lastResult = &cp
		return res
	}

	isAlive := (qr.Status == QuickStatusOK || qr.Status == QuickStatusDegraded) && qr.LatencyMs >= 0
	method := firstLayerNonEmpty(qr.Method, LayerTCP)
	layerLatency := qr.LatencyMs
	if !isAlive {
		layerLatency = -1
	}

	methodLabel := strings.TrimSpace(qr.MethodLabel)
	if methodLabel == "" {
		if method == LayerProtocol {
			methodLabel = "URLTest"
		} else {
			methodLabel = string(method)
		}
	}

	tcpLayer := LayerResult{
		Layer:     method,
		Success:   isAlive,
		LatencyMs: layerLatency,
		JitterMs:  qr.JitterMs,
		Probes:    append([]int(nil), qr.RawProbes...),
		ErrorCode: qr.ErrorCode,
	}
	if tcpLayer.Success {
		if method == LayerProtocol {
			tcpLayer.Detail = fmt.Sprintf("%s (%d probes)", methodLabel, max(1, len(qr.RawProbes)))
		} else {
			tcpLayer.Detail = fmt.Sprintf("quick %s median (%d probes)", method, len(qr.RawProbes))
		}
	}

	isProtoURLTest := method == LayerProtocol
	isEndpointOrPolicyErr := !isAlive && IsNonTransportProbeError(qr.ErrorCode)
	resHealth := Health("")
	resReason := firstNonEmpty(qr.ErrorCode, "")
	resAutoDisabled := false
	resProtoDetail := ""
	resLocationAlive := isAlive
	resQuickStatus := qr.Status
	lastGoodMs := 0
	var prevRealQuick *ProbeResult
	if tr.lastQuickResult != nil && !tr.lastQuickResult.AvailabilityOnly &&
		tr.lastQuickResult.LatencyMs > 0 &&
		(tr.lastQuickResult.QuickStatus == QuickStatusOK || tr.lastQuickResult.QuickStatus == QuickStatusDegraded || tr.lastQuickResult.ProtocolWorking) {
		prevRealQuick = tr.lastQuickResult
	}
	if tr.lastResult != nil {
		if tr.lastResult.LastGoodLatencyMs > 0 {
			lastGoodMs = tr.lastResult.LastGoodLatencyMs
		} else if tr.lastResult.LatencyMs > 0 && !tr.lastResult.AvailabilityOnly &&
			(tr.lastResult.QuickStatus == QuickStatusOK || tr.lastResult.QuickStatus == QuickStatusDegraded || tr.lastResult.ProtocolWorking) {
			lastGoodMs = tr.lastResult.LatencyMs
		}
	}
	if prevRealQuick != nil && prevRealQuick.LatencyMs > 0 && lastGoodMs <= 0 {
		lastGoodMs = prevRealQuick.LatencyMs
	}
	if isAlive && layerLatency > 0 && !qr.AvailabilityOnly && isProtoURLTest {
		lastGoodMs = layerLatency
	}

	if isProtoURLTest {
		if isAlive {
			if !qr.FromCache {
				tr.consecutiveFails = 0
			}
			resProtoDetail = methodLabel + " OK"
			if qr.EndpointLabel != "" {
				resProtoDetail = fmt.Sprintf("%s (%s) OK", methodLabel, qr.EndpointLabel)
			}
			if layerLatency >= 0 && layerLatency < 250 {
				resHealth = HealthGreen
				resReason = "proxy ok"
			} else if layerLatency >= SlowLatencyThresholdMs {
				resHealth = HealthYellow
				resReason = "slow proxy latency"
			} else {
				resHealth = HealthYellow
				resReason = "high proxy latency"
			}
		} else if qr.Status != QuickStatusUnknown {
			// Cache reads AND endpoint/policy/config errors MUST NEVER increment consecutiveFails or auto-disable working servers!
			if !qr.FromCache && !isEndpointOrPolicyErr {
				tr.consecutiveFails++
			}
			if isEndpointOrPolicyErr {
				resLocationAlive = false
				resQuickStatus = qr.Status
				resProtoDetail = firstNonEmpty(qr.ErrorCode, "probe endpoint error")
				resHealth = HealthYellow
				resReason = firstNonEmpty(qr.ErrorCode, "probe_endpoint_error")
				resAutoDisabled = false
			} else if qr.TCPFallbackOK {
				// TCP port answered, but actual proxy URLTest failed -> NEVER mark as working/alive!
				resLocationAlive = false
				resQuickStatus = qr.Status
				resProtoDetail = "TCP порт открыт, но прокси не ответил (таймаут)"
				if qr.ErrorCode != "" && qr.ErrorCode != "timeout" {
					resProtoDetail = fmt.Sprintf("TCP порт открыт, ошибка прокси: %s", qr.ErrorCode)
				}
				resHealth = HealthRed
				resReason = firstNonEmpty(qr.ErrorCode, "timeout")
				resAutoDisabled = false
			} else {
				resProtoDetail = firstNonEmpty(qr.ErrorCode, "proxy failed")
				resHealth = HealthRed
				resReason = firstNonEmpty(qr.ErrorCode, "proxy unreachable")
				resAutoDisabled = o.settings.AutoDisableDead && tr.consecutiveFails >= 3
			}
		}
	}

	tsUnixMs := qr.TimestampUnixMs
	if tsUnixMs <= 0 {
		tsUnixMs = now.UnixMilli()
	}

	// Availability check preserves previously verified real Quick URLTest latency (and autoswitch health on transient availability timeout)
	// while storing dedicated AvailabilityStatus / AvailabilityLatencyMs / AvailabilityCheckedAt fields.
	effectiveLatency := layerLatency
	availStatus := QuickStatus("")
	availLatency := 0
	availCheckedAt := int64(0)
	if qr.AvailabilityOnly {
		availStatus = qr.Status
		availLatency = qr.LatencyMs
		availCheckedAt = tsUnixMs
		if prevRealQuick != nil && prevRealQuick.LatencyMs > 0 {
			if isAlive {
				// Keep the verified Quick URLTest latency (e.g. 58ms) instead of replacing it with slower Availability RTT (e.g. 420ms)!
				effectiveLatency = prevRealQuick.LatencyMs
				if effectiveLatency < 250 {
					resHealth = HealthGreen
				}
			} else if qr.Status == QuickStatusTimeout && !isEndpointOrPolicyErr {
				// Transient Availability timeout keeps LastGoodLatencyMs and does NOT auto-disable the node.
				resAutoDisabled = false
			}
		}
	}

	res := ProbeResult{
		LocationID:            qr.LocationID,
		Name:                  qr.Name,
		Protocol:              qr.Protocol,
		Target:                qr.Target,
		Mode:                  ModeQuick,
		QuickStatus:           resQuickStatus,
		Layers:                []LayerResult{tcpLayer},
		LatencyMs:             effectiveLatency,
		ConnectMs:             qr.ConnectMs,
		HTTPStatus:            qr.HTTPStatus,
		ConnectionReused:      qr.ConnectionReused,
		ResponseKind:          qr.ResponseKind,
		LastGoodLatencyMs:     lastGoodMs,
		SubMs:                 qr.SubMs && isAlive,
		JitterMs:              qr.JitterMs,
		RawProbes:             append([]int(nil), qr.RawProbes...),
		LatencyLayer:          method,
		MethodLabel:           methodLabel,
		EndpointLabel:         qr.EndpointLabel,
		QuickMode:             qr.QuickMode,
		AvailabilityOnly:      qr.AvailabilityOnly,
		AvailabilityStatus:    availStatus,
		AvailabilityLatencyMs: availLatency,
		AvailabilityCheckedAt: availCheckedAt,
		CloudflareColo:        qr.CloudflareColo,
		ExitIP:                qr.ExitIP,
		SpikeDetected:         qr.SpikeDetected,
		SpikeRechecked:        qr.SpikeRechecked,
		SpikeRecovered:        qr.SpikeRecovered,
		SpikePrevMs:           qr.SpikePrevMs,
		SpikePeakMs:           qr.SpikePeakMs,
		SpikeDeltaMs:          qr.SpikeDeltaMs,
		SpikeReason:           qr.SpikeReason,
		OutboundUsed:          qr.OutboundUsed,
		TUNActive:             qr.TUNActive,
		OwnVPNActive:          qr.OwnVPNActive,
		ExternalTUNActive:     qr.ExternalTUNActive,
		TCPFallbackOK:         qr.TCPFallbackOK,
		Slow:                  qr.Slow || (isAlive && effectiveLatency >= SlowLatencyThresholdMs),
		HostKind:              qr.HostKind,
		Suspicious:            qr.Suspicious,
		CacheSource:           firstCacheSource(qr.CacheSource, CacheSourceLive),
		LocationAlive:         resLocationAlive,
		ProtocolTested:        isProtoURLTest && qr.Status != QuickStatusUnknown,
		ProtocolWorking:       isProtoURLTest && isAlive,
		ProtocolDetail:        resProtoDetail,
		Health:                resHealth,
		HealthReason:          resReason,
		ConsecutiveFails:      tr.consecutiveFails,
		AutoDisabled:          resAutoDisabled,
		FromCache:             qr.FromCache,
		Timestamp:             now,
		TimestampUnixMs:       tsUnixMs,
		History:               append([]GraphPoint(nil), tr.graph...),
	}

	// Preserve prior Full probe protocol layers/health ONLY for bare background TCP pings when the user
	// has NOT explicitly selected tcp_only / protocol_handshake quick mode.
	explicitLightMode := qr.QuickMode == string(QuickModeTCPOnly) || qr.QuickMode == string(QuickModeProtoHandshake)
	if !isProtoURLTest && !explicitLightMode && tr.lastResult != nil && tr.lastResult.ProtocolTested {
		prev := cloneProbeResult(*tr.lastResult)
		prev.QuickStatus = qr.Status
		prev.FromCache = qr.FromCache
		prev.HostKind = qr.HostKind
		prev.Suspicious = qr.Suspicious
		prev.SpikeDetected = qr.SpikeDetected
		prev.SpikeRechecked = qr.SpikeRechecked
		prev.SpikeRecovered = qr.SpikeRecovered
		prev.SpikePrevMs = qr.SpikePrevMs
		prev.SpikePeakMs = qr.SpikePeakMs
		prev.SpikeDeltaMs = qr.SpikeDeltaMs
		prev.SpikeReason = qr.SpikeReason
		prev.CacheSource = firstCacheSource(qr.CacheSource, CacheSourceLive)
		prev.Timestamp = now
		prev.TimestampUnixMs = now.UnixMilli()
		if isAlive && prev.LatencyLayer == LayerTCP {
			prev.LatencyMs = layerLatency
			prev.SubMs = qr.SubMs
			prev.JitterMs = qr.JitterMs
			prev.RawProbes = append([]int(nil), qr.RawProbes...)
		}
		tr.lastResult = &prev
		return cloneProbeResult(prev)
	}

	cp := cloneProbeResult(res)
	if !qr.AvailabilityOnly && !isEndpointOrPolicyErr {
		qcp := cloneProbeResult(res)
		tr.lastQuickResult = &qcp
	}
	tr.lastResult = &cp
	return res
}

func firstLayerNonEmpty(a, b LayerName) LayerName {
	if a != "" {
		return a
	}
	return b
}

func firstCacheSource(a, b CacheSource) CacheSource {
	if a != "" {
		return a
	}
	return b
}

// RecordFullLayers evaluates streamed FullProber layers using the authoritative scoring/history rules.
func (o *Orchestrator) RecordFullLayers(target TargetSpec, layers []LayerResult) ProbeResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.nowFn()
	cfg := o.settings
	tr, ok := o.trackers[target.LocationID]
	if !ok {
		tr = &locationTracker{}
		o.trackers[target.LocationID] = tr
	}

	// Cache hit from FullProber MUST NEVER re-increment consecutiveFails, skew successRatePct, or append duplicate graph points!
	fromCache := len(layers) > 0 && layers[0].FromCache
	if fromCache && tr.lastFullResult != nil {
		if tr.lastResult != nil {
			out := cloneProbeResult(*tr.lastResult)
			out.FromCache = true
			return out
		}
		out := cloneProbeResult(*tr.lastFullResult)
		out.FromCache = true
		return out
	}

	var icmpRes, tcpRes, tlsRes, protoRes LayerResult
	hasTCP, hasTLS, hasProto := false, false, false
	for _, l := range layers {
		switch l.Layer {
		case LayerICMP:
			icmpRes = l
		case LayerTCP:
			tcpRes = l
			hasTCP = true
		case LayerTLS:
			tlsRes = l
			hasTLS = true
		case LayerProtocol:
			protoRes = l
			hasProto = true
		}
	}

	// Preserve previously completed explicit Speed Test (LayerData) if present.
	mergedLayers := make([]LayerResult, 0, len(layers)+1)
	mergedLayers = append(mergedLayers, layers...)
	if tr.lastResult != nil {
		for _, prevL := range tr.lastResult.Layers {
			if prevL.Layer == LayerData {
				mergedLayers = append(mergedLayers, prevL)
				break
			}
		}
	}

	locationAlive := (hasTCP && tcpRes.Success) || (hasTLS && tlsRes.Success) || (hasProto && protoRes.Success)
	protocolWorking := hasProto && protoRes.Success

	latencyMs := -1
	var latencyLayer LayerName
	switch {
	case hasProto && protoRes.Success && protoRes.LatencyMs >= 0:
		latencyMs = protoRes.LatencyMs
		latencyLayer = LayerProtocol
	case hasTLS && tlsRes.Success && tlsRes.LatencyMs >= 0:
		latencyMs = tlsRes.LatencyMs
		latencyLayer = LayerTLS
	case hasTCP && tcpRes.Success && tcpRes.LatencyMs >= 0:
		latencyMs = tcpRes.LatencyMs
		latencyLayer = LayerTCP
	case !icmpRes.Skipped && icmpRes.Success && icmpRes.LatencyMs >= 0:
		latencyMs = icmpRes.LatencyMs
		latencyLayer = LayerICMP
	}

	hasWorkingQuick := tr.lastQuickResult != nil &&
		tr.lastQuickResult.Mode == ModeQuick &&
		tr.lastQuickResult.ProtocolWorking &&
		tr.lastQuickResult.LatencyMs > 0

	if !fromCache {
		tr.recentOK = append(tr.recentOK, protocolWorking || hasWorkingQuick)
		if len(tr.recentOK) > rollingWindowSize {
			tr.recentOK = tr.recentOK[len(tr.recentOK)-rollingWindowSize:]
		}
		if !protocolWorking && !hasWorkingQuick {
			tr.consecutiveFails++
		} else {
			tr.consecutiveFails = 0
		}
	}
	okCnt := 0
	for _, b := range tr.recentOK {
		if b {
			okCnt++
		}
	}
	successRatePct := 0.0
	if len(tr.recentOK) > 0 {
		successRatePct = round2(float64(okCnt) / float64(len(tr.recentOK)) * 100.0)
	}
	health, reason := Score(protocolWorking, latencyMs, successRatePct, tr.consecutiveFails)

	if !fromCache {
		cutoff := now.Add(-graphWindow).UnixMilli()
		pruned := tr.graph[:0]
		for _, gp := range tr.graph {
			if gp.TimestampUnixMs >= cutoff {
				pruned = append(pruned, gp)
			}
		}
		pruned = append(pruned, GraphPoint{
			TimestampUnixMs: now.UnixMilli(),
			LatencyMs:       latencyMs,
			Layer:           latencyLayer,
			OK:              protocolWorking,
		})
		if len(pruned) > maxGraphPoints {
			pruned = pruned[len(pruned)-maxGraphPoints:]
		}
		tr.graph = pruned
	}

	fullMethodLabel := string(latencyLayer)
	if latencyLayer == LayerProtocol && strings.TrimSpace(protoRes.Detail) != "" {
		fullMethodLabel = protoRes.Detail
	}
	lastGoodMs := 0
	if tr.lastResult != nil {
		if tr.lastResult.LastGoodLatencyMs > 0 {
			lastGoodMs = tr.lastResult.LastGoodLatencyMs
		} else if tr.lastResult.LatencyMs > 0 && !tr.lastResult.AvailabilityOnly &&
			(tr.lastResult.QuickStatus == QuickStatusOK || tr.lastResult.QuickStatus == QuickStatusDegraded || tr.lastResult.ProtocolWorking) {
			lastGoodMs = tr.lastResult.LatencyMs
		}
	}
	if hasWorkingQuick && lastGoodMs <= 0 {
		lastGoodMs = tr.lastQuickResult.LatencyMs
	}
	result := ProbeResult{
		LocationID:        target.LocationID,
		Name:              target.Name,
		Protocol:          target.Protocol,
		Mode:              ModeFull,
		QuickStatus:       quickStatusFromAlive(locationAlive),
		Layers:            mergedLayers,
		LatencyMs:         latencyMs,
		LastGoodLatencyMs: lastGoodMs,
		LatencyLayer:      latencyLayer,
		MethodLabel:       fullMethodLabel,
		HostKind:          ClassifyHost(target.Address),
		CacheSource:       CacheSourceLive,
		LocationAlive:     locationAlive,
		ProtocolWorking:   protocolWorking,
		ProtocolTested:    hasProto,
		ProtocolDetail:    firstNonEmpty(protoRes.Detail, protoRes.ErrorMsg),
		Health:            health,
		HealthReason:      reason,
		SuccessRatePct:    successRatePct,
		ConsecutiveFails:  tr.consecutiveFails,
		AutoDisabled:      cfg.AutoDisableDead && tr.consecutiveFails >= 3,
		FromCache:         fromCache,
		Timestamp:         now,
		TimestampUnixMs:   now.UnixMilli(),
		History:           append([]GraphPoint(nil), tr.graph...),
	}
	tr.lastProbeAt = now
	fcp := cloneProbeResult(result)
	tr.lastFullResult = &fcp

	// If the server ALREADY passed a real Quick URLTest through its VPN tunnel, NEVER let a direct-TLS/handshake
	// Full Probe failure clobber the working Quick latency/health in tr.lastResult (e.g. REALITY/DPI direct-TLS block)!
	// Attach Full Probe's diagnostic layers, success rate, and 5-min history onto the working Quick result instead.
	if hasWorkingQuick && !protocolWorking {
		merged := cloneProbeResult(*tr.lastQuickResult)
		merged.Layers = mergedLayers
		merged.History = append([]GraphPoint(nil), tr.graph...)
		merged.SuccessRatePct = successRatePct
		merged.FromCache = fromCache
		merged.Timestamp = now
		merged.TimestampUnixMs = now.UnixMilli()
		tr.lastResult = &merged
		return cloneProbeResult(merged)
	}

	cp := cloneProbeResult(result)
	tr.lastResult = &cp
	return result
}

// MergeDataLayer attaches an explicit on-demand Speed Test result onto a location's ProbeResult.
func (o *Orchestrator) MergeDataLayer(target TargetSpec, dataRes LayerResult) ProbeResult {
	o.mu.Lock()
	defer o.mu.Unlock()
	now := o.nowFn()
	tr, ok := o.trackers[target.LocationID]
	if !ok {
		tr = &locationTracker{}
		o.trackers[target.LocationID] = tr
	}
	var res ProbeResult
	if tr.lastResult != nil {
		res = cloneProbeResult(*tr.lastResult)
	} else {
		res = ProbeResult{
			LocationID:      target.LocationID,
			Name:            target.Name,
			Protocol:        target.Protocol,
			Mode:            ModeSpeed,
			Timestamp:       now,
			TimestampUnixMs: now.UnixMilli(),
		}
	}
	replaced := false
	for i := range res.Layers {
		if res.Layers[i].Layer == LayerData {
			res.Layers[i] = dataRes
			replaced = true
			break
		}
	}
	if !replaced {
		res.Layers = append(res.Layers, dataRes)
	}
	cp := cloneProbeResult(res)
	tr.lastResult = &cp
	return res
}
