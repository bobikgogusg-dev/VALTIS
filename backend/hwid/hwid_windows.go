//go:build windows

package hwid

import (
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
	if buildNum, err := strconv.Atoi(buildStr); err == nil && buildNum > 0 {
		if buildNum >= 22000 {
			return "Windows 11"
		}
		return "Windows 10"
	}
	return "Windows 11"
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
	// Never leak the user's real OS hostname in HTTP headers
	return "Windows PC"
}

func readRegString(root registry.Key, path, name string) string {
	// Read 64-bit registry view even from 32-bit x86 builds so MachineGuid HWID stays identical across architectures.
	k, err := registry.OpenKey(root, path, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		k, err = registry.OpenKey(root, path, registry.QUERY_VALUE)
		if err != nil {
			return ""
		}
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
