package aegis

import (
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/crypto/hkdf"
)

const (
	// TypeName is the canonical sing-box CustomOutbound identifier for VALTIS-Aegis.
	TypeName = "valtis-aegis"
	// TypeAlias is the short protocol alias.
	TypeAlias = "aegis"
	// URIScheme is the native adaptive multi-gear URI scheme for VALTIS.
	URIScheme = "valtis-aegis://"
	// AliasURIScheme is the short URI scheme alias.
	AliasURIScheme = "aegis://"

	// DefaultPaddingBudget bounds shaping overhead to <= 12% throughput (safe ML/DPI trade-off).
	DefaultPaddingBudget = 0.12
	MaxPaddingBudget     = 0.15
)

// GearID identifies one of the 5 interoperable transport gears orchestrated by VALTIS-Aegis.
type GearID string

const (
	// GearXHTTPReality (Gear 1/Default): VLESS + XHTTP (SplitHTTP) + REALITY + ML-KEM-768 + xmux.
	// Primary anti-16KB TSPU & anti-ML gear. Works natively in VALTIS, Happ, v2rayN, V2RayTun, Shadowrocket.
	GearXHTTPReality GearID = "xhttp-reality"

	// GearVisionReality (Gear 2/Fast Direct): VLESS + REALITY + XTLS-Vision.
	// Lowest latency, zero TLS-in-TLS. Works natively in Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket, sing-box.
	GearVisionReality GearID = "vision-reality"

	// GearAnyTLSPad (Gear 3/Anti-TLS-in-TLS + Fragment): AnyTLS (sing-box 1.14) with dynamic padding_scheme + TLS disorder fragment.
	// Works natively in VALTIS, Hiddify, Nekobox, Mihomo/Clash, sing-box.
	GearAnyTLSPad GearID = "anytls-pad"

	// GearXHTTPCDN (Gear 4/CDN Camouflage): VLESS + XHTTP over TLS 1.3 behind Cloudflare/CDN/Nginx/Caddy domain.
	// Hides VPS IP from ASN bans & active probers. Works natively in Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket.
	GearXHTTPCDN GearID = "xhttp-cdn"

	// GearRUBridge (Gear 5/Whitelist Survival): RU Whitelisted Entry -> EU Exit transparent cascade.
	// Survives strict mobile ASN whitelists. Works in ALL clients via standard VLESS URI pointing to RU bridge IP.
	GearRUBridge GearID = "ru-bridge"
)

// DefaultGearOrder defines the adaptive escalation sequence when a TSPU/GFW wave hits.
var DefaultGearOrder = []GearID{
	GearXHTTPReality,
	GearVisionReality,
	GearAnyTLSPad,
	GearXHTTPCDN,
	GearRUBridge,
}

// XMuxConfig enforces browser-like short-lived TCP/H2 connection rotation to defeat ML flow-longevity classifiers.
type XMuxConfig struct {
	Enabled          bool   `json:"enabled"`
	MaxConcurrency   string `json:"maxConcurrency,omitempty"`   // e.g. "1-4"
	MaxConnections   int    `json:"maxConnections,omitempty"`   // 0 = auto
	CMaxReuseTimes   string `json:"cMaxReuseTimes,omitempty"`   // e.g. "16-64"
	HMaxRequestTimes string `json:"hMaxRequestTimes,omitempty"` // e.g. "32-128"
	HMaxReusableSecs string `json:"hMaxReusableSecs,omitempty"` // e.g. "45-180"
	HKeepAlivePeriod int64  `json:"hKeepAlivePeriod,omitempty"` // 0 = no fixed heartbeat (Invariant #4)
}

// TLSFragmentConfig controls in-core TLS ClientHello slicing against DPI & 16KB counters.
type TLSFragmentConfig struct {
	Mode          string `json:"mode"`                    // "off" | "stealth" | "disorder" | "aggressive"
	LengthRange   string `json:"lengthRange,omitempty"`   // e.g. "40-90"
	IntervalRange string `json:"intervalRange,omitempty"` // e.g. "10-35" ms
}

