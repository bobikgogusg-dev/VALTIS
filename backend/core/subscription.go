package core

import (
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"valtis-next/backend/protocols/genup"
)

// Profile represents a parsed server entry ready for sing-box execution and React rendering.
type Profile struct {
	ID         string         `json:"id"`
	SubID      string         `json:"subId,omitempty"`
	Name       string         `json:"name"`
	Protocol   string         `json:"protocol"`
	Address    string         `json:"address"`
	Port       int            `json:"port"`
	Country    string         `json:"country"`
	CustomIcon   string         `json:"customIcon,omitempty"`
	Style        *CardStyle     `json:"style,omitempty"`
	ChainEntryID string         `json:"chainEntryId,omitempty"`
	LatencyMs    int            `json:"latencyMs"`
	RawURI     string         `json:"rawUri"`
	Outbound   map[string]any `json:"outbound"`
}

// ParseSubscription parses raw text containing one or more URI schemes (or a base64/base64url subscription payload).
// Supported schemes: vltis-ghost://, vltis-anchor://, vltis-apex://, vless://, ss://, hy2:// (and hysteria2://).
// Never panics on malformed inputs; returns clear, actionable errors.
func ParseSubscription(raw string) ([]Profile, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, errors.New("subscription: empty input")
	}

	if strings.HasPrefix(strings.ToLower(trimmed), valtisCryptPrefix) {
		dec, err := DecryptSubscriptionURI(trimmed)
		if err != nil {
			return nil, err
		}
		return ParseSubscription(dec)
	}

	if isClashYAML(trimmed) {
		return parseClashYAMLSubscription(trimmed)
	}

	// If no known scheme prefix is present, try decoding base64/base64url subscription bundle.
	if !containsKnownScheme(trimmed) {
		decoded, ok := tryDecodeBase64Any(trimmed)
		if !ok {
			return nil, errors.New("subscription: unsupported format or malformed base64")
		}
		trimmed = strings.TrimSpace(decoded)
	}

	if isClashYAML(trimmed) {
		return parseClashYAMLSubscription(trimmed)
	}

	// Support base64url/plain JSON array or single JSON object of sing-box outbounds.
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		return parseJSONOutbounds(trimmed)
	}

	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	profiles := make([]Profile, 0, len(lines))
	var firstErr error
	var pendingDivider *CardStyle
	for _, line := range lines {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		if div, ok := ParseDividerLine(l); ok {
			pendingDivider = div
			continue
		}
		if strings.HasPrefix(l, "#") {
			continue
		}
		p, err := ParseURI(l)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if pendingDivider != nil {
			p.Style = mergeDividerStyle(pendingDivider, p.Style)
			pendingDivider = nil
		}
		profiles = append(profiles, p)
	}

	if len(profiles) == 0 {
		if firstErr != nil {
			return nil, firstErr
		}
		return nil, errors.New("subscription: no valid profiles found")
	}
	return profiles, nil
}

// ParseURI parses a single supported VPN URI into a Profile with a ready sing-box outbound map
// and applies any embedded `v_*` card style or icon customization parameters.
func ParseURI(uri string) (Profile, error) {
	p, err := parseURICore(uri)
	if err != nil {
		return Profile{}, err
	}
	if st, customIcon := ParseCardStyleFromURI(uri); st != nil || customIcon != "" {
		if st != nil {
			p.Style = st
		}
		if customIcon != "" && p.CustomIcon == "" {
			p.CustomIcon = customIcon
		}
	}
	return p, nil
}

