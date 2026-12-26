package probe

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"strings"
	"sync"
	"time"
)

// HostKind classifies the target network scope for sanity validation.
type HostKind string

const (
	HostKindLoopback HostKind = "loopback"
	HostKindLAN      HostKind = "lan"
	HostKindWAN      HostKind = "wan"
)

// CacheSource identifies where a measurement originated so benchmark data never leaks to UI.
type CacheSource string

const (
	CacheSourceLive    CacheSource = "live"
	CacheSourceBench   CacheSource = "bench"
	CacheSourceUnknown CacheSource = "unknown"
)

var (
	physIPMu         sync.RWMutex
	cachedPhysIPv4   net.IP
	cachedPhysIfName string
	cachedPhysAt     time.Time
	physCacheGen     uint64
	physCacheWindow  = 10 * time.Second
)

// InvalidatePhysicalNICCache clears cached physical NIC discovery (called on network change).
func InvalidatePhysicalNICCache() {
	physIPMu.Lock()
	physCacheGen++
	cachedPhysIPv4 = nil
	cachedPhysIfName = ""
	cachedPhysAt = time.Time{}
	physIPMu.Unlock()
}

// ClassifyHost determines whether host is loopback, private LAN, or external WAN.
func ClassifyHost(host string) HostKind {
	h := strings.TrimSpace(host)
	if parsed, _, err := net.SplitHostPort(h); err == nil {
		h = parsed
	}
	h = strings.Trim(h, "[]")
	lower := strings.ToLower(h)
	if lower == "localhost" || lower == "localhost.localdomain" {
		return HostKindLoopback
	}
	if ip := net.ParseIP(h); ip != nil {
		return classifyIP(ip)
	}
	return HostKindWAN
}

func classifyIP(ip net.IP) HostKind {
	if ip == nil {
		return HostKindWAN
	}
	if ip.IsLoopback() {
		return HostKindLoopback
	}
	if ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return HostKindLAN
	}
	return HostKindWAN
}

func isVirtualOrTunnelInterface(name string) bool {
	l := strings.ToLower(name)
	for _, kw := range []string{
		"tun", "tap", "happ", "wintun", "wireguard", "wg", "tailscale",
		"vethernet", "hyper-v", "vmware", "virtualbox", "vbox", "wsl",
		"nordlynx", "sing", "xray", "nekobox", "valtis", "loopback",
		"utun", "docker", "br-", "veth", "zerotier", "hamachi", "radmin",
	} {
		if strings.Contains(l, kw) {
			return true
		}
	}
	return false
}

// findPhysicalLocalIPv4 returns the IPv4 address (and caches the interface name) of the primary
// physical NIC (Wi-Fi/Ethernet), excluding virtual/TUN adapters so WAN probes bypass local TUNs.
func findPhysicalLocalIPv4() net.IP {
	ip, _ := findPhysicalNIC()
	return ip
}

// FindPhysicalInterfaceName returns the OS interface name of the primary physical Wi-Fi/Ethernet NIC
// (excluding TUN/TAP/Wintun/WireGuard/Docker/WSL virtual adapters) so VPN probes bypass active TUNs.
func FindPhysicalInterfaceName() string {
	_, name := findPhysicalNIC()
	return name
}

func findPhysicalNIC() (net.IP, string) {
	physIPMu.RLock()
	if cachedPhysIPv4 != nil && time.Since(cachedPhysAt) < physCacheWindow {
		ip := cachedPhysIPv4
		name := cachedPhysIfName
		physIPMu.RUnlock()
		return ip, name
	}
	gen := physCacheGen
	physIPMu.RUnlock()

	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, ""
	}

	var fallbackIP net.IP
	var fallbackName string
	var chosenIP net.IP
	var chosenName string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		if isVirtualOrTunnelInterface(iface.Name) {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipNet, ok := addr.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			v4 := ipNet.IP.To4()
			if v4 == nil || v4.IsLoopback() || v4.IsLinkLocalUnicast() {
				continue
			}
			// Prefer standard LAN Wi-Fi/Ethernet RFC1918 addresses (e.g. 192.168.x.x / 10.x.x.x)
			if v4.IsPrivate() {
				chosenIP = v4
				chosenName = iface.Name
				break
			}
			if fallbackIP == nil {
				fallbackIP = v4
				fallbackName = iface.Name
			}
		}
		if chosenIP != nil {
			break
		}
	}
	if chosenIP == nil {
		chosenIP = fallbackIP
		chosenName = fallbackName
	}

	physIPMu.Lock()
	if physCacheGen == gen {
		cachedPhysIPv4 = chosenIP
		cachedPhysIfName = chosenName
		cachedPhysAt = time.Now()
	}
	physIPMu.Unlock()
	return chosenIP, chosenName
}

