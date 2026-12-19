package genup

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const (
	TypeName            = "valtis-genup"
	TypeAlias           = "genup"
	MaxPaddingBudget    = 0.15
	DefaultSeed         = int64(42)
	DefaultMTU          = 1380
	DefaultTimeoutMs    = 3500
	DefaultTriggerDrops = 2
)

// TransportMode enumerates GenUp adaptive carrier transports.
type TransportMode string

const (
	TransportAuto TransportMode = "auto"
	TransportUDP  TransportMode = "udp"
	TransportTCP  TransportMode = "tcp"
	TransportTLS  TransportMode = "tls"
)

// DefaultFallbackLadder defines the deterministic fallback order under sustained DPI blocking.
var DefaultFallbackLadder = []string{
	"valtis-genup",
	"valtis-ghost",
	"valtis-anchor",
	"valtis-apex",
	"cascade",
}

// Config configures a VALTIS GenUp composite outbound (Chameleon + UDPN + UPGen).
// Compatible with sing-box CustomOutbound JSON and genup:// URI encoding.
type Config struct {
	Server               string        `json:"server"`
	ServerPort           uint16        `json:"server_port,omitempty"`
	PublicKey            string        `json:"public_key"`
	PSK                  string        `json:"psk"`
	SNIDonors            []string      `json:"sni_donors,omitempty"`
	Profile              string        `json:"profile,omitempty"`   // "adaptive" | "https" | "http3" | "dtls"
	Transport            TransportMode `json:"transport,omitempty"` // "auto" | "udp" | "tcp" | "tls"
	Seed                 int64         `json:"seed,omitempty"`
	BudgetPadding        float64       `json:"budget_padding,omitempty"`
	MTU                  int           `json:"mtu,omitempty"`
	AdaptiveTriggerDrops int           `json:"adaptive_trigger_drops,omitempty"`
	FallbackChain        []string      `json:"fallback_chain,omitempty"`
	HandshakeTimeoutMs   int           `json:"handshake_timeout_ms,omitempty"`
}

// NormalizeAndValidate populates safe defaults and rejects malformed parameters.
func (c *Config) NormalizeAndValidate() error {
	c.Server = strings.TrimSpace(c.Server)
	if c.Server == "" {
		return errors.New("genup: server is required")
	}
	if c.ServerPort == 0 {
		c.ServerPort = 443
	}
	if _, err := c.DecodePublicKey(); err != nil {
		return err
	}
	if _, err := c.DecodePSK(); err != nil {
		return err
	}
	if len(c.SNIDonors) == 0 {
		c.SNIDonors = []string{"www.microsoft.com", "www.cloudflare.com", "cdn.jsdelivr.net"}
	}
	if c.Profile == "" {
		c.Profile = "adaptive"
	}
	switch c.Profile {
	case "adaptive", "https", "http3", "dtls":
	default:
		return fmt.Errorf("genup: unsupported profile %q", c.Profile)
	}
	if c.Transport == "" {
		c.Transport = TransportAuto
	}
	switch c.Transport {
	case TransportAuto, TransportUDP, TransportTCP, TransportTLS:
	default:
		return fmt.Errorf("genup: unsupported transport %q", c.Transport)
	}
	if c.Seed == 0 {
		c.Seed = DefaultSeed
	}
	if c.BudgetPadding < 0 {
		return errors.New("genup: budget_padding cannot be negative")
	}
	if c.BudgetPadding == 0 {
		c.BudgetPadding = 0.12
	}
	if c.BudgetPadding > MaxPaddingBudget {
		return fmt.Errorf("genup: budget_padding %.4f exceeds max %.2f", c.BudgetPadding, MaxPaddingBudget)
	}
	if c.MTU == 0 {
		c.MTU = DefaultMTU
	}
	if c.MTU < 576 || c.MTU > 9000 {
		return fmt.Errorf("genup: mtu %d out of bounds [576..9000]", c.MTU)
	}
	if c.AdaptiveTriggerDrops <= 0 {
		c.AdaptiveTriggerDrops = DefaultTriggerDrops
	}
	if len(c.FallbackChain) == 0 {
		c.FallbackChain = append([]string(nil), DefaultFallbackLadder...)
	}
	if c.HandshakeTimeoutMs <= 0 {
		c.HandshakeTimeoutMs = DefaultTimeoutMs
	}
	return nil
}

// DecodePSK decodes the 32-byte base64/base64url pre-shared key.
func (c Config) DecodePSK() ([]byte, error) {
	b, err := decodeKeyBase64(c.PSK)
	if err != nil || len(b) != 32 {
		return nil, errors.New("genup: psk must be a 32-byte base64url/base64 key")
	}
	return b, nil
}

