package core

import (
	"regexp"
	"strings"
)

// ProtocolFilterChip configures one customizable chip in the ServerList protocol/transport filter bar.
type ProtocolFilterChip struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	MatchType  string `json:"matchType"`  // "all" | "protocol" | "transport" | "feature"
	MatchValue string `json:"matchValue"` // e.g. "vless", "xhttp", "vision", "grpc", "mlkem", "json"
	Hidden     bool   `json:"hidden,omitempty"`
	Custom     bool   `json:"custom,omitempty"`
}

// DefaultProtocolFilters returns the curated default filter bar ordered cleanly from VLESS down to the end,
// including enhanced transports & features (XHTTP, Vision, gRPC, WS, HTTPUpgrade, ML-KEM, JSON/Auto).
func DefaultProtocolFilters() []ProtocolFilterChip {
	return []ProtocolFilterChip{
		{ID: "ALL", Label: "Все", MatchType: "all", MatchValue: "all"},
		{ID: "proto:vless", Label: "VLESS", MatchType: "protocol", MatchValue: "vless"},
		{ID: "tr:xhttp", Label: "XHTTP", MatchType: "transport", MatchValue: "xhttp"},
		{ID: "tr:vision", Label: "Vision", MatchType: "transport", MatchValue: "vision"},
		{ID: "tr:grpc", Label: "gRPC", MatchType: "transport", MatchValue: "grpc"},
		{ID: "tr:ws", Label: "WS", MatchType: "transport", MatchValue: "ws"},
		{ID: "tr:httpupgrade", Label: "HTTPUpgrade", MatchType: "transport", MatchValue: "httpupgrade"},
		{ID: "feat:mlkem", Label: "ML-KEM", MatchType: "feature", MatchValue: "mlkem"},
		{ID: "feat:json", Label: "JSON / Auto", MatchType: "feature", MatchValue: "json"},
		{ID: "proto:valtis-aegis", Label: "VALTIS-Aegis", MatchType: "protocol", MatchValue: "valtis-aegis"},
		{ID: "proto:anytls", Label: "AnyTLS", MatchType: "protocol", MatchValue: "anytls"},
		{ID: "proto:trojan", Label: "Trojan", MatchType: "protocol", MatchValue: "trojan"},
		{ID: "proto:vmess", Label: "VMess", MatchType: "protocol", MatchValue: "vmess"},
		{ID: "proto:shadowsocks", Label: "SS", MatchType: "protocol", MatchValue: "shadowsocks"},
		{ID: "proto:hysteria2", Label: "HY2", MatchType: "protocol", MatchValue: "hysteria2"},
		{ID: "proto:tuic", Label: "TUIC", MatchType: "protocol", MatchValue: "tuic"},
		{ID: "proto:wireguard", Label: "WG", MatchType: "protocol", MatchValue: "wireguard"},
		{ID: "proto:amneziawg", Label: "AWG", MatchType: "protocol", MatchValue: "amneziawg"},
	}
}

// AppearanceSettings stores user UI customization preferences persisted in DPAPI storage.
// These settings are global to the desktop client (never tied to a single subscription).
type AppearanceSettings struct {
	AccentColor           string               `json:"accentColor"`                 // "#00FFFF" default or custom #RRGGBB
	ListDensity           string               `json:"listDensity"`                 // "compact" | "normal" | "spacious"
	FontScale             int                  `json:"fontScale"`                   // 90 | 100 | 110
	ShowRouteMap          bool                 `json:"showRouteMap"`                // Show 3D/2D Route Map card on Main
	RouteMapMode          string               `json:"routeMapMode"`                // "3d" | "2d" (persisted across restarts!)
	RouteMapCollapsed     bool                 `json:"routeMapCollapsed"`           // Persisted Route Map collapse state
	ShowTrafficBar        bool                 `json:"showTrafficBar"`              // Show top traffic bar on Main
	TrafficBarStyle       string               `json:"trafficBarStyle"`             // "happ" | "cards" | "compact" | "minimal"
	ShowStatusBar         bool                 `json:"showStatusBar"`               // Show bottom status bar
	BeginnerTourCompleted bool                 `json:"beginnerTourCompleted"`       // Tracks completion of "Я новичок" tour
	ExpiryFormat          string               `json:"expiryFormat"`                // "date_days" (default) | "days_only" | "date_only" | "countdown" | "hidden"
	ExpiryBadgeStyle      string               `json:"expiryBadgeStyle"`            // "badge" (default) | "pill" | "text"
	ExpiryWarnDays        int                  `json:"expiryWarnDays"`              // Days remaining for yellow warning (default 7, range 1..60)
	ExpiryLabel           string               `json:"expiryLabel"`                 // Optional custom prefix before expiry date/days (max 24 chars)
	ProtocolFilters       []ProtocolFilterChip `json:"protocolFilters,omitempty"`   // Customizable protocol & transport filter bar
}

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// NormalizeExpiryFormat validates subscription expiry display format.
func NormalizeExpiryFormat(raw string, allowEmpty bool) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "date_days", "days_only", "date_only", "countdown", "hidden":
		return strings.ToLower(strings.TrimSpace(raw))
	case "":
		if allowEmpty {
			return ""
		}
		return "date_days"
	default:
		if allowEmpty {
			return ""
		}
		return "date_days"
	}
}

// SanitizeExpiryLabel trims and bounds custom expiry prefix labels.
func SanitizeExpiryLabel(raw string) string {
	clean := strings.TrimSpace(raw)
	clean = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, clean)
	runes := []rune(clean)
	if len(runes) > 24 {
		clean = string(runes[:24])
	}
	return clean
}

