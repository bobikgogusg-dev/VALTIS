package winplatform

import (
	"path/filepath"
	"runtime"
	"testing"
)

func TestSplitTunnelModesPersistenceWFPFiltersAndProviderLock(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "split_tunnel.json")
	mgr := NewSplitTunnelManager(path)

	// 1. Default off -> all processes use tunnel
	if !mgr.ShouldUseTunnel("chrome.exe") || !mgr.ShouldUseTunnel("steam.exe") {
		t.Fatalf("mode=off must tunnel all processes")
	}
	if filters := mgr.BuildWFPAppFilters(); len(filters) != 0 {
		t.Fatalf("mode=off should emit 0 WFP app filters")
	}

	// 2. Mode "on": ONLY Chrome in tunnel, Steam direct
	if _, err := mgr.Update(SplitTunnelConfig{
		Mode:      SplitModeOn,
		Processes: []string{"chrome.exe", "chrome.exe", "  "},
	}); err != nil {
		t.Fatalf("update mode=on: %v", err)
	}
	if !mgr.ShouldUseTunnel(`C:\Program Files\Google\Chrome\Application\chrome.exe`) {
		t.Fatalf("chrome.exe must use tunnel in mode=on")
	}
	if mgr.ShouldUseTunnel("steam.exe") {
		t.Fatalf("steam.exe must go direct in mode=on")
	}
	filters := mgr.BuildWFPAppFilters()
	if len(filters) != 1 || filters[0].ConditionGUID != FWPMConditionALEAppIDGUID || filters[0].Action != "permit_tunnel" {
		t.Fatalf("unexpected WFP ALE_APP_ID filters: %+v", filters)
	}

	// 3. Mode "bypass": Steam direct, Chrome in tunnel
	if _, err := mgr.Update(SplitTunnelConfig{
		Mode:      SplitModeBypass,
		Processes: []string{"steam.exe", "sberbank.exe"},
	}); err != nil {
		t.Fatalf("update mode=bypass: %v", err)
	}
	if mgr.ShouldUseTunnel("steam.exe") {
		t.Fatalf("steam.exe must bypass tunnel in mode=bypass")
	}
	if !mgr.ShouldUseTunnel("chrome.exe") {
		t.Fatalf("chrome.exe must use tunnel in mode=bypass")
	}
	bFilters := mgr.BuildWFPAppFilters()
	if len(bFilters) != 2 || bFilters[0].Action != "permit_direct" {
		t.Fatalf("unexpected bypass filters: %+v", bFilters)
	}

	// 4. Reload from split_tunnel.json
	reloaded := NewSplitTunnelManager(path)
	if reloaded.Config().Mode != SplitModeBypass || len(reloaded.Config().Processes) != 2 {
		t.Fatalf("split_tunnel.json reload mismatch: %+v", reloaded.Config())
	}

	// 5. Invalid mode error
	if _, err := mgr.Update(SplitTunnelConfig{Mode: "invalid"}); err == nil {
		t.Fatalf("expected invalid mode error")
	}

	// 6. Provider lock blocks user changes (Invariant #11/#14)
	mgr.ApplyProviderPolicy(SplitModeBypass, []string{"corp-bank.exe"}, true)
	if _, err := mgr.Update(SplitTunnelConfig{Mode: SplitModeOff}); err == nil {
		t.Fatalf("expected provider lock error")
	}

	// 7. Live Windows process listing
	procs := ListRunningProcesses()
	if runtime.GOOS == "windows" && len(procs) == 0 {
		t.Fatalf("expected non-empty running processes on Windows")
	}
}