// DecodePublicKey decodes the 32-byte X25519 server static public key.
func (c Config) DecodePublicKey() ([]byte, error) {
	b, err := decodeKeyBase64(c.PublicKey)
	if err != nil || len(b) != 32 {
		return nil, errors.New("genup: public_key must be a 32-byte base64url/base64 X25519 key")
	}
	return b, nil
}

func decodeKeyBase64(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("empty key")
	}
	for _, enc := range []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	} {
		if b, err := enc.DecodeString(s); err == nil {
			return b, nil
		}
	}
	return nil, errors.New("invalid base64 key")
}

// EncodeURI serializes Config into a compact interoperable genup://base64url(...)#name URI.
func (c Config) EncodeURI(name string) (string, error) {
	if err := c.NormalizeAndValidate(); err != nil {
		return "", err
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	b64 := base64.RawURLEncoding.EncodeToString(raw)
	if strings.TrimSpace(name) == "" {
		return "genup://" + b64, nil
	}
	return "genup://" + b64 + "#" + url.QueryEscape(strings.TrimSpace(name)), nil
}

// ParseURI parses either `genup://base64(json)#Name`, `valtis-genup://base64(json)#Name`,
// or query-style `genup://psk@host:port?pk=...&sni=...#Name`.
func ParseURI(uri string) (Config, string, error) {
	s := strings.TrimSpace(uri)
	lower := strings.ToLower(s)
	var rest string
	switch {
	case strings.HasPrefix(lower, "genup://"):
		rest = s[len("genup://"):]
	case strings.HasPrefix(lower, "valtis-genup://"):
		rest = s[len("valtis-genup://"):]
	case strings.HasPrefix(lower, "vltis-genup://"):
		rest = s[len("vltis-genup://"):]
	default:
		return Config{}, "", errors.New("genup: unsupported URI scheme")
	}

	name := ""
	if idx := strings.IndexByte(rest, '#'); idx >= 0 {
		if unesc, err := url.QueryUnescape(rest[idx+1:]); err == nil {
			name = strings.TrimSpace(unesc)
		} else {
			name = strings.TrimSpace(rest[idx+1:])
		}
		rest = rest[:idx]
	}

	// Compact base64(JSON) form when there is no '@' and no '?'
	if !strings.Contains(rest, "@") && !strings.Contains(rest, "?") {
		if decoded, err := decodeKeyBase64(rest); err == nil {
			var cfg Config
			if err := json.Unmarshal(decoded, &cfg); err == nil {
				if err := cfg.NormalizeAndValidate(); err != nil {
					return Config{}, "", err
				}
				return cfg, name, nil
			}
		}
	}

	// Standard URL query form: genup://<psk>@host:port?pk=<pk>&sni=a,b&profile=adaptive&seed=42
	u, err := url.Parse("genup://" + rest)
	if err != nil {
		return Config{}, "", fmt.Errorf("genup: invalid URI: %w", err)
	}
	q := u.Query()
	port := uint16(443)
	if pStr := u.Port(); pStr != "" {
		pNum, err := strconv.Atoi(pStr)
		if err != nil || pNum <= 0 || pNum > 65535 {
			return Config{}, "", fmt.Errorf("genup: invalid port %q", pStr)
		}
		port = uint16(pNum)
	}
	psk := ""
	if u.User != nil {
		psk = u.User.Username()
	}
	if qp := strings.TrimSpace(q.Get("psk")); qp != "" {
		psk = qp
	}
	pk := strings.TrimSpace(q.Get("pk"))
	if pk == "" {
		pk = strings.TrimSpace(q.Get("public_key"))
	}
	var donors []string
	if sni := strings.TrimSpace(q.Get("sni")); sni != "" {
		for _, part := range strings.Split(sni, ",") {
			if d := strings.TrimSpace(part); d != "" {
				donors = append(donors, d)
			}
		}
	}
	seed := DefaultSeed
	if sv := strings.TrimSpace(q.Get("seed")); sv != "" {
		if n, err := strconv.ParseInt(sv, 10, 64); err == nil && n != 0 {
			seed = n
		}
	}
	budget := 0.12
	if bv := strings.TrimSpace(q.Get("budget")); bv != "" {
		if f, err := strconv.ParseFloat(bv, 64); err == nil {
			budget = f
		}
	}
	cfg := Config{
		Server:        u.Hostname(),
		ServerPort:    port,
		PublicKey:     pk,
		PSK:           psk,
		SNIDonors:     donors,
		Profile:       strings.TrimSpace(q.Get("profile")),
		Transport:     TransportMode(strings.TrimSpace(q.Get("transport"))),
		Seed:          seed,
		BudgetPadding: budget,
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		return Config{}, "", err
	}
	return cfg, name, nil
}
