package core

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"valtis-next/backend/dnsconfig"
	"valtis-next/backend/probe"
	"valtis-next/backend/routing"
	"valtis-next/backend/tunnel"
)

// SubscriptionPolicy holds isolated per-subscription user overrides.
// Adding or modifying one subscription NEVER resets or alters another subscription's policy.
// Precedence per section: Owner Lock > User Override (*UserTouched) > Owner Default > Global App Setting.
type SubscriptionPolicy struct {
	// Ping overrides
	PingMode        string `json:"pingMode,omitempty"`      // "" = inherit global; otherwise QuickPingMode
	CustomPingURL   string `json:"customPingUrl,omitempty"` // "" = inherit global
	PingUserTouched bool   `json:"pingUserTouched,omitempty"`

	// Routing override
	RoutingProfile     string `json:"routingProfile,omitempty"` // "" = inherit global; global|direct|ru_direct|smart|custom
	RoutingUserTouched bool   `json:"routingUserTouched,omitempty"`

	// DNS overrides
	DNSMode        string `json:"dnsMode,omitempty"`   // "" = inherit global; doh|dot|auto|custom|system|fakeip
	CustomDNS      string `json:"customDns,omitempty"` // custom DoH/DoT/IP endpoint
	DNSUserTouched bool   `json:"dnsUserTouched,omitempty"`

	// Tunnel override
	TunnelMode        string `json:"tunnelMode,omitempty"` // "" = inherit global; system_proxy|tun|socks5|http|mixed
	TunnelUserTouched bool   `json:"tunnelUserTouched,omitempty"`

	// Hide Server IP user override (only effective when owner did not lock HideServerIP)
	UserHideServerIP *bool `json:"userHideServerIp,omitempty"`

	// Auto-refresh overrides
	AutoUpdateEnabled   *bool `json:"autoUpdateEnabled,omitempty"` // nil = inherit global
	UpdateIntervalHours int   `json:"updateIntervalHours,omitempty"`
	AutoUserTouched     bool  `json:"autoUserTouched,omitempty"`
}

// SubscriptionOwnerPolicy stores authoritative directives and section locks supplied by the subscription owner
// via HTTP headers or `#directive:` comments in the subscription body.
type SubscriptionOwnerPolicy struct {
	// Ping owner directives & lock
	PingMode       string `json:"pingMode,omitempty"`
	PingEndpoint   string `json:"pingEndpoint,omitempty"`
	LockPing       bool   `json:"lockPing,omitempty"`
	LockPingReason string `json:"lockPingReason,omitempty"`

	// Routing owner directives & lock
	RoutingProfile    string `json:"routingProfile,omitempty"`
	LockRouting       bool   `json:"lockRouting,omitempty"`
	LockRoutingReason string `json:"lockRoutingReason,omitempty"`

	// DNS owner directives & lock
	DNSMode       string `json:"dnsMode,omitempty"`
	CustomDNS     string `json:"customDns,omitempty"`
	LockDNS       bool   `json:"lockDns,omitempty"`
	LockDNSReason string `json:"lockDnsReason,omitempty"`

	// Tunnel owner directives & lock
	TunnelMode       string `json:"tunnelMode,omitempty"`
	LockTunnel       bool   `json:"lockTunnel,omitempty"`
	LockTunnelReason string `json:"lockTunnelReason,omitempty"`

	// Auto-refresh owner directives & lock
	AutoUpdateEnabled     *bool  `json:"autoUpdateEnabled,omitempty"`
	UpdateIntervalHours   int    `json:"updateIntervalHours,omitempty"`
	LockAutoRefresh       bool   `json:"lockAutoRefresh,omitempty"`
	LockAutoRefreshReason string `json:"lockAutoRefreshReason,omitempty"`
}

// SubscriptionPolicyLocks summarizes all admin lock flags for one subscription.
type SubscriptionPolicyLocks struct {
	Ping              bool   `json:"ping"`
	PingReason        string `json:"pingReason,omitempty"`
	Routing           bool   `json:"routing"`
	RoutingReason     string `json:"routingReason,omitempty"`
	DNS               bool   `json:"dns"`
	DNSReason         string `json:"dnsReason,omitempty"`
	Tunnel            bool   `json:"tunnel"`
	TunnelReason      string `json:"tunnelReason,omitempty"`
	AutoRefresh       bool   `json:"autoRefresh"`
	AutoRefreshReason string `json:"autoRefreshReason,omitempty"`
	TSPU              bool   `json:"tspu"`
	TSPUReason        string `json:"tspuReason,omitempty"`
	HideServerIP      bool   `json:"hideServerIp"`
	HideServerReason  string `json:"hideServerIpReason,omitempty"`
}

// EffectiveSubscriptionPolicy is the resolved runtime configuration for one subscription (or global scope).
type EffectiveSubscriptionPolicy struct {
	PingMode            string `json:"pingMode"`
	CustomPingURL       string `json:"customPingUrl"`
	RoutingProfile      string `json:"routingProfile"`
	DNSMode             string `json:"dnsMode"`
	CustomDNS           string `json:"customDns"`
	TunnelMode          string `json:"tunnelMode"`
	HideServerIP        bool   `json:"hideServerIp"`
	AutoUpdateEnabled   bool   `json:"autoUpdateEnabled"`
	UpdateIntervalHours int    `json:"updateIntervalHours"`
}

