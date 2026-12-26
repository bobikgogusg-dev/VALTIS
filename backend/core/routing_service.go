package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"valtis-next/backend/routing"
)

// SRSSyncSnapshot reports local sing-box .srs rule-set cache state and 1-click ServiceRoutingToggles.
type SRSSyncSnapshot struct {
	CacheDir string                        `json:"cacheDir"`
	Entries  []routing.SRSEntry            `json:"entries"`
	Toggles  routing.ServiceRoutingToggles `json:"toggles"`
}

// RoutingSnapshot exposes active routing preset, provider lock, user rules, and geo DB status to React.
type RoutingSnapshot struct {
	ActiveProfile routing.ProfileID        `json:"activeProfile"`
	Locked        bool                     `json:"locked"`
	Profiles      []routing.RoutingProfile `json:"profiles"`
	UserRules     []routing.Rule           `json:"userRules"`
	CacheSize     int                      `json:"cacheSize"`
	GeositePath   string                   `json:"geositePath"`
	GeoIPPath     string                   `json:"geoipPath"`
}

func (s *CoreService) ensureRoutingEngine() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.routingEng == nil {
		rulesPath := ""
		if s.storagePath != "" {
			rulesPath = filepath.Join(filepath.Dir(s.storagePath), "user-rules.json")
		}
		s.routingEng = routing.NewEngine(rulesPath)
		if s.loadedRoutingProfile != "" {
			_ = s.routingEng.SetProfile(routing.ProfileID(s.loadedRoutingProfile))
		}
		s.ruleSet = s.routingEng.ActiveRuleSet()
	}
}

// GetRoutingState returns the authoritative Smart Routing snapshot.
func (s *CoreService) GetRoutingState() RoutingSnapshot {
	s.ensureRoutingEngine()
	gs, gi, _ := s.routingEng.Geo().Status()
	return RoutingSnapshot{
		ActiveProfile: s.routingEng.ActiveProfileID(),
		Locked:        s.routingEng.IsProfileLocked(),
		Profiles:      s.routingEng.Profiles(),
		UserRules:     s.routingEng.UserRules(),
		CacheSize:     s.routingEng.CacheSize(),
		GeositePath:   gs,
		GeoIPPath:     gi,
	}
}

// SetRoutingProfile switches routing preset (Global / Direct / RU Direct / Smart / Custom / provider)
// and hot-reloads sing-box without restarting the app.
func (s *CoreService) SetRoutingProfile(profileID string) (RoutingSnapshot, error) {
	s.ensureRoutingEngine()
	if err := s.routingEng.SetProfile(routing.ProfileID(strings.TrimSpace(profileID))); err != nil {
		return s.GetRoutingState(), err
	}
	s.mu.Lock()
	s.ruleSet = s.routingEng.ActiveRuleSet()
	s.saveToDiskLocked()
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return s.GetRoutingState(), nil
}

// SaveUserRoutingRules validates, persists user-rules.json, and hot-reloads sing-box.
func (s *CoreService) SaveUserRoutingRules(rules []routing.Rule) (RoutingSnapshot, error) {
	s.ensureRoutingEngine()
	if err := s.routingEng.SetUserRules(rules); err != nil {
		return s.GetRoutingState(), err
	}
	s.mu.Lock()
	s.ruleSet = s.routingEng.ActiveRuleSet()
	s.saveToDiskLocked()
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return s.GetRoutingState(), nil
}

// EvaluateRoute tests a domain/IP/process/port against the live Smart Routing Engine (with LRU cache).
func (s *CoreService) EvaluateRoute(domain, ip, process string, port int) routing.Decision {
	s.ensureRoutingEngine()
	return s.routingEng.Evaluate(context.Background(), routing.Packet{
		Domain:  domain,
		IP:      ip,
		Process: process,
		Port:    port,
	})
}

