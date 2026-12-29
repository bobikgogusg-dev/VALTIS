package core

import (
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"valtis-next/backend/state"
)

type v151RemoteTUN struct {
	available   atomic.Bool
	tunActive   atomic.Bool
	stopCalls   atomic.Int32
	metricsErr  atomic.Value // string
	statusErr   atomic.Value // string
}

func (f *v151RemoteTUN) IsAvailable() bool { return f.available.Load() }
func (f *v151RemoteTUN) StartTUN(_ []byte) (string, error) {
	f.tunActive.Store(true)
	return "valtis-tun0", nil
}
func (f *v151RemoteTUN) StopTUN() error {
	f.stopCalls.Add(1)
	f.tunActive.Store(false)
	return nil
}
func (f *v151RemoteTUN) TUNStatus() (bool, string, error) {
	if s, _ := f.statusErr.Load().(string); s != "" {
		return false, "", errors.New(s)
	}
	if !f.tunActive.Load() {
		return false, "", nil
	}
	return true, "valtis-tun0", nil
}
func (f *v151RemoteTUN) TUNMetrics() (TrafficSnapshot, error) {
	if s, _ := f.metricsErr.Load().(string); s != "" {
		return TrafficSnapshot{}, errors.New(s)
	}
	if !f.tunActive.Load() {
		return TrafficSnapshot{}, errors.New("tun session inactive")
	}
	return TrafficSnapshot{TotalDownBytes: 1024, TotalUpBytes: 512}, nil
}
func (f *v151RemoteTUN) CloseTUNConnection(_ string) error { return nil }

func TestV151_StopDoesNotDeadlockOnRemoteTUNLoss(t *testing.T) {
	eng := NewSingBoxEngine(state.NewStateService())
	runner := &v151RemoteTUN{}
	runner.available.Store(true)
	runner.tunActive.Store(true)
	eng.SetRemoteTUNRunner(runner)

	svc := NewCoreService(eng)
	var crashHandled atomic.Int32
	eng.SetCrashHandler(func(_ string) {
		svc.CleanupTunnelAfterCrash()
		crashHandled.Add(1)
	})

	// Put engine into CONNECTED remote TUN session
	eng.mu.Lock()
	eng.remoteActive = true
	eng.metrics.State = state.StateConnected
	_, _ = eng.stateSvc.Transition(state.EventConnectRequested, "")
	_, _ = eng.stateSvc.Transition(state.EventConnectSucceeded, "")
	eng.mu.Unlock()

	// Remote TUN dies right before user clicks Disconnect -> previously deadlocked on connectMu!
	runner.tunActive.Store(false)

	done := make(chan error, 1)
	go func() {
		done <- svc.Stop()
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("unexpected Stop error: %v", err)
		}
		if st := eng.Status().State; st != state.StateIdle {
			t.Fatalf("expected IDLE after Stop, got %s", st)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("DEADLOCK: CoreService.Stop() blocked on connectMu during remote TUN loss")
	}
}

func TestV151_TelemetryTimeoutsNeverKillHealthyTUN(t *testing.T) {
	eng := NewSingBoxEngine(state.NewStateService())
	runner := &v151RemoteTUN{}
	runner.available.Store(true)
	runner.tunActive.Store(true)
	runner.metricsErr.Store("i/o timeout")
	runner.statusErr.Store("i/o timeout")
	eng.SetRemoteTUNRunner(runner)

	eng.mu.Lock()
	eng.remoteActive = true
	eng.metrics.State = state.StateConnected
	_, _ = eng.stateSvc.Transition(state.EventConnectRequested, "")
	_, _ = eng.stateSvc.Transition(state.EventConnectSucceeded, "")
	eng.mu.Unlock()

	for i := 0; i < 4; i++ {
		_ = eng.TrafficSnapshot()
	}

	if got := runner.stopCalls.Load(); got != 0 {
		t.Fatalf("telemetry timeout MUST NEVER call StopTUN(), got %d calls", got)
	}
	if st := eng.Status().State; st != state.StateConnected {
		t.Fatalf("expected healthy TUN to stay CONNECTED on transient IPC timeout, got %s", st)
	}
}

func TestV151_TrafficDirtyPersistsAcrossZeroDeltaForceFlush(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "valtis_next_data.json")
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc.AttachStorage(path); err != nil {
		t.Fatalf("AttachStorage: %v", err)
	}

	// Pretend we just persisted 2s ago so regular accumulateTrafficDelta buffers in memory without writing
	svc.mu.Lock()
	svc.lastTrafficPersist = time.Now()
	svc.mu.Unlock()

	svc.accumulateTrafficDelta(1000, 4096, 100, 500, false)
	// Final disconnect flush with identical session bytes (delta=0) MUST persist buffered dirty bytes!
	svc.accumulateTrafficDelta(1000, 4096, 0, 0, true)

	svc2 := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	if err := svc2.AttachStorage(path); err != nil {
		t.Fatalf("reload AttachStorage: %v", err)
	}
	tc := svc2.GetTrafficCounters()
	if tc.TotalDownloadBytes != 4096 || tc.TotalUploadBytes != 1000 {
		t.Fatalf("expected buffered traffic (down=4096, up=1000) persisted after zero-delta forceFlush, got down=%d up=%d",
			tc.TotalDownloadBytes, tc.TotalUploadBytes)
	}
}

func TestV151_SubBackgroundMinWaitZeroNotOverwritten(t *testing.T) {
	svc := NewCoreService(NewSingBoxEngine(state.NewStateService()))
	svc.ensureAutomation()

	now := time.Now().Unix()
	svc.mu.Lock()
	svc.subscriptions = []Subscription{
		{ID: "sub-overdue", Name: "Overdue", URL: "https://a.invalid/sub", UpdatedAt: now - 48*3600},
		{ID: "sub-fresh", Name: "Fresh", URL: "https://b.invalid/sub", UpdatedAt: now - 60},
	}
	svc.mu.Unlock()

	delay, enabled := svc.nextEffectiveSubRefreshDelay(false)
	if !enabled {
		t.Fatal("expected background refresh enabled")
	}
	if delay > 10*time.Minute {
		t.Fatalf("overdue sub (rem=0) was overwritten by fresh sub's 12h delay: got %v", delay)
	}
}
