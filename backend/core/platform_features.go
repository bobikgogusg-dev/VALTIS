package core

import (
	"fmt"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"valtis-next/backend/packet"
	"valtis-next/backend/ping"
	"valtis-next/backend/protocols/registry"
	"valtis-next/backend/provider"
	"valtis-next/backend/tunnel"
)

var (
	globalCustomRegMu sync.RWMutex
	globalCustomReg   = registry.New()
)

// ActiveCustomRegistry returns the process-wide validated custom protocol registry.
func ActiveCustomRegistry() *registry.Registry {
	globalCustomRegMu.RLock()
	defer globalCustomRegMu.RUnlock()
	return globalCustomReg
}

func (s *CoreService) initPlatformFeatures(cacheDir string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pingEngine == nil {
		s.pingEngine = ping.NewEngine(ping.DefaultConfig())
	}
	if s.packetTuning.MTU == 0 {
		s.packetTuning = packet.DefaultTuningConfig()
	}
	if s.packetConstraints.MaxMTU == 0 {
		s.packetConstraints = packet.DefaultConstraints()
	}
	if s.protoRegistry == nil {
		s.protoRegistry = ActiveCustomRegistry()
	}
	cachePath := ""
	if cacheDir != "" {
		cachePath = filepath.Join(cacheDir, "provider_config_cache.json")
	}
	if s.providerMgr == nil || (cachePath != "" && s.providerMgr.CachePath() != cachePath) {
		s.providerMgr = provider.NewManager(cachePath, s.settings.Seed)
	}
	s.applyActiveProviderLocked()
}

// applyActiveProviderLocked reconciles packet constraints, ping policy, tunnel policy, and custom protocols.
// Returns true when an active tunnel session violated the newly applied provider policy and must be stopped outside s.mu!
func (s *CoreService) applyActiveProviderLocked() bool {
	if s.providerMgr == nil {
		return false
	}
	cfg := s.providerMgr.ActiveConfig()
	if cfg == nil {
		s.packetConstraints = packet.DefaultConstraints()
		if s.pingEngine != nil {
			s.pingEngine.ApplyProviderPolicy(ping.AllPingTypes, "", map[string]bool{})
		}
		if s.tunnelEng != nil {
			return s.tunnelEng.SetProviderPolicy(tunnel.ProviderPolicy{})
		}
		return false
	}

	// 1. Apply packet defaults + locks (Invariant #11)
	provBase, cons, _ := provider.BuildPacketPolicy(cfg)
	s.packetConstraints = cons
	s.packetTuning = packet.Resolve(provBase, s.packetTuning, cons)

	// 2. Apply ping restrictions and provider endpoint
	if s.pingEngine != nil {
		pingLocks := map[string]bool{}
		for k := range cfg.LockedSettings {
			kl := strings.ToLower(strings.TrimSpace(k))
			if strings.HasPrefix(kl, "ping_") {
				pingLocks[kl] = true
			}
		}
		s.pingEngine.ApplyProviderPolicy(cfg.AllowedPingTypes, cfg.PingEndpoint, pingLocks)
	}
	if s.probeOrch != nil {
		allowICMP := true
		if len(cfg.AllowedPingTypes) > 0 {
			allowICMP = false
			for _, t := range cfg.AllowedPingTypes {
				if strings.EqualFold(t, "icmp") {
					allowICMP = true
					break
				}
			}
		}
		s.probeOrch.UpdateSettings(s.probeOrch.Settings().ApplyProviderOverride(cfg.PingEndpoint, allowICMP))
	}

	// 3. Register verified custom protocols onto registry (trusted provider whitelist)
	if s.protoRegistry != nil && len(cfg.CustomProtocols) > 0 {
		pid := cfg.ProviderID
		if pid == "" {
			pid = cfg.PublicKey
		}
		s.protoRegistry.TrustProvider(pid)
		for _, spec := range cfg.CustomProtocols {
			_ = s.protoRegistry.Register(pid, spec)
		}
	}

	// 4. Apply Provider tunnel mode restrictions & default mode (Invariant #20)
	s.ensureTunnelEngineLocked()
	if s.tunnelEng != nil {
		// H5 fix: pass raw mode entries through so SetProviderPolicy fails closed (DenyAll) if ALL entries are invalid!
		var allowed []tunnel.TunnelMode
		for _, m := range cfg.AllowedTunnelModes {
			trimmed := strings.TrimSpace(m)
			if trimmed != "" {
				allowed = append(allowed, tunnel.TunnelMode(trimmed))
			}
		}
		var defMode tunnel.TunnelMode
		if cfg.DefaultTunnelMode != "" {
			if parsed, err := tunnel.ParseMode(cfg.DefaultTunnelMode); err == nil {
				defMode = parsed
			}
		}
		locked := false
		if cfg.LockedSettings != nil {
			if _, ok := cfg.LockedSettings["tunnel_mode"]; ok {
				locked = true
			}
		}
		return s.tunnelEng.SetProviderPolicy(tunnel.ProviderPolicy{
			AllowedModes: allowed,
			DefaultMode:  defMode,
			Locked:       locked,
		})
	}
	return false
}