func parseURICore(uri string) (Profile, error) {
	s := strings.TrimSpace(uri)
	if s == "" {
		return Profile{}, errors.New("uri: empty")
	}
	lower := strings.ToLower(s)
	switch {
	case strings.HasPrefix(lower, "vltis-ghost://"):
		return parseGhostURI(s)
	case strings.HasPrefix(lower, "vltis-anchor://"):
		return parseAnchorURI(s)
	case strings.HasPrefix(lower, "vltis-apex://"):
		return parseApexURI(s)
	case strings.HasPrefix(lower, "genup://"), strings.HasPrefix(lower, "valtis-genup://"), strings.HasPrefix(lower, "vltis-genup://"):
		return parseGenUpURI(s)
	case strings.HasPrefix(lower, "vless://"):
		return parseVLESSURI(s)
	case strings.HasPrefix(lower, "vmess://"):
		return parseVMessURI(s)
	case strings.HasPrefix(lower, "trojan://"):
		return parseTrojanURI(s)
	case strings.HasPrefix(lower, "ss://"):
		return parseShadowsocksURI(s)
	case strings.HasPrefix(lower, "hy2://"), strings.HasPrefix(lower, "hysteria2://"):
		return parseHysteria2URI(s)
	case strings.HasPrefix(lower, "tuic://"):
		return parseTUICURI(s)
	case strings.HasPrefix(lower, "wireguard://"), strings.HasPrefix(lower, "wg://"):
		return parseWireGuardURI(s)
	case strings.HasPrefix(lower, "vpn://"):
		return parseAmneziaVPNURI(s)
	case strings.HasPrefix(lower, "socks://"), strings.HasPrefix(lower, "socks5://"):
		return parseSOCKSURI(s)
	default:
		if reg := ActiveCustomRegistry(); reg != nil && reg.HasPrefix(s) {
			cp, err := reg.ParseURI(s)
			if err != nil {
				return Profile{}, err
			}
			return Profile{
				ID:       shortID(s),
				Name:     cp.Name,
				Protocol: cp.Protocol,
				Address:  cp.Address,
				Port:     cp.Port,
				Country:  DetectCountry(cp.Name),
				RawURI:   cp.RawURI,
				Outbound: cp.Outbound,
			}, nil
		}
		scheme := s
		if idx := strings.Index(s, "://"); idx > 0 {
			scheme = s[:idx]
		}
		return Profile{}, fmt.Errorf("uri: unsupported scheme %q", scheme)
	}
}

func parseGenUpURI(raw string) (Profile, error) {
	cfg, name, err := genup.ParseURI(raw)
	if err != nil {
		return Profile{}, err
	}
	if name == "" {
		name = "GenUp " + cfg.Server
	}
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: genup.TypeName,
		Address:  cfg.Server,
		Port:     int(cfg.ServerPort),
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: map[string]any{
			"type":           genup.TypeName,
			"server":         cfg.Server,
			"server_port":    cfg.ServerPort,
			"public_key":     cfg.PublicKey,
			"psk":            cfg.PSK,
			"sni_donors":     cfg.SNIDonors,
			"profile":        cfg.Profile,
			"transport":      string(cfg.Transport),
			"seed":           cfg.Seed,
			"budget_padding": cfg.BudgetPadding,
			"mtu":            cfg.MTU,
		},
	}, nil
}

func parseGhostURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("vltis-ghost: invalid uri: %w", err)
	}
	pub := strings.TrimSpace(u.User.Username())
	host := strings.TrimSpace(u.Hostname())
	if pub == "" || host == "" {
		return Profile{}, errors.New("vltis-ghost: missing pubkey or server host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	psk := strings.TrimSpace(q.Get("psk"))
	if psk == "" {
		return Profile{}, errors.New("vltis-ghost: missing psk parameter")
	}
	seed, _ := strconv.ParseInt(q.Get("seed"), 10, 64)
	if seed == 0 {
		seed = 42
	}
	pad := 0.10
	if pStr := q.Get("pad"); pStr != "" {
		v, err := strconv.ParseFloat(pStr, 64)
		if err != nil || v < 0 || v > 0.15 {
			return Profile{}, errors.New("vltis-ghost: pad must be in [0.00..0.15]")
		}
		pad = v
	}
	donors := splitCSV(q.Get("sni"))
	if len(donors) == 0 {
		donors = []string{"www.microsoft.com"}
	}
	name := decodeFrag(u.Fragment, "GHOST "+host)

	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "valtis-ghost",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: map[string]any{
			"type":           "valtis-ghost",
			"server":         host,
			"server_port":    port,
			"public_key":     pub,
			"psk":            psk,
			"sni_donors":     donors,
			"seed":           seed,
			"budget_padding": pad,
			"udp_first":      true,
		},
	}, nil
}

func parseAnchorURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("vltis-anchor: invalid uri: %w", err)
	}
	pub := strings.TrimSpace(u.User.Username())
	host := strings.TrimSpace(u.Hostname())
	if pub == "" || host == "" {
		return Profile{}, errors.New("vltis-anchor: missing server pubkey or host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	transport := strings.ToLower(strings.TrimSpace(q.Get("transport")))
	if transport == "" {
		transport = "tcp"
	}
	if transport != "tcp" && transport != "quic" {
		return Profile{}, fmt.Errorf("vltis-anchor: unsupported transport %q", transport)
	}
	seed, _ := strconv.ParseInt(q.Get("seed"), 10, 64)
	if seed == 0 {
		seed = 42
	}
	name := decodeFrag(u.Fragment, "ANCHOR "+host)

	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "valtis-anchor",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: map[string]any{
			"type":              "valtis-anchor",
			"server":            host,
			"server_port":       port,
			"server_public_key": pub,
			"transport":         transport,
			"seed":              seed,
			"battery_mode":      q.Get("battery") == "low",
			"cascade":           q.Get("cascade") == "1",
		},
	}, nil
}

func parseApexURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("vltis-apex: invalid uri: %w", err)
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return Profile{}, errors.New("vltis-apex: missing host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	mode := strings.ToLower(strings.TrimSpace(q.Get("mode")))
	if mode == "" {
		mode = "native"
	}
	if mode != "native" && mode != "compat" {
		return Profile{}, fmt.Errorf("vltis-apex: invalid mode %q", mode)
	}
	seed, _ := strconv.ParseInt(q.Get("seed"), 10, 64)
	if seed == 0 {
		seed = 42
	}
	ladder := splitCSV(q.Get("ladder"))
	name := decodeFrag(u.Fragment, "APEX "+host)

	ob := map[string]any{
		"type": "valtis-apex",
		"mode": mode,
		"seed": seed,
	}
	if len(ladder) > 0 {
		ob["ladder"] = ladder
	}

	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "valtis-apex",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}

func parseVLESSURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("vless: invalid uri: %w", err)
	}
	uuid := strings.TrimSpace(u.User.Username())
	host := strings.TrimSpace(u.Hostname())
	if uuid == "" || host == "" {
		return Profile{}, errors.New("vless: missing uuid or server")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	name := decodeFrag(u.Fragment, "VLESS "+host)

	ob := map[string]any{
		"type":        "vless",
		"server":      host,
		"server_port": port,
		"uuid":        uuid,
	}
	if flow := strings.TrimSuffix(strings.TrimSpace(q.Get("flow")), "-udp443"); flow != "" {
		ob["flow"] = flow
	}
	sec := strings.ToLower(strings.TrimSpace(q.Get("security")))
	if sec == "tls" || sec == "reality" {
		tlsCfg := map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(q.Get("sni"), host),
		}
		fp := strings.TrimSpace(q.Get("fp"))
		if fp == "random" {
			fp = "randomized"
		}
		if fp == "" {
			fp = "chrome"
		}
		tlsCfg["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
		if sec == "reality" {
			pbk := strings.TrimSpace(q.Get("pbk"))
			if pbk == "" {
				return Profile{}, errors.New("vless: reality requires pbk")
			}
			tlsCfg["reality"] = map[string]any{
				"enabled":    true,
				"public_key": pbk,
				"short_id":   strings.TrimSpace(q.Get("sid")),
			}
		}
		ob["tls"] = tlsCfg
	}

	netType := strings.ToLower(strings.TrimSpace(q.Get("type")))
	switch netType {
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if sn := strings.TrimSpace(q.Get("serviceName")); sn != "" {
			tr["service_name"] = sn
		}
		ob["transport"] = tr
	case "ws":
		tr := map[string]any{"type": "ws"}
		if path := strings.TrimSpace(q.Get("path")); path != "" {
			tr["path"] = path
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			tr["headers"] = map[string]any{"Host": h}
		}
		ob["transport"] = tr
	case "httpupgrade", "xhttp", "splithttp":
		tr := map[string]any{"type": "httpupgrade"}
		if path := strings.TrimSpace(q.Get("path")); path != "" {
			tr["path"] = path
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			tr["host"] = h
		}
		ob["transport"] = tr
	case "http", "h2":
		tr := map[string]any{"type": "http"}
		if path := strings.TrimSpace(q.Get("path")); path != "" {
			tr["path"] = path
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			tr["host"] = []string{h}
		}
		ob["transport"] = tr
	}

	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "vless",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}

