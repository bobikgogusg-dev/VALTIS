//go:build !production

package winplatform

import "sync"

type devDryRunBackend struct {
	mu      sync.Mutex
	active  bool
	allowed string
	iface   string
}

func (d *devDryRunBackend) InstallKillSwitch(allowedServerIP string, tunInterface string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = true
	d.allowed = allowedServerIP
	d.iface = tunInterface
	return nil
}

func (d *devDryRunBackend) RemoveKillSwitch() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active = false
	d.allowed = ""
	d.iface = ""
	return nil
}

// NewFirewallBackend returns the elevation-free Named Pipe IPC client by default,
// or an explicit dev-only stub when dryRun is true.
func NewFirewallBackend(dryRun bool) FirewallBackend {
	if dryRun {
		return &devDryRunBackend{}
	}
	return NewServiceFirewallBackend(DefaultPipePath)
}