// DownloadSplitConfig optionally splits XHTTP downlink to a separate path/host/CDN to break ML flow symmetry.
type DownloadSplitConfig struct {
	Enabled     bool   `json:"enabled"`
	Address     string `json:"address,omitempty"`
	Port        int    `json:"port,omitempty"`
	Path        string `json:"path,omitempty"`
	Host        string `json:"host,omitempty"`
	Security    string `json:"security,omitempty"` // "tls" | "reality"
	SNI         string `json:"sni,omitempty"`
	PublicKey   string `json:"publicKey,omitempty"`
	ShortID     string `json:"shortId,omitempty"`
}

// Config is the complete single-protocol configuration for VALTIS-Aegis.
// Out of the box, DefaultConfig() delivers battle-tested anti-TSPU / anti-GFW / anti-ML settings
// while remaining 100% extensible through CustomFeatures and cross-client exportable.
type Config struct {
	// Core endpoint & identity
	Name       string `json:"name,omitempty"`
	Server     string `json:"server"`
	ServerPort int    `json:"server_port"`
	UUID       string `json:"uuid"`

	// Adaptive gearbox control
	Mode         string   `json:"mode,omitempty"`         // "auto" | "pinned"
	ActiveGear   GearID   `json:"active_gear,omitempty"`  // default xhttp-reality
	GearOrder    []GearID `json:"gear_order,omitempty"`   // escalation ladder
	Seed         int64    `json:"seed,omitempty"`         // deterministic PRNG seed (Invariant #1)
	BatteryMode  bool     `json:"battery_mode,omitempty"` // reduces padding/churn for mobile/laptop battery

	// REALITY & TLS camouflage (Gears 1, 2, 3)
	SNI            string   `json:"sni,omitempty"`
	SNIPool        []string `json:"sni_pool,omitempty"`
	PublicKey      string   `json:"public_key,omitempty"`      // REALITY pbk
	ShortID        string   `json:"short_id,omitempty"`        // REALITY sid
	SpiderX        string   `json:"spider_x,omitempty"`        // REALITY spx
	Fingerprint    string   `json:"fingerprint,omitempty"`     // uTLS: chrome | firefox | safari | randomized
	PostQuantumKey string   `json:"post_quantum_key,omitempty"`// optional Xray VLESS ML-KEM-768 encryption string

	// XHTTP anti-16KB & anti-ML shaping (Gear 1 & Gear 4)
	XHTTPMode        string              `json:"xhttp_mode,omitempty"`        // "auto" | "packet-up" | "stream-up" | "stream-one"
	XHTTPPath        string              `json:"xhttp_path,omitempty"`        // e.g. "/api/v2/assets"
	XHTTPHost        string              `json:"xhttp_host,omitempty"`        // optional Host header / CDN domain
	XPaddingBytes    string              `json:"x_padding_bytes,omitempty"`   // e.g. "100-900"
	XPaddingObfsMode bool                `json:"x_padding_obfs_mode"`         // Referer/header padding (defeats path-length ML)
	XMux             XMuxConfig          `json:"xmux"`
	DownloadSplit    DownloadSplitConfig `json:"download_split"`

	// AnyTLS fallback parameters (Gear 3, native sing-box 1.14)
	AnyTLSPort     int      `json:"anytls_port,omitempty"`
	AnyTLSSNI      string   `json:"anytls_sni,omitempty"` // Must match TLS certificate CN/SAN on VPS
	AnyTLSPassword string   `json:"anytls_password,omitempty"`
	PaddingScheme  []string `json:"padding_scheme,omitempty"`

	// CDN camouflage parameters (Gear 4)
	CDNAddress string `json:"cdn_address,omitempty"`
	CDNPort    int    `json:"cdn_port,omitempty"`
	CDNDomain  string `json:"cdn_domain,omitempty"`
	CDNPath    string `json:"cdn_path,omitempty"`

	// RU Whitelist Bridge cascade parameters (Gear 5: e.g. Moscow -> Italy)
	BridgeAddress string   `json:"bridge_address,omitempty"`
	BridgePort    int      `json:"bridge_port,omitempty"`
	BridgeSNI     string   `json:"bridge_sni,omitempty"`
	BridgeSNIPool []string `json:"bridge_sni_pool,omitempty"`
	BridgeOnly    bool     `json:"bridge_only,omitempty"` // Omit hidden EU exit IP from exported bridge bundles

	// TLS Fragment / Disorder & Shaping
	TLSFragment   TLSFragmentConfig `json:"tls_fragment"`
	PaddingBudget float64           `json:"padding_budget,omitempty"` // 0.0..0.15 (default 0.12)
	MTU           int               `json:"mtu,omitempty"`            // 576..1500 (default 1380)

	// Handshake & Active-Probing resilience
	HandshakeTimeoutMs int    `json:"handshake_timeout_ms,omitempty"`
	PSK                string `json:"psk,omitempty"` // optional base64url 32-byte key for native Aegis probe/splice auth

	// Modular user/provider extensions (Custom Features)
	CustomFeatures   []CustomFeature `json:"custom_features,omitempty"`
	LockedByProvider bool            `json:"locked_by_provider,omitempty"`
}

