package winplatform

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

// SplitMode defines per-process tunneling behavior.
type SplitMode string

const (
	SplitModeOff    SplitMode = "off"    // Everything through VPN tunnel
	SplitModeOn     SplitMode = "on"     // ONLY selected apps through VPN tunnel
	SplitModeBypass SplitMode = "bypass" // Selected apps bypass VPN (direct)
)

// FWPMConditionALEAppIDGUID is the canonical Windows Filtering Platform GUID
// for FWPM_CONDITION_ALE_APP_ID ({d78e1e87-8644-4ea5-9437-d809ecefc971}).
const FWPMConditionALEAppIDGUID = "d78e1e87-8644-4ea5-9437-d809ecefc971"

// ProcessInfo represents one running desktop process discovered on the host.
type ProcessInfo struct {
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
	PID  uint32 `json:"pid,omitempty"`
}

// SplitTunnelConfig is persisted to split_tunnel.json and enforced via WFP ALE_APP_ID + sing-box process_name.
type SplitTunnelConfig struct {
	Mode      SplitMode `json:"mode"`
	Processes []string  `json:"processes"`
	Locked    bool      `json:"locked,omitempty"`
}

// WFPAppFilterSpec describes a deterministic WFP FWPM_CONDITION_ALE_APP_ID filter rule.
type WFPAppFilterSpec struct {
	ConditionGUID string `json:"conditionGuid"`
	AppPath       string `json:"appPath"`
	Action        string `json:"action"` // "permit_tunnel" | "permit_direct"
}

// SplitTunnelManager manages per-process split tunneling rules, persistence, and WFP filter generation.
type SplitTunnelManager struct {
	mu       sync.RWMutex
	cfg      SplitTunnelConfig
	filePath string
}

// NewSplitTunnelManager creates a SplitTunnelManager backed by split_tunnel.json (defaults to safe mode "off").
func NewSplitTunnelManager(filePath string) *SplitTunnelManager {
	m := &SplitTunnelManager{
		cfg: SplitTunnelConfig{
			Mode:      SplitModeOff,
			Processes: []string{},
		},
		filePath: filePath,
	}
	if filePath != "" {
		_ = m.loadLocked()
	}
	return m
}

// Config returns a copy of the active SplitTunnelConfig.
func (m *SplitTunnelManager) Config() SplitTunnelConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cp := m.cfg
	cp.Processes = append([]string(nil), m.cfg.Processes...)
	return cp
}

// Update validates, normalizes, and persists split_tunnel.json unless locked by Provider Mode.
func (m *SplitTunnelManager) Update(next SplitTunnelConfig) (SplitTunnelConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cfg.Locked {
		return m.copyConfigLocked(), errors.New("split_tunnel: locked by provider policy")
	}
	norm, err := normalizeSplitConfig(next)
	if err != nil {
		return m.copyConfigLocked(), err
	}
	// Never let unprivileged callers self-lock via Update(); preserve existing Locked state.
	norm.Locked = m.cfg.Locked
	prev := m.copyConfigLocked()
	m.cfg = norm
	if err := m.saveLocked(); err != nil {
		m.cfg = prev
		return m.copyConfigLocked(), err
	}
	return m.copyConfigLocked(), nil
}

// ApplyProviderPolicy sets provider defaults and optional lock (Invariant #11/#14).
func (m *SplitTunnelManager) ApplyProviderPolicy(mode SplitMode, procs []string, locked bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	norm, err := normalizeSplitConfig(SplitTunnelConfig{Mode: mode, Processes: procs})
	if err != nil {
		return
	}
	norm.Locked = locked
	m.cfg = norm
}

// ShouldUseTunnel evaluates whether a process (name or full path) should be routed through VPN.
// When a configured rule specifies a full path (contains path separator), requires an exact full-path match
// so untrusted binaries with the same basename in another folder cannot spoof it.
func (m *SplitTunnelManager) ShouldUseTunnel(processNameOrPath string) bool {
	m.mu.RLock()
	mode := m.cfg.Mode
	procs := m.cfg.Processes
	m.mu.RUnlock()

	if mode == SplitModeOff {
		return true
	}
	base := crossPlatformBase(processNameOrPath)
	full := crossPlatformNorm(processNameOrPath)
	matched := false
	for _, p := range procs {
		pl := strings.ToLower(strings.TrimSpace(p))
		if pl == "" {
			continue
		}
		if strings.ContainsAny(pl, `/\`) {
			if full == crossPlatformNorm(pl) {
				matched = true
				break
			}
			continue
		}
		if base == pl {
			matched = true
			break
		}
	}
	if mode == SplitModeOn {
		return matched
	}
	// SplitModeBypass: matched processes go direct (false), everything else uses tunnel (true)
	return !matched
}

// crossPlatformBase extracts the lowercase executable basename across both Windows ('\') and POSIX ('/') separators.
func crossPlatformBase(p string) string {
	s := strings.TrimSpace(p)
	s = strings.TrimRight(s, `/\`)
	if idx := strings.LastIndexAny(s, `/\`); idx >= 0 {
		s = s[idx+1:]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

func crossPlatformNorm(p string) string {
	s := strings.ReplaceAll(strings.TrimSpace(p), `\`, `/`)
	return strings.ToLower(filepath.ToSlash(filepath.Clean(s)))
}

// BuildWFPAppFilters generates FWPM_CONDITION_ALE_APP_ID filter descriptors for the Windows WFP engine.
func (m *SplitTunnelManager) BuildWFPAppFilters() []WFPAppFilterSpec {
	m.mu.RLock()
	mode := m.cfg.Mode
	procs := append([]string(nil), m.cfg.Processes...)
	m.mu.RUnlock()

	if mode == SplitModeOff || len(procs) == 0 {
		return nil
	}
	action := "permit_direct"
	if mode == SplitModeOn {
		action = "permit_tunnel"
	}
	out := make([]WFPAppFilterSpec, 0, len(procs))
	for _, p := range procs {
		out = append(out, WFPAppFilterSpec{
			ConditionGUID: FWPMConditionALEAppIDGUID,
			AppPath:       p,
			Action:        action,
		})
	}
	return out
}

func normalizeSplitConfig(in SplitTunnelConfig) (SplitTunnelConfig, error) {
	switch in.Mode {
	case "", SplitModeOff:
		in.Mode = SplitModeOff
	case SplitModeOn, SplitModeBypass:
	default:
		return SplitTunnelConfig{}, fmt.Errorf("split_tunnel: invalid mode %q", in.Mode)
	}
	seen := make(map[string]struct{}, len(in.Processes))
	clean := make([]string, 0, len(in.Processes))
	for _, raw := range in.Processes {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		key := strings.ToLower(p)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		clean = append(clean, p)
	}
	slices.Sort(clean)
	in.Processes = clean
	return in, nil
}

func (m *SplitTunnelManager) copyConfigLocked() SplitTunnelConfig {
	cp := m.cfg
	cp.Processes = append([]string(nil), m.cfg.Processes...)
	return cp
}

func (m *SplitTunnelManager) loadLocked() error {
	raw, err := os.ReadFile(m.filePath)
	if err != nil {
		return err
	}
	var cfg SplitTunnelConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return err
	}
	norm, err := normalizeSplitConfig(cfg)
	if err != nil {
		return err
	}
	m.cfg = norm
	return nil
}

func (m *SplitTunnelManager) saveLocked() error {
	if m.filePath == "" {
		return nil
	}
	dir := filepath.Dir(m.filePath)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m.cfg, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".split-tmp-*")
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
	if err := os.Rename(tmp, m.filePath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