// SubscriptionPolicyEntry represents one subscription inside the Settings scope selector.
type SubscriptionPolicyEntry struct {
	SubID            string                      `json:"subId"`
	SubName          string                      `json:"subName"`
	ProfileCount     int                         `json:"profileCount"`
	Pinned           bool                        `json:"pinned"`
	HasUserOverrides bool                        `json:"hasUserOverrides"`
	LockCount        int                         `json:"lockCount"`
	Locks            SubscriptionPolicyLocks     `json:"locks"`
	UserPolicy       SubscriptionPolicy          `json:"userPolicy"`
	OwnerPolicy      SubscriptionOwnerPolicy     `json:"ownerPolicy"`
	Effective        EffectiveSubscriptionPolicy `json:"effective"`
}

// SubscriptionPolicyView is the authoritative Wails snapshot for the sticky Settings Subscription Scope Bar.
type SubscriptionPolicyView struct {
	SelectedSubID string                      `json:"selectedSubId"` // "" = Global settings
	Global        EffectiveSubscriptionPolicy `json:"global"`
	Subscriptions []SubscriptionPolicyEntry   `json:"subscriptions"`
}

// SubscriptionPolicyPatch carries explicit per-section updates from the UI.
type SubscriptionPolicyPatch struct {
	PingMode            *string `json:"pingMode,omitempty"`
	CustomPingURL       *string `json:"customPingUrl,omitempty"`
	RoutingProfile      *string `json:"routingProfile,omitempty"`
	DNSMode             *string `json:"dnsMode,omitempty"`
	CustomDNS           *string `json:"customDns,omitempty"`
	TunnelMode          *string `json:"tunnelMode,omitempty"`
	UserHideServerIP    *bool   `json:"userHideServerIp,omitempty"`
	ClearUserHideIP     bool    `json:"clearUserHideIp,omitempty"`
	AutoUpdateEnabled   *bool   `json:"autoUpdateEnabled,omitempty"`
	ClearAutoUpdate     bool    `json:"clearAutoUpdate,omitempty"`
	UpdateIntervalHours *int    `json:"updateIntervalHours,omitempty"`
}

func isValidRoutingProfileValue(v string) bool {
	switch routing.ProfileID(strings.ToLower(strings.TrimSpace(v))) {
	case routing.ProfileGlobal, routing.ProfileDirect, routing.ProfileRUDirect, routing.ProfileSmart, routing.ProfileCustom:
		return true
	default:
		return false
	}
}

func normalizeDNSModeValue(raw string) string {
	switch dnsconfig.Mode(strings.ToLower(strings.TrimSpace(raw))) {
	case dnsconfig.ModeDefault, dnsconfig.ModeDoH, dnsconfig.ModeFakeDNS, dnsconfig.ModeCustom:
		return strings.ToLower(strings.TrimSpace(raw))
	default:
		return ""
	}
}

func normalizeTunnelModeValue(raw string) string {
	parsed, err := tunnel.ParseMode(raw)
	if err != nil {
		return ""
	}
	return string(parsed)
}

func normalizeOptionalPingMode(raw string) string {
	t := strings.ToLower(strings.TrimSpace(raw))
	if t == "" {
		return ""
	}
	return string(probe.NormalizeQuickPingMode(t))
}

