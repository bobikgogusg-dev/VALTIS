package core

import (
	"strings"
)

// ClientIdentityPreset describes one built-in proxy client spoof identity (User-Agent + display label).
type ClientIdentityPreset struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	UserAgent   string `json:"userAgent"`
	Description string `json:"description"`
}

// ClientIdentityPresets lists all supported proxy client User-Agent camouflage profiles.
var ClientIdentityPresets = []ClientIdentityPreset{
	{
		ID:          "valtis",
		Label:       "VALTIS (по умолчанию)",
		UserAgent:   "Valtis/1.5.1",
		Description: "Родной User-Agent Valtis (по умолчанию выдает себя строго как Valtis; совместимый фолбэк срабатывает только при отказе панели)",
	},
	{
		ID:          "valtis_compat",
		Label:       "VALTIS + Совместимость (Happ/sing-box)",
		UserAgent:   "Valtis/1.5.1 (Happ/4.7.2; sing-box; v2rayN; HiddifyNext)",
		Description: "Гибридный User-Agent для панелей, которые отдают JSON/AUTO только при наличии Happ/sing-box в заголовке",
	},
	{
		ID:          "happ",
		Label:       "Happ",
		UserAgent:   "Happ/4.7.2/Windows",
		Description: "Маскируется под Happ для панелей с выдачей Happ-специфичных подписок и заголовков",
	},
	{
		ID:          "hiddify",
		Label:       "Hiddify Next",
		UserAgent:   "HiddifyNext/2.5.7 (Windows)",
		Description: "Маскируется под Hiddify Next для получения sing-box/AnyTLS подписок",
	},
	{
		ID:          "v2rayn",
		Label:       "v2rayN",
		UserAgent:   "v2rayN/7.10",
		Description: "Маскируется под v2rayN (классический формат VLESS/XHTTP/Reality)",
	},
	{
		ID:          "clash",
		Label:       "Clash Meta / Mihomo",
		UserAgent:   "clash-verge/v2.0.3 mihomo/1.19",
		Description: "Маскируется под Clash Meta / Mihomo для YAML-подписок",
	},
	{
		ID:          "singbox",
		Label:       "sing-box",
		UserAgent:   "sing-box/1.14.0",
		Description: "Чистый User-Agent sing-box для JSON-конфигов",
	},
	{
		ID:          "custom",
		Label:       "Свое название (Custom)",
		UserAgent:   "",
		Description: "Любой собственный User-Agent и название клиента",
	},
}

// ResolveClientUserAgent returns the effective User-Agent and whether fallback should stay strict.
func ResolveClientUserAgent(mode, customName string) (ua string, strict bool) {
	m := strings.ToLower(strings.TrimSpace(mode))
	custom := sanitizeCustomClientName(customName)
	switch m {
	case "", "valtis":
		return ClientIdentityPresets[0].UserAgent, false
	case "valtis_compat":
		return ClientIdentityPresets[1].UserAgent, false
	case "happ":
		return "Happ/4.7.2/Windows", true
	case "hiddify":
		return "HiddifyNext/2.5.7 (Windows)", true
	case "v2rayn":
		return "v2rayN/7.10", true
	case "clash":
		return "clash-verge/v2.0.3 mihomo/1.19", true
	case "singbox":
		return "sing-box/1.14.0", true
	case "custom":
		if custom != "" {
			return custom, true
		}
		return ClientIdentityPresets[0].UserAgent, false
	default:
		return ClientIdentityPresets[0].UserAgent, false
	}
}

// ResolveClientDisplayTitle returns the spoofed display name when the user overrides the client identity.
func ResolveClientDisplayTitle(mode, customName string) string {
	m := strings.ToLower(strings.TrimSpace(mode))
	custom := sanitizeCustomClientName(customName)
	switch m {
	case "happ":
		return "Happ"
	case "hiddify":
		return "Hiddify Next"
	case "v2rayn":
		return "v2rayN"
	case "clash":
		return "Clash Meta"
	case "singbox":
		return "sing-box"
	case "custom":
		if custom != "" {
			if idx := strings.IndexAny(custom, "/ ("); idx > 0 {
				return strings.TrimSpace(custom[:idx])
			}
			return custom
		}
		return "VALTIS"
	default:
		return "VALTIS"
	}
}

