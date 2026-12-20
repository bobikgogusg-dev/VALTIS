package state

import (
	"fmt"
	"sync"
	"time"
)

// ConnectionState defines the complete finite state machine of VALTIS_NEXT.
// Every state has explicit transitions for success, timeout, and error.
type ConnectionState string

const (
	StateIdle         ConnectionState = "IDLE"
	StateConnecting   ConnectionState = "CONNECTING"
	StateConnected    ConnectionState = "CONNECTED"
	StateDegraded     ConnectionState = "DEGRADED"
	StateReconnecting ConnectionState = "RECONNECTING"
)

// Event represents a deterministic trigger applied to the connection state machine.
type Event string

const (
	EventConnectRequested Event = "CONNECT_REQUESTED"
	EventConnectSucceeded Event = "CONNECT_SUCCEEDED"
	EventConnectTimeout   Event = "CONNECT_TIMEOUT"
	EventConnectError     Event = "CONNECT_ERROR"
	EventLinkDegraded     Event = "LINK_DEGRADED"
	EventLinkRecovered    Event = "LINK_RECOVERED"
	EventReconnectStarted Event = "RECONNECT_STARTED"
	EventDisconnect       Event = "DISCONNECT"
)

// Status is the backend snapshot exposed to React via Wails v3 bindings.
type Status struct {
	State         ConnectionState `json:"state"`
	Protocol      string          `json:"protocol"`
	ActiveProfile string          `json:"activeProfile"`
	Mode          string          `json:"mode"`
	Version       string          `json:"version"`
	LastError     string          `json:"lastError"`
	UpdatedAtUnix int64           `json:"updatedAtUnix"`
}

// StateService is bound directly into Wails v3 and serves as the single source of truth.
type StateService struct {
	mu     sync.RWMutex
	status Status
}

// NewStateService initializes the backend state machine in IDLE state.
func NewStateService() *StateService {
	return &StateService{
		status: Status{
			State:         StateIdle,
			Protocol:      "valtis-aegis",
			ActiveProfile: "",
			Mode:          "tun",
			Version:       "0.1.0-next",
			LastError:     "",
			UpdatedAtUnix: time.Now().UTC().Unix(),
		},
	}
}

// GetStatus returns the current authoritative backend status for Wails v3 TS bindings.
func (s *StateService) GetStatus() (Status, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.status, nil
}

// Transition validates and applies a state transition with full success/timeout/error coverage.
func (s *StateService) Transition(ev Event, errMsg string) (Status, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	cur := s.status.State
	next := cur

	switch cur {
	case StateIdle:
		switch ev {
		case EventConnectRequested:
			next = StateConnecting
			s.status.LastError = ""
		case EventDisconnect:
			next = StateIdle
		default:
			return s.status, fmt.Errorf("invalid transition %s from %s", ev, cur)
		}

	case StateConnecting:
		switch ev {
		case EventConnectSucceeded:
			next = StateConnected
			s.status.LastError = ""
		case EventConnectTimeout, EventConnectError:
			next = StateIdle
			s.status.LastError = errMsg
		case EventDisconnect:
			next = StateIdle
			s.status.LastError = ""
		default:
			return s.status, fmt.Errorf("invalid transition %s from %s", ev, cur)
		}

	case StateConnected:
		switch ev {
		case EventLinkDegraded:
			next = StateDegraded
			s.status.LastError = errMsg
		case EventConnectError, EventConnectTimeout:
			next = StateReconnecting
			s.status.LastError = errMsg
		case EventDisconnect:
			next = StateIdle
			s.status.LastError = ""
		default:
			return s.status, fmt.Errorf("invalid transition %s from %s", ev, cur)
		}

	case StateDegraded:
		switch ev {
		case EventLinkRecovered:
			next = StateConnected
			s.status.LastError = ""
		case EventReconnectStarted, EventConnectTimeout, EventConnectError:
			next = StateReconnecting
			s.status.LastError = errMsg
		case EventDisconnect:
			next = StateIdle
			s.status.LastError = ""
		default:
			return s.status, fmt.Errorf("invalid transition %s from %s", ev, cur)
		}

	case StateReconnecting:
		switch ev {
		case EventConnectSucceeded:
			next = StateConnected
			s.status.LastError = ""
		case EventConnectTimeout, EventConnectError:
			next = StateIdle
			s.status.LastError = errMsg
		case EventDisconnect:
			next = StateIdle
			s.status.LastError = ""
		default:
			return s.status, fmt.Errorf("invalid transition %s from %s", ev, cur)
		}
	}

	s.status.State = next
	s.status.UpdatedAtUnix = time.Now().UTC().Unix()
	return s.status, nil
}