// parseOwnerPolicyMetadata parses subscription-owner network directives and section locks from HTTP headers or `#` comments.
func parseOwnerPolicyMetadata(pickMeta func(...string) string, sub *Subscription) {
	if sub == nil {
		return
	}
	op := SubscriptionOwnerPolicy{}
	hasAny := false

	// 1. Ping directives & lock
	if raw := pickMeta("ping-mode", "x-valtis-ping-mode", "quick-ping-mode"); raw != "" {
		op.PingMode = normalizeOptionalPingMode(raw)
		hasAny = true
	}
	if raw := pickMeta("ping-endpoint", "x-valtis-ping-endpoint", "ping-url", "x-valtis-ping-url", "custom-ping-url"); raw != "" {
		allowLB := probe.IsLoopbackProbeURLAllowedForTest()
		if clean, err := probe.ValidateProbeURL(raw, false, allowLB); err == nil && clean != "" {
			op.PingEndpoint = clean
			hasAny = true
		}
	}
	if raw := pickMeta("lock-ping-settings", "x-valtis-lock-ping", "lock-ping"); raw != "" {
		if v, ok := parseMetaBool(raw); ok && v {
			op.LockPing = true
			hasAny = true
		}
	}
	if reason := pickMeta("lock-ping-reason", "x-valtis-lock-ping-reason"); reason != "" {
		op.LockPingReason = sanitizeMetadataText(reason, 512)
		hasAny = true
	}

	// 2. Routing directives & lock
	if sub.RoutingProfile != "" {
		op.RoutingProfile = sub.RoutingProfile
		hasAny = true
	}
	if raw := pickMeta("lock-routing-settings", "x-valtis-lock-routing", "lock-routing"); raw != "" {
		if v, ok := parseMetaBool(raw); ok && v {
			op.LockRouting = true
			hasAny = true
		}
	}
	if reason := pickMeta("lock-routing-reason", "x-valtis-lock-routing-reason"); reason != "" {
		op.LockRoutingReason = sanitizeMetadataText(reason, 512)
		hasAny = true
	}

	// 3. DNS directives & lock
	if raw := pickMeta("dns-mode", "x-valtis-dns-mode"); raw != "" {
		if m := normalizeDNSModeValue(raw); m != "" {
			op.DNSMode = m
			hasAny = true
		}
	}
	if raw := pickMeta("dns-custom", "x-valtis-dns-custom", "custom-dns"); raw != "" {
		cand := sanitizeMetadataText(raw, 256)
		if cand != "" {
			candCfg := dnsconfig.DefaultConfig()
			candCfg.Mode = dnsconfig.ModeCustom
			candCfg.CustomURL = cand
			if _, derr := dnsconfig.NewManager(dnsconfig.DefaultConfig()).Update(candCfg); derr == nil {
				op.CustomDNS = cand
				hasAny = true
			}
		}
	}
	if raw := pickMeta("lock-dns-settings", "x-valtis-lock-dns", "lock-dns"); raw != "" {
		if v, ok := parseMetaBool(raw); ok && v {
			op.LockDNS = true
			hasAny = true
		}
	}
	if reason := pickMeta("lock-dns-reason", "x-valtis-lock-dns-reason"); reason != "" {
		op.LockDNSReason = sanitizeMetadataText(reason, 512)
		hasAny = true
	}

	// 4. Tunnel directives & lock
	if raw := pickMeta("tunnel-mode", "x-valtis-tunnel-mode"); raw != "" {
		if m := normalizeTunnelModeValue(raw); m != "" {
			op.TunnelMode = m
			hasAny = true
		}
	}
	if raw := pickMeta("lock-tunnel-settings", "x-valtis-lock-tunnel", "lock-tunnel"); raw != "" {
		if v, ok := parseMetaBool(raw); ok && v {
			op.LockTunnel = true
			hasAny = true
		}
	}
	if reason := pickMeta("lock-tunnel-reason", "x-valtis-lock-tunnel-reason"); reason != "" {
		op.LockTunnelReason = sanitizeMetadataText(reason, 512)
		hasAny = true
	}

	// 5. Auto-refresh directives & lock
	if raw := pickMeta("auto-refresh", "x-valtis-auto-refresh", "sub-auto-update"); raw != "" {
		if v, ok := parseMetaBool(raw); ok {
			cp := v
			op.AutoUpdateEnabled = &cp
			hasAny = true
		}
	}
	if sub.UpdateIntervalHours > 0 {
		op.UpdateIntervalHours = sub.UpdateIntervalHours
		hasAny = true
	}
	if raw := pickMeta("lock-auto-refresh", "x-valtis-lock-auto-refresh", "lock-auto"); raw != "" {
		if v, ok := parseMetaBool(raw); ok && v {
			op.LockAutoRefresh = true
			hasAny = true
		}
	}
	if reason := pickMeta("lock-auto-refresh-reason", "x-valtis-lock-auto-refresh-reason"); reason != "" {
		op.LockAutoRefreshReason = sanitizeMetadataText(reason, 512)
		hasAny = true
	}

	// 6. Optional numeric interval fallback if header used custom alias
	if op.UpdateIntervalHours == 0 {
		if raw := pickMeta("update-interval-hours", "x-valtis-interval-hours"); raw != "" {
			if hrs, err := strconv.Atoi(strings.TrimSpace(raw)); err == nil && hrs >= 1 && hrs <= 168 {
				op.UpdateIntervalHours = hrs
				sub.UpdateIntervalHours = hrs
				hasAny = true
			}
		}
	}

	if hasAny {
		cp := op
		sub.OwnerPolicy = &cp
	}
}

// mergeSubscriptionPolicyOnRefresh preserves EVERY user-touched setting on the refreshed subscription
// unless the owner explicitly locked that section. Other subscriptions are never touched.
func mergeSubscriptionPolicyOnRefresh(prev Subscription, next *Subscription) {
	if next == nil || prev.Policy == nil {
		return
	}
	op := SubscriptionOwnerPolicy{}
	if next.OwnerPolicy != nil {
		op = *next.OwnerPolicy
	}
	kept := SubscriptionPolicy{}
	hasAny := false

	if !op.LockPing && prev.Policy.PingUserTouched {
		kept.PingMode = prev.Policy.PingMode
		kept.CustomPingURL = prev.Policy.CustomPingURL
		kept.PingUserTouched = true
		hasAny = true
	}
	if !op.LockRouting && prev.Policy.RoutingUserTouched {
		kept.RoutingProfile = prev.Policy.RoutingProfile
		kept.RoutingUserTouched = true
		hasAny = true
	}
	if !op.LockDNS && prev.Policy.DNSUserTouched {
		kept.DNSMode = prev.Policy.DNSMode
		kept.CustomDNS = prev.Policy.CustomDNS
		kept.DNSUserTouched = true
		hasAny = true
	}
	if !op.LockTunnel && prev.Policy.TunnelUserTouched {
		kept.TunnelMode = prev.Policy.TunnelMode
		kept.TunnelUserTouched = true
		hasAny = true
	}
	if !next.HideServerIP && prev.Policy.UserHideServerIP != nil {
		v := *prev.Policy.UserHideServerIP
		kept.UserHideServerIP = &v
		hasAny = true
	}
	if !op.LockAutoRefresh && prev.Policy.AutoUserTouched {
		if prev.Policy.AutoUpdateEnabled != nil {
			v := *prev.Policy.AutoUpdateEnabled
			kept.AutoUpdateEnabled = &v
		}
		kept.UpdateIntervalHours = prev.Policy.UpdateIntervalHours
		kept.AutoUserTouched = true
		hasAny = true
	}

	if hasAny {
		next.Policy = &kept
	} else {
		next.Policy = nil
	}
}

