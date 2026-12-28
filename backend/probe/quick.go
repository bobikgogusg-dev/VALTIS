package probe

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/semaphore"
)

const (
	DefaultQuickConcurrency = 8
	MaxQuickConcurrency     = 8
	DefaultQuickTimeout     = 3000 * time.Millisecond
	DefaultQuickCacheTTL    = 15 * time.Second
	DefaultQuickProbes      = 3
	DegradedLatencyMs       = 5000
	SlowLatencyThresholdMs  = 1000
)

// QuickStatus classifies a quick ping result cleanly (timeout/error NEVER produce 0ms).
type QuickStatus string

const (
	QuickStatusOK       QuickStatus = "ok"
	QuickStatusTimeout  QuickStatus = "timeout"
	QuickStatusError    QuickStatus = "error"
	QuickStatusDegraded QuickStatus = "degraded"
	QuickStatusUnknown  QuickStatus = "unknown"
)

// QuickResult is a streamed median-of-3 protocol/URLTest/TCP measurement.
type QuickResult struct {
	LocationID  string      `json:"locationId"`
	Name        string      `json:"name,omitempty"`
	Protocol    string      `json:"protocol,omitempty"`
	Target      string      `json:"target,omitempty"`
	Method        LayerName   `json:"method,omitempty"`        // LayerProtocol for URLTest/VALTIS handshake, LayerTCP/LayerTLS for fallback
	MethodLabel   string      `json:"methodLabel,omitempty"`   // Explicit human method label, e.g. "URLTest via VLESS"
	EndpointLabel    string      `json:"endpointLabel,omitempty"`    // Winning probe endpoint: "cloudflare" | "gstatic" | "trace" | "custom" | "provider"
	EndpointKey      string      `json:"endpointKey,omitempty"`      // Canonical mode+endpoint fingerprint for exact cache invalidation
	QuickMode        string      `json:"quickMode,omitempty"`        // Selected QuickPingMode ID
	AvailabilityOnly bool        `json:"availabilityOnly,omitempty"` // True when run in fast Pass/Fail availability mode
	CloudflareColo   string      `json:"cloudflareColo,omitempty"`   // Cloudflare edge POP (e.g. FRA, AMS, HEL) in trace mode
	ExitIP           string      `json:"exitIp,omitempty"`           // Real exit IP parsed from trace mode (when available)
	SpikeDetected    bool        `json:"spikeDetected,omitempty"`    // True if a ping spike was detected vs baseline or jitter
	SpikeRechecked   bool        `json:"spikeRechecked,omitempty"`   // True if an automatic confirmation recheck ran
	SpikeRecovered   bool        `json:"spikeRecovered,omitempty"`   // True if recheck smoothed a transient spike back to baseline
	SpikePrevMs      int         `json:"spikePrevMs,omitempty"`      // Previous baseline latency before jump
	SpikePeakMs      int         `json:"spikePeakMs,omitempty"`      // Peak latency seen during the spike
	SpikeDeltaMs     int         `json:"spikeDeltaMs,omitempty"`     // Positive latency jump in ms
	SpikeReason      string      `json:"spikeReason,omitempty"`      // Human-readable spike/recheck summary
	OutboundUsed      string      `json:"outboundUsed,omitempty"`      // Explicit outbound tag exercised by URLTest (never "direct")
	TUNActive         bool        `json:"tunActive,omitempty"`         // True if an external TUN adapter (e.g. happ-xray) with active route was detected
	OwnVPNActive      bool        `json:"ownVpnActive,omitempty"`      // True if VALTIS itself was connected during probe
	ExternalTUNActive bool        `json:"externalTunActive,omitempty"` // True strictly for external VPN TUN route (never VALTIS own VPN)
	TCPFallbackOK     bool        `json:"tcpFallbackOk,omitempty"`     // True if URLTest failed but physical-NIC TCP/TLS succeeded (degraded, not dead)
	Slow              bool        `json:"slow,omitempty"`              // True when latency >= 1000ms (e.g. Japan/distant relay)
	LatencyMs         int         `json:"latencyMs"`                   // >=0 on ok (0 only when SubMs=true on loopback), -1 on timeout/error/unknown
	ConnectMs         int         `json:"connectMs,omitempty"`         // Cold 1st-request connect+TLS+HTTP time in warm keep-alive modes
	HTTPStatus        int         `json:"httpStatus,omitempty"`        // Actual HTTP status code returned by probe target (204, 200, 403, 302, etc.)
	ConnectionReused  bool        `json:"connectionReused,omitempty"`  // Verified via httptrace GotConnInfo.Reused in warm keep-alive modes
	ResponseKind      string      `json:"responseKind,omitempty"`      // "keepalive_204" | "http_204" | "http_200" | "https_trace" | "tls_handshake" | "tcp_port" | "quic_udp"
	SubMs             bool        `json:"subMs,omitempty"`             // true when real elapsed < 1ms
	JitterMs          int         `json:"jitterMs,omitempty"`
	RawProbes         []int       `json:"rawProbes,omitempty"`
	Status            QuickStatus `json:"status"`
	HostKind          HostKind    `json:"hostKind,omitempty"`    // "loopback" | "lan" | "wan"
	Suspicious        bool        `json:"suspicious,omitempty"`  // true if external WAN IP returned <1ms TCP SYN-ACK
	CacheSource       CacheSource `json:"cacheSource,omitempty"` // "live" | "bench" | "unknown"
	ErrorCode         string      `json:"errorCode,omitempty"`
	FromCache         bool        `json:"fromCache"`
	Timestamp         time.Time   `json:"timestamp"`
	TimestampUnixMs   int64       `json:"timestampUnixMs,omitempty"`
}

