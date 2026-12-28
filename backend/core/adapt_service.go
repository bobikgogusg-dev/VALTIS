package core

import "valtis-next/backend/adapt"

func (s *CoreService) ensureAdapt() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.whitelistDet == nil {
		s.whitelistDet = adapt.NewWhitelistDetector()
	}
	if s.workingCache == nil {
		s.workingCache = adapt.NewWorkingCache()
	}
}

// GetDeviceFingerprint returns current OS, sing-box version, network type, and carrier MCC/MNC.
func (s *CoreService) GetDeviceFingerprint() adapt.DeviceFingerprint {
	return adapt.CollectFingerprint("")
}

// CompareLocationWithPeer runs cross-device differential diagnosis for a location (Invariant #15).
func (s *CoreService) CompareLocationWithPeer(profileID string, peer adapt.DeviceProbeSummary) adapt.ComparisonVerdict {
	s.ensureProbeEngine()
	pr := s.probeOrch.GetResult(profileID)
	if pr == nil {
		return adapt.ComparisonVerdict{
			Diverged:   false,
			CauseCode:  "not_tested_locally",
			Summary:    "Локация еще не проверялась на этом ПК",
			Suggestion: "Запустите проверку пинга или полную диагностику локации перед сравнением",
		}
	}
	local := adapt.DeviceProbeSummary{
		DeviceName: "This PC",
		Protocol:   pr.Protocol,
		TCPOK:      pr.LocationAlive,
		TLSOK:      pr.LocationAlive,
		ProtoOK:    pr.ProtocolWorking,
		LatencyMs:  pr.LatencyMs,
	}
	for _, l := range pr.Layers {
		if l.Layer == "TCP" {
			local.TCPOK = l.Success
		}
		if l.Layer == "TLS" {
			local.TLSOK = l.Success
		}
	}
	return adapt.CompareDevices(local, peer)
}

// CheckWhitelistCascade checks whether a profile's server IP is blocked by RU operator whitelists.
func (s *CoreService) CheckWhitelistCascade(serverIP string, tcpOK bool) adapt.WhitelistResult {
	s.ensureAdapt()
	return s.whitelistDet.Evaluate(serverIP, tcpOK)
}

// ValidateURIInput checks a key/subscription string with friendly errors and ignored-param reporting.
func (s *CoreService) ValidateURIInput(raw string) adapt.URIValidationResult {
	return adapt.ValidateURI(raw)
}

// GetLocationLastWorked returns when locationID last succeeded in the current network ("работала N ч назад").
func (s *CoreService) GetLocationLastWorked(locationID string) string {
	s.ensureAdapt()
	fp := adapt.CollectFingerprint("")
	return s.workingCache.LastWorkedLabel(string(fp.NetworkType), locationID)
}
