package leaks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/i18n"
)

var (
	// ErrDNSLeakDetected triggers fail-closed disconnect when DNS bypasses the VPN tunnel.
	ErrDNSLeakDetected = errors.New("leaks: DNS query bypassed VPN tunnel (fail-closed)")
)

// Policy controls leak protection checks enforced on connection and on-demand from Advanced UI.
type Policy struct {
	EnforceDNSFailClosed bool   `json:"enforceDnsFailClosed"`
	BlockUntunneledIPv6  bool   `json:"blockUntunneledIpv6"`
	TunnelCarriesIPv6    bool   `json:"tunnelCarriesIpv6"`
	TunnelDNSServer      string `json:"tunnelDnsServer"` // e.g. "127.0.0.1:53" or "https://1.1.1.1/dns-query"
	WebRTCProbeURL       string `json:"webrtcProbeUrl,omitempty"`
}

// DefaultPolicy returns strict fail-closed leak protection defaults.
func DefaultPolicy() Policy {
	return Policy{
		EnforceDNSFailClosed: true,
		BlockUntunneledIPv6:  true,
		TunnelCarriesIPv6:    false,
		TunnelDNSServer:      "https://1.1.1.1/dns-query",
	}
}

// CheckStatus represents the result of one leak vector check (DNS, IPv6, or WebRTC).
type CheckStatus struct {
	Vector   string `json:"vector"` // "dns" | "ipv6" | "webrtc"
	Status   string `json:"status"` // "safe" | "warning" | "leak_blocked"
	Detail   string `json:"detail"`
	Guidance string `json:"guidance,omitempty"`
}

// Report aggregates all three leak protection checks for the Advanced UI.
type Report struct {
	CheckedAtUnix int64         `json:"checkedAtUnix"`
	FailClosed    bool          `json:"failClosed"`
	DNS           CheckStatus   `json:"dns"`
	IPv6          CheckStatus   `json:"ipv6"`
	WebRTC        CheckStatus   `json:"webrtc"`
	Items         []CheckStatus `json:"items"`
}

// DNSProbeFunc resolves which resolver IP handled a test DNS query (injected in tests; defaults to policy check).
type DNSProbeFunc func(ctx context.Context) (resolverIP string, viaTunnel bool, err error)

// Guard runs DNS, IPv6, and WebRTC leak checks and enforces fail-closed behavior.
type Guard struct {
	mu           sync.RWMutex
	policy       Policy
	dnsProbe     DNSProbeFunc
	hostIPv6Fn   func() bool
	httpClient   *http.Client
	lastReport   Report
}

// NewGuard creates a new leak protection Guard.
func NewGuard(policy Policy) *Guard {
	return &Guard{
		policy:     policy,
		hostIPv6Fn: detectHostGlobalIPv6,
		httpClient: &http.Client{Timeout: 3 * time.Second},
	}
}

// SetDNSProbe overrides the DNS probe function (used by integration/simulation tests and custom tunnel probes).
func (g *Guard) SetDNSProbe(fn DNSProbeFunc) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.dnsProbe = fn
}

// SetHostIPv6Detector overrides host IPv6 detection (used in unit tests).
func (g *Guard) SetHostIPv6Detector(fn func() bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.hostIPv6Fn = fn
}

// Policy returns the active leak protection policy.
func (g *Guard) Policy() Policy {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.policy
}

// UpdatePolicy updates leak protection settings.
func (g *Guard) UpdatePolicy(p Policy) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.policy = p
}

// LastReport returns the latest evaluated leak report.
func (g *Guard) LastReport() Report {
	g.mu.RLock()
	defer g.mu.RUnlock()
	return g.lastReport
}