type quickCacheEntry struct {
	res       QuickResult
	expiresAt time.Time
}

// QuickTTLCache stores 15s TCP quick-ping results for background runs (manual clicks bypass cache).
type QuickTTLCache struct {
	mu      sync.RWMutex
	ttl     time.Duration
	entries map[string]quickCacheEntry
	nowFn   func() time.Time
}

// NewQuickTTLCache builds a TTL cache (default 15s).
func NewQuickTTLCache(ttl time.Duration) *QuickTTLCache {
	if ttl <= 0 {
		ttl = DefaultQuickCacheTTL
	}
	return &QuickTTLCache{
		ttl:     ttl,
		entries: make(map[string]quickCacheEntry),
		nowFn:   time.Now,
	}
}

// Get returns a cached QuickResult if still fresh and sourced from live traffic (never bench).
func (c *QuickTTLCache) Get(id string) (QuickResult, bool) {
	c.mu.RLock()
	e, ok := c.entries[id]
	now := c.nowFn()
	c.mu.RUnlock()
	if !ok || now.After(e.expiresAt) || e.res.CacheSource == CacheSourceBench {
		return QuickResult{}, false
	}
	out := e.res
	out.FromCache = true
	return out, true
}

// Set stores a fresh live QuickResult (bench data is never cached for live UI consumption).
func (c *QuickTTLCache) Set(id string, res QuickResult) {
	if res.CacheSource == CacheSourceBench {
		return
	}
	c.mu.Lock()
	c.entries[id] = quickCacheEntry{
		res:       res,
		expiresAt: c.nowFn().Add(c.ttl),
	}
	c.mu.Unlock()
}

// Delete removes one location's cached entry (e.g. when its host/subscription changes).
func (c *QuickTTLCache) Delete(id string) {
	c.mu.Lock()
	delete(c.entries, id)
	c.mu.Unlock()
}

// Clear drops all cached entries (e.g. on network change or Force refresh).
func (c *QuickTTLCache) Clear() {
	c.mu.Lock()
	c.entries = make(map[string]quickCacheEntry)
	c.mu.Unlock()
}

