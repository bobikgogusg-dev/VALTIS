package probe

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

var ipv4LogRedactRe = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d{1,5})?\b`)

func redactIPv4InText(s string) string {
	if s == "" {
		return s
	}
	return ipv4LogRedactRe.ReplaceAllString(s, "<hidden>")
}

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

// InvalidateLocation removes one location's cached full-probe results across all layer masks.
func (f *FullProber) InvalidateLocation(locationID string) {
	f.mu.Lock()
	delete(f.cache, locationID)
	prefix := locationID + "|m="
	for k := range f.cache {
		if strings.HasPrefix(k, prefix) {
			delete(f.cache, k)
		}
	}
	f.mu.Unlock()
}

func fullCacheKey(locationID string, mask uint32) string {
	return fmt.Sprintf("%s|m=%d", locationID, mask)
}

// CachedLayers returns a 60s cached layer slice if fresh (checks default mask and legacy bare key).
func (f *FullProber) CachedLayers(locationID string) ([]LayerResult, bool) {
	if cp, ok := f.CachedLayersWithMask(locationID, LayerBitTCP|LayerBitTLS|LayerBitProtocol); ok {
		return cp, true
	}
	if cp, ok := f.CachedLayersWithMask(locationID, LayerBitTCP|LayerBitTLS|LayerBitProtocol|LayerBitICMP); ok {
		return cp, true
	}
	f.mu.RLock()
	e, ok := f.cache[locationID]
	now := f.nowFn()
	f.mu.RUnlock()
	if !ok || now.After(e.expiresAt) {
		return nil, false
	}
	cp := make([]LayerResult, len(e.layers))
	for i := range e.layers {
		cp[i] = e.layers[i]
		cp[i].FromCache = true
	}
	return cp, true
}

// CachedLayersWithMask returns a 60s cached layer slice matching the requested layers bitmask.
func (f *FullProber) CachedLayersWithMask(locationID string, mask uint32) ([]LayerResult, bool) {
	f.mu.RLock()
	e, ok := f.cache[fullCacheKey(locationID, mask)]
	now := f.nowFn()
	f.mu.RUnlock()
	if !ok || now.After(e.expiresAt) {
		return nil, false
	}
	cp := make([]LayerResult, len(e.layers))
	for i := range e.layers {
		cp[i] = e.layers[i]
		cp[i].FromCache = true
	}
	return cp, true
}

// ProbeStream runs TCP -> TLS -> Protocol -> optional ICMP sequentially for one location,
// streaming each completed LayerResult immediately onto the returned channel.
// Cancelling ctx halts execution between or during layers in < 100ms.
func (f *FullProber) ProbeStream(ctx context.Context, target TargetSpec, includeICMP bool, force bool) <-chan LayerResult {
	mask := LayerBitTCP | LayerBitTLS | LayerBitProtocol
	if includeICMP {
		mask |= LayerBitICMP
	}
	return f.ProbeStreamWithMask(ctx, target, mask, force, false)
}

// ProbeStreamWithMask runs only the enabled diagnostic layers (TCP, TLS, Protocol, ICMP) from layersMask,
// marks cache hits with LayerResult.FromCache=true, and redacts target.Address in debug logs when redactIP is true.
func (f *FullProber) ProbeStreamWithMask(ctx context.Context, target TargetSpec, layersMask uint32, force bool, redactIP bool) <-chan LayerResult {
	// Mask out LayerBitData (Speed Test is strictly manual/on-demand)
	mask := layersMask & (LayerBitTCP | LayerBitTLS | LayerBitProtocol | LayerBitICMP)
	if mask == 0 {
		mask = LayerBitTCP | LayerBitTLS | LayerBitProtocol
	}
	out := make(chan LayerResult, 4)

	go func() {
		defer close(out)

		if !force {
			if cached, ok := f.CachedLayersWithMask(target.LocationID, mask); ok {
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
		logAddr := fmt.Sprintf("%s:%d", target.Address, target.Port)
		if redactIP {
			logAddr = "<hidden>"
			if target.Address != "" {
				locLabel = strings.ReplaceAll(locLabel, target.Address, "<hidden>")
			}
			locLabel = redactIPv4InText(locLabel)
		}
		emit := func(lr LayerResult) bool {
			if ctx.Err() != nil {
				return false
			}
			probeDebugLog("[full] loc=%s target=%s layer=%s latency=%dms jitter=%dms ok=%v skipped=%v err=%s",
				locLabel, logAddr, lr.Layer, lr.LatencyMs, lr.JitterMs, lr.Success, lr.Skipped, lr.ErrorCode)
			collected = append(collected, lr)
			out <- lr
			return true
		}

		// Layer 1: TCP Handshake (fast, 1-3 probes)
		if mask&LayerBitTCP != 0 {
			if ctx.Err() != nil {
				return
			}
			tcpRes := RunTCPLayer(ctx, target.Address, target.Port, probes, timeout, hooks.TCPDial)
			if !emit(tcpRes) {
				return
			}
		}

		// Layer 2: TLS Handshake (SNI)
		if mask&LayerBitTLS != 0 {
			if ctx.Err() != nil {
				return
			}
			tlsRes := RunTLSLayer(ctx, target.Address, target.Port, target.SNI, probes, timeout, hooks.TLSDial)
			if !emit(tlsRes) {
				return
			}
		}

		// Layer 3: Protocol Handshake (VALTIS-Aegis adaptive / AnyTLS / VLESS / compat)
		if mask&LayerBitProtocol != 0 {
			if ctx.Err() != nil {
				return
			}
			protoRes := runProtocolLayerWithHook(ctx, target, timeout, seed, hooks.ProtoRun, aegisFn)
			if !emit(protoRes) {
				return
			}
		}

		// Layer 4: ICMP (optional; on Windows without admin returns Skipped in 0ms)
		if mask&LayerBitICMP != 0 {
			if ctx.Err() != nil {
				return
			}
			icmpRes := RunICMPLayer(target.Address, 1, timeout, hooks.ICMPEcho)
			if !emit(icmpRes) {
				return
			}
		}

		f.mu.Lock()
		f.cache[fullCacheKey(target.LocationID, mask)] = fullCacheEntry{
			layers:    collected,
			expiresAt: nowFn().Add(ttl),
		}
		f.mu.Unlock()
	}()

	return out
}