// SyncGeoDatabases downloads and caches Loyalsoldier geosite.dat + geoip.dat locally.
func (s *CoreService) SyncGeoDatabases() (RoutingSnapshot, error) {
	s.ensureRoutingEngine()
	cacheDir := "."
	s.mu.RLock()
	if s.storagePath != "" {
		cacheDir = filepath.Join(filepath.Dir(s.storagePath), "geo")
	}
	s.mu.RUnlock()
	err := s.routingEng.Geo().SyncDatFiles(context.Background(), cacheDir, "", "")
	return s.GetRoutingState(), err
}

func (s *CoreService) hotReloadIfConnected() {
	_ = s.reloadActiveProfile()
}

func (s *CoreService) srsCacheDir() string {
	s.mu.RLock()
	sp := s.storagePath
	s.mu.RUnlock()
	if sp != "" {
		return filepath.Join(filepath.Dir(sp), "rulesets")
	}
	if la := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); la != "" {
		return filepath.Join(la, "VALTIS_NEXT", "rulesets")
	}
	return filepath.Join(os.TempDir(), "valtis_rulesets")
}

func (s *CoreService) effectiveServiceToggles() routing.ServiceRoutingToggles {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.settings.ServiceToggles != nil {
		return *s.settings.ServiceToggles
	}
	return routing.DefaultServiceRoutingToggles()
}

// GetRuleSetSnapshot returns local binary .srs rule-set cache status and active 1-click service toggles.
func (s *CoreService) GetRuleSetSnapshot() SRSSyncSnapshot {
	dir := s.srsCacheDir()
	return SRSSyncSnapshot{
		CacheDir: dir,
		Entries:  routing.InspectRuleSets(dir),
		Toggles:  s.effectiveServiceToggles(),
	}
}

// SyncSingBoxRuleSets downloads official SagerNet binary .srs rule-sets into %LOCALAPPDATA%\VALTIS_NEXT\rulesets.
func (s *CoreService) SyncSingBoxRuleSets() (SRSSyncSnapshot, error) {
	dir := s.srsCacheDir()
	entries, err := routing.SyncRuleSets(context.Background(), dir, nil)
	snap := SRSSyncSnapshot{
		CacheDir: dir,
		Entries:  entries,
		Toggles:  s.effectiveServiceToggles(),
	}
	if err == nil {
		s.hotReloadIfConnected()
	}
	return snap, err
}

// SetServiceRoutingToggles updates 1-click YouTube/Discord/ChatGPT/Telegram/RU/Ads routing toggles and hot-reloads sing-box.
func (s *CoreService) SetServiceRoutingToggles(toggles routing.ServiceRoutingToggles) (SRSSyncSnapshot, error) {
	s.mu.Lock()
	cp := toggles
	s.settings.ServiceToggles = &cp
	s.saveToDiskLocked()
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return s.GetRuleSetSnapshot(), nil
}

func (s *CoreService) customRuleSetsDir() string {
	return filepath.Join(s.srsCacheDir(), "custom")
}

// GetCustomRuleSets returns all user/provider imported GitHub, HTTPS, Happ, and custom routing rule-sets.
func (s *CoreService) GetCustomRuleSets() []routing.CustomRuleSet {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]routing.CustomRuleSet, len(s.customRuleSets))
	copy(out, s.customRuleSets)
	return out
}

// GetCustomRuleSetPresets returns curated 1-click GitHub routing rule-sets (.srs / AntiFilter).
func (s *CoreService) GetCustomRuleSetPresets() []routing.CustomRuleSetPreset {
	return routing.CustomRuleSetPresets()
}

// ImportCustomRuleSet downloads/parses a custom routing pack from a GitHub URL, custom HTTPS URL,
// Happ routing deep link (`happ://routing/onadd/...`), sing-box `.srs`/`.json`, or pasted domain/IP list.
func (s *CoreService) ImportCustomRuleSet(rawInput, name, action string) ([]routing.CustomRuleSet, error) {
	return s.importCustomRuleSetInternal(rawInput, name, action, "", true, false)
}

