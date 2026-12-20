package probe

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

const maxDebugLogLines = 300

var (
	debugLogMu    sync.Mutex
	debugLogRing  []string
	debugLogPath  = filepath.Join(os.TempDir(), "valtis-probe.log")
	debugLogToDir = false // Hardened: in-memory ring buffer only by default (never dump VPS IPs to %TEMP%)
)

// DebugLogPath returns the file path where probe diagnostics are appended (%TEMP%/valtis-probe.log).
func DebugLogPath() string {
	debugLogMu.Lock()
	defer debugLogMu.Unlock()
	return debugLogPath
}

// RecentDebugLogs returns the latest structured probe diagnostic lines for UI console inspection.
func RecentDebugLogs() []string {
	debugLogMu.Lock()
	defer debugLogMu.Unlock()
	cp := make([]string, len(debugLogRing))
	copy(cp, debugLogRing)
	return cp
}

// LogDebug writes a structured probe diagnostic line to both the in-memory ring buffer
// and %TEMP%/valtis-probe.log for live UI inspection and debugging.
func LogDebug(format string, args ...any) {
	probeDebugLog(format, args...)
}

func probeDebugLog(format string, args ...any) {
	line := fmt.Sprintf("%s %s", time.Now().Format("15:04:05.000"), fmt.Sprintf(format, args...))
	debugLogMu.Lock()
	debugLogRing = append(debugLogRing, line)
	if len(debugLogRing) > maxDebugLogLines {
		debugLogRing = debugLogRing[len(debugLogRing)-maxDebugLogLines:]
	}
	path := debugLogPath
	writeDisk := debugLogToDir
	debugLogMu.Unlock()

	if writeDisk && path != "" {
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600); err == nil {
			_, _ = f.WriteString(line + "\n")
			_ = f.Close()
		}
	}
}
