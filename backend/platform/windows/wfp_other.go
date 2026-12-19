//go:build !windows

package winplatform

import "errors"

// IsElevated reports false on non-Windows platforms.
func IsElevated() bool { return false }

// WFPFirewallBackend is a non-Windows stub returning an explicit unsupported error.
type WFPFirewallBackend struct{}

func NewWFPFirewallBackend() *WFPFirewallBackend { return &WFPFirewallBackend{} }

func (w *WFPFirewallBackend) InstallKillSwitch(_, _ string) error {
	return errors.New("wfp: Windows Filtering Platform is only available on Windows")
}

func (w *WFPFirewallBackend) RemoveKillSwitch() error { return nil }