// CryptoRandSeed returns a non-zero cryptographically random int64 seed for live sessions (prevents fleet-wide Seed=42 fingerprint).
func CryptoRandSeed() int64 {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return 1337
	}
	v := int64(binary.BigEndian.Uint64(b[:]) & 0x7fffffffffffffff)
	if v == 0 {
		v = 1337
	}
	return v
}

// DefaultBridgeSNIPool lists domestic RU TLS 1.3 + H2 SNIs for mobile ASN whitelists (Moscow -> Italy bridge).
func DefaultBridgeSNIPool() []string {
	return []string{"vk.com", "ya.ru", "ozon.ru", "yandex.ru", "max.ru"}
}

// RandomAnyTLSPaddingScheme generates a per-deployment non-default AnyTLS padding scheme (avoids static 30-30 / 9-9 fingerprint).
func RandomAnyTLSPaddingScheme() []string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	stop := 6 + int(b[0]%4)
	p0Lo := 16 + int(b[1]%24)
	p0Hi := p0Lo + 28 + int(b[2]%40)
	p3Lo := 32 + int(b[3]%64)
	p3Hi := p3Lo + 120 + int(b[4]%240)
	return []string{
		fmt.Sprintf("stop=%d", stop),
		fmt.Sprintf("0=%d-%d", p0Lo, p0Hi),
		"1=120-480",
		"2=380-560,c,480-960,c,480-960,c,480-960",
		fmt.Sprintf("3=%d-%d,480-980", p3Lo, p3Hi),
		"4=480-980",
		"5=480-980",
		"6=480-980",
	}
}

// GenerateREALITYKeyPair creates a genuine X25519 REALITY private/public keypair (base64url raw) and 8-byte hex shortId.
func GenerateREALITYKeyPair() (privateKey, publicKey, shortID string, err error) {
	priv, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return "", "", "", err
	}
	return base64.RawURLEncoding.EncodeToString(priv.Bytes()),
		base64.RawURLEncoding.EncodeToString(priv.PublicKey().Bytes()),
		GenerateRandomShortID(),
		nil
}

