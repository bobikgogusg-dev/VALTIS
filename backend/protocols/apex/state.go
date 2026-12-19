package apex

import (
	"fmt"
	"sync"
)

// State represents the complete VALTIS-APEX meta-controller FSM.
type State string

const (
	StateIdle       State = "IDLE"
	StateProbing    State = "PROBING"
	StateActive     State = "ACTIVE"
	StateDegraded   State = "DEGRADED"
	StateSwitchWait State = "SWITCH_WAIT"
	StateCooldown   State = "COOLDOWN"
	StateFailed     State = "FAILED"
)

// Outcome classifies every transition trigger.
type Outcome string

const (
	OutcomeSuccess       Outcome = "SUCCESS"
	OutcomeTimeout       Outcome = "TIMEOUT"
	OutcomeError         Outcome = "ERROR"
	OutcomeQuorumFailed  Outcome = "QUORUM_FAILED"
	OutcomeDwellElapsed  Outcome = "DWELL_ELAPSED"
	OutcomeLadderExhaust Outcome = "LADDER_EXHAUSTED"
	OutcomeReset         Outcome = "RESET"
)

// StateMachine enforces complete success/timeout/error transitions for every APEX state.
type StateMachine struct {
	mu      sync.RWMutex
	cur     State
	lastErr string
}

// NewStateMachine initializes APEX in IDLE.
func NewStateMachine() *StateMachine {
	return &StateMachine{cur: StateIdle}
}

func (sm *StateMachine) Current() State {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.cur
}

func (sm *StateMachine) LastError() string {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.lastErr
}

// Step advances the APEX state machine deterministically.
func (sm *StateMachine) Step(out Outcome, reason string) (State, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	switch sm.cur {
	case StateIdle:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateProbing
			sm.lastErr = ""
		case OutcomeTimeout:
			sm.cur = StateIdle
		case OutcomeError:
			sm.cur = StateFailed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("apex fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateProbing:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateSwitchWait
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("apex fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateActive:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
		case OutcomeQuorumFailed, OutcomeTimeout:
			sm.cur = StateDegraded
			sm.lastErr = reason
		case OutcomeError:
			sm.cur = StateSwitchWait
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("apex fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateDegraded:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateSwitchWait
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("apex fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateSwitchWait:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
			sm.lastErr = ""
		case OutcomeDwellElapsed:
			sm.cur = StateProbing
		case OutcomeLadderExhaust, OutcomeTimeout:
			sm.cur = StateCooldown
			sm.lastErr = reason
		case OutcomeError:
			sm.cur = StateIdle
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("apex fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateCooldown:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateProbing
			sm.lastErr = ""
		case OutcomeTimeout:
			sm.cur = StateFailed
			sm.lastErr = reason
		case OutcomeError:
			sm.cur = StateIdle
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("apex fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateFailed:
		switch out {
		case OutcomeReset, OutcomeSuccess:
			sm.cur = StateIdle
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateFailed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("apex fsm: unsupported outcome %s in %s", out, sm.cur)
		}
	}

	return sm.cur, nil
}
