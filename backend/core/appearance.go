package core

import (
	"regexp"
	"strings"
)

// AppearanceSettings stores user UI customization preferences persisted in DPAPI storage.
// These settings are global to the desktop client (never tied to a single subscription).
type AppearanceSettings struct {
	AccentColor           string `json:"accentColor"`           // "#00FFFF" default or custom #RRGGBB
	ListDensity           string `json:"listDensity"`           // "compact" | "normal" | "spacious"
	FontScale             int    `json:"fontScale"`             // 90 | 100 | 110
	ShowRouteMap          bool   `json:"showRouteMap"`          // Show 3D/2D Route Map card on Main
	ShowTrafficBar        bool   `json:"showTrafficBar"`        // Show top traffic bar on Main
	ShowStatusBar         bool   `json:"showStatusBar"`         // Show bottom status bar
	BeginnerTourCompleted bool   `json:"beginnerTourCompleted"` // Tracks completion of "Я новичок" tour
	ExpiryFormat          string `json:"expiryFormat"`          // "date_days" (default) | "days_only" | "date_only" | "countdown" | "hidden"
	ExpiryBadgeStyle      string `json:"expiryBadgeStyle"`      // "badge" (default) | "pill" | "text"
	ExpiryWarnDays        int    `json:"expiryWarnDays"`        // Days remaining for yellow warning (default 7, range 1..60)
	ExpiryLabel           string `json:"expiryLabel"`           // Optional custom prefix before expiry date/days (max 24 chars)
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
		ShowTrafficBar:        true,
		ShowStatusBar:         true,
		BeginnerTourCompleted: false,
		ExpiryFormat:          "date_days",
		ExpiryBadgeStyle:      "badge",
		ExpiryWarnDays:        7,
		ExpiryLabel:           "",
	}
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