// DefaultConfig returns the battle-tuned zero-config VALTIS-Aegis defaults ready for RF TSPU + China GFW + ML defense.
func DefaultConfig() Config {
	return Config{
		Name:             "VALTIS-Aegis",
		ServerPort:       443,
		Mode:             "auto",
		ActiveGear:       GearXHTTPReality,
		GearOrder:        append([]GearID(nil), DefaultGearOrder...),
		Seed:             42,
		SNI:              "www.microsoft.com",
		SNIPool:          []string{"www.microsoft.com", "www.apple.com", "dl.google.com", "cdn.jsdelivr.net"},
		BridgeSNI:        "vk.com",
		BridgeSNIPool:    DefaultBridgeSNIPool(),
		Fingerprint:      "chrome",
		XHTTPMode:        "auto",
		XHTTPPath:        "/static/js/app",
		XPaddingBytes:    "100-960",
		XPaddingObfsMode: true,
		XMux: XMuxConfig{
			Enabled:          true,
			MaxConcurrency:   "8-16",
			MaxConnections:   0, // Xray-core forbids specifying maxConnections together with maxConcurrency
			CMaxReuseTimes:   "16-64",
			HMaxRequestTimes: "64-256",
			HMaxReusableSecs: "60-240",
			HKeepAlivePeriod: -1, // -1 explicitly disables idle H2/H3 keep-alive pings in Xray-core (Invariant #4)
		},
		TLSFragment: TLSFragmentConfig{
			Mode:          "stealth",
			LengthRange:   "40-90",
			IntervalRange: "10-35",
		},
		PaddingScheme: []string{
			"stop=7",
			"0=24-72",
			"1=120-480",
			"2=380-560,c,480-960,c,480-960,c,480-960",
			"3=48-160,480-980",
			"4=480-980",
			"5=480-980",
			"6=480-980",
		},
		PaddingBudget:      DefaultPaddingBudget,
		MTU:                1380,
		HandshakeTimeoutMs: 4000,
		CustomFeatures:     DefaultBuiltinFeatures(),
	}
}

// EffectiveDialHost returns the actual TCP endpoint contacted for gear (preventing EU exit IP leaks during RU-Bridge / CDN).
func (c Config) EffectiveDialHost(gear GearID) (string, int) {
	if !IsValidGear(gear) {
		gear = c.ActiveGear
	}
	switch gear {
	case GearRUBridge:
		if strings.TrimSpace(c.BridgeAddress) != "" {
			p := c.BridgePort
			if p <= 0 {
				p = 443
			}
			return strings.TrimSpace(c.BridgeAddress), p
		}
	case GearXHTTPCDN:
		if strings.TrimSpace(c.CDNAddress) != "" || strings.TrimSpace(c.CDNDomain) != "" {
			h := strings.TrimSpace(c.CDNAddress)
			if h == "" {
				h = strings.TrimSpace(c.CDNDomain)
			}
			p := c.CDNPort
			if p <= 0 {
				p = 443
			}
			return h, p
		}
	case GearAnyTLSPad:
		p := c.AnyTLSPort
		if p <= 0 {
			p = c.ServerPort
		}
		if p <= 0 {
			p = 443
		}
		return strings.TrimSpace(c.Server), p
	}
	p := c.ServerPort
	if p <= 0 {
		p = 443
	}
	return strings.TrimSpace(c.Server), p
}

// EffectiveAnyTLSSNI returns the dedicated AnyTLS certificate domain (avoiding SNI mismatch with REALITY donor).
func (c Config) EffectiveAnyTLSSNI() string {
	if s := strings.TrimSpace(c.AnyTLSSNI); s != "" {
		return s
	}
	if s := strings.TrimSpace(c.CDNDomain); s != "" {
		return s
	}
	return strings.TrimSpace(c.Server)
}

// EffectiveBridgeSNI returns a domestic RU mobile-whitelisted SNI for Moscow -> EU bridge resilience.
func (c Config) EffectiveBridgeSNI() string {
	if s := strings.TrimSpace(c.BridgeSNI); s != "" {
		return s
	}
	if len(c.BridgeSNIPool) > 0 && strings.TrimSpace(c.BridgeSNIPool[0]) != "" {
		return strings.TrimSpace(c.BridgeSNIPool[0])
	}
	return "vk.com"
}

