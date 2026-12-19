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

// SelectAutoBestServer picks the highest-scoring healthy server and selects (or hot-reloads) it.
func (s *CoreService) SelectAutoBestServer() (string, error) {
	s.ensureAutoSwitch()
	s.ensureProbeEngine()
	cands := s.buildSwitchCandidates()
	best, ok := s.autoSwitch.SelectBest(cands, "", "wifi")
	if !ok {
		return "", errors.New("autoswitch: no healthy server available")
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

func (s *CoreService) buildSwitchCandidates() []autoswitch.Candidate {
	s.mu.RLock()
	profs := append([]Profile(nil), s.profiles...)
	s.mu.RUnlock()
	probes := map[string]probe.ProbeResult{}
	if s.probeOrch != nil {
		probes = s.probeOrch.AllResults()
	}
	out := make([]autoswitch.Candidate, 0, len(profs))
	for _, p := range profs {
		cand := autoswitch.Candidate{
			ID:             p.ID,
			Name:           p.Name,
			Protocol:       p.Protocol,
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
	return out
}

func (s *CoreService) handleActiveDegradation(ev probe.HealthTransitionEvent) {
	s.ensureAutoSwitch()
	s.mu.RLock()
	activeID := s.activeProfileID
	s.mu.RUnlock()
	if ev.LocationID != activeID {
		return
	}
	dec := s.autoSwitch.EvaluateDegradation(activeID, ev.ToHealth, s.buildSwitchCandidates(), "wifi")
	if dec.ShouldNotify && dec.Message != "" {
		s.emitProbeEvent("valtis:notification", NotificationEvent{
			Kind:      "autoswitch",
			Title:     "VALTIS Auto-Switch",
			Message:   dec.Message,
			Timestamp: time.Now(),
		})
	}
	if dec.ShouldSwitch && dec.TargetID != "" {
		s.mu.Lock()
		s.activeProfileID = dec.TargetID
		s.saveToDiskLocked()
		s.mu.Unlock()
		if s.engine != nil && s.engine.Status().State == state.StateConnected {
			s.hotReloadIfConnected()
		}
	}
}
