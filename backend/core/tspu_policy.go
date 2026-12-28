package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"valtis-next/backend/packet"
	"valtis-next/backend/state"
)

// SubscriptionTSPUEntry describes one subscription's TSPU 16 KB lock status, pin, order, and hashtags
// so the SecurityTab lock gate can let users return back or pick another subscription cleanly.
type SubscriptionTSPUEntry struct {
	SubID         string                 `json:"subId"`
	SubName       string                 `json:"subName"`
	Pinned        bool                   `json:"pinned"`
	OrderIndex    int                    `json:"orderIndex"`
	Tags          []string               `json:"tags,omitempty"`
	LockedByAdmin bool                   `json:"lockedByAdmin"`
	LockReason    string                 `json:"lockReason,omitempty"`
	HasCustomTSPU bool                   `json:"hasCustomTspu"`
	TSPU          SubscriptionTSPUConfig `json:"tspu"`
}

// TSPUGovernanceView is the authoritative backend snapshot for the Security / TSPU 16 KB tab.
type TSPUGovernanceView struct {
	SelectedSubID         string                  `json:"selectedSubId"` // "" = Global / standalone keys
	SelectedSubName       string                  `json:"selectedSubName"`
	LockedByAdmin         bool                    `json:"lockedByAdmin"`
	LockReason            string                  `json:"lockReason,omitempty"`
	HasCustomOverride     bool                    `json:"hasCustomOverride"`
	EffectiveTSPU         SubscriptionTSPUConfig  `json:"effectiveTspu"`
	GlobalTSPU            SubscriptionTSPUConfig  `json:"globalTspu"`
	Subscriptions         []SubscriptionTSPUEntry `json:"subscriptions"`
	TotalSubscriptions    int                     `json:"totalSubscriptions"`
	UnlockedSubscriptions int                     `json:"unlockedSubscriptions"`
}

func parseMetaBool(raw string) (bool, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on", "locked", "enabled":
		return true, true
	case "0", "false", "no", "off", "unlocked", "disabled":
		return false, true
	default:
		return false, false
	}
}

func splitMetaTags(raw string) []string {
	cleaned := strings.NewReplacer(",", " ", ";", " ", "|", " ", "\t", " ", "\n", " ").Replace(raw)
	return strings.Fields(cleaned)
}

// SanitizeSubTags normalizes user/owner subscription hashtags (strips leading `#`, trims length, deduplicates, max 12).
func SanitizeSubTags(in []string) []string {
	out := make([]string, 0, len(in))
	seen := map[string]bool{}
	for _, raw := range in {
		t := strings.TrimSpace(strings.TrimLeft(raw, "#"))
		t = sanitizeMetadataText(t, 28)
		if t == "" {
			continue
		}
		lk := strings.ToLower(t)
		if seen[lk] {
			continue
		}
		seen[lk] = true
		out = append(out, t)
		if len(out) >= 12 {
			break
		}
	}
	return out
}

// parseOwnerTSPUMetadata reads key-admin TSPU 16 KB protection & lock directives from HTTP headers or `#` comments.
func parseOwnerTSPUMetadata(pickMeta func(...string) string, sub *Subscription) {
	if lockRaw := pickMeta(
		"lock-tspu-settings", "x-valtis-lock-tspu", "lock-tspu",
		"lock-security", "x-valtis-lock-security", "x-lock-tspu",
	); lockRaw != "" {
		if v, ok := parseMetaBool(lockRaw); ok && v {
			sub.LockTSPU = true
		}
	}
	if reason := pickMeta(
		"lock-tspu-reason", "x-valtis-lock-tspu-reason",
		"lock-security-reason", "x-valtis-lock-security-reason",
	); reason != "" {
		sub.LockTSPUReason = sanitizeMetadataText(reason, 512)
	}

	raw16KB := pickMeta("tspu-16kb", "x-valtis-tspu-16kb", "anti-16kb", "x-anti-16kb")
	rawHS := pickMeta("tspu-handshake", "x-valtis-tspu-handshake", "handshake-shield")
	rawFrag := pickMeta("tspu-fragment", "x-valtis-tspu-fragment", "fragment-mode")
	rawLen := pickMeta("tspu-fragment-length", "x-valtis-tspu-length", "fragment-length")
	rawDelay := pickMeta("tspu-fragment-delay", "x-valtis-tspu-delay", "fragment-delay")
	rawPkts := pickMeta("tspu-packets", "x-valtis-tspu-packets", "fragment-packets")
	rawXPad := pickMeta("tspu-xhttp-padding", "x-valtis-xhttp-padding", "xhttp-padding")
	rawUTLS := pickMeta("tspu-utls", "x-valtis-utls", "utls-fingerprint")

	hasAny := raw16KB != "" || rawHS != "" || rawFrag != "" || rawLen != "" ||
		rawDelay != "" || rawPkts != "" || rawXPad != "" || rawUTLS != ""

	if !hasAny && !sub.LockTSPU {
		return
	}

	cfg := SubscriptionTSPUConfig{
		Enabled:         true,
		HandshakeShield: true,
		Anti16KBGuard:   true,
		FragmentMode:    "stealth",
		FragmentLength:  "40-90",
		FragmentDelay:   "10-35",
		PacketsMode:     "auto",
		XHTTPPadding:    true,
		UTLSFingerprint: "chrome",
	}
	if v, ok := parseMetaBool(raw16KB); ok {
		cfg.Anti16KBGuard = v
	}
	if v, ok := parseMetaBool(rawHS); ok {
		cfg.HandshakeShield = v
	}
	if rawFrag != "" {
		cfg.FragmentMode = rawFrag
	}
	if rawLen != "" {
		cfg.FragmentLength = rawLen
	}
	if rawDelay != "" {
		cfg.FragmentDelay = rawDelay
	}
	if rawPkts != "" {
		cfg.PacketsMode = rawPkts
	}
	if v, ok := parseMetaBool(rawXPad); ok {
		cfg.XHTTPPadding = v
	}
	if rawUTLS != "" {
		cfg.UTLSFingerprint = rawUTLS
	}
	cfg.Normalize()
	cp := cfg
	sub.OwnerTSPU = &cp
	sub.TSPU = nil
	sub.TSPUUserTouched = false
}

