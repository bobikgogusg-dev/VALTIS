package core

import (
	"errors"
	"net/url"
	"slices"
	"strings"
)

var (
	validCardFonts = []string{"sans", "mono", "bold", "wide", "italic", "cyber"}
	validSepStyles = []string{"none", "line", "glow", "dashed", "dots", "pill"}
)

// CardStyle controls per-location typography, accent colors, badges, and section dividers.
// Can be configured both directly inside VPN URI keys (`v_sep`, `v_font`, `v_color`, `v_badge`, `v_group`,
// or standalone `valtis-divider://` / `#--- Title ---` lines) and via the desktop UI customizer.
type CardStyle struct {
	Group    string `json:"group,omitempty"`
	Font     string `json:"font,omitempty"`     // "sans" | "mono" | "bold" | "wide" | "italic" | "cyber"
	Accent   string `json:"accent,omitempty"`   // hex "#00FFFF"
	Badge    string `json:"badge,omitempty"`    // short tag e.g. "VIP", "25G", "AI"
	SepStyle string `json:"sepStyle,omitempty"` // "none" | "line" | "glow" | "dashed" | "dots" | "pill"
	SepTitle string `json:"sepTitle,omitempty"` // divider label rendered above this card
	SepFont  string `json:"sepFont,omitempty"`  // "sans" | "mono" | "bold" | "wide" | "italic" | "cyber"
	SepColor string `json:"sepColor,omitempty"` // divider accent hex
}

// IsEmpty reports whether no visual customizations are set.
func (s *CardStyle) IsEmpty() bool {
	if s == nil {
		return true
	}
	return s.Group == "" &&
		(s.Font == "" || s.Font == "sans") &&
		s.Accent == "" &&
		s.Badge == "" &&
		(s.SepStyle == "" || s.SepStyle == "none") &&
		s.SepTitle == "" &&
		(s.SepFont == "" || s.SepFont == "sans") &&
		s.SepColor == ""
}

// Normalize sanitizes font names, separator styles, hex colors, and field lengths.
func (s *CardStyle) Normalize() {
	if s == nil {
		return
	}
	s.Group = trimMax(s.Group, 48)
	s.Badge = trimMax(s.Badge, 24)
	s.SepTitle = trimMax(s.SepTitle, 64)

	s.Font = strings.ToLower(strings.TrimSpace(s.Font))
	if s.Font != "" && !slices.Contains(validCardFonts, s.Font) {
		s.Font = "sans"
	}
	s.SepFont = strings.ToLower(strings.TrimSpace(s.SepFont))
	if s.SepFont != "" && !slices.Contains(validCardFonts, s.SepFont) {
		s.SepFont = "sans"
	}
	s.SepStyle = strings.ToLower(strings.TrimSpace(s.SepStyle))
	if s.SepStyle != "" && !slices.Contains(validSepStyles, s.SepStyle) {
		s.SepStyle = "line"
	}
	if s.SepTitle != "" && (s.SepStyle == "" || s.SepStyle == "none") {
		s.SepStyle = "glow"
	}
	s.Accent = sanitizeStyleHex(s.Accent)
	s.SepColor = sanitizeStyleHex(s.SepColor)
}