func (s *CoreService) importCustomRuleSetInternal(rawInput, name, action, subID string, defaultEnabled, skipReload bool) ([]routing.CustomRuleSet, error) {
	proxyURL := s.activeLocalSubscriptionProxyURL()
	crs, err := routing.FetchAndCompileCustomRuleSet(
		context.Background(),
		rawInput,
		name,
		routing.Action(action),
		s.customRuleSetsDir(),
		proxyURL,
	)
	if err != nil {
		return s.GetCustomRuleSets(), err
	}
	crs.SubID = strings.TrimSpace(subID)
	if crs.SubID != "" {
		crs.Source = "subscription"
	}
	crs.Enabled = defaultEnabled

	s.mu.Lock()
	prevSnapshot := append([]routing.CustomRuleSet(nil), s.customRuleSets...)
	replaced := false
	for i := range s.customRuleSets {
		if s.customRuleSets[i].ID == crs.ID && s.customRuleSets[i].SubID == crs.SubID {
			crs.Enabled = s.customRuleSets[i].Enabled
			s.customRuleSets[i] = crs
			replaced = true
			break
		}
	}
	if !replaced {
		if len(s.customRuleSets) >= routing.MaxCustomRuleSets {
			s.mu.Unlock()
			return s.GetCustomRuleSets(), fmt.Errorf("routing: достигнут лимит пользовательских списков правил (%d)", routing.MaxCustomRuleSets)
		}
		s.customRuleSets = append(s.customRuleSets, crs)
	}
	s.saveToDiskLocked()
	s.mu.Unlock()

	if !skipReload {
		if rerr := s.reloadActiveProfile(); rerr != nil {
			// Roll back metadata so a failed reload never leaves broken rules active!
			s.mu.Lock()
			s.customRuleSets = prevSnapshot
			s.saveToDiskLocked()
			s.mu.Unlock()
			return s.GetCustomRuleSets(), fmt.Errorf("routing: не удалось применить правила в активном туннеле: %w", rerr)
		}
	}
	if s.engine != nil {
		s.engine.AppendLog("INFO", fmt.Sprintf("[ROUTING] Импортирован список правил %q (%s, правил: %d, вкл: %v)", crs.Name, crs.Format, crs.RuleCount, crs.Enabled))
	}
	return s.GetCustomRuleSets(), nil
}

