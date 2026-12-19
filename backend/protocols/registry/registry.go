package registry

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/adapter/outbound"
	"github.com/sagernet/sing-box/log"

	"valtis-next/backend/protocols/anchor"
	"valtis-next/backend/protocols/apex"
	"valtis-next/backend/protocols/ghost"
)

var (
	// BuiltInBases lists the built-in VALTIS protocols that plugin protocols can extend.
	BuiltInBases = []string{ghost.TypeName, anchor.TypeName, apex.TypeName}

	reservedPrefixes = []string{
		"vltis-ghost://", "vltis-anchor://", "vltis-apex://",
		"vless://", "vmess://", "trojan://", "ss://", "hy2://", "hysteria2://",
		"tuic://", "socks://", "socks5://", "http://", "https://",
	}

	validCiphers = []string{"chacha20-poly1305", "aes-256-gcm"}
	validKEX     = []string{"x25519"}
	validFrags   = []string{"off", "stealth", "aggressive"}
	validUTLS    = []string{"chrome", "firefox", "safari", "randomized"}

	ErrUntrustedProvider = errors.New("registry: provider signature not in trusted whitelist")
	ErrUnknownBase       = errors.New("registry: unknown base protocol")
	ErrUnsafeOverride    = errors.New("registry: unsafe security override rejected")
)

// ProtocolOverrides describes validated parameter overrides layered over a built-in VALTIS base protocol.
type ProtocolOverrides struct {
	Cipher        string   `json:"cipher,omitempty"`
	KEX           string   `json:"kex,omitempty"`
	PaddingBudget *float64 `json:"padding_budget,omitempty"`
	SNIPool       []string `json:"sni_pool,omitempty"`
	Fragment      string   `json:"fragment,omitempty"`
	UTLS          string   `json:"uTLS,omitempty"`
	ALPN          []string `json:"alpn,omitempty"`
	MTU           int      `json:"mtu,omitempty"`
	BatteryMode   *bool    `json:"battery_mode,omitempty"`
	Seed          int64    `json:"seed,omitempty"`
}

// CustomProtocolSpec defines a provider plugin protocol registered dynamically without recompilation.
type CustomProtocolSpec struct {
	Name       string            `json:"name"`
	URIPrefix  string            `json:"uri_prefix"`
	Base       string            `json:"base"`
	Overrides  ProtocolOverrides `json:"overrides"`
	CompatURI  string            `json:"compat_uri,omitempty"`
	Notes      string            `json:"notes,omitempty"`
	ProviderID string            `json:"provider_id,omitempty"`
}

// ParsedCustomProfile is the parsed endpoint and ready-to-run sing-box outbound map produced from a custom URI.
type ParsedCustomProfile struct {
	Name     string
	Protocol string
	Base     string
	Address  string
	Port     int
	RawURI   string
	Outbound map[string]any
}

// Registry manages built-in and provider-registered custom protocols backed by sing-box CustomOutbound.
type Registry struct {
	mu               sync.RWMutex
	trustedProviders map[string]bool
	specsByName      map[string]CustomProtocolSpec
	specsByPrefix    map[string]CustomProtocolSpec
}

// New creates a new protocol registry with built-in GHOST/ANCHOR/APEX support.
func New() *Registry {
	return &Registry{
		trustedProviders: make(map[string]bool),
		specsByName:      make(map[string]CustomProtocolSpec),
		specsByPrefix:    make(map[string]CustomProtocolSpec),
	}
}

// TrustProvider adds a verified provider public key / ID to the whitelist permitted to register custom protocols.
func (r *Registry) TrustProvider(providerID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if id := strings.TrimSpace(providerID); id != "" {
		r.trustedProviders[id] = true
	}
}

