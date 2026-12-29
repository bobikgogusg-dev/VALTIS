package core

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"

	"valtis-next/backend/automation"
	"valtis-next/backend/autoswitch"
	"valtis-next/backend/custom"
	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/routing"
)

// LocationCustomizationSnapshot exposes user overrides, groups, order, and 7-day deleted cache to React.
type LocationCustomizationSnapshot struct {
	Overrides map[string]custom.LocationOverride `json:"overrides"`
	Groups    []string                           `json:"groups"`
	Order     []string                           `json:"order"`
	Deleted   []custom.DeletedLocation           `json:"deleted"`
}

func (s *CoreService) ensureCustomStoreLocked() {
	if s.customStore == nil {
		dir := ""
		if s.storagePath != "" {
			dir = filepath.Dir(s.storagePath)
		}
		s.customStore = custom.NewStore(dir)
	}
	if s.customModes == nil {
		s.customModes = custom.NewModeController()
	}
}

// GetCustomizationMode returns active Full Provider / Partial Provider / User customization state.
func (s *CoreService) GetCustomizationMode() custom.ModeState {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	mc := s.customModes
	s.mu.Unlock()
	return mc.State()
}

// SetCustomizationMode switches customization mode if permitted by Provider Remote Config.
func (s *CoreService) SetCustomizationMode(mode string) (custom.ModeState, error) {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	mc := s.customModes
	s.mu.Unlock()
	return mc.SetMode(custom.CustomizationMode(mode))
}

