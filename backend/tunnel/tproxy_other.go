//go:build !windows

package tunnel

import (
	"net"
	"runtime"
	"strings"
)

// TProxyRedirectSpec describes the OS transparent proxy redirect policy.
type TProxyRedirectSpec struct {
	LayerV4     string `json:"layerV4"`
	LayerV6     string `json:"layerV6"`
	ListenAddr  string `json:"listenAddr"`
	ListenPort  int    `json:"listenPort"`
	RedirectUDP bool   `json:"redirectUdp"`
}

func BuildTProxyRedirectSpec(cfg TunnelConfig) TProxyRedirectSpec {
	if runtime.GOOS == "darwin" {
		return TProxyRedirectSpec{
			LayerV4:     "PF_DARWIN_IPV4",
			LayerV6:     "PF_DARWIN_IPV6",
			ListenAddr:  cfg.EffectiveListenAddr(),
			ListenPort:  cfg.TProxyPort,
			RedirectUDP: false,
		}
	}
	return TProxyRedirectSpec{
		LayerV4:     "NFT_TPROXY_IPV4",
		LayerV6:     "NFT_TPROXY_IPV6",
		ListenAddr:  cfg.EffectiveListenAddr(),
		ListenPort:  cfg.TProxyPort,
		RedirectUDP: true,
	}
}

func ifaceHasNonLinkLocalIPv4(iface net.Interface) bool {
	addrs, err := iface.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		if ip4 := ipNet.IP.To4(); ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
			return true
		}
	}
	return false
}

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
		lower := strings.ToLower(strings.TrimSpace(iface.Name))
		if lower == "" || strings.Contains(lower, "valtis") {
			continue
		}
		if runtime.GOOS == "darwin" && strings.HasPrefix(lower, "utun") {
			// Stock macOS always keeps utun0..utun3 UP with link-local IPv6 only (mDNS/Continuity/iCloud).
			// Only report a macOS utun interface as an active third-party VPN if it carries a real VPN IPv4 address.
			if ifaceHasNonLinkLocalIPv4(iface) {
				conflicts = append(conflicts, iface.Name)
			}
			continue
		}
		if strings.HasPrefix(lower, "tun") || strings.HasPrefix(lower, "utun") || strings.Contains(lower, "happ") || strings.Contains(lower, "wg") {
			conflicts = append(conflicts, iface.Name)
		}
	}
	return conflicts
}
