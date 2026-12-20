package probe

import (
	"context"
	"sync"
	"time"
)

const (
	DefaultFullLayerTimeout = 3 * time.Second
	DefaultFullProbes       = 2 // 1-3 probes per layer for fast median (< 5s total)
	DefaultFullCacheTTL     = 60 * time.Second
)

type fullCacheEntry struct {
	layers    []LayerResult
	expiresAt time.Time
}

// FullProber streams per-layer diagnostics for a single location in strict UX order:
// Layer 1: TCP -> Layer 2: TLS -> Layer 3: Protocol -> Layer 4: ICMP (optional, instant skip if non-admin).
// Strictly NEVER invokes Data probe automatically (Invariant #15); Data probe is triggered only via RunSpeedTest.
type FullProber struct {
	mu           sync.RWMutex
	layerTimeout time.Duration
	probes       int
	seed         int64
	cacheTTL     time.Duration
	hooks        LayerRunnerHooks
	aegisStepFn  AegisStepProbeFunc
	cache        map[string]fullCacheEntry
	nowFn        func() time.Time
}

// NewFullProber creates a streaming FullProber (default 3s per layer, 2 probes median, 60s cache).
func NewFullProber(layerTimeout time.Duration, probes int, seed int64) *FullProber {
	if layerTimeout <= 0 {
		layerTimeout = DefaultFullLayerTimeout
	}
	if probes < 1 {
		probes = DefaultFullProbes
	}
	if probes > 3 {
		probes = 3
	}
	if seed == 0 {
		seed = 42
	}
	return &FullProber{
		layerTimeout: layerTimeout,
		probes:       probes,
		seed:         seed,
		cacheTTL:     DefaultFullCacheTTL,
		hooks:        defaultHooks(),
		cache:        make(map[string]fullCacheEntry),
		nowFn:        time.Now,
	}
}

// SetHooks injects deterministic hooks for benchmarks and unit tests.
func (f *FullProber) SetHooks(h LayerRunnerHooks) {
	f.mu.Lock()
	defer f.mu.Unlock()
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
	f.hooks = h
}

// SetAegisStepProbe injects a custom VALTIS-Aegis gear ladder runner for testing.
func (f *FullProber) SetAegisStepProbe(fn AegisStepProbeFunc) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aegisStepFn = fn
}

// InvalidateAll clears the 60s full-probe cache (called on network change or Force refresh).
func (f *FullProber) InvalidateAll() {
	f.mu.Lock()
	f.cache = make(map[string]fullCacheEntry)
	f.mu.Unlock()
}

// InvalidateLocation removes one location's cached full-probe result (subscription/profile change).
func (f *FullProber) InvalidateLocation(locationID string) {
	f.mu.Lock()
	delete(f.cache, locationID)
	f.mu.Unlock()
}

// CachedLayers returns a 60s cached layer slice if fresh.
func (f *FullProber) CachedLayers(locationID string) ([]LayerResult, bool) {
	f.mu.RLock()
	e, ok := f.cache[locationID]
	now := f.nowFn()
	f.mu.RUnlock()
	if !ok || now.After(e.expiresAt) {
		return nil, false
	}
	cp := make([]LayerResult, len(e.layers))
	copy(cp, e.layers)
	return cp, true
}

// ProbeStream runs TCP -> TLS -> Protocol -> optional ICMP sequentially for one location,
// streaming each completed LayerResult immediately onto the returned channel.
// Cancelling ctx halts execution between or during layers in < 100ms.
func (f *FullProber) ProbeStream(ctx context.Context, target TargetSpec, includeICMP bool, force bool) <-chan LayerResult {
	out := make(chan LayerResult, 4)

	go func() {
		defer close(out)

		if !force {
			if cached, ok := f.CachedLayers(target.LocationID); ok {
				for _, lr := range cached {
					if ctx.Err() != nil {
						return
					}
					out <- lr
				}
				return
			}
		}

		f.mu.RLock()
		hooks := f.hooks
		aegisFn := f.aegisStepFn
		timeout := f.layerTimeout
		probes := f.probes
		seed := f.seed
		ttl := f.cacheTTL
		nowFn := f.nowFn
		f.mu.RUnlock()

		collected := make([]LayerResult, 0, 4)
		locLabel := firstNonEmpty(target.Name, target.LocationID)
		emit := func(lr LayerResult) bool {
			if ctx.Err() != nil {
				return false
			}
			probeDebugLog("[full] loc=%s target=%s:%d layer=%s latency=%dms jitter=%dms ok=%v skipped=%v err=%s",
				locLabel, target.Address, target.Port, lr.Layer, lr.LatencyMs, lr.JitterMs, lr.Success, lr.Skipped, lr.ErrorCode)
			collected = append(collected, lr)
			out <- lr
			return true
		}

		// Layer 1: TCP Handshake (fast, 1-3 probes)
		if ctx.Err() != nil {
			return
		}
		tcpRes := RunTCPLayer(ctx, target.Address, target.Port, probes, timeout, hooks.TCPDial)
		if !emit(tcpRes) {
			return
		}

		// Layer 2: TLS Handshake (SNI)
		if ctx.Err() != nil {
			return
		}
		tlsRes := RunTLSLayer(ctx, target.Address, target.Port, target.SNI, probes, timeout, hooks.TLSDial)
		if !emit(tlsRes) {
			return
		}

		// Layer 3: Protocol Handshake (VALTIS-Aegis adaptive / AnyTLS / VLESS / compat)
		if ctx.Err() != nil {
			return
		}
		protoRes := runProtocolLayerWithHook(ctx, target, timeout, seed, hooks.ProtoRun, aegisFn)
		if !emit(protoRes) {
			return
		}

		// Layer 4: ICMP (optional; on Windows without admin returns Skipped in 0ms)
		if includeICMP {
			if ctx.Err() != nil {
				return
			}
			icmpRes := RunICMPLayer(target.Address, 1, timeout, hooks.ICMPEcho)
			if !emit(icmpRes) {
				return
			}
		}

		f.mu.Lock()
		f.cache[target.LocationID] = fullCacheEntry{
			layers:    collected,
			expiresAt: nowFn().Add(ttl),
		}
		f.mu.Unlock()
	}()

	return out
}
