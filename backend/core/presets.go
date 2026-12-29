package core

import (
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"valtis-next/backend/automation"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
)

const MaxUserPresets = 10

// UserPreset stores a named snapshot of user UI appearance, filter layout, ping preferences,
// routing toggles, DNS, automation, and TSPU preferences.
// When applied to a subscription (or globally), owner-locked settings are STRICTLY preserved (never bypassed!).
type UserPreset struct {
	ID             string                        `json:"id"`
	Name           string                        `json:"name"`
	Description    string                        `json:"description,omitempty"`
	CreatedAt      int64                         `json:"createdAt"`
	Appearance     AppearanceSettings            `json:"appearance"`
	QuickPingMode  string                        `json:"quickPingMode,omitempty"`
	PingOrder      string                        `json:"pingOrder,omitempty"`
	RoutingProfile string                        `json:"routingProfile,omitempty"`
	ServiceToggles routing.ServiceRoutingToggles `json:"serviceToggles"`
	DNSMode        string                        `json:"dnsMode,omitempty"`
	CustomDNS      string                        `json:"customDns,omitempty"`
	TunnelMode     string                        `json:"tunnelMode,omitempty"`
	AutoConfig     automation.Config             `json:"autoConfig"`
	TSPU           *SubscriptionTSPUConfig       `json:"tspu,omitempty"`
}

// PresetApplyReport reports honestly which sections were applied and which were skipped due to key owner locks.
type PresetApplyReport struct {
	PresetName    string   `json:"presetName"`
	TargetScope   string   `json:"targetScope"` // "global" or subscription name
	Applied       []string `json:"applied"`
	SkippedLocked []string `json:"skippedLocked"`
	Failed        []string `json:"failed,omitempty"`
}

// migrateLegacyProfilesLocked automatically repairs pre-1.4.4 saved XHTTP profiles whose stored
// Outbound.transport.type was mislabeled as "httpupgrade" using strict URI query / JSON inspection
// (never guessing from display names!).
func (s *CoreService) migrateLegacyProfilesLocked() bool {
	changed := false
	for i := range s.profiles {
		p := &s.profiles[i]
		if p.Outbound == nil {
			continue
		}
		tr, ok := p.Outbound["transport"].(map[string]any)
		if !ok || tr == nil {
			continue
		}
		curType := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", tr["type"])))
		if curType != "httpupgrade" {
			continue
		}
		isXHTTP := false
		if strings.TrimSpace(p.RawURI) != "" {
			if u, err := url.Parse(strings.TrimSpace(p.RawURI)); err == nil && u != nil {
				netType := strings.ToLower(strings.TrimSpace(u.Query().Get("type")))
				if netType == "xhttp" || netType == "splithttp" {
					isXHTTP = true
				}
			}
		}
		if !isXHTTP && strings.TrimSpace(p.RawXrayJSON) != "" {
			xjLow := strings.ToLower(p.RawXrayJSON)
			if strings.Contains(xjLow, `"xhttpsettings"`) || strings.Contains(xjLow, `"network":"xhttp"`) || strings.Contains(xjLow, `"network": "xhttp"`) {
				isXHTTP = true
			}
		}
		if isXHTTP {
			tr["type"] = "xhttp"
			changed = true
		}
	}
	return changed
}

// GetUserPresets returns all saved named user customization & configuration presets.
func (s *CoreService) GetUserPresets() []UserPreset {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]UserPreset, len(s.userPresets))
	copy(out, s.userPresets)
	return out
}

