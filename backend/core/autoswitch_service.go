package core

import (
	"errors"
	"strings"
	"time"

	"valtis-next/backend/adapt"
	"valtis-next/backend/autoswitch"
	"valtis-next/backend/probe"
	"valtis-next/backend/state"
)

// NotificationEvent is emitted over Wails v3 ("valtis:notification") for push toasts.
type NotificationEvent struct {
	Kind      string    `json:"kind"` // "autoswitch" | "subscription" | "error" | "info"
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	Timestamp time.Time `json:"timestamp"`
}

func (s *CoreService) ensureAutoSwitch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.autoSwitch == nil {
		cfg := autoswitch.DefaultConfig()
		if s.loadedAutoSwitch != nil {
			cfg = *s.loadedAutoSwitch
		}
		s.autoSwitch = autoswitch.NewController(cfg)
		if s.loadedManualSelected != nil && *s.loadedManualSelected {
			s.autoSwitch.SetManualSelection(true)
		}
	}
}

// GetAutoSwitchConfig returns active Auto-Select & Auto-Switch settings.
func (s *CoreService) GetAutoSwitchConfig() autoswitch.Config {
	s.ensureAutoSwitch()
	return s.autoSwitch.Config()
}

// UpdateAutoSwitchConfig saves Auto-Select & Auto-Switch settings (enforcing provider lock).
func (s *CoreService) UpdateAutoSwitchConfig(cfg autoswitch.Config) (autoswitch.Config, error) {
	s.ensureAutoSwitch()
	updated, err := s.autoSwitch.UpdateConfig(cfg)
	if err == nil {
		s.mu.Lock()
		s.saveToDiskLocked()
		s.mu.Unlock()
	}
	return updated, err
}

// IsAutoModeActive reports whether "Auto" best-server mode is currently selected.
func (s *CoreService) IsAutoModeActive() bool {
	s.ensureAutoSwitch()
	return s.autoSwitch.Config().AutoSelect && !s.autoSwitch.IsManualSelection()
}

// SelectAutoBestServer picks the highest-scoring healthy non-LTE server strictly within
// the currently active subscription (never jumping to another subscription and never auto-enabling LTE).
func (s *CoreService) SelectAutoBestServer() (string, error) {
	return s.SelectAutoBestServerForSub(s.activeSubscriptionID())
}

// SelectAutoBestServerForSub picks the best healthy non-LTE server strictly inside targetSubID.
func (s *CoreService) SelectAutoBestServerForSub(targetSubID string) (string, error) {
	s.mu.RLock()
	if s.isMaxAnonymityActiveLocked() {
		s.mu.RUnlock()
		return "", errors.New("Автовыбор заблокирован в режиме Максимальной анонимности. Чтобы вернуть авто-режимы, перейдите: Настройки -> Безопасность -> Режим приватности: Стандартный.")
	}
	if locked, reason := s.isSubAutoSwitchLockedLocked(targetSubID); locked {
		s.mu.RUnlock()
		return "", errors.New(reason)
	}
	s.mu.RUnlock()
	s.ensureAutoSwitch()
	s.ensureProbeEngine()
	cands, skippedLTE := s.buildSwitchCandidatesForSub(targetSubID)
	best, ok := s.autoSwitch.SelectBest(cands, "", "wifi")
	if !ok {
		if skippedLTE > 0 {
			return "", errors.New("autoswitch: в активной подписке доступны только LTE-локации (LTE включается только вручную)")
		}
		return "", errors.New("autoswitch: no healthy server available in active subscription")
	}
	s.autoSwitch.SetManualSelection(false)
	s.mu.Lock()
	s.activeProfileID = best.ID
	s.saveToDiskLocked()
	s.mu.Unlock()
	_ = s.switchRunningProfileIfConnected(best.ID)
	return best.ID, nil
}