// ValidateSpec verifies base protocol, URI prefix, and cryptographic safety of every override.
func ValidateSpec(spec CustomProtocolSpec) error {
	name := strings.ToLower(strings.TrimSpace(spec.Name))
	if name == "" || strings.ContainsAny(name, " \t\r\n/") {
		return errors.New("registry: protocol name must be non-empty without whitespace")
	}
	if slices.Contains(BuiltInBases, name) {
		return fmt.Errorf("registry: cannot overwrite built-in protocol %q", name)
	}
	prefix := strings.ToLower(strings.TrimSpace(spec.URIPrefix))
	if !strings.HasSuffix(prefix, "://") || len(prefix) < 5 {
		return fmt.Errorf("registry: uri_prefix %q must end with ://", spec.URIPrefix)
	}
	if slices.Contains(reservedPrefixes, prefix) {
		return fmt.Errorf("registry: uri_prefix %q collides with reserved built-in scheme", prefix)
	}

	base := strings.ToLower(strings.TrimSpace(spec.Base))
	if !slices.Contains(BuiltInBases, base) {
		return fmt.Errorf("%w: %q (allowed: %v)", ErrUnknownBase, spec.Base, BuiltInBases)
	}

	ov := spec.Overrides
	if ov.Cipher != "" {
		c := strings.ToLower(strings.TrimSpace(ov.Cipher))
		if !slices.Contains(validCiphers, c) {
			return fmt.Errorf("%w: cipher %q is forbidden (allowed: %v)", ErrUnsafeOverride, ov.Cipher, validCiphers)
		}
	}
	if ov.KEX != "" {
		k := strings.ToLower(strings.TrimSpace(ov.KEX))
		if !slices.Contains(validKEX, k) {
			return fmt.Errorf("%w: kex %q is forbidden (allowed: %v)", ErrUnsafeOverride, ov.KEX, validKEX)
		}
	}
	if ov.PaddingBudget != nil {
		if *ov.PaddingBudget < 0.0 || *ov.PaddingBudget > 0.15 {
			return fmt.Errorf("%w: padding_budget %.3f must be within [0.00..0.15]", ErrUnsafeOverride, *ov.PaddingBudget)
		}
	}
	if ov.Fragment != "" && !slices.Contains(validFrags, strings.ToLower(strings.TrimSpace(ov.Fragment))) {
		return fmt.Errorf("%w: unsupported fragment mode %q", ErrUnsafeOverride, ov.Fragment)
	}
	if ov.UTLS != "" && !slices.Contains(validUTLS, strings.ToLower(strings.TrimSpace(ov.UTLS))) {
		return fmt.Errorf("%w: unsupported uTLS profile %q", ErrUnsafeOverride, ov.UTLS)
	}
	if ov.MTU != 0 && (ov.MTU < 576 || ov.MTU > 1500) {
		return fmt.Errorf("%w: mtu %d outside [576..1500]", ErrUnsafeOverride, ov.MTU)
	}
	return nil
}

// Register validates and registers a provider custom protocol. Caller must pass a verified providerID
// present in the trusted provider whitelist (populated after Ed25519 remote config verification).
func (r *Registry) Register(providerID string, spec CustomProtocolSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	pid := strings.TrimSpace(providerID)
	if pid == "" || !r.trustedProviders[pid] {
		return fmt.Errorf("%w: %q", ErrUntrustedProvider, providerID)
	}
	if err := ValidateSpec(spec); err != nil {
		return err
	}
	spec.Name = strings.ToLower(strings.TrimSpace(spec.Name))
	spec.URIPrefix = strings.ToLower(strings.TrimSpace(spec.URIPrefix))
	spec.Base = strings.ToLower(strings.TrimSpace(spec.Base))
	spec.ProviderID = pid

	r.specsByName[spec.Name] = spec
	r.specsByPrefix[spec.URIPrefix] = spec
	return nil
}

// List returns all registered custom protocol specifications.
func (r *Registry) List() []CustomProtocolSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]CustomProtocolSpec, 0, len(r.specsByName))
	for _, s := range r.specsByName {
		out = append(out, s)
	}
	return out
}

// HasPrefix reports whether rawURI matches any registered custom protocol prefix.
func (r *Registry) HasPrefix(rawURI string) bool {
	_, ok := r.matchPrefix(rawURI)
	return ok
}

func (r *Registry) matchPrefix(rawURI string) (CustomProtocolSpec, bool) {
	lower := strings.ToLower(strings.TrimSpace(rawURI))
	r.mu.RLock()
	defer r.mu.RUnlock()
	for prefix, spec := range r.specsByPrefix {
		if strings.HasPrefix(lower, prefix) {
			return spec, true
		}
	}
	return CustomProtocolSpec{}, false
}