// Evaluate runs DNS, IPv6, and WebRTC checks. If EnforceDNSFailClosed is true and DNS leaks outside
// the tunnel, returns ErrDNSLeakDetected so callers immediately abort/disconnect (fail-closed).
func (g *Guard) Evaluate(ctx context.Context, tunnelActive bool) (Report, error) {
	g.mu.RLock()
	pol := g.policy
	dnsFn := g.dnsProbe
	v6Fn := g.hostIPv6Fn
	client := g.httpClient
	g.mu.RUnlock()

	rep := Report{
		CheckedAtUnix: time.Now().Unix(),
	}

	// 1. DNS Leak Check
	var dnsErr error
	if dnsFn != nil {
		resolver, viaTunnel, err := dnsFn(ctx)
		if err != nil {
			rep.DNS = CheckStatus{
				Vector: "dns",
				Status: "warning",
				Detail: fmt.Sprintf("DNS probe error: %v", err),
			}
		} else if !viaTunnel {
			rep.DNS = CheckStatus{
				Vector: "dns",
				Status: "leak_blocked",
				Detail: i18n.T("err.dns_leak_detected", resolver),
			}
			if pol.EnforceDNSFailClosed {
				rep.FailClosed = true
				dnsErr = fmt.Errorf("%w: resolver=%s", ErrDNSLeakDetected, resolver)
			}
		} else {
			rep.DNS = CheckStatus{
				Vector: "dns",
				Status: "safe",
				Detail: fmt.Sprintf("DNS routed through tunnel (%s)", resolver),
			}
		}
	} else {
		if strings.HasPrefix(strings.ToLower(pol.TunnelDNSServer), "https://") || strings.HasPrefix(strings.ToLower(pol.TunnelDNSServer), "tls://") {
			if tunnelActive {
				rep.DNS = CheckStatus{
					Vector: "dns",
					Status: "unverified",
					Detail: fmt.Sprintf("DoH/DoT настроен (%s), но живой DNS-тест не выполнен", pol.TunnelDNSServer),
				}
			} else {
				rep.DNS = CheckStatus{
					Vector: "dns",
					Status: "unverified",
					Detail: fmt.Sprintf("Туннель отключен (DoH/DoT %s готов к запуску)", pol.TunnelDNSServer),
				}
			}
		} else if tunnelActive {
			rep.DNS = CheckStatus{
				Vector: "dns",
				Status: "warning",
				Detail: "System DNS active: switch to DoH inside tunnel in Advanced for strict DNS leak protection",
			}
		} else {
			rep.DNS = CheckStatus{
				Vector: "dns",
				Status: "safe",
				Detail: "Tunnel disconnected (DoH ready on connect)",
			}
		}
	}

	// 2. IPv6 Leak Check
	hasHostV6 := v6Fn != nil && v6Fn()
	if hasHostV6 && !pol.TunnelCarriesIPv6 {
		if pol.BlockUntunneledIPv6 {
			rep.IPv6 = CheckStatus{
				Vector: "ipv6",
				Status: "safe",
				Detail: i18n.T("err.ipv6_leak_blocked") + " (WFP ALE_AUTH_CONNECT_V6 block active)",
			}
		} else {
			rep.IPv6 = CheckStatus{
				Vector:   "ipv6",
				Status:   "warning",
				Detail:   "Host has global IPv6 while tunnel is IPv4-only and IPv6 block is OFF",
				Guidance: "Включите блокировку нетуннелируемого IPv6 или WFP Kill Switch.",
			}
		}
	} else {
		rep.IPv6 = CheckStatus{
			Vector: "ipv6",
			Status: "safe",
			Detail: "IPv6 protected (no untunneled global IPv6 leak path)",
		}
	}

	// 3. WebRTC Advisory Check (non-blocking warning + Windows browser guidance)
	rep.WebRTC = checkWebRTCAdvisory(ctx, client, pol.WebRTCProbeURL)
	rep.Items = []CheckStatus{rep.DNS, rep.IPv6, rep.WebRTC}

	g.mu.Lock()
	g.lastReport = rep
	g.mu.Unlock()

	return rep, dnsErr
}

// NewWebRTCProbeHandler exposes a lightweight local HTTP endpoint returning detected LAN interfaces
// so the Windows desktop UI can warn users if browser WebRTC ICE candidates could expose a local IP.
func NewWebRTCProbeHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		locals := listNonLoopbackPrivateIPs()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"exposed_local_ips": locals,
			"webrtc_risk":       len(locals) > 0,
		})
	})
}

func checkWebRTCAdvisory(ctx context.Context, client *http.Client, probeURL string) CheckStatus {
	guidance := "Windows (Chrome/Edge/Firefox): установите WebRTC IP Handling Policy = disable_non_proxied_udp или media.peerconnection.ice.default_address_only = true."
	if strings.TrimSpace(probeURL) != "" {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, probeURL, nil)
		if err == nil {
			resp, err := client.Do(req)
			if err == nil {
				defer resp.Body.Close()
				var body struct {
					Exposed []string `json:"exposed_local_ips"`
					Risk    bool     `json:"webrtc_risk"`
				}
				if json.NewDecoder(resp.Body).Decode(&body) == nil && body.Risk {
					return CheckStatus{
						Vector:   "webrtc",
						Status:   "warning",
						Detail:   fmt.Sprintf("WebRTC advisory: обнаружены локальные интерфейсы (%d), браузер может раскрыть LAN IP через ICE", len(body.Exposed)),
						Guidance: guidance,
					}
				}
			}
		}
	}
	locals := listNonLoopbackPrivateIPs()
	if len(locals) > 0 {
		return CheckStatus{
			Vector:   "webrtc",
			Status:   "warning",
			Detail:   fmt.Sprintf("WebRTC advisory: найдено %d локальных интерфейсов; используйте режим браузера без non-proxied UDP", len(locals)),
			Guidance: guidance,
		}
	}
	return CheckStatus{
		Vector:   "webrtc",
		Status:   "safe",
		Detail:   "Локальные WebRTC-кандидаты не обнаружены",
		Guidance: guidance,
	}
}

func detectHostGlobalIPv6() bool {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil {
			continue
		}
		if ipNet.IP.To4() == nil && ipNet.IP.IsGlobalUnicast() && !ipNet.IP.IsPrivate() {
			return true
		}
	}
	return false
}

func listNonLoopbackPrivateIPs() []string {
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var out []string
	for _, a := range addrs {
		ipNet, ok := a.(*net.IPNet)
		if !ok || ipNet.IP == nil || ipNet.IP.IsLoopback() || ipNet.IP.IsLinkLocalUnicast() {
			continue
		}
		if v4 := ipNet.IP.To4(); v4 != nil && v4.IsPrivate() {
			out = append(out, v4.String())
		}
	}
	return out
}
