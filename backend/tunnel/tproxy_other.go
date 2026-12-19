//go:build !windows

package tunnel

import (
	"net"
	"strings"
)

// TProxyRedirectSpec describes the OS transparent proxy redirect policy (Linux iptables/nftables TPROXY).
type TProxyRedirectSpec struct {
	LayerV4     string `json:"layerV4"`
	LayerV6     string `json:"layerV6"`
	ListenAddr  string `json:"listenAddr"`
	ListenPort  int    `json:"listenPort"`
	RedirectUDP bool   `json:"redirectUdp"`
}

func BuildTProxyRedirectSpec(cfg TunnelConfig) TProxyRedirectSpec {
	return TProxyRedirectSpec{
		LayerV4:     "NFT_TPROXY_IPV4",
		LayerV6:     "NFT_TPROXY_IPV6",
		ListenAddr:  cfg.EffectiveListenAddr(),
		ListenPort:  cfg.TProxyPort,
		RedirectUDP: true,
	}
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
		if strings.HasPrefix(lower, "tun") || strings.HasPrefix(lower, "utun") || strings.Contains(lower, "happ") || strings.Contains(lower, "wg") {
			conflicts = append(conflicts, iface.Name)
		}
	}
	return conflicts
}