// NormalizeAndValidate populates safe defaults and rejects unsafe or malformed protocol configurations.
func (c *Config) NormalizeAndValidate() error {
	c.Server = strings.TrimSpace(c.Server)
	if c.Server == "" {
		return errors.New("aegis: server address is required")
	}
	if c.ServerPort <= 0 {
		c.ServerPort = 443
	}
	if c.ServerPort > 65535 {
		return fmt.Errorf("aegis: invalid server_port %d", c.ServerPort)
	}
	c.UUID = strings.TrimSpace(c.UUID)
	if c.UUID == "" {
		c.UUID = "00000000-0000-4000-8000-000000000001"
	}
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode != "pinned" {
		c.Mode = "auto"
	}
	if !IsValidGear(c.ActiveGear) {
		c.ActiveGear = GearXHTTPReality
	}
	if len(c.GearOrder) == 0 {
		c.GearOrder = append([]GearID(nil), DefaultGearOrder...)
	} else {
		validOrder := make([]GearID, 0, len(c.GearOrder))
		seen := make(map[GearID]bool, len(c.GearOrder))
		for _, g := range c.GearOrder {
			if IsValidGear(g) && !seen[g] {
				seen[g] = true
				validOrder = append(validOrder, g)
			}
		}
		if len(validOrder) == 0 {
			validOrder = append([]GearID(nil), DefaultGearOrder...)
		}
		c.GearOrder = validOrder
	}
	if c.Seed == 0 {
		c.Seed = 42
	}
	c.SNI = strings.TrimSpace(c.SNI)
	if c.SNI == "" {
		if len(c.SNIPool) > 0 && strings.TrimSpace(c.SNIPool[0]) != "" {
			c.SNI = strings.TrimSpace(c.SNIPool[0])
		} else {
			c.SNI = "www.microsoft.com"
		}
	}
	if len(c.SNIPool) == 0 {
		c.SNIPool = []string{c.SNI, "www.apple.com", "dl.google.com"}
	}
	c.Fingerprint = strings.ToLower(strings.TrimSpace(c.Fingerprint))
	switch c.Fingerprint {
	case "chrome", "firefox", "safari", "edge", "ios", "android", "randomized":
	default:
		c.Fingerprint = "chrome"
	}
	c.XHTTPMode = strings.ToLower(strings.TrimSpace(c.XHTTPMode))
	switch c.XHTTPMode {
	case "auto", "packet-up", "stream-up", "stream-one":
	default:
		c.XHTTPMode = "auto"
	}
	if strings.TrimSpace(c.XHTTPPath) == "" {
		c.XHTTPPath = "/api/v2/assets"
	}
	if !strings.HasPrefix(c.XHTTPPath, "/") {
		c.XHTTPPath = "/" + c.XHTTPPath
	}
	if strings.TrimSpace(c.XPaddingBytes) == "" {
		c.XPaddingBytes = "100-900"
	}
	if c.XMux.HKeepAlivePeriod >= 0 {
		c.XMux.HKeepAlivePeriod = -1
	}
	if pq := strings.TrimSpace(c.PostQuantumKey); pq != "" {
		if strings.EqualFold(pq, "none") {
			c.PostQuantumKey = ""
		} else if !strings.HasPrefix(strings.ToLower(pq), "mlkem768x25519plus.") {
			return fmt.Errorf("aegis: invalid post_quantum_key %q (expected Xray mlkem768x25519plus.<mode>.<rtt>.<key>)", pq)
		}
	}
	if c.DownloadSplit.Enabled {
		sec := strings.ToLower(strings.TrimSpace(c.DownloadSplit.Security))
		if sec == "" {
			c.DownloadSplit.Security = "tls"
		} else if sec != "tls" && sec != "reality" {
			return fmt.Errorf("aegis: unsafe download_split.security %q (must be tls or reality)", c.DownloadSplit.Security)
		} else {
			c.DownloadSplit.Security = sec
		}
	}
	if len(c.BridgeSNIPool) == 0 {
		c.BridgeSNIPool = DefaultBridgeSNIPool()
	}
	if strings.TrimSpace(c.BridgeSNI) == "" {
		c.BridgeSNI = c.BridgeSNIPool[0]
	}
	switch strings.ToLower(strings.TrimSpace(c.TLSFragment.Mode)) {
	case "off", "stealth", "disorder", "aggressive":
		c.TLSFragment.Mode = strings.ToLower(strings.TrimSpace(c.TLSFragment.Mode))
	default:
		c.TLSFragment.Mode = "stealth"
	}
	if strings.TrimSpace(c.TLSFragment.LengthRange) == "" {
		c.TLSFragment.LengthRange = "40-90"
	}
	if strings.TrimSpace(c.TLSFragment.IntervalRange) == "" {
		c.TLSFragment.IntervalRange = "10-35"
	}
	if c.PaddingBudget < 0 || c.PaddingBudget > MaxPaddingBudget {
		return fmt.Errorf("aegis: padding_budget %.3f outside safe bounds [0.00..%.2f]", c.PaddingBudget, MaxPaddingBudget)
	}
	if c.PaddingBudget == 0 && !c.BatteryMode {
		c.PaddingBudget = DefaultPaddingBudget
	}
	if c.MTU == 0 {
		c.MTU = 1380
	}
	if c.MTU < 576 || c.MTU > 1500 {
		return fmt.Errorf("aegis: mtu %d outside [576..1500]", c.MTU)
	}
	if c.HandshakeTimeoutMs <= 0 {
		c.HandshakeTimeoutMs = 4000
	} else if c.HandshakeTimeoutMs < 500 {
		c.HandshakeTimeoutMs = 500
	} else if c.HandshakeTimeoutMs > 30000 {
		c.HandshakeTimeoutMs = 30000
	}
	if c.ServerPort > 65535 || c.AnyTLSPort > 65535 || c.CDNPort > 65535 || c.BridgePort > 65535 {
		return errors.New("aegis: port out of valid range [1..65535]")
	}
	if strings.ContainsAny(c.Server+c.SNI+c.UUID+c.BridgeAddress+c.CDNDomain, "\r\n") {
		return errors.New("aegis: control characters rejected in endpoint/credentials")
	}
	if c.AnyTLSPort <= 0 {
		c.AnyTLSPort = c.ServerPort
	}
	if c.CDNPort <= 0 {
		c.CDNPort = 443
	}
	if c.BridgePort <= 0 {
		c.BridgePort = 443
	}
	if len(c.PaddingScheme) == 0 {
		c.PaddingScheme = append([]string(nil), DefaultConfig().PaddingScheme...)
	}
	for _, f := range c.CustomFeatures {
		if err := ValidateFeature(f); err != nil {
			return err
		}
	}
	return nil
}

