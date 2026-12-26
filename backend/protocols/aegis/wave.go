package aegis

import (
	"fmt"
	"math/rand"
	"sync"
	"time"
)

// State represents the complete VALTIS-Aegis finite state machine (Invariant #3).
type State string

const (
	StateIdle      State = "IDLE"
	StateProbing   State = "PROBING"
	StateConnected State = "CONNECTED"
	StateDegraded  State = "DEGRADED"
	StateShifting  State = "SHIFTING"
	StateClosed    State = "CLOSED"
)

// Outcome triggers an explicit transition from any FSM state.
type Outcome string

const (
	OutcomeStart   Outcome = "start"
	OutcomeSuccess Outcome = "success"
	OutcomeTimeout Outcome = "timeout"
	OutcomeError   Outcome = "error"
	OutcomeClose   Outcome = "close"
	OutcomeReset   Outcome = "reset"
)

// WaveType classifies the exact TSPU / GFW censorship wave observed on the wire.
type WaveType string

const (
	WaveNone           WaveType = "none"
	Wave16KBStall      WaveType = "tspu_16kb_stall"
	WaveUDPBlock       WaveType = "udp_quic_block"
	WaveASNWhitelist   WaveType = "asn_whitelist_block"
	WaveSNIReset       WaveType = "sni_tls_reset"
	WaveMLFlowThrottle WaveType = "ml_flow_throttle"
	WaveActiveProbe    WaveType = "active_probe_detected"
)

// TelemetrySample captures real-time transport behavior used by the Wave Detector.
type TelemetrySample struct {
	NetworkType       string  `json:"networkType"`       // "wifi" | "ethernet" | "lte" | "5g"
	SYNTimeout        bool    `json:"synTimeout"`        // IP/ASN unreachable before TLS
	TLSHandshakeReset bool    `json:"tlsHandshakeReset"` // RST/EOF during TLS ClientHello/ServerHello
	StalledBytes      int64   `json:"stalledBytes"`      // bytes transferred before stall (12KB..24KB = 16KB wave!)
	UDPSilentDrop     bool    `json:"udpSilentDrop"`     // UDP/QUIC blocked
	LossRatio         float64 `json:"lossRatio"`         // 0.0..1.0
	LongFlowThrottled bool    `json:"longFlowThrottled"` // throughput collapsed on persistent TCP stream
	RTTMs             int     `json:"rttMs"`
}

// ShiftDecision records a deterministic gear transition and the exact TSPU/GFW wave that triggered it.
type ShiftDecision struct {
	State      State         `json:"state"`
	Wave       WaveType      `json:"wave"`
	FromGear   GearID        `json:"fromGear"`
	ToGear     GearID        `json:"toGear"`
	SNIDonor   string        `json:"sniDonor"`
	Switched   bool          `json:"switched"`
	Dwell      time.Duration `json:"dwell"`
	Reason     string        `json:"reason"`
	ProbeNonce []byte        `json:"probeNonce,omitempty"`
}

// Transition records one FSM step for auditability and determinism testing.
type Transition struct {
	From    State
	Outcome Outcome
	To      State
	Reason  string
}

// StateMachine enforces complete success/timeout/error coverage for every Aegis state.
type StateMachine struct {
	mu      sync.Mutex
	cur     State
	history []Transition
}

func NewStateMachine() *StateMachine {
	return &StateMachine{cur: StateIdle}
}

func (sm *StateMachine) Current() State {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return sm.cur
}

func (sm *StateMachine) History() []Transition {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return append([]Transition(nil), sm.history...)
}