// GetClientIdentityPresets returns all selectable client identity / User-Agent presets for UI.
func (s *CoreService) GetClientIdentityPresets() []ClientIdentityPreset {
	out := make([]ClientIdentityPreset, len(ClientIdentityPresets))
	copy(out, ClientIdentityPresets)
	return out
}

// AttachWindowControlHooks connects live Wails v3 window resize and title setters without exporting func types in bindings.
func AttachWindowControlHooks(s *CoreService, resizeFn func(w, h int), titleFn func(title string)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.windowResizeFn = resizeFn
	s.windowTitleFn = titleFn
	s.mu.Unlock()
}

// SetClientIdentity persists client identity spoofing (preset or custom User-Agent / name).
func (s *CoreService) SetClientIdentity(mode, customName string) ClientSettings {
	m := strings.ToLower(strings.TrimSpace(mode))
	valid := false
	for _, p := range ClientIdentityPresets {
		if p.ID == m {
			valid = true
			break
		}
	}
	if !valid {
		m = "valtis"
	}
	clean := sanitizeCustomClientName(customName)
	s.mu.Lock()
	s.settings.ClientIdentityMode = m
	s.settings.CustomClientName = clean
	s.saveToDiskLocked()
	cp := s.settings
	titleFn := s.windowTitleFn
	s.mu.Unlock()
	if titleFn != nil {
		titleFn(ResolveClientDisplayTitle(m, clean))
	}
	s.triggerTrayRefresh()
	if s.engine != nil {
		ua, _ := ResolveClientUserAgent(m, clean)
		s.engine.AppendLog("INFO", "[IDENTITY] Активный профиль клиента: "+m+" (UA: "+ua+")")
	}
	return cp
}

// SetHideServerIPs toggles user preference for masking server IP addresses on unlocked subscriptions.
// Subscriptions whose owner set hide-server-ip remain masked regardless of this toggle.
func (s *CoreService) SetHideServerIPs(hidden bool) ClientSettings {
	s.mu.Lock()
	v := hidden
	s.settings.HideServerIPs = &v
	s.saveToDiskLocked()
	cp := s.settings
	s.mu.Unlock()
	return cp
}

// SetAnimationsEnabled persists the global UI Animations ON/OFF toggle.
func (s *CoreService) SetAnimationsEnabled(enabled bool) ClientSettings {
	s.mu.Lock()
	v := enabled
	s.settings.AnimationsEnabled = &v
	s.saveToDiskLocked()
	cp := s.settings
	s.mu.Unlock()
	return cp
}

// PersistWindowSizeOnly persists user-customized desktop window dimensions (clamped to safe bounds)
// WITHOUT invoking live window resize (safe inside WindowClosing hooks).
func (s *CoreService) PersistWindowSizeOnly(width, height int) ClientSettings {
	if width < 640 {
		width = 640
	}
	if width > 3840 {
		width = 3840
	}
	if height < 460 {
		height = 460
	}
	if height > 2160 {
		height = 2160
	}
	s.mu.Lock()
	s.settings.WindowWidth = width
	s.settings.WindowHeight = height
	s.saveToDiskLocked()
	cp := s.settings
	s.mu.Unlock()
	return cp
}

// SaveWindowSize persists user-customized desktop window dimensions (clamped to safe bounds)
// and resizes the live Wails window immediately.
func (s *CoreService) SaveWindowSize(width, height int) ClientSettings {
	cp := s.PersistWindowSizeOnly(width, height)
	s.mu.RLock()
	resizeFn := s.windowResizeFn
	s.mu.RUnlock()
	if resizeFn != nil {
		resizeFn(cp.WindowWidth, cp.WindowHeight)
	}
	return cp
}

// ResetWindowSize clears persisted custom window dimensions back to automatic DPI-aware defaults.
func (s *CoreService) ResetWindowSize() ClientSettings {
	s.mu.Lock()
	s.settings.WindowWidth = 0
	s.settings.WindowHeight = 0
	s.saveToDiskLocked()
	cp := s.settings
	resizeFn := s.windowResizeFn
	s.mu.Unlock()
	if resizeFn != nil {
		resizeFn(1120, 740)
	}
	return cp
}
