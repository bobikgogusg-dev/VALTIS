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
	UIMode                 string               `json:"uiMode"`                           // "minimal" (default) | "expanded"
	AccentColor            string               `json:"accentColor"`                      // "#00FFFF" default or custom #RRGGBB
	ThemePreset            string               `json:"themePreset,omitempty"`            // "obsidian" (default) | "midnight" | "carbon" | "slate" | "amoled"
	CornerRadius           string               `json:"cornerRadius,omitempty"`           // "rounded" (default) | "sharp" | "soft"
	ListDensity            string               `json:"listDensity"`                      // "compact" | "normal" | "spacious"
	FontScale              int                  `json:"fontScale"`                        // 90 | 100 | 110
	ShowRouteMap           bool                 `json:"showRouteMap"`                     // Show 3D/2D Route Map card on Main
	RouteMapMode           string               `json:"routeMapMode"`                     // "3d" | "2d" (persisted across restarts!)
	RouteMapCollapsed      bool                 `json:"routeMapCollapsed"`                // Persisted Route Map collapse state
	ShowTrafficBar         bool                 `json:"showTrafficBar"`                   // Show top traffic bar on Main
	TrafficBarStyle        string               `json:"trafficBarStyle"`                  // "happ" | "cards" | "compact" | "minimal"
	ShowStatusBar          bool                 `json:"showStatusBar"`                    // Show bottom status bar
	ShowProtocolColumn     *bool                `json:"showProtocolColumn,omitempty"`     // Show protocol column in server list (default true)
	ShowFlags              *bool                `json:"showFlags,omitempty"`              // Show country flags/icons in server list (default true)
	PingErrorStyle         string               `json:"pingErrorStyle,omitempty"`         // "question" (? default) | "na" (Н/Д)
	AnnouncementBadgeStyle string               `json:"announcementBadgeStyle,omitempty"` // "exclamation" (! default) | "count" | "dot"
	BeginnerTourCompleted  bool                 `json:"beginnerTourCompleted"`            // Tracks completion of "Я новичок" tour
	ExpiryFormat           string               `json:"expiryFormat"`                     // "date_days" (default) | "days_only" | "date_only" | "countdown" | "hidden"
	ExpiryBadgeStyle       string               `json:"expiryBadgeStyle"`                 // "badge" (default) | "pill" | "text"
	ExpiryWarnDays         int                  `json:"expiryWarnDays"`                   // Days remaining for yellow warning (default 7, range 1..60)
	ExpiryLabel            string               `json:"expiryLabel"`                      // Optional custom prefix before expiry date/days (max 24 chars)
	PingDisplayStyle         string               `json:"pingDisplayStyle"`                   // "exact_source" | "signal_ms" | "quality_ms" | "detailed" | "minimal" | "availability"
	WallpaperEnabled         bool                 `json:"wallpaperEnabled"`                   // Master on/off toggle for background wallpaper (false by default!)
	WallpaperGlassEnabled    *bool                `json:"wallpaperGlassEnabled,omitempty"`    // Enable Obsidian Glass panel translucency when wallpaper is ON (default true)
	WallpaperID              string               `json:"wallpaperId,omitempty"`              // "valtis-obsidian-peaks" (remembered preset) | "none" | "custom" | 58 preset IDs
	WallpaperDimming         int                  `json:"wallpaperDimming"`                 // 20..90 (default 56) dark scrim opacity %
	WallpaperBlur            int                  `json:"wallpaperBlur"`                    // 0..20 (default 2) px background blur (no omitempty so 0 round-trips!)
	WallpaperGlassOpacity    int                  `json:"wallpaperGlassOpacity"`            // 25..95 (default 68) surface opacity % (lower = more transparent)
	WallpaperSyncTheme       *bool                `json:"wallpaperSyncTheme,omitempty"`     // Auto-adapt surface theme & accent to chosen wallpaper (default true)
	WallpaperPerformanceMode bool                 `json:"wallpaperPerformanceMode"`         // Disable backdrop-filter blur for max FPS on low-end GPUs
	CustomWallpaperName      string               `json:"customWallpaperName,omitempty"`    // Filename of uploaded custom wallpaper
	ProtocolFilters          []ProtocolFilterChip `json:"protocolFilters,omitempty"`          // Customizable protocol & transport filter bar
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
	tProto := true
	tFlags := true
	tSyncTheme := true
	tGlass := true
	return AppearanceSettings{
		UIMode:                   "minimal",
		AccentColor:              "#00FFFF",
		ThemePreset:              "obsidian",
		CornerRadius:             "rounded",
		ListDensity:              "normal",
		FontScale:                100,
		ShowRouteMap:             true,
		RouteMapMode:             "3d",
		RouteMapCollapsed:        false,
		ShowTrafficBar:           true,
		TrafficBarStyle:          "happ",
		ShowStatusBar:            true,
		ShowProtocolColumn:       &tProto,
		ShowFlags:                &tFlags,
		PingErrorStyle:           "question",
		AnnouncementBadgeStyle:   "exclamation",
		BeginnerTourCompleted:    false,
		ExpiryFormat:             "date_days",
		ExpiryBadgeStyle:         "badge",
		ExpiryWarnDays:           7,
		ExpiryLabel:              "",
		PingDisplayStyle:         "exact_source",
		WallpaperEnabled:         false,
		WallpaperGlassEnabled:    &tGlass,
		WallpaperID:              "valtis-obsidian-peaks",
		WallpaperDimming:         56,
		WallpaperBlur:            2,
		WallpaperGlassOpacity:    68,
		WallpaperSyncTheme:       &tSyncTheme,
		WallpaperPerformanceMode: false,
		CustomWallpaperName:      "",
		ProtocolFilters:          DefaultProtocolFilters(),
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
	switch strings.ToLower(strings.TrimSpace(out.UIMode)) {
	case "expanded":
		out.UIMode = "expanded"
	default:
		out.UIMode = "minimal"
	}
	out.AccentColor = strings.ToUpper(strings.TrimSpace(out.AccentColor))
	if !hexColorRe.MatchString(out.AccentColor) {
		out.AccentColor = "#00FFFF"
	}
	switch strings.ToLower(strings.TrimSpace(out.ThemePreset)) {
	case "obsidian", "midnight", "carbon", "slate", "amoled":
		out.ThemePreset = strings.ToLower(strings.TrimSpace(out.ThemePreset))
	default:
		out.ThemePreset = "obsidian"
	}
	switch strings.ToLower(strings.TrimSpace(out.CornerRadius)) {
	case "sharp", "rounded", "soft":
		out.CornerRadius = strings.ToLower(strings.TrimSpace(out.CornerRadius))
	default:
		out.CornerRadius = "rounded"
	}
	if out.ShowProtocolColumn == nil {
		v := true
		out.ShowProtocolColumn = &v
	}
	if out.ShowFlags == nil {
		v := true
		out.ShowFlags = &v
	}
	switch strings.ToLower(strings.TrimSpace(out.PingErrorStyle)) {
	case "question", "na":
		out.PingErrorStyle = strings.ToLower(strings.TrimSpace(out.PingErrorStyle))
	default:
		out.PingErrorStyle = "question"
	}
	switch strings.ToLower(strings.TrimSpace(out.AnnouncementBadgeStyle)) {
	case "exclamation", "count", "dot":
		out.AnnouncementBadgeStyle = strings.ToLower(strings.TrimSpace(out.AnnouncementBadgeStyle))
	default:
		out.AnnouncementBadgeStyle = "exclamation"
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
	switch strings.ToLower(strings.TrimSpace(out.PingDisplayStyle)) {
	case "exact_source", "signal_ms", "quality_ms", "detailed", "minimal", "availability":
		out.PingDisplayStyle = strings.ToLower(strings.TrimSpace(out.PingDisplayStyle))
	default:
		out.PingDisplayStyle = "exact_source"
	}
	out.WallpaperID = normalizeWallpaperID(out.WallpaperID)
	if out.WallpaperID == "none" {
		out.WallpaperEnabled = false
	}
	if out.WallpaperDimming <= 0 {
		out.WallpaperDimming = 56
	} else if out.WallpaperDimming < 20 {
		out.WallpaperDimming = 20
	} else if out.WallpaperDimming > 90 {
		out.WallpaperDimming = 90
	}
	if out.WallpaperBlur < 0 {
		out.WallpaperBlur = 0
	} else if out.WallpaperBlur > 20 {
		out.WallpaperBlur = 20
	}
	if out.WallpaperGlassEnabled == nil {
		v := true
		out.WallpaperGlassEnabled = &v
	}
	if out.WallpaperGlassOpacity <= 0 {
		out.WallpaperGlassOpacity = 68
	} else if out.WallpaperGlassOpacity < 25 {
		out.WallpaperGlassOpacity = 25
	} else if out.WallpaperGlassOpacity > 95 {
		out.WallpaperGlassOpacity = 95
	}
	if out.WallpaperSyncTheme == nil {
		v := true
		out.WallpaperSyncTheme = &v
	}
	out.CustomWallpaperName = SanitizeExpiryLabel(out.CustomWallpaperName)
	out.ProtocolFilters = normalizeProtocolFilters(out.ProtocolFilters)
	return out
}

func normalizeWallpaperID(raw string) string {
	id := strings.ToLower(strings.TrimSpace(raw))
	if cleanCustom := sanitizeCustomWallpaperID(id); cleanCustom != "" {
		return cleanCustom
	}
	switch id {
	case "none", "custom",
		// 15 flagship & curated VALTIS scenic landscapes
		"valtis-obsidian-peaks",
		"nordic-aurora",
		"iceland-basalt",
		"glacier-cavern",
		"dolomites-dusk",
		"fuji-midnight",
		"patagonia-storm",
		"misty-taiga",
		"crimson-horizon",
		"abyssal-ocean",
		"tokyo-rain",
		"seoul-dusk",
		"nordic-bridge",
		"milky-way-ridge",
		"orbital-horizon",
		// 16 additional verified NASA Public Domain space & orbital scenes
		"orbital-sunrise",
		"europe-night-orbit",
		"patagonia-glacier-fjord",
		"andromeda-starfield",
		"whirlpool-galaxy",
		"jwst-carina-cliffs",
		"hubble-pillars-infrared",
		"crimson-nebula-ridge",
		"mystic-mountain-pillars",
		"sapphire-bubble-nebula",
		"iss-emerald-aurora",
		"iss-horizon-aurora",
		"veil-nebula-filaments",
		"cassini-saturn-rings",
		"deep-spiral-galaxy",
		"iss-golden-metropolis",
		// 12 surreal / otherworldly QHD studio renders
		"surreal-event-horizon",
		"surreal-aether-monolith",
		"surreal-solar-eclipse",
		"surreal-bioluminescent-abyss",
		"surreal-astral-portal",
		"surreal-quantum-silk",
		"surreal-shattered-moon",
		"surreal-liquid-mercury-dunes",
		"surreal-obsidian-geode",
		"surreal-sky-islands",
		"surreal-astral-cathedral",
		"surreal-nebula-rift",
		// 15 infinite-8K procedural studio canvases
		"proc-obsidian-topo",
		"proc-titanium-silk",
		"proc-nordic-mesh",
		"proc-carbon-weave",
		"proc-deep-starfield",
		"proc-horizon-waves",
		"proc-glacial-facets",
		"proc-emerald-canopy",
		"proc-amber-dune-lines",
		"proc-isometric-monoliths",
		"proc-solar-rings",
		"proc-violet-dusk-silk",
		"proc-prism-refraction",
		"proc-arctic-isobars",
		"proc-velvet-monochrome":
		return id
	default:
		return "valtis-obsidian-peaks"
	}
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