// switchRunningProfileIfConnected switches an active VPN session directly to targetID
// (unlike reloadActiveProfile which restarts the existing runningProfileID for settings updates).
func (s *CoreService) switchRunningProfileIfConnected(targetID string) error {
	id := strings.TrimSpace(targetID)
	if id == "" || s.engine == nil || s.engine.Status().State != state.StateConnected {
		return nil
	}
	s.connectMu.Lock()
	defer s.connectMu.Unlock()
	if s.engine.Status().State != state.StateConnected {
		return nil
	}
	_, err := s.startProfileLocked(id, true)
	return err
}

// GetAutoConnectProfileID picks a safe startup auto-connect profile ID, NEVER auto-selecting
// an LTE / mobile-quota / whitelist-only location on app startup (LTE is manual-only) and never
// jumping across subscriptions when the active subscription is known (P1-14 / P1-15).
func (s *CoreService) GetAutoConnectProfileID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	activeID := strings.TrimSpace(s.activeProfileID)
	activeSubID := ""
	isAllowed := func(p Profile) bool {
		if autoswitch.IsLTELocationName(p.Name) {
			return false
		}
		if !s.IsProtocolAllowedByProvider(p.Protocol) {
			return false
		}
		if s.checkSubAllowedProtocolLocked(p.SubID, p.Protocol) != nil {
			return false
		}
		if s.isMaxAnonymityActiveLocked() && !EvaluateProfileForMaxAnonymity(p).Allowed {
			return false
		}
		return true
	}
	for _, p := range s.profiles {
		if p.ID == activeID {
			if isAllowed(p) {
				return p.ID
			}
			activeSubID = p.SubID
			break
		}
	}
	// If activeProfileID was LTE or disallowed, fall back strictly inside the same subscription (never jump keys!).
	if activeSubID != "" {
		for _, p := range s.profiles {
			if p.SubID == activeSubID && isAllowed(p) {
				return p.ID
			}
		}
		return ""
	}
	for _, p := range s.profiles {
		if isAllowed(p) {
			return p.ID
		}
	}
	return ""
}

// GetSwitchCount returns total automatic failovers executed this session.
func (s *CoreService) GetSwitchCount() int {
	s.ensureAutoSwitch()
	return s.autoSwitch.SwitchCount()
}

func (s *CoreService) activeSubscriptionID() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.profiles {
		if p.ID == s.activeProfileID {
			return p.SubID
		}
	}
	if len(s.subscriptions) > 0 {
		return s.subscriptions[0].ID
	}
	if len(s.profiles) > 0 {
		return s.profiles[0].SubID
	}
	return ""
}

func (s *CoreService) buildSwitchCandidates() []autoswitch.Candidate {
	cands, _ := s.buildSwitchCandidatesForSub(s.activeSubscriptionID())
	return cands
}

