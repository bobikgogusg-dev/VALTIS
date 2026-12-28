package packet

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

func parsePositiveRangeBounds(s string, maxAllowed int) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return false
	}
	parts := strings.Split(s, "-")
	if len(parts) == 1 {
		v, err := strconv.Atoi(parts[0])
		return err == nil && v >= 1 && v <= maxAllowed
	}
	if len(parts) == 2 {
		lo, err1 := strconv.Atoi(parts[0])
		hi, err2 := strconv.Atoi(parts[1])
		return err1 == nil && err2 == nil && lo >= 1 && lo <= hi && hi <= maxAllowed
	}
	return false
}

// ValidateFragRange checks a positive integer or "min-max" byte length range (1..1024).
func ValidateFragRange(s string) bool {
	return parsePositiveRangeBounds(s, 1024)
}

// ValidateFragLengthRange checks a safe TLS/TCP fragment byte length range (1..1024 bytes, min <= max).
func ValidateFragLengthRange(s string) bool {
	return parsePositiveRangeBounds(s, 1024)
}

// ValidateFragDelayRange checks a safe TLS/TCP fragment delay range (1..500 ms, min <= max).
func ValidateFragDelayRange(s string) bool {
	return parsePositiveRangeBounds(s, 500)
}

const (
	MinMTU     = 576
	MaxMTU     = 1500
	DefaultMTU = 1420

	DangerMTULimit     = 1000
	DangerPaddingLimit = 0.20
)

var (
	ValidMSSModes      = []string{"auto", "fixed", "off"}
	ValidFragmentModes = []string{"auto", "off", "stealth", "aggressive"}
	ValidPacketsModes  = []string{"auto", "1-3", "tlshello"}
	ValidUTLSProfiles  = []string{"chrome", "firefox", "safari", "edge", "ios", "android", "360", "qq", "randomized"}
)

// TuningConfig controls packet-level parameters for TUN, VALTIS-Aegis, AnyTLS, and TLS/Reality outbounds.
// Every field obeys Invariant #11: defaults < provider remote config < user override (unless locked).
type TuningConfig struct {
	MTU              int      `json:"mtu"`
	TCPMSSClamping   string   `json:"tcpMssClamping"` // "auto" | "fixed" | "off"
	TCPMSSValue      int      `json:"tcpMssValue"`
	Fragmentation    string   `json:"fragmentation"`            // "off" | "stealth" | "aggressive"
	FragmentLength   string   `json:"fragmentLength,omitempty"` // e.g. "40-90" or "10-30"
	FragmentDelay    string   `json:"fragmentDelay,omitempty"`  // e.g. "10-35" ms
	PacketsMode      string   `json:"packetsMode,omitempty"`    // "auto" | "1-3" | "tlshello"
	XHTTPPadding     bool     `json:"xhttpPadding"`             // Xray XHTTP xPaddingBytes/xPaddingObfsMode anti-16KB burst guard
	PaddingBudget    float64  `json:"paddingBudget"`            // 0.00..0.15 safe, >0.20 triggers danger warning
	JitterBudgetMs   int      `json:"jitterBudgetMs"`
	KeepAliveMinSec  int      `json:"keepAliveMinSec"`
	KeepAliveMaxSec  int      `json:"keepAliveMaxSec"`
	UTLSFingerprint  string   `json:"utlsFingerprint"` // "chrome" | "firefox" | "safari" | "randomized"
	HandshakeShield  bool     `json:"handshakeShield"` // uTLS + ClientHello fragmentation + TFO off against TSPU/RKN
	Anti16KBGuard    bool     `json:"anti16kbGuard"`   // TLS record fragmentation + Xray 1-3 split + first-16KB pacing against TSPU 16KB throttling
	SNIPool          []string `json:"sniPool"`
	ProviderSNIPool  []string `json:"providerSniPool,omitempty"`
	UserSNIPool      []string `json:"userSniPool,omitempty"`
	ALPN             []string `json:"alpn"`
}

// Constraints defines provider-enforced bounds and field locks.
type Constraints struct {
	MinMTU             int             `json:"minMtu,omitempty"`
	MaxMTU             int             `json:"maxMtu,omitempty"`
	MinPadding         float64         `json:"minPadding,omitempty"`
	MaxPadding         float64         `json:"maxPadding,omitempty"`
	MaxJitterMs        int             `json:"maxJitterMs,omitempty"`
	AllowUserSNIExtend bool            `json:"allowUserSniExtend"`
	Locked             map[string]bool `json:"locked,omitempty"`
	LockReasons        map[string]string `json:"lockReasons,omitempty"`
}

