//go:build !windows

package winplatform

import "sync"

// PowerEvent represents an OS sleep or wake notification.
type PowerEvent string

const (
	PowerSuspend PowerEvent = "SUSPEND"
	PowerResume  PowerEvent = "RESUME"
)

// PowerWatcher is a no-op stub on non-Windows hosts.
type PowerWatcher struct {
	mu      sync.Mutex
	onEvent func(PowerEvent)
}

func NewPowerWatcher(onEvent func(PowerEvent)) *PowerWatcher {
	return &PowerWatcher{onEvent: onEvent}
}

func (p *PowerWatcher) DispatchPowerEvent(wParam uintptr) {
	p.mu.Lock()
	cb := p.onEvent
	p.mu.Unlock()
	if cb == nil {
		return
	}
	if wParam == 0x0004 {
		cb(PowerSuspend)
	} else if wParam == 0x0012 || wParam == 0x0007 {
		cb(PowerResume)
	}
}

func (p *PowerWatcher) Start() error { return nil }
func (p *PowerWatcher) Stop()        {}
