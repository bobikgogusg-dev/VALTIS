//go:build windows

package tunnel

import (
	"net"
	"strings"
)

// TProxyRedirectSpec describes the Windows WFP ALE_CONNECT_REDIRECT_V4/V6 redirect policy
// used when ModeTProxy is active (transparent TCP/UDP redirection without a TUN adapter).
type TProxyRedirectSpec struct {
	LayerV4     string `json:"layerV4"`
	LayerV6     string `json:"layerV6"`
	ListenAddr  string `json:"listenAddr"`
	ListenPort  int    `json:"listenPort"`
	RedirectUDP bool   `json:"redirectUdp"`
}

// BuildTProxyRedirectSpec constructs the WFP redirect descriptor for Windows TProxy mode.
func BuildTProxyRedirectSpec(cfg TunnelConfig) TProxyRedirectSpec {
	return TProxyRedirectSpec{
		LayerV4:     "FWPM_LAYER_ALE_CONNECT_REDIRECT_V4",
		LayerV6:     "FWPM_LAYER_ALE_CONNECT_REDIRECT_V6",
		ListenAddr:  cfg.EffectiveListenAddr(),
		ListenPort:  cfg.TProxyPort,
		RedirectUDP: true,
	}
}

// DetectActiveExternalTUNAdapters inspects OS network interfaces for conflicting active VPN TUN adapters
// (e.g., happ-xray, sing-tun, wintun, wireguard, nekobox) excluding our own valtis-tun0 interface.
func DetectActiveExternalTUNAdapters() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var conflicts []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		name := strings.TrimSpace(iface.Name)
		lower := strings.ToLower(name)
		if lower == "" || strings.Contains(lower, "valtis") {
			continue
		}
		for _, kw := range []string{"happ", "wintun", "sing-tun", "singbox", "xray", "nekobox", "v2ray", "wireguard", "tun0", "utun", "clash"} {
			if strings.Contains(lower, kw) {
				conflicts = append(conflicts, name)
				break
			}
		}
	}
	return conflicts
}
