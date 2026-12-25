//go:build !windows

package winplatform

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
)

// ListRunningProcesses returns unique running user processes on Linux (/proc) and macOS/BSD (ps).
func ListRunningProcesses() []ProcessInfo {
	seen := make(map[string]bool)
	out := make([]ProcessInfo, 0, 64)

	if runtime.GOOS == "linux" {
		entries, err := os.ReadDir("/proc")
		if err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				pid, perr := strconv.Atoi(e.Name())
				if perr != nil || pid <= 0 {
					continue
				}
				b, rerr := os.ReadFile(filepath.Join("/proc", e.Name(), "comm"))
				if rerr != nil {
					continue
				}
				name := strings.TrimSpace(string(b))
				if name == "" {
					continue
				}
				key := strings.ToLower(name)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, ProcessInfo{Name: name, PID: uint32(pid)})
			}
		}
	} else {
		if b, err := exec.Command("ps", "-axo", "pid=,comm=").Output(); err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed == "" {
					continue
				}
				idx := strings.IndexAny(trimmed, " \t")
				if idx <= 0 {
					continue
				}
				pid, perr := strconv.Atoi(strings.TrimSpace(trimmed[:idx]))
				if perr != nil || pid <= 0 {
					continue
				}
				cmdRaw := strings.TrimSpace(trimmed[idx+1:])
				if cmdRaw == "" {
					continue
				}
				name := filepath.Base(cmdRaw)
				if name == "" {
					continue
				}
				key := strings.ToLower(name)
				if seen[key] {
					continue
				}
				seen[key] = true
				out = append(out, ProcessInfo{Name: name, PID: uint32(pid)})
			}
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}