// GetPingConfig returns active ping engine configuration including provider restrictions.
func (s *CoreService) GetPingConfig() ping.Config {
	s.ensureFeatures()
	return s.pingEngine.Config()
}

// UpdatePingConfig updates ping settings while enforcing provider allowedTypes and locks.
func (s *CoreService) UpdatePingConfig(cfg ping.Config) (ping.Config, error) {
	s.ensureFeatures()
	if err := s.pingEngine.UpdateConfig(cfg); err != nil {
		return s.pingEngine.Config(), err
	}
	s.mu.Lock()
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.pingEngine.Config(), nil
}

// RunPingProbe executes an immediate ICMP/TCP/TLS/protocol/throughput probe and records it in the 5-min window.
// Strictly masks hidden server IPs/URIs when the target profile belongs to an owner hide-server-ip=1 subscription.
func (s *CoreService) RunPingProbe(probeType, target, sni string) (ping.Sample, error) {
	s.ensureFeatures()
	t := strings.TrimSpace(target)
	lockedIP := false
	var matchedAddr, matchedURI string
	if t == "" {
		if strings.EqualFold(probeType, ping.TypeThroughput) {
			if cfg := s.pingEngine.Config(); strings.TrimSpace(cfg.ThroughputURL) != "" {
				t = strings.TrimSpace(cfg.ThroughputURL)
			} else if s.probeOrch != nil && strings.TrimSpace(s.probeOrch.Settings().ProviderEndpoint) != "" {
				t = strings.TrimSpace(s.probeOrch.Settings().ProviderEndpoint)
			} else {
				t = "https://speed.cloudflare.com/__down?bytes=102400"
			}
		} else {
			s.mu.RLock()
			targetID := strings.TrimSpace(s.runningProfileID)
			if targetID == "" {
				targetID = strings.TrimSpace(s.activeProfileID)
			}
			for _, p := range s.profiles {
				if p.ID == targetID || (targetID == "" && len(s.profiles) > 0) {
					lockedIP = s.isSubIPLockedLocked(p.SubID)
					matchedAddr = p.Address
					matchedURI = p.RawURI
					if strings.EqualFold(probeType, ping.TypeProtocol) && p.RawURI != "" {
						t = p.RawURI
					} else {
						t = fmt.Sprintf("%s:%d", p.Address, p.Port)
					}
					break
				}
			}
			s.mu.RUnlock()
		}
	}
	sample, err := s.pingEngine.Probe(probeType, t, sni)
	if lockedIP {
		sample.Target = "IP скрыт владельцем"
		if matchedURI != "" {
			sample.Error = strings.ReplaceAll(sample.Error, matchedURI, "[hidden]")
		}
		if matchedAddr != "" {
			sample.Error = scrubLockedProfileName(sample.Error, matchedAddr)
		}
		if err != nil {
			msg := err.Error()
			if matchedURI != "" {
				msg = strings.ReplaceAll(msg, matchedURI, "[hidden]")
			}
			if matchedAddr != "" {
				msg = scrubLockedProfileName(msg, matchedAddr)
			}
			err = fmt.Errorf("%s", msg)
		}
	}
	return sample, err
}

