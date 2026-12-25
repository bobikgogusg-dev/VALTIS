//go:build windows

package tunnel

import "testing"

func TestWindowsWinInetStoreReadOnlyProbe(t *testing.T) {
	if _, err := (windowsWinInetStore{}).Read(); err != nil {
		t.Logf("read-only WinINET registry check note: %v", err)
	}
}
