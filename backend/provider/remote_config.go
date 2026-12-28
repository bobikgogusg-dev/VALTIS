package provider

import (
	"context"
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"valtis-next/backend/packet"
	"valtis-next/backend/protocols/registry"
)

//go:embed embedded_config.json
var embeddedConfigJSON []byte

var (
	ErrMissingSignature = errors.New("provider: remote config signature is missing")
	ErrInvalidSignature = errors.New("provider: Ed25519 signature verification failed")
	ErrMissingPublicKey = errors.New("provider: Ed25519 public_key is missing")
	ErrVersionDowngrade = errors.New("provider: remote config version downgrade rejected")
)

// ProviderRouting carries optional provider-supplied routing rules.
type ProviderRouting struct {
	Rules []map[string]any `json:"rules,omitempty"`
}

// ProviderServerEntry describes a provider pool server (also used in Phase K load balancing).
type ProviderServerEntry struct {
	Name   string `json:"name"`
	URI    string `json:"uri"`
	Region string `json:"region,omitempty"`
	Weight int    `json:"weight,omitempty"`
}

// RemoteConfig is the signed provider whitelabel and policy manifest.
type RemoteConfig struct {
	Version            int                           `json:"version,omitempty"`
	ProviderID         string                        `json:"provider_id,omitempty"`
	PublicKey          string                        `json:"public_key,omitempty"`
	Signature          string                        `json:"signature,omitempty"`
	Brand              BrandConfig                   `json:"brand"`
	SubscriptionURL    string                        `json:"subscription_url,omitempty"`
	PingEndpoint       string                        `json:"ping_endpoint,omitempty"`
	AllowedPingTypes   []string                      `json:"allowed_ping_types,omitempty"`
	AllowedProtocols   []string                      `json:"allowed_protocols,omitempty"`
	AllowedTunnelModes []string                      `json:"allowed_tunnel_modes,omitempty"`
	DefaultTunnelMode  string                        `json:"default_tunnel_mode,omitempty"`
	LockedSettings     map[string]any                `json:"locked_settings,omitempty"`
	PacketDefaults     *packet.TuningConfig          `json:"packet_defaults,omitempty"`
	PacketConstraints  *packet.Constraints           `json:"packet_constraints,omitempty"`
	CustomProtocols    []registry.CustomProtocolSpec `json:"custom_protocols,omitempty"`
	Routing            *ProviderRouting              `json:"routing,omitempty"`
	Servers            []ProviderServerEntry         `json:"servers,omitempty"`
	UpdateChannel      string                        `json:"update_channel,omitempty"`
}

// ActiveState is the resolved provider status exposed to React via Wails v3 bindings.
type ActiveState struct {
	Enabled            bool                          `json:"enabled"`
	Verified           bool                          `json:"verified"`
	Source             string                        `json:"source"` // "vanilla" | "embedded" | "remote" | "cache"
	ConfigURL          string                        `json:"configUrl,omitempty"`
	ProviderID         string                        `json:"providerId,omitempty"`
	Brand              BrandConfig                   `json:"brand"`
	SubscriptionURL    string                        `json:"subscriptionUrl,omitempty"`
	PingEndpoint       string                        `json:"pingEndpoint,omitempty"`
	AllowedPingTypes   []string                      `json:"allowedPingTypes,omitempty"`
	AllowedProtocols   []string                      `json:"allowedProtocols,omitempty"`
	AllowedTunnelModes []string                      `json:"allowedTunnelModes,omitempty"`
	DefaultTunnelMode  string                        `json:"defaultTunnelMode,omitempty"`
	Locks              []LockInfo                    `json:"locks,omitempty"`
	CustomProtocols    []registry.CustomProtocolSpec `json:"customProtocols,omitempty"`
	UpdateChannel      string                        `json:"updateChannel,omitempty"`
	LastUpdatedUnix    int64                         `json:"lastUpdatedUnix,omitempty"`
}

func isDisallowedProviderIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip4 := ip.To4(); ip4 != nil {
		ip = ip4
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	// Block CGNAT 100.64.0.0/10 and benchmark 198.18.0.0/15
	if ip4 := ip.To4(); ip4 != nil {
		if ip4[0] == 0 || (ip4[0] == 100 && ip4[1] >= 64 && ip4[1] <= 127) || (ip4[0] == 198 && (ip4[1] == 18 || ip4[1] == 19)) {
			return true
		}
	}
	return false
}

func isDisallowedProviderHost(rawHost string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rawHost)), ".")
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".home.arpa") {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return isDisallowedProviderIP(ip)
	}
	return false
}

func validateProviderURL(raw string, allowLoopback bool) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return nil, errors.New("provider: invalid remote config URL")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return nil, errors.New("provider: remote config URL must use https://")
	}
	if !allowLoopback && isDisallowedProviderHost(u.Hostname()) {
		return nil, errors.New("provider: remote config URL targets a disallowed local or private host")
	}
	return u, nil
}