// GetPingStats returns 5-minute median / p95 / p99 sparkline metrics with hidden-IP redaction.
func (s *CoreService) GetPingStats() ping.Stats {
	s.ensureFeatures()
	st := s.pingEngine.Stats()
	s.mu.RLock()
	anyLocked := false
	for _, sub := range s.subscriptions {
		if sub.HideServerIP {
			anyLocked = true
			break
		}
	}
	s.mu.RUnlock()
	if anyLocked {
		st.Target = "IP скрыт владельцем"
		for i := range st.Samples {
			st.Samples[i].Target = "IP скрыт владельцем"
			st.Samples[i].Error = scrubLockedProfileName(st.Samples[i].Error, "")
		}
	}
	return st
}

// PacketTuningSnapshot combines active tuning, provider constraints, danger warnings, and SNI summary.
type PacketTuningSnapshot struct {
	Tuning      packet.TuningConfig `json:"tuning"`
	Constraints packet.Constraints  `json:"constraints"`
	Warnings    []string            `json:"warnings"`
	SNISummary  string              `json:"sniSummary"`
}

func clonePacketConstraints(src packet.Constraints) packet.Constraints {
	cp := src
	cp.Locked = make(map[string]bool, len(src.Locked))
	for k, v := range src.Locked {
		cp.Locked[k] = v
	}
	cp.LockReasons = make(map[string]string, len(src.LockReasons))
	for k, v := range src.LockReasons {
		cp.LockReasons[k] = v
	}
	return cp
}

// GetPacketTuning returns effective packet tuning with deep-copied provider constraints and warnings.
func (s *CoreService) GetPacketTuning() PacketTuningSnapshot {
	s.ensureFeatures()
	s.mu.RLock()
	defer s.mu.RUnlock()
	return PacketTuningSnapshot{
		Tuning:      s.packetTuning,
		Constraints: clonePacketConstraints(s.packetConstraints),
		Warnings:    s.packetTuning.DangerWarnings(),
		SNISummary:  s.packetTuning.SNISummary(),
	}
}

// UpdatePacketTuning resolves user tuning against provider constraints (Invariant #11), persists it,
// and hot-reloads the running sing-box core without restarting the application.
func (s *CoreService) UpdatePacketTuning(userCfg packet.TuningConfig) (PacketTuningSnapshot, error) {
	s.ensureFeatures()
	s.mu.Lock()
	var provBase *packet.TuningConfig
	if s.providerMgr != nil && s.providerMgr.ActiveConfig() != nil {
		provBase, _, _ = provider.BuildPacketPolicy(s.providerMgr.ActiveConfig())
	}
	s.packetTuning = packet.Resolve(provBase, userCfg, s.packetConstraints)
	resolved := s.packetTuning
	cons := s.packetConstraints
	s.saveToDiskLocked()
	s.mu.Unlock()

	// Hot reload running core through full TunnelEngine lifecycle (preserves TUN, Xray sidecar, SRS, Multi-Hop).
	if err := s.reloadActiveProfile(); err != nil {
		return PacketTuningSnapshot{
			Tuning:      resolved,
			Constraints: cons,
			Warnings:    resolved.DangerWarnings(),
			SNISummary:  resolved.SNISummary(),
		}, err
	}

	return PacketTuningSnapshot{
		Tuning:      resolved,
		Constraints: cons,
		Warnings:    resolved.DangerWarnings(),
		SNISummary:  resolved.SNISummary(),
	}, nil
}

// GetProviderState returns active Provider Mode branding, locks, and allowed protocol policy.
func (s *CoreService) GetProviderState() provider.ActiveState {
	s.ensureFeatures()
	return s.providerMgr.State()
}