// IsValidGear reports whether g is one of the 5 canonical VALTIS-Aegis gears.
func IsValidGear(g GearID) bool {
	switch g {
	case GearXHTTPReality, GearVisionReality, GearAnyTLSPad, GearXHTTPCDN, GearRUBridge:
		return true
	default:
		return false
	}
}

// DecodePSK decodes the optional 32-byte PSK or derives a cryptographically strong 32-byte key via HKDF-SHA256
// over the full UUID + PublicKey material (zero truncation or weak XOR).
func (c Config) DecodePSK() ([]byte, error) {
	if s := strings.TrimSpace(c.PSK); s != "" {
		for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.StdEncoding, base64.RawStdEncoding} {
			if b, err := enc.DecodeString(s); err == nil && len(b) >= 32 {
				return b[:32], nil
			}
		}
		if b, err := hex.DecodeString(s); err == nil && len(b) >= 32 {
			return b[:32], nil
		}
		return nil, errors.New("aegis: malformed psk (expected >=32-byte base64url or hex)")
	}
	ikm := []byte(c.UUID + "|" + c.PublicKey + "|" + c.Server)
	r := hkdf.New(sha256.New, ikm, []byte("valtis-aegis-psk-salt-v2"), []byte("valtis-aegis-psk-v2"))
	out := make([]byte, 32)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, err
	}
	return out, nil
}

