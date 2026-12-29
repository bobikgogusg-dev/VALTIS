package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"valtis-next/backend/packet"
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
// and hot-reloads sing-box without restarting the app, rolling back on persistence or reload failure.
func (s *CoreService) SetRoutingProfile(profileID string) (RoutingSnapshot, error) {
	s.ensureRoutingEngine()
	reqProf := routing.ProfileID(strings.TrimSpace(profileID))
	s.mu.RLock()
	maxAnon := s.isMaxAnonymityActiveLocked()
	s.mu.RUnlock()
	if maxAnon && reqProf != routing.ProfileGlobal {
		return s.GetRoutingState(), fmt.Errorf("в режиме Максимальной анонимности разрешен только Global (без обхода трафика); переключите режим в Настройках -> Безопасность")
	}
	prevProfile := s.routingEng.ActiveProfileID()
	if err := s.routingEng.SetProfile(reqProf); err != nil {
		return s.GetRoutingState(), err
	}
	s.mu.Lock()
	prevRuleSet := s.ruleSet
	s.ruleSet = s.routingEng.ActiveRuleSet()
	if err := s.saveToDiskLockedErr(); err != nil {
		s.ruleSet = prevRuleSet
		s.mu.Unlock()
		_ = s.routingEng.SetProfile(prevProfile)
		return s.GetRoutingState(), err
	}
	s.mu.Unlock()
	if rerr := s.reloadActiveProfile(); rerr != nil {
		_ = s.routingEng.SetProfile(prevProfile)
		s.mu.Lock()
		s.ruleSet = prevRuleSet
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetRoutingState(), rerr
	}
	return s.GetRoutingState(), nil
}

