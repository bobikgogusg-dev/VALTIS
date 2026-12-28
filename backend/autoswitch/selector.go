package autoswitch

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/probe"
)

// SwitchMode controls automatic failover behavior on server degradation.
type SwitchMode string

const (
	ModeOff        SwitchMode = "off"         // Do not switch or notify
	ModePush       SwitchMode = "push"        // Notify user only
	ModeSwitch     SwitchMode = "switch"      // Auto-switch silently via session resumption
	ModeSwitchPush SwitchMode = "switch_push" // Auto-switch + push notification

	MinTriggerTimeoutSec     = 1
	MaxTriggerTimeoutSec     = 20
	DefaultTriggerTimeoutSec = 5
)

// Config holds Auto-Select & Auto-Switch settings (obeys Invariant #11/#14).
type Config struct {
	AutoSelect        bool       `json:"autoSelect"`
	SwitchMode        SwitchMode `json:"switchMode"`        // off | push | switch | switch_push
	TriggerTimeoutSec int        `json:"triggerTimeoutSec"` // 1..20s (default 5s)
	Locked            bool       `json:"locked,omitempty"`
}

// DefaultConfig returns safe defaults (AutoSelect ON, switch_push, 5s trigger timeout).
func DefaultConfig() Config {
	return Config{
		AutoSelect:        true,
		SwitchMode:        ModeSwitchPush,
		TriggerTimeoutSec: DefaultTriggerTimeoutSec,
	}
}

// Normalize clamps fields to valid ranges.
func (c *Config) Normalize() {
	switch c.SwitchMode {
	case ModeOff, ModePush, ModeSwitch, ModeSwitchPush:
	default:
		c.SwitchMode = ModeSwitchPush
	}
	if c.TriggerTimeoutSec < MinTriggerTimeoutSec {
		c.TriggerTimeoutSec = MinTriggerTimeoutSec
	}
	if c.TriggerTimeoutSec > MaxTriggerTimeoutSec {
		c.TriggerTimeoutSec = MaxTriggerTimeoutSec
	}
}

// Candidate summarizes one selectable server and its live probe telemetry.
type Candidate struct {
	ID             string       `json:"id"`
	SubID          string       `json:"subId,omitempty"`
	Name           string       `json:"name"`
	Protocol       string       `json:"protocol"`
	IsLTE          bool         `json:"isLte,omitempty"`
	Health         probe.Health `json:"health"`
	LatencyMs      int          `json:"latencyMs"`
	JitterMs       int          `json:"jitterMs"`
	SuccessRatePct float64      `json:"successRatePct"`
	AutoDisabled   bool         `json:"autoDisabled"`
}

var numberedLTETokenRe = regexp.MustCompile(`^(?:lte|лте|4g|5g)[0-9+]*(?:gb|гб)?$`)

// IsLTELocationName reports whether a profile name indicates an LTE / mobile-quota / whitelist-only
// location that MUST NOT be auto-selected or auto-switched unless the user picks it manually.
func IsLTELocationName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	// Multi-word / distinctive Russian & English phrases
	for _, phrase := range []string{
		"lte-auto", "auto-lte", "lte auto", "белые списки", "белый список",
		"мобильн", "whitelist", "cellular",
	} {
		if strings.Contains(low, phrase) {
			return true
		}
	}
	// Token-boundary check so words like "elite", "complete", "hotel", "4gb" do not falsely match,
	// while numbered LTE labels like "LTE1", "LTE2", "LTE15GB", "4G+", "5G+" DO match!
	tokens := strings.FieldsFunc(low, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || (r >= 'а' && r <= 'я') || r == 'ё' || r == '+')
	})
	for _, tok := range tokens {
		switch tok {
		case "lte", "4g", "5g", "mobile", "mob", "лте", "моб":
			return true
		}
		if numberedLTETokenRe.MatchString(tok) && tok != "4gb" && tok != "5gb" {
			return true
		}
	}
	return false
}

