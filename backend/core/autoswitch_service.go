package core

import (
	"errors"
	"time"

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
	s.hotReloadIfConnected()
	return best.ID, nil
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
		cand := autoswitch.Candidate{
			ID:             p.ID,
			SubID:          p.SubID,
			Name:           p.Name,
			Protocol:       p.Protocol,
			IsLTE:          false,
			Health:         probe.HealthGreen,
			LatencyMs:      p.LatencyMs,
			SuccessRatePct: 100,
		}
		if pr, ok := probes[p.ID]; ok {
			if pr.ProtocolTested {
				cand.Health = pr.Health
				cand.SuccessRatePct = pr.SuccessRatePct
				cand.AutoDisabled = pr.AutoDisabled
			}
			if pr.LatencyMs > 0 {
				cand.LatencyMs = pr.LatencyMs
			}
			cand.JitterMs = pr.JitterMs
		}
		out = append(out, cand)
	}
	return out, skippedLTE
}

func (s *CoreService) handleActiveDegradation(ev probe.HealthTransitionEvent) {
	s.ensureAutoSwitch()
	s.mu.RLock()
	activeID := s.activeProfileID
	activeSubID := ""
	activeName := ""
	for _, p := range s.profiles {
		if p.ID == activeID {
			activeSubID = p.SubID
			activeName = p.Name
			break
		}
	}
	s.mu.RUnlock()
	if ev.LocationID != activeID {
		return
	}
	// If the user explicitly chose an LTE node manually, never auto-switch it away unexpectedly.
	if autoswitch.IsLTELocationName(activeName) {
		return
	}
	cands, _ := s.buildSwitchCandidatesForSub(activeSubID)
	dec := s.autoSwitch.EvaluateDegradation(activeID, ev.ToHealth, cands, "wifi")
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
		// Revalidate active profile & target eligibility under lock so we never clobber a concurrent manual selection!
		if s.activeProfileID == activeID {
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
			s.hotReloadIfConnected()
		}
	}
}