func (s *CoreService) globalEffectivePolicyLocked() EffectiveSubscriptionPolicy {
	pingMode := string(probe.QuickModeSmartUniversal)
	customPingURL := ""
	if s.probeOrch != nil {
		ps := s.probeOrch.Settings()
		pingMode = string(probe.NormalizeQuickPingMode(string(ps.QuickPingMode)))
		customPingURL = strings.TrimSpace(ps.CustomPingURL)
	} else if s.loadedProbeSettings != nil {
		pingMode = string(probe.NormalizeQuickPingMode(string(s.loadedProbeSettings.QuickPingMode)))
		customPingURL = strings.TrimSpace(s.loadedProbeSettings.CustomPingURL)
	}

	routingProf := string(routing.ProfileGlobal)
	if s.routingEng != nil {
		routingProf = string(s.routingEng.ActiveProfileID())
	} else if s.loadedRoutingProfile != "" {
		routingProf = s.loadedRoutingProfile
	}

	dnsMode := strings.TrimSpace(s.settings.DNSMode)
	customDNS := strings.TrimSpace(s.settings.CustomDNS)
	if s.dnsMgr != nil {
		dc := s.dnsMgr.Config()
		dnsMode = string(dc.Mode)
		customDNS = dc.CustomURL
	}
	if dnsMode == "" {
		dnsMode = string(dnsconfig.ModeDoH)
	}

	tunnelMode := strings.TrimSpace(s.settings.Mode)
	if s.tunnelEng != nil {
		tunnelMode = string(s.tunnelEng.Config().Mode)
	}
	if tunnelMode == "" {
		tunnelMode = string(tunnel.ModeSystemProxy)
	}

	autoUpd := true
	autoHrs := 6
	if s.autoMgr != nil {
		ac := s.autoMgr.Config()
		autoUpd = ac.SubAutoUpdate
		autoHrs = ac.SubIntervalHours
	}

	hideIP := s.settings.HideServerIPs == nil || *s.settings.HideServerIPs
	return EffectiveSubscriptionPolicy{
		PingMode:            pingMode,
		CustomPingURL:       customPingURL,
		RoutingProfile:      routingProf,
		DNSMode:             dnsMode,
		CustomDNS:           customDNS,
		TunnelMode:          tunnelMode,
		HideServerIP:        hideIP,
		AutoUpdateEnabled:   autoUpd,
		UpdateIntervalHours: autoHrs,
	}
}

func resolveEffectiveSubPolicy(global EffectiveSubscriptionPolicy, sub Subscription) EffectiveSubscriptionPolicy {
	eff := global
	op := SubscriptionOwnerPolicy{}
	if sub.OwnerPolicy != nil {
		op = *sub.OwnerPolicy
	}
	up := SubscriptionPolicy{}
	if sub.Policy != nil {
		up = *sub.Policy
	}

	// 1. Ping: Owner Lock > User Override > Owner Default > Global (per-field inheritance when unlocked — xhigh #10 fix!)
	// Under LockPing, NEVER inherit the user's global CustomPingURL — use strictly validated owner metadata!
	if op.LockPing {
		if op.PingMode != "" {
			eff.PingMode = op.PingMode
		} else {
			eff.PingMode = string(probe.QuickModeSmartUniversal)
		}
		eff.CustomPingURL = op.PingEndpoint
	} else {
		if up.PingMode != "" {
			eff.PingMode = up.PingMode
		} else if op.PingMode != "" {
			eff.PingMode = op.PingMode
		}
		if up.CustomPingURL != "" {
			eff.CustomPingURL = up.CustomPingURL
		} else if op.PingEndpoint != "" {
			eff.CustomPingURL = op.PingEndpoint
		}
	}

	// 2. Routing: Owner Lock > User Override > Owner Default (or legacy sub.RoutingProfile) > Global
	ownerRP := op.RoutingProfile
	if ownerRP == "" {
		ownerRP = strings.TrimSpace(sub.RoutingProfile)
	}
	if op.LockRouting {
		if ownerRP != "" {
			eff.RoutingProfile = ownerRP
		}
	} else if up.RoutingUserTouched {
		if up.RoutingProfile != "" {
			eff.RoutingProfile = up.RoutingProfile
		}
	} else if ownerRP != "" {
		eff.RoutingProfile = ownerRP
	}

	// 3. DNS: Owner Lock > User Override > Owner Default > Global (per-field inheritance when unlocked — xhigh #10 fix!)
	// Under LockDNS, NEVER inherit user's global CustomDNS — strictly use validated owner metadata!
	if op.LockDNS {
		if op.DNSMode != "" {
			eff.DNSMode = op.DNSMode
		}
		eff.CustomDNS = op.CustomDNS
	} else {
		if up.DNSMode != "" {
			eff.DNSMode = up.DNSMode
		} else if op.DNSMode != "" {
			eff.DNSMode = op.DNSMode
		}
		if up.CustomDNS != "" {
			eff.CustomDNS = up.CustomDNS
		} else if op.CustomDNS != "" {
			eff.CustomDNS = op.CustomDNS
		}
	}

	// 4. Tunnel: Owner Lock > User Override > Owner Default > Global
	if op.LockTunnel {
		if op.TunnelMode != "" {
			eff.TunnelMode = op.TunnelMode
		}
	} else if up.TunnelUserTouched {
		if up.TunnelMode != "" {
			eff.TunnelMode = up.TunnelMode
		}
	} else if op.TunnelMode != "" {
		eff.TunnelMode = op.TunnelMode
	}

	// 5. HideServerIP: Owner Lock (always ON) > User Override > Global
	if sub.HideServerIP {
		eff.HideServerIP = true
	} else if up.UserHideServerIP != nil {
		eff.HideServerIP = *up.UserHideServerIP
	}

	// 6. AutoRefresh: Owner Lock > User Override > Owner Default > Global
	ownerHrs := op.UpdateIntervalHours
	if ownerHrs <= 0 {
		ownerHrs = sub.UpdateIntervalHours
	}
	if op.LockAutoRefresh {
		if op.AutoUpdateEnabled != nil {
			eff.AutoUpdateEnabled = *op.AutoUpdateEnabled
		}
		if ownerHrs > 0 {
			eff.UpdateIntervalHours = ownerHrs
		}
	} else if up.AutoUserTouched {
		if up.AutoUpdateEnabled != nil {
			eff.AutoUpdateEnabled = *up.AutoUpdateEnabled
		}
		if up.UpdateIntervalHours > 0 {
			eff.UpdateIntervalHours = up.UpdateIntervalHours
		}
	} else {
		if op.AutoUpdateEnabled != nil {
			eff.AutoUpdateEnabled = *op.AutoUpdateEnabled
		}
		if ownerHrs > 0 {
			eff.UpdateIntervalHours = ownerHrs
		}
	}

	return eff
}

