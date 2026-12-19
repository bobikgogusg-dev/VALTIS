//go:build !windows

package winplatform

// ListRunningProcesses returns an empty list on non-Windows hosts.
func ListRunningProcesses() []ProcessInfo {
	return []ProcessInfo{}
}
