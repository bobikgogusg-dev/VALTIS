//go:build darwin

package automation

import (
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type darwinLaunchAgentRegistrar struct{}

func defaultStartupRegistrar() StartupRegistrar {
	return &darwinLaunchAgentRegistrar{}
}

func sanitizeDarwinAgentID(appName string) string {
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

func darwinPlistPath(appName string) (string, string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}
	agentsDir := filepath.Clean(filepath.Join(home, "Library", "LaunchAgents"))
	label := "org.valtis." + sanitizeDarwinAgentID(appName)
	target := filepath.Clean(filepath.Join(agentsDir, label+".plist"))
	if filepath.Dir(target) != agentsDir {
		return "", "", errors.New("launchagent path escaped target directory")
	}
	return target, label, nil
}

func splitDarwinCommandArgs(cmd string) []string {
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

func xmlEscape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

func (r *darwinLaunchAgentRegistrar) Enable(appName, command string) error {
	p, label, err := darwinPlistPath(appName)
	if err != nil {
		return err
	}
	parts := splitDarwinCommandArgs(command)
	if len(parts) == 0 {
		return errors.New("empty launch command")
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	var argsXML strings.Builder
	for _, arg := range parts {
		argsXML.WriteString("    <string>")
		argsXML.WriteString(xmlEscape(arg))
		argsXML.WriteString("</string>\n")
	}
	plist := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
%s  </array>
  <key>RunAtLoad</key>
  <true/>
</dict>
</plist>
`, xmlEscape(label), argsXML.String())
	return os.WriteFile(p, []byte(plist), 0o600)
}

func (r *darwinLaunchAgentRegistrar) Disable(appName string) error {
	p, _, err := darwinPlistPath(appName)
	if err != nil {
		return nil
	}
	if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func (r *darwinLaunchAgentRegistrar) IsEnabled(appName string) bool {
	p, _, err := darwinPlistPath(appName)
	if err != nil {
		return false
	}
	_, statErr := os.Stat(p)
	return statErr == nil
}