// DefaultTuningConfig returns balanced VALTIS_NEXT packet defaults.
func DefaultTuningConfig() TuningConfig {
	defaultDonors := []string{"www.microsoft.com", "www.apple.com", "cloudflare.com"}
	return TuningConfig{
		MTU:             DefaultMTU,
		TCPMSSClamping:  "auto",
		TCPMSSValue:     1360,
		Fragmentation:   "stealth",
		FragmentLength:  "40-90",
		FragmentDelay:   "10-35",
		PacketsMode:     "auto",
		XHTTPPadding:    true,
		PaddingBudget:   0.12,
		JitterBudgetMs:  15,
		KeepAliveMinSec: 22,
		KeepAliveMaxSec: 58,
		UTLSFingerprint: "chrome",
		HandshakeShield: true,
		Anti16KBGuard:   true,
		SNIPool:         append([]string(nil), defaultDonors...),
		ALPN:            []string{"h2", "http/1.1"},
	}
}

// DefaultConstraints returns unlocked vanilla VALTIS constraints.
func DefaultConstraints() Constraints {
	return Constraints{
		MinMTU:             MinMTU,
		MaxMTU:             MaxMTU,
		MinPadding:         0.0,
		MaxPadding:         0.30,
		MaxJitterMs:        100,
		AllowUserSNIExtend: true,
		Locked:             map[string]bool{},
		LockReasons:        map[string]string{},
	}
}

// Normalize clamps fields to legal technical ranges and deduplicates SNI/ALPN slices.
func (c *TuningConfig) Normalize() {
	if c.MTU < MinMTU {
		c.MTU = MinMTU
	}
	if c.MTU > MaxMTU {
		c.MTU = MaxMTU
	}
	c.TCPMSSClamping = strings.ToLower(strings.TrimSpace(c.TCPMSSClamping))
	if !slices.Contains(ValidMSSModes, c.TCPMSSClamping) {
		c.TCPMSSClamping = "auto"
	}
	if c.TCPMSSValue < 536 {
		c.TCPMSSValue = 536
	}
	if c.TCPMSSValue > 1460 {
		c.TCPMSSValue = 1460
	}
	c.Fragmentation = strings.ToLower(strings.TrimSpace(c.Fragmentation))
	if !slices.Contains(ValidFragmentModes, c.Fragmentation) {
		c.Fragmentation = "stealth"
	}
	c.FragmentLength = strings.TrimSpace(c.FragmentLength)
	if !ValidateFragLengthRange(c.FragmentLength) {
		if c.Fragmentation == "aggressive" {
			c.FragmentLength = "10-30"
		} else {
			c.FragmentLength = "40-90"
		}
	}
	c.FragmentDelay = strings.TrimSpace(c.FragmentDelay)
	if !ValidateFragDelayRange(c.FragmentDelay) {
		if c.Fragmentation == "aggressive" {
			c.FragmentDelay = "5-20"
		} else {
			c.FragmentDelay = "10-35"
		}
	}
	c.PacketsMode = strings.ToLower(strings.TrimSpace(c.PacketsMode))
	if !slices.Contains(ValidPacketsModes, c.PacketsMode) {
		c.PacketsMode = "auto"
	}
	if math.IsNaN(c.PaddingBudget) || math.IsInf(c.PaddingBudget, 0) || c.PaddingBudget < 0 {
		c.PaddingBudget = 0
	}
	if c.PaddingBudget > 0.30 {
		c.PaddingBudget = 0.30
	}
	if c.JitterBudgetMs < 0 {
		c.JitterBudgetMs = 0
	}
	if c.JitterBudgetMs > 100 {
		c.JitterBudgetMs = 100
	}
	if c.KeepAliveMinSec < 10 {
		c.KeepAliveMinSec = 10
	}
	if c.KeepAliveMinSec > 90 {
		c.KeepAliveMinSec = 90
	}
	if c.KeepAliveMaxSec <= c.KeepAliveMinSec {
		c.KeepAliveMaxSec = c.KeepAliveMinSec + 10
	}
	if c.KeepAliveMaxSec > 180 {
		c.KeepAliveMaxSec = 180
	}
	c.UTLSFingerprint = strings.ToLower(strings.TrimSpace(c.UTLSFingerprint))
	if !slices.Contains(ValidUTLSProfiles, c.UTLSFingerprint) {
		c.UTLSFingerprint = "chrome"
	}
	c.SNIPool = dedupeStrings(c.SNIPool)
	if len(c.SNIPool) == 0 {
		c.SNIPool = []string{"www.microsoft.com"}
	}
	c.ALPN = dedupeStrings(c.ALPN)
	if len(c.ALPN) == 0 {
		c.ALPN = []string{"h2", "http/1.1"}
	}
}

