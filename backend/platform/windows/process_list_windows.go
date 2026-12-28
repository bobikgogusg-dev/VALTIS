//go:build windows

package winplatform

import (
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ListRunningProcesses enumerates active Windows desktop processes via CreateToolhelp32Snapshot
// (no external shell commands, AV-clean, deduplicated by process name).
func ListRunningProcesses() []ProcessInfo {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)

	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil
	}

	keepAllPIDs := func(low string) bool {
		return low == "xray.exe" || low == "sing-box.exe" || low == "happ.exe" || low == "happd.exe" || low == "v2ray.exe"
	}
	seen := make(map[string]struct{})
	out := make([]ProcessInfo, 0, 64)
	for {
		name := strings.TrimSpace(windows.UTF16ToString(entry.ExeFile[:]))
		low := strings.ToLower(name)
		if name != "" && low != "[system process]" && low != "system" && low != "registry" {
			if keepAllPIDs(low) {
				out = append(out, ProcessInfo{Name: name, PID: entry.ProcessID})
			} else if _, ok := seen[low]; !ok {
				seen[low] = struct{}{}
				out = append(out, ProcessInfo{
					Name: name,
					PID:  entry.ProcessID,
				})
			}
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			break
		}
	}

	slices.SortFunc(out, func(a, b ProcessInfo) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}
