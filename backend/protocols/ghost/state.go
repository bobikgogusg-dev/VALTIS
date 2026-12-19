package ghost

import (
	"fmt"
	"sync"
)

// State represents a node in the VALTIS-GHOST finite state machine.
type State string

const (
	StateInit         State = "INIT"
	StateHandshakeUDP State = "HANDSHAKE_UDP"
	StateHandshakeTLS State = "HANDSHAKE_TLS"
	StateEstablished  State = "ESTABLISHED"
	StateRotating     State = "ROTATING"
	StateDegraded     State = "DEGRADED"
	StateClosed       State = "CLOSED"
)

// Outcome classifies every transition trigger (explicit success, timeout, error, plus anomaly/reset).
type Outcome string

const (
	OutcomeSuccess Outcome = "SUCCESS"
	OutcomeTimeout Outcome = "TIMEOUT"
	OutcomeError   Outcome = "ERROR"
	OutcomeAnomaly Outcome = "ANOMALY"
	OutcomeReset   Outcome = "RESET"
)

// StateMachine enforces complete transitions for every VALTIS-GHOST state.
type StateMachine struct {
	mu       sync.RWMutex
	cur      State
	lastErr  string
	epochID  uint32
	udpFirst bool
}

// NewStateMachine creates a GHOST state machine starting in INIT.
func NewStateMachine(udpFirst bool) *StateMachine {
	return &StateMachine{
		cur:      StateInit,
		udpFirst: udpFirst,
	}
}

// Current returns the active state.
func (sm *StateMachine) Current() State {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.cur
}

// Epoch returns the active polymorphic epoch counter.
func (sm *StateMachine) Epoch() uint32 {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.epochID
}

// LastError returns the most recent error reason.
func (sm *StateMachine) LastError() string {
	sm.mu.RLock()
	defer sm.mu.RUnlock()
	return sm.lastErr
}

// Step applies a deterministic state transition. Every state explicitly handles SUCCESS, TIMEOUT, and ERROR.
func (sm *StateMachine) Step(out Outcome, reason string) (State, error) {
	sm.mu.Lock()
	defer sm.mu.Unlock()

	switch sm.cur {
	case StateInit:
		switch out {
		case OutcomeSuccess:
			if sm.udpFirst {
				sm.cur = StateHandshakeUDP
			} else {
				sm.cur = StateHandshakeTLS
			}
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateClosed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("ghost fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateHandshakeUDP:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateEstablished
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateHandshakeTLS
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("ghost fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateHandshakeTLS:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateEstablished
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateClosed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("ghost fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateEstablished:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateEstablished
		case OutcomeAnomaly:
			sm.cur = StateRotating
		case OutcomeTimeout:
			sm.cur = StateDegraded
			sm.lastErr = reason
		case OutcomeError:
			sm.cur = StateClosed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("ghost fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateRotating:
		switch out {
		case OutcomeSuccess:
			sm.epochID++
			sm.cur = StateEstablished
			sm.lastErr = ""
		case OutcomeTimeout:
			sm.cur = StateDegraded
			sm.lastErr = reason
		case OutcomeError:
			sm.cur = StateClosed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("ghost fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateDegraded:
		switch out {
		case OutcomeSuccess:
			sm.cur = StateEstablished
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateClosed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("ghost fsm: unsupported outcome %s in %s", out, sm.cur)
		}

	case StateClosed:
		switch out {
		case OutcomeReset, OutcomeSuccess:
			sm.cur = StateInit
			sm.lastErr = ""
		case OutcomeTimeout, OutcomeError:
			sm.cur = StateClosed
			sm.lastErr = reason
		default:
			return sm.cur, fmt.Errorf("ghost fsm: unsupported outcome %s in %s", out, sm.cur)
		}
	}

	return sm.cur, nil
}
