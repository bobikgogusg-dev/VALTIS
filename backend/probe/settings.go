package probe

import "strings"

// LayerBit bitmask flags controlling which of the 5 independent probe layers execute.
const (
	LayerBitICMP     uint32 = 1 << 0
	LayerBitTCP      uint32 = 1 << 1
	LayerBitTLS      uint32 = 1 << 2
	LayerBitProtocol uint32 = 1 << 3
	LayerBitData     uint32 = 1 << 4
	LayerBitAll      uint32 = LayerBitICMP | LayerBitTCP | LayerBitTLS | LayerBitProtocol | LayerBitData

	MinIntervalSec     = 5
	MaxIntervalSec     = 300
	DefaultIntervalSec = 60
	DefaultDataProbeKB = 100
	MaxDataProbeKB     = 1024
	DefaultRateLimitS  = 30
	DefaultCacheTTLS   = 60
	DefaultTimeoutMs   = 2500
	DefaultProbes      = 3
)

// Settings configures the 5-layer probe engine and background health monitor.
// Obeys Invariant #11: defaults < provider remote config < user override.
type Settings struct {
	IntervalSec      int    `json:"intervalSec"`      // 5..300s, default 60s (jittered +/- 30%)
	LayersMask       uint32 `json:"layersMask"`       // bitmask: ICMP|TCP|TLS|Protocol|Data
	DataProbeKB      int    `json:"dataProbeKb"`      // default 100 KB, max 1024 KB
	AutoDisableDead  bool   `json:"autoDisableDead"`  // default true (dim/demote after 3 RED)
	TimeoutMs        int    `json:"timeoutMs"`        // per-probe timeout (default 2500ms)
	ProbesPerLayer   int    `json:"probesPerLayer"`   // 3..5 probes for median & stdev jitter
	RateLimitSec     int    `json:"rateLimitSec"`     // max 1 probe per location per 30s
	CacheTTLSec      int    `json:"cacheTtlSec"`      // default 60s cache
	ProviderEndpoint string `json:"providerEndpoint"` // optional provider override probe URL
	Seed             int64  `json:"seed"`             // deterministic PRNG seed
}

// DefaultSettings returns balanced VALTIS_NEXT probe defaults.
// Data probe (LayerBitData) is intentionally excluded from automatic probes (Invariant #15);
// it runs ONLY on explicit user Speed Test action.
func DefaultSettings() Settings {
	return Settings{
		IntervalSec:     DefaultIntervalSec,
		LayersMask:      LayerBitICMP | LayerBitTCP | LayerBitTLS | LayerBitProtocol,
		DataProbeKB:     DefaultDataProbeKB,
		AutoDisableDead: true,
		TimeoutMs:       DefaultTimeoutMs,
		ProbesPerLayer:  DefaultProbes,
		RateLimitSec:    DefaultRateLimitS,
		CacheTTLSec:     DefaultCacheTTLS,
		Seed:            42,
	}
}

// Normalize clamps every setting into safe bounds.
func (s *Settings) Normalize() {
	if s.IntervalSec < MinIntervalSec {
		s.IntervalSec = MinIntervalSec
	}
	if s.IntervalSec > MaxIntervalSec {
		s.IntervalSec = MaxIntervalSec
	}
	if s.LayersMask == 0 {
		s.LayersMask = LayerBitTCP | LayerBitTLS | LayerBitProtocol
	}
	if s.DataProbeKB <= 0 {
		s.DataProbeKB = DefaultDataProbeKB
	}
	if s.DataProbeKB > MaxDataProbeKB {
		s.DataProbeKB = MaxDataProbeKB
	}
	if s.TimeoutMs < 300 {
		s.TimeoutMs = 300
	}
	if s.TimeoutMs > 15000 {
		s.TimeoutMs = 15000
	}
	if s.ProbesPerLayer < 1 {
		s.ProbesPerLayer = DefaultProbes
	}
	if s.ProbesPerLayer > 5 {
		s.ProbesPerLayer = 5
	}
	if s.RateLimitSec < 0 {
		s.RateLimitSec = DefaultRateLimitS
	}
	if s.CacheTTLSec < 0 {
		s.CacheTTLSec = DefaultCacheTTLS
	}
	if s.Seed == 0 {
		s.Seed = 42
	}
	s.ProviderEndpoint = strings.TrimSpace(s.ProviderEndpoint)
}

// HasLayer reports whether a specific layer bit is enabled.
func (s Settings) HasLayer(bit uint32) bool {
	return (s.LayersMask & bit) != 0
}

// ApplyProviderOverride applies a provider-configured probe endpoint per Invariant #11.
func (s Settings) ApplyProviderOverride(providerEndpoint string, allowICMP bool) Settings {
	out := s
	out.Normalize()
	if ep := strings.TrimSpace(providerEndpoint); ep != "" {
		out.ProviderEndpoint = ep
	}
	if !allowICMP {
		out.LayersMask &^= LayerBitICMP
	}
	return out
}
