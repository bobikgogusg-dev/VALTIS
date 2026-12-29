//go:build windows

package winplatform

import (
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"valtis-next/backend/core"
	"valtis-next/backend/state"
)

func TestV151_WFPRemovePropagatesDeleteAndCloseErrors(t *testing.T) {
	var nextID uint64 = 100
	api := wfpAPI{
		isElevated:  func() bool { return true },
		engineOpen:  func(_ *fwpmSession0) (uintptr, uint32) { return 0xBEEF, 0 },
		engineClose: func(_ uintptr) {},
		engineCloseRC: func(_ uintptr) uint32 {
			return 0x80320001 // simulated FwpmEngineClose0 failure
		},
		subLayerAdd:    func(_ uintptr, _ *fwpmSubLayer0) uint32 { return 0 },
		subLayerDelete: func(_ uintptr, _ *windows.GUID) {},
		filterAdd: func(_ uintptr, _ *fwpmFilter0) (uint64, uint32) {
			nextID++
			return nextID, 0
		},
		filterDelete: func(_ uintptr, _ uint64) {},
		filterDeleteRC: func(_ uintptr, _ uint64) uint32 {
			return 0x80320002 // simulated FwpmFilterDeleteById0 failure
		},
		txnBegin:   func(_ uintptr) uint32 { return 0 },
		txnCommit:  func(_ uintptr) uint32 { return 0 },
		txnAbort:   func(_ uintptr) uint32 { return 0 },
		lookupLUID: func(_ string) (uint64, bool) { return 0x1234, true },
	}
	w := &WFPFirewallBackend{api: api, luidRetries: 1}
	if err := w.InstallKillSwitch("198.51.100.10", "valtis-tun0"); err != nil {
		t.Fatalf("InstallKillSwitch failed: %v", err)
	}
	if err := w.RemoveKillSwitch(); err == nil {
		t.Fatal("expected RemoveKillSwitch to propagate FwpmFilterDeleteById0 / FwpmEngineClose0 errors, got nil")
	}
}

func TestV151_PowerResumeCoalescesAndRespectsUserOff(t *testing.T) {
	eng := core.NewSingBoxEngine(state.NewStateService())
	svc := core.NewCoreService(eng)
	pm := NewPlatformManager(svc, &spyFirewallBackend{})

	// 1. Simulate active session -> Suspend -> duplicate ResumeAutomatic + ResumeSuspend -> must coalesce to 1!
	_ = pm.onCoreStateChange(state.StateConnected, core.RuntimeConfig{
		Profile: core.Profile{ID: "p1", Name: "Test"},
	})
	pm.handlePowerEvent(PowerSuspend)
	pm.handlePowerEvent(PowerResume)
	pm.handlePowerEvent(PowerResume)
	time.Sleep(50 * time.Millisecond)

	pm.mu.Lock()
	rc1 := pm.reconnects
	pm.mu.Unlock()
	if rc1 != 1 {
		t.Fatalf("expected duplicate ResumeAutomatic+ResumeSuspend to coalesce into 1 reconnect, got %d", rc1)
	}

	// 2. Suspend -> explicit user OFF (StateIdle) -> Resume -> MUST NOT reconnect!
	_ = pm.onCoreStateChange(state.StateConnected, core.RuntimeConfig{
		Profile: core.Profile{ID: "p1", Name: "Test"},
	})
	pm.handlePowerEvent(PowerSuspend)
	_ = pm.onCoreStateChange(state.StateIdle, core.RuntimeConfig{})
	pm.handlePowerEvent(PowerResume)
	time.Sleep(50 * time.Millisecond)

	pm.mu.Lock()
	rc2 := pm.reconnects
	pm.mu.Unlock()
	if rc2 != 1 {
		t.Fatalf("expected user OFF during sleep to cancel wake reconnect, got reconnects=%d", rc2)
	}
}