// SaveUserRoutingRules validates, persists user-rules.json, and hot-reloads sing-box, rolling back on error.
func (s *CoreService) SaveUserRoutingRules(rules []routing.Rule) (RoutingSnapshot, error) {
	s.ensureRoutingEngine()
	prevRules := s.routingEng.UserRules()
	if err := s.routingEng.SetUserRules(rules); err != nil {
		return s.GetRoutingState(), err
	}
	s.mu.Lock()
	prevRuleSet := s.ruleSet
	s.ruleSet = s.routingEng.ActiveRuleSet()
	if err := s.saveToDiskLockedErr(); err != nil {
		s.ruleSet = prevRuleSet
		s.mu.Unlock()
		_ = s.routingEng.SetUserRules(prevRules)
		return s.GetRoutingState(), err
	}
	s.mu.Unlock()
	if rerr := s.reloadActiveProfile(); rerr != nil {
		_ = s.routingEng.SetUserRules(prevRules)
		s.mu.Lock()
		s.ruleSet = prevRuleSet
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetRoutingState(), rerr
	}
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

// SyncGeoDatabases downloads and caches Loyalsoldier geosite.dat + geoip.dat locally (via active VPN proxy if connected).
func (s *CoreService) SyncGeoDatabases() (RoutingSnapshot, error) {
	s.ensureRoutingEngine()
	cacheDir := "."
	s.mu.RLock()
	if s.storagePath != "" {
		cacheDir = filepath.Join(filepath.Dir(s.storagePath), "geo")
	}
	s.mu.RUnlock()
	err := s.routingEng.Geo().SyncDatFilesWithProxy(context.Background(), cacheDir, "", "", s.activeLocalSubscriptionProxyURL())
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
	entries, err := routing.SyncRuleSetsWithProxy(context.Background(), dir, nil, s.activeLocalSubscriptionProxyURL())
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
	s.ensureRoutingEngine()
	if s.routingEng.IsProfileLocked() {
		return s.GetRuleSetSnapshot(), fmt.Errorf("правила маршрутизации сервисов заблокированы политикой провайдера")
	}
	s.mu.Lock()
	if s.isMaxAnonymityActiveLocked() && toggles.RUDirect {
		s.mu.Unlock()
		return s.GetRuleSetSnapshot(), fmt.Errorf("в режиме Максимальной анонимности нельзя включать прямой обход РФ (RU Direct); переключите режим в Настройках -> Безопасность")
	}
	activeSub := ""
	for _, p := range s.profiles {
		if p.ID == s.activeProfileID {
			activeSub = p.SubID
			break
		}
	}
	if activeSub != "" {
		if sub := s.findSubByIDLocked(activeSub); sub != nil && sub.OwnerPolicy != nil && sub.OwnerPolicy.LockRouting {
			reason := sub.OwnerPolicy.LockRoutingReason
			if reason == "" {
				reason = fmt.Sprintf("Владелец ключа «%s» зафиксировал маршрутизацию и правила сервисов.", subOwnerDisplayName(*sub))
			}
			s.mu.Unlock()
			return s.GetRuleSetSnapshot(), fmt.Errorf("%s", reason)
		}
	}
	var prev *routing.ServiceRoutingToggles
	if s.settings.ServiceToggles != nil {
		cpPrev := *s.settings.ServiceToggles
		prev = &cpPrev
	}
	cp := toggles
	s.settings.ServiceToggles = &cp
	if err := s.saveToDiskLockedErr(); err != nil {
		s.settings.ServiceToggles = prev
		s.mu.Unlock()
		return s.GetRuleSetSnapshot(), err
	}
	s.mu.Unlock()
	if rerr := s.reloadActiveProfile(); rerr != nil {
		s.mu.Lock()
		s.settings.ServiceToggles = prev
		s.saveToDiskLocked()
		s.mu.Unlock()
		return s.GetRuleSetSnapshot(), rerr
	}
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

func sanitizeSubDirSegment(subID string) string {
	var b strings.Builder
	for _, r := range subID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	out := strings.Trim(b.String(), "_")
	if out == "" {
		return "sub"
	}
	if len(out) > 48 {
		out = out[:48]
	}
	return out
}

func (s *CoreService) importCustomRuleSetInternal(rawInput, name, action, subID string, defaultEnabled, skipReload bool) ([]routing.CustomRuleSet, error) {
	cleanSubID := strings.TrimSpace(subID)
	targetDir := s.customRuleSetsDir()
	if cleanSubID != "" {
		// Isolate per-subscription compiled rule-sets in a dedicated subdir so two subscriptions
		// importing the same routing URL never overwrite or delete each other's .srs/.json files.
		targetDir = filepath.Join(targetDir, "sub_"+sanitizeSubDirSegment(cleanSubID))
	}
	proxyURL := s.activeLocalSubscriptionProxyURL()
	crs, err := routing.FetchAndCompileCustomRuleSet(
		context.Background(),
		rawInput,
		name,
		routing.Action(action),
		targetDir,
		proxyURL,
	)
	if err != nil {
		return s.GetCustomRuleSets(), err
	}
	crs.SubID = cleanSubID
	if crs.SubID != "" {
		crs.Source = "subscription"
		crs.ID = "sub_" + sanitizeSubDirSegment(crs.SubID) + "_" + crs.ID
	}
	crs.Enabled = defaultEnabled

	s.mu.Lock()
	// Guard against TOCTOU race where the subscription was deleted while its remote routing pack was fetching.
	if crs.SubID != "" {
		subExists := false
		for _, sub := range s.subscriptions {
			if sub.ID == crs.SubID {
				subExists = true
				break
			}
		}
		if !subExists {
			s.mu.Unlock()
			for _, p := range []string{crs.LocalPath, crs.DirectPath, crs.ProxyPath, crs.RejectPath} {
				if strings.TrimSpace(p) != "" {
					_ = os.Remove(p)
				}
			}
			return s.GetCustomRuleSets(), nil
		}
	}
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
	if err := s.saveToDiskLockedErr(); err != nil {
		s.customRuleSets = prevSnapshot
		s.mu.Unlock()
		return s.GetCustomRuleSets(), err
	}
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
		if err := s.saveToDiskLockedErr(); err != nil {
			s.customRuleSets = prevSnapshot
			s.mu.Unlock()
			return s.GetCustomRuleSets(), err
		}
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
		if err := s.saveToDiskLockedErr(); err != nil {
			s.customRuleSets = prevSnapshot
			s.mu.Unlock()
			return s.GetCustomRuleSets(), err
		}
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
	prevID := s.settings.DefaultChainEntryID
	s.settings.DefaultChainEntryID = id
	if err := s.saveToDiskLockedErr(); err != nil {
		s.settings.DefaultChainEntryID = prevID
		s.mu.Unlock()
		return s.GetSettings(), err
	}
	out := s.settings
	s.mu.Unlock()
	if rerr := s.reloadActiveProfile(); rerr != nil {
		s.mu.Lock()
		s.settings.DefaultChainEntryID = prevID
		s.saveToDiskLocked()
		out = s.settings
		s.mu.Unlock()
		return out, rerr
	}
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
	prevEid := ""
	idx := -1
	for i := range s.profiles {
		if s.profiles[i].ID == pid {
			prevEid = s.profiles[i].ChainEntryID
			idx = i
			s.profiles[i].ChainEntryID = eid
			updated = true
			break
		}
	}
	if !updated {
		s.mu.Unlock()
		return s.GetProfiles(), fmt.Errorf("profile %q not found", pid)
	}
	if err := s.saveToDiskLockedErr(); err != nil {
		s.profiles[idx].ChainEntryID = prevEid
		s.mu.Unlock()
		return s.GetProfiles(), err
	}
	s.mu.Unlock()
	if rerr := s.reloadActiveProfile(); rerr != nil {
		s.mu.Lock()
		if idx < len(s.profiles) && s.profiles[idx].ID == pid {
			s.profiles[idx].ChainEntryID = prevEid
			s.saveToDiskLocked()
		}
		s.mu.Unlock()
		return s.GetProfiles(), rerr
	}
	return s.GetProfiles(), nil
}

// SetSubscriptionRoutingProfile assigns a dedicated user routing override ("", "global", "ru_direct"/"ru-direct", "smart", "direct")
// to a specific subscription while enforcing OwnerPolicy.LockRouting and keeping owner sub.RoutingProfile untouched.
func (s *CoreService) SetSubscriptionRoutingProfile(subID, routingProfile string) ([]Subscription, error) {
	rp := strings.ToLower(strings.TrimSpace(routingProfile))
	if rp == "ru-direct" {
		rp = string(routing.ProfileRUDirect)
	}
	if rp != "" {
		switch routing.ProfileID(rp) {
		case routing.ProfileGlobal, routing.ProfileDirect, routing.ProfileRUDirect, routing.ProfileSmart, routing.ProfileCustom:
		default:
			return s.GetSubscriptions(), fmt.Errorf("unsupported routing profile %q", routingProfile)
		}
	}
	s.mu.Lock()
	found := false
	isRunningSub := false
	for _, pr := range s.profiles {
		if pr.ID == s.runningProfileID && pr.SubID == subID {
			isRunningSub = true
			break
		}
	}
	var prevPolicy *SubscriptionPolicy
	var subIdx int
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			if s.subscriptions[i].OwnerPolicy != nil && s.subscriptions[i].OwnerPolicy.LockRouting {
				reason := s.subscriptions[i].OwnerPolicy.LockRoutingReason
				if reason == "" {
					reason = "администратор подписки «" + s.subscriptions[i].Name + "» заблокировал изменение маршрутизации"
				}
				s.mu.Unlock()
				return s.GetSubscriptions(), fmt.Errorf("%s", reason)
			}
			if s.subscriptions[i].Policy != nil {
				cp := *s.subscriptions[i].Policy
				prevPolicy = &cp
			}
			subIdx = i
			if s.subscriptions[i].Policy == nil {
				s.subscriptions[i].Policy = &SubscriptionPolicy{}
			}
			// Write strictly into user override Policy (NEVER overwrite owner sub.RoutingProfile!)
			s.subscriptions[i].Policy.RoutingProfile = rp
			s.subscriptions[i].Policy.RoutingUserTouched = rp != ""
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		return s.GetSubscriptions(), fmt.Errorf("subscription %q not found", subID)
	}
	if err := s.saveToDiskLockedErr(); err != nil {
		s.subscriptions[subIdx].Policy = prevPolicy
		s.mu.Unlock()
		return s.GetSubscriptions(), err
	}
	s.mu.Unlock()
	if isRunningSub {
		if rerr := s.reloadActiveProfile(); rerr != nil {
			s.mu.Lock()
			if subIdx < len(s.subscriptions) && s.subscriptions[subIdx].ID == subID {
				s.subscriptions[subIdx].Policy = prevPolicy
				s.saveToDiskLocked()
			}
			s.mu.Unlock()
			return s.GetSubscriptions(), rerr
		}
	}
	return s.GetSubscriptions(), nil
}

func (s *CoreService) resolveProfileRoutingAndChain(chosen Profile) (*routing.Engine, routing.ProfileID, map[string]any, *packet.TuningConfig, string, bool, error) {
	s.ensureRoutingEngine()
	s.mu.RLock()
	baseEng := s.routingEng
	defChain := s.settings.DefaultChainEntryID
	subRP := s.effectiveRoutingForSubLocked(chosen.SubID)
	subRoutingLocked := false
	for _, sub := range s.subscriptions {
		if sub.ID == chosen.SubID && sub.OwnerPolicy != nil && sub.OwnerPolicy.LockRouting {
			subRoutingLocked = true
			break
		}
	}
	entryID := strings.TrimSpace(chosen.ChainEntryID)
	if entryID == "" {
		entryID = strings.TrimSpace(defChain)
	}
	var chainOb map[string]any
	var chainTuning *packet.TuningConfig
	var chainName string
	var chainErr error
	if entryID != "" {
		if entryID == chosen.ID {
			chainErr = fmt.Errorf("нельзя использовать ту же самую локацию одновременно как Entry и Exit в цепочке Multi-Hop")
		} else if RequiresXrayCore(chosen) {
			// FAIL CLOSED: never silently drop Multi-Hop (e.g. Moscow -> Italy) and dial EU exit directly from Wi-Fi!
			chainErr = fmt.Errorf("Multi-Hop (мост) не поддерживается напрямую поверх Xray XHTTP; переключите выходной узел на Gear 2 (Vision) / Gear 5 (RU-мост) или отключите цепочку")
		} else {
			for _, p := range s.profiles {
				if p.ID == entryID && p.Outbound != nil && !RequiresXrayCore(p) {
					chainOb = cloneMap(p.Outbound)
					tc := s.effectivePacketTuningForProfileLocked(p)
					chainTuning = &tc
					chainName = p.Name
					if s.isSubIPLockedLocked(p.SubID) {
						chainName = scrubLockedProfileName(chainName, p.Address)
					}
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
	if subRoutingLocked {
		// Enforce OwnerPolicy.LockRouting strictly: isolate locked subscription from mutable user global rules!
		tmp := routing.NewEngineWithGeo("", baseEng.Geo())
		targetProf := routing.ProfileID(subRP)
		if targetProf == "" {
			targetProf = routing.ProfileSmart
		}
		if err := tmp.SetProfile(targetProf); err != nil {
			_ = tmp.SetProfile(routing.ProfileSmart)
			targetProf = routing.ProfileSmart
		}
		effEng = tmp
		effProf = targetProf
	} else if subRP != "" && !baseEng.IsProfileLocked() {
		tmp := routing.NewEngineWithGeo("", baseEng.Geo())
		_ = tmp.SetUserRules(baseEng.UserRules())
		if err := tmp.SetProfile(routing.ProfileID(subRP)); err == nil {
			effEng = tmp
			effProf = routing.ProfileID(subRP)
		}
	}
	return effEng, effProf, chainOb, chainTuning, chainName, subRoutingLocked, chainErr
}