func parseShadowsocksURI(raw string) (Profile, error) {
	body := strings.TrimPrefix(raw, "ss://")
	name := ""
	if idx := strings.Index(body, "#"); idx >= 0 {
		name = decodeFrag(body[idx+1:], "")
		body = body[:idx]
	}
	if idx := strings.Index(body, "?"); idx >= 0 {
		body = body[:idx]
	}
	var method, password, hostPort string
	if at := strings.LastIndex(body, "@"); at >= 0 {
		userPart := body[:at]
		hostPort = body[at+1:]
		if !strings.Contains(userPart, ":") {
			dec, ok := tryDecodeBase64Any(userPart)
			if !ok {
				return Profile{}, errors.New("ss: invalid base64 credentials")
			}
			userPart = dec
		}
		parts := strings.SplitN(userPart, ":", 2)
		if len(parts) != 2 {
			return Profile{}, errors.New("ss: expected method:password")
		}
		method, password = parts[0], parts[1]
	} else {
		dec, ok := tryDecodeBase64Any(body)
		if !ok {
			return Profile{}, errors.New("ss: invalid legacy base64 payload")
		}
		at := strings.LastIndex(dec, "@")
		if at < 0 {
			return Profile{}, errors.New("ss: missing @ separator")
		}
		parts := strings.SplitN(dec[:at], ":", 2)
		if len(parts) != 2 {
			return Profile{}, errors.New("ss: malformed method:password")
		}
		method, password, hostPort = parts[0], parts[1], dec[at+1:]
	}
	u, err := url.Parse("ss://" + hostPort)
	if err != nil || u.Hostname() == "" {
		return Profile{}, errors.New("ss: invalid server host:port")
	}
	port := parsePortOr(u.Port(), 8388)
	if name == "" {
		name = "SS " + u.Hostname()
	}
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "shadowsocks",
		Address:  u.Hostname(),
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: map[string]any{
			"type":        "shadowsocks",
			"server":      u.Hostname(),
			"server_port": port,
			"method":      method,
			"password":    password,
		},
	}, nil
}

func parseHysteria2URI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("hy2: invalid uri: %w", err)
	}
	host := strings.TrimSpace(u.Hostname())
	pass := strings.TrimSpace(u.User.Username())
	if host == "" || pass == "" {
		return Profile{}, errors.New("hy2: missing password or host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	name := decodeFrag(u.Fragment, "HY2 "+host)

	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "hysteria2",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: map[string]any{
			"type":        "hysteria2",
			"server":      host,
			"server_port": port,
			"password":    pass,
			"tls": map[string]any{
				"enabled":     true,
				"server_name": firstNonEmpty(q.Get("sni"), host),
				"insecure":    q.Get("insecure") == "1",
			},
		},
	}, nil
}

func parseJSONOutbounds(raw string) ([]Profile, error) {
	var list []map[string]any
	if strings.HasPrefix(raw, "[") {
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return nil, fmt.Errorf("subscription: invalid json array: %w", err)
		}
	} else {
		var single map[string]any
		if err := json.Unmarshal([]byte(raw), &single); err != nil {
			return nil, fmt.Errorf("subscription: invalid json object: %w", err)
		}
		if obs, ok := single["outbounds"].([]any); ok && len(obs) > 0 {
			for _, item := range obs {
				if m, ok := item.(map[string]any); ok {
					list = append(list, m)
				}
			}
		} else {
			list = []map[string]any{single}
		}
	}

	profiles := make([]Profile, 0, len(list))
	for i, ob := range list {
		typ, _ := ob["type"].(string)
		if typ == "" {
			continue
		}
		srv, _ := ob["server"].(string)
		port := 443
		if pv, ok := ob["server_port"].(float64); ok && pv > 0 {
			port = int(pv)
		}
		tag, _ := ob["tag"].(string)
		if tag == "" {
			tag = fmt.Sprintf("%s-%d", typ, i+1)
		}
		profiles = append(profiles, Profile{
			ID:       shortID(fmt.Sprintf("%s:%s:%d:%s", typ, srv, port, tag)),
			Name:     tag,
			Protocol: typ,
			Address:  srv,
			Port:     port,
			Country:  DetectCountry(tag),
			Outbound: ob,
		})
	}
	if len(profiles) == 0 {
		return nil, errors.New("subscription: json contains no valid outbounds")
	}
	return profiles, nil
}