// ParseCardStyleFromURI extracts optional `v_*` visual customization parameters from any VPN URI
// without interfering with sing-box protocol fields. Returns (style, customIcon).
func ParseCardStyleFromURI(rawURI string) (*CardStyle, string) {
	qIdx := strings.Index(rawURI, "?")
	if qIdx < 0 {
		return nil, ""
	}
	qs := rawURI[qIdx+1:]
	if hashIdx := strings.Index(qs, "#"); hashIdx >= 0 {
		qs = qs[:hashIdx]
	}
	q, err := url.ParseQuery(qs)
	if err != nil {
		return nil, ""
	}

	st := &CardStyle{
		Group:    q.Get("v_group"),
		Font:     q.Get("v_font"),
		Accent:   q.Get("v_color"),
		Badge:    q.Get("v_badge"),
		SepStyle: q.Get("v_sep"),
		SepTitle: q.Get("v_sep_title"),
		SepFont:  q.Get("v_sep_font"),
		SepColor: q.Get("v_sep_color"),
	}
	st.Normalize()

	customIcon := ""
	if rawIcon := strings.TrimSpace(q.Get("v_icon")); rawIcon != "" {
		if strings.HasPrefix(rawIcon, "flag:") || strings.HasPrefix(rawIcon, "icon:") {
			customIcon = rawIcon
		} else if len(rawIcon) == 2 {
			customIcon = "flag:" + strings.ToUpper(rawIcon)
		} else {
			customIcon = "icon:" + strings.ToLower(rawIcon)
		}
	}

	if st.IsEmpty() {
		return nil, customIcon
	}
	return st, customIcon
}

// ParseDividerLine recognizes standalone subscription divider directives:
//   - valtis-divider://Title?style=glow&font=mono&color=%2300FFFF
//   - #--- Section Title ---
//   - === Section Title ===
func ParseDividerLine(line string) (*CardStyle, bool) {
	t := strings.TrimSpace(line)
	if t == "" {
		return nil, false
	}
	lower := strings.ToLower(t)
	if strings.HasPrefix(lower, "valtis-divider://") {
		rest := t[len("valtis-divider://"):]
		titlePart := rest
		queryPart := ""
		if qIdx := strings.Index(rest, "?"); qIdx >= 0 {
			titlePart = rest[:qIdx]
			queryPart = rest[qIdx+1:]
		}
		if dec, err := url.QueryUnescape(titlePart); err == nil {
			titlePart = dec
		}
		q, _ := url.ParseQuery(queryPart)
		st := &CardStyle{
			SepStyle: firstNonEmpty(q.Get("style"), firstNonEmpty(q.Get("sep"), "glow")),
			SepTitle: strings.TrimSpace(titlePart),
			SepFont:  firstNonEmpty(q.Get("font"), "wide"),
			SepColor: q.Get("color"),
			Group:    strings.TrimSpace(titlePart),
		}
		st.Normalize()
		return st, true
	}

	// #--- Title --- or === Title ===
	if (strings.HasPrefix(t, "#---") && strings.HasSuffix(t, "---")) ||
		(strings.HasPrefix(t, "===") && strings.HasSuffix(t, "===")) {
		clean := strings.Trim(t, "#=- \t")
		st := &CardStyle{
			SepStyle: "glow",
			SepTitle: clean,
			SepFont:  "wide",
			Group:    clean,
		}
		st.Normalize()
		return st, true
	}
	return nil, false
}

// BuildStyledURI injects CardStyle `v_*` query parameters into rawURI so users or providers
// can share or embed styled keys directly in subscriptions.
func BuildStyledURI(rawURI string, st *CardStyle, customIcon string) string {
	trimmed := strings.TrimSpace(rawURI)
	if trimmed == "" {
		return ""
	}
	frag := ""
	base := trimmed
	if hashIdx := strings.Index(base, "#"); hashIdx >= 0 {
		frag = base[hashIdx:]
		base = base[:hashIdx]
	}
	beforeQ := base
	q := url.Values{}
	if qIdx := strings.Index(base, "?"); qIdx >= 0 {
		beforeQ = base[:qIdx]
		if parsed, err := url.ParseQuery(base[qIdx+1:]); err == nil {
			q = parsed
		}
	}

	// Remove previous v_* params before applying updated ones
	for _, k := range []string{"v_group", "v_font", "v_color", "v_badge", "v_sep", "v_sep_title", "v_sep_font", "v_sep_color", "v_icon"} {
		q.Del(k)
	}
	if st != nil {
		cp := *st
		cp.Normalize()
		if cp.Group != "" {
			q.Set("v_group", cp.Group)
		}
		if cp.Font != "" && cp.Font != "sans" {
			q.Set("v_font", cp.Font)
		}
		if cp.Accent != "" {
			q.Set("v_color", cp.Accent)
		}
		if cp.Badge != "" {
			q.Set("v_badge", cp.Badge)
		}
		if cp.SepStyle != "" && cp.SepStyle != "none" {
			q.Set("v_sep", cp.SepStyle)
		}
		if cp.SepTitle != "" {
			q.Set("v_sep_title", cp.SepTitle)
		}
		if cp.SepFont != "" && cp.SepFont != "sans" {
			q.Set("v_sep_font", cp.SepFont)
		}
		if cp.SepColor != "" {
			q.Set("v_sep_color", cp.SepColor)
		}
	}
	if strings.HasPrefix(customIcon, "flag:") || strings.HasPrefix(customIcon, "icon:") {
		q.Set("v_icon", customIcon)
	}

	encoded := q.Encode()
	if encoded == "" {
		return beforeQ + frag
	}
	return beforeQ + "?" + encoded + frag
}