// Resolve merges provider defaults and user overrides under provider Constraints (Invariant #11).
func Resolve(providerBase *TuningConfig, userOverride TuningConfig, cons Constraints) TuningConfig {
	base := DefaultTuningConfig()
	if providerBase != nil {
		base = *providerBase
		base.Normalize()
	}
	eff := userOverride
	eff.Normalize()

	isLocked := func(k string) bool {
		return cons.Locked != nil && cons.Locked[k]
	}

	if isLocked("mtu") {
		eff.MTU = base.MTU
	} else {
		if cons.MinMTU >= MinMTU && eff.MTU < cons.MinMTU {
			eff.MTU = cons.MinMTU
		}
		if cons.MaxMTU >= MinMTU && cons.MaxMTU <= MaxMTU && eff.MTU > cons.MaxMTU {
			eff.MTU = cons.MaxMTU
		}
	}
	if isLocked("tcp_mss_clamping") {
		eff.TCPMSSClamping = base.TCPMSSClamping
		eff.TCPMSSValue = base.TCPMSSValue
	}
	if isLocked("fragmentation") {
		eff.Fragmentation = base.Fragmentation
		eff.FragmentLength = base.FragmentLength
		eff.FragmentDelay = base.FragmentDelay
		eff.PacketsMode = base.PacketsMode
	}
	if isLocked("handshake_shield") {
		eff.HandshakeShield = base.HandshakeShield
	}
	if isLocked("anti_16kb_guard") {
		eff.Anti16KBGuard = base.Anti16KBGuard
		eff.XHTTPPadding = base.XHTTPPadding
	}
	if isLocked("padding_budget") {
		eff.PaddingBudget = base.PaddingBudget
	} else {
		if cons.MinPadding > 0 && eff.PaddingBudget < cons.MinPadding {
			eff.PaddingBudget = cons.MinPadding
		}
		if cons.MaxPadding > 0 && eff.PaddingBudget > cons.MaxPadding {
			eff.PaddingBudget = cons.MaxPadding
		}
	}
	if isLocked("jitter_budget_ms") {
		eff.JitterBudgetMs = base.JitterBudgetMs
	} else if cons.MaxJitterMs > 0 && eff.JitterBudgetMs > cons.MaxJitterMs {
		eff.JitterBudgetMs = cons.MaxJitterMs
	}
	if isLocked("keep_alive") {
		eff.KeepAliveMinSec = base.KeepAliveMinSec
		eff.KeepAliveMaxSec = base.KeepAliveMaxSec
	}
	if isLocked("utls_fingerprint") {
		eff.UTLSFingerprint = base.UTLSFingerprint
	}
	if isLocked("alpn") {
		eff.ALPN = append([]string(nil), base.ALPN...)
	}

	// SNI pool merge: provider donors are always preserved; user additions kept only if allowed.
	if providerBase != nil && len(base.SNIPool) > 0 {
		eff.ProviderSNIPool = dedupeStrings(base.SNIPool)
		if isLocked("sni_pool") || !cons.AllowUserSNIExtend {
			eff.UserSNIPool = nil
			eff.SNIPool = append([]string(nil), eff.ProviderSNIPool...)
		} else {
			userOnly := make([]string, 0)
			for _, d := range dedupeStrings(userOverride.SNIPool) {
				if !slices.Contains(eff.ProviderSNIPool, d) {
					userOnly = append(userOnly, d)
				}
			}
			for _, d := range dedupeStrings(userOverride.UserSNIPool) {
				if !slices.Contains(eff.ProviderSNIPool, d) && !slices.Contains(userOnly, d) {
					userOnly = append(userOnly, d)
				}
			}
			eff.UserSNIPool = userOnly
			eff.SNIPool = append(append([]string(nil), eff.ProviderSNIPool...), userOnly...)
		}
	} else {
		eff.ProviderSNIPool = nil
		eff.UserSNIPool = dedupeStrings(eff.SNIPool)
	}
	eff.Normalize()
	return eff
}

// DangerWarnings returns user-facing warnings when settings cross risky thresholds.
func (c TuningConfig) DangerWarnings() []string {
	var warns []string
	if c.MTU < DangerMTULimit {
		warns = append(warns, fmt.Sprintf("MTU=%d (< %d): это снизит скорость / может выдать вас", c.MTU, DangerMTULimit))
	}
	if c.PaddingBudget > DangerPaddingLimit {
		warns = append(warns, fmt.Sprintf("Padding=%.0f%% (> 20%%): это снизит скорость / может выдать вас", c.PaddingBudget*100))
	}
	return warns
}