func buildSubLocks(sub Subscription) (SubscriptionPolicyLocks, int) {
	op := SubscriptionOwnerPolicy{}
	if sub.OwnerPolicy != nil {
		op = *sub.OwnerPolicy
	}
	locks := SubscriptionPolicyLocks{
		Ping:              op.LockPing,
		PingReason:        op.LockPingReason,
		Routing:           op.LockRouting,
		RoutingReason:     op.LockRoutingReason,
		DNS:               op.LockDNS,
		DNSReason:         op.LockDNSReason,
		Tunnel:            op.LockTunnel,
		TunnelReason:      op.LockTunnelReason,
		AutoRefresh:       op.LockAutoRefresh,
		AutoRefreshReason: op.LockAutoRefreshReason,
		TSPU:              sub.LockTSPU,
		TSPUReason:        sub.LockTSPUReason,
		HideServerIP:      sub.HideServerIP,
		HideServerReason:  sub.HideServerIPReason,
	}
	cnt := 0
	for _, b := range []bool{locks.Ping, locks.Routing, locks.DNS, locks.Tunnel, locks.AutoRefresh, locks.TSPU, locks.HideServerIP} {
		if b {
			cnt++
		}
	}
	return locks, cnt
}

func hasAnySubUserOverride(sub Subscription) bool {
	if sub.TSPUUserTouched && sub.TSPU != nil && sub.TSPU.Enabled {
		return true
	}
	if sub.Policy == nil {
		return false
	}
	p := sub.Policy
	return p.PingUserTouched || p.RoutingUserTouched || p.DNSUserTouched ||
		p.TunnelUserTouched || p.UserHideServerIP != nil || p.AutoUserTouched
}

// GetSubscriptionPolicyView returns the complete per-subscription isolation & lock snapshot for Settings.
func (s *CoreService) GetSubscriptionPolicyView(selectedSubID string) SubscriptionPolicyView {
	s.ensureProbeEngine()
	s.ensureRoutingEngine()
	s.ensureDNSManager()
	s.ensureAutomation()

	s.mu.RLock()
	defer s.mu.RUnlock()

	global := s.globalEffectivePolicyLocked()
	entries := make([]SubscriptionPolicyEntry, 0, len(s.subscriptions))
	sel := strings.TrimSpace(selectedSubID)
	selValid := sel == ""

	for _, sub := range s.subscriptions {
		if sub.ID == sel {
			selValid = true
		}
		locks, lockCnt := buildSubLocks(sub)
		up := SubscriptionPolicy{}
		if sub.Policy != nil {
			up = *sub.Policy
		}
		op := SubscriptionOwnerPolicy{}
		if sub.OwnerPolicy != nil {
			op = *sub.OwnerPolicy
		}
		// xhigh #11 fix: normalize legacy sub.RoutingProfile into OwnerPolicy so UI always renders the real inherited default!
		if op.RoutingProfile == "" && strings.TrimSpace(sub.RoutingProfile) != "" {
			op.RoutingProfile = strings.TrimSpace(sub.RoutingProfile)
		}
		entries = append(entries, SubscriptionPolicyEntry{
			SubID:            sub.ID,
			SubName:          sub.Name,
			ProfileCount:     sub.ProfileCount,
			Pinned:           sub.Pinned,
			HasUserOverrides: hasAnySubUserOverride(sub),
			LockCount:        lockCnt,
			Locks:            locks,
			UserPolicy:       up,
			OwnerPolicy:      op,
			Effective:        resolveEffectiveSubPolicy(global, sub),
		})
	}
	if !selValid {
		sel = ""
	}
	return SubscriptionPolicyView{
		SelectedSubID: sel,
		Global:        global,
		Subscriptions: entries,
	}
}

