//go:build windows

package automation

import (
	"errors"
	"testing"
)

func TestWindowsRegistryStartupFallbackAndPrimary(t *testing.T) {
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
	hk := hkcuRunStore{}
	_ = hk.HasString("ValtisNext_DoesNotExist_999")
	_ = hk.Delete("ValtisNext_DoesNotExist_999")
	_ = hk.SetString("", "")
	mgrFail := NewManager(DefaultConfig(), "", &windowsRegistryStartup{store: failingRegStore{}, startupDir: ""})
	if _, err := mgrFail.Update(Config{AutoConnect: AutoConnectOnOSStart}); err == nil {
		t.Fatalf("expected error when both HKCU and startupDir unavailable")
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