// ToggleCustomRuleSet enables or disables an imported custom routing pack and hot-reloads sing-box.
func (s *CoreService) ToggleCustomRuleSet(id string, enabled bool) ([]routing.CustomRuleSet, error) {
	s.mu.Lock()
	prevSnapshot := append([]routing.CustomRuleSet(nil), s.customRuleSets...)
	found := false
	for i := range s.customRuleSets {
		if s.customRuleSets[i].ID == id {
			s.customRuleSets[i].Enabled = enabled
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return s.GetCustomRuleSets(), fmt.Errorf("routing: custom rule-set %q not found", id)
	}
	if rerr := s.reloadActiveProfile(); rerr != nil {
		s.mu.Lock()
		s.customRuleSets = prevSnapshot
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetCustomRuleSets(), fmt.Errorf("routing: не удалось переключить список правил: %w", rerr)
	}
	return s.GetCustomRuleSets(), nil
}

// RefreshCustomRuleSet re-downloads a remote GitHub/HTTPS custom routing rule-set cleanly.
func (s *CoreService) RefreshCustomRuleSet(id string) ([]routing.CustomRuleSet, error) {
	s.mu.RLock()
	var target *routing.CustomRuleSet
	for i := range s.customRuleSets {
		if s.customRuleSets[i].ID == id {
			cp := s.customRuleSets[i]
			target = &cp
			break
		}
	}
	s.mu.RUnlock()
	if target == nil {
		return s.GetCustomRuleSets(), fmt.Errorf("routing: custom rule-set %q not found", id)
	}
	if target.URL == "" || target.URL == "inline" {
		return s.GetCustomRuleSets(), fmt.Errorf("routing: локальный список %q не привязан к удаленной ссылке", target.Name)
	}
	return s.importCustomRuleSetInternal(target.URL, target.Name, string(target.Action), target.SubID, target.Enabled, false)
}

// DeleteCustomRuleSet removes an imported custom routing pack and cleans up its cached files.
func (s *CoreService) DeleteCustomRuleSet(id string) ([]routing.CustomRuleSet, error) {
	s.mu.Lock()
	prevSnapshot := append([]routing.CustomRuleSet(nil), s.customRuleSets...)
	var removed *routing.CustomRuleSet
	kept := make([]routing.CustomRuleSet, 0, len(s.customRuleSets))
	for _, cs := range s.customRuleSets {
		if cs.ID == id {
			cp := cs
			removed = &cp
			continue
		}
		kept = append(kept, cs)
	}
	if removed != nil {
		s.customRuleSets = kept
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if removed == nil {
		return s.GetCustomRuleSets(), fmt.Errorf("routing: custom rule-set %q not found", id)
	}
	if rerr := s.reloadActiveProfile(); rerr != nil {
		s.mu.Lock()
		s.customRuleSets = prevSnapshot
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetCustomRuleSets(), fmt.Errorf("routing: ошибка обновления туннеля после удаления списка: %w", rerr)
	}
	for _, p := range []string{removed.LocalPath, removed.DirectPath, removed.ProxyPath, removed.RejectPath} {
		if strings.TrimSpace(p) != "" {
			_ = os.Remove(p)
		}
	}
	return s.GetCustomRuleSets(), nil
}

func (s *CoreService) removeCustomRuleSetsForSubLocked(subID string) []string {
	if subID == "" || len(s.customRuleSets) == 0 {
		return nil
	}
	var paths []string
	kept := make([]routing.CustomRuleSet, 0, len(s.customRuleSets))
	for _, cs := range s.customRuleSets {
		if cs.SubID == subID {
			for _, p := range []string{cs.LocalPath, cs.DirectPath, cs.ProxyPath, cs.RejectPath} {
				if strings.TrimSpace(p) != "" {
					paths = append(paths, p)
				}
			}
			continue
		}
		kept = append(kept, cs)
	}
	s.customRuleSets = kept
	return paths
}

// SetDefaultChainEntry configures the global Multi-Hop entry server ID (empty disables default chaining).
func (s *CoreService) SetDefaultChainEntry(entryProfileID string) (ClientSettings, error) {
	id := strings.TrimSpace(entryProfileID)
	s.mu.Lock()
	if id != "" {
		found := false
		for _, p := range s.profiles {
			if p.ID == id {
				if RequiresXrayCore(p) {
					s.mu.Unlock()
					return s.GetSettings(), fmt.Errorf("профиль %q использует Xray XHTTP и не может быть промежуточным Entry-хопом (используйте sing-box VLESS/Reality/WG)", p.Name)
				}
				found = true
				break
			}
		}
		if !found {
			s.mu.Unlock()
			return s.GetSettings(), fmt.Errorf("entry profile %q not found", id)
		}
	}
	s.settings.DefaultChainEntryID = id
	s.saveToDiskLocked()
	out := s.settings
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return out, nil
}

// SetProfileChainHop attaches or clears a per-profile Multi-Hop entry server ID.
func (s *CoreService) SetProfileChainHop(profileID, entryProfileID string) ([]Profile, error) {
	pid := strings.TrimSpace(profileID)
	eid := strings.TrimSpace(entryProfileID)
	if pid == "" {
		return s.GetProfiles(), fmt.Errorf("empty profile id")
	}
	if eid != "" && eid == pid {
		return s.GetProfiles(), fmt.Errorf("нельзя выбрать ту же самую локацию в качестве Entry-хопа")
	}
	s.mu.Lock()
	if eid != "" {
		found := false
		for _, p := range s.profiles {
			if p.ID == eid {
				if RequiresXrayCore(p) {
					s.mu.Unlock()
					return s.GetProfiles(), fmt.Errorf("профиль %q использует Xray XHTTP и не может быть Entry-хопом", p.Name)
				}
				found = true
				break
			}
		}
		if !found {
			s.mu.Unlock()
			return s.GetProfiles(), fmt.Errorf("entry profile %q not found", eid)
		}
	}
	updated := false
	for i := range s.profiles {
		if s.profiles[i].ID == pid {
			s.profiles[i].ChainEntryID = eid
			updated = true
			break
		}
	}
	if !updated {
		s.mu.Unlock()
		return s.GetProfiles(), fmt.Errorf("profile %q not found", pid)
	}
	s.saveToDiskLocked()
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return s.GetProfiles(), nil
}

// SetSubscriptionRoutingProfile assigns a dedicated routing preset ("", "global", "ru-direct", "smart", "direct")
// to a specific subscription without altering global routing settings for other subscriptions.
func (s *CoreService) SetSubscriptionRoutingProfile(subID, routingProfile string) ([]Subscription, error) {
	rp := strings.TrimSpace(routingProfile)
	if rp != "" {
		switch routing.ProfileID(rp) {
		case routing.ProfileGlobal, routing.ProfileDirect, routing.ProfileRUDirect, routing.ProfileSmart, routing.ProfileCustom:
		default:
			return s.GetSubscriptions(), fmt.Errorf("unsupported routing profile %q", rp)
		}
	}
	s.mu.Lock()
	found := false
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			s.subscriptions[i].RoutingProfile = rp
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		return s.GetSubscriptions(), fmt.Errorf("subscription %q not found", subID)
	}
	s.saveToDiskLocked()
	s.mu.Unlock()
	s.hotReloadIfConnected()
	return s.GetSubscriptions(), nil
}

func (s *CoreService) resolveProfileRoutingAndChain(chosen Profile) (*routing.Engine, routing.ProfileID, map[string]any, string, error) {
	s.ensureRoutingEngine()
	s.mu.RLock()
	baseEng := s.routingEng
	defChain := s.settings.DefaultChainEntryID
	subRP := s.effectiveRoutingForSubLocked(chosen.SubID)
	entryID := strings.TrimSpace(chosen.ChainEntryID)
	if entryID == "" {
		entryID = strings.TrimSpace(defChain)
	}
	var chainOb map[string]any
	var chainName string
	var chainErr error
	if entryID != "" && entryID != chosen.ID {
		if RequiresXrayCore(chosen) {
			// FAIL CLOSED: never silently drop Multi-Hop (e.g. Moscow -> Italy) and dial EU exit directly from Wi-Fi!
			chainErr = fmt.Errorf("Multi-Hop (мост) не поддерживается напрямую поверх Xray XHTTP; переключите выходной узел на Gear 2 (Vision) / Gear 5 (RU-мост) или отключите цепочку")
		} else {
			for _, p := range s.profiles {
				if p.ID == entryID && p.Outbound != nil && !RequiresXrayCore(p) {
					chainOb = cloneMap(p.Outbound)
					chainName = p.Name
					break
				}
			}
			if chainOb == nil {
				chainErr = fmt.Errorf("входной узел Multi-Hop (%s) недоступен или использует XHTTP; подключение отменено во избежание утечки реального IP", entryID)
			}
		}
	}
	s.mu.RUnlock()

	effEng := baseEng
	effProf := baseEng.ActiveProfileID()
	if subRP != "" && !baseEng.IsProfileLocked() {
		tmp := routing.NewEngine("")
		_ = tmp.SetUserRules(baseEng.UserRules())
		if err := tmp.SetProfile(routing.ProfileID(subRP)); err == nil {
			effEng = tmp
			effProf = routing.ProfileID(subRP)
		}
	}
	return effEng, effProf, chainOb, chainName, chainErr
}
