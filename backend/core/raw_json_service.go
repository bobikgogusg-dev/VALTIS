package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"valtis-next/backend/packet"
	"valtis-next/backend/state"
)

// GetProfileOutboundJSON returns pretty-printed sing-box outbound JSON for the requested profile ID.
func (s *CoreService) GetProfileOutboundJSON(profileID string) (string, error) {
	id := strings.TrimSpace(profileID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.profiles {
		if p.ID == id {
			if locked, reason := s.isSubExportLockedLocked(p.SubID); locked {
				return "", errors.New(reason)
			}
			if strings.TrimSpace(p.RawXrayJSON) != "" {
				var doc any
				if json.Unmarshal([]byte(p.RawXrayJSON), &doc) == nil {
					if b, err := json.MarshalIndent(doc, "", "  "); err == nil {
						return string(b), nil
					}
				}
				return p.RawXrayJSON, nil
			}
			if p.Outbound == nil {
				return "{}", nil
			}
			b, err := json.MarshalIndent(p.Outbound, "", "  ")
			if err != nil {
				return "", err
			}
			return string(b), nil
		}
	}
	return "", fmt.Errorf("profile %q not found", id)
}

// PreviewProfileFullSingBoxJSON builds and returns the complete sing-box 1.14 runtime JSON for inspection.
func (s *CoreService) PreviewProfileFullSingBoxJSON(profileID string) (string, error) {
	id := strings.TrimSpace(profileID)
	s.mu.RLock()
	var chosen *Profile
	for i := range s.profiles {
		if s.profiles[i].ID == id {
			if locked, reason := s.isSubExportLockedLocked(s.profiles[i].SubID); locked {
				s.mu.RUnlock()
				return "", errors.New(reason)
			}
			cp := s.profiles[i]
			chosen = &cp
			break
		}
	}
	settings := s.settings
	rs := s.ruleSet
	var tuning packet.TuningConfig
	if chosen != nil {
		tuning = s.effectivePacketTuningForProfileLocked(*chosen)
	} else {
		tuning = s.packetTuning
	}
	splitSt := s.splitState
	// Check if Multi-Hop entry hop belongs to a hide-server-ip=1 subscription (prevent hidden-IP leak via preview!)
	entryHidden := false
	if chosen != nil {
		eid := strings.TrimSpace(chosen.ChainEntryID)
		if eid == "" {
			eid = strings.TrimSpace(settings.DefaultChainEntryID)
		}
		if eid != "" && eid != chosen.ID {
			for _, pr := range s.profiles {
				if pr.ID == eid {
					if locked, _ := s.isSubExportLockedLocked(pr.SubID); locked {
						entryHidden = true
						break
					}
				}
			}
		}
	}
	s.mu.RUnlock()
	if chosen == nil {
		return "", fmt.Errorf("profile %q not found", id)
	}
	if entryHidden {
		return "", errors.New("просмотр полного конфига заблокирован: входной узел Multi-Hop принадлежит подписке со скрытым IP")
	}
	if RequiresXrayCore(*chosen) {
		b, err := BuildXrayConfigJSON(*chosen, 20808)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	dnsCopy, dnsErr := s.effectiveDNSForProfile(*chosen)
	if dnsErr != nil {
		s.ensureDNSManager()
		dnsCopy = s.dnsMgr.Config()
	}
	effEng, effProf, chainOb, chainTuning, _, subRoutingLocked, chainErr := s.resolveProfileRoutingAndChain(*chosen)
	if chainErr != nil {
		return "", chainErr
	}
	toggles := s.effectiveServiceToggles()
	effSplitMode := splitSt.Mode
	effSplitProcs := splitSt.Processes
	effTogglesPtr := &toggles
	if subRoutingLocked {
		effSplitMode = "off"
		effSplitProcs = nil
		effTogglesPtr = nil
	}
	blockWebRTC := settings.BlockWebRTCSTUN == nil || *settings.BlockWebRTCSTUN
	blockIPv6 := true
	if s.leakGuard != nil {
		blockIPv6 = s.leakGuard.Policy().BlockUntunneledIPv6
	}
	allowLAN := false
	if s.tunnelEng != nil {
		allowLAN = s.tunnelEng.Config().AllowLAN
	}
	raw, err := BuildSingBoxJSON(RuntimeConfig{
		Profile:                *chosen,
		Mode:                   settings.Mode,
		MixedPort:              settings.MixedPort,
		RuleSet:                rs,
		RoutingEngine:          effEng,
		ProtocolMode:           settings.ProtocolMode,
		DNSMode:                string(dnsCopy.Mode),
		CustomDNS:              dnsCopy.ResolvedEndpoint(),
		DNSConfig:              &dnsCopy,
		SplitMode:              effSplitMode,
		SplitProcs:             effSplitProcs,
		PacketTuning:           &tuning,
		ChainEntryOutbound:     chainOb,
		ChainEntryPacketTuning: chainTuning,
		SRSCacheDir:            s.srsCacheDir(),
		ServiceToggles:         effTogglesPtr,
		CustomRuleSets:       s.GetCustomRuleSets(),
		ActiveRoutingProfile: effProf,
		BlockWebRTCSTUN:      blockWebRTC,
		BlockIPv6:            blockIPv6,
		AllowLAN:             allowLAN,
		PreviewOnly:          true,
	})
	if err != nil {
		return "", err
	}
	return string(raw), nil
}

// SaveProfileOutboundJSON validates raw outbound JSON against sing-box 1.14's typed parser
// before updating and persisting the profile.
func (s *CoreService) SaveProfileOutboundJSON(profileID, rawJSON string) (Profile, error) {
	id := strings.TrimSpace(profileID)
	trimmed := strings.TrimSpace(rawJSON)
	if id == "" || trimmed == "" {
		return Profile{}, errors.New("empty profile id or json")
	}
	s.mu.RLock()
	for _, p := range s.profiles {
		if p.ID == id {
			if locked, reason := s.isSubExportLockedLocked(p.SubID); locked {
				s.mu.RUnlock()
				return Profile{}, errors.New(reason)
			}
			break
		}
	}
	s.mu.RUnlock()
	var ob map[string]any
	if err := json.Unmarshal([]byte(trimmed), &ob); err != nil {
		return Profile{}, fmt.Errorf("синтаксическая ошибка JSON: %w", err)
	}

	// Support full Xray JSON round-trip editing (when JSON contains an "outbounds" array)
	if _, hasObs := ob["outbounds"].([]any); hasObs {
		parsedFull, ok := parseFullXrayConfigProfile(ob, 0)
		if !ok {
			return Profile{}, errors.New("Xray JSON не содержит валидных прокси-выходов")
		}
		if !s.IsProtocolAllowedByProvider(parsedFull.Protocol) {
			return Profile{}, fmt.Errorf("протокол %q запрещен политикой провайдера", parsedFull.Protocol)
		}
		if _, err := buildHardenedFullXrayConfig(trimmed, 20899, "v-check", "v-pass", nil); err != nil {
			return Profile{}, fmt.Errorf("Xray отклонил конфиг: %w", err)
		}
		s.mu.Lock()
		var updated Profile
		found := false
		for i := range s.profiles {
			if s.profiles[i].ID == id {
				s.profiles[i].RawXrayJSON = trimmed
				s.profiles[i].Outbound = parsedFull.Outbound
				s.profiles[i].Protocol = parsedFull.Protocol
				if parsedFull.Address != "" {
					s.profiles[i].Address = parsedFull.Address
				}
				if parsedFull.Port > 0 {
					s.profiles[i].Port = parsedFull.Port
				}
				updated = s.profiles[i]
				found = true
				break
			}
		}
		if !found {
			s.mu.Unlock()
			return Profile{}, fmt.Errorf("profile %q not found", id)
		}
		wasRunning := s.runningProfileID == id && s.engine != nil && s.engine.Status().State == state.StateConnected
		s.saveToDiskLocked()
		s.mu.Unlock()
		if wasRunning {
			if rerr := s.reloadActiveProfile(); rerr != nil {
				return updated, rerr
			}
		}
		return updated, nil
	}

	typ, _ := ob["type"].(string)
	if strings.TrimSpace(typ) == "" {
		return Profile{}, errors.New("в JSON отсутствует обязательное поле \"type\"")
	}
	if !s.IsProtocolAllowedByProvider(typ) {
		return Profile{}, fmt.Errorf("протокол %q запрещен политикой провайдера", typ)
	}
	sanitizeSingBoxOutboundMap(ob)

	// Validate strictly via sing-box 1.14 ParseSingBoxOptions before mutating state
	probeProfile := Profile{
		ID:       id,
		Name:     "validate",
		Protocol: strings.ToLower(strings.TrimSpace(typ)),
		Outbound: ob,
	}
	rawFull, err := BuildSingBoxJSON(RuntimeConfig{
		Profile:   probeProfile,
		Mode:      "mixed",
		MixedPort: 20899,
		DNSMode:   "default",
	})
	if err != nil {
		return Profile{}, fmt.Errorf("ошибка сборки sing-box: %w", err)
	}
	if _, err := ParseSingBoxOptions(context.Background(), rawFull); err != nil {
		return Profile{}, fmt.Errorf("sing-box 1.14 отклонил конфиг: %w", err)
	}

	s.mu.Lock()
	var updated Profile
	found := false
	for i := range s.profiles {
		if s.profiles[i].ID == id {
			s.profiles[i].Outbound = ob
			s.profiles[i].RawXrayJSON = ""
			s.profiles[i].Protocol = strings.ToLower(strings.TrimSpace(typ))
			if srv, ok := ob["server"].(string); ok && srv != "" {
				s.profiles[i].Address = srv
			}
			if sp, ok := ob["server_port"].(float64); ok && sp > 0 {
				s.profiles[i].Port = int(sp)
			}
			updated = s.profiles[i]
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		return Profile{}, fmt.Errorf("profile %q not found", id)
	}
	wasActive := s.activeProfileID == id && s.engine != nil && s.engine.Status().State == state.StateConnected
	s.saveToDiskLocked()
	s.mu.Unlock()

	if wasActive {
		s.hotReloadIfConnected()
	}
	return updated, nil
}
