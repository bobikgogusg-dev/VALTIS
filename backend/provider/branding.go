package provider

import (
	"net/url"
	"strings"
)

// BrandColors defines dynamic CSS color tokens applied at runtime without client rebuild.
type BrandColors struct {
	Primary   string `json:"primary"`
	Secondary string `json:"secondary,omitempty"`
	Bg        string `json:"bg"`
	Surface   string `json:"surface,omitempty"`
	Text      string `json:"text,omitempty"`
}

// BrandConfig controls whitelabel identity in the desktop UI.
type BrandConfig struct {
	Name          string      `json:"name"`
	LogoURL       string      `json:"logo_url,omitempty"`
	Colors        BrandColors `json:"colors"`
	ShowPoweredBy *bool       `json:"show_powered_by,omitempty"`
	SupportURL    string      `json:"support_url,omitempty"`
}

// DefaultBrand returns the vanilla VALTIS_NEXT visual identity.
func DefaultBrand() BrandConfig {
	show := false
	return BrandConfig{
		Name: "VALTIS_NEXT",
		Colors: BrandColors{
			Primary:   "#00FFFF",
			Secondary: "#00FFAA",
			Bg:        "#050505",
			Surface:   "#121212",
			Text:      "#FFFFFF",
		},
		ShowPoweredBy: &show,
	}
}

// Normalize fills missing branding fields from vanilla VALTIS defaults and validates colors & URLs.
func (b BrandConfig) Normalize(isProvider bool) BrandConfig {
	def := DefaultBrand()
	out := b
	out.Name = strings.TrimSpace(out.Name)
	if out.Name == "" {
		out.Name = def.Name
	}
	out.Colors.Primary = sanitizeHex(out.Colors.Primary, def.Colors.Primary)
	out.Colors.Secondary = sanitizeHex(out.Colors.Secondary, def.Colors.Secondary)
	out.Colors.Bg = sanitizeHex(out.Colors.Bg, def.Colors.Bg)
	out.Colors.Surface = sanitizeHex(out.Colors.Surface, def.Colors.Surface)
	out.Colors.Text = sanitizeHex(out.Colors.Text, def.Colors.Text)
	out.SupportURL = sanitizeSupportURL(out.SupportURL)
	out.LogoURL = sanitizeLogoURL(out.LogoURL)
	if out.ShowPoweredBy == nil {
		v := isProvider
		out.ShowPoweredBy = &v
	}
	return out
}

func sanitizeSupportURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 2048 || strings.ContainsAny(s, "\r\n\t ") {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "tg":
		if u.Host == "" && strings.ToLower(u.Scheme) == "https" {
			return ""
		}
		return s
	default:
		return ""
	}
}

func sanitizeLogoURL(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 256*1024 || strings.ContainsAny(s, "\r\n") {
		return ""
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "data:image/png;base64,") ||
		strings.HasPrefix(low, "data:image/jpeg;base64,") ||
		strings.HasPrefix(low, "data:image/webp;base64,") {
		return s
	}
	u, err := url.Parse(s)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" {
		return ""
	}
	if isDisallowedProviderHost(u.Hostname()) {
		return ""
	}
	return s
}

func sanitizeHex(raw, fallback string) string {
	s := strings.TrimSpace(raw)
	if len(s) != 7 || s[0] != '#' {
		return fallback
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return fallback
		}
	}
	return strings.ToUpper(s)
}
