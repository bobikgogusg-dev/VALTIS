//go:build windows && production

package winplatform

// NewFirewallBackend returns the elevation-free Named Pipe IPC client talking to the LocalSystem
// ValtisNext Windows Service, with direct WFP fallback when running elevated without the service.
func NewFirewallBackend(_ bool) FirewallBackend {
	svc := NewServiceFirewallBackend(DefaultPipePath)
	if !svc.QueryStatus().Running && IsElevated() {
		return NewWFPFirewallBackend()
	}
	return svc
}
