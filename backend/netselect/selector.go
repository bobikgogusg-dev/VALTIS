package netselect

import (
	"errors"
	"net"
	"strings"
	"sync"
)

// NetworkType identifies the active physical uplink class.
type NetworkType string

const (
	NetworkWiFi     NetworkType = "wifi"
	NetworkEthernet NetworkType = "ethernet"
	NetworkLTE      NetworkType = "lte"
	Network5G       NetworkType = "5g"
	NetworkUnknown  NetworkType = "unknown"
)

// Policy controls whether protocol selection follows network conditions or stays user-pinned.
type Policy string

const (
	PolicyAuto        Policy = "auto"
	PolicyForceXHTTP  Policy = "force-xhttp"
	PolicyForceVision Policy = "force-vision"
	PolicyForceAnyTLS Policy = "force-anytls"
	PolicyForceBridge Policy = "force-bridge"
)

// SelectionResult describes the chosen VALTIS-Aegis gear and why it was selected.
type SelectionResult struct {
	Policy           Policy      `json:"policy"`
	NetworkType      NetworkType `json:"networkType"`
	SelectedProtocol string      `json:"selectedProtocol"` // valtis-aegis
	SelectedGear     string      `json:"selectedGear"`     // xhttp-reality | vision-reality | anytls-pad | xhttp-cdn | ru-bridge
	Reason           string      `json:"reason"`
	Locked           bool        `json:"locked,omitempty"`
}

// ClassifyInterfaceName maps an OS adapter name to a canonical NetworkType.
func ClassifyInterfaceName(name string) NetworkType {
	l := strings.ToLower(strings.TrimSpace(name))
	if l == "" {
		return NetworkUnknown
	}
	for _, virt := range []string{"tun", "tap", "happ", "wintun", "wireguard", "vethernet", "vmware", "virtualbox", "wsl", "loopback", "docker", "tailscale"} {
		if strings.Contains(l, virt) {
			return NetworkUnknown
		}
	}
	for _, kw := range []string{"5g"} {
		if strings.Contains(l, kw) {
			return Network5G
		}
	}
	for _, kw := range []string{"lte", "wwan", "cellular", "mobile", "rmnet", "modem", "сотовая"} {
		if strings.Contains(l, kw) {
			return NetworkLTE
		}
	}
	for _, kw := range []string{"wi-fi", "wifi", "wlan", "wireless", "беспровод"} {
		if strings.Contains(l, kw) {
			return NetworkWiFi
		}
	}
	for _, kw := range []string{"ethernet", "eth", "lan", "en0", "realtek", "intel(r) ethernet"} {
		if strings.Contains(l, kw) {
			return NetworkEthernet
		}
	}
	return NetworkUnknown
}

// DetectNetworkType inspects active host network interfaces and returns the primary physical uplink type.
func DetectNetworkType() NetworkType {
	ifaces, err := net.Interfaces()
	if err != nil {
		return NetworkUnknown
	}
	best := NetworkUnknown
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		nt := ClassifyInterfaceName(iface.Name)
		if nt == NetworkEthernet {
			return NetworkEthernet
		}
		if nt == NetworkWiFi && best == NetworkUnknown {
			best = NetworkWiFi
		}
		if (nt == NetworkLTE || nt == Network5G) && best == NetworkUnknown {
			best = nt
		}
	}
	return best
}

// Selector chooses the optimal VALTIS-Aegis gear based on active network type, probe health, and user/provider policy.
type Selector struct {
	mu     sync.RWMutex
	policy Policy
	locked bool
}

// NewSelector constructs an Auto-Protocol Selector (defaults to PolicyAuto).
func NewSelector(policy Policy) *Selector {
	s := &Selector{policy: normalizePolicy(policy)}
	return s
}

func normalizePolicy(p Policy) Policy {
	switch p {
	case PolicyAuto, PolicyForceXHTTP, PolicyForceVision, PolicyForceAnyTLS, PolicyForceBridge:
		return p
	default:
		return PolicyAuto
	}
}

// Policy returns the active selection policy.
func (s *Selector) Policy() Policy {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.policy
}

// Locked reports whether Provider Mode locked protocol selection.
func (s *Selector) Locked() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.locked
}

// SetPolicy updates the user selection policy unless locked by Provider Mode (Invariant #11/#14).
func (s *Selector) SetPolicy(p Policy) (Policy, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked {
		return s.policy, errors.New("netselect: protocol policy locked by provider")
	}
	s.policy = normalizePolicy(p)
	return s.policy, nil
}

// ApplyProviderPolicy sets provider protocol policy and optional lock.
func (s *Selector) ApplyProviderPolicy(p Policy, locked bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.policy = normalizePolicy(p)
	s.locked = locked
}

// Select determines the effective VALTIS-Aegis gear for netType and current probe workability.
func (s *Selector) Select(netType NetworkType, primaryWorking bool) SelectionResult {
	s.mu.RLock()
	pol := s.policy
	locked := s.locked
	s.mu.RUnlock()

	if netType == "" {
		netType = DetectNetworkType()
	}

	switch pol {
	case PolicyForceXHTTP:
		return SelectionResult{Policy: pol, NetworkType: netType, SelectedProtocol: "valtis-aegis", SelectedGear: "xhttp-reality", Reason: "user_forced_xhttp", Locked: locked}
	case PolicyForceVision:
		return SelectionResult{Policy: pol, NetworkType: netType, SelectedProtocol: "valtis-aegis", SelectedGear: "vision-reality", Reason: "user_forced_vision", Locked: locked}
	case PolicyForceAnyTLS:
		return SelectionResult{Policy: pol, NetworkType: netType, SelectedProtocol: "valtis-aegis", SelectedGear: "anytls-pad", Reason: "user_forced_anytls", Locked: locked}
	case PolicyForceBridge:
		return SelectionResult{Policy: pol, NetworkType: netType, SelectedProtocol: "valtis-aegis", SelectedGear: "ru-bridge", Reason: "user_forced_bridge", Locked: locked}
	}

	// Auto mode: LTE/5G -> XHTTP Anti-16KB / Bridge; Wi-Fi/Ethernet -> XHTTP-REALITY (fallback AnyTLS if degraded)
	if netType == NetworkLTE || netType == Network5G {
		return SelectionResult{
			Policy:           pol,
			NetworkType:      netType,
			SelectedProtocol: "valtis-aegis",
			SelectedGear:     "ru-bridge",
			Reason:           "mobile_whitelist_resilience",
			Locked:           locked,
		}
	}
	if !primaryWorking {
		return SelectionResult{
			Policy:           pol,
			NetworkType:      netType,
			SelectedProtocol: "valtis-aegis",
			SelectedGear:     "anytls-pad",
			Reason:           "aegis_fallback_primary_unavailable",
			Locked:           locked,
		}
	}
	return SelectionResult{
		Policy:           pol,
		NetworkType:      netType,
		SelectedProtocol: "valtis-aegis",
		SelectedGear:     "xhttp-reality",
		Reason:           "stable_network_anti_16kb_default",
		Locked:           locked,
	}
}