func tuningToSubscriptionTSPU(t packet.TuningConfig) SubscriptionTSPUConfig {
	c := SubscriptionTSPUConfig{
		Enabled:         false,
		HandshakeShield: t.HandshakeShield,
		Anti16KBGuard:   t.Anti16KBGuard,
		FragmentMode:    t.Fragmentation,
		FragmentLength:  t.FragmentLength,
		FragmentDelay:   t.FragmentDelay,
		PacketsMode:     t.PacketsMode,
		XHTTPPadding:    t.XHTTPPadding,
		UTLSFingerprint: t.UTLSFingerprint,
	}
	c.Normalize()
	return c
}

func applySubTSPUOntoTuning(base packet.TuningConfig, subCfg SubscriptionTSPUConfig) packet.TuningConfig {
	eff := base
	subCfg.Normalize()
	eff.HandshakeShield = subCfg.HandshakeShield
	eff.Anti16KBGuard = subCfg.Anti16KBGuard
	eff.Fragmentation = subCfg.FragmentMode
	eff.FragmentLength = subCfg.FragmentLength
	eff.FragmentDelay = subCfg.FragmentDelay
	eff.PacketsMode = subCfg.PacketsMode
	eff.XHTTPPadding = subCfg.XHTTPPadding
	if subCfg.UTLSFingerprint != "" {
		eff.UTLSFingerprint = subCfg.UTLSFingerprint
	}
	eff.Normalize()
	return eff
}

func effectiveSubTSPUIsolated(sub Subscription, globalTSPU SubscriptionTSPUConfig) (SubscriptionTSPUConfig, bool) {
	if sub.LockTSPU {
		if sub.OwnerTSPU != nil {
			c := *sub.OwnerTSPU
			c.Enabled = true
			c.Normalize()
			return c, true
		}
		// Fail-closed (13m6): when LockTSPU=true without explicit OwnerTSPU, enforce safe built-in TSPU defaults
		// (NEVER inherit user-mutable globalTSPU!).
		c := tuningToSubscriptionTSPU(packet.DefaultTuningConfig())
		c.Enabled = true
		c.Normalize()
		return c, true
	}
	if sub.TSPU != nil && sub.TSPU.Enabled {
		c := *sub.TSPU
		c.Normalize()
		return c, true
	}
	if sub.OwnerTSPU != nil && sub.OwnerTSPU.Enabled {
		c := *sub.OwnerTSPU
		c.Normalize()
		return c, true
	}
	return globalTSPU, false
}

// effectivePacketTuningForProfileLocked resolves the exact packet.TuningConfig for a profile,
// enforcing locked owner TSPU 16 KB policy > unlocked per-subscription user TSPU > owner default > global.
func (s *CoreService) effectivePacketTuningForProfileLocked(p Profile) packet.TuningConfig {
	base := s.packetTuning
	base.Normalize()
	if p.SubID == "" {
		return base
	}
	for _, sub := range s.subscriptions {
		if sub.ID == p.SubID {
			effSub, has := effectiveSubTSPUIsolated(sub, tuningToSubscriptionTSPU(base))
			if has {
				return applySubTSPUOntoTuning(base, effSub)
			}
			break
		}
	}
	return base
}

