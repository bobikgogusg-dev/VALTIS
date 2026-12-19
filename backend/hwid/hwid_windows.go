//go:build windows

package hwid

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func detectDeviceInfo() DeviceInfo {
	seed := readRegString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, "MachineGuid")
	if seed == "" {
		seed = fallbackSeed()
	}

	verOS := detectWindowsVersion()
	model := detectWindowsModel()

	return DeviceInfo{
		HWID:        hashHWID(seed),
		DeviceOS:    "Windows",
		VerOS:       verOS,
		DeviceModel: model,
	}
}

func detectWindowsVersion() string {
	buildStr := readRegString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "CurrentBuildNumber")
	displayVer := readRegString(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, "DisplayVersion")
	if buildNum, err := strconv.Atoi(buildStr); err == nil && buildNum > 0 {
		major := "10"
		if buildNum >= 22000 {
			major = "11"
		}
		if displayVer != "" {
			return fmt.Sprintf("%s %s (%d)", major, displayVer, buildNum)
		}
		return fmt.Sprintf("%s (%d)", major, buildNum)
	}
	return "11"
}

func detectWindowsModel() string {
	mfg := readRegString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemManufacturer")
	prod := readRegString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "SystemProductName")
	if isPlaceholderModel(prod) {
		prod = readRegString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "BaseBoardProduct")
	}
	if isPlaceholderModel(mfg) {
		mfg = readRegString(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\BIOS`, "BaseBoardManufacturer")
	}

	var parts []string
	if !isPlaceholderModel(mfg) {
		parts = append(parts, strings.TrimSpace(mfg))
	}
	if !isPlaceholderModel(prod) {
		// Avoid duplicating manufacturer if product already starts with it.
		if len(parts) == 0 || !strings.HasPrefix(strings.ToLower(prod), strings.ToLower(parts[0])) {
			parts = append(parts, strings.TrimSpace(prod))
		} else {
			parts = []string{strings.TrimSpace(prod)}
		}
	}
	if len(parts) > 0 {
		return strings.Join(parts, " ")
	}
	if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
		return strings.TrimSpace(host)
	}
	return "Windows PC"
}

func readRegString(root registry.Key, path, name string) string {
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	val, _, err := k.GetStringValue(name)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(val)
}

func fallbackSeed() string {
	host, _ := os.Hostname()
	var macs []string
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if len(iface.HardwareAddr) > 0 {
				macs = append(macs, iface.HardwareAddr.String())
			}
		}
	}
	return host + "|" + strings.Join(macs, ",")
}