// QuickPinger executes bounded-concurrency (<= 15) median-of-3 direct TCP probes.
// Strictly NEVER runs Protocol or Data layers.
type QuickPinger struct {
	mu          sync.RWMutex
	concurrency int
	timeout     time.Duration
	probes      int
	cacheSource CacheSource
	cache       *QuickTTLCache
	dialFn      func(ctx context.Context, addr string) (int, error)
	nowFn       func() time.Time
}

// NewQuickPinger constructs a bounded-concurrency TCP quick pinger (default 15 goroutines, 1.5s timeout, 15s cache, 3 probes).
func NewQuickPinger(concurrency int, timeout, cacheTTL time.Duration) *QuickPinger {
	if concurrency <= 0 {
		concurrency = DefaultQuickConcurrency
	}
	if concurrency > MaxQuickConcurrency {
		concurrency = MaxQuickConcurrency
	}
	if timeout <= 0 {
		timeout = DefaultQuickTimeout
	}
	if cacheTTL <= 0 {
		cacheTTL = DefaultQuickCacheTTL
	}
	return &QuickPinger{
		concurrency: concurrency,
		timeout:     timeout,
		probes:      DefaultQuickProbes,
		cacheSource: CacheSourceLive,
		cache:       NewQuickTTLCache(cacheTTL),
		nowFn:       time.Now,
	}
}

// Concurrency returns the active semaphore bound (always <= 15).
func (q *QuickPinger) Concurrency() int {
	return q.concurrency
}

// SetCacheSource marks measurements as live or bench (bench measurements never pollute live UI cache).
func (q *QuickPinger) SetCacheSource(src CacheSource) {
	q.mu.Lock()
	q.cacheSource = src
	q.mu.Unlock()
}

// SetDialFunc overrides the TCP dialer in deterministic benchmarks and unit tests.
// Pass nil to restore the production direct physical-NIC dialer.
func (q *QuickPinger) SetDialFunc(fn func(ctx context.Context, addr string) (int, error)) {
	q.mu.Lock()
	q.dialFn = fn
	q.mu.Unlock()
}

// InvalidateAll clears the 15s quick-ping cache and physical NIC cache (network change / force refresh).
func (q *QuickPinger) InvalidateAll() {
	q.cache.Clear()
	InvalidatePhysicalNICCache()
}

// InvalidateLocation removes one location from cache (profile or subscription update).
func (q *QuickPinger) InvalidateLocation(locationID string) {
	q.cache.Delete(locationID)
}

// PingAll launches bounded-concurrency direct TCP handshakes across all targets and streams results
// immediately as each location completes. When force=true (manual Test all / Force refresh), cache is
// strictly bypassed. Cancelling ctx terminates promptly and marks unfinished locations as unknown (never fail).
func (q *QuickPinger) PingAll(ctx context.Context, targets []TargetSpec, force bool) <-chan QuickResult {
	out := make(chan QuickResult, len(targets)+1)
	if len(targets) == 0 {
		close(out)
		return out
	}
	if force {
		q.cache.Clear()
	}

	go func() {
		defer close(out)
		sem := semaphore.NewWeighted(int64(q.concurrency))
		var wg sync.WaitGroup

	targetLoop:
		for _, t := range targets {
			if !force {
				if cached, ok := q.cache.Get(t.LocationID); ok {
					probeDebugLog("[quick] loc=%s target=%s final median=%dms jitter=%dms source=%s cache=true",
						firstNonEmpty(t.Name, t.LocationID), cached.Target, cached.LatencyMs, cached.JitterMs, cached.CacheSource)
					select {
					case out <- cached:
					case <-ctx.Done():
						break targetLoop
					}
					continue
				}
			}

			if ctx.Err() != nil {
				out <- QuickResult{
					LocationID:  t.LocationID,
					Name:        t.Name,
					Protocol:    t.Protocol,
					Method:      LayerTCP,
					LatencyMs:   -1,
					Status:      QuickStatusUnknown,
					CacheSource: q.getCacheSource(),
					ErrorCode:   "cancelled",
					Timestamp:   q.nowFn(),
				}
				continue
			}

			if err := sem.Acquire(ctx, 1); err != nil {
				out <- QuickResult{
					LocationID:  t.LocationID,
					Name:        t.Name,
					Protocol:    t.Protocol,
					Method:      LayerTCP,
					LatencyMs:   -1,
					Status:      QuickStatusUnknown,
					CacheSource: q.getCacheSource(),
					ErrorCode:   "cancelled",
					Timestamp:   q.nowFn(),
				}
				continue
			}

			wg.Add(1)
			go func(spec TargetSpec) {
				defer wg.Done()
				defer sem.Release(1)
				res := q.pingOne(ctx, spec)
				if res.Status != QuickStatusUnknown {
					q.cache.Set(spec.LocationID, res)
				}
				out <- res
			}(t)
		}

		wg.Wait()
	}()

	return out
}

