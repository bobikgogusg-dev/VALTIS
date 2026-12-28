package winplatform

import (
	"errors"
	"fmt"
	"sync"
)

// ErrElevationRequired is returned when real WFP filter installation is attempted without Administrator/SYSTEM privileges.
var ErrElevationRequired = errors.New("wfp kill switch requires Administrator or Windows Service (SYSTEM) privileges")

// FirewallBackend abstracts OS-level WFP filter installation.
type FirewallBackend interface {
	InstallKillSwitch(allowedServerIP string, tunInterface string) error
	RemoveKillSwitch() error
}

// KillSwitchManager coordinates WFP kill-switch rules across normal connect/disconnect and OS sleep/wake.
type KillSwitchManager struct {
	mu            sync.Mutex
	backend       FirewallBackend
	active        bool
	suspended     bool
	falseTriggers int
	lastServerIP  string
	lastTunIface  string
	events        []string
}

// NewKillSwitchManager creates a WFP kill-switch controller backed by the provided FirewallBackend.
// If backend is nil, defaults to the real OS WFP backend (never a silent no-op).
func NewKillSwitchManager(backend FirewallBackend) *KillSwitchManager {
	if backend == nil {
		backend = NewWFPFirewallBackend()
	}
	return &KillSwitchManager{
		backend: backend,
		events:  make([]string, 0, 32),
	}
}

// Enable activates non-tunnel outbound blocking while permitting the VPN server endpoint and TUN interface.
func (k *KillSwitchManager) Enable(serverIP, tunInterface string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if serverIP == "" {
		return fmt.Errorf("wfp: server ip required for kill switch")
	}
	if tunInterface == "" {
		tunInterface = "valtis-tun0"
	}
	if err := k.backend.InstallKillSwitch(serverIP, tunInterface); err != nil {
		k.events = append(k.events, "wfp_enable_failed:"+err.Error())
		return err
	}
	k.active = true
	k.suspended = false
	k.lastServerIP = serverIP
	k.lastTunIface = tunInterface
	k.events = append(k.events, "wfp_enabled:"+serverIP)
	return nil
}

// Disable removes WFP kill-switch filters cleanly.
// Always forwards to the backend even when local active==false so orphaned WFP filters left by a
// prior GUI crash or IPC timeout are reliably cleared (idempotent crash recovery).
func (k *KillSwitchManager) Disable() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if err := k.backend.RemoveKillSwitch(); err != nil {
		return err
	}
	k.active = false
	k.suspended = false
	k.events = append(k.events, "wfp_disabled")
	return nil
}

// SuspendForSleep enters sleep grace mode on WM_POWERBROADCAST(PBT_APMSUSPEND) to avoid false kill-switch trips.
func (k *KillSwitchManager) SuspendForSleep() {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.active {
		return
	}
	k.suspended = true
	k.events = append(k.events, "wfp_sleep_grace")
}

// ResumeFromWake restores kill-switch enforcement after WM_POWERBROADCAST(PBT_APMRESUMEAUTOMATIC) without false triggers.
// Preserves suspended=true if InstallKillSwitch fails (e.g. TUN still coming up on first wake event)
// so a subsequent PBT_APMRESUMESUSPEND event can retry cleanly.
func (k *KillSwitchManager) ResumeFromWake() error {
	k.mu.Lock()
	defer k.mu.Unlock()
	if !k.suspended {
		return nil
	}
	if k.lastServerIP != "" {
		if err := k.backend.InstallKillSwitch(k.lastServerIP, k.lastTunIface); err != nil {
			k.falseTriggers++
			return err
		}
		k.active = true
		k.suspended = false
		k.events = append(k.events, "wfp_resumed:"+k.lastServerIP)
		return nil
	}
	k.suspended = false
	return nil
}

func (k *KillSwitchManager) IsActive() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.active
}

func (k *KillSwitchManager) IsSuspended() bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.suspended
}

func (k *KillSwitchManager) FalseTriggerCount() int {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.falseTriggers
}

func (k *KillSwitchManager) Events() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	cp := make([]string, len(k.events))
	copy(cp, k.events)
	return cp
}