func cloneRemoteConfig(src *RemoteConfig) *RemoteConfig {
	if src == nil {
		return nil
	}
	cp := *src
	if src.Brand.ShowPoweredBy != nil {
		v := *src.Brand.ShowPoweredBy
		cp.Brand.ShowPoweredBy = &v
	}
	if src.AllowedPingTypes != nil {
		cp.AllowedPingTypes = append([]string(nil), src.AllowedPingTypes...)
	}
	if src.AllowedProtocols != nil {
		cp.AllowedProtocols = append([]string(nil), src.AllowedProtocols...)
	}
	if src.AllowedTunnelModes != nil {
		cp.AllowedTunnelModes = append([]string(nil), src.AllowedTunnelModes...)
	}
	if src.LockedSettings != nil {
		cp.LockedSettings = make(map[string]any, len(src.LockedSettings))
		for k, v := range src.LockedSettings {
			cp.LockedSettings[k] = v
		}
	}
	if src.PacketDefaults != nil {
		pd := *src.PacketDefaults
		if pd.SNIPool != nil {
			pd.SNIPool = append([]string(nil), pd.SNIPool...)
		}
		if pd.UserSNIPool != nil {
			pd.UserSNIPool = append([]string(nil), pd.UserSNIPool...)
		}
		if pd.ALPN != nil {
			pd.ALPN = append([]string(nil), pd.ALPN...)
		}
		cp.PacketDefaults = &pd
	}
	if src.PacketConstraints != nil {
		pc := cloneConstraints(src.PacketConstraints)
		cp.PacketConstraints = &pc
	}
	if src.CustomProtocols != nil {
		cp.CustomProtocols = append([]registry.CustomProtocolSpec(nil), src.CustomProtocols...)
	}
	if src.Servers != nil {
		cp.Servers = append([]ProviderServerEntry(nil), src.Servers...)
	}
	return &cp
}

// canonicalSignPayload serializes RemoteConfig with Signature cleared so Ed25519 verification is deterministic.
func canonicalSignPayload(cfg RemoteConfig) ([]byte, error) {
	cp := cfg
	cp.Signature = ""
	return json.Marshal(cp)
}

// SignConfig signs a RemoteConfig using the provider's Ed25519 private key and populates PublicKey & Signature.
func SignConfig(priv ed25519.PrivateKey, cfg *RemoteConfig) error {
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("provider: invalid ed25519 private key length")
	}
	pub := priv.Public().(ed25519.PublicKey)
	cfg.PublicKey = base64.StdEncoding.EncodeToString(pub)
	if cfg.ProviderID == "" {
		cfg.ProviderID = cfg.PublicKey
	}
	payload, err := canonicalSignPayload(*cfg)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(priv, payload)
	cfg.Signature = base64.StdEncoding.EncodeToString(sig)
	return nil
}

// VerifySignature validates the Ed25519 signature of a RemoteConfig strictly against expectedPubKey.
// NEVER falls back to the untrusted cfg.PublicKey inside the JSON (prevents arbitrary self-signed provider injection).
func VerifySignature(cfg RemoteConfig, expectedPubKey string) error {
	if strings.TrimSpace(cfg.Signature) == "" {
		return ErrMissingSignature
	}
	pubStr := strings.TrimSpace(expectedPubKey)
	if pubStr == "" {
		return ErrMissingPublicKey
	}
	pubBytes, err := base64.StdEncoding.DecodeString(pubStr)
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return ErrMissingPublicKey
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(cfg.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return ErrInvalidSignature
	}
	payload, err := canonicalSignPayload(cfg)
	if err != nil {
		return err
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), payload, sigBytes) {
		return ErrInvalidSignature
	}
	return nil
}

// LoadEmbedded parses the optional build-time embedded provider config (`embedded_config.json`).
// Returns (nil, nil) in vanilla VALTIS builds.
func LoadEmbedded() (*RemoteConfig, error) {
	cleaned := strings.TrimPrefix(string(embeddedConfigJSON), "\uFEFF")
	raw := strings.TrimSpace(cleaned)
	if raw == "" || raw == "{}" || raw == "{ }" {
		return nil, nil
	}
	var cfg RemoteConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("provider: parse embedded config: %w", err)
	}
	if cfg.Brand.Name == "" && cfg.SubscriptionURL == "" && len(cfg.CustomProtocols) == 0 {
		return nil, nil
	}
	if err := VerifySignature(cfg, cfg.PublicKey); err != nil {
		return nil, fmt.Errorf("provider: embedded config signature invalid: %w", err)
	}
	return &cfg, nil
}