// EncodeURI serializes a VALTIS-Aegis configuration into a compact native `valtis-aegis://` link
// containing all 5 adaptive gears and enabled custom features.
// When BridgeOnly=true and BridgeAddress is configured, strips the EU exit Server/CDN/DownloadSplit
// from the serialized payload so the hidden EU IP is NEVER leaked (04m9).
func EncodeURI(cfg Config) (string, error) {
	if err := cfg.NormalizeAndValidate(); err != nil {
		return "", err
	}
	exportCfg := cfg
	if exportCfg.BridgeOnly && strings.TrimSpace(exportCfg.BridgeAddress) != "" {
		exportCfg.Server = exportCfg.BridgeAddress
		exportCfg.ServerPort = exportCfg.BridgePort
		exportCfg.CDNAddress = ""
		exportCfg.CDNDomain = ""
		exportCfg.DownloadSplit = DownloadSplitConfig{}
		exportCfg.ActiveGear = GearRUBridge
	}
	name := strings.TrimSpace(exportCfg.Name)
	if name == "" {
		name = "VALTIS-Aegis"
	}
	raw, err := json.Marshal(exportCfg)
	if err != nil {
		return "", fmt.Errorf("aegis: marshal uri payload: %w", err)
	}
	payload := base64.RawURLEncoding.EncodeToString(raw)
	return URIScheme + payload + "#" + url.PathEscape(name), nil
}