// UpdateSubscriptionPolicy applies an isolated settings patch to ONE subscription without affecting any other subscription.
// Returns a clear Russian error if the requested section is locked by the subscription owner.
func (s *CoreService) UpdateSubscriptionPolicy(subID string, patch SubscriptionPolicyPatch) (SubscriptionPolicyView, error) {
	subID = strings.TrimSpace(subID)
	if subID == "" {
		return s.GetSubscriptionPolicyView(""), errors.New("не указан идентификатор подписки")
	}

	s.mu.Lock()
	idx := -1
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			idx = i
			break
		}
	}
	if idx < 0 {
		s.mu.Unlock()
		return s.GetSubscriptionPolicyView(""), fmt.Errorf("подписка %q не найдена", subID)
	}

	sub := &s.subscriptions[idx]
	op := SubscriptionOwnerPolicy{}
	if sub.OwnerPolicy != nil {
		op = *sub.OwnerPolicy
	}
	// HIGH #8 fix: validate ALL sections against a detached deep copy before committing any field!
	var candidate SubscriptionPolicy
	if sub.Policy != nil {
		candidate = *sub.Policy
		if sub.Policy.UserHideServerIP != nil {
			v := *sub.Policy.UserHideServerIP
			candidate.UserHideServerIP = &v
		}
		if sub.Policy.AutoUpdateEnabled != nil {
			v := *sub.Policy.AutoUpdateEnabled
			candidate.AutoUpdateEnabled = &v
		}
	}
	p := &candidate
	needsPingCacheClear := false
	needsReload := false

	// 1. Ping patch
	if patch.PingMode != nil || patch.CustomPingURL != nil {
		if op.LockPing {
			reason := op.LockPingReason
			if reason == "" {
				reason = "администратор подписки «" + sub.Name + "» заблокировал изменение настроек пинга"
			}
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), errors.New(reason)
		}
		if patch.PingMode != nil {
			p.PingMode = normalizeOptionalPingMode(*patch.PingMode)
		}
		if patch.CustomPingURL != nil {
			raw := strings.TrimSpace(*patch.CustomPingURL)
			if raw == "" {
				p.CustomPingURL = ""
			} else {
				allowLB := probe.IsLoopbackProbeURLAllowedForTest()
				clean, err := probe.ValidateProbeURL(raw, true, allowLB)
				if err != nil {
					s.mu.Unlock()
					return s.GetSubscriptionPolicyView(subID), fmt.Errorf("некорректный URL пинга: %w", err)
				}
				p.CustomPingURL = clean
			}
		}
		p.PingUserTouched = p.PingMode != "" || p.CustomPingURL != ""
		needsPingCacheClear = true
	}

	// 2. Routing patch
	if patch.RoutingProfile != nil {
		if op.LockRouting {
			reason := op.LockRoutingReason
			if reason == "" {
				reason = "администратор подписки «" + sub.Name + "» заблокировал изменение маршрутизации"
			}
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), errors.New(reason)
		}
		rp := strings.ToLower(strings.TrimSpace(*patch.RoutingProfile))
		if rp != "" && !isValidRoutingProfileValue(rp) {
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), fmt.Errorf("неподдерживаемый профиль маршрутизации %q", rp)
		}
		p.RoutingProfile = rp
		p.RoutingUserTouched = rp != ""
		needsReload = true
	}

	// 3. DNS patch (with strict endpoint validation before atomic commit!)
	if patch.DNSMode != nil || patch.CustomDNS != nil {
		if op.LockDNS {
			reason := op.LockDNSReason
			if reason == "" {
				reason = "администратор подписки «" + sub.Name + "» заблокировал изменение DNS"
			}
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), errors.New(reason)
		}
		if patch.DNSMode != nil {
			raw := strings.TrimSpace(*patch.DNSMode)
			if raw == "" {
				p.DNSMode = ""
			} else {
				m := normalizeDNSModeValue(raw)
				if m == "" {
					s.mu.Unlock()
					return s.GetSubscriptionPolicyView(subID), fmt.Errorf("неподдерживаемый режим DNS %q", raw)
				}
				p.DNSMode = m
			}
		}
		if patch.CustomDNS != nil {
			rawDNS := sanitizeMetadataText(*patch.CustomDNS, 256)
			if rawDNS != "" {
				// Validate via dnsconfig.Manager so invalid URLs/hostnames are rejected before committing!
				candCfg := dnsconfig.DefaultConfig()
				candCfg.Mode = dnsconfig.ModeCustom
				candCfg.CustomURL = rawDNS
				if _, derr := dnsconfig.NewManager(dnsconfig.DefaultConfig()).Update(candCfg); derr != nil {
					s.mu.Unlock()
					return s.GetSubscriptionPolicyView(subID), fmt.Errorf("некорректный DNS-адрес: %w", derr)
				}
			}
			p.CustomDNS = rawDNS
		}
		if p.DNSMode == string(dnsconfig.ModeCustom) && strings.TrimSpace(p.CustomDNS) == "" {
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), errors.New("для режима DNS custom необходимо указать адрес DNS-сервера")
		}
		p.DNSUserTouched = p.DNSMode != "" || p.CustomDNS != ""
		needsReload = true
	}

	// 4. Tunnel patch
	if patch.TunnelMode != nil {
		if op.LockTunnel {
			reason := op.LockTunnelReason
			if reason == "" {
				reason = "администратор подписки «" + sub.Name + "» заблокировал смену режима туннеля"
			}
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), errors.New(reason)
		}
		raw := strings.TrimSpace(*patch.TunnelMode)
		if raw == "" {
			p.TunnelMode = ""
		} else {
			m := normalizeTunnelModeValue(raw)
			if m == "" {
				s.mu.Unlock()
				return s.GetSubscriptionPolicyView(subID), fmt.Errorf("неподдерживаемый режим туннеля %q", raw)
			}
			p.TunnelMode = m
		}
		p.TunnelUserTouched = p.TunnelMode != ""
		needsReload = true
	}

	// 5. HideServerIP user toggle patch
	if patch.ClearUserHideIP {
		p.UserHideServerIP = nil
	} else if patch.UserHideServerIP != nil {
		if sub.HideServerIP && !*patch.UserHideServerIP {
			reason := sub.HideServerIPReason
			if reason == "" {
				reason = "владелец подписки «" + sub.Name + "» запретил отображение IP-адресов серверов"
			}
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), errors.New(reason)
		}
		v := *patch.UserHideServerIP
		p.UserHideServerIP = &v
	}

	// 6. Auto-refresh patch
	if patch.ClearAutoUpdate || patch.AutoUpdateEnabled != nil || patch.UpdateIntervalHours != nil {
		if op.LockAutoRefresh {
			reason := op.LockAutoRefreshReason
			if reason == "" {
				reason = "администратор подписки «" + sub.Name + "» заблокировал настройки автообновления"
			}
			s.mu.Unlock()
			return s.GetSubscriptionPolicyView(subID), errors.New(reason)
		}
		if patch.ClearAutoUpdate {
			p.AutoUpdateEnabled = nil
		} else if patch.AutoUpdateEnabled != nil {
			v := *patch.AutoUpdateEnabled
			p.AutoUpdateEnabled = &v
		}
		if patch.UpdateIntervalHours != nil {
			hrs := *patch.UpdateIntervalHours
			if hrs < 0 {
				hrs = 0
			}
			if hrs > 168 {
				hrs = 168
			}
			p.UpdateIntervalHours = hrs
		}
		p.AutoUserTouched = p.AutoUpdateEnabled != nil || p.UpdateIntervalHours > 0
	}

	// Atomic commit ONLY after every section passed lock and format validation
	committed := candidate
	sub.Policy = &committed
	s.saveToDiskLocked()
	activeProfSubID := ""
	subProfIDs := make([]string, 0, 16)
	for _, pr := range s.profiles {
		if pr.ID == s.activeProfileID {
			activeProfSubID = pr.SubID
		}
		if pr.SubID == subID {
			subProfIDs = append(subProfIDs, pr.ID)
		}
	}
	s.mu.Unlock()

	if needsPingCacheClear {
		s.invalidateProbeCacheForProfiles(subProfIDs)
	}
	if needsReload && activeProfSubID == subID {
		s.hotReloadIfConnected()
	}
	return s.GetSubscriptionPolicyView(subID), nil
}

