package tunnel

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/secretstore"
)

// ConflictError carries structured conflict metadata (port / tun / provider) for actionable UI fixes.
type ConflictError struct {
	Kind          string
	PortLabel     string // "socks5" | "http" | "tproxy"
	Message       string
	SuggestedPort int
	SuggestedMode TunnelMode
}

func (e *ConflictError) Error() string { return e.Message }

// Engine orchestrates all 6 VALTIS_NEXT tunnel modes (TUN, TProxy, SOCKS5, HTTP, System Proxy, Mixed),
// enforces Provider Policy, checks port/TUN conflicts, builds sing-box inbounds, and manages WinINET System Proxy.
type Engine struct {
	mu               sync.Mutex
	proxyOpMu        sync.Mutex
	cfg              TunnelConfig
	policy           ProviderPolicy
	sysProxy         *SystemProxyManager
	storagePath      string
	loadedFromDisk   bool
	configReadOnly   bool
	active           bool
	activeMode       TunnelMode
	activePorts      map[string]int
	killSwitchActive bool
	lastConflict     *ConflictError
	proxyGuard       bool
	guardStop        chan struct{}
	guardGen         uint64
	guardTargetAddr  string

	// Injectable probes for deterministic testing without touching host NICs or sockets.
	tunDetector func() []string
	portChecker func(addr string, port int) error
}

// NewEngine constructs a Tunnel Engine with optional storage directory and SystemProxyStore.
func NewEngine(storageDir string, proxyStore SystemProxyStore) *Engine {
	e := &Engine{
		cfg:         DefaultConfig(),
		sysProxy:    NewSystemProxyManager(proxyStore),
		activePorts: map[string]int{},
		proxyGuard:  true,
		tunDetector: DetectActiveExternalTUNAdapters,
		portChecker: checkTCPPortFree,
	}
	if storageDir != "" {
		e.storagePath = filepath.Join(storageDir, "tunnel_config.json")
		if err := e.loadLocked(); err == nil {
			e.loadedFromDisk = true
		}
	}
	return e
}

// HasPersistedConfig reports whether tunnel_config.json existed on disk when the engine initialized.
func (e *Engine) HasPersistedConfig() bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.loadedFromDisk
}

// SetDetectors injects custom TUN and port checks (for deterministic unit/integration tests).
func (e *Engine) SetDetectors(tunFn func() []string, portFn func(addr string, port int) error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if tunFn != nil {
		e.tunDetector = tunFn
	}
	if portFn != nil {
		e.portChecker = portFn
	}
}

func (e *Engine) loadLocked() error {
	if e.storagePath == "" {
		return nil
	}
	raw, err := os.ReadFile(e.storagePath)
	if err != nil {
		if !os.IsNotExist(err) {
			e.configReadOnly = true
		}
		return err
	}
	if len(raw) == 0 {
		return nil
	}
	backupCorrupt := func() {
		e.configReadOnly = true
		bakPath := fmt.Sprintf("%s.unreadable-%d.bak", e.storagePath, time.Now().UTC().Unix())
		_ = os.WriteFile(bakPath, raw, 0o600)
	}
	wasProtected := secretstore.IsProtected(raw)
	b, err := secretstore.Unprotect(raw)
	if err != nil {
		backupCorrupt()
		return err
	}
	var cfg TunnelConfig
	if err := json.Unmarshal(b, &cfg); err != nil {
		backupCorrupt()
		return err
	}
	if err := cfg.NormalizeAndValidate(); err != nil {
		backupCorrupt()
		return err
	}
	e.cfg = cfg
	if !wasProtected {
		// Migrate legacy plaintext tunnel_config.json (which may carry proxy passwords) to DPAPI/AES-GCM immediately on startup!
		_ = e.saveLockedErr()
	}
	return nil
}

func (e *Engine) saveLocked() {
	_ = e.saveLockedErr()
}

