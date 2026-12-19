package apex

import (
	"encoding/binary"
	"errors"
	"math/rand"
	"sync"
	"time"
)

const (
	TLVProbeReq   byte = 0x10
	TLVProbeAck   byte = 0x11
	TLVLadderHint byte = 0x12

	FlagUDPDrop           uint16 = 1 << 0
	FlagTLSRST            uint16 = 1 << 1
	FlagSNIBlock          uint16 = 1 << 2
	FlagHighJitter        uint16 = 1 << 3
	FlagWhitelistSuspect  uint16 = 1 << 4
)

// DPIProfileSample captures passive flow telemetry evaluated by APEX instead of naive ICMP/TCP ping.
type DPIProfileSample struct {
	LossRatio        float64 // 0.0..1.0
	TCPRstObserved   bool
	UDPSilentDrop    bool
	SNIResetObserved bool
	HandshakeFailed  bool
}

// IsAnomalous returns true when DPI interference indicators are present.
func (d DPIProfileSample) IsAnomalous() bool {
	return d.HandshakeFailed || d.TCPRstObserved || d.UDPSilentDrop || d.SNIResetObserved || d.LossRatio >= 0.25
}

// Flags converts a DPIProfileSample into the wire TLV bitmask.
func (d DPIProfileSample) Flags() uint16 {
	var f uint16
	if d.UDPSilentDrop {
		f |= FlagUDPDrop
	}
	if d.TCPRstObserved {
		f |= FlagTLSRST
	}
	if d.SNIResetObserved {
		f |= FlagSNIBlock
	}
	if d.LossRatio >= 0.25 {
		f |= FlagHighJitter
	}
	if d.HandshakeFailed && d.UDPSilentDrop && d.TCPRstObserved {
		f |= FlagWhitelistSuspect
	}
	return f
}

// SwitchDecision records one deterministic control action taken by APEX.
type SwitchDecision struct {
	FromTier  string
	ToTier    string
	State     State
	Dwell     time.Duration
	Switched  bool
	Reason    string
	ProbeWire []byte
}

// Controller implements APEX's deterministic anti-probing hysteresis and fallback ladder.
// Seed source: Config.Seed -> rand.New(rand.NewSource(seed)). Zero global/time seeding.
type Controller struct {
	mu           sync.Mutex
	cfg          Config
	fsm          *StateMachine
	rng          *rand.Rand
	tierIdx      int
	failStreak   int
	probeSeq     uint32
	pendingDwell time.Duration
}

// NewController creates a deterministic APEX controller.
func NewController(cfg Config) (*Controller, error) {
	if err := cfg.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	return &Controller{
		cfg: cfg,
		fsm: NewStateMachine(),
		rng: rand.New(rand.NewSource(cfg.Seed)),
	}, nil
}

// CurrentTier returns the active transport identifier from the ladder.
func (c *Controller) CurrentTier() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cfg.Ladder[c.tierIdx]
}

// State returns the current FSM state.
func (c *Controller) State() State {
	return c.fsm.Current()
}

// Start transitions IDLE -> PROBING -> ACTIVE on tier 0 once initial transport succeeds.
func (c *Controller) Start(initialHandshakeOK bool) SwitchDecision {
	c.mu.Lock()
	defer c.mu.Unlock()

	if c.fsm.Current() == StateIdle {
		_, _ = c.fsm.Step(OutcomeSuccess, "")
	}
	tier := c.cfg.Ladder[c.tierIdx]
	if initialHandshakeOK {
		_, _ = c.fsm.Step(OutcomeSuccess, "")
		c.failStreak = 0
		return SwitchDecision{FromTier: tier, ToTier: tier, State: c.fsm.Current(), Reason: "initial_connected"}
	}
	_, _ = c.fsm.Step(OutcomeError, "initial_handshake_failed")
	c.pendingDwell = c.nextDwellLocked()
	return SwitchDecision{
		FromTier:  tier,
		ToTier:    c.peekNextTierLocked(),
		State:     c.fsm.Current(),
		Dwell:     c.pendingDwell,
		Switched:  false,
		Reason:    "initial_failed_dwell_scheduled",
		ProbeWire: c.encodeProbeTLVLocked(TLVProbeReq, FlagTLSRST),
	}
}

