//go:build !windows

package hwid

import (
	"os"
	"runtime"
	"strings"
)

func detectDeviceInfo() DeviceInfo {
	var seed string
	for _, p := range []string{"/etc/machine-id", "/var/lib/dbus/machine-id"} {
		if b, err := os.ReadFile(p); err == nil {
			if s := strings.TrimSpace(string(b)); s != "" {
				seed = s
				break
			}
		}
	}
	host, _ := os.Hostname()
	if seed == "" {
		seed = host + "|" + runtime.GOOS + "|" + runtime.GOARCH
	}

	osName := "Linux"
	if runtime.GOOS == "darwin" {
		osName = "macOS"
	}
	model := strings.TrimSpace(host)
	if model == "" {
		model = osName + " " + runtime.GOARCH
	}

	return DeviceInfo{
		HWID:        hashHWID(seed),
		DeviceOS:    osName,
		VerOS:       runtime.GOARCH,
		DeviceModel: model,
	}
}