// SaveUserPreset captures current UI appearance, filters, ping, routing, DNS, automation, and TSPU
// into a named preset (up to MaxUserPresets = 10) persisted in DPAPI storage.
func (s *CoreService) SaveUserPreset(name, description string) ([]UserPreset, error) {
	cleanName := strings.TrimSpace(name)
	cleanName = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, cleanName)
	if cleanName == "" {
		return s.GetUserPresets(), errors.New("presets: укажите название пресета")
	}
	if runes := []rune(cleanName); len(runes) > 40 {
		cleanName = string(runes[:40])
	}
	cleanDesc := strings.TrimSpace(description)
	if runes := []rune(cleanDesc); len(runes) > 120 {
		cleanDesc = string(runes[:120])
	}

	app := s.GetAppearanceSettings()
	pCfg := s.GetProbeSettings()
	rtSnap := s.GetRoutingState()
	toggles := s.effectiveServiceToggles()
	autoCfg := s.GetAutomationConfig()
	dnsCfg := s.GetDNSConfig()
	tunMode := string(s.GetTunnelStatus().Config.Mode)
	if tunMode == "" {
		tunMode = s.GetSettings().Mode
	}

	sum := sha1.Sum([]byte(strings.ToLower(cleanName)))
	id := "preset-" + hex.EncodeToString(sum[:5])

	s.mu.Lock()
	var tspuCopy *SubscriptionTSPUConfig
	activeSubID := ""
	for _, p := range s.profiles {
		if p.ID == s.activeProfileID {
			activeSubID = p.SubID
			break
		}
	}
	for _, sub := range s.subscriptions {
		if sub.ID == activeSubID && sub.TSPU != nil && sub.TSPU.Enabled {
			cp := *sub.TSPU
			tspuCopy = &cp
			break
		}
	}

	preset := UserPreset{
		ID:             id,
		Name:           cleanName,
		Description:    cleanDesc,
		CreatedAt:      time.Now().Unix(),
		Appearance:     app,
		QuickPingMode:  string(pCfg.QuickPingMode),
		PingOrder:      string(pCfg.PingOrder),
		RoutingProfile: string(rtSnap.ActiveProfile),
		ServiceToggles: toggles,
		DNSMode:        string(dnsCfg.Mode),
		CustomDNS:      dnsCfg.CustomURL,
		TunnelMode:     tunMode,
		AutoConfig:     autoCfg,
		TSPU:           tspuCopy,
	}

	replaced := false
	for i := range s.userPresets {
		if s.userPresets[i].ID == id || strings.EqualFold(s.userPresets[i].Name, cleanName) {
			preset.ID = s.userPresets[i].ID
			s.userPresets[i] = preset
			replaced = true
			break
		}
	}
	if !replaced {
		if len(s.userPresets) >= MaxUserPresets {
			s.mu.Unlock()
			return s.GetUserPresets(), fmt.Errorf("presets: максимум %d сохраненных пресетов (удалите старый)", MaxUserPresets)
		}
		s.userPresets = append(s.userPresets, preset)
	}
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetUserPresets(), nil
}

// DeleteUserPreset removes a saved named preset from DPAPI storage.
func (s *CoreService) DeleteUserPreset(id string) ([]UserPreset, error) {
	s.mu.Lock()
	kept := make([]UserPreset, 0, len(s.userPresets))
	found := false
	for _, p := range s.userPresets {
		if p.ID == id {
			found = true
			continue
		}
		kept = append(kept, p)
	}
	if found {
		s.userPresets = kept
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return s.GetUserPresets(), errors.New("presets: пресет не найден")
	}
	return s.GetUserPresets(), nil
}

