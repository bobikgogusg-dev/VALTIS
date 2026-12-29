package core

import (
	"regexp"
	"strings"

	"valtis-next/backend/autoswitch"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
)

// ProfileAnonymityCheck explains whether a profile is safe to use in Maximum Anonymity Mode
// (zero IP / home-region / domestic-hop leaks) and provides an honest Russian reason if blocked.
type ProfileAnonymityCheck struct {
	Allowed bool   `json:"allowed"`
	Code    string `json:"code,omitempty"`   // "" | "auto_mode_blocked" | "domestic_exit" | "domestic_bridge_whitelist" | "unencrypted_or_direct"
	Reason  string `json:"reason,omitempty"` // Human-readable explanation for UI tooltip & errors
}

var (
	maxAnonAutoRe     = regexp.MustCompile(`(?i)(?:^|[^a-zа-яё0-9])(авто|auto|автовыбор|balancer|баланс|smart\s*auto|best\s*auto)(?:[^a-zа-яё0-9]|$)`)
	maxAnonBridgeRe   = regexp.MustCompile(`(?i)(через\s*рф|ру[\s\-·]*мост|ru[\s\-·]*bridge|бел(?:ые|ых|ым|ый)\s+спис(?:ки|ков|кам|ок)|whitelist|мобильн|cellular|(?:^|[^a-zа-яё0-9])(lte\d*|лте\d*|4g\+?|5g\+?)(?:[^a-zа-яё0-9]|$))`)
	maxAnonDomesticRe = regexp.MustCompile(`(?i)(?:^|[^a-zа-яё0-9])(россия|russia|москва|moscow|спб|санкт[\s\-]*петербург|питер|екатеринбург|новосибирск|казань|direct|прямой\s*выход|без\s*vpn|локальный)(?:[^a-zа-яё0-9]|$)`)
)

// IsAutoBalancerProfile detects auto-selection / balancer / multi-node selector profiles
// that dynamically choose routes outside explicit single-node user control.
func IsAutoBalancerProfile(p Profile) bool {
	if maxAnonAutoRe.MatchString(p.Name) {
		return true
	}
	if p.Outbound != nil {
		typ := strings.ToLower(strings.TrimSpace(asJSONString(p.Outbound["type"])))
		if typ == "urltest" || typ == "selector" {
			return true
		}
	}
	if strings.TrimSpace(p.RawXrayJSON) != "" {
		low := strings.ToLower(p.RawXrayJSON)
		if strings.Contains(low, `"balancers"`) && strings.Contains(low, `"observatory"`) {
			return true
		}
	}
	return false
}