// DirectDialOutcome reports a single raw TCP/TLS probe with sub-ms & sanity metadata.
type DirectDialOutcome struct {
	LatencyMs  int       // >=0 on success (0 means true <1ms on loopback); -1 on failure
	SubMs      bool      // true if elapsed < 1ms
	Method     LayerName // LayerTCP normally, or LayerTLS if escalated past local TUN SYN-ACK
	Suspicious bool      // true if WAN target answered TCP SYN in <1ms (local proxy/TUN detected)
	HostKind   HostKind
	Err        error
}

// directTCPProbe connects directly to target host:port.
// For external WAN targets, it binds to the physical Wi-Fi/Ethernet NIC (when present) to bypass
// local userspace TUN SYN-ACK faking. If a WAN target still answers TCP in <1ms (transparent proxy/TUN),
// it logs a sanity warning and escalates to an end-to-end TLS handshake so dead hosts (e.g. 192.0.2.1)
// still time out accurately and live hosts report true WAN RTT.
func directTCPProbe(ctx context.Context, host string, port int, sni string) DirectDialOutcome {
	kind := ClassifyHost(host)
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))

	d := &net.Dialer{}
	if kind == HostKindWAN {
		if phys := findPhysicalLocalIPv4(); phys != nil {
			d.LocalAddr = &net.TCPAddr{IP: phys, Port: 0}
		}
	}

	start := time.Now()
	conn, err := d.DialContext(ctx, "tcp", addr)
	if err != nil && d.LocalAddr != nil && ctx.Err() == nil {
		// Retry without LocalAddr in case target is IPv6-only or policy-routed
		dFallback := &net.Dialer{}
		start = time.Now()
		conn, err = dFallback.DialContext(ctx, "tcp", addr)
	}
	elapsed := time.Since(start)
	if err != nil {
		return DirectDialOutcome{
			LatencyMs: -1,
			Method:    LayerTCP,
			HostKind:  kind,
			Err:       err,
		}
	}

	// Refine HostKind using resolved remote IP
	if tcpAddr, ok := conn.RemoteAddr().(*net.TCPAddr); ok && tcpAddr.IP != nil {
		kind = classifyIP(tcpAddr.IP)
	}

	elapsedMs := int(elapsed.Milliseconds())
	subMs := elapsed < time.Millisecond

	// Sanity check: external WAN IP answering TCP SYN in < 1ms is physically impossible over WAN
	// and indicates a local TUN/transparent-proxy userspace SYN-ACK. Escalate to end-to-end TLS handshake!
	if kind == HostKindWAN && elapsed < 2*time.Millisecond {
		probeDebugLog("[sanity] suspicious TCP=%v on external WAN target=%s (local TUN/proxy SYN-ACK); escalating to end-to-end TLS handshake", elapsed, addr)
		serverName := strings.TrimSpace(sni)
		if serverName == "" {
			serverName = host
		}
		if deadline, ok := ctx.Deadline(); ok {
			_ = conn.SetDeadline(deadline)
		} else {
			_ = conn.SetDeadline(time.Now().Add(DefaultQuickTimeout))
		}
		tlsStart := time.Now()
		tlsConn := tls.Client(conn, &tls.Config{
			ServerName:         serverName,
			InsecureSkipVerify: true,
			MinVersion:         tls.VersionTLS12,
		})
		tlsErr := tlsConn.HandshakeContext(ctx)
		tlsElapsed := time.Since(tlsStart)
		_ = tlsConn.Close()
		if tlsErr != nil {
			return DirectDialOutcome{
				LatencyMs:  -1,
				Method:     LayerTLS,
				Suspicious: true,
				HostKind:   kind,
				Err:        tlsErr,
			}
		}
		ms := int(tlsElapsed.Milliseconds())
		if ms < 1 {
			ms = 1
		}
		return DirectDialOutcome{
			LatencyMs:  ms,
			SubMs:      false,
			Method:     LayerTLS,
			Suspicious: true,
			HostKind:   kind,
		}
	}

	_ = conn.Close()
	if !subMs && elapsedMs < 1 {
		elapsedMs = 1
	}
	return DirectDialOutcome{
		LatencyMs: elapsedMs,
		SubMs:     subMs,
		Method:    LayerTCP,
		HostKind:  kind,
	}
}

// CheckDirectTCPReachable probes whether a remote host:port is genuinely reachable over
// physical NIC TCP (or TLS escalation if an external TUN fakes <2ms TCP SYN-ACK).
// Used by P2 dead-vs-degraded classification: TCP OK + URLTest fail => degraded, not dead.
func CheckDirectTCPReachable(ctx context.Context, host string, port int, sni string, timeout time.Duration) (bool, int) {
	if strings.TrimSpace(host) == "" {
		return false, -1
	}
	if port <= 0 {
		port = 443
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	pctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out := directTCPProbe(pctx, host, port, sni)
	if out.Err != nil || out.LatencyMs < 0 {
		return false, -1
	}
	return true, out.LatencyMs
}