// ParseURI parses a provider custom protocol URI such as:
//   - acme-vpn://<base64url-json>
//   - acme-vpn://<pubkey>@<host>:<port>?psk=<psk>&seed=42#Name
// and returns a sing-box-ready outbound map merged with the spec's validated overrides.
func (r *Registry) ParseURI(rawURI string) (ParsedCustomProfile, error) {
	trimmed := strings.TrimSpace(rawURI)
	spec, ok := r.matchPrefix(trimmed)
	if !ok {
		return ParsedCustomProfile{}, fmt.Errorf("registry: no registered custom protocol matches %q", trimmed)
	}

	body := strings.TrimSpace(trimmed[len(spec.URIPrefix):])
	if body == "" {
		return ParsedCustomProfile{}, fmt.Errorf("registry: empty payload for %s", spec.URIPrefix)
	}

	// Format 1: <prefix><base64/base64url JSON> (optionally with #fragment)
	fragName := ""
	b64Part := body
	if hashIdx := strings.Index(body, "#"); hashIdx >= 0 {
		b64Part = body[:hashIdx]
		if dec, err := url.QueryUnescape(body[hashIdx+1:]); err == nil {
			fragName = strings.TrimSpace(dec)
		}
	}
	if decoded, ok := tryDecodeBase64JSON(b64Part); ok {
		return buildProfileFromJSON(spec, trimmed, fragName, decoded)
	}

	// Format 2: standard URI authority <pubkey>@<host>:<port>?psk=...#Name
	u, err := url.Parse("https://" + body)
	if err != nil || strings.TrimSpace(u.Hostname()) == "" {
		return ParsedCustomProfile{}, fmt.Errorf("registry: malformed %s uri", spec.URIPrefix)
	}
	port := 443
	if pStr := u.Port(); pStr != "" {
		if p, err := strconv.Atoi(pStr); err == nil && p > 0 && p <= 65535 {
			port = p
		}
	}
	q := u.Query()
	name := fragName
	if name == "" {
		name = spec.Name + " " + u.Hostname()
	}

	ob := buildMergedOutbound(spec, u.Hostname(), port, u.User.Username(), q.Get("psk"), q.Get("seed"))
	return ParsedCustomProfile{
		Name:     name,
		Protocol: spec.Name,
		Base:     spec.Base,
		Address:  u.Hostname(),
		Port:     port,
		RawURI:   trimmed,
		Outbound: ob,
	}, nil
}

// RegisterWithSingBox registers all active custom plugin protocols onto sing-box's outbound.Registry
// as real CustomOutbounds delegating to their validated base (GHOST, ANCHOR, or APEX) with overrides applied.
func (r *Registry) RegisterWithSingBox(obReg *outbound.Registry) {
	if obReg == nil {
		return
	}
	r.mu.RLock()
	specs := make([]CustomProtocolSpec, 0, len(r.specsByName))
	for _, s := range r.specsByName {
		specs = append(specs, s)
	}
	r.mu.RUnlock()

	for _, spec := range specs {
		sp := spec
		switch sp.Base {
		case ghost.TypeName:
			outbound.Register[ghost.Config](obReg, sp.Name, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, opts ghost.Config) (adapter.Outbound, error) {
				applyGhostOverrides(&opts, sp.Overrides)
				return ghost.NewOutbound(ctx, router, logger, tag, opts)
			})
		case anchor.TypeName:
			outbound.Register[anchor.Config](obReg, sp.Name, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, opts anchor.Config) (adapter.Outbound, error) {
				applyAnchorOverrides(&opts, sp.Overrides)
				return anchor.NewOutbound(ctx, router, logger, tag, opts)
			})
		case apex.TypeName:
			outbound.Register[apex.Config](obReg, sp.Name, func(ctx context.Context, router adapter.Router, logger log.ContextLogger, tag string, opts apex.Config) (adapter.Outbound, error) {
				if sp.Overrides.Seed != 0 && opts.Seed == 0 {
					opts.Seed = sp.Overrides.Seed
				}
				return apex.NewOutbound(ctx, router, logger, tag, opts)
			})
		}
	}
}

func applyGhostOverrides(opts *ghost.Config, ov ProtocolOverrides) {
	if strings.EqualFold(ov.Cipher, "aes-256-gcm") {
		opts.PreferAESGCM = true
	} else if strings.EqualFold(ov.Cipher, "chacha20-poly1305") {
		opts.PreferAESGCM = false
	}
	if ov.PaddingBudget != nil {
		opts.BudgetPadding = *ov.PaddingBudget
	}
	if len(ov.SNIPool) > 0 {
		opts.SNIDonors = append([]string(nil), ov.SNIPool...)
	}
	if ov.MTU >= 576 && ov.MTU <= 1500 {
		opts.MTU = ov.MTU
	}
	if ov.Seed != 0 && opts.Seed == 0 {
		opts.Seed = ov.Seed
	}
}

