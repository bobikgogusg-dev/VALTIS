package anchor

import (
	"fmt"
	"sync"
)

// State represents the complete VALTIS-ANCHOR finite state machine.
type State string

const (
	StateIdle      State = "IDLE"
	StateHandshake State = "HANDSHAKE"
	StateActive    State = "ACTIVE"
	StateMigrating State = "MIGRATING"
	StateResuming  State = "RESUMING"
	StateFailed    State = "FAILED"
)

// Outcome classifies every transition trigger.
type Outcome string

const (
	OutcomeSuccess Outcome = "SUCCESS"
	OutcomeTimeout Outcome = "TIMEOUT"
	OutcomeError   Outcome = "ERROR"
	OutcomeMigrate Outcome = "MIGRATE"
	OutcomeReset   Outcome = "RESET"
)

// StateMachine enforces complete success/timeout/error coverage for every ANCHOR state.
type StateMachine struct {
	mu            sync.RWMutex
	cur           State
	lastErr       string
	resumeRetries int
}

// NewStateMachine initializes ANCHOR in IDLE.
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

// Step advances the ANCHOR FSM deterministically.
func (sm *StateMachine) Step(out Outcome, reason string) (State, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	switch sm.cur {
	case StateIdle:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateHandshake
			sm.lastErr = ""
			sm.resumeRetries = 0
		case OutcomeTimeout:
			sm.cur = StateIdle
		case OutcomeError:
			sm.cur = StateFailed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("anchor fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateHandshake:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
			sm.lastErr = ""
			sm.resumeRetries = 0
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateFailed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("anchor fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateActive:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
		case OutcomeMigrate:
			sm.cur = StateMigrating
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateResuming
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("anchor fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateMigrating:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
			sm.lastErr = ""
		case OutcomeTimeout:
			sm.cur = StateResuming
			sm.lastErr = reason
		case OutcomeError:
			sm.cur = StateFailed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("anchor fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateResuming:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateActive
			sm.lastErr = ""
			sm.resumeRetries = 0
		case OutcomeTimeout:
			sm.cur = StateFailed
			sm.lastErr = reason
		case OutcomeError:
			if sm.resumeRetries == 0 {
				sm.resumeRetries++
				sm.cur = StateHandshake
				sm.lastErr = reason
			} else {
				sm.cur = StateFailed
				sm.lastErr = reason
			}
		default:
			return sm.cur, fmt.Errorf("anchor fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateFailed:
		switch out {
		case OutcomeReset, OutcomeSuccess:
			sm.cur = StateIdle
			sm.lastErr = ""
			sm.resumeRetries = 0
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateFailed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("anchor fsm: unsupported outcome %s in %s", out, sm.cur)
		}
	}

	return sm.cur, nil
}
