package provider

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	Version           int                           `json:"version,omitempty"`
	ProviderID        string                        `json:"provider_id,omitempty"`
	PublicKey         string                        `json:"public_key,omitempty"`
	Signature         string                        `json:"signature,omitempty"`
	Brand             BrandConfig                   `json:"brand"`
	SubscriptionURL   string                        `json:"subscription_url,omitempty"`
	PingEndpoint      string                        `json:"ping_endpoint,omitempty"`
	AllowedPingTypes   []string                      `json:"allowed_ping_types,omitempty"`
	AllowedProtocols   []string                      `json:"allowed_protocols,omitempty"`
	AllowedTunnelModes []string                      `json:"allowed_tunnel_modes,omitempty"`
	DefaultTunnelMode  string                        `json:"default_tunnel_mode,omitempty"`
	LockedSettings     map[string]any                `json:"locked_settings,omitempty"`
	PacketDefaults    *packet.TuningConfig          `json:"packet_defaults,omitempty"`
	PacketConstraints *packet.Constraints           `json:"packet_constraints,omitempty"`
	CustomProtocols   []registry.CustomProtocolSpec `json:"custom_protocols,omitempty"`
	Routing           *ProviderRouting              `json:"routing,omitempty"`
	Servers           []ProviderServerEntry         `json:"servers,omitempty"`
	UpdateChannel     string                        `json:"update_channel,omitempty"`
}

// ActiveState is the resolved provider status exposed to React via Wails v3 bindings.
type ActiveState struct {
	Enabled          bool                          `json:"enabled"`
	Verified         bool                          `json:"verified"`
	Source           string                        `json:"source"` // "vanilla" | "embedded" | "remote" | "cache"
	ConfigURL        string                        `json:"configUrl,omitempty"`
	ProviderID       string                        `json:"providerId,omitempty"`
	Brand            BrandConfig                   `json:"brand"`
	SubscriptionURL  string                        `json:"subscriptionUrl,omitempty"`
	PingEndpoint     string                        `json:"pingEndpoint,omitempty"`
	AllowedPingTypes   []string                      `json:"allowedPingTypes,omitempty"`
	AllowedProtocols   []string                      `json:"allowedProtocols,omitempty"`
	AllowedTunnelModes []string                      `json:"allowedTunnelModes,omitempty"`
	DefaultTunnelMode  string                        `json:"defaultTunnelMode,omitempty"`
	Locks              []LockInfo                    `json:"locks,omitempty"`
	CustomProtocols  []registry.CustomProtocolSpec `json:"customProtocols,omitempty"`
	UpdateChannel    string                        `json:"updateChannel,omitempty"`
	LastUpdatedUnix  int64                         `json:"lastUpdatedUnix,omitempty"`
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
	if raw == "" || raw == "{}" {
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
	mu         sync.RWMutex
	cachePath  string
	configURL  string
	pinnedPub  string
	source     string
	active     *RemoteConfig
	updatedAt  time.Time
	httpClient *http.Client
	rng        *rand.Rand
}

// NewManager initializes a Provider Manager, loading any embedded provider config first, then local cache.
func NewManager(cachePath string, seed int64) *Manager {
	if seed == 0 {
		seed = 42
	}
	m := &Manager{
		cachePath:  cachePath,
		source:     "vanilla",
		httpClient: &http.Client{Timeout: 8 * time.Second},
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

// NextRefreshInterval returns a deterministic 24h +/- 2h jittered refresh duration (Invariant #1 and #4).
func (m *Manager) NextRefreshInterval() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	// 22h..26h in seconds
	jitterSec := m.rng.Int63n(4*3600) - 2*3600
	return time.Duration(24*3600+jitterSec) * time.Second
}

// LoadFromURL fetches a RemoteConfig from urlStr, validates its Ed25519 signature, caches it locally,
// and activates it immediately without restarting the client.
func (m *Manager) LoadFromURL(urlStr, pinnedPubKey string) (ActiveState, error) {
	u := strings.TrimSpace(urlStr)
	if u == "" {
		return m.State(), errors.New("provider: remote config URL is empty")
	}
	resp, err := m.httpClient.Get(u)
	if err != nil {
		return m.State(), fmt.Errorf("provider: fetch %s: %w", u, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return m.State(), fmt.Errorf("provider: remote config HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return m.State(), fmt.Errorf("provider: read body: %w", err)
	}
	return m.ApplyRawJSON(body, pinnedPubKey, "remote", u)
}

// ApplyRawJSON parses, verifies Ed25519 signature, saves to cache, and activates raw provider JSON.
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
	m.active = &cfg
	m.source = source
	if configURL != "" {
		m.configURL = configURL
	}
	if pinnedPubKey != "" {
		m.pinnedPub = pinnedPubKey
	}
	m.updatedAt = time.Now()
	cachePath := m.cachePath
	m.mu.Unlock()

	if cachePath != "" {
		writeAtomicProvider(cachePath, raw)
		if strings.TrimSpace(pinnedPubKey) != "" {
			writeAtomicProvider(cachePath+".pin", []byte(strings.TrimSpace(pinnedPubKey)))
		}
	}
	return m.State(), nil
}

func writeAtomicProvider(path string, data []byte) {
	dir := filepath.Dir(path)
	_ = os.MkdirAll(dir, 0o700)
	f, err := os.CreateTemp(dir, ".prov-tmp-*")
	if err != nil {
		return
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return
	}
	_ = os.Chmod(tmp, 0o600)
	if os.Rename(tmp, path) != nil {
		_ = os.Remove(tmp)
	}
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

// ResetToVanilla clears any active remote provider config and restores vanilla VALTIS mode.
func (m *Manager) ResetToVanilla() ActiveState {
	m.mu.Lock()
	m.active = nil
	m.source = "vanilla"
	m.configURL = ""
	cachePath := m.cachePath
	m.mu.Unlock()
	if cachePath != "" {
		_ = os.Remove(cachePath)
		_ = os.Remove(cachePath + ".pin")
	}
	return m.State()
}

// ActiveConfig returns a pointer copy of the currently active RemoteConfig (nil in vanilla mode).
func (m *Manager) ActiveConfig() *RemoteConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.active == nil {
		return nil
	}
	cp := *m.active
	return &cp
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
		Enabled:          true,
		Verified:         true,
		Source:           m.source,
		ConfigURL:        m.configURL,
		ProviderID:       m.active.ProviderID,
		Brand:            m.active.Brand.Normalize(true),
		SubscriptionURL:  m.active.SubscriptionURL,
		PingEndpoint:     m.active.PingEndpoint,
		AllowedPingTypes:   append([]string(nil), m.active.AllowedPingTypes...),
		AllowedProtocols:   append([]string(nil), m.active.AllowedProtocols...),
		AllowedTunnelModes: append([]string(nil), m.active.AllowedTunnelModes...),
		DefaultTunnelMode:  m.active.DefaultTunnelMode,
		Locks:              locks,
		CustomProtocols:  append([]registry.CustomProtocolSpec(nil), m.active.CustomProtocols...),
		UpdateChannel:    m.active.UpdateChannel,
		LastUpdatedUnix:  m.updatedAt.Unix(),
	}
}
