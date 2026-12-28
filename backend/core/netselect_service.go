package core

import (
	"strings"

	"valtis-next/backend/netselect"
)

func (s *CoreService) ensureNetSelector() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.netSel == nil {
		pol := netselect.PolicyAuto
		if s.loadedNetPolicy != "" {
			pol = netselect.Policy(s.loadedNetPolicy)
		}
		s.netSel = netselect.NewSelector(pol)
	}
}

// GetAutoProtocolState detects the active network (Wi-Fi/LTE/5G/Ethernet) and returns the selected protocol.
func (s *CoreService) GetAutoProtocolState() netselect.SelectionResult {
	s.ensureNetSelector()
	s.mu.RLock()
	orch := s.probeOrch
	s.mu.RUnlock()
	aegisOK := true
	if orch != nil {
		if active := s.GetActiveProfileID(); active != "" {
			if pr := orch.GetResult(active); pr != nil && pr.ProtocolTested && strings.EqualFold(pr.Protocol, "valtis-aegis") {
				aegisOK = pr.ProtocolWorking
			}
		}
	}
	return s.netSel.Select(netselect.DetectNetworkType(), aegisOK)
}

// SetAutoProtocolPolicy updates auto / force-ghost / force-anchor / force-apex policy (enforcing provider lock).
func (s *CoreService) SetAutoProtocolPolicy(policy string) (netselect.SelectionResult, error) {
	s.ensureNetSelector()
	if _, err := s.netSel.SetPolicy(netselect.Policy(strings.TrimSpace(policy))); err != nil {
		return s.GetAutoProtocolState(), err
	}
	res := s.GetAutoProtocolState()
	s.mu.Lock()
	s.settings.PreferredProto = res.SelectedProtocol
	s.saveToDiskLocked()
	s.mu.Unlock()
	return res, nil
}

// OnNetworkChange invalidates probe caches and re-evaluates Auto-Protocol when network switches (e.g. Wi-Fi <-> LTE).
func (s *CoreService) OnNetworkChange(networkType string) netselect.SelectionResult {
	s.ensureNetSelector()
	s.InvalidateProbeCache()
	res := s.netSel.Select(netselect.NetworkType(strings.ToLower(strings.TrimSpace(networkType))), true)
	if s.netSel.Policy() == netselect.PolicyAuto {
		s.mu.Lock()
		s.settings.PreferredProto = res.SelectedProtocol
		s.saveToDiskLocked()
		s.mu.Unlock()
		s.hotReloadIfConnected()
	}
	return res
}
