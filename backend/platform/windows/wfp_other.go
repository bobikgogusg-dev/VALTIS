//go:build !windows

package winplatform

import (
	"errors"
	"os"
)

// IsElevated reports true when running with root privileges (UID 0) on Unix/macOS/Linux.
func IsElevated() bool {
	return os.Geteuid() == 0
}

// WFPFirewallBackend is a Windows-only WFP stub on non-Windows platforms.
type WFPFirewallBackend struct{}

func NewWFPFirewallBackend() *WFPFirewallBackend { return &WFPFirewallBackend{} }

func (w *WFPFirewallBackend) InstallKillSwitch(_, _ string) error {
	return errors.New("wfp: Windows Filtering Platform is only available on Windows")
}

func (w *WFPFirewallBackend) RemoveKillSwitch() error { return nil }