// Decision is returned when evaluating a degraded server or network transition.
type Decision struct {
	ShouldSwitch bool   `json:"shouldSwitch"`
	ShouldNotify bool   `json:"shouldNotify"`
	TargetID     string `json:"targetId,omitempty"`
	TargetName   string `json:"targetName,omitempty"`
	Reason       string `json:"reason,omitempty"`
	Message      string `json:"message,omitempty"`
}

// Controller manages Auto-Select scoring, degradation timers, manual-override protection, and switch counts.
type Controller struct {
	mu             sync.RWMutex
	cfg            Config
	manualSelected bool
	degradedAt     map[string]time.Time
	switchCount    int
	nowFn          func() time.Time
}

// NewController constructs an Auto-Select & Auto-Switch controller.
func NewController(cfg Config) *Controller {
	cfg.Normalize()
	return &Controller{
		cfg:        cfg,
		degradedAt: make(map[string]time.Time),
		nowFn:      time.Now,
	}
}

// Config returns the active configuration.
func (c *Controller) Config() Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

// UpdateConfig validates and updates settings unless locked by Provider Mode.
func (c *Controller) UpdateConfig(next Config) (Config, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.cfg.Locked {
		return c.cfg, errors.New("autoswitch: locked by provider policy")
	}
	next.Normalize()
	next.Locked = c.cfg.Locked
	c.cfg = next
	return c.cfg, nil
}

// ApplyProviderPolicy sets provider defaults and optional lock (Invariant #11/#14).
func (c *Controller) ApplyProviderPolicy(cfg Config, locked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	cfg.Normalize()
	cfg.Locked = locked
	c.cfg = cfg
}

// SetManualSelection marks whether the user manually chose a specific location (or cleared back to Auto).
func (c *Controller) SetManualSelection(manual bool) {
	c.mu.Lock()
	c.manualSelected = manual
	c.mu.Unlock()
}

// IsManualSelection reports whether the active server was manually pinned.
func (c *Controller) IsManualSelection() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.manualSelected
}

// SwitchCount returns total automatic failovers executed this session (for Health Dashboard).
func (c *Controller) SwitchCount() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.switchCount
}

// ScoreCandidate computes a deterministic lower-is-better quality score.
// LTE / mobile-quota / whitelist-only locations and explicitly failed nodes (LatencyMs < 0)
// ALWAYS return math.MaxFloat64 so auto-mode NEVER picks dead nodes or spends paid LTE quota.
func ScoreCandidate(cand Candidate, networkType string) float64 {
	if cand.AutoDisabled || cand.Health == probe.HealthRed || cand.LatencyMs < 0 || cand.IsLTE || IsLTELocationName(cand.Name) {
		return math.MaxFloat64
	}
	lat := float64(cand.LatencyMs)
	untested := lat == 0
	if untested {
		// Untested nodes are ranked strictly below verified working nodes (even 400-800ms working nodes!)
		lat = 2500.0
	}
	jit := float64(cand.JitterMs)
	if jit < 0 {
		jit = 0
	}
	sr := cand.SuccessRatePct
	if sr <= 0 {
		if untested {
			sr = 50.0
		} else {
			return math.MaxFloat64
		}
	}
	score := lat + jit*2.0 + (100.0-sr)*4.0
	if cand.Health == probe.HealthYellow {
		score += 120.0
	}

	proto := strings.ToLower(cand.Protocol)
	netLow := strings.ToLower(networkType)
	isMobile := netLow == "lte" || netLow == "5g" || netLow == "mobile" || netLow == "cellular"
	if isMobile {
		if proto == "valtis-aegis" || proto == "anytls" {
			score -= 15.0 // VALTIS-Aegis adaptive / AnyTLS preferred for unstable mobile links
		}
	} else {
		if proto == "valtis-aegis" {
			score -= 10.0 // VALTIS-Aegis preferred for fast Wi-Fi/Ethernet
		}
		if strings.Contains(strings.ToLower(cand.Name), "wi-fi") || strings.Contains(strings.ToLower(cand.Name), "wifi") {
			score -= 20.0
		}
	}
	return score
}

