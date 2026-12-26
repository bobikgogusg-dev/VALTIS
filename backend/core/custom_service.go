package core

import (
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
	st := s.GetSettings()
	st.KillSwitch = false
	st.DNSMode = "doh"
	s.UpdateSettings(st)
	return firstErr
}

// GetLocationCustomizations returns all local renames, tags, groups, drag-and-drop order, and 7-day deleted items.
func (s *CoreService) GetLocationCustomizations() LocationCustomizationSnapshot {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	st := s.customStore
	anyLockedIP := false
	for _, sub := range s.subscriptions {
		if sub.HideServerIP {
			anyLockedIP = true
			break
		}
	}
	s.mu.Unlock()
	deleted := st.ListDeleted()
	if anyLockedIP && len(deleted) > 0 {
		redacted := make([]custom.DeletedLocation, len(deleted))
		for i, d := range deleted {
			d.Name = scrubLockedProfileName(d.Name, d.Address)
			d.Address = "IP скрыт владельцем"
			d.RawURI = ""
			d.RawXrayJSON = ""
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
	s.ensureCustomStoreLocked()
	st := s.customStore
	s.mu.Unlock()
	if err := st.SetOverride(profileID, ov); err != nil {
		return s.GetLocationCustomizations(), err
	}
	return s.GetLocationCustomizations(), nil
}

// SetLocationOrder persists drag-and-drop server ordering into user_order.json and reorders profiles.
func (s *CoreService) SetLocationOrder(ids []string) ([]Profile, error) {
	s.mu.Lock()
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
func (s *CoreService) RestoreDeletedLocations(ids []string) ([]Profile, error) {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	st := s.customStore
	s.mu.Unlock()

	items, err := st.Restore(ids)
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

// ImportLocationOverridesJSON imports exported renames, tags, groups, and order JSON.
func (s *CoreService) ImportLocationOverridesJSON(raw string) (LocationCustomizationSnapshot, error) {
	s.mu.Lock()
	s.ensureCustomStoreLocked()
	st := s.customStore
	s.mu.Unlock()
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
	slices.SortStableFunc(s.profiles, func(a, b Profile) int {
		if a.SubID != b.SubID || !validSubOrder[a.SubID] {
			return 0
		}
		ra, oka := rank[a.ID]
		rb, okb := rank[b.ID]
		if oka && okb {
			return ra - rb
		}
		return 0
	})
}
