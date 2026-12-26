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
}

var hexColorRe = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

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