// SelectBest picks the healthiest, fastest server from candidates (excluding optional excludeID).
// When excludeID is present in candidates with a non-empty SubID, strictly restricts selection to the same SubID.
func (c *Controller) SelectBest(candidates []Candidate, excludeID, networkType string) (Candidate, bool) {
	requiredSubID := ""
	hasRequiredSub := false
	if excludeID != "" {
		for _, cand := range candidates {
			if cand.ID == excludeID && cand.SubID != "" {
				requiredSubID = cand.SubID
				hasRequiredSub = true
				break
			}
		}
	}
	bestScore := math.MaxFloat64
	var best Candidate
	found := false
	for _, cand := range candidates {
		if cand.ID == "" || cand.ID == excludeID {
			continue
		}
		if hasRequiredSub && cand.SubID != requiredSubID {
			continue
		}
		s := ScoreCandidate(cand, networkType)
		if s < bestScore {
			bestScore = s
			best = cand
			found = true
		}
	}
	return best, found
}

// EvaluateDegradation decides whether to notify or failover when currentID degrades to YELLOW/RED.
func (c *Controller) EvaluateDegradation(currentID string, currentHealth probe.Health, candidates []Candidate, networkType string) Decision {
	c.mu.Lock()
	defer c.mu.Unlock()

	if currentHealth == probe.HealthGreen {
		delete(c.degradedAt, currentID)
		return Decision{}
	}
	if c.cfg.SwitchMode == ModeOff {
		return Decision{Reason: "switch_mode_off"}
	}

	now := c.nowFn()
	since, exists := c.degradedAt[currentID]
	if !exists {
		c.degradedAt[currentID] = now
		since = now
	}
	if now.Sub(since) < time.Duration(c.cfg.TriggerTimeoutSec)*time.Second {
		return Decision{Reason: "trigger_timeout_pending"}
	}

	best, ok := c.SelectBest(candidates, currentID, networkType)
	if !ok {
		return Decision{Reason: "no_healthy_alternative"}
	}

	delete(c.degradedAt, currentID)
	// Protect explicit user manual selection from silent auto-switching; still notify in push/switch_push modes!
	if c.manualSelected {
		if c.cfg.SwitchMode == ModePush || c.cfg.SwitchMode == ModeSwitchPush {
			return Decision{
				ShouldSwitch: false,
				ShouldNotify: true,
				TargetID:     best.ID,
				TargetName:   best.Name,
				Reason:       "manual_override_notify",
				Message:      fmt.Sprintf("Сервер замедлился, рекомендуем переключиться на %s", best.Name),
			}
		}
		return Decision{Reason: "manual_override"}
	}
	switch c.cfg.SwitchMode {
	case ModePush:
		return Decision{
			ShouldSwitch: false,
			ShouldNotify: true,
			TargetID:     best.ID,
			TargetName:   best.Name,
			Reason:       "degraded_push_only",
			Message:      fmt.Sprintf("Сервер замедлился, рекомендуем переключиться на %s", best.Name),
		}
	case ModeSwitch:
		c.switchCount++
		return Decision{
			ShouldSwitch: true,
			ShouldNotify: false,
			TargetID:     best.ID,
			TargetName:   best.Name,
			Reason:       "degraded_auto_switch",
		}
	case ModeSwitchPush:
		c.switchCount++
		return Decision{
			ShouldSwitch: true,
			ShouldNotify: true,
			TargetID:     best.ID,
			TargetName:   best.Name,
			Reason:       "degraded_auto_switch_push",
			Message:      fmt.Sprintf("Сервер замедлился, переключаюсь на %s", best.Name),
		}
	default:
		return Decision{}
	}
}
