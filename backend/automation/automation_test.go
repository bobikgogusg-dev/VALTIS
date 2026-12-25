package automation

import (
	"testing"
	"time"
)

type mockRegistrar struct {
	entries map[string]string
}

func (m *mockRegistrar) Enable(name, cmd string) error {
	m.entries[name] = cmd
	return nil
}

func (m *mockRegistrar) Disable(name string) error {
	delete(m.entries, name)
	return nil
}

func (m *mockRegistrar) IsEnabled(name string) bool {
	_, ok := m.entries[name]
	return ok
}

func TestAutomationAutoConnectJitterRefreshAndProviderLock(t *testing.T) {
	reg := &mockRegistrar{entries: map[string]string{}}
	mgr := NewManager(DefaultConfig(), `"C:\ValtisNext.exe" --auto-connect`, reg)

	// 1. Enable on_os_start -> writes startup entry
	if _, err := mgr.Update(Config{
		AutoConnect:      AutoConnectOnOSStart,
		SubAutoUpdate:    true,
		SubIntervalHours: 12,
		Seed:             42,
	}); err != nil {
		t.Fatalf("enable on_os_start: %v", err)
	}
	if !mgr.IsOSStartupEnabled() {
		t.Fatalf("expected OS startup enabled")
	}

	// 2. Switch to on (app launch only) -> removes OS Run entry
	if _, err := mgr.Update(Config{
		AutoConnect:      AutoConnectOnLaunch,
		SubAutoUpdate:    true,
		SubIntervalHours: 12,
		Seed:             42,
	}); err != nil {
		t.Fatalf("update on launch: %v", err)
	}
	if mgr.IsOSStartupEnabled() {
		t.Fatalf("expected OS startup disabled when mode=on")
	}

	// 3. Subscription auto-update delay: jittered within 12h +/- 2h (never fixed!) & deterministic with seed=42
	mgr2 := NewManager(DefaultConfig(), "", reg)
	seen := map[time.Duration]bool{}
	for i := 0; i < 6; i++ {
		d1 := mgr.NextSubRefreshDelay(false)
		d2 := mgr2.NextSubRefreshDelay(false)
		if d1 != d2 {
			t.Fatalf("expected deterministic jitter with seed=42: %v != %v", d1, d2)
		}
		if d1 < 10*time.Hour || d1 > 14*time.Hour {
			t.Fatalf("delay %v out of [10h..14h] bounds", d1)
		}
		seen[d1] = true
	}
	if len(seen) < 4 {
		t.Fatalf("delays look fixed-interval: %v", seen)
	}

	// 4. Error retry backoff = 15m
	if retry := mgr.NextSubRefreshDelay(true); retry != 15*time.Minute {
		t.Fatalf("expected 15m retry backoff, got %v", retry)
	}

	// 5. Clamping bounds & Provider lock
	mgr.ApplyProviderPolicy(Config{AutoConnect: AutoConnectOnLaunch, SubIntervalHours: 99, Seed: 0}, true)
	if mgr.Config().SubIntervalHours != MaxSubIntervalHours {
		t.Fatalf("expected clamped 24h, got %d", mgr.Config().SubIntervalHours)
	}
	if _, err := mgr.Update(Config{AutoConnect: AutoConnectOff}); err == nil {
		t.Fatalf("expected provider lock error")
	}

	// 6. Exercise low-bound clamping & 1h interval jitter clamping
	mgrLow := NewManager(Config{AutoConnect: "bad", SubIntervalHours: 0, Seed: 0}, "", nil)
	if mgrLow.Config().SubIntervalHours != MinSubIntervalHours || mgrLow.Config().AutoConnect != AutoConnectOff {
		t.Fatalf("expected normalized defaults, got %+v", mgrLow.Config())
	}
	mgr1h := NewManager(Config{SubIntervalHours: 1, Seed: 7}, "", reg)
	if d := mgr1h.NextSubRefreshDelay(false); d < 30*time.Minute || d > 90*time.Minute {
		t.Fatalf("unexpected 1h jitter delay: %v", d)
	}
}