// EvaluateProfileForMaxAnonymity strictly audits whether a profile hides the user's real IP and home region.
// In Maximum Anonymity Mode:
//   - ALL Auto / Balancer profiles are blocked (no uncontrolled automatic route switching).
//   - Direct, unencrypted (plain HTTP/SOCKS), and loopback/LAN targets are blocked.
//   - Domestic RU exits (country RU / Russia / Moscow / Direct) are blocked.
//   - Domestic RU-bridges, Whitelist/LTE relays are blocked (entry hop sees home IP in domestic jurisdiction).
//   - Clean direct encrypted foreign exits (VLESS/REALITY, Trojan, Aegis, AnyTLS, HY2, TUIC, WG, VMess, SS) stay allowed.
func EvaluateProfileForMaxAnonymity(p Profile) ProfileAnonymityCheck {
	if IsAutoBalancerProfile(p) {
		return ProfileAnonymityCheck{
			Allowed: false,
			Code:    "auto_mode_blocked",
			Reason:  "Авто-режимы и балансировщики заблокированы в режиме Максимальной анонимности (возможен скрытый выбор небезопасного маршрута).",
		}
	}

	proto := strings.ToLower(strings.TrimSpace(p.Protocol))
	if proto == "" || proto == "direct" || proto == "block" || proto == "freedom" || proto == "socks" || proto == "socks5" || proto == "http" {
		return ProfileAnonymityCheck{
			Allowed: false,
			Code:    "unencrypted_or_direct",
			Reason:  "Прямой или незашифрованный прокси (" + strings.ToUpper(proto) + ") не скрывает трафик и заблокирован в режиме Максимальной анонимности.",
		}
	}
	if p.Outbound != nil {
		typ := strings.ToLower(strings.TrimSpace(asJSONString(p.Outbound["type"])))
		if typ == "direct" || typ == "block" || typ == "socks" || typ == "http" {
			return ProfileAnonymityCheck{
				Allowed: false,
				Code:    "unencrypted_or_direct",
				Reason:  "Прямой или незашифрованный выход (" + typ + ") заблокирован в режиме Максимальной анонимности.",
			}
		}
	}
	if strings.TrimSpace(p.Address) != "" {
		if hk := probe.ClassifyHost(p.Address); hk == probe.HostKindLoopback || hk == probe.HostKindLAN {
			return ProfileAnonymityCheck{
				Allowed: false,
				Code:    "unencrypted_or_direct",
				Reason:  "Локальный/приватный адрес сервера не скрывает ваш реальный IP в интернете.",
			}
		}
	}

	// Domestic RU-bridge / whitelist / LTE relays touch domestic entry infrastructure
	if autoswitch.IsLTELocationName(p.Name) || maxAnonBridgeRe.MatchString(p.Name) {
		return ProfileAnonymityCheck{
			Allowed: false,
			Code:    "domestic_bridge_whitelist",
			Reason:  "Локация идет через РФ-мост / белые списки (LTE): заблокировано в режиме Максимальной анонимности для исключения домашней юрисдикции.",
		}
	}

	country := strings.ToUpper(strings.TrimSpace(p.Country))
	if country == "RU" || maxAnonDomesticRe.MatchString(p.Name) {
		return ProfileAnonymityCheck{
			Allowed: false,
			Code:    "domestic_exit",
			Reason:  "Выход в РФ / домашнем регионе не скрывает ваше местоположение: заблокировано в режиме Максимальной анонимности.",
		}
	}

	return ProfileAnonymityCheck{Allowed: true}
}

// GetProfileAnonymityMap evaluates all stored profiles against Maximum Anonymity criteria
// (uses raw unredacted profile attributes internally so hide-server-ip subscriptions are classified accurately).
func (s *CoreService) GetProfileAnonymityMap() map[string]ProfileAnonymityCheck {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]ProfileAnonymityCheck, len(s.profiles))
	for _, p := range s.profiles {
		out[p.ID] = EvaluateProfileForMaxAnonymity(p)
	}
	return out
}

// isMaxAnonymityActiveLocked returns true when PrivacyMode == "maximum".
func (s *CoreService) isMaxAnonymityActiveLocked() bool {
	return strings.EqualFold(strings.TrimSpace(s.settings.PrivacyMode), "maximum")
}

// IsMaxAnonymityActive reports whether Maximum Anonymity Mode is currently active.
func (s *CoreService) IsMaxAnonymityActive() bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.isMaxAnonymityActiveLocked()
}