// ResetSubscriptionPolicy clears all user-customized overrides on ONE subscription (preserving owner locks & other subscriptions).
func (s *CoreService) ResetSubscriptionPolicy(subID string) (SubscriptionPolicyView, error) {
	subID = strings.TrimSpace(subID)
	s.mu.Lock()
	found := false
	activeProfSubID := ""
	subProfIDs := make([]string, 0, 16)
	for _, pr := range s.profiles {
		if pr.ID == s.activeProfileID {
			activeProfSubID = pr.SubID
		}
		if pr.SubID == subID {
			subProfIDs = append(subProfIDs, pr.ID)
		}
	}
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == subID {
			s.subscriptions[i].Policy = nil
			found = true
			break
		}
	}
	if !found {
		s.mu.Unlock()
		return s.GetSubscriptionPolicyView(""), fmt.Errorf("подписка %q не найдена", subID)
	}
	s.saveToDiskLocked()
	s.mu.Unlock()

	s.invalidateProbeCacheForProfiles(subProfIDs)
	if activeProfSubID == subID {
		s.hotReloadIfConnected()
	}
	return s.GetSubscriptionPolicyView(subID), nil
}

func (s *CoreService) invalidateProbeCacheForProfiles(profileIDs []string) {
	if len(profileIDs) == 0 {
		return
	}
	s.ensureProbeEngine()
	for _, id := range profileIDs {
		if s.quickPinger != nil {
			s.quickPinger.InvalidateLocation(id)
		}
		if s.urlTestCache != nil {
			s.urlTestCache.Delete(id)
		}
		if s.fullProber != nil {
			s.fullProber.InvalidateLocation(id)
		}
		if s.probeOrch != nil {
			s.probeOrch.InvalidateLocation(id)
		}
	}
}