func (e *Engine) saveLockedErr() error {
	if e.storagePath == "" {
		return nil
	}
	if e.configReadOnly {
		return errors.New("tunnel: tunnel_config.json is read-only after decryption error")
	}
	b, err := json.MarshalIndent(e.cfg, "", "  ")
	if err != nil {
		return err
	}
	enc, err := secretstore.Protect(b)
	if err != nil {
		return err
	}
	dir := filepath.Dir(e.storagePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tunnel-cfg-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(enc); err != nil {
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
	if err := os.Rename(tmp, e.storagePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// Config returns a copy of the persisted TunnelConfig.
func (e *Engine) Config() TunnelConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	return cloneConfig(e.cfg)
}

// SetProviderPolicy applies provider-enforced allowed modes and default mode (Invariant #20).
// Returns true if an active tunnel session violated the updated policy and was revoked (caller must stop the core engine!).
func (e *Engine) SetProviderPolicy(policy ProviderPolicy) bool {
	e.mu.Lock()
	defer e.mu.Unlock()

	hadRawAllowed := len(policy.AllowedModes) > 0
	clean := make([]TunnelMode, 0, len(policy.AllowedModes))
	for _, m := range policy.AllowedModes {
		if parsed, err := ParseMode(string(m)); err == nil {
			clean = append(clean, parsed)
		}
	}
	policy.AllowedModes = clean
	// H5 fix: if a provider supplied a nonempty allowlist whose entries were ALL invalid, FAIL CLOSED (DenyAll)
	// instead of silently collapsing to an unrestricted empty allowlist!
	if hadRawAllowed && len(clean) == 0 {
		policy.DenyAll = true
		policy.Locked = true
	}
	if policy.DefaultMode != "" {
		if parsed, err := ParseMode(string(policy.DefaultMode)); err == nil {
			policy.DefaultMode = parsed
		} else {
			policy.DefaultMode = ""
		}
	}
	e.policy = policy

	// If provider locked a specific DefaultMode or current mode violates allowlist, switch immediately.
	if e.policy.Locked && e.policy.DefaultMode != "" && e.policy.IsAllowed(e.policy.DefaultMode) && e.cfg.Mode != e.policy.DefaultMode {
		e.cfg.Mode = e.policy.DefaultMode
		e.saveLocked()
	} else if !e.policy.IsAllowed(e.cfg.Mode) {
		if e.policy.DefaultMode != "" && e.policy.IsAllowed(e.policy.DefaultMode) {
			e.cfg.Mode = e.policy.DefaultMode
		} else if len(e.policy.AllowedModes) > 0 {
			e.cfg.Mode = e.policy.AllowedModes[0]
		}
		e.saveLocked()
	}

	// H2/M6 fix: immediately enforce updated provider policy on any already-active session and surface cleanup errors!
	if e.active && ((e.policy.Locked && e.activeMode != e.cfg.Mode) || !e.policy.IsAllowed(e.activeMode)) {
		revokedMode := e.activeMode
		e.stopProxyGuardLocked()
		e.guardTargetAddr = ""
		restoreErr := e.sysProxy.Restore()
		_, clearErr := e.sysProxy.ClearStaleLocalhostProxy()
		e.active = false
		e.activeMode = ""
		e.activePorts = map[string]int{}
		e.killSwitchActive = false
		msg := fmt.Sprintf("Активный режим %s остановлен: запрещен обновленной политикой провайдера.", strings.ToUpper(string(revokedMode)))
		if restoreErr != nil {
			msg += " (ошибка восстановления системного прокси: " + restoreErr.Error() + ")"
		} else if clearErr != nil {
			msg += " (ошибка очистки прокси: " + clearErr.Error() + ")"
		}
		e.lastConflict = &ConflictError{
			Kind:          "provider",
			Message:       msg,
			SuggestedMode: e.cfg.Mode,
		}
		return true
	}
	return false
}

// UpdateConfig validates and persists TunnelConfig, enforcing Provider Policy.
func (e *Engine) UpdateConfig(next TunnelConfig) (TunnelStatus, error) {
	if err := next.NormalizeAndValidate(); err != nil {
		return e.Status(), err
	}
	e.mu.Lock()
	if e.policy.Locked && next.Mode != e.cfg.Mode {
		ce := &ConflictError{
			Kind:          "provider",
			Message:       "Режим туннеля заблокирован политикой провайдера.",
			SuggestedMode: e.cfg.Mode,
		}
		e.lastConflict = ce
		e.mu.Unlock()
		return e.Status(), ce
	}
	if e.policy.Locked && e.cfg.Mode == ModeMixed && e.cfg.Mixed.EnableTUN && !next.Mixed.EnableTUN {
		ce := &ConflictError{
			Kind:          "provider",
			Message:       "Отключение TUN внутри зафиксированного Mixed-режима запрещено политикой провайдера.",
			SuggestedMode: e.cfg.Mode,
		}
		e.lastConflict = ce
		e.mu.Unlock()
		return e.Status(), ce
	}
	if !e.policy.IsAllowed(next.Mode) {
		sug := e.policy.DefaultMode
		if sug == "" && len(e.policy.AllowedModes) > 0 {
			sug = e.policy.AllowedModes[0]
		}
		ce := &ConflictError{
			Kind:          "provider",
			Message:       fmt.Sprintf("Режим %s запрещен политикой провайдера.", strings.ToUpper(string(next.Mode))),
			SuggestedMode: sug,
		}
		e.lastConflict = ce
		e.mu.Unlock()
		return e.Status(), ce
	}
	// Preserve existing per-profile overrides when caller omits map, and ALWAYS clone caller map (M9 fix)
	if len(next.ProfileModes) == 0 && len(e.cfg.ProfileModes) > 0 {
		next.ProfileModes = cloneProfileModes(e.cfg.ProfileModes)
	} else {
		next.ProfileModes = cloneProfileModes(next.ProfileModes)
	}
	prevCfg := cloneConfig(e.cfg)
	e.cfg = next
	e.lastConflict = nil
	if err := e.saveLockedErr(); err != nil {
		e.cfg = prevCfg
		e.mu.Unlock()
		return e.Status(), err
	}
	e.mu.Unlock()
	return e.Status(), nil
}

// SetProfileMode assigns or clears (when mode=="") a per-profile tunnel mode override (Invariant #19).
func (e *Engine) SetProfileMode(profileID string, mode TunnelMode) (TunnelStatus, error) {
	if strings.TrimSpace(profileID) == "" {
		return e.Status(), errors.New("tunnel: empty profile id")
	}
	e.mu.Lock()
	if mode == "" {
		delete(e.cfg.ProfileModes, profileID)
		e.saveLocked()
		e.mu.Unlock()
		return e.Status(), nil
	}
	parsed, err := ParseMode(string(mode))
	if err != nil {
		e.mu.Unlock()
		return e.Status(), err
	}
	if e.policy.Locked && parsed != e.cfg.Mode {
		ce := &ConflictError{
			Kind:          "provider",
			Message:       fmt.Sprintf("Режим туннеля зафиксирован политикой провайдера (%s).", strings.ToUpper(string(e.cfg.Mode))),
			SuggestedMode: e.cfg.Mode,
		}
		e.lastConflict = ce
		e.mu.Unlock()
		return e.Status(), ce
	}
	if !e.policy.IsAllowed(parsed) {
		ce := &ConflictError{
			Kind:    "provider",
			Message: fmt.Sprintf("Режим %s запрещен политикой провайдера.", strings.ToUpper(string(parsed))),
		}
		e.lastConflict = ce
		e.mu.Unlock()
		return e.Status(), ce
	}
	if e.cfg.ProfileModes == nil {
		e.cfg.ProfileModes = map[string]TunnelMode{}
	}
	e.cfg.ProfileModes[profileID] = parsed
	e.saveLocked()
	e.mu.Unlock()
	return e.Status(), nil
}

// EffectiveConfig resolves the tunnel config for profileID (per-profile override -> global config -> provider constraint).
func (e *Engine) EffectiveConfig(profileID string) TunnelConfig {
	e.mu.Lock()
	defer e.mu.Unlock()
	eff := cloneConfig(e.cfg)
	if profileID != "" && !e.policy.Locked {
		if pm, ok := e.cfg.ProfileModes[profileID]; ok && IsValidMode(pm) && e.policy.IsAllowed(pm) {
			eff.Mode = pm
		}
	}
	return eff
}

// Prepare validates conflicts (provider policy, TUN adapter collisions, port availability) and constructs
// exact sing-box inbound JSON maps for the resolved mode.
func (e *Engine) Prepare(profileID string, killSwitchRequested bool) (TunnelConfig, []map[string]any, error) {
	return e.PrepareWithModeOverride(profileID, "", false, killSwitchRequested)
}

// PrepareWithModeOverride behaves like Prepare, applying an optional per-subscription tunnel mode override
// without mutating global tunnel_config.json on disk. When locked is true (owner LockTunnel), it wins over ProfileModes.
func (e *Engine) PrepareWithModeOverride(profileID string, overrideMode TunnelMode, locked bool, killSwitchRequested bool) (TunnelConfig, []map[string]any, error) {
	e.mu.Lock()
	eff := cloneConfig(e.cfg)
	if overrideMode != "" && IsValidMode(overrideMode) && !locked {
		eff.Mode = overrideMode
	}
	if profileID != "" {
		if pm, ok := e.cfg.ProfileModes[profileID]; ok && IsValidMode(pm) {
			eff.Mode = pm
		}
	}
	if locked {
		if overrideMode == "" || !IsValidMode(overrideMode) {
			e.mu.Unlock()
			return eff, nil, fmt.Errorf("заблокированный режим туннеля подписки задан некорректно (%q)", overrideMode)
		}
		eff.Mode = overrideMode
	}
	if err := eff.NormalizeAndValidate(); err != nil {
		e.mu.Unlock()
		return eff, nil, err
	}
	if ce := e.checkProviderPolicyLocked(eff.Mode); ce != nil {
		e.lastConflict = ce
		e.mu.Unlock()
		return eff, nil, ce
	}

	// Snapshot detector callbacks and probe inputs so external/injected callbacks NEVER execute while e.mu is held.
	tunFn := e.tunDetector
	portFn := e.portChecker
	listen := eff.EffectiveListenAddr()
	checkPorts := e.requiredPorts(eff)
	usedInConfig := make(map[int]bool, len(checkPorts))
	for _, p := range checkPorts {
		usedInConfig[p] = true
	}
	e.mu.Unlock()

	var conflict *ConflictError
	// Check external TUN adapter conflict (e.g., active third-party TUN)
	if eff.UsesTUN() && tunFn != nil {
		if conflicts := tunFn(); len(conflicts) > 0 {
			conflict = &ConflictError{
				Kind:          "tun",
				Message:       fmt.Sprintf("Обнаружен активный TUN-адаптер (%s). Отключите другой VPN или переключитесь на SOCKS5.", strings.Join(conflicts, ", ")),
				SuggestedMode: ModeSOCKS5,
			}
		}
	}

	// Check port conflicts before launching sing-box
	if conflict == nil && portFn != nil {
		for label, port := range checkPorts {
			if err := portFn(listen, port); err != nil {
				sug := suggestFreePortWith(portFn, listen, port, usedInConfig)
				conflict = &ConflictError{
					Kind:          "port",
					PortLabel:     label,
					Message:       fmt.Sprintf("Порт %d (%s) уже занят другим приложением. Предлагаем свободный порт %d.", port, strings.ToUpper(label), sug),
					SuggestedPort: sug,
				}
				break
			}
		}
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	if conflict != nil {
		e.lastConflict = conflict
		return eff, nil, conflict
	}
	// Revalidate provider policy in case SetProviderPolicy ran while detectors executed outside e.mu.
	if ce := e.checkProviderPolicyLocked(eff.Mode); ce != nil {
		e.lastConflict = ce
		return eff, nil, ce
	}

	inbounds := BuildSingBoxInbounds(eff, killSwitchRequested)
	e.lastConflict = nil
	return eff, inbounds, nil
}

func (e *Engine) checkProviderPolicyLocked(mode TunnelMode) *ConflictError {
	if e.policy.Locked && mode != e.cfg.Mode {
		return &ConflictError{
			Kind:          "provider",
			Message:       fmt.Sprintf("Режим %s конфликтует с зафиксированным режимом провайдера (%s).", strings.ToUpper(string(mode)), strings.ToUpper(string(e.cfg.Mode))),
			SuggestedMode: e.cfg.Mode,
		}
	}
	if !e.policy.IsAllowed(mode) {
		sug := e.policy.DefaultMode
		if sug == "" && len(e.policy.AllowedModes) > 0 {
			sug = e.policy.AllowedModes[0]
		}
		return &ConflictError{
			Kind:          "provider",
			Message:       fmt.Sprintf("Режим %s запрещен политикой провайдера.", strings.ToUpper(string(mode))),
			SuggestedMode: sug,
		}
	}
	return nil
}

// ApplyPostStart activates OS-side state (e.g. WinINET System Proxy) after sing-box binds cleanly.
func (e *Engine) ApplyPostStart(eff TunnelConfig, killSwitchRequested bool) error {
	e.proxyOpMu.Lock()
	defer e.proxyOpMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()

	// Revalidate provider policy under e.mu before activating so mid-connect policy locks cannot be bypassed!
	if (e.policy.Locked && eff.Mode != e.cfg.Mode) || !e.policy.IsAllowed(eff.Mode) {
		return &ConflictError{
			Kind:          "provider",
			Message:       fmt.Sprintf("Режим %s запрещен актуальной политикой провайдера.", strings.ToUpper(string(eff.Mode))),
			SuggestedMode: e.cfg.Mode,
		}
	}

	// Ensure stale System Proxy is cleared if switching to a mode that doesn't use it.
	// M7/M10 fix: verify and propagate OS proxy cleanup failures AND clear active state so we never advertise
	// a previously active session whose guard was already stopped!
	e.stopProxyGuardLocked()
	if !eff.UsesSystemProxy() {
		e.guardTargetAddr = ""
		if err := e.sysProxy.Restore(); err != nil {
			e.active = false
			e.activeMode = ""
			e.activePorts = map[string]int{}
			e.killSwitchActive = false
			return fmt.Errorf("tunnel: failed to restore prior system proxy before activating %s: %w", eff.Mode, err)
		}
		if _, err := e.sysProxy.ClearStaleLocalhostProxy(); err != nil {
			e.active = false
			e.activeMode = ""
			e.activePorts = map[string]int{}
			e.killSwitchActive = false
			return fmt.Errorf("tunnel: failed to clear stale localhost system proxy before activating %s: %w", eff.Mode, err)
		}
	} else {
		addr := net.JoinHostPort("127.0.0.1", strconv.Itoa(eff.SysProxyPort()))
		if err := e.sysProxy.Apply(addr); err != nil {
			e.guardTargetAddr = ""
			e.active = false
			e.activeMode = ""
			e.activePorts = map[string]int{}
			e.killSwitchActive = false
			return err
		}
		// Persist authoritative active proxy target independently of guard worker so OFF->ON toggle works mid-session!
		e.guardTargetAddr = addr
		if e.proxyGuard {
			e.startProxyGuardLocked(addr)
		}
	}

	e.active = true
	e.activeMode = eff.Mode
	e.activePorts = e.requiredPorts(eff)
	e.killSwitchActive = killSwitchRequested && (eff.KillSwitchSupport() == KillSwitchFull || eff.KillSwitchSupport() == KillSwitchPartial)
	e.lastConflict = nil
	return nil
}

// SetProxyGuardEnabled toggles Clash Verge-style System Proxy Guard auto-repair while connected.
func (e *Engine) SetProxyGuardEnabled(enabled bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.proxyGuard = enabled
	if !enabled {
		e.stopProxyGuardLocked()
	} else if e.active && e.guardTargetAddr != "" {
		e.startProxyGuardLocked(e.guardTargetAddr)
	}
}

func (e *Engine) startProxyGuardLocked(addr string) {
	e.stopProxyGuardLocked()
	e.guardTargetAddr = addr
	e.guardGen++
	gen := e.guardGen
	stopCh := make(chan struct{})
	e.guardStop = stopCh
	go func(target string, stop chan struct{}, expectedGen uint64) {
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				// Serialize all WinINET VerifyLive/Apply calls under proxyOpMu (ALWAYS acquired BEFORE e.mu)
				// so Stop() can NEVER race with a late Guard Apply() re-enabling a dead loopback proxy!
				e.proxyOpMu.Lock()
				e.mu.Lock()
				policyOK := (!e.policy.Locked || e.activeMode == e.cfg.Mode) && e.policy.IsAllowed(e.activeMode)
				stillActive := e.guardGen == expectedGen && e.guardStop == stop && e.active && e.proxyGuard && e.guardTargetAddr == target && policyOK
				sp := e.sysProxy
				e.mu.Unlock()
				if !stillActive {
					e.proxyOpMu.Unlock()
					return
				}
				if sp != nil && !sp.VerifyLive(target) {
					e.mu.Lock()
					stillOK := e.guardGen == expectedGen && e.guardStop == stop && e.active && e.proxyGuard && e.guardTargetAddr == target
					e.mu.Unlock()
					if stillOK {
						_ = sp.Apply(target)
					}
				}
				e.proxyOpMu.Unlock()
			}
		}
	}(addr, stopCh, gen)
}

func (e *Engine) stopProxyGuardLocked() {
	e.guardGen++
	if e.guardStop != nil {
		close(e.guardStop)
		e.guardStop = nil
	}
}

// Stop tears down OS-side proxy state (guaranteed WinINET restore!) and resets active tracking.
func (e *Engine) Stop() error {
	// Acquire proxyOpMu BEFORE e.mu to match Guard lock order and guarantee no in-flight Guard Apply runs after Restore!
	e.proxyOpMu.Lock()
	defer e.proxyOpMu.Unlock()
	e.mu.Lock()
	defer e.mu.Unlock()
	e.stopProxyGuardLocked()
	e.guardTargetAddr = ""
	err := e.sysProxy.Restore()
	e.active = false
	e.activePorts = map[string]int{}
	e.killSwitchActive = false
	return err
}

// Status returns a complete, React-ready TunnelStatus snapshot.
func (e *Engine) Status() TunnelStatus {
	e.mu.Lock()
	defer e.mu.Unlock()

	effMode := e.cfg.Mode
	if e.active && e.activeMode != "" {
		effMode = e.activeMode
	}
	tmpCfg := cloneConfig(e.cfg)
	tmpCfg.Mode = effMode

	ksSupport := tmpCfg.KillSwitchSupport()
	ksWarning := ""
	switch ksSupport {
	case KillSwitchNone:
		ksWarning = "Kill Switch не работает в этом режиме. Для полной защиты системы выберите TUN или Mixed (с TUN)."
	case KillSwitchPartial:
		ksWarning = "Kill Switch в TProxy защищает перенаправленный TCP/UDP трафик, но не ICMP/raw."
	}

	sysApplied, sysAddr := e.sysProxy.IsApplied()
	var allowed []TunnelMode
	if e.policy.DenyAll {
		allowed = []TunnelMode{}
	} else {
		allowed = append([]TunnelMode(nil), e.policy.AllowedModes...)
		if len(allowed) == 0 {
			allowed = AllModeIDs()
		}
	}

	portsCopy := make(map[string]int, len(e.activePorts))
	for k, v := range e.activePorts {
		portsCopy[k] = v
	}

	st := TunnelStatus{
		Active:              e.active,
		ActiveMode:          effMode,
		Config:              cloneConfig(e.cfg),
		EffectiveListenAddr: e.cfg.EffectiveListenAddr(),
		ActivePorts:         portsCopy,
		KillSwitchSupport:   ksSupport,
		KillSwitchActive:    e.active && e.killSwitchActive,
		KillSwitchWarning:   ksWarning,
		SystemProxyApplied:  sysApplied,
		SystemProxyAddress:  sysAddr,
		AllowedModes:        allowed,
		ProviderLocked:      e.policy.Locked,
		Modes:               AllModes(),
	}
	if e.lastConflict != nil {
		st.ConflictKind = e.lastConflict.Kind
		st.ConflictPortLabel = e.lastConflict.PortLabel
		st.ConflictMessage = e.lastConflict.Message
		st.SuggestedPort = e.lastConflict.SuggestedPort
		st.SuggestedMode = e.lastConflict.SuggestedMode
	}
	return st
}

func (e *Engine) requiredPorts(cfg TunnelConfig) map[string]int {
	ports := map[string]int{}
	switch cfg.Mode {
	case ModeSOCKS5:
		ports["socks5"] = cfg.SOCKS5Port
	case ModeHTTP, ModeSystemProxy:
		ports["http"] = cfg.HTTPPort
		if sp := cfg.SysProxyPort(); sp != cfg.HTTPPort {
			ports["http_sys"] = sp
		}
	case ModeTProxy:
		ports["tproxy"] = cfg.TProxyPort
	case ModeMixed:
		if cfg.Mixed.EnableSOCKS5 {
			ports["socks5"] = cfg.SOCKS5Port
		}
		if cfg.Mixed.EnableHTTP || cfg.Mixed.EnableSystemProxy {
			ports["http"] = cfg.HTTPPort
			if sp := cfg.SysProxyPort(); sp != cfg.HTTPPort {
				ports["http_sys"] = sp
			}
		}
	}
	return ports
}

func suggestFreePortWith(portChecker func(addr string, port int) error, addr string, startPort int, exclude map[int]bool) int {
	if portChecker == nil {
		return 0
	}
	// Strictly stay below Windows dynamic ephemeral port range (49152-65535) so OS outbound
	// sockets cannot race against sing-box Start() between CheckPortFree and bind.
	const maxSafePort = 49151
	scanStart := startPort + 1
	if scanStart >= maxSafePort || scanStart < 1024 {
		scanStart = 20810
	}
	for p := scanStart; p <= scanStart+300 && p <= maxSafePort; p++ {
		if exclude != nil && exclude[p] {
			continue
		}
		if portChecker(addr, p) == nil {
			return p
		}
	}
	for p := 20810; p <= 22000; p++ {
		if exclude != nil && exclude[p] {
			continue
		}
		if portChecker(addr, p) == nil {
			return p
		}
	}
	return 0
}

// CheckPortFree probes whether TCP addr:port is currently free to bind.
func CheckPortFree(addr string, port int) error {
	return checkTCPPortFree(addr, port)
}

func checkTCPPortFree(addr string, port int) error {
	ln, err := net.Listen("tcp", net.JoinHostPort(addr, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	_ = ln.Close()
	return nil
}

// BuildSingBoxInbounds constructs sing-box 1.14 inbound maps for all 6 tunnel modes.
func BuildSingBoxInbounds(cfg TunnelConfig, killSwitch bool) []map[string]any {
	listen := cfg.EffectiveListenAddr()
	var users []map[string]any
	if strings.TrimSpace(cfg.Username) != "" {
		users = []map[string]any{{
			"username": strings.TrimSpace(cfg.Username),
			"password": cfg.Password,
		}}
	}

	makeTUN := func() map[string]any {
		mtu := cfg.MTU
		if mtu < 576 || mtu > 9000 {
			mtu = 1420
		}
		stack := strings.ToLower(strings.TrimSpace(cfg.TUNStack))
		if stack != "mixed" && stack != "gvisor" && stack != "system" {
			stack = "mixed"
		}
		autoRoute := true
		if cfg.AutoRoute != nil {
			autoRoute = *cfg.AutoRoute
		}
		strictRoute := true
		if cfg.StrictRoute != nil {
			strictRoute = *cfg.StrictRoute
		}
		m := map[string]any{
			"type":         "tun",
			"tag":          "tun-in",
			"address":      []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"},
			"mtu":          mtu,
			"auto_route":   autoRoute,
			"strict_route": strictRoute,
			"stack":        stack,
		}
		// macOS kernel requires utunN auto-allocation; custom names like valtis-tun0 fail on Darwin.
		if runtime.GOOS != "darwin" {
			m["interface_name"] = "valtis-tun0"
		}
		return m
	}
	makeSOCKS := func() map[string]any {
		m := map[string]any{
			"type":        "socks",
			"tag":         "socks-in",
			"listen":      listen,
			"listen_port": cfg.SOCKS5Port,
		}
		if len(users) > 0 {
			m["users"] = users
		}
		return m
	}
	makeHTTP := func() map[string]any {
		m := map[string]any{
			"type":        "http",
			"tag":         "http-in",
			"listen":      listen,
			"listen_port": cfg.HTTPPort,
		}
		// Never attach proxy auth to loopback-only System Proxy (OS WinINET/browsers do not send Basic auth -> HTTP 407).
		if len(users) > 0 && (!cfg.UsesSystemProxy() || cfg.AllowLAN) {
			m["users"] = users
		}
		return m
	}
	makeTProxy := func() map[string]any {
		// Linux uses native sing-box tproxy inbound; Windows pairs WFP ALE_CONNECT_REDIRECT with mixed inbound.
		if runtime.GOOS == "linux" {
			return map[string]any{
				"type":        "tproxy",
				"tag":         "tproxy-in",
				"listen":      listen,
				"listen_port": cfg.TProxyPort,
			}
		}
		// H4 fix: attach configured authentication users to Windows mixed inbound so AllowLAN never exposes an unauthenticated proxy!
		m := map[string]any{
			"type":        "mixed",
			"tag":         "tproxy-in",
			"listen":      listen,
			"listen_port": cfg.TProxyPort,
		}
		if len(users) > 0 {
			m["users"] = users
		}
		return m
	}

	makeSysProxyHTTP := func() map[string]any {
		return map[string]any{
			"type":        "http",
			"tag":         "http-sys-in",
			"listen":      "127.0.0.1",
			"listen_port": cfg.SysProxyPort(),
		}
	}
	inbounds := make([]map[string]any, 0, 5)
	switch cfg.Mode {
	case ModeTUN:
		inbounds = append(inbounds, makeTUN())
	case ModeTProxy:
		inbounds = append(inbounds, makeTProxy())
	case ModeSOCKS5:
		inbounds = append(inbounds, makeSOCKS())
	case ModeHTTP, ModeSystemProxy:
		inbounds = append(inbounds, makeHTTP())
		if cfg.UsesSystemProxy() && len(users) > 0 && cfg.SysProxyPort() != cfg.HTTPPort {
			inbounds = append(inbounds, makeSysProxyHTTP())
		}
	case ModeMixed:
		if cfg.Mixed.EnableTUN {
			inbounds = append(inbounds, makeTUN())
		}
		if cfg.Mixed.EnableSOCKS5 {
			inbounds = append(inbounds, makeSOCKS())
		}
		if cfg.Mixed.EnableHTTP || cfg.Mixed.EnableSystemProxy {
			inbounds = append(inbounds, makeHTTP())
			if cfg.UsesSystemProxy() && len(users) > 0 && cfg.SysProxyPort() != cfg.HTTPPort {
				inbounds = append(inbounds, makeSysProxyHTTP())
			}
		}
	default:
		inbounds = append(inbounds, makeSOCKS())
	}
	return inbounds
}

func cloneConfig(c TunnelConfig) TunnelConfig {
	cp := c
	cp.ProfileModes = cloneProfileModes(c.ProfileModes)
	return cp
}

func cloneProfileModes(m map[string]TunnelMode) map[string]TunnelMode {
	out := make(map[string]TunnelMode, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
