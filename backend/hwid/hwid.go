package hwid

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"sync"
)

// DeviceInfo holds the stable hardware identifier and OS metadata sent in
// Happ/Remnawave-compatible subscription requests (x-hwid, x-device-os, x-ver-os, x-device-model).
type DeviceInfo struct {
	HWID        string `json:"hwid"`
	DeviceOS    string `json:"deviceOs"`
	VerOS       string `json:"verOs"`
	DeviceModel string `json:"deviceModel"`
}

var (
	cachedOnce sync.Once
	cachedInfo DeviceInfo
)

// Get returns the cached hardware/device identity for the current machine.
func Get() DeviceInfo {
	cachedOnce.Do(func() {
		cachedInfo = detectDeviceInfo()
	})
	return cachedInfo
}

func hashHWID(seed string) string {
	sum := sha256.Sum256([]byte("valtis-hwid|" + strings.TrimSpace(seed)))
	return hex.EncodeToString(sum[:16]) // 32 lowercase hex chars
}

func isPlaceholderModel(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	if l == "" {
		return true
	}
	placeholders := []string{
		"to be filled",
		"default string",
		"system product name",
		"system manufacturer",
		"not specified",
		"unknown",
		"none",
		"o.e.m.",
	}
	for _, p := range placeholders {
		if strings.Contains(l, p) {
			return true
		}
	}
	return false
}