// collectSubPingOverridesLocked builds per-subscription ping mode, endpoint, and owner-lock maps for batch ping execution.
// Always includes owner-locked modes/endpoints even when equal to global settings so manual mode selection cannot bypass LockPing.
func (s *CoreService) collectSubPingOverridesLocked() (map[string]probe.QuickPingMode, map[string]string, map[string]bool) {
	if len(s.subscriptions) == 0 {
		return nil, nil, nil
	}
	global := s.globalEffectivePolicyLocked()
	modes := make(map[string]probe.QuickPingMode, len(s.subscriptions))
	endpoints := make(map[string]string, len(s.subscriptions))
	locked := make(map[string]bool, len(s.subscriptions))
	for _, sub := range s.subscriptions {
		eff := resolveEffectiveSubPolicy(global, sub)
		isLocked := sub.OwnerPolicy != nil && sub.OwnerPolicy.LockPing
		if isLocked {
			locked[sub.ID] = true
			if eff.PingMode != "" {
				modes[sub.ID] = probe.NormalizeQuickPingMode(eff.PingMode)
			}
			if eff.CustomPingURL != "" {
				endpoints[sub.ID] = eff.CustomPingURL
			}
			continue
		}
		if eff.PingMode != "" && eff.PingMode != global.PingMode {
			modes[sub.ID] = probe.NormalizeQuickPingMode(eff.PingMode)
		}
		if eff.CustomPingURL != "" && eff.CustomPingURL != global.CustomPingURL {
			endpoints[sub.ID] = eff.CustomPingURL
		}
	}
	if len(modes) == 0 {
		modes = nil
	}
	if len(endpoints) == 0 {
		endpoints = nil
	}
	if len(locked) == 0 {
		locked = nil
	}
	return modes, endpoints, locked
}

func (s *CoreService) effectiveDNSForProfile(chosen Profile) (dnsconfig.Config, error) {
	s.ensureDNSManager()
	base := s.dnsMgr.Config()
	if chosen.SubID == "" {
		return base, nil
	}
	// Resolve effective policy strictly WHILE holding s.mu.RLock() (zero unlocked pointer read).
	s.mu.RLock()
	global := s.globalEffectivePolicyLocked()
	var eff *EffectiveSubscriptionPolicy
	var dnsLocked bool
	for i := range s.subscriptions {
		if s.subscriptions[i].ID == chosen.SubID {
			e := resolveEffectiveSubPolicy(global, s.subscriptions[i])
			eff = &e
			dnsLocked = s.subscriptions[i].OwnerPolicy != nil && s.subscriptions[i].OwnerPolicy.LockDNS
			break
		}
	}
	s.mu.RUnlock()
	if eff == nil {
		return base, nil
	}
	if eff.DNSMode != "" {
		base.Mode = dnsconfig.Mode(eff.DNSMode)
	}
	// xhigh #1 fix: unconditionally assign base.CustomURL when DNS is locked or mode=custom, and validate resolved custom DNS via dnsconfig.Manager!
	if dnsLocked || base.Mode == dnsconfig.ModeCustom || eff.CustomDNS != "" {
		base.CustomURL = eff.CustomDNS
	}
	if base.Mode == dnsconfig.ModeCustom {
		if strings.TrimSpace(base.CustomURL) == "" {
			return base, errors.New("режим DNS custom подписки не содержит валидного DNS-адреса")
		}
		if _, verr := dnsconfig.NewManager(dnsconfig.DefaultConfig()).Update(base); verr != nil {
			return base, fmt.Errorf("некорректный DNS-адрес подписки: %w", verr)
		}
	}
	return base, nil
}

func (s *CoreService) effectiveTunnelModeForProfileLocked(chosen Profile) (tunnel.TunnelMode, bool) {
	if chosen.SubID == "" {
		return "", false
	}
	global := s.globalEffectivePolicyLocked()
	for _, sub := range s.subscriptions {
		if sub.ID == chosen.SubID {
			eff := resolveEffectiveSubPolicy(global, sub)
			locked := sub.OwnerPolicy != nil && sub.OwnerPolicy.LockTunnel
			if locked {
				// Fail-closed: return the authoritative owner mode verbatim so PrepareWithModeOverride rejects empty/invalid locks!
				return tunnel.TunnelMode(sub.OwnerPolicy.TunnelMode), true
			}
			if eff.TunnelMode != "" && eff.TunnelMode != global.TunnelMode {
				return tunnel.TunnelMode(eff.TunnelMode), false
			}
			break
		}
	}
	return "", false
}

func (s *CoreService) effectiveRoutingForSubLocked(subID string) string {
	if subID == "" {
		return ""
	}
	global := s.globalEffectivePolicyLocked()
	for _, sub := range s.subscriptions {
		if sub.ID == subID {
			eff := resolveEffectiveSubPolicy(global, sub)
			if eff.RoutingProfile != "" && eff.RoutingProfile != global.RoutingProfile {
				return eff.RoutingProfile
			}
			break
		}
	}
	return ""
}

func (s *CoreService) isSubAutoRefreshDue(sub Subscription, globalAuto bool, globalIntervalHrs int) (enabled bool, interval time.Duration) {
	s.mu.RLock()
	global := s.globalEffectivePolicyLocked()
	s.mu.RUnlock()
	global.AutoUpdateEnabled = globalAuto
	if globalIntervalHrs > 0 {
		global.UpdateIntervalHours = globalIntervalHrs
	}
	eff := resolveEffectiveSubPolicy(global, sub)
	hrs := eff.UpdateIntervalHours
	if hrs < 1 {
		hrs = 6
	}
	return eff.AutoUpdateEnabled, time.Duration(hrs) * time.Hour
}