// ParseURI parses either a JSON-bundled `valtis-aegis://<base64url>#Name` URI
// OR an authority-style `valtis-aegis://<uuid>@<host>:<port>?pbk=...&sni=...&gear=...#Name` URI.
func ParseURI(rawURI string) (Config, error) {
	s := strings.TrimSpace(rawURI)
	lower := strings.ToLower(s)
	var body string
	switch {
	case strings.HasPrefix(lower, URIScheme):
		body = s[len(URIScheme):]
	case strings.HasPrefix(lower, AliasURIScheme):
		body = s[len(AliasURIScheme):]
	default:
		return Config{}, errors.New("aegis: URI must start with valtis-aegis:// or aegis://")
	}

	var fragName string
	if idx := strings.IndexByte(body, '#'); idx >= 0 {
		if dec, err := url.PathUnescape(body[idx+1:]); err == nil {
			fragName = strings.TrimSpace(dec)
		} else {
			fragName = strings.TrimSpace(body[idx+1:])
		}
		body = body[:idx]
	}

	// Format 1: Base64URL-encoded full JSON config (supports all 5 gears + CustomFeatures)
	if len(body) > 65536 {
		return Config{}, errors.New("aegis: URI payload exceeds 64 KB safety limit")
	}
	if !strings.Contains(body, "@") && !strings.Contains(body, ":") {
		for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.StdEncoding, base64.RawStdEncoding} {
			if decoded, err := enc.DecodeString(strings.TrimSpace(body)); err == nil && len(decoded) > 0 && decoded[0] == '{' {
				cfg := DefaultConfig()
				if err := json.Unmarshal(decoded, &cfg); err != nil {
					return Config{}, fmt.Errorf("aegis: invalid json payload: %w", err)
				}
				// Never trust untrusted URI JSON claiming provider admin lock (04m10)!
				cfg.LockedByProvider = false
				if fragName != "" && strings.TrimSpace(cfg.Name) == "" {
					cfg.Name = fragName
				}
				if err := cfg.NormalizeAndValidate(); err != nil {
					return Config{}, err
				}
				return cfg, nil
			}
		}
	}

	// Format 2: Authority URI valtis-aegis://<uuid>@<host>:<port>?sni=...&pbk=...&sid=...&gear=...&mode=...#Name
	u, err := url.Parse("valtis-aegis://" + body)
	if err != nil {
		return Config{}, fmt.Errorf("aegis: malformed URI: %w", err)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return Config{}, errors.New("aegis: missing server host in URI")
	}
	port := 443
	if ps := u.Port(); ps != "" {
		if n, perr := strconv.Atoi(ps); perr == nil && n > 0 && n <= 65535 {
			port = n
		}
	}
	cfg := DefaultConfig()
	cfg.Server = host
	cfg.ServerPort = port
	if u.User != nil && strings.TrimSpace(u.User.Username()) != "" {
		cfg.UUID = strings.TrimSpace(u.User.Username())
	}
	if fragName != "" {
		cfg.Name = fragName
	} else {
		cfg.Name = "VALTIS-Aegis · " + host
	}
	q := u.Query()
	if v := strings.TrimSpace(q.Get("sni")); v != "" {
		cfg.SNI = v
		cfg.SNIPool = []string{v, "www.microsoft.com", "www.apple.com"}
	}
	if v := strings.TrimSpace(q.Get("sni_pool")); v != "" {
		var pool []string
		for _, item := range strings.Split(v, ",") {
			if t := strings.TrimSpace(item); t != "" {
				pool = append(pool, t)
			}
		}
		if len(pool) > 0 {
			cfg.SNIPool = pool
			if cfg.SNI == "" {
				cfg.SNI = pool[0]
			}
		}
	}
	if v := strings.TrimSpace(q.Get("pbk")); v != "" {
		cfg.PublicKey = v
	}
	if v := strings.TrimSpace(q.Get("sid")); v != "" {
		cfg.ShortID = v
	}
	if v := strings.TrimSpace(q.Get("spx")); v != "" {
		cfg.SpiderX = v
	}
	if v := strings.TrimSpace(q.Get("fp")); v != "" {
		cfg.Fingerprint = v
	}
	if v := strings.TrimSpace(q.Get("pq")); v != "" {
		cfg.PostQuantumKey = v
	}
	if v := strings.TrimSpace(q.Get("encryption")); v != "" && !strings.EqualFold(v, "none") {
		cfg.PostQuantumKey = v
	}
	if v := strings.TrimSpace(q.Get("gear")); v != "" && IsValidGear(GearID(v)) {
		cfg.ActiveGear = GearID(v)
	}
	if v := strings.TrimSpace(q.Get("mode")); v != "" {
		cfg.Mode = v
	}
	if v := strings.TrimSpace(q.Get("xhttp_mode")); v != "" {
		cfg.XHTTPMode = v
	}
	if v := strings.TrimSpace(q.Get("path")); v != "" {
		cfg.XHTTPPath = v
	}
	if v := strings.TrimSpace(q.Get("host")); v != "" {
		cfg.XHTTPHost = v
	}
	if v := strings.TrimSpace(q.Get("xpad")); v != "" {
		cfg.XPaddingBytes = v
	}
	if v := strings.TrimSpace(q.Get("frag")); v != "" {
		cfg.TLSFragment.Mode = v
	}
	if v := strings.TrimSpace(q.Get("anytls_pass")); v != "" {
		cfg.AnyTLSPassword = v
	}
	if v := strings.TrimSpace(q.Get("anytls_port")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 65535 {
			cfg.AnyTLSPort = n
		}
	}
	if v := strings.TrimSpace(q.Get("cdn_host")); v != "" {
		cfg.CDNDomain = v
		if cfg.CDNAddress == "" {
			cfg.CDNAddress = v
		}
	}
	if v := strings.TrimSpace(q.Get("cdn_addr")); v != "" {
		cfg.CDNAddress = v
	}
	if v := strings.TrimSpace(q.Get("bridge")); v != "" {
		cfg.BridgeAddress = v
	}
	if v := strings.TrimSpace(q.Get("bridge_sni")); v != "" {
		cfg.BridgeSNI = v
	}
	if v := strings.TrimSpace(q.Get("psk")); v != "" {
		cfg.PSK = v
	}
	if v := strings.TrimSpace(q.Get("seed")); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n != 0 {
			cfg.Seed = n
		}
	}
	if v := strings.TrimSpace(q.Get("battery")); v == "1" || strings.EqualFold(v, "true") {
		cfg.BatteryMode = true
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// GenerateRandomShortID produces a valid 8-byte hex shortId for REALITY server setup.
func GenerateRandomShortID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