// SetPrivacyMode toggles between "standard" and "maximum" anonymity modes cleanly.
// Enabling "maximum" activates full zero-leak hardening and disconnects if the running node is unsafe;
// switching back to "standard" immediately lifts local anonymity restrictions.
func (s *CoreService) SetPrivacyMode(mode string) (MaxPrivacySummary, error) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "maximum" {
		summary, err := s.ApplyMaximumPrivacyPreset()
		if err != nil {
			return summary, err
		}
		var blockedCnt, totalCnt int
		needStopRunning := false
		var runningName string
		s.mu.Lock()
		totalCnt = len(s.profiles)
		for _, p := range s.profiles {
			chk := EvaluateProfileForMaxAnonymity(p)
			if !chk.Allowed {
				blockedCnt++
				if p.ID == s.runningProfileID {
					needStopRunning = true
					runningName = p.Name
				}
			}
		}
		// Move active selection away from a blocked profile to the first safe encrypted foreign exit
		if s.activeProfileID != "" {
			for _, p := range s.profiles {
				if p.ID == s.activeProfileID && !EvaluateProfileForMaxAnonymity(p).Allowed {
					for _, cand := range s.profiles {
						if EvaluateProfileForMaxAnonymity(cand).Allowed {
							s.activeProfileID = cand.ID
							break
						}
					}
					break
				}
			}
		}
		s.saveToDiskLocked()
		s.mu.Unlock()

		if needStopRunning && s.engine != nil && s.engine.Status().State == "CONNECTED" {
			_ = s.Stop()
			s.NotifyUser("warning", "Сессия остановлена (Макс. анонимность)",
				"Локация «"+runningName+"» не соответствует режиму Максимальной анонимности. Выберите незаблокированную зарубежную локацию или верните Стандартный режим в Настройках -> Безопасность.")
		}
		summary.BlockedLocations = blockedCnt
		summary.TotalLocations = totalCnt
		return summary, nil
	}

	// Switch cleanly back to "standard" mode and restore pre-MaxAnon Kill Switch, routing, DNS, and Split settings.
	s.ensureRoutingEngine()
	s.ensureDNSManager()
	s.mu.Lock()
	s.settings.PrivacyMode = "standard"
	snap := s.settings.MaxAnonSnapshot
	s.settings.MaxAnonSnapshot = nil
	if snap != nil {
		s.settings.KillSwitch = snap.KillSwitch
		if s.settings.ServiceToggles != nil {
			cp := *s.settings.ServiceToggles
			cp.RUDirect = snap.RUDirect
			s.settings.ServiceToggles = &cp
		}
		if snap.SplitMode != "" {
			s.splitState = SplitTunnelState{
				Mode:      snap.SplitMode,
				Processes: append([]string(nil), snap.SplitProcesses...),
				Locked:    s.splitState.Locked,
			}
			s.settings.SplitProcesses = append([]string(nil), snap.SplitProcesses...)
		}
	} else {
		// Safe fallback when upgrading from a pre-snapshot MaxAnon session: do not leave Kill Switch permanently stuck!
		s.settings.KillSwitch = false
	}
	s.mu.Unlock()

	if snap != nil {
		if snap.RoutingProfile != "" {
			_ = s.routingEng.SetProfile(routing.ProfileID(snap.RoutingProfile))
		}
		if snap.DNSMode != "" {
			dc := s.dnsMgr.Config()
			dc.Mode = dnsconfig.Mode(snap.DNSMode)
			dc.CustomURL = snap.CustomDNS
			dc.RUDirectDNS = snap.RUDirectDNS
			_, _ = s.dnsMgr.Update(dc)
		}
	} else {
		_ = s.routingEng.SetProfile(routing.ProfileSmart)
	}

	s.mu.Lock()
	s.ruleSet = s.routingEng.ActiveRuleSet()
	s.settings.DNSMode = string(s.dnsMgr.Config().Mode)
	s.settings.CustomDNS = s.dnsMgr.Config().ResolvedEndpoint()
	s.saveToDiskLocked()
	tMode := s.settings.Mode
	ks := s.settings.KillSwitch
	dnsMode := s.settings.DNSMode
	s.mu.Unlock()

	s.hotReloadIfConnected()
	return MaxPrivacySummary{
		Enabled:         false,
		TunnelMode:      tMode,
		KillSwitch:      ks,
		RoutingProfile:  string(s.routingEng.ActiveProfileID()),
		DNSMode:         dnsMode,
		SendHWID:        true,
		BlockWebRTCSTUN: s.settings.BlockWebRTCSTUN == nil || *s.settings.BlockWebRTCSTUN,
		BlockIPv6:       true,
		SplitMode:       s.GetSplitTunnel().Mode,
		Summary:         "Стандартный режим восстановлен: прежние настройки Kill Switch, маршрутизации, DNS и все локации снова доступны.",
	}, nil
}
