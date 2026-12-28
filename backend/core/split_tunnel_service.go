package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// SplitTunnelState is exposed to React for per-app / per-process Split Tunneling (off / on / bypass).
type SplitTunnelState struct {
	Mode      string   `json:"mode"` // "off" | "on" | "bypass"
	Processes []string `json:"processes"`
	Locked    bool     `json:"locked"`
}

// RunningProcess describes a live desktop process returned to the UI picker.
type RunningProcess struct {
	Name string `json:"name"`
	PID  uint32 `json:"pid"`
}

// AttachProcessLister wires the OS-native running-process enumerator from platform/windows.
func AttachProcessLister(s *CoreService, fn func() []RunningProcess) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.procLister = fn
	s.mu.Unlock()
}

func (s *CoreService) splitTunnelPathLocked() string {
	if s.storagePath == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(s.storagePath), "split_tunnel.json")
}

func (s *CoreService) ensureSplitTunnelLocked() {
	if s.splitState.Mode != "" {
		return
	}
	s.splitState = SplitTunnelState{
		Mode:      "off",
		Processes: append([]string(nil), s.settings.SplitProcesses...),
	}
	if len(s.splitState.Processes) > 0 {
		s.splitState.Mode = "bypass"
	}
	if p := s.splitTunnelPathLocked(); p != "" {
		if raw, err := os.ReadFile(p); err == nil {
			var loaded SplitTunnelState
			if json.Unmarshal(raw, &loaded) == nil && loaded.Mode != "" {
				s.splitState = loaded
			}
		}
	}
}

// GetSplitTunnel returns current per-process split tunneling configuration.
func (s *CoreService) GetSplitTunnel() SplitTunnelState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ensureSplitTunnelLocked()
	cp := s.splitState
	cp.Processes = append([]string(nil), s.splitState.Processes...)
	return cp
}

// UpdateSplitTunnel validates, enforces owner/provider routing locks, persists split_tunnel.json,
// syncs settings, and hot-reloads sing-box with rollback on failure.
func (s *CoreService) UpdateSplitTunnel(next SplitTunnelState) (SplitTunnelState, error) {
	s.mu.Lock()
	s.ensureSplitTunnelLocked()
	if s.splitState.Locked {
		cp := s.splitState
		cp.Processes = append([]string(nil), s.splitState.Processes...)
		s.mu.Unlock()
		return cp, errors.New("split_tunnel: locked by provider policy")
	}
	if s.isMaxAnonymityActiveLocked() && strings.ToLower(strings.TrimSpace(next.Mode)) != "off" {
		cp := s.splitState
		cp.Processes = append([]string(nil), s.splitState.Processes...)
		s.mu.Unlock()
		return cp, errors.New("Split Tunneling отключен в режиме Максимальной анонимности (обход VPN может раскрыть ваш IP). Переключите режим в Настройках -> Безопасность.")
	}
	// Check if active/running subscription has OwnerPolicy.LockRouting or OwnerPolicy.LockSplitTunneling!
	targetProfID := strings.TrimSpace(s.runningProfileID)
	if targetProfID == "" {
		targetProfID = strings.TrimSpace(s.activeProfileID)
	}
	for _, pr := range s.profiles {
		if pr.ID == targetProfID && pr.SubID != "" {
			for _, sub := range s.subscriptions {
				if sub.ID == pr.SubID && sub.OwnerPolicy != nil && (sub.OwnerPolicy.LockRouting || sub.OwnerPolicy.LockSplitTunneling) {
					reason := sub.OwnerPolicy.LockSplitTunnelingReason
					if reason == "" {
						reason = sub.OwnerPolicy.LockRoutingReason
					}
					if reason == "" {
						reason = "Владелец ключа «" + subOwnerDisplayName(sub) + "» запретил изменение маршрутизации и Split Tunneling."
					}
					cp := s.splitState
					cp.Processes = append([]string(nil), s.splitState.Processes...)
					s.mu.Unlock()
					return cp, errors.New(reason)
				}
			}
			break
		}
	}

	mode := strings.ToLower(strings.TrimSpace(next.Mode))
	if mode != "off" && mode != "on" && mode != "bypass" {
		mode = "off"
	}
	seen := make(map[string]struct{}, len(next.Processes))
	clean := make([]string, 0, len(next.Processes))
	for _, raw := range next.Processes {
		p := strings.TrimSpace(raw)
		if p == "" {
			continue
		}
		k := strings.ToLower(p)
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		clean = append(clean, p)
	}
	slices.Sort(clean)

	prevState := s.splitState
	prevState.Processes = append([]string(nil), s.splitState.Processes...)
	prevProcs := append([]string(nil), s.settings.SplitProcesses...)

	s.splitState = SplitTunnelState{
		Mode:      mode,
		Processes: clean,
		Locked:    s.splitState.Locked,
	}
	s.settings.SplitProcesses = append([]string(nil), clean...)
	if path := s.splitTunnelPathLocked(); path != "" {
		if data, err := json.MarshalIndent(s.splitState, "", "  "); err == nil {
			if werr := WriteFileAtomic(path, data, 0o600); werr != nil {
				s.splitState = prevState
				s.settings.SplitProcesses = prevProcs
				s.mu.Unlock()
				return prevState, fmt.Errorf("split_tunnel: failed writing split_tunnel.json: %w", werr)
			}
		}
	}
	if serr := s.saveToDiskLockedErr(); serr != nil {
		s.splitState = prevState
		s.settings.SplitProcesses = prevProcs
		s.mu.Unlock()
		return prevState, serr
	}
	cp := s.splitState
	cp.Processes = append([]string(nil), s.splitState.Processes...)
	s.mu.Unlock()

	if rerr := s.reloadActiveProfile(); rerr != nil {
		s.mu.Lock()
		s.splitState = prevState
		s.settings.SplitProcesses = prevProcs
		if path := s.splitTunnelPathLocked(); path != "" {
			if data, err := json.MarshalIndent(s.splitState, "", "  "); err == nil {
				_ = WriteFileAtomic(path, data, 0o600)
			}
		}
		s.saveToDiskLocked()
		s.mu.Unlock()
		return prevState, rerr
	}
	return cp, nil
}

// ListRunningProcesses returns currently running desktop processes for the Split Tunneling picker.
func (s *CoreService) ListRunningProcesses() []RunningProcess {
	s.mu.RLock()
	fn := s.procLister
	s.mu.RUnlock()
	if fn != nil {
		return fn()
	}
	return []RunningProcess{}
}
