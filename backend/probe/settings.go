package probe

import (
	"errors"
	"net"
	"net/url"
	"strings"
	"sync/atomic"
)

var allowLoopbackProbeURLForTest atomic.Bool

// SetAllowLoopbackProbeURLForTest enables loopback HTTP URLs strictly inside unit tests.
// Never enabled in production binaries.
func SetAllowLoopbackProbeURLForTest(v bool) {
	allowLoopbackProbeURLForTest.Store(v)
}

// IsLoopbackProbeURLAllowedForTest reports whether test-only loopback probe URLs are enabled.
func IsLoopbackProbeURLAllowedForTest() bool {
	return allowLoopbackProbeURLForTest.Load()
}

// IsFakeIP returns true for transparent VPN FakeDNS addresses:
//   - IPv4 198.18.0.0/15 (RFC 2544, Happ/Clash/sing-box FakeDNS IPv4)
//   - IPv6 fc00::/18 (sing-box / VALTIS own FakeDNS IPv6)
func IsFakeIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip4 := ip.To4(); ip4 != nil {
		return ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19)
	}
	if ip16 := ip.To16(); len(ip16) == net.IPv6len {
		// fc00::/18 => byte[0] == 0xfc, top 2 bits of byte[1] == 0 (byte[1] < 0x40)
		return ip16[0] == 0xfc && ip16[1] < 0x40
	}
	return false
}

// IsPrivateOrRestrictedIP returns true for loopback, RFC1918 private, link-local (169.254/fe80),
// multicast, unspecified, CGNAT (100.64.0.0/10), or FakeIP/benchmark (198.18.0.0/15) addresses
// to prevent blind SSRF and FakeIP leaks via VPN exits.
func IsPrivateOrRestrictedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	if IsFakeIP(ip) {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		// 100.64.0.0/10 Carrier-Grade NAT (RFC 6598)
		if ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127 {
			return true
		}
		// 0.0.0.0/8 "this network"
		if ip4[0] == 0 {
			return true
		}
	}
	return false
}

// ValidateProbeURL strictly validates custom/provider HTTP(S) probe endpoints to defeat blind SSRF,
// HTTP Basic auth credential leakage (user:pass@host), non-standard port scanning, and metadata hits.
func ValidateProbeURL(raw string, requireHTTPS bool, allowLoopback bool) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", nil
	}
	u, err := url.ParseRequestURI(s)
	if err != nil {
		return "", errors.New("некорректный URL для проверки пинга")
	}
	scheme := strings.ToLower(u.Scheme)
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(u.Hostname()), "."))
	isLoopbackHost := host == "localhost"
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		isLoopbackHost = true
	}
	if requireHTTPS && !(allowLoopback && isLoopbackHost) {
		if scheme != "https" {
			return "", errors.New("пользовательский URL должен использовать https://")
		}
	} else if scheme != "https" && scheme != "http" {
		return "", errors.New("разрешены только http:// или https://")
	}
	if u.User != nil {
		return "", errors.New("учетные данные (user:pass@) в URL запрещены")
	}
	if strings.Contains(s, "#") || u.Fragment != "" {
		return "", errors.New("фрагменты (#...) в URL запрещены")
	}
	if host == "" {
		return "", errors.New("пустой хост в URL")
	}
	if ip := net.ParseIP(host); ip != nil {
		if allowLoopback && ip.IsLoopback() {
			return s, nil
		}
		if IsPrivateOrRestrictedIP(ip) {
			return "", errors.New("локальные и приватные IP запрещены в URL проверки (защита от SSRF)")
		}
		if !allowLoopback {
			return "", errors.New("используйте доменное имя (например *.workers.dev), а не сырой IP")
		}
	} else {
		if allowLoopback && host == "localhost" {
			return s, nil
		}
		if host == "localhost" ||
			strings.HasSuffix(host, ".localhost") ||
			strings.HasSuffix(host, ".local") ||
			strings.HasSuffix(host, ".internal") ||
			strings.HasSuffix(host, ".lan") ||
			strings.HasSuffix(host, ".home.arpa") {
			return "", errors.New("внутренние домены запрещены в URL проверки (защита от SSRF)")
		}
		if !strings.Contains(host, ".") {
			return "", errors.New("укажите полный публичный домен (например your-worker.workers.dev)")
		}
	}
	if port := u.Port(); port != "" && !allowLoopback {
		if (scheme == "https" && port != "443") || (scheme == "http" && port != "80") {
			return "", errors.New("нестандартные порты запрещены в URL проверки (защита от SSRF)")
		}
	}
	return s, nil
}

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