func (s *CoreService) buildSwitchCandidatesForSub(targetSubID string) ([]autoswitch.Candidate, int) {
	s.mu.RLock()
	profs := append([]Profile(nil), s.profiles...)
	allowedSubProto := make(map[string]bool, len(profs))
	for _, p := range profs {
		if p.SubID == targetSubID {
			allowedSubProto[p.ID] = s.checkSubAllowedProtocolLocked(p.SubID, p.Protocol) == nil
		}
	}
	s.mu.RUnlock()
	probes := map[string]probe.ProbeResult{}
	if s.probeOrch != nil {
		probes = s.probeOrch.AllResults()
	}
	out := make([]autoswitch.Candidate, 0, len(profs))
	skippedLTE := 0
	for _, p := range profs {
		// Strictly keep Auto-Select / Auto-Switch inside the active subscription (never jump across keys!)
		if p.SubID != targetSubID {
			continue
		}
		// Never auto-select or auto-failover onto LTE / mobile-quota / whitelist-only nodes
		if autoswitch.IsLTELocationName(p.Name) {
			skippedLTE++
			continue
		}
		// Respect provider AND subscription-owner protocol allowlist so Auto-Select/Auto-Switch never picks a disallowed protocol.
		if !s.IsProtocolAllowedByProvider(p.Protocol) || !allowedSubProto[p.ID] {
			continue
		}
		health := probe.HealthGreen
		sr := 0.0
		if p.LatencyMs < 0 {
			health = probe.HealthRed
		} else if p.LatencyMs > 0 {
			sr = 100.0
		}
		cand := autoswitch.Candidate{
			ID:             p.ID,
			SubID:          p.SubID,
			Name:           p.Name,
			Protocol:       p.Protocol,
			IsLTE:          false,
			Health:         health,
			LatencyMs:      p.LatencyMs,
			SuccessRatePct: sr,
		}
		if pr, ok := probes[p.ID]; ok {
			isNonTransportErr := probe.IsNonTransportProbeError(pr.HealthReason)
			if pr.ProtocolTested && !isNonTransportErr {
				cand.Health = pr.Health
				cand.SuccessRatePct = pr.SuccessRatePct
				cand.AutoDisabled = pr.AutoDisabled
			}
			if pr.LatencyMs > 0 {
				cand.LatencyMs = pr.LatencyMs
				if cand.SuccessRatePct <= 0 {
					cand.SuccessRatePct = 100.0
				}
			} else if pr.LatencyMs < 0 && !isNonTransportErr {
				if pr.AvailabilityOnly && pr.LastGoodLatencyMs > 0 && pr.QuickStatus == probe.QuickStatusTimeout {
					// Transient Availability timeout must NOT mark a previously working server RED in autoswitch!
					cand.LatencyMs = pr.LastGoodLatencyMs
				} else {
					cand.LatencyMs = -1
					cand.Health = probe.HealthRed
				}
			}
			cand.JitterMs = pr.JitterMs
		}
		out = append(out, cand)
	}
	return out, skippedLTE
}

func (s *CoreService) handleActiveDegradation(ev probe.HealthTransitionEvent) {
	// Only evaluate automatic failover while a VPN session is actually connected!
	if s.engine == nil || s.engine.Status().State != state.StateConnected {
		return
	}
	s.ensureAutoSwitch()
	s.mu.RLock()
	runID := strings.TrimSpace(s.runningProfileID)
	if runID == "" {
		runID = strings.TrimSpace(s.activeProfileID)
	}
	activeSubID := ""
	activeName := ""
	for _, p := range s.profiles {
		if p.ID == runID {
			activeSubID = p.SubID
			activeName = p.Name
			break
		}
	}
	s.mu.RUnlock()
	if runID == "" || ev.LocationID != runID {
		return
	}
	// If the user explicitly chose an LTE node manually, never auto-switch it away unexpectedly.
	if autoswitch.IsLTELocationName(activeName) {
		return
	}
	netType := string(adapt.CollectFingerprint("").NetworkType)
	if netType == "" {
		netType = "wifi"
	}
	cands, _ := s.buildSwitchCandidatesForSub(activeSubID)
	dec := s.autoSwitch.EvaluateDegradation(runID, ev.ToHealth, cands, netType)
	if dec.ShouldNotify && dec.Message != "" {
		s.emitProbeEvent("valtis:notification", NotificationEvent{
			Kind:      "autoswitch",
			Title:     "VALTIS Auto-Switch",
			Message:   dec.Message,
			Timestamp: time.Now(),
		})
	}
	if dec.ShouldSwitch && dec.TargetID != "" {
		committed := false
		s.mu.Lock()
		// Revalidate running profile & target eligibility under lock so we never clobber a concurrent manual switch!
		curRun := strings.TrimSpace(s.runningProfileID)
		if curRun == "" {
			curRun = strings.TrimSpace(s.activeProfileID)
		}
		if curRun == runID {
			for _, p := range s.profiles {
				if p.ID == dec.TargetID && p.SubID == activeSubID && !autoswitch.IsLTELocationName(p.Name) {
					s.activeProfileID = dec.TargetID
					s.saveToDiskLocked()
					committed = true
					break
				}
			}
		}
		s.mu.Unlock()
		if committed && s.engine != nil && s.engine.Status().State == state.StateConnected {
			_ = s.switchRunningProfileIfConnected(dec.TargetID)
		}
	}
}