func (q *QuickPinger) getCacheSource() CacheSource {
	q.mu.RLock()
	src := q.cacheSource
	q.mu.RUnlock()
	if src == "" {
		return CacheSourceLive
	}
	return src
}

func (q *QuickPinger) pingOne(ctx context.Context, spec TargetSpec) QuickResult {
	now := q.nowFn()
	src := q.getCacheSource()
	locLabel := firstNonEmpty(spec.Name, spec.LocationID)
	host := strings.TrimSpace(spec.Address)
	port := spec.Port
	if port <= 0 {
		port = 443
	}
	targetAddr := ""
	if host != "" {
		targetAddr = net.JoinHostPort(host, fmt.Sprintf("%d", port))
	}

	if ctx.Err() != nil {
		return QuickResult{
			LocationID:  spec.LocationID,
			Name:        spec.Name,
			Protocol:    spec.Protocol,
			Target:      targetAddr,
			Method:      LayerTCP,
			LatencyMs:   -1,
			Status:      QuickStatusUnknown,
			CacheSource: src,
			ErrorCode:   "cancelled",
			Timestamp:   now,
		}
	}
	if host == "" {
		return QuickResult{
			LocationID:  spec.LocationID,
			Name:        spec.Name,
			Protocol:    spec.Protocol,
			Method:      LayerTCP,
			LatencyMs:   -1,
			Status:      QuickStatusError,
			CacheSource: src,
			ErrorCode:   "invalid_target",
			Timestamp:   now,
		}
	}

	q.mu.RLock()
	customDial := q.dialFn
	count := q.probes
	timeout := q.timeout
	q.mu.RUnlock()
	if count < 1 {
		count = 1
	}

	okSamples := make([]int, 0, count)
	subMsCount := 0
	method := LayerTCP
	hostKind := ClassifyHost(host)
	suspicious := false
	var lastErr error
	var lastErrCode string

	for i := 1; i <= count; i++ {
		if ctx.Err() != nil {
			return QuickResult{
				LocationID:  spec.LocationID,
				Name:        spec.Name,
				Protocol:    spec.Protocol,
				Target:      targetAddr,
				Method:      method,
				LatencyMs:   -1,
				Status:      QuickStatusUnknown,
				HostKind:    hostKind,
				CacheSource: src,
				ErrorCode:   "cancelled",
				Timestamp:   q.nowFn(),
			}
		}

		pctx, cancel := context.WithTimeout(ctx, timeout)
		var out DirectDialOutcome
		if customDial != nil {
			ms, err := customDial(pctx, targetAddr)
			if err != nil {
				out = DirectDialOutcome{LatencyMs: -1, Method: LayerTCP, HostKind: hostKind, Err: err}
			} else {
				sub := ms < 1
				susp := hostKind == HostKindWAN && ms < 1
				if susp {
					probeDebugLog("[sanity] suspicious latency=%dms (<1ms) on external WAN target=%s", ms, targetAddr)
				}
				out = DirectDialOutcome{
					LatencyMs:  ms,
					SubMs:      sub,
					Method:     LayerTCP,
					Suspicious: susp,
					HostKind:   hostKind,
				}
			}
		} else {
			out = directTCPProbe(pctx, host, port, spec.SNI)
		}
		cancel()

		if ctx.Err() != nil {
			return QuickResult{
				LocationID:  spec.LocationID,
				Name:        spec.Name,
				Protocol:    spec.Protocol,
				Target:      targetAddr,
				Method:      method,
				LatencyMs:   -1,
				Status:      QuickStatusUnknown,
				HostKind:    out.HostKind,
				CacheSource: src,
				ErrorCode:   "cancelled",
				Timestamp:   q.nowFn(),
			}
		}

		if out.HostKind != "" {
			hostKind = out.HostKind
		}
		if out.Method != "" {
			method = out.Method
		}
		if out.Suspicious {
			suspicious = true
		}

		if out.Err != nil {
			lastErr = out.Err
			lastErrCode = classifyNetErr(out.Err)
			probeDebugLog("[quick] loc=%s target=%s timeout=%s attempt=%d/%d result=-1 status=%s err=%v", locLabel, targetAddr, timeout, i, count, lastErrCode, out.Err)
			// Retry transient timeouts up to count (3 attempts total); only skip remaining retries on hard connection_refused/dns_error.
			if lastErrCode == "dns_error" || lastErrCode == "connection_refused" {
				break
			}
			continue
		}

		if out.SubMs {
			subMsCount++
			probeDebugLog("[quick] loc=%s target=%s probe=%d result=<1ms method=%s host=%s status=ok", locLabel, targetAddr, i, out.Method, hostKind)
		} else {
			probeDebugLog("[quick] loc=%s target=%s probe=%d result=%dms method=%s host=%s status=ok", locLabel, targetAddr, i, out.LatencyMs, out.Method, hostKind)
		}
		okSamples = append(okSamples, out.LatencyMs)
	}

	// Failed probes NEVER convert to 0ms: 0 successful probes => LatencyMs=-1, Status=timeout|error.
	if len(okSamples) == 0 {
		st := QuickStatusTimeout
		switch lastErrCode {
		case "dns_error", "invalid_target", "connection_refused", "connection_reset", "tls_fail":
			st = QuickStatusError
		}
		probeDebugLog("[quick] loc=%s target=%s final median=-1 jitter=0 source=%s cache=false status=%s err=%v",
			locLabel, targetAddr, src, st, lastErr)
		return QuickResult{
			LocationID:  spec.LocationID,
			Name:        spec.Name,
			Protocol:    spec.Protocol,
			Target:      targetAddr,
			Method:      method,
			MethodLabel: string(method),
			LatencyMs:   -1,
			Status:      st,
			HostKind:    hostKind,
			Suspicious:  suspicious,
			CacheSource: src,
			ErrorCode:   firstNonEmpty(lastErrCode, "timeout"),
			Timestamp:   q.nowFn(),
		}
	}

	med := medianInt(okSamples)
	jit := stdevInt(okSamples)
	isSubMs := med == 0 && subMsCount > 0
	st := QuickStatusOK
	if med > DegradedLatencyMs {
		st = QuickStatusDegraded
	}
	probeDebugLog("[quick] loc=%s target=%s final median=%dms jitter=%dms method=%s host=%s suspicious=%v source=%s cache=false status=%s",
		locLabel, targetAddr, med, jit, method, hostKind, suspicious, src, st)

	return QuickResult{
		LocationID:  spec.LocationID,
		Name:        spec.Name,
		Protocol:    spec.Protocol,
		Target:      targetAddr,
		Method:      method,
		MethodLabel: string(method),
		Slow:        med >= SlowLatencyThresholdMs,
		LatencyMs:   med,
		SubMs:       isSubMs,
		JitterMs:    jit,
		RawProbes:   okSamples,
		Status:      st,
		HostKind:    hostKind,
		Suspicious:  suspicious,
		CacheSource: src,
		Timestamp:   q.nowFn(),
	}
}
