package genup

import (
	"fmt"
	"sync"
)

// State represents the complete lifecycle state of a GenUp connection.
type State string

const (
	StateIdle        State = "IDLE"
	StateHandshaking State = "HANDSHAKING"
	StateActive      State = "ACTIVE"
	StateMutating    State = "MUTATING"
	StateFallback    State = "FALLBACK"
	StateClosed      State = "CLOSED"
)

// Outcome represents every deterministic transition event in the GenUp state machine.
type Outcome string

const (
	OutcomeStart       Outcome = "START"
	OutcomeSuccess     Outcome = "SUCCESS"
	OutcomeTimeout     Outcome = "TIMEOUT"
	OutcomeError       Outcome = "ERROR"
	OutcomeDPIDetected Outcome = "DPI_DETECTED"
	OutcomeMutated     Outcome = "MUTATED"
	OutcomeFallback    Outcome = "FALLBACK"
	OutcomeClose       Outcome = "CLOSE"
	OutcomeReset       Outcome = "RESET"
)

// AllStates lists every state for exhaustive FSM completeness checks (Invariant #3).
func AllStates() []State {
	return []State{StateIdle, StateHandshaking, StateActive, StateMutating, StateFallback, StateClosed}
}

// AllOutcomes lists every outcome for exhaustive FSM completeness checks.
func AllOutcomes() []Outcome {
	return []Outcome{
		OutcomeStart,
		OutcomeSuccess,
		OutcomeTimeout,
		OutcomeError,
		OutcomeDPIDetected,
		OutcomeMutated,
		OutcomeFallback,
		OutcomeClose,
		OutcomeReset,
	}
}

// TransitionRecord captures an auditable FSM step.
type TransitionRecord struct {
	From    State
	Outcome Outcome
	To      State
	Reason  string
}

// StateMachine enforces complete, thread-safe GenUp state transitions (success/timeout/error for every state).
type StateMachine struct {
	mu      sync.Mutex
	current State
	history []TransitionRecord
}

// NewStateMachine initializes the GenUp FSM in StateIdle.
func NewStateMachine() *StateMachine {
	return &StateMachine{current: StateIdle}
}

// Current returns the active FSM state.
func (sm *StateMachine) Current() State {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	return sm.current
}

// History returns a copy of all recorded state transitions.
func (sm *StateMachine) History() []TransitionRecord {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	out := make([]TransitionRecord, len(sm.history))
	copy(out, sm.history)
	return out
}

// Step applies an outcome deterministically. Every (State, Outcome) pair has an explicit handler.
func (sm *StateMachine) Step(outcome Outcome, reason string) (State, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	from := sm.current
	var to State

	switch from {
	case StateIdle:
		switch outcome {
		case OutcomeStart, OutcomeSuccess:
			to = StateHandshaking
		case OutcomeFallback:
			to = StateFallback
		case OutcomeTimeout, OutcomeError, OutcomeDPIDetected, OutcomeClose:
			to = StateClosed
		case OutcomeMutated, OutcomeReset:
			to = StateIdle
		default:
			return from, fmt.Errorf("genup fsm: unknown outcome %q in %s", outcome, from)
		}

	case StateHandshaking:
		switch outcome {
		case OutcomeSuccess:
			to = StateActive
		case OutcomeTimeout, OutcomeDPIDetected:
			to = StateMutating
		case OutcomeError:
			to = StateFallback
		case OutcomeFallback:
			to = StateFallback
		case OutcomeMutated, OutcomeStart:
			to = StateHandshaking
		case OutcomeClose:
			to = StateClosed
		case OutcomeReset:
			to = StateIdle
		default:
			return from, fmt.Errorf("genup fsm: unknown outcome %q in %s", outcome, from)
		}

	case StateActive:
		switch outcome {
		case OutcomeSuccess, OutcomeStart:
			to = StateActive
		case OutcomeTimeout, OutcomeDPIDetected:
			to = StateMutating
		case OutcomeError, OutcomeFallback:
			to = StateFallback
		case OutcomeMutated:
			to = StateActive
		case OutcomeClose:
			to = StateClosed
		case OutcomeReset:
			to = StateIdle
		default:
			return from, fmt.Errorf("genup fsm: unknown outcome %q in %s", outcome, from)
		}

	case StateMutating:
		switch outcome {
		case OutcomeMutated, OutcomeSuccess, OutcomeStart:
			to = StateHandshaking
		case OutcomeTimeout, OutcomeError, OutcomeDPIDetected, OutcomeFallback:
			to = StateFallback
		case OutcomeClose:
			to = StateClosed
		case OutcomeReset:
			to = StateIdle
		default:
			return from, fmt.Errorf("genup fsm: unknown outcome %q in %s", outcome, from)
		}

	case StateFallback:
		switch outcome {
		case OutcomeSuccess:
			to = StateActive
		case OutcomeStart, OutcomeMutated:
			to = StateHandshaking
		case OutcomeTimeout, OutcomeError, OutcomeDPIDetected, OutcomeClose:
			to = StateClosed
		case OutcomeFallback:
			to = StateFallback
		case OutcomeReset:
			to = StateIdle
		default:
			return from, fmt.Errorf("genup fsm: unknown outcome %q in %s", outcome, from)
		}

	case StateClosed:
		switch outcome {
		case OutcomeReset:
			to = StateIdle
		case OutcomeStart:
			to = StateHandshaking
		case OutcomeSuccess, OutcomeTimeout, OutcomeError, OutcomeDPIDetected, OutcomeMutated, OutcomeFallback, OutcomeClose:
			to = StateClosed
		default:
			return from, fmt.Errorf("genup fsm: unknown outcome %q in %s", outcome, from)
		}
	default:
		return from, fmt.Errorf("genup fsm: invalid state %q", from)
	}

	sm.current = to
	sm.history = append(sm.history, TransitionRecord{
		From:    from,
		Outcome: outcome,
		To:      to,
		Reason:  reason,
	})
	return to, nil
}
