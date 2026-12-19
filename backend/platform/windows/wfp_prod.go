//go:build production

package winplatform

// NewFirewallBackend always returns the elevation-free Named Pipe IPC client talking to the
// LocalSystem ValtisNext Windows Service. The desktop GUI never calls WFP directly and never
// requires Administrator elevation. Dev dry-run backends are excluded from production builds.
func NewFirewallBackend(_ bool) FirewallBackend {
	return NewServiceFirewallBackend(DefaultPipePath)
}