// Manager loads, verifies, caches, and exposes active Provider Mode settings.
type Manager struct {
	mu                   sync.RWMutex
	cachePath            string
	configURL            string
	pinnedPub            string
	source               string
	active               *RemoteConfig
	updatedAt            time.Time
	httpClient           *http.Client
	rng                  *rand.Rand
	allowLoopbackForTest bool
}

// NewManager initializes a Provider Manager, loading any embedded provider config first, then local cache.
func NewManager(cachePath string, seed int64) *Manager {
	if seed == 0 {
		seed = 42
	}
	m := &Manager{
		cachePath:  cachePath,
		source:     "vanilla",
		httpClient: newSafeProviderHTTPClient("", false),
		rng:        rand.New(rand.NewSource(seed)),
	}
	if emb, err := LoadEmbedded(); err == nil && emb != nil {
		m.active = emb
		m.source = "embedded"
		m.updatedAt = time.Now()
	} else if cachePath != "" {
		_ = m.LoadFromCache()
	}
	return m
}

func newSafeProviderHTTPClient(proxyURL string, allowLoopback bool) *http.Client {
	dialer := &net.Dialer{Timeout: 8 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if !allowLoopback {
				host, port, err := net.SplitHostPort(addr)
				if err != nil {
					return nil, err
				}
				if isDisallowedProviderHost(host) {
					return nil, errors.New("provider: blocked private/loopback address")
				}
				ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
				if err != nil || len(ips) == 0 {
					return nil, fmt.Errorf("provider: dns lookup failed: %w", err)
				}
				for _, ip := range ips {
					if isDisallowedProviderIP(ip.IP) {
						return nil, errors.New("provider: resolved private/loopback IP blocked")
					}
				}
				return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
			}
			return dialer.DialContext(ctx, network, addr)
		},
	}
	if strings.TrimSpace(proxyURL) != "" {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil && pu.Host != "" {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 3 {
				return errors.New("provider: too many redirects")
			}
			if _, err := validateProviderURL(req.URL.String(), allowLoopback); err != nil {
				return err
			}
			return nil
		},
	}
}

// CachePath returns the configured local cache file path.
func (m *Manager) CachePath() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cachePath
}

// EnableTestLoopbackTLS permits https://127.0.0.1 with a custom TLS test client strictly inside `go test` binaries.
func (m *Manager) EnableTestLoopbackTLS(client *http.Client) {
	if !testing.Testing() || client == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.allowLoopbackForTest = true
	m.httpClient = client
}

// NextRefreshInterval returns a deterministic 24h +/- 2h jittered refresh duration (Invariant #1 and #4).
func (m *Manager) NextRefreshInterval() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 22h..26h in seconds
	jitterSec := m.rng.Int63n(4*3600) - 2*3600
	return time.Duration(24*3600+jitterSec) * time.Second
}

// LoadFromURL fetches a RemoteConfig over HTTPS (with SSRF protection), verifies Ed25519 signature, caches, and activates.
func (m *Manager) LoadFromURL(urlStr, pinnedPubKey string) (ActiveState, error) {
	return m.LoadFromURLWithProxy(urlStr, pinnedPubKey, "")
}