func (sm *StateMachine) Step(outcome Outcome, reason string) (State, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	if outcome == OutcomeClose {
		prev := sm.cur
		sm.cur = StateClosed
		sm.history = append(sm.history, Transition{From: prev, Outcome: outcome, To: StateClosed, Reason: reason})
		return StateClosed, nil
	}
	if outcome == OutcomeReset {
		prev := sm.cur
		sm.cur = StateIdle
		sm.history = append(sm.history, Transition{From: prev, Outcome: outcome, To: StateIdle, Reason: reason})
		return StateIdle, nil
	}

	var next State
	switch sm.cur {
	case StateIdle:
		switch outcome {
		case OutcomeStart:
			next = StateProbing
		case OutcomeSuccess:
			next = StateConnected
		case OutcomeTimeout, OutcomeError:
			next = StateIdle
		default:
			return sm.cur, fmt.Errorf("aegis fsm: invalid outcome %q in %s", outcome, sm.cur)
		}
	case StateProbing:
		switch outcome {
		case OutcomeSuccess:
			next = StateConnected
		case OutcomeTimeout, OutcomeError:
			next = StateShifting
		default:
			return sm.cur, fmt.Errorf("aegis fsm: invalid outcome %q in %s", outcome, sm.cur)
		}
	case StateConnected:
		switch outcome {
		case OutcomeSuccess:
			next = StateConnected
		case OutcomeTimeout, OutcomeError:
			next = StateDegraded
		default:
			return sm.cur, fmt.Errorf("aegis fsm: invalid outcome %q in %s", outcome, sm.cur)
		}
	case StateDegraded:
		switch outcome {
		case OutcomeSuccess:
			next = StateConnected
		case OutcomeTimeout, OutcomeError:
			next = StateShifting
		default:
			return sm.cur, fmt.Errorf("aegis fsm: invalid outcome %q in %s", outcome, sm.cur)
		}
	case StateShifting:
		switch outcome {
		case OutcomeSuccess:
			next = StateConnected
		case OutcomeTimeout, OutcomeError:
			next = StateDegraded
		default:
			return sm.cur, fmt.Errorf("aegis fsm: invalid outcome %q in %s", outcome, sm.cur)
		}
	case StateClosed:
		switch outcome {
		case OutcomeStart:
			next = StateProbing
		default:
			next = StateClosed
		}
	}
	prev := sm.cur
	sm.cur = next
	sm.history = append(sm.history, Transition{From: prev, Outcome: outcome, To: next, Reason: reason})
	return next, nil
}

// ClassifyWave inspects a live transport telemetry sample and identifies the active TSPU/GFW wave.
func ClassifyWave(s TelemetrySample) WaveType {
	switch {
	case s.SYNTimeout:
		return WaveASNWhitelist
	case s.StalledBytes >= 10*1024 && s.StalledBytes <= 32*1024:
		return Wave16KBStall
	case s.TLSHandshakeReset:
		return WaveSNIReset
	case s.LongFlowThrottled:
		return WaveMLFlowThrottle
	case s.UDPSilentDrop || s.LossRatio >= 0.35:
		return WaveUDPBlock
	default:
		return WaveNone
	}
}

// Gearbox is the deterministic adaptive controller for VALTIS-Aegis.
// It remembers the best working gear per network type (Wi-Fi / LTE / 5G / Ethernet),
// classifies live TSPU/GFW waves, rotates SNI donors, and shifts gears with jittered dwell times.
type Gearbox struct {
	mu           sync.Mutex
	cfg          Config
	fsm          *StateMachine
	rng          *rand.Rand
	activeGear   GearID
	pendingGear  GearID
	sniIndex     int
	lastWave     WaveType
	degradeCount int
	shiftCount   int
	netBestGear  map[string]GearID
}

// NewGearbox creates a deterministic adaptive gearbox seeded strictly by cfg.Seed (Invariant #1).
func NewGearbox(cfg Config) (*Gearbox, error) {
	if err := cfg.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	return &Gearbox{
		cfg:         cfg,
		fsm:         NewStateMachine(),
		rng:         rand.New(rand.NewSource(cfg.Seed)),
		activeGear:  cfg.ActiveGear,
		lastWave:    WaveNone,
		netBestGear: make(map[string]GearID),
	}, nil
}

func (g *Gearbox) State() State       { return g.fsm.Current() }
func (g *Gearbox) ActiveGear() GearID { g.mu.Lock(); defer g.mu.Unlock(); return g.activeGear }
func (g *Gearbox) LastWave() WaveType { g.mu.Lock(); defer g.mu.Unlock(); return g.lastWave }
func (g *Gearbox) ShiftCount() int    { g.mu.Lock(); defer g.mu.Unlock(); return g.shiftCount }

// Start transitions the gearbox from IDLE into PROBING -> CONNECTED (or DEGRADED on failure).
func (g *Gearbox) Start(probeOK bool) State {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fsm.Current() == StateClosed {
		_, _ = g.fsm.Step(OutcomeReset, "restart")
	}
	_, _ = g.fsm.Step(OutcomeStart, "start")
	if probeOK {
		_, _ = g.fsm.Step(OutcomeSuccess, "initial gear healthy")
	} else {
		_, _ = g.fsm.Step(OutcomeTimeout, "initial gear degraded")
	}
	return g.fsm.Current()
}