// ResetToSafeDefaults restores safe out-of-the-box defaults (Smart routing, DoH+AdBlock, Auto-switch push, Split off, Kill Switch ON, 12h sub refresh).
func (s *CoreService) ResetToSafeDefaults() error {
	var firstErr error
	capture := func(err error) {
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	if _, err := s.SetRoutingProfile(string(routing.ProfileSmart)); err != nil {
		capture(err)
	}
	if _, err := s.UpdateDNSConfig(dnsconfig.DefaultConfig()); err != nil {
		capture(err)
	}
	if _, err := s.UpdateAutoSwitchConfig(autoswitch.DefaultConfig()); err != nil {
		capture(err)
	}
	if _, err := s.UpdateSplitTunnel(SplitTunnelState{Mode: "off", Processes: []string{}}); err != nil {
		capture(err)
	}
	if _, err := s.UpdateAutomationConfig(automation.DefaultConfig()); err != nil {
		capture(err)
	}
	if _, err := s.SetServiceRoutingToggles(routing.DefaultServiceRoutingToggles()); err != nil {
		capture(err)
	}
	st := s.GetSettings()
	st.KillSwitch = false
	if s.dnsMgr != nil {
		// Keep settings.DNSMode strictly synchronized with the actual DNS manager (even if provider-locked!)
		switch s.dnsMgr.Config().Mode {
		case dnsconfig.ModeCustom:
			st.DNSMode = "custom"
		case dnsconfig.ModeDefault:
			st.DNSMode = "default"
		case dnsconfig.ModeFakeDNS:
			st.DNSMode = "fakedns"
		default:
			st.DNSMode = "doh"
		}
	} else {
		st.DNSMode = "doh"
	}
	s.UpdateSettings(st)
	return firstErr
}

// GetLocationCustomizations returns all local renames, tags, groups, drag-and-drop order, and 7-day deleted items.
// Redacts deleted items strictly per-record/per-subscription (HideServerIP or LockExport) without over-masking unrelated keys.
func (s *CoreService) GetLocationCustomizations() LocationCustomizationSnapshot {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	st := s.customStore
	lockedSubIP := make(map[string]bool, len(s.subscriptions))
	lockedSubExport := make(map[string]bool, len(s.subscriptions))
	for _, sub := range s.subscriptions {
		if sub.HideServerIP {
			lockedSubIP[sub.ID] = true
		}
		if sub.HideServerIP || (sub.OwnerPolicy != nil && sub.OwnerPolicy.LockExport) {
			lockedSubExport[sub.ID] = true
		}
	}
	s.mu.Unlock()
	deleted := st.ListDeleted()
	if len(deleted) > 0 {
		redacted := make([]custom.DeletedLocation, len(deleted))
		for i, d := range deleted {
			hideIP := d.HideServerIP || (d.SubID != "" && lockedSubIP[d.SubID])
			lockExp := d.LockExport || hideIP || (d.SubID != "" && lockedSubExport[d.SubID])
			if hideIP {
				d.Name = scrubLockedProfileName(d.Name, d.Address)
				d.Address = "IP скрыт владельцем"
				d.Port = 0
			}
			if lockExp {
				d.RawURI = ""
				d.RawXrayJSON = ""
			}
			redacted[i] = d
		}
		deleted = redacted
	}
	return LocationCustomizationSnapshot{
		Overrides: st.AllOverrides(),
		Groups:    st.Groups(),
		Order:     st.Order(),
		Deleted:   deleted,
	}
}

// SetLocationOverride saves local rename, tags, and group folder (survives subscription refreshes).
func (s *CoreService) SetLocationOverride(profileID string, ov custom.LocationOverride) (LocationCustomizationSnapshot, error) {
	s.mu.Lock()
	for _, p := range s.profiles {
		if p.ID == profileID {
			if locked, reason := s.isSubCustomizationLockedLocked(p.SubID); locked {
				s.mu.Unlock()
				return s.GetLocationCustomizations(), errors.New(reason)
			}
			break
		}
	}
	s.ensureCustomStoreLocked()
	st := s.customStore
	s.mu.Unlock()
	if err := st.SetOverride(profileID, ov); err != nil {
		return s.GetLocationCustomizations(), err
	}
	return s.GetLocationCustomizations(), nil
}

// SetLocationOrder persists drag-and-drop server ordering into user_order.json and reorders profiles.
// Enforces owner LockCustomization when reordering profiles inside a locked subscription (P1-24).
func (s *CoreService) SetLocationOrder(ids []string) ([]Profile, error) {
	s.mu.Lock()
	subByProf := make(map[string]string, len(s.profiles))
	curBySub := make(map[string][]string)
	for _, p := range s.profiles {
		subByProf[p.ID] = p.SubID
		curBySub[p.SubID] = append(curBySub[p.SubID], p.ID)
	}
	reqBySub := make(map[string][]string)
	for _, id := range ids {
		if sid, ok := subByProf[id]; ok {
			reqBySub[sid] = append(reqBySub[sid], id)
		}
	}
	for sid, reqSeq := range reqBySub {
		if locked, reason := s.isSubCustomizationLockedLocked(sid); locked {
			curSeq := curBySub[sid]
			if !slices.Equal(reqSeq, curSeq) {
				s.mu.Unlock()
				return s.GetProfiles(), errors.New(reason)
			}
		}
	}
	s.ensureCustomStoreLocked()
	st := s.customStore
	if err := st.SetOrder(ids); err != nil {
		s.mu.Unlock()
		return s.GetProfiles(), err
	}
	s.applyCustomOrderLocked()
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetProfiles(), nil
}

// RestoreDeletedLocations restores archived locations from deleted_cache.json back into active profiles.
// Security: archived locations from a hide-server-ip=1 subscription CANNOT be restored as unlocked standalone
// profiles after their owning subscription was deleted; when their subscription still exists, SubID is preserved!
func (s *CoreService) RestoreDeletedLocations(ids []string) ([]Profile, error) {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	st := s.customStore
	activeSubs := make(map[string]bool, len(s.subscriptions))
	for _, sub := range s.subscriptions {
		activeSubs[sub.ID] = true
	}
	s.mu.Unlock()

	// Filter out locked-sub entries whose owning subscription no longer exists BEFORE removing them from archive.
	allDeleted := st.ListDeleted()
	delByID := make(map[string]custom.DeletedLocation, len(allDeleted))
	for _, d := range allDeleted {
		delByID[d.ID] = d
	}
	allowedIDs := make([]string, 0, len(ids))
	blockedLocked := false
	for _, id := range ids {
		if d, ok := delByID[id]; ok {
			if (d.HideServerIP || d.LockExport) && (d.SubID == "" || !activeSubs[d.SubID]) {
				blockedLocked = true
				continue
			}
		}
		allowedIDs = append(allowedIDs, id)
	}
	if len(allowedIDs) == 0 {
		if blockedLocked {
			return s.GetProfiles(), errors.New("невозможно восстановить локацию удаленной подписки с защитой IP/экспорта (добавьте подписку заново)")
		}
		return s.GetProfiles(), nil
	}

	items, err := st.Restore(allowedIDs)
	if err != nil {
		return s.GetProfiles(), err
	}
	for _, it := range items {
		rawSrc := strings.TrimSpace(it.RawXrayJSON)
		if rawSrc == "" {
			rawSrc = strings.TrimSpace(it.RawURI)
		}
		if rawSrc != "" {
			if parsed, perr := ParseSubscription(rawSrc); perr == nil && len(parsed) > 0 {
				if it.SubID != "" && activeSubs[it.SubID] {
					for i := range parsed {
						parsed[i].SubID = it.SubID
					}
				}
				s.upsertProfiles(parsed)
			}
		}
	}
	return s.GetProfiles(), nil
}

// ExportLocationOverridesJSON exports all local renames, tags, groups, and order as JSON.
func (s *CoreService) ExportLocationOverridesJSON() (string, error) {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	st := s.customStore
	s.mu.Unlock()
	return st.ExportJSON()
}

// ImportLocationOverridesJSON imports exported renames, tags, groups, and order JSON,
// refusing to mutate profiles belonging to subscriptions with owner LockCustomization (P1-24).
func (s *CoreService) ImportLocationOverridesJSON(raw string) (LocationCustomizationSnapshot, error) {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	st := s.customStore
	lockedProfIDs := make(map[string]string)
	for _, p := range s.profiles {
		if locked, reason := s.isSubCustomizationLockedLocked(p.SubID); locked {
			lockedProfIDs[p.ID] = reason
		}
	}
	s.mu.Unlock()
	if len(lockedProfIDs) > 0 {
		for id, reason := range lockedProfIDs {
			if strings.Contains(raw, `"`+id+`"`) {
				return s.GetLocationCustomizations(), errors.New(reason)
			}
		}
	}
	if err := st.ImportJSON(raw); err != nil {
		return s.GetLocationCustomizations(), err
	}
	s.mu.Lock()
	s.applyCustomOrderLocked()
	s.mu.Unlock()
	return s.GetLocationCustomizations(), nil
}

// ResetProfileOrder clears saved custom drag-and-drop ordering so locations follow the exact subscription key order.
func (s *CoreService) ResetProfileOrder() []Profile {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	_ = s.customStore.SetOrder(nil)
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetProfiles()
}

func (s *CoreService) applyCustomOrderLocked() {
	if s.customStore == nil {
		return
	}
	ord := s.customStore.Order()
	if len(ord) == 0 || len(s.profiles) < 2 {
		return
	}
	rank := make(map[string]int, len(ord))
	for i, id := range ord {
		rank[id] = i
	}
	// Group profiles by subscription so stale/rotated IDs from one subscription NEVER scramble
	// the subscription's native key order or pull old surviving IDs above newly refreshed nodes!
	subCounts := make(map[string]int)
	subMatched := make(map[string]int)
	for _, p := range s.profiles {
		subCounts[p.SubID]++
		if _, ok := rank[p.ID]; ok {
			subMatched[p.SubID]++
		}
	}
	validSubOrder := make(map[string]bool, len(subCounts))
	anyValid := false
	for subID, total := range subCounts {
		// Require >= 80% ID match for a subscription before applying saved manual drag order;
		// if credentials/nodes rotated on refresh, preserve the subscription key's exact order!
		if total > 0 && subMatched[subID]*5 >= total*4 {
			validSubOrder[subID] = true
			anyValid = true
		}
	}
	if !anyValid {
		// Saved order is stale after subscription refresh/rotation: clear it so key order stays clean.
		_ = s.customStore.SetOrder(nil)
		return
	}
	// Sort strictly WITHIN each subscription while preserving exact subscription block positions
	// (satisfies strict weak ordering for slices.SortStableFunc and never scrambles cross-subscription order!).
	subOrder := make([]string, 0, len(subCounts))
	bySub := make(map[string][]Profile, len(subCounts))
	for _, p := range s.profiles {
		if _, exists := bySub[p.SubID]; !exists {
			subOrder = append(subOrder, p.SubID)
		}
		bySub[p.SubID] = append(bySub[p.SubID], p)
	}
	rebuilt := make([]Profile, 0, len(s.profiles))
	for _, sid := range subOrder {
		grp := bySub[sid]
		if validSubOrder[sid] && len(grp) > 1 {
			slices.SortStableFunc(grp, func(a, b Profile) int {
				ra, oka := rank[a.ID]
				rb, okb := rank[b.ID]
				if oka && okb {
					return ra - rb
				}
				if oka && !okb {
					return -1
				}
				if !oka && okb {
					return 1
				}
				return 0
			})
		}
		rebuilt = append(rebuilt, grp...)
	}
	s.profiles = rebuilt
}