// Settings configures the 5-layer probe engine, Quick Ping mode/order, and background health monitor.
// Obeys Invariant #11: defaults < provider remote config < user override.
type Settings struct {
	IntervalSec      int           `json:"intervalSec"`      // 5..300s, default 60s (jittered +/- 30%)
	LayersMask       uint32        `json:"layersMask"`       // bitmask: ICMP|TCP|TLS|Protocol|Data
	DataProbeKB      int           `json:"dataProbeKb"`      // default 100 KB, max 1024 KB
	AutoDisableDead  bool          `json:"autoDisableDead"`  // default true (dim/demote after 3 RED)
	TimeoutMs        int           `json:"timeoutMs"`        // per-probe timeout (default 2500ms)
	ProbesPerLayer   int           `json:"probesPerLayer"`   // 3..5 probes for median & stdev jitter
	RateLimitSec     int           `json:"rateLimitSec"`     // max 1 probe per location per 30s
	CacheTTLSec      int           `json:"cacheTtlSec"`      // default 60s cache
	ProviderEndpoint string        `json:"providerEndpoint"` // optional provider override probe URL
	QuickPingMode    QuickPingMode `json:"quickPingMode"`    // clash_unified (default #2) | smart_universal | happ_proxy | cloudflare_204 | ...
	PingOrder        PingOrder     `json:"pingOrder"`        // top_down (default) | bottom_up | fastest_first | interleaved
	PingLoadMode     PingLoadMode  `json:"pingLoadMode"`     // default (balanced) | blocks (lag-free chunks) | medium | all_at_once
	CustomPingURL    string        `json:"customPingUrl"`    // optional user Cloudflare Worker / custom 204 URL
	SpikeAction           SpikeAction  `json:"spikeAction"`           // recheck (default) | mark_only | off
	SpikeDeltaMs          int          `json:"spikeDeltaMs"`          // absolute jump threshold in ms (default 80)
	SpikeRatio            float64      `json:"spikeRatio"`            // relative jump multiplier vs baseline (default 2.0)
	ProblemLocationAction string       `json:"problemLocationAction"` // off (default) | move_bottom | hide
	MaxVisibleLatencyMs   int          `json:"maxVisibleLatencyMs"`   // threshold in ms when FilterHighPing is enabled (default 1000)
	FilterHighPing        bool         `json:"filterHighPing"`        // hide/move working locations with ping > MaxVisibleLatencyMs
	FilterUnavailable     bool         `json:"filterUnavailable"`     // hide/move confirmed unavailable (N/A) locations
	FilterNoPing          bool         `json:"filterNoPing"`          // hide/move locations that failed to get a ping (timeout)
	Seed                  int64        `json:"seed"`                  // deterministic PRNG seed
}

