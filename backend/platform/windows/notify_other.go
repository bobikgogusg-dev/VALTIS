//go:build !windows

package winplatform

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"
)

func escapeAppleScript(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	s = strings.ReplaceAll(s, "\r", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

// ShowNativeNotification delivers native desktop notifications on macOS (osascript) and Linux (notify-send).
func ShowNativeNotification(title, body string) error {
	if runtime.GOOS == "darwin" {
		script := fmt.Sprintf(`display notification "%s" with title "%s"`, escapeAppleScript(body), escapeAppleScript(title))
		return exec.Command("osascript", "-e", script).Start()
	}
	if _, err := exec.LookPath("notify-send"); err == nil {
		return exec.Command("notify-send", "-a", "VALTIS", title, body).Start()
	}
	return nil
}