// DetectCountry infers a 2-letter ISO code from regional indicator flag emojis, RU/EN country/city names, or ISO tokens.
// Ported from VALTIS 1.1 expanded 58-country detector.
func DetectCountry(name string) string {
	runes := []rune(name)
	for i := 0; i < len(runes)-1; i++ {
		if runes[i] >= 0x1F1E6 && runes[i] <= 0x1F1FF && runes[i+1] >= 0x1F1E6 && runes[i+1] <= 0x1F1FF {
			return string([]rune{rune('A' + (runes[i] - 0x1F1E6)), rune('A' + (runes[i+1] - 0x1F1E6))})
		}
	}
	lower := strings.ToLower(name)
	keywords := []struct {
		code string
		keys []string
	}{
		{"DE", []string{"germany", "frankfurt", "berlin", "munich", "германия", "франкфурт", "берлин"}},
		{"NL", []string{"netherlands", "holland", "amsterdam", "нидерланд", "голландия", "амстердам"}},
		{"FI", []string{"finland", "helsinki", "финлянд", "хельсинки"}},
		{"US", []string{"united states", "usa", "america", "new york", "dallas", "miami", "сша", "америк"}},
		{"GB", []string{"united kingdom", "england", "london", "britain", "великобрит", "лондон"}},
		{"FR", []string{"france", "paris", "marseille", "франц", "париж"}},
		{"SE", []string{"sweden", "stockholm", "швеция", "стокгольм"}},
		{"PL", []string{"poland", "warsaw", "krakow", "польш", "варшав"}},
		{"TR", []string{"turkey", "turkiye", "istanbul", "турц", "стамбул"}},
		{"SG", []string{"singapore", "сингапур"}},
		{"JP", []string{"japan", "tokyo", "osaka", "япон", "токио"}},
		{"CH", []string{"switzerland", "zurich", "швейцар", "цюрих"}},
		{"KZ", []string{"kazakhstan", "almaty", "казахстан", "алматы"}},
		{"LV", []string{"latvia", "riga", "латв", "рига"}},
		{"EE", []string{"estonia", "tallinn", "эстон", "таллин"}},
		{"LT", []string{"lithuania", "vilnius", "литв", "вильнюс"}},
		{"AT", []string{"austria", "vienna", "австр", "вена"}},
		{"RU", []string{"russia", "moscow", "россия", "москва", "рф"}},
		{"UA", []string{"ukraine", "kyiv", "kiev", "украин", "киев"}},
		{"BY", []string{"belarus", "minsk", "беларус", "минск"}},
		{"CZ", []string{"czech", "prague", "чехия", "прага"}},
		{"ES", []string{"spain", "madrid", "испан", "мадрид"}},
		{"IT", []string{"italy", "milan", "итал", "милан"}},
		{"CA", []string{"canada", "toronto", "канад", "торонто"}},
		{"HK", []string{"hong kong", "hongkong", "гонконг"}},
		{"AE", []string{"uae", "dubai", "оаэ", "дубай"}},
		{"NO", []string{"norway", "oslo", "норвег", "осло"}},
		{"IE", []string{"ireland", "dublin", "ирланд", "дублин"}},
		{"BG", []string{"bulgaria", "sofia", "болгар", "софия"}},
		{"RO", []string{"romania", "bucharest", "румын", "бухарест"}},
		{"MD", []string{"moldova", "chisinau", "молдов"}},
		{"IL", []string{"israel", "tel aviv", "израил"}},
		{"KR", []string{"korea", "seoul", "коре", "сеул"}},
		{"AU", []string{"australia", "sydney", "австрал", "сидней"}},
		{"BR", []string{"brazil", "бразил"}},
		{"IN", []string{"india", "mumbai", "индия"}},
		{"LU", []string{"luxembourg", "люксембург"}},
		{"BE", []string{"belgium", "brussels", "бельг"}},
		{"DK", []string{"denmark", "copenhagen", "дания"}},
		{"PT", []string{"portugal", "lisbon", "португал"}},
		{"GR", []string{"greece", "athens", "грец"}},
		{"HU", []string{"hungary", "budapest", "венгр"}},
		{"SK", []string{"slovakia", "словак"}},
		{"RS", []string{"serbia", "belgrade", "серб", "белград"}},
		{"AM", []string{"armenia", "yerevan", "армен"}},
		{"GE", []string{"georgia", "tbilisi", "груз", "тбилиси"}},
		{"CY", []string{"cyprus", "кипр"}},
		{"IS", []string{"iceland", "исланд"}},
		{"VN", []string{"vietnam", "вьетнам"}},
		{"TH", []string{"thailand", "таиланд"}},
		{"ID", []string{"indonesia", "индонез"}},
		{"TW", []string{"taiwan", "тайван"}},
		{"AR", []string{"argentina", "аргентин"}},
		{"MX", []string{"mexico", "мексик"}},
		{"ZA", []string{"south africa", "юар"}},
		{"HR", []string{"croatia", "хорват"}},
		{"UZ", []string{"uzbekistan", "узбекист"}},
		{"AZ", []string{"azerbaijan", "азербайдж"}},
	}
	for _, kw := range keywords {
		for _, k := range kw.keys {
			if strings.Contains(lower, k) {
				return kw.code
			}
		}
	}
	knownISO := map[string]string{
		"de": "DE", "nl": "NL", "fi": "FI", "us": "US", "gb": "GB", "uk": "GB",
		"fr": "FR", "se": "SE", "pl": "PL", "tr": "TR", "sg": "SG", "jp": "JP",
		"ch": "CH", "kz": "KZ", "lv": "LV", "ee": "EE", "lt": "LT", "at": "AT",
		"ru": "RU", "ua": "UA", "by": "BY", "cz": "CZ", "es": "ES", "it": "IT",
		"ca": "CA", "hk": "HK", "ae": "AE", "no": "NO", "ie": "IE", "bg": "BG",
		"ro": "RO", "md": "MD", "il": "IL", "kr": "KR", "au": "AU", "br": "BR",
		"in": "IN", "lu": "LU", "be": "BE", "dk": "DK", "pt": "PT", "gr": "GR",
		"hu": "HU", "sk": "SK", "rs": "RS", "am": "AM", "ge": "GE", "cy": "CY",
		"is": "IS", "vn": "VN", "th": "TH", "id": "ID", "tw": "TW", "ar": "AR",
		"mx": "MX", "za": "ZA", "hr": "HR", "uz": "UZ", "az": "AZ",
	}
	tokens := strings.FieldsFunc(lower, func(r rune) bool {
		return !((r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'))
	})
	for _, tok := range tokens {
		if code, ok := knownISO[tok]; ok {
			return code
		}
	}
	return "GL"
}

func containsKnownScheme(s string) bool {
	if isClashYAML(s) {
		return true
	}
	l := strings.ToLower(s)
	for _, pref := range []string{"vltis-ghost://", "vltis-anchor://", "vltis-apex://", "genup://", "valtis-genup://", "vltis-genup://", "valtis://crypt/", "vless://", "vmess://", "trojan://", "ss://", "hy2://", "hysteria2://", "tuic://", "wireguard://", "wg://", "vpn://", "socks://", "socks5://", "{", "["} {
		if strings.Contains(l, pref) {
			return true
		}
	}
	if reg := ActiveCustomRegistry(); reg != nil {
		for _, spec := range reg.List() {
			if strings.Contains(l, strings.ToLower(spec.URIPrefix)) {
				return true
			}
		}
	}
	return false
}

func tryDecodeBase64Any(s string) (string, bool) {
	clean := strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if len(clean) < 8 {
		return "", false
	}
	for _, enc := range []*base64.Encoding{base64.RawURLEncoding, base64.URLEncoding, base64.StdEncoding, base64.RawStdEncoding} {
		if b, err := enc.DecodeString(clean); err == nil && len(b) > 0 {
			return string(b), true
		}
	}
	return "", false
}

func decodeFrag(frag, fallback string) string {
	if frag == "" {
		return fallback
	}
	if dec, err := url.QueryUnescape(frag); err == nil && strings.TrimSpace(dec) != "" {
		return strings.TrimSpace(dec)
	}
	return strings.TrimSpace(frag)
}

func parsePortOr(s string, fb int) int {
	if p, err := strconv.Atoi(strings.TrimSpace(s)); err == nil && p > 0 && p <= 65535 {
		return p
	}
	return fb
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if v := strings.TrimSpace(part); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return strings.TrimSpace(a)
	}
	return b
}

func shortID(s string) string {
	sum := sha1.Sum([]byte(s))
	return hex.EncodeToString(sum[:8])
}