// CurrentSNIDonor returns the currently selected SNI donor from SNIPool.
func (g *Gearbox) CurrentSNIDonor() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.cfg.SNIPool) == 0 {
		return g.cfg.SNI
	}
	return g.cfg.SNIPool[g.sniIndex%len(g.cfg.SNIPool)]
}

// BestGearForNetwork returns the remembered working gear for a network class (or default active gear).
func (g *Gearbox) BestGearForNetwork(netType string) GearID {
	g.mu.Lock()
	defer g.mu.Unlock()
	if best, ok := g.netBestGear[netType]; ok {
		return best
	}
	if netType == "lte" || netType == "5g" {
		if g.cfg.BridgeAddress != "" {
			return GearRUBridge
		}
		return GearXHTTPReality
	}
	return g.activeGear
}

// Observe evaluates a live telemetry sample, classifies any TSPU/GFW wave, and initiates a jittered gear shift
// when degradation crosses the threshold (unless cfg.Mode == "pinned").
func (g *Gearbox) Observe(sample TelemetrySample) ShiftDecision {
	g.mu.Lock()
	defer g.mu.Unlock()

	wave := ClassifyWave(sample)
	probeNonce := make([]byte, 12)
	for i := range probeNonce {
		probeNonce[i] = byte(g.rng.Intn(256))
	}

	if wave == WaveNone {
		g.degradeCount = 0
		g.lastWave = WaveNone
		if sample.NetworkType != "" {
			g.netBestGear[sample.NetworkType] = g.activeGear
		}
		_, _ = g.fsm.Step(OutcomeSuccess, "healthy telemetry")
		return ShiftDecision{
			State:      g.fsm.Current(),
			Wave:       WaveNone,
			FromGear:   g.activeGear,
			ToGear:     g.activeGear,
			SNIDonor:   g.sniAtLocked(),
			Switched:   false,
			Reason:     "канал стабилен",
			ProbeNonce: probeNonce,
		}
	}

	g.lastWave = wave
	g.degradeCount++

	// In pinned mode, report wave honestly without ever entering StateShifting or restarting the tunnel (M6 fix).
	if g.cfg.Mode == "pinned" {
		if g.fsm.Current() == StateConnected {
			_, _ = g.fsm.Step(OutcomeError, "wave detected in pinned mode")
		}
		return ShiftDecision{
			State:      g.fsm.Current(),
			Wave:       wave,
			FromGear:   g.activeGear,
			ToGear:     g.activeGear,
			SNIDonor:   g.sniAtLocked(),
			Switched:   false,
			Reason:     fmt.Sprintf("обнаружена волна %s (режим закреплен на %s)", wave, g.activeGear),
			ProbeNonce: probeNonce,
		}
	}

	// Deterministic non-fixed dwell (1.2s .. 4.8s) to avoid predictable switch bursts (Invariant #4).
	dwell := time.Duration(1200+g.rng.Intn(3600)) * time.Millisecond
	target := g.pickGearForWaveLocked(wave)

	if wave == WaveSNIReset && len(g.cfg.SNIPool) > 1 {
		g.sniIndex = (g.sniIndex + 1) % len(g.cfg.SNIPool)
	}

	// Fast escalation on critical waves (ASN whitelist / 16KB stall / TLS reset) or 2+ degraded samples.
	immediate := wave == WaveASNWhitelist || wave == Wave16KBStall || wave == WaveSNIReset
	if immediate || g.degradeCount >= 2 {
		if g.fsm.Current() == StateConnected {
			_, _ = g.fsm.Step(OutcomeError, string(wave))
		}
		_, _ = g.fsm.Step(OutcomeTimeout, "shifting gear: "+string(target))
		g.pendingGear = target
		return ShiftDecision{
			State:      g.fsm.Current(),
			Wave:       wave,
			FromGear:   g.activeGear,
			ToGear:     target,
			SNIDonor:   g.sniAtLocked(),
			Switched:   false, // finalized on CommitShift
			Dwell:      dwell,
			Reason:     fmt.Sprintf("волна %s -> переход %s -> %s", wave, g.activeGear, target),
			ProbeNonce: probeNonce,
		}
	}

	_, _ = g.fsm.Step(OutcomeError, "transient degradation")
	return ShiftDecision{
		State:      g.fsm.Current(),
		Wave:       wave,
		FromGear:   g.activeGear,
		ToGear:     g.activeGear,
		SNIDonor:   g.sniAtLocked(),
		Switched:   false,
		Dwell:      dwell,
		Reason:     fmt.Sprintf("наблюдается деградация (%s), проверка перед переключением", wave),
		ProbeNonce: probeNonce,
	}
}

