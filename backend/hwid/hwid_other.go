//go:build !windows

package hwid

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
)

func readDarwinPlatformUUID() string {
	out, err := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice").Output()
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.Contains(line, "IOPlatformUUID") {
			parts := strings.Split(line, "\"")
			if len(parts) >= 4 {
				return strings.TrimSpace(parts[3])
			}
		}
	}
	return ""
}

func detectDeviceInfo() DeviceInfo {
	var seed string
	if runtime.GOOS == "darwin" {
		seed = readDarwinPlatformUUID()
	}
	if seed == "" {
		for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id", "/etc/hostid"} {
			if b, err := os.ReadFile(p); err == nil {
				if s := strings.TrimSpace(string(b)); s != "" {
					seed = s
					break
				}
			}
		}
	}
	host, _ := os.Hostname()
	if seed == "" {
		seed = host + "|" + runtime.GOOS + "|" + runtime.GOARCH
	}

	osName := "Linux"
	switch runtime.GOOS {
	case "darwin":
		osName = "macOS"
	case "freebsd":
		osName = "FreeBSD"
	}
	// Never leak the user's real OS hostname in HTTP headers (match Windows privacy policy).
	model := osName + " " + runtime.GOARCH

	return DeviceInfo{
		HWID:        hashHWID(seed),
		DeviceOS:    osName,
		VerOS:       runtime.GOARCH,
		DeviceModel: model,
	}
}
