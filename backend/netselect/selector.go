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
	PolicyForceGhost  Policy = "force-ghost"
	PolicyForceAnchor Policy = "force-anchor"
	PolicyForceApex   Policy = "force-apex"
)

// SelectionResult describes the chosen protocol and why it was selected.
type SelectionResult struct {
	Policy           Policy      `json:"policy"`
	NetworkType      NetworkType `json:"networkType"`
	SelectedProtocol string      `json:"selectedProtocol"` // valtis-ghost | valtis-anchor | valtis-apex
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

// Selector chooses GHOST vs ANCHOR vs APEX based on active network type, probe health, and user/provider policy.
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
	case PolicyAuto, PolicyForceGhost, PolicyForceAnchor, PolicyForceApex:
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

// Select determines the effective protocol for netType and current GHOST probe workability.
func (s *Selector) Select(netType NetworkType, ghostWorking bool) SelectionResult {
	s.mu.RLock()
	pol := s.policy
	locked := s.locked
	s.mu.RUnlock()

	if netType == "" {
		netType = DetectNetworkType()
	}

	switch pol {
	case PolicyForceGhost:
		return SelectionResult{Policy: pol, NetworkType: netType, SelectedProtocol: "valtis-ghost", Reason: "user_forced_ghost", Locked: locked}
	case PolicyForceAnchor:
		return SelectionResult{Policy: pol, NetworkType: netType, SelectedProtocol: "valtis-anchor", Reason: "user_forced_anchor", Locked: locked}
	case PolicyForceApex:
		return SelectionResult{Policy: pol, NetworkType: netType, SelectedProtocol: "valtis-apex", Reason: "user_forced_apex", Locked: locked}
	}

	// Auto mode: LTE/5G -> ANCHOR; Wi-Fi/Ethernet -> GHOST (with APEX ladder fallback to ANCHOR if GHOST probe failed)
	if netType == NetworkLTE || netType == Network5G {
		return SelectionResult{
			Policy:           pol,
			NetworkType:      netType,
			SelectedProtocol: "valtis-anchor",
			Reason:           "mobile_network_stability",
			Locked:           locked,
		}
	}
	if !ghostWorking {
		return SelectionResult{
			Policy:           pol,
			NetworkType:      netType,
			SelectedProtocol: "valtis-anchor",
			Reason:           "apex_fallback_ghost_unavailable",
			Locked:           locked,
		}
	}
	return SelectionResult{
		Policy:           pol,
		NetworkType:      netType,
		SelectedProtocol: "valtis-ghost",
		Reason:           "stable_network_speed",
		Locked:           locked,
	}
}