// SetPendingGear updates the in-flight pending gear when autopilot selects a configured fallback gear (M5 fix).
func (g *Gearbox) SetPendingGear(target GearID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.fsm.Current() == StateShifting && target != "" {
		g.pendingGear = target
	}
}

// CommitShift finalizes a pending gear transition after the jittered dwell interval completes.
func (g *Gearbox) CommitShift(newGearHealthy bool, netType string) ShiftDecision {
	g.mu.Lock()
	defer g.mu.Unlock()

	from := g.activeGear
	to := g.pendingGear
	if to == "" {
		to = from
	}
	if newGearHealthy {
		g.activeGear = to
		g.pendingGear = ""
		g.degradeCount = 0
		if to != from {
			g.shiftCount++
		}
		if netType != "" {
			g.netBestGear[netType] = to
		}
		_, _ = g.fsm.Step(OutcomeSuccess, "shifted to "+string(to))
		return ShiftDecision{
			State:    g.fsm.Current(),
			Wave:     g.lastWave,
			FromGear: from,
			ToGear:   to,
			SNIDonor: g.sniAtLocked(),
			Switched: to != from,
			Reason:   fmt.Sprintf("активна передача %s (обход %s)", to, g.lastWave),
		}
	}

	// Candidate failed: advance to next configured gear in GearOrder cleanly.
	nextFallback := g.nextGearInLadderLocked(to)
	g.pendingGear = nextFallback
	_, _ = g.fsm.Step(OutcomeError, "shift target failed: "+string(to))
	return ShiftDecision{
		State:    g.fsm.Current(),
		Wave:     g.lastWave,
		FromGear: from,
		ToGear:   nextFallback,
		SNIDonor: g.sniAtLocked(),
		Switched: false,
		Reason:   fmt.Sprintf("передача %s недоступна, пробуем %s", to, nextFallback),
	}
}

func (g *Gearbox) sniAtLocked() string {
	if len(g.cfg.SNIPool) == 0 {
		return g.cfg.SNI
	}
	return g.cfg.SNIPool[g.sniIndex%len(g.cfg.SNIPool)]
}

func (g *Gearbox) pickGearForWaveLocked(wave WaveType) GearID {
	switch wave {
	case WaveASNWhitelist:
		if g.cfg.BridgeAddress != "" {
			return GearRUBridge
		}
		if g.cfg.CDNDomain != "" || g.cfg.CDNAddress != "" {
			return GearXHTTPCDN
		}
		return GearRUBridge
	case Wave16KBStall:
		if g.activeGear != GearXHTTPReality {
			return GearXHTTPReality
		}
		if g.cfg.CDNDomain != "" || g.cfg.CDNAddress != "" {
			return GearXHTTPCDN
		}
		return GearAnyTLSPad
	case WaveSNIReset:
		if g.activeGear != GearAnyTLSPad {
			return GearAnyTLSPad
		}
		if g.cfg.CDNDomain != "" || g.cfg.CDNAddress != "" {
			return GearXHTTPCDN
		}
		return GearXHTTPReality
	case WaveMLFlowThrottle:
		if g.activeGear != GearXHTTPReality {
			return GearXHTTPReality
		}
		return GearAnyTLSPad
	case WaveUDPBlock:
		if g.activeGear == GearXHTTPReality {
			return GearVisionReality
		}
		return GearXHTTPReality
	default:
		return g.nextGearInLadderLocked(g.activeGear)
	}
}

func (g *Gearbox) nextGearInLadderLocked(cur GearID) GearID {
	if len(g.cfg.GearOrder) == 0 {
		return GearXHTTPReality
	}
	for i, item := range g.cfg.GearOrder {
		if item == cur {
			return g.cfg.GearOrder[(i+1)%len(g.cfg.GearOrder)]
		}
	}
	return g.cfg.GearOrder[0]
}