// ObserveTelemetry processes one DPI-profile sample deterministically.
// Enforces anti-probing failure quorum (K_fail >= 3) and deterministic dwell [1.5s..5.0s].
func (c *Controller) ObserveTelemetry(sample DPIProfileSample) SwitchDecision {
	c.mu.Lock()
	defer c.mu.Unlock()

	curTier := c.cfg.Ladder[c.tierIdx]
	if !sample.IsAnomalous() {
		c.failStreak = 0
		if c.fsm.Current() == StateDegraded || c.fsm.Current() == StateSwitchWait {
			_, _ = c.fsm.Step(OutcomeSuccess, "")
		}
		return SwitchDecision{
			FromTier: curTier,
			ToTier:   curTier,
			State:    c.fsm.Current(),
			Switched: false,
			Reason:   "healthy",
		}
	}

	c.failStreak++
	// Anti-probing guard: never switch immediately on a single dropped packet.
	if c.failStreak < c.cfg.FailureQuorum {
		return SwitchDecision{
			FromTier: curTier,
			ToTier:   curTier,
			State:    c.fsm.Current(),
			Switched: false,
			Reason:   "below_failure_quorum",
		}
	}

	// Failure quorum met: transition ACTIVE -> DEGRADED -> SWITCH_WAIT with deterministic dwell.
	if c.fsm.Current() == StateActive {
		_, _ = c.fsm.Step(OutcomeQuorumFailed, "dpi_anomaly_quorum")
	}
	if c.fsm.Current() == StateDegraded {
		_, _ = c.fsm.Step(OutcomeError, "dpi_block_confirmed")
	}
	c.pendingDwell = c.nextDwellLocked()
	probeWire := c.encodeProbeTLVLocked(TLVProbeReq, sample.Flags())

	return SwitchDecision{
		FromTier:  curTier,
		ToTier:    c.peekNextTierLocked(),
		State:     c.fsm.Current(),
		Dwell:     c.pendingDwell,
		Switched:  false,
		Reason:    "switch_dwell_scheduled",
		ProbeWire: probeWire,
	}
}

// CompleteDwell executes the scheduled tier switch after Dwell has elapsed without recovery.
func (c *Controller) CompleteDwell(nextTierHandshakeOK bool) SwitchDecision {
	c.mu.Lock()
	defer c.mu.Unlock()

	fromTier := c.cfg.Ladder[c.tierIdx]
	if c.fsm.Current() != StateSwitchWait {
		return SwitchDecision{FromTier: fromTier, ToTier: fromTier, State: c.fsm.Current(), Reason: "not_in_switch_wait"}
	}

	if c.tierIdx+1 >= len(c.cfg.Ladder) {
		_, _ = c.fsm.Step(OutcomeLadderExhaust, "ladder_exhausted")
		cooldown := c.nextCooldownLocked()
		c.tierIdx = 0
		c.failStreak = 0
		return SwitchDecision{
			FromTier: fromTier,
			ToTier:   c.cfg.Ladder[0],
			State:    c.fsm.Current(),
			Dwell:    cooldown,
			Switched: false,
			Reason:   "cooldown_entered",
		}
	}

	c.tierIdx++
	c.failStreak = 0
	toTier := c.cfg.Ladder[c.tierIdx]
	_, _ = c.fsm.Step(OutcomeDwellElapsed, "")

	if nextTierHandshakeOK {
		_, _ = c.fsm.Step(OutcomeSuccess, "")
		return SwitchDecision{
			FromTier: fromTier,
			ToTier:   toTier,
			State:    c.fsm.Current(),
			Dwell:    c.pendingDwell,
			Switched: true,
			Reason:   "switched_tier",
		}
	}

	_, _ = c.fsm.Step(OutcomeError, "next_tier_failed")
	c.pendingDwell = c.nextDwellLocked()
	return SwitchDecision{
		FromTier: fromTier,
		ToTier:   toTier,
		State:    c.fsm.Current(),
		Dwell:    c.pendingDwell,
		Switched: false,
		Reason:   "next_tier_failed_retry_dwell",
	}
}

func (c *Controller) nextDwellLocked() time.Duration {
	// Deterministic uniform [1500ms..5000ms] from Config.Seed.
	ms := MinDwellMs + c.rng.Intn(MaxDwellMs-MinDwellMs+1)
	return time.Duration(ms) * time.Millisecond
}

func (c *Controller) nextCooldownLocked() time.Duration {
	// Deterministic backoff [4000ms..10000ms].
	ms := 4000 + c.rng.Intn(6001)
	return time.Duration(ms) * time.Millisecond
}

func (c *Controller) peekNextTierLocked() string {
	if c.tierIdx+1 < len(c.cfg.Ladder) {
		return c.cfg.Ladder[c.tierIdx+1]
	}
	return c.cfg.Ladder[0]
}

func (c *Controller) encodeProbeTLVLocked(tlvType byte, flags uint16) []byte {
	c.probeSeq++
	padLen := 4 + c.rng.Intn(61)
	wire := make([]byte, 1+4+2+1+padLen)
	wire[0] = tlvType
	binary.BigEndian.PutUint32(wire[1:5], c.probeSeq)
	binary.BigEndian.PutUint16(wire[5:7], flags)
	wire[7] = byte(padLen)
	for i := 8; i < len(wire); i++ {
		wire[i] = byte(c.rng.Intn(256))
	}
	return wire
}

// DecodeProbeTLV validates and decodes an in-band APEX telemetry TLV frame.
func DecodeProbeTLV(wire []byte) (tlvType byte, seq uint32, flags uint16, err error) {
	if len(wire) < 8 {
		return 0, 0, 0, errors.New("apex: short probe tlv")
	}
	padLen := int(wire[7])
	if 8+padLen != len(wire) {
		return 0, 0, 0, errors.New("apex: probe tlv length mismatch")
	}
	return wire[0], binary.BigEndian.Uint32(wire[1:5]), binary.BigEndian.Uint16(wire[5:7]), nil
}
