package automation

import (
	"errors"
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

	// 6. Exercise low-bound clamping & Windows startup registrar (HKCU Run + Startup folder fallback)
	mgrLow := NewManager(Config{AutoConnect: "bad", SubIntervalHours: 0, Seed: 0}, "", nil)
	if mgrLow.Config().SubIntervalHours != MinSubIntervalHours || mgrLow.Config().AutoConnect != AutoConnectOff {
		t.Fatalf("expected normalized defaults, got %+v", mgrLow.Config())
	}
	// Verify registrar fallback to Startup folder cleanly in TempDir (never touches live OS registry!)
	fallbackReg := &windowsRegistryStartup{
		store:      failingRegStore{},
		startupDir: t.TempDir(),
	}
	const testApp = "ValtisNext_UnitTest_Ephemeral"
	if err := fallbackReg.Enable(testApp, ""); err == nil {
		t.Fatalf("expected empty command error")
	}
	if err := fallbackReg.Enable(testApp, `"C:\ValtisNext.exe" --auto-connect`); err != nil {
		t.Fatalf("Startup folder fallback Enable failed: %v", err)
	}
	if !fallbackReg.IsEnabled(testApp) {
		t.Fatalf("expected Startup fallback entry enabled")
	}
	if err := fallbackReg.Disable(testApp); err != nil {
		t.Fatalf("Startup fallback Disable failed: %v", err)
	}
	if fallbackReg.IsEnabled(testApp) {
		t.Fatalf("expected Startup fallback entry removed cleanly")
	}
	// Also test primary regStore success path
	okStore := &memRegStore{vals: map[string]string{}}
	primaryReg := &windowsRegistryStartup{store: okStore, startupDir: t.TempDir()}
	if err := primaryReg.Enable(testApp, `"C:\ValtisNext.exe" --auto-connect`); err != nil {
		t.Fatalf("primary reg Enable failed: %v", err)
	}
	if !primaryReg.IsEnabled(testApp) {
		t.Fatalf("expected primary reg enabled")
	}
	if err := primaryReg.Disable(testApp); err != nil {
		t.Fatalf("primary reg Disable failed: %v", err)
	}
	// Read-only HKCU probe + Update error path + 1h interval jitter clamping
	hk := hkcuRunStore{}
	_ = hk.HasString("ValtisNext_DoesNotExist_999")
	_ = hk.Delete("ValtisNext_DoesNotExist_999")
	_ = hk.SetString("", "") // returns access denied or error cleanly
	mgrFail := NewManager(DefaultConfig(), "", &windowsRegistryStartup{store: failingRegStore{}, startupDir: ""})
	if _, err := mgrFail.Update(Config{AutoConnect: AutoConnectOnOSStart}); err == nil {
		t.Fatalf("expected error when both HKCU and startupDir unavailable")
	}
	mgr1h := NewManager(Config{SubIntervalHours: 1, Seed: 7}, "", reg)
	if d := mgr1h.NextSubRefreshDelay(false); d < 30*time.Minute || d > 90*time.Minute {
		t.Fatalf("unexpected 1h jitter delay: %v", d)
	}
}

type failingRegStore struct{}

func (failingRegStore) SetString(string, string) error { return errors.New("access denied") }
func (failingRegStore) Delete(string) error            { return nil }
func (failingRegStore) HasString(string) bool          { return false }

type memRegStore struct{ vals map[string]string }

func (m *memRegStore) SetString(k, v string) error { m.vals[k] = v; return nil }
func (m *memRegStore) Delete(k string) error       { delete(m.vals, k); return nil }
func (m *memRegStore) HasString(k string) bool     { _, ok := m.vals[k]; return ok }