// ApplyUserPreset applies a saved preset globally OR to a specific subscription (`targetSubID`),
// strictly skipping every section locked by the subscription owner and reporting exactly what was applied vs locked.
func (s *CoreService) ApplyUserPreset(id, targetSubID string) (PresetApplyReport, error) {
	s.mu.RLock()
	var preset *UserPreset
	for i := range s.userPresets {
		if s.userPresets[i].ID == id {
			cp := s.userPresets[i]
			preset = &cp
			break
		}
	}
	var targetSub *Subscription
	if strings.TrimSpace(targetSubID) != "" {
		for i := range s.subscriptions {
			if s.subscriptions[i].ID == targetSubID {
				cp := s.subscriptions[i]
				targetSub = &cp
				break
			}
		}
	}
	s.mu.RUnlock()

	if preset == nil {
		return PresetApplyReport{}, errors.New("presets: пресет не найден")
	}
	if strings.TrimSpace(targetSubID) != "" && targetSub == nil {
		return PresetApplyReport{}, errors.New("presets: выбранная подписка не найдена")
	}

	rep := PresetApplyReport{
		PresetName:  preset.Name,
		TargetScope: "Глобально (весь клиент)",
	}
	if targetSub != nil {
		rep.TargetScope = targetSub.Name
	}

	// 1. UI Appearance (accent, density, font, 2D/3D map, expiry style, protocol filter chips): always client-local & allowed!
	s.UpdateAppearanceSettings(preset.Appearance)
	rep.Applied = append(rep.Applied, "Оформление, карта 2D/3D, срок действия и фильтры протоколов")

	// 2. Per-Subscription scoped application: atomically re-reads subscription & current owner locks under ONE s.mu.Lock()!
	if strings.TrimSpace(targetSubID) != "" {
		s.mu.Lock()
		var subPtr *Subscription
		for i := range s.subscriptions {
			if s.subscriptions[i].ID == targetSubID {
				subPtr = &s.subscriptions[i]
				break
			}
		}
		if subPtr == nil {
			s.mu.Unlock()
			return PresetApplyReport{}, errors.New("presets: выбранная подписка не найдена")
		}
		rep.TargetScope = subPtr.Name
		op := subPtr.OwnerPolicy
		pol := SubscriptionPolicy{}
		if subPtr.Policy != nil {
			pol = *subPtr.Policy
		}

		if op != nil && op.LockPing {
			rep.SkippedLocked = append(rep.SkippedLocked, "Режим пинга (запрещен владельцем ключа)")
		} else if preset.QuickPingMode != "" {
			pol.PingMode = string(probe.NormalizeQuickPingMode(preset.QuickPingMode))
			pol.PingUserTouched = true
			rep.Applied = append(rep.Applied, "Режим пинга ("+pol.PingMode+")")
		}

		if op != nil && op.LockRouting {
			rep.SkippedLocked = append(rep.SkippedLocked, "Маршрутизация (запрещена владельцем ключа)")
		} else if preset.RoutingProfile != "" {
			pol.RoutingProfile = preset.RoutingProfile
			pol.RoutingUserTouched = true
			rep.Applied = append(rep.Applied, "Маршрутизация ("+preset.RoutingProfile+")")
		}

		if op != nil && op.LockDNS {
			rep.SkippedLocked = append(rep.SkippedLocked, "DNS (запрещен владельцем ключа)")
		} else if preset.DNSMode != "" {
			pol.DNSMode = preset.DNSMode
			if preset.CustomDNS != "" {
				pol.CustomDNS = preset.CustomDNS
			}
			pol.DNSUserTouched = true
			rep.Applied = append(rep.Applied, "DNS ("+preset.DNSMode+")")
		}

		if op != nil && op.LockTunnel {
			rep.SkippedLocked = append(rep.SkippedLocked, "Режим туннеля (запрещен владельцем ключа)")
		} else if preset.TunnelMode != "" {
			pol.TunnelMode = preset.TunnelMode
			pol.TunnelUserTouched = true
			rep.Applied = append(rep.Applied, "Режим туннеля ("+preset.TunnelMode+")")
		}

		if op != nil && op.LockAutoRefresh {
			rep.SkippedLocked = append(rep.SkippedLocked, "Автообновление подписки (запрещено владельцем ключа)")
		} else {
			en := preset.AutoConfig.SubAutoUpdate
			pol.AutoUpdateEnabled = &en
			pol.UpdateIntervalHours = preset.AutoConfig.SubIntervalHours
			pol.AutoUserTouched = true
			rep.Applied = append(rep.Applied, "Автообновление подписки")
		}

		if subPtr.LockTSPU {
			rep.SkippedLocked = append(rep.SkippedLocked, "Защита ТСПУ 16 КБ (запрещена владельцем ключа)")
		} else if preset.TSPU != nil {
			cp := *preset.TSPU
			cp.Normalize()
			subPtr.TSPU = &cp
			subPtr.TSPUUserTouched = true
			rep.Applied = append(rep.Applied, "Настройки ТСПУ 16 КБ")
		}

		cpPol := pol
		subPtr.Policy = &cpPol
		isActiveSub := false
		for _, p := range s.profiles {
			if p.ID == s.activeProfileID && p.SubID == subPtr.ID {
				isActiveSub = true
				break
			}
		}
		s.saveToDiskLocked()
		s.mu.Unlock()

		// Only hot-reload active VPN when the modified subscription is actually active!
		if isActiveSub {
			s.hotReloadIfConnected()
		}
		return rep, nil
	}

	// 3. Global application (respects provider locks & never bypasses locked routing!)
	pSettings := s.GetProbeSettings()
	if preset.QuickPingMode != "" {
		pSettings.QuickPingMode = probe.NormalizeQuickPingMode(preset.QuickPingMode)
	}
	if preset.PingOrder != "" {
		pSettings.PingOrder = probe.NormalizePingOrder(preset.PingOrder)
	}
	s.UpdateProbeSettings(pSettings)
	rep.Applied = append(rep.Applied, "Режим и порядок пинг-теста")

	isPolicyLockErr := func(err error) bool {
		if err == nil {
			return false
		}
		low := strings.ToLower(err.Error())
		return strings.Contains(low, "locked") || strings.Contains(low, "заблокирован") ||
			strings.Contains(low, "запретил") || strings.Contains(low, "владельцем") ||
			strings.Contains(low, "анонимности")
	}

	rtLocked := s.GetRoutingState().Locked
	if rtLocked {
		rep.SkippedLocked = append(rep.SkippedLocked, "Маршрутизация и правила сервисов (заблокированы политикой)")
	} else {
		if preset.RoutingProfile != "" {
			if _, err := s.SetRoutingProfile(preset.RoutingProfile); err != nil {
				if isPolicyLockErr(err) {
					rep.SkippedLocked = append(rep.SkippedLocked, "Профиль маршрутизации ("+err.Error()+")")
				} else {
					rep.Failed = append(rep.Failed, "Профиль маршрутизации: "+err.Error())
				}
			} else {
				rep.Applied = append(rep.Applied, "Маршрутизация ("+preset.RoutingProfile+")")
			}
		}
		if _, err := s.SetServiceRoutingToggles(preset.ServiceToggles); err != nil {
			if isPolicyLockErr(err) {
				rep.SkippedLocked = append(rep.SkippedLocked, "Правила сервисов ("+err.Error()+")")
			} else {
				rep.Failed = append(rep.Failed, "Правила сервисов: "+err.Error())
			}
		} else {
			rep.Applied = append(rep.Applied, "Правила сервисов (YouTube / AI / RU / Ads)")
		}
	}

	if preset.DNSMode != "" {
		dc := s.GetDNSConfig()
		dc.Mode = dnsconfig.Mode(preset.DNSMode)
		if preset.CustomDNS != "" {
			dc.CustomURL = preset.CustomDNS
		}
		if _, err := s.UpdateDNSConfig(dc); err != nil {
			if isPolicyLockErr(err) {
				rep.SkippedLocked = append(rep.SkippedLocked, "DNS ("+err.Error()+")")
			} else {
				rep.Failed = append(rep.Failed, "DNS: "+err.Error())
			}
		} else {
			rep.Applied = append(rep.Applied, "DNS ("+preset.DNSMode+")")
		}
	}

	if preset.TunnelMode != "" {
		if _, err := s.SetTunnelMode(preset.TunnelMode); err != nil {
			if isPolicyLockErr(err) {
				rep.SkippedLocked = append(rep.SkippedLocked, "Режим туннеля ("+err.Error()+")")
			} else {
				rep.Failed = append(rep.Failed, "Режим туннеля: "+err.Error())
			}
		} else {
			rep.Applied = append(rep.Applied, "Режим туннеля ("+preset.TunnelMode+")")
		}
	}

	if preset.TSPU != nil {
		activeSubID := s.activeSubscriptionID()
		if activeSubID != "" {
			if _, err := s.UpdateSubscriptionTSPU(activeSubID, *preset.TSPU); err != nil {
				if isPolicyLockErr(err) {
					rep.SkippedLocked = append(rep.SkippedLocked, "Защита ТСПУ 16 КБ ("+err.Error()+")")
				} else {
					rep.Failed = append(rep.Failed, "Защита ТСПУ 16 КБ: "+err.Error())
				}
			} else {
				rep.Applied = append(rep.Applied, "Настройки ТСПУ 16 КБ")
			}
		}
	}

	if _, err := s.UpdateAutomationConfig(preset.AutoConfig); err != nil {
		if isPolicyLockErr(err) {
			rep.SkippedLocked = append(rep.SkippedLocked, "Автоматизация ("+err.Error()+")")
		} else {
			rep.Failed = append(rep.Failed, "Автоматизация: "+err.Error())
		}
	} else {
		rep.Applied = append(rep.Applied, "Автозапуск, фоновое обновление и авто-пинг")
	}

	// Note: any individual subscription's OwnerPolicy / LockTSPU / HideServerIP STILL overrides global defaults at runtime!
	s.mu.RLock()
	for _, sub := range s.subscriptions {
		if sub.LockTSPU || sub.HideServerIP || (sub.OwnerPolicy != nil && (sub.OwnerPolicy.LockPing || sub.OwnerPolicy.LockRouting || sub.OwnerPolicy.LockDNS || sub.OwnerPolicy.LockTunnel || sub.OwnerPolicy.LockExport || sub.OwnerPolicy.LockCustomization || sub.OwnerPolicy.LockAutoSwitch || sub.OwnerPolicy.LockSplitTunneling || sub.OwnerPolicy.LockSpeedTest || len(sub.OwnerPolicy.AllowedProtocols) > 0)) {
			rep.SkippedLocked = append(rep.SkippedLocked, fmt.Sprintf("Ограничения владельца в «%s» сохранены", sub.Name))
		}
	}
	s.mu.RUnlock()

	return rep, nil
}