// SetProfileStyle persists custom card typography, accent color, badge, and divider for a profile.
func (s *CoreService) SetProfileStyle(profileID string, style CardStyle) ([]Profile, error) {
	style.Normalize()
	var stPtr *CardStyle
	if !style.IsEmpty() {
		cp := style
		stPtr = &cp
	}

	s.mu.Lock()
	found := false
	for i := range s.profiles {
		if s.profiles[i].ID == profileID {
			if locked, reason := s.isSubCustomizationLockedLocked(s.profiles[i].SubID); locked {
				s.mu.Unlock()
				return nil, errors.New(reason)
			}
			s.profiles[i].Style = stPtr
			found = true
			break
		}
	}
	if found {
		s.saveToDiskLocked()
	}
	s.mu.Unlock()
	if !found {
		return nil, errors.New("core: profile not found")
	}
	return s.GetProfiles(), nil
}

// ExportProfileStyledURI returns the profile's shareable VPN URI with embedded `v_*` visual style params.
// Refuses export when the profile belongs to a subscription with owner-enforced IP hiding (`hide-server-ip`).
func (s *CoreService) ExportProfileStyledURI(profileID string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, p := range s.profiles {
		if p.ID == profileID {
			if p.SubID != "" {
				if locked, reason := s.isSubExportLockedLocked(p.SubID); locked {
					return "", errors.New(reason)
				}
			}
			if p.RawURI == "" {
				return "", errors.New("core: profile has no raw URI")
			}
			return BuildStyledURI(p.RawURI, p.Style, p.CustomIcon), nil
		}
	}
	return "", errors.New("core: profile not found")
}

func mergeDividerStyle(pending *CardStyle, existing *CardStyle) *CardStyle {
	if pending == nil {
		return existing
	}
	if existing == nil {
		cp := *pending
		return &cp
	}
	cp := *existing
	if cp.SepStyle == "" || cp.SepStyle == "none" {
		cp.SepStyle = pending.SepStyle
	}
	if cp.SepTitle == "" {
		cp.SepTitle = pending.SepTitle
	}
	if cp.SepFont == "" {
		cp.SepFont = pending.SepFont
	}
	if cp.SepColor == "" {
		cp.SepColor = pending.SepColor
	}
	if cp.Group == "" {
		cp.Group = pending.Group
	}
	return &cp
}

func sanitizeStyleHex(raw string) string {
	s := strings.TrimSpace(raw)
	if len(s) != 7 || s[0] != '#' {
		return ""
	}
	for i := 1; i < 7; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return ""
		}
	}
	return strings.ToUpper(s)
}

func trimMax(s string, maxLen int) string {
	t := strings.TrimSpace(s)
	r := []rune(t)
	if len(r) > maxLen {
		return string(r[:maxLen])
	}
	return t
}