func applyAnchorOverrides(opts *anchor.Config, ov ProtocolOverrides) {
	if ov.BatteryMode != nil {
		opts.BatteryMode = *ov.BatteryMode
	}
	if ov.Seed != 0 && opts.Seed == 0 {
		opts.Seed = ov.Seed
	}
}

func buildProfileFromJSON(spec CustomProtocolSpec, rawURI, fragName string, obj map[string]any) (ParsedCustomProfile, error) {
	host, _ := obj["server"].(string)
	if host == "" {
		host, _ = obj["host"].(string)
	}
	if host == "" {
		return ParsedCustomProfile{}, fmt.Errorf("registry: %s JSON missing server/host", spec.URIPrefix)
	}
	port := 443
	if pf, ok := obj["server_port"].(float64); ok && pf > 0 {
		port = int(pf)
	} else if pf, ok := obj["port"].(float64); ok && pf > 0 {
		port = int(pf)
	}
	name := fragName
	if name == "" {
		if n, _ := obj["name"].(string); n != "" {
			name = n
		} else if n, _ := obj["tag"].(string); n != "" {
			name = n
		} else {
			name = spec.Name + " " + host
		}
	}
	pub, _ := obj["server_public_key"].(string)
	psk, _ := obj["psk"].(string)
	seedStr := ""
	if sf, ok := obj["seed"].(float64); ok && sf != 0 {
		seedStr = strconv.FormatInt(int64(sf), 10)
	}
	ob := buildMergedOutbound(spec, host, port, pub, psk, seedStr)
	return ParsedCustomProfile{
		Name:     name,
		Protocol: spec.Name,
		Base:     spec.Base,
		Address:  host,
		Port:     port,
		RawURI:   rawURI,
		Outbound: ob,
	}, nil
}

func buildMergedOutbound(spec CustomProtocolSpec, host string, port int, pub, psk, seedStr string) map[string]any {
	seed := spec.Overrides.Seed
	if parsed, err := strconv.ParseInt(seedStr, 10, 64); err == nil && parsed != 0 {
		seed = parsed
	}
	if seed == 0 {
		seed = 42
	}
	ob := map[string]any{
		"type":        spec.Name,
		"server":      host,
		"server_port": port,
		"seed":        seed,
	}
	if pub != "" {
		if spec.Base == ghost.TypeName {
			ob["public_key"] = pub
		} else {
			ob["server_public_key"] = pub
		}
	}
	if psk != "" {
		ob["psk"] = psk
	}
	if spec.Base == ghost.TypeName {
		cipher := "chacha20-poly1305"
		if spec.Overrides.Cipher != "" {
			cipher = strings.ToLower(spec.Overrides.Cipher)
		}
		ob["prefer_aes_gcm"] = cipher == "aes-256-gcm"
		pad := 0.10
		if spec.Overrides.PaddingBudget != nil {
			pad = *spec.Overrides.PaddingBudget
		}
		ob["budget_padding"] = pad
		if len(spec.Overrides.SNIPool) > 0 {
			ob["sni_donors"] = append([]string(nil), spec.Overrides.SNIPool...)
		} else {
			ob["sni_donors"] = []string{"www.microsoft.com"}
		}
	}
	if spec.Base == apex.TypeName {
		ob["mode"] = "native"
	}
	return ob
}

func tryDecodeBase64JSON(raw string) (map[string]any, bool) {
	clean := strings.TrimSpace(raw)
	if clean == "" || strings.Contains(clean, "@") {
		return nil, false
	}
	encs := []*base64.Encoding{
		base64.RawURLEncoding,
		base64.URLEncoding,
		base64.RawStdEncoding,
		base64.StdEncoding,
	}
	for _, enc := range encs {
		b, err := enc.DecodeString(clean)
		if err != nil {
			continue
		}
		var obj map[string]any
		if err := json.Unmarshal(b, &obj); err == nil && len(obj) > 0 {
			return obj, true
		}
	}
	return nil, false
}
