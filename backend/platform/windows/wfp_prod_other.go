//go:build !windows && production

package winplatform

// NewFirewallBackend returns the platform firewall backend on non-Windows OSes
// (never returns a Windows Named Pipe client on Linux/macOS).
func NewFirewallBackend(_ bool) FirewallBackend {
	return NewWFPFirewallBackend()
}