// DefaultSettings returns balanced VALTIS_NEXT probe defaults.
// Data probe (LayerBitData) is intentionally excluded from automatic probes (Invariant #15);
// it runs ONLY on explicit user Speed Test action.
func DefaultSettings() Settings {
	return Settings{
		IntervalSec:     DefaultIntervalSec,
		LayersMask:      LayerBitICMP | LayerBitTCP | LayerBitTLS | LayerBitProtocol,
		DataProbeKB:           DefaultDataProbeKB,
		AutoDisableDead:       true,
		TimeoutMs:             DefaultTimeoutMs,
		ProbesPerLayer:        DefaultProbes,
		RateLimitSec:          DefaultRateLimitS,
		CacheTTLSec:           DefaultCacheTTLS,
		QuickPingMode:         QuickModeClashUnified,
		PingOrder:             PingOrderFastPriority,
		PingLoadMode:          PingLoadDefault,
		SpikeAction:           SpikeActionRecheck,
		SpikeDeltaMs:          DefaultSpikeDeltaMs,
		SpikeRatio:            DefaultSpikeRatio,
		ProblemLocationAction: "off",
		MaxVisibleLatencyMs:   1000,
		FilterHighPing:        false,
		FilterUnavailable:     false,
		FilterNoPing:          false,
		Seed:                  42,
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
	allowLB := IsLoopbackProbeURLAllowedForTest()
	if cleanProv, err := ValidateProbeURL(s.ProviderEndpoint, false, allowLB); err == nil {
		s.ProviderEndpoint = cleanProv
	} else {
		s.ProviderEndpoint = ""
	}
	s.QuickPingMode = NormalizeQuickPingMode(string(s.QuickPingMode))
	s.PingOrder = NormalizePingOrder(string(s.PingOrder))
	s.PingLoadMode = NormalizePingLoadMode(string(s.PingLoadMode))
	if cleanCustom, err := ValidateProbeURL(s.CustomPingURL, true, allowLB); err == nil {
		s.CustomPingURL = cleanCustom
	} else {
		s.CustomPingURL = ""
	}
	s.SpikeAction = NormalizeSpikeAction(string(s.SpikeAction))
	if s.SpikeDeltaMs <= 0 {
		s.SpikeDeltaMs = DefaultSpikeDeltaMs
	} else if s.SpikeDeltaMs < MinSpikeDeltaMs {
		s.SpikeDeltaMs = MinSpikeDeltaMs
	} else if s.SpikeDeltaMs > MaxSpikeDeltaMs {
		s.SpikeDeltaMs = MaxSpikeDeltaMs
	}
	if s.SpikeRatio <= 0 {
		s.SpikeRatio = DefaultSpikeRatio
	} else if s.SpikeRatio < MinSpikeRatio {
		s.SpikeRatio = MinSpikeRatio
	} else if s.SpikeRatio > MaxSpikeRatio {
		s.SpikeRatio = MaxSpikeRatio
	}
	switch strings.ToLower(strings.TrimSpace(s.ProblemLocationAction)) {
	case "move_bottom", "hide":
		s.ProblemLocationAction = strings.ToLower(strings.TrimSpace(s.ProblemLocationAction))
	default:
		s.ProblemLocationAction = "off"
	}
	if s.MaxVisibleLatencyMs <= 0 {
		s.MaxVisibleLatencyMs = 1000
	} else if s.MaxVisibleLatencyMs < 100 {
		s.MaxVisibleLatencyMs = 100
	} else if s.MaxVisibleLatencyMs > 10000 {
		s.MaxVisibleLatencyMs = 10000
	}
}

// HasLayer reports whether a specific layer bit is enabled.
func (s Settings) HasLayer(bit uint32) bool {
	return (s.LayersMask & bit) != 0
}

// ApplyProviderOverride applies a provider-configured probe endpoint per Invariant #11,
// strictly validating it through Normalize/ValidateProbeURL to block SSRF.
func (s Settings) ApplyProviderOverride(providerEndpoint string, allowICMP bool) Settings {
	out := s
	if ep := strings.TrimSpace(providerEndpoint); ep != "" {
		out.ProviderEndpoint = ep
	}
	if !allowICMP {
		out.LayersMask &^= LayerBitICMP
	}
	out.Normalize()
	return out
}