// SNISummary returns a human-readable summary of provider vs user SNI donors.
func (c TuningConfig) SNISummary() string {
	if len(c.ProviderSNIPool) > 0 {
		return fmt.Sprintf("SNI pool: %d доноров задано провайдером, +%d добавлено вами", len(c.ProviderSNIPool), len(c.UserSNIPool))
	}
	return fmt.Sprintf("SNI pool: %d доноров (пользовательский список)", len(c.SNIPool))
}

// ApplyToOutbound injects packet-level tuning cleanly into a sing-box outbound map without mutating the caller's map.
// Emits only schema-valid keys accepted by sing-box's strict JSON decoder.
func (c TuningConfig) ApplyToOutbound(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	out := deepCopyMap(src)
	typ, _ := out["type"].(string)

	switch typ {
	case "valtis-aegis", "aegis":
		pad := c.PaddingBudget
		if pad > 0.15 {
			pad = 0.15
		}
		out["padding_budget"] = pad
		out["mtu"] = c.MTU
		out["sni_pool"] = append([]string(nil), c.SNIPool...)
		out["fingerprint"] = c.UTLSFingerprint
	default:
		// Standard compat outbounds (VLESS / Trojan / VMess / Hysteria2 / TUIC)
		isQUIC := typ == "hysteria2" || typ == "tuic"
		isStandardTCP := typ == "vless" || typ == "vmess" || typ == "trojan" || typ == "shadowsocks" || typ == "socks" || typ == "http"
		if isStandardTCP && (c.HandshakeShield || c.Anti16KBGuard) {
			// Disable TCP Fast Open on standard sing-box TCP outbounds to prevent early SYN-payload DPI fingerprinting
			out["tcp_fast_open"] = false
		}
		if tlsMap, ok := out["tls"].(map[string]any); ok {
			if enabled, _ := tlsMap["enabled"].(bool); enabled {
				// CRITICAL: Hysteria2 / TUIC use sing-quic which rejects uTLS with "unsupported usage for uTLS".
				// Only inject uTLS + TLS fragment/record_fragment on non-QUIC TCP/TLS transports.
				if !isQUIC {
					tlsMap["utls"] = map[string]any{
						"enabled":     true,
						"fingerprint": c.UTLSFingerprint,
					}
					_, hasReality := tlsMap["reality"].(map[string]any)
					// Preserve transport-required ALPN (gRPC requires h2, WebSocket/HTTPUpgrade require http/1.1)
					trType := ""
					if trMap, ok := out["transport"].(map[string]any); ok {
						trType, _ = trMap["type"].(string)
					}
					trLow := strings.ToLower(strings.TrimSpace(trType))
					if len(c.ALPN) > 0 && !hasReality && trLow != "grpc" && trLow != "ws" && trLow != "httpupgrade" {
						tlsMap["alpn"] = append([]string(nil), c.ALPN...)
					}
					// Apply real sing-box TLS ClientHello & Record fragmentation against TSPU handshake + 16KB inspection
					if c.Fragmentation != "off" || c.HandshakeShield || c.Anti16KBGuard {
						if c.Fragmentation != "off" || c.HandshakeShield {
							tlsMap["fragment"] = true
							if c.Fragmentation == "aggressive" {
								tlsMap["fragment_fallback_delay"] = "150ms"
							} else {
								tlsMap["fragment_fallback_delay"] = "300ms"
							}
						}
						if c.Anti16KBGuard || c.Fragmentation == "aggressive" {
							tlsMap["record_fragment"] = true
						}
					}
				}
			}
		}
	}
	return out
}

// EffectiveTCPMSS returns the computed TCP MSS clamp value (0 if clamping is "off").
func (c TuningConfig) EffectiveTCPMSS() int {
	switch c.TCPMSSClamping {
	case "fixed":
		return c.TCPMSSValue
	case "auto":
		return c.MTU - 40
	default:
		return 0
	}
}

func dedupeStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		t := strings.TrimSpace(s)
		if t == "" {
			continue
		}
		if _, ok := seen[t]; ok {
			continue
		}
		seen[t] = struct{}{}
		out = append(out, t)
	}
	return out
}

func deepCopyMap(m map[string]any) map[string]any {
	cp := make(map[string]any, len(m))
	for k, v := range m {
		switch tv := v.(type) {
		case map[string]any:
			cp[k] = deepCopyMap(tv)
		case []string:
			cp[k] = append([]string(nil), tv...)
		default:
			cp[k] = v
		}
	}
	return cp
}
