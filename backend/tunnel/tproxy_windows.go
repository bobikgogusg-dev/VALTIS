//go:build windows

package tunnel

import (
	"encoding/binary"
	"net"
	"strings"
	"syscall"
	"unsafe"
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

var (
	modIPHlpAPI          = syscall.NewLazyDLL("iphlpapi.dll")
	procGetIpForwardTbl  = modIPHlpAPI.NewProc("GetIpForwardTable")
)

// mibIPForwardRow mirrors Windows MIB_IPFORWARDROW (56 bytes, 14 x uint32 on x86/x64/arm64).
type mibIPForwardRow struct {
	ForwardDest      uint32
	ForwardMask      uint32
	ForwardPolicy    uint32
	ForwardNextHop   uint32
	ForwardIfIndex   uint32
	ForwardType      uint32
	ForwardProto     uint32
	ForwardAge       uint32
	ForwardNextHopAS uint32
	ForwardMetric1   uint32
	ForwardMetric2   uint32
	ForwardMetric3   uint32
	ForwardMetric4   uint32
	ForwardMetric5   uint32
}

// activeDefaultRouteIfIndices queries the Windows IPv4 routing table (GetIpForwardTable) and returns
// the set of interface indices that currently win default IPv4 traffic via either:
//   - a split-default VPN route (0.0.0.0/1 or 128.0.0.0/1, which always wins over 0.0.0.0/0 by longest-prefix match), OR
//   - a 0.0.0.0/0 default route with the lowest active ForwardMetric1 (so a higher-metric dormant backup /0 route
//     on an inactive TUN adapter does not trigger a false positive when Windows routes over the physical NIC).
// Retries up to 3 times on ERROR_INSUFFICIENT_BUFFER (122) if the routing table grows between calls.
func activeDefaultRouteIfIndices() (map[int]bool, bool) {
	if err := procGetIpForwardTbl.Find(); err != nil {
		return nil, false
	}
	var size uint32
	var buf []byte
	okRead := false
	for attempt := 0; attempt < 3; attempt++ {
		if size == 0 {
			r1, _, _ := procGetIpForwardTbl.Call(0, uintptr(unsafe.Pointer(&size)), 0)
			if r1 != 122 && r1 != 0 { // 122 == ERROR_INSUFFICIENT_BUFFER
				return nil, false
			}
		}
		if size < 4 || size > 4*1024*1024 {
			return nil, false
		}
		// Add small headroom so transient route insertions rarely require another retry.
		allocSize := size + 512
		if allocSize > 4*1024*1024 {
			allocSize = 4 * 1024 * 1024
		}
		buf = make([]byte, allocSize)
		callSize := allocSize
		r1, _, _ := procGetIpForwardTbl.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&callSize)), 0)
		if r1 == 0 {
			buf = buf[:callSize]
			okRead = true
			break
		}
		if r1 == 122 {
			size = callSize
			continue
		}
		return nil, false
	}
	if !okRead || len(buf) < 4 {
		return nil, false
	}
	numEntries := int(binary.LittleEndian.Uint32(buf[0:4]))
	rowSize := int(unsafe.Sizeof(mibIPForwardRow{}))
	if numEntries < 0 || 4+numEntries*rowSize > len(buf) {
		return nil, false
	}

	splitIfaces := make(map[int]bool, 4)
	defaultMetrics := make(map[int]uint32, 4)
	var minDefaultMetric uint32
	hasMinDefault := false

	for i := 0; i < numEntries; i++ {
		off := 4 + i*rowSize
		row := (*mibIPForwardRow)(unsafe.Pointer(&buf[off]))
		// Ignore MIB_IPROUTE_TYPE_INVALID (2)
		if row.ForwardType == 2 {
			continue
		}
		// Network byte order inside uint32 on little-endian x86/x64/arm64:
		// 0.0.0.0/0    -> Dest=0x00000000, Mask=0x00000000
		// 0.0.0.0/1    -> Dest=0x00000000, Mask=0x00000080 (128.0.0.0 in network byte order)
		// 128.0.0.0/1  -> Dest=0x00000080, Mask=0x00000080
		isDefault := row.ForwardDest == 0 && row.ForwardMask == 0
		isSplitDefault := row.ForwardMask == 0x00000080 && (row.ForwardDest == 0 || row.ForwardDest == 0x00000080)
		if isSplitDefault {
			splitIfaces[int(row.ForwardIfIndex)] = true
		} else if isDefault {
			idx := int(row.ForwardIfIndex)
			if prev, exists := defaultMetrics[idx]; !exists || row.ForwardMetric1 < prev {
				defaultMetrics[idx] = row.ForwardMetric1
			}
			if !hasMinDefault || row.ForwardMetric1 < minDefaultMetric {
				minDefaultMetric = row.ForwardMetric1
				hasMinDefault = true
			}
		}
	}

	active := make(map[int]bool, len(splitIfaces)+len(defaultMetrics))
	for idx := range splitIfaces {
		active[idx] = true
	}
	// If no split-default VPN route overrides /0, only the lowest-metric /0 route(s) carry default traffic.
	if len(splitIfaces) == 0 && hasMinDefault {
		for idx, m := range defaultMetrics {
			if m <= minDefaultMetric {
				active[idx] = true
			}
		}
	}
	return active, true
}

func isExternalTUNAdapterName(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || strings.Contains(lower, "valtis") {
		return false
	}
	for _, kw := range []string{"happ", "wintun", "sing-tun", "singbox", "xray", "nekobox", "v2ray", "wireguard", "tun0", "utun", "clash"} {
		if strings.Contains(lower, kw) {
			return true
		}
	}
	return false
}

func ifaceHasNonLinkLocalIPv4Win(iface net.Interface) bool {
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

// DetectActiveExternalTUNAdapters inspects OS network interfaces and the Windows IPv4 routing table
// for conflicting third-party VPN TUN adapters (e.g., happ-xray, sing-tun, wintun, wireguard, nekobox)
// excluding our own valtis-tun0 interface. Only adapters that are UP AND hold the winning default or
// split-default route (0.0.0.0/0, 0.0.0.0/1, 128.0.0.0/1) are reported, so an idle Happ GUI left open
// with VPN OFF does not falsely trigger external-VPN fallback or warnings.
func DetectActiveExternalTUNAdapters() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	routedIfaces, hasRouteTable := activeDefaultRouteIfIndices()
	if !hasRouteTable {
		// Indeterminate routing table state: do NOT guess from stale IPv4 addresses on dormant TUN adapters.
		return nil
	}
	var conflicts []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		name := strings.TrimSpace(iface.Name)
		if !isExternalTUNAdapterName(name) {
			continue
		}
		if !routedIfaces[iface.Index] {
			continue
		}
		conflicts = append(conflicts, name)
	}
	return conflicts
}