func (s *CoreService) sortedSubscriptionsLocked() []Subscription {
	out := append([]Subscription(nil), s.subscriptions...)
	slices.SortStableFunc(out, func(a, b Subscription) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		if a.OrderIndex != b.OrderIndex {
			if a.OrderIndex < b.OrderIndex {
				return -1
			}
			return 1
		}
		return 0
	})
	return out
}

// GetTSPUGovernance returns the authoritative TSPU 16 KB governance snapshot for the requested subscription.
// If subID == "", it automatically targets the active profile's subscription (when one exists),
// or "__global__" for global/standalone keys. Pass "__global__" explicitly to inspect/edit global defaults.
func (s *CoreService) GetTSPUGovernance(subID string) TSPUGovernanceView {
	s.mu.RLock()
	defer s.mu.RUnlock()

	globalTSPU := tuningToSubscriptionTSPU(s.packetTuning)
	sortedSubs := s.sortedSubscriptionsLocked()

	targetID := strings.TrimSpace(subID)
	if targetID == "" {
		// Default to active profile's subscription when entering SecurityTab so owner lock is immediately visible!
		for _, p := range s.profiles {
			if p.ID == s.activeProfileID && p.SubID != "" {
				targetID = p.SubID
				break
			}
		}
		// Fallback to first subscription if no active profile yet
		if targetID == "" && len(sortedSubs) > 0 {
			targetID = sortedSubs[0].ID
		}
	}

	entries := make([]SubscriptionTSPUEntry, 0, len(sortedSubs))
	unlockedCount := 0
	var selectedSub *Subscription

	for i := range sortedSubs {
		sub := sortedSubs[i]
		eff, hasCustom := effectiveSubTSPUIsolated(sub, globalTSPU)
		if !sub.LockTSPU {
			unlockedCount++
		}
		entries = append(entries, SubscriptionTSPUEntry{
			SubID:         sub.ID,
			SubName:       firstNonEmpty(sub.Name, sub.ID),
			Pinned:        sub.Pinned,
			OrderIndex:    sub.OrderIndex,
			Tags:          append([]string(nil), sub.Tags...),
			LockedByAdmin: sub.LockTSPU,
			LockReason:    sub.LockTSPUReason,
			HasCustomTSPU: hasCustom,
			TSPU:          eff,
		})
		if sub.ID == targetID {
			cp := sub
			selectedSub = &cp
		}
	}

	view := TSPUGovernanceView{
		SelectedSubID:         "__global__",
		SelectedSubName:       "Глобально (отдельные ключи)",
		LockedByAdmin:         false,
		EffectiveTSPU:         globalTSPU,
		GlobalTSPU:            globalTSPU,
		Subscriptions:         entries,
		TotalSubscriptions:    len(entries),
		UnlockedSubscriptions: unlockedCount,
	}

	if selectedSub != nil {
		eff, hasCustom := effectiveSubTSPUIsolated(*selectedSub, globalTSPU)
		view.SelectedSubID = selectedSub.ID
		view.SelectedSubName = firstNonEmpty(selectedSub.Name, selectedSub.ID)
		view.LockedByAdmin = selectedSub.LockTSPU
		view.LockReason = selectedSub.LockTSPUReason
		view.HasCustomOverride = hasCustom
		view.EffectiveTSPU = eff
	}

	return view
}

// UpdateSubscriptionTSPU updates per-subscription (or global when subID == "" / "__global__") TSPU 16 KB protection.
// Enforces owner admin locks strictly on the Go backend so locked keys can NEVER be altered via UI or IPC.
func (s *CoreService) UpdateSubscriptionTSPU(subID string, cfg SubscriptionTSPUConfig) (TSPUGovernanceView, error) {
	target := strings.TrimSpace(subID)
	cfg.Normalize()

	if target == "" || target == "__global__" {
		s.mu.Lock()
		next := applySubTSPUOntoTuning(s.packetTuning, cfg)
		s.mu.Unlock()
		if _, err := s.UpdatePacketTuning(next); err != nil {
			return s.GetTSPUGovernance("__global__"), err
		}
		return s.GetTSPUGovernance("__global__"), nil
	}

	s.mu.Lock()
	foundIdx := -1
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == target {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		s.mu.Unlock()
		return s.GetTSPUGovernance(""), fmt.Errorf("подписка %q не найдена", target)
	}
	sub := s.subscriptions[foundIdx]
	if sub.LockTSPU {
		name := firstNonEmpty(sub.Name, sub.ID)
		s.mu.Unlock()
		return s.GetTSPUGovernance(target), fmt.Errorf("Администратор ключа «%s» заблокировал изменение настроек защиты ТСПУ 16 КБ", name)
	}
	cfg.Enabled = true
	cp := cfg
	s.subscriptions[foundIdx].TSPU = &cp
	s.subscriptions[foundIdx].TSPUUserTouched = true
	s.saveToDiskLocked()

	shouldReload := false
	runID := strings.TrimSpace(s.runningProfileID)
	if runID == "" {
		runID = strings.TrimSpace(s.activeProfileID)
	}
	if s.engine != nil && s.engine.Status().State == state.StateConnected && runID != "" {
		for _, p := range s.profiles {
			if p.ID == runID && p.SubID == target {
				shouldReload = true
				break
			}
		}
	}
	s.mu.Unlock()

	if shouldReload {
		if err := s.reloadActiveProfile(); err != nil {
			return s.GetTSPUGovernance(target), err
		}
	}
	return s.GetTSPUGovernance(target), nil
}