// EnableTestProviderLoopbackTLS configures loopback HTTPS TLS client on CoreService's provider manager strictly in `go test`.
func EnableTestProviderLoopbackTLS(s *CoreService, client *http.Client) {
	if !testing.Testing() || s == nil || client == nil {
		return
	}
	s.ensureFeatures()
	s.providerMgr.EnableTestLoopbackTLS(client)
}

// LoadProviderConfigURL downloads, verifies Ed25519 signature, caches, and applies a Provider Remote Config live.
func (s *CoreService) LoadProviderConfigURL(urlStr, pinnedPubKey string) (provider.ActiveState, error) {
	s.ensureFeatures()
	proxyURL := s.activeLocalSubscriptionProxyURL()
	st, err := s.providerMgr.LoadFromURLWithProxy(urlStr, pinnedPubKey, proxyURL)
	if err != nil {
		return st, err
	}
	s.mu.Lock()
	revoked := s.applyActiveProviderLocked()
	s.saveToDiskLocked()
	s.mu.Unlock()
	if revoked {
		// H2 fix: actually shut down running sing-box/TUN when updated provider policy revokes active tunnel mode!
		_ = s.Stop()
	}
	return s.providerMgr.State(), nil
}

// ApplyProviderConfigJSON applies a signed provider JSON document directly (useful for local/offline import and tests).
func (s *CoreService) ApplyProviderConfigJSON(rawJSON, pinnedPubKey string) (provider.ActiveState, error) {
	s.ensureFeatures()
	st, err := s.providerMgr.ApplyRawJSON([]byte(rawJSON), pinnedPubKey, "remote", "")
	if err != nil {
		return st, err
	}
	s.mu.Lock()
	revoked := s.applyActiveProviderLocked()
	s.saveToDiskLocked()
	s.mu.Unlock()
	if revoked {
		// H2 fix: actually shut down running sing-box/TUN when updated provider policy revokes active tunnel mode!
		_ = s.Stop()
	}
	return s.providerMgr.State(), nil
}

// ResetProviderConfig clears Provider Mode, revokes provider-registered custom protocols, and restores vanilla VALTIS_NEXT.
func (s *CoreService) ResetProviderConfig() provider.ActiveState {
	s.ensureFeatures()
	st := s.providerMgr.ResetToVanilla()
	s.mu.Lock()
	s.protoRegistry = registry.New()
	revoked := s.applyActiveProviderLocked()
	s.saveToDiskLocked()
	s.mu.Unlock()
	if revoked {
		_ = s.Stop()
	}
	return st
}

// ResolveProviderSubscription resolves `{uuid}` in the active provider's subscription template and imports it.
func (s *CoreService) ResolveProviderSubscription(uuid string) ([]Profile, error) {
	s.ensureFeatures()
	st := s.providerMgr.State()
	if !st.Enabled || st.SubscriptionURL == "" {
		return nil, fmt.Errorf("provider: no active subscription_url template configured")
	}
	resolved, err := provider.ResolveSubscriptionURL(st.SubscriptionURL, uuid)
	if err != nil {
		return nil, err
	}
	return s.ImportProfiles(resolved)
}

// GetCustomProtocols returns all verified custom plugin protocols registered by the active provider.
func (s *CoreService) GetCustomProtocols() []registry.CustomProtocolSpec {
	s.ensureFeatures()
	return s.protoRegistry.List()
}

// IsProtocolAllowedByProvider checks whether protocol is permitted when Provider Mode defines allowed_protocols.
func (s *CoreService) IsProtocolAllowedByProvider(protocol string) bool {
	s.ensureFeatures()
	st := s.providerMgr.State()
	if !st.Enabled || len(st.AllowedProtocols) == 0 {
		return true
	}
	return slices.Contains(st.AllowedProtocols, strings.ToLower(strings.TrimSpace(protocol)))
}

func (s *CoreService) ensureFeatures() {
	s.mu.RLock()
	ready := s.pingEngine != nil && s.providerMgr != nil && s.protoRegistry != nil
	storage := s.storagePath
	s.mu.RUnlock()
	if !ready {
		dir := ""
		if storage != "" {
			dir = filepath.Dir(storage)
		}
		s.initPlatformFeatures(dir)
	}
}