// DefaultAppearanceSettings returns the clean Linear/Mullvad cyan baseline.
func DefaultAppearanceSettings() AppearanceSettings {
	return AppearanceSettings{
		AccentColor:           "#00FFFF",
		ListDensity:           "normal",
		FontScale:             100,
		ShowRouteMap:          true,
		RouteMapMode:          "3d",
		RouteMapCollapsed:     false,
		ShowTrafficBar:        true,
		TrafficBarStyle:       "happ",
		ShowStatusBar:         true,
		BeginnerTourCompleted: false,
		ExpiryFormat:          "date_days",
		ExpiryBadgeStyle:      "badge",
		ExpiryWarnDays:        7,
		ExpiryLabel:           "",
		ProtocolFilters:       DefaultProtocolFilters(),
	}
}

func normalizeProtocolFilters(in []ProtocolFilterChip) []ProtocolFilterChip {
	if len(in) == 0 {
		return DefaultProtocolFilters()
	}
	out := make([]ProtocolFilterChip, 0, len(in))
	seen := make(map[string]bool, len(in))
	hasAll := false
	for _, c := range in {
		id := strings.TrimSpace(c.ID)
		lbl := SanitizeExpiryLabel(c.Label)
		mt := strings.ToLower(strings.TrimSpace(c.MatchType))
		mv := strings.ToLower(strings.TrimSpace(c.MatchValue))
		if id == "" || lbl == "" || seen[id] {
			continue
		}
		switch mt {
		case "all", "protocol", "transport", "feature":
		default:
			continue
		}
		if mt == "all" {
			id = "ALL"
			mv = "all"
			c.Hidden = false
			hasAll = true
		} else if mv == "" {
			continue
		}
		seen[id] = true
		out = append(out, ProtocolFilterChip{
			ID:         id,
			Label:      lbl,
			MatchType:  mt,
			MatchValue: mv,
			Hidden:     c.Hidden,
			Custom:     c.Custom,
		})
		if len(out) >= 32 {
			break
		}
	}
	if len(out) == 0 {
		return DefaultProtocolFilters()
	}
	if !hasAll {
		out = append([]ProtocolFilterChip{{ID: "ALL", Label: "Все", MatchType: "all", MatchValue: "all"}}, out...)
	}
	return out
}

func normalizeAppearanceSettings(in AppearanceSettings) AppearanceSettings {
	out := in
	out.AccentColor = strings.ToUpper(strings.TrimSpace(out.AccentColor))
	if !hexColorRe.MatchString(out.AccentColor) {
		out.AccentColor = "#00FFFF"
	}
	switch strings.ToLower(strings.TrimSpace(out.ListDensity)) {
	case "compact", "normal", "spacious":
		out.ListDensity = strings.ToLower(strings.TrimSpace(out.ListDensity))
	default:
		out.ListDensity = "normal"
	}
	switch out.FontScale {
	case 90, 100, 110:
	default:
		out.FontScale = 100
	}
	switch strings.ToLower(strings.TrimSpace(out.RouteMapMode)) {
	case "2d", "3d":
		out.RouteMapMode = strings.ToLower(strings.TrimSpace(out.RouteMapMode))
	default:
		out.RouteMapMode = "3d"
	}
	switch strings.ToLower(strings.TrimSpace(out.TrafficBarStyle)) {
	case "happ", "cards", "compact", "minimal":
		out.TrafficBarStyle = strings.ToLower(strings.TrimSpace(out.TrafficBarStyle))
	default:
		out.TrafficBarStyle = "happ"
	}
	out.ExpiryFormat = NormalizeExpiryFormat(out.ExpiryFormat, false)
	switch strings.ToLower(strings.TrimSpace(out.ExpiryBadgeStyle)) {
	case "badge", "pill", "text":
		out.ExpiryBadgeStyle = strings.ToLower(strings.TrimSpace(out.ExpiryBadgeStyle))
	default:
		out.ExpiryBadgeStyle = "badge"
	}
	if out.ExpiryWarnDays <= 0 {
		out.ExpiryWarnDays = 7
	} else if out.ExpiryWarnDays > 60 {
		out.ExpiryWarnDays = 60
	}
	out.ExpiryLabel = SanitizeExpiryLabel(out.ExpiryLabel)
	out.ProtocolFilters = normalizeProtocolFilters(out.ProtocolFilters)
	return out
}

// GetAppearanceSettings returns the saved UI appearance configuration.
func (s *CoreService) GetAppearanceSettings() AppearanceSettings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.settings.Appearance == nil {
		return DefaultAppearanceSettings()
	}
	return normalizeAppearanceSettings(*s.settings.Appearance)
}

// UpdateAppearanceSettings validates and persists UI appearance preferences.
func (s *CoreService) UpdateAppearanceSettings(cfg AppearanceSettings) AppearanceSettings {
	norm := normalizeAppearanceSettings(cfg)
	s.mu.Lock()
	cp := norm
	s.settings.Appearance = &cp
	s.saveToDiskLocked()
	s.mu.Unlock()
	return norm
}

// ResetAppearanceSettings restores default VALTIS appearance while preserving BeginnerTourCompleted.
func (s *CoreService) ResetAppearanceSettings() AppearanceSettings {
	def := DefaultAppearanceSettings()
	s.mu.Lock()
	if s.settings.Appearance != nil {
		def.BeginnerTourCompleted = s.settings.Appearance.BeginnerTourCompleted
	}
	cp := def
	s.settings.Appearance = &cp
	s.saveToDiskLocked()
	s.mu.Unlock()
	return def
}