// ResetSubscriptionTSPU resets an unlocked subscription's TSPU 16 KB override back to owner defaults or global settings.
func (s *CoreService) ResetSubscriptionTSPU(subID string) (TSPUGovernanceView, error) {
	target := strings.TrimSpace(subID)
	if target == "" || target == "__global__" {
		defTSPU := tuningToSubscriptionTSPU(packet.DefaultTuningConfig())
		s.mu.RLock()
		next := applySubTSPUOntoTuning(s.packetTuning, defTSPU)
		s.mu.RUnlock()
		_, err := s.UpdatePacketTuning(next)
		return s.GetTSPUGovernance("__global__"), err
	}
	s.mu.Lock()
	foundIdx := -1
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == target {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		s.mu.Unlock()
		return s.GetTSPUGovernance(""), errors.New("подписка не найдена")
	}
	sub := s.subscriptions[foundIdx]
	if sub.LockTSPU {
		name := firstNonEmpty(sub.Name, sub.ID)
		s.mu.Unlock()
		return s.GetTSPUGovernance(target), fmt.Errorf("Администратор ключа «%s» заблокировал сброс настроек защиты ТСПУ 16 КБ", name)
	}
	s.subscriptions[foundIdx].TSPU = nil
	s.subscriptions[foundIdx].TSPUUserTouched = false
	s.saveToDiskLocked()
	shouldReload := false
	runID := strings.TrimSpace(s.runningProfileID)
	if runID == "" {
		runID = strings.TrimSpace(s.activeProfileID)
	}
	if s.engine != nil && s.engine.Status().State == state.StateConnected && runID != "" {
		for _, p := range s.profiles {
			if p.ID == runID && p.SubID == target {
				shouldReload = true
				break
			}
		}
	}
	s.mu.Unlock()
	if shouldReload {
		if err := s.reloadActiveProfile(); err != nil {
			return s.GetTSPUGovernance(target), err
		}
	}
	return s.GetTSPUGovernance(target), nil
}

// SetSubscriptionOrder persists user-chosen sequence order of subscriptions (preserved across refreshes).
func (s *CoreService) SetSubscriptionOrder(orderedSubIDs []string) []Subscription {
	s.mu.Lock()
	rank := make(map[string]int, len(orderedSubIDs))
	nextIdx := 1
	for _, id := range orderedSubIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if _, dup := rank[id]; dup {
			continue
		}
		rank[id] = nextIdx
		nextIdx++
	}
	// Preserve existing relative order for any subscriptions omitted from orderedSubIDs without creating duplicate indices.
	existing := s.sortedSubscriptionsLocked()
	for _, sub := range existing {
		if _, ok := rank[sub.ID]; !ok {
			rank[sub.ID] = nextIdx
			nextIdx++
		}
	}
	for i := range s.subscriptions {
		if r, ok := rank[s.subscriptions[i].ID]; ok {
			s.subscriptions[i].OrderIndex = r
			s.subscriptions[i].OrderUserTouched = true
		}
	}
	s.saveToDiskLocked()
	s.mu.Unlock()
	return s.GetSubscriptions()
}

// SetSubscriptionTags updates per-subscription hashtags (e.g. "VIP", "LTE", "Игры") and persists them.
func (s *CoreService) SetSubscriptionTags(subID string, tags []string) ([]Subscription, error) {
	target := strings.TrimSpace(subID)
	clean := SanitizeSubTags(tags)
	s.mu.Lock()
	found := false
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == target {
			s.subscriptions[i].Tags = clean
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return s.GetSubscriptions(), fmt.Errorf("подписка %q не найдена", target)
	}
	return s.GetSubscriptions(), nil
}