// LoadFromURLWithProxy fetches a RemoteConfig cleanly, routing through proxyURL when active VPN is connected.
func (m *Manager) LoadFromURLWithProxy(urlStr, pinnedPubKey, proxyURL string) (ActiveState, error) {
	u := strings.TrimSpace(urlStr)
	if u == "" {
		return m.State(), errors.New("provider: remote config URL is empty")
	}
	m.mu.RLock()
	allowLoop := m.allowLoopbackForTest
	baseClient := m.httpClient
	m.mu.RUnlock()

	if _, err := validateProviderURL(u, allowLoop); err != nil {
		return m.State(), err
	}

	client := baseClient
	if strings.TrimSpace(proxyURL) != "" {
		pu, perr := url.Parse(strings.TrimSpace(proxyURL))
		if perr != nil || pu.Host == "" {
			return m.State(), errors.New("provider: invalid proxy URL for remote config fetch")
		}
		client = newSafeProviderHTTPClient(proxyURL, allowLoop)
	} else if client == nil {
		client = newSafeProviderHTTPClient("", allowLoop)
	}

	resp, err := client.Get(u)
	if err != nil {
		return m.State(), fmt.Errorf("provider: fetch failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return m.State(), fmt.Errorf("provider: remote config HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil {
		return m.State(), fmt.Errorf("provider: read body: %w", err)
	}
	if len(body) > 2<<20 {
		return m.State(), errors.New("provider: remote config exceeds 2 MiB limit")
	}
	return m.ApplyRawJSON(body, pinnedPubKey, "remote", u)
}

// ApplyRawJSON parses, verifies Ed25519 signature, rejects version downgrades, saves to cache, and activates raw provider JSON.
func (m *Manager) ApplyRawJSON(raw []byte, pinnedPubKey, source, configURL string) (ActiveState, error) {
	cleaned := []byte(strings.TrimPrefix(string(raw), "\uFEFF"))
	var cfg RemoteConfig
	if err := json.Unmarshal(cleaned, &cfg); err != nil {
		return m.State(), fmt.Errorf("provider: invalid json: %w", err)
	}
	if err := VerifySignature(cfg, pinnedPubKey); err != nil {
		return m.State(), err
	}
	if cfg.ProviderID == "" {
		cfg.ProviderID = cfg.PublicKey
	}

	m.mu.Lock()
	// Reject version downgrade for the same provider key (protects against replay of older signed manifests).
	if m.active != nil && m.active.PublicKey == cfg.PublicKey && cfg.Version > 0 && m.active.Version > 0 && cfg.Version < m.active.Version {
		m.mu.Unlock()
		return m.State(), fmt.Errorf("%w: got v%d < active v%d", ErrVersionDowngrade, cfg.Version, m.active.Version)
	}
	m.active = cloneRemoteConfig(&cfg)
	m.source = source
	if configURL != "" {
		m.configURL = configURL
	} else if source != "cache" {
		m.configURL = ""
	}
	if pinnedPubKey != "" {
		m.pinnedPub = strings.TrimSpace(pinnedPubKey)
	}
	m.updatedAt = time.Now()
	cachePath := m.cachePath
	m.mu.Unlock()

	if cachePath != "" && source != "cache" {
		if err := writeAtomicProvider(cachePath, raw); err != nil {
			return m.State(), fmt.Errorf("provider: cache write failed: %w", err)
		}
		if strings.TrimSpace(pinnedPubKey) != "" {
			if err := writeAtomicProvider(cachePath+".pin", []byte(strings.TrimSpace(pinnedPubKey))); err != nil {
				return m.State(), fmt.Errorf("provider: cache pin write failed: %w", err)
			}
		}
	}
	return m.State(), nil
}

func writeAtomicProvider(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".prov-tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Chmod(tmp, 0o600)
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// LoadFromCache restores a previously verified RemoteConfig from local disk cache.
func (m *Manager) LoadFromCache() error {
	m.mu.RLock()
	p := m.cachePath
	pinned := strings.TrimSpace(m.pinnedPub)
	m.mu.RUnlock()
	if p == "" {
		return errors.New("provider: cache path not configured")
	}
	if pinned == "" {
		if pinBytes, err := os.ReadFile(p + ".pin"); err == nil {
			pinned = strings.TrimSpace(string(pinBytes))
		}
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	_, err = m.ApplyRawJSON(raw, pinned, "cache", "")
	return err
}

// ResetToVanilla clears any active remote provider config and pinned key, restoring vanilla VALTIS mode.
func (m *Manager) ResetToVanilla() ActiveState {
	m.mu.Lock()
	m.active = nil
	m.source = "vanilla"
	m.configURL = ""
	m.pinnedPub = ""
	cachePath := m.cachePath
	m.mu.Unlock()
	if cachePath != "" {
		_ = os.Remove(cachePath)
		_ = os.Remove(cachePath + ".pin")
	}
	return m.State()
}

// ActiveConfig returns an isolated deep copy of the currently active RemoteConfig (nil in vanilla mode).
func (m *Manager) ActiveConfig() *RemoteConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return cloneRemoteConfig(m.active)
}

// State returns the normalized Provider ActiveState for React UI rendering and policy enforcement.
func (m *Manager) State() ActiveState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.active == nil {
		return ActiveState{
			Enabled:  false,
			Verified: false,
			Source:   "vanilla",
			Brand:    DefaultBrand(),
		}
	}
	_, _, locks := BuildPacketPolicy(m.active)
	return ActiveState{
		Enabled:            true,
		Verified:           true,
		Source:             m.source,
		ConfigURL:          m.configURL,
		ProviderID:         m.active.ProviderID,
		Brand:              m.active.Brand.Normalize(true),
		SubscriptionURL:    m.active.SubscriptionURL,
		PingEndpoint:       m.active.PingEndpoint,
		AllowedPingTypes:   append([]string(nil), m.active.AllowedPingTypes...),
		AllowedProtocols:   append([]string(nil), m.active.AllowedProtocols...),
		AllowedTunnelModes: append([]string(nil), m.active.AllowedTunnelModes...),
		DefaultTunnelMode:  m.active.DefaultTunnelMode,
		Locks:              locks,
		CustomProtocols:    append([]registry.CustomProtocolSpec(nil), m.active.CustomProtocols...),
		UpdateChannel:      m.active.UpdateChannel,
		LastUpdatedUnix:    m.updatedAt.Unix(),
	}
}
