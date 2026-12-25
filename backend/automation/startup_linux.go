//go:build linux

package automation

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type linuxAutostartRegistrar struct{}

func defaultStartupRegistrar() StartupRegistrar {
	return &linuxAutostartRegistrar{}
}

func sanitizeAutostartID(appName string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(strings.TrimSpace(appName)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else if r == ' ' {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-_")
	if res == "" {
		return "valtis"
	}
	return res
}

func linuxDesktopEntryPath(appName string) (string, error) {
	cfgDir, err := os.UserConfigDir()
	if err != nil || cfgDir == "" {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", herr
		}
		cfgDir = filepath.Join(home, ".config")
	}
	autostartDir := filepath.Clean(filepath.Join(cfgDir, "autostart"))
	safe := sanitizeAutostartID(appName)
	target := filepath.Clean(filepath.Join(autostartDir, safe+".desktop"))
	if filepath.Dir(target) != autostartDir {
		return "", errors.New("autostart path escaped target directory")
	}
	return target, nil
}

func splitQuotedCommand(cmd string) []string {
	var args []string
	var cur strings.Builder
	inQuote := rune(0)
	for _, r := range strings.TrimSpace(cmd) {
		switch {
		case inQuote != 0:
			if r == inQuote {
				inQuote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			inQuote = r
		case r == ' ' || r == '\t':
			if cur.Len() > 0 {
				args = append(args, cur.String())
				cur.Reset()
			}
		case r == '\r' || r == '\n':
			continue
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		args = append(args, cur.String())
	}
	return args
}

func escapeDesktopExecArg(arg string) string {
	esc := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "$", `\$`, "`", "\\`", "%", "%%").Replace(arg)
	if strings.ContainsAny(esc, " \t") {
		return `"` + esc + `"`
	}
	return esc
}

func (r *linuxAutostartRegistrar) Enable(appName, command string) error {
	p, err := linuxDesktopEntryPath(appName)
	if err != nil {
		return err
	}
	parts := splitQuotedCommand(command)
	if len(parts) == 0 {
		return errors.New("empty autostart command")
	}
	execParts := make([]string, len(parts))
	for i, part := range parts {
		execParts[i] = escapeDesktopExecArg(part)
	}
	safeName := strings.NewReplacer("\r", "", "\n", "").Replace(strings.TrimSpace(appName))
	if safeName == "" {
		safeName = "VALTIS"
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	content := fmt.Sprintf("[Desktop Entry]\nType=Application\nVersion=1.0\nName=%s\nExec=%s\nIcon=valtis\nTerminal=false\nX-GNOME-Autostart-enabled=true\n",
		safeName, strings.Join(execParts, " "))
	return os.WriteFile(p, []byte(content), 0o600)
}

func (r *linuxAutostartRegistrar) Disable(appName string) error {
	p, err := linuxDesktopEntryPath(appName)
	if err != nil {
		return nil
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (r *linuxAutostartRegistrar) IsEnabled(appName string) bool {
	p, err := linuxDesktopEntryPath(appName)
	if err != nil {
		return false
	}
	_, statErr := os.Stat(p)
	return statErr == nil
}
