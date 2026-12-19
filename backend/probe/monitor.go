package probe

import (
	"context"
	"math/rand"
	"sync"
	"time"
)

// HealthTransitionEvent is emitted when a location degrades from GREEN to YELLOW or RED.
type HealthTransitionEvent struct {
	LocationID string    `json:"locationId"`
	FromHealth Health    `json:"fromHealth"`
	ToHealth   Health    `json:"toHealth"`
	Reason     string    `json:"reason"`
	Timestamp  time.Time `json:"timestamp"`
}

// HealthMonitor runs jittered background probes (NEVER a fixed interval)
// and emits HealthTransitionEvent notifications on GREEN -> YELLOW/RED degradation.
type HealthMonitor struct {
	orch        *Orchestrator
	targetsFn   func() []TargetSpec
	onDegrade   func(HealthTransitionEvent)

	mu         sync.Mutex
	rng        *rand.Rand
	lastHealth map[string]Health
	cancel     context.CancelFunc
	done       chan struct{}
}

// NewHealthMonitor creates a deterministic jittered background health monitor.
func NewHealthMonitor(orch *Orchestrator, targetsFn func() []TargetSpec, onDegrade func(HealthTransitionEvent)) *HealthMonitor {
	seed := int64(42)
	if orch != nil {
		seed = orch.Settings().Seed
	}
	return &HealthMonitor{
		orch:       orch,
		targetsFn:  targetsFn,
		onDegrade:  onDegrade,
		rng:        rand.New(rand.NewSource(seed)),
		lastHealth: make(map[string]Health),
	}
}

// NextInterval computes base +/- random(0, base*0.30) deterministically from Settings.Seed.
// Guarantees zero fixed-interval heartbeats (Invariant #1 and #4).
func (m *HealthMonitor) NextInterval() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	baseSec := DefaultIntervalSec
	if m.orch != nil {
		baseSec = m.orch.Settings().IntervalSec
	}
	base := float64(baseSec) * float64(time.Second)
	span := base * 0.30
	// Uniform in [-span, +span]
	delta := (m.rng.Float64()*2.0 - 1.0) * span
	d := time.Duration(base + delta)
	minDur := time.Duration(MinIntervalSec) * time.Second
	if d < minDur {
		d = minDur
	}
	return d
}

// RunOnce probes all current targets once and emits degradation events on GREEN -> YELLOW/RED transitions.
func (m *HealthMonitor) RunOnce(ctx context.Context) []ProbeResult {
	if m.orch == nil || m.targetsFn == nil {
		return nil
	}
	targets := m.targetsFn()
	if len(targets) == 0 {
		return nil
	}
	results := m.orch.ProbeAll(ctx, targets, false, nil)
	for _, r := range results {
		m.mu.Lock()
		prev := m.lastHealth[r.LocationID]
		m.lastHealth[r.LocationID] = r.Health
		cb := m.onDegrade
		m.mu.Unlock()

		if prev == HealthGreen && (r.Health == HealthYellow || r.Health == HealthRed) && cb != nil {
			cb(HealthTransitionEvent{
				LocationID: r.LocationID,
				FromHealth: prev,
				ToHealth:   r.Health,
				Reason:     r.HealthReason,
				Timestamp:  r.Timestamp,
			})
		}
	}
	return results
}

// Start launches the background jittered loop using time.NewTimer (zero fixed-interval ticker).
func (m *HealthMonitor) Start(parent context.Context) {
	m.mu.Lock()
	if m.cancel != nil {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	m.cancel = cancel
	m.done = done
	m.mu.Unlock()

	go func() {
		defer close(done)
		for {
			wait := m.NextInterval()
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-timer.C:
				m.RunOnce(ctx)
			}
		}
	}()
}

// Stop cleanly terminates the background health monitor.
func (m *HealthMonitor) Stop() {
	m.mu.Lock()
	cancel := m.cancel
	done := m.done
	m.cancel = nil
	m.done = nil
	m.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
