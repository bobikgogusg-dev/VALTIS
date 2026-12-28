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

	"valtis-next/backend/protocols/aegis"
)

// Profile represents a parsed server entry ready for sing-box execution and React rendering.
type Profile struct {
	ID           string         `json:"id"`
	SubID        string         `json:"subId,omitempty"`
	Name         string         `json:"name"`
	Protocol     string         `json:"protocol"`
	Address      string         `json:"address"`
	Port         int            `json:"port"`
	Country      string         `json:"country"`
	CustomIcon   string         `json:"customIcon,omitempty"`
	Style        *CardStyle     `json:"style,omitempty"`
	ChainEntryID string         `json:"chainEntryId,omitempty"`
	LatencyMs    int            `json:"latencyMs"`
	RawURI       string         `json:"rawUri"`
	RawXrayJSON  string         `json:"rawXrayJson,omitempty"`
	Outbound     map[string]any `json:"outbound"`
}

// ParseSubscription parses raw text containing one or more URI schemes (or a base64/base64url subscription payload).
// Supported schemes: valtis-aegis://, aegis://, vless://, anytls://, vmess://, trojan://, ss://, hy2://, tuic://, wg://, vpn://, socks://, http(s)://, Clash YAML, sing-box/Xray JSON.
// Never panics on malformed inputs; returns clear, actionable errors.
func ParseSubscription(raw string) ([]Profile, error) {
	profs, _, err := ParseSubscriptionWithStats(raw)
	return profs, err
}

// ParseSubscriptionWithStats parses a subscription bundle and also reports how many non-comment lines were skipped.
func ParseSubscriptionWithStats(raw string) ([]Profile, int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, 0, errors.New("subscription: empty input")
	}

	if strings.HasPrefix(strings.ToLower(trimmed), valtisCryptPrefix) {
		dec, err := DecryptSubscriptionURI(trimmed)
		if err != nil {
			return nil, 0, err
		}
		return ParseSubscriptionWithStats(dec)
	}

	if isClashYAML(trimmed) {
		profs, err := parseClashYAMLSubscription(trimmed)
		return dedupeProfiles(profs), 0, err
	}

	// Single-line standalone HTTP(S) proxy URI (explicit credentials or non-standard port, already excluded from IsSubscriptionURL).
	if !strings.Contains(trimmed, "\n") {
		lowSingle := strings.ToLower(trimmed)
		if (strings.HasPrefix(lowSingle, "http://") || strings.HasPrefix(lowSingle, "https://")) && !IsSubscriptionURL(trimmed) {
			p, err := ParseURI(trimmed)
			if err != nil {
				return nil, 1, err
			}
			return []Profile{p}, 0, nil
		}
	}

	// If no known scheme prefix is present, try decoding base64/base64url subscription bundle.
	if !containsKnownScheme(trimmed) {
		decoded, ok := tryDecodeBase64Any(trimmed)
		if !ok {
			return nil, 0, errors.New("subscription: unsupported format or malformed base64")
		}
		trimmed = strings.TrimSpace(decoded)
	}

	if isClashYAML(trimmed) {
		profs, err := parseClashYAMLSubscription(trimmed)
		return dedupeProfiles(profs), 0, err
	}

	// Support base64url/plain JSON array or single JSON object of sing-box / Xray outbounds.
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		profs, sk, err := parseJSONOutbounds(trimmed)
		return dedupeProfiles(profs), sk, err
	}

	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	const maxSubscriptionProfiles = 5000
	initCap := len(lines)
	if initCap > 4096 {
		initCap = 4096
	}
	profiles := make([]Profile, 0, initCap)
	skipped := 0
	var firstErr error
	var pendingDivider *CardStyle
	for _, line := range lines {
		if len(profiles) >= maxSubscriptionProfiles {
			break
		}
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
			skipped++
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
			return nil, skipped, firstErr
		}
		return nil, skipped, errors.New("subscription: no valid profiles found")
	}
	return dedupeProfiles(profiles), skipped, nil
}

// dedupeProfiles removes exact duplicate profiles while preserving first-seen order.
func dedupeProfiles(profiles []Profile) []Profile {
	if len(profiles) <= 1 {
		return profiles
	}
	seenID := make(map[string]struct{}, len(profiles))
	seenCanon := make(map[string]struct{}, len(profiles))
	out := make([]Profile, 0, len(profiles))
	for _, p := range profiles {
		canon := ""
		if rj := strings.TrimSpace(p.RawXrayJSON); rj != "" {
			canon = "xj:" + strings.ToLower(strings.TrimSpace(p.Name)) + "|" + rj
		} else if ru := strings.TrimSpace(p.RawURI); ru != "" && !strings.HasPrefix(strings.ToLower(ru), "clash:") {
			canon = "uri:" + ru
		} else if p.Outbound != nil {
			if obRaw, err := json.Marshal(p.Outbound); err == nil {
				canon = "ob:" + strings.ToLower(strings.TrimSpace(p.Name)) + "|" + string(obRaw)
			}
		}
		if canon != "" {
			if _, ok := seenCanon[canon]; ok {
				continue
			}
			seenCanon[canon] = struct{}{}
		} else if p.ID != "" {
			if _, ok := seenID[p.ID]; ok {
				continue
			}
		}
		if p.ID != "" {
			seenID[p.ID] = struct{}{}
		}
		out = append(out, p)
	}
	return out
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
	case strings.HasPrefix(lower, "valtis-aegis://"), strings.HasPrefix(lower, "aegis://"):
		return parseAegisURI(s)
	case strings.HasPrefix(lower, "anytls://"):
		return parseAnyTLSURI(s)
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
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"):
		return parseHTTPProxyURI(s)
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

func parseAegisURI(raw string) (Profile, error) {
	cfg, err := aegis.ParseURI(raw)
	if err != nil {
		return Profile{}, err
	}
	name := strings.TrimSpace(cfg.Name)
	if name == "" {
		name = "VALTIS-Aegis " + cfg.Server
	}
	var ob map[string]any
	if cfg.ActiveGear == aegis.GearAnyTLSPad || cfg.ActiveGear == aegis.GearVisionReality || cfg.ActiveGear == aegis.GearRUBridge {
		ob = aegis.BuildSingBoxOutboundMap(cfg, cfg.ActiveGear)
	} else {
		// Native Aegis outbound (also routed through Xray-core sidecar when GearXHTTPReality/GearXHTTPCDN is active)
		b, _ := json.Marshal(cfg)
		_ = json.Unmarshal(b, &ob)
		if ob == nil {
			ob = map[string]any{}
		}
		ob["type"] = aegis.TypeName
	}
	effHost, effPort := cfg.EffectiveDialHost(cfg.ActiveGear)
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: aegis.TypeName,
		Address:  effHost,
		Port:     effPort,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}

// parseTolerantProxyURI safely parses proxy URIs even when they contain unescaped JSON (`extra={...}`),
// raw spaces/emojis/`%` in `#fragment` or query, or port-hopping ranges (`host:20000-40000`).
func parseTolerantProxyURI(raw string) (*url.URL, string, string, error) {
	s := strings.TrimSpace(raw)
	frag := ""
	if hashIdx := strings.Index(s, "#"); hashIdx >= 0 {
		frag = s[hashIdx+1:]
		s = s[:hashIdx]
	}
	// Separate query string and percent-encode raw unsafe characters (e.g. XHTTP extra={"xPaddingBytes":"..."})
	basePart := s
	queryPart := ""
	if qIdx := strings.Index(s, "?"); qIdx >= 0 {
		basePart = s[:qIdx]
		queryPart = sanitizeRawQueryChars(s[qIdx+1:])
	}
	// Handle Hysteria2 port-hopping range in authority ONLY (e.g., hy2://pass@host:20000-40000/ -> host:20000 + validated mport range)
	portRange := ""
	if schemeIdx := strings.Index(basePart, "://"); schemeIdx > 0 {
		scheme := strings.ToLower(basePart[:schemeIdx])
		if scheme == "hy2" || scheme == "hysteria2" {
			authAndPath := basePart[schemeIdx+3:]
			pathIdx := strings.Index(authAndPath, "/")
			auth := authAndPath
			restPath := ""
			if pathIdx >= 0 {
				auth = authAndPath[:pathIdx]
				restPath = authAndPath[pathIdx:]
			}
			atIdx := strings.LastIndex(auth, "@")
			userPart := ""
			hostPort := auth
			if atIdx >= 0 {
				userPart = auth[:atIdx]
				hostPort = auth[atIdx+1:]
			}
			if colonIdx := strings.LastIndex(hostPort, ":"); colonIdx > 0 && !strings.Contains(hostPort[colonIdx:], "]") {
				pStr := hostPort[colonIdx+1:]
				if dashIdx := strings.Index(pStr, "-"); dashIdx > 0 {
					firstPart := strings.TrimSpace(pStr[:dashIdx])
					secondPart := strings.TrimSpace(pStr[dashIdx+1:])
					n1, e1 := strconv.Atoi(firstPart)
					n2, e2 := strconv.Atoi(secondPart)
					if e1 == nil && e2 == nil && n1 >= 1 && n1 <= 65535 && n2 >= n1 && n2 <= 65535 {
						portRange = fmt.Sprintf("%d-%d", n1, n2)
						hostPort = hostPort[:colonIdx+1] + firstPart
						if userPart != "" {
							basePart = basePart[:schemeIdx+3] + userPart + "@" + hostPort + restPath
						} else {
							basePart = basePart[:schemeIdx+3] + hostPort + restPath
						}
					}
				}
			}
		}
	}
	rebuilt := basePart
	if queryPart != "" {
		rebuilt += "?" + queryPart
	}
	u, err := url.Parse(rebuilt)
	if err != nil {
		// Never leak credential-bearing raw URIs in returned errors or logs!
		return nil, "", "", errors.New("malformed proxy URI syntax")
	}
	return u, frag, portRange, nil
}

func isHexByte(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

func sanitizeRawQueryChars(q string) string {
	var b strings.Builder
	b.Grow(len(q) + 16)
	for i := 0; i < len(q); i++ {
		c := q[i]
		switch c {
		case '%':
			if i+2 < len(q) && isHexByte(q[i+1]) && isHexByte(q[i+2]) {
				b.WriteByte(c)
			} else {
				b.WriteString("%25")
			}
		case ' ':
			b.WriteString("%20")
		case '"':
			b.WriteString("%22")
		case '{':
			b.WriteString("%7B")
		case '}':
			b.WriteString("%7D")
		case '|':
			b.WriteString("%7C")
		case '^':
			b.WriteString("%5E")
		case '<':
			b.WriteString("%3C")
		case '>':
			b.WriteString("%3E")
		case '`':
			b.WriteString("%60")
		case '\\':
			b.WriteString("%5C")
		case '[':
			b.WriteString("%5B")
		case ']':
			b.WriteString("%5D")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func parseAnyTLSURI(raw string) (Profile, error) {
	u, rawFrag, _, err := parseTolerantProxyURI(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("anytls: invalid uri: %w", err)
	}
	host := strings.TrimSpace(u.Hostname())
	pass := strings.TrimSpace(u.User.Username())
	if host == "" || pass == "" {
		return Profile{}, errors.New("anytls: missing password or server host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	sni := firstNonEmpty(q.Get("sni"), host)
	fp := firstNonEmpty(q.Get("fp"), "chrome")
	name := decodeFrag(rawFrag, "AnyTLS "+host)
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "anytls",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: map[string]any{
			"type":        "anytls",
			"server":      host,
			"server_port": port,
			"password":    pass,
			"tls": map[string]any{
				"enabled":     true,
				"server_name": sni,
				"insecure":    false,
				"utls": map[string]any{
					"enabled":     true,
					"fingerprint": fp,
				},
			},
		},
	}, nil
}

func parseVLESSURI(raw string) (Profile, error) {
	u, rawFrag, _, err := parseTolerantProxyURI(raw)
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
	name := decodeFrag(rawFrag, "VLESS "+host)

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
			pbk := strings.TrimSpace(firstNonEmpty(q.Get("pbk"), q.Get("publicKey")))
			if pbk == "" {
				return Profile{}, errors.New("vless: reality requires pbk")
			}
			tlsCfg["reality"] = map[string]any{
				"enabled":    true,
				"public_key": pbk,
				"short_id":   strings.TrimSpace(firstNonEmpty(q.Get("sid"), q.Get("shortId"))),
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
	case "httpupgrade":
		tr := map[string]any{"type": "httpupgrade"}
		if path := strings.TrimSpace(q.Get("path")); path != "" {
			tr["path"] = path
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			tr["host"] = h
		}
		ob["transport"] = tr
	case "xhttp", "splithttp":
		// Emit canonical "xhttp" transport so UI badges & hide-server-ip locked subscriptions
		// accurately display "VLESS · Reality · XHTTP · Xray" instead of mislabeling as HTTPUpgrade.
		// Xray-core sidecar intercepts transport.type == "xhttp" via RequiresXrayCore.
		tr := map[string]any{"type": "xhttp"}
		if path := strings.TrimSpace(q.Get("path")); path != "" {
			tr["path"] = path
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			tr["host"] = h
		}
		if m := strings.TrimSpace(q.Get("mode")); m != "" {
			tr["mode"] = m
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
	u, rawFrag, portRange, err := parseTolerantProxyURI(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("hy2: invalid uri: %w", err)
	}
	host := strings.TrimSpace(u.Hostname())
	pass := ""
	if u.User != nil {
		pass = strings.TrimSpace(u.User.Username())
		if p2, hasP2 := u.User.Password(); hasP2 && strings.TrimSpace(p2) != "" {
			pass = pass + ":" + strings.TrimSpace(p2)
		}
	}
	if host == "" || pass == "" {
		return Profile{}, errors.New("hy2: missing password or host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	for k, vals := range q {
		if strings.EqualFold(k, "pinsha256") {
			for _, v := range vals {
				if strings.TrimSpace(v) != "" {
					return Profile{}, errors.New("hy2: pinSHA256 certificate pinning is not supported without verified pin enforcement")
				}
			}
		}
	}
	name := decodeFrag(rawFrag, "HY2 "+host)

	ob := map[string]any{
		"type":        "hysteria2",
		"server":      host,
		"server_port": port,
		"password":    pass,
		"tls": map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(q.Get("sni"), host),
			// Hardened: ignore untrusted insecure=1 / allowInsecure=1 from imported URIs to prevent MITM downgrade.
			"insecure": false,
		},
	}
	if obfsType := strings.ToLower(strings.TrimSpace(q.Get("obfs"))); obfsType == "salamander" {
		if obfsPass := strings.TrimSpace(q.Get("obfs-password")); obfsPass != "" {
			ob["obfs"] = map[string]any{
				"type":     "salamander",
				"password": obfsPass,
			}
		}
	}
	mport := strings.TrimSpace(firstNonEmpty(q.Get("mport"), portRange))
	if mport != "" {
		var validRanges []string
		for _, tok := range strings.Split(mport, ",") {
			tok = strings.TrimSpace(tok)
			if tok == "" {
				continue
			}
			parts := strings.Split(tok, "-")
			if len(parts) == 2 {
				p1, e1 := strconv.Atoi(strings.TrimSpace(parts[0]))
				p2, e2 := strconv.Atoi(strings.TrimSpace(parts[1]))
				if e1 == nil && e2 == nil && p1 >= 1 && p1 <= 65535 && p2 >= p1 && p2 <= 65535 {
					validRanges = append(validRanges, fmt.Sprintf("%d:%d", p1, p2))
				}
			} else if len(parts) == 1 {
				if p1, e1 := strconv.Atoi(parts[0]); e1 == nil && p1 >= 1 && p1 <= 65535 {
					validRanges = append(validRanges, fmt.Sprintf("%d:%d", p1, p1))
				}
			}
		}
		if len(validRanges) > 0 {
			ob["server_ports"] = validRanges
		}
	}

	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "hysteria2",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}

func parseJSONOutbounds(raw string) ([]Profile, int, error) {
	var list []map[string]any
	isArray := strings.HasPrefix(raw, "[")
	if isArray {
		if err := json.Unmarshal([]byte(raw), &list); err != nil {
			return nil, 0, fmt.Errorf("subscription: invalid json array: %w", err)
		}
	} else {
		var single map[string]any
		if err := json.Unmarshal([]byte(raw), &single); err != nil {
			return nil, 0, fmt.Errorf("subscription: invalid json object: %w", err)
		}
		if obs, ok := single["outbounds"].([]any); ok && len(obs) > 0 {
			// If this single JSON document is a named full Xray AUTO/balancer profile (has remarks + balancers/observatory),
			// keep it intact as ONE multi-outbound profile instead of shattering its balancer slots!
			if hasFullXrayBalancerOrRemarks(single) {
				if fp, ok := parseFullXrayConfigProfile(single, 0); ok {
					return []Profile{fp}, 0, nil
				}
			}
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
	skipped := 0
	for i, ob := range list {
		// 0. Full Xray/Happ JSON config element inside a JSON array (e.g. AUTO / LTE-AUTO / multi-outbound balancer configs)
		if _, hasOutbounds := ob["outbounds"].([]any); hasOutbounds {
			if fp, ok := parseFullXrayConfigProfile(ob, i); ok {
				profiles = append(profiles, fp)
			} else if !isBlackholeOnlyXrayConfig(ob) {
				skipped++
			}
			continue
		}
		// 1. Native sing-box outbound format (`type` + `server` + `server_port`)
		typ, _ := ob["type"].(string)
		if typ != "" {
			lt := strings.ToLower(strings.TrimSpace(typ))
			if lt == "direct" || lt == "block" || lt == "dns" || lt == "selector" || lt == "urltest" {
				continue
			}
			sanitizedOb := cloneMap(ob)
			sanitizeSingBoxOutboundMap(sanitizedOb)
			srv, _ := sanitizedOb["server"].(string)
			port := 443
			if pv, ok := sanitizedOb["server_port"].(float64); ok && pv > 0 {
				port = int(pv)
			}
			tag, _ := sanitizedOb["tag"].(string)
			if tag == "" {
				tag = fmt.Sprintf("%s-%d", typ, i+1)
			}
			obBytes, _ := json.Marshal(sanitizedOb)
			profiles = append(profiles, Profile{
				ID:       shortID(fmt.Sprintf("%s:%s:%d:%s:%s", typ, srv, port, tag, string(obBytes))),
				Name:     tag,
				Protocol: typ,
				Address:  srv,
				Port:     port,
				Country:  DetectCountry(tag),
				Outbound: sanitizedOb,
			})
			continue
		}
		// 2. Xray-core JSON outbound format (`protocol` + `settings.vnext`/`settings.servers` + `streamSettings`)
		proto := strings.ToLower(strings.TrimSpace(asJSONString(ob["protocol"])))
		if proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
			continue
		}
		if xp, ok := parseXrayJSONOutbound(ob, i); ok {
			profiles = append(profiles, xp)
		} else {
			skipped++
		}
	}
	if len(profiles) == 0 {
		return nil, skipped, errors.New("subscription: json contains no valid outbounds")
	}
	return profiles, skipped, nil
}

// hasFullXrayBalancerOrRemarks reports whether a standalone JSON config object represents one complete
// Xray profile (with balancers/observatory, remarks, or Xray-native features like cert pinning, finalmask,
// hysteria2, dialerProxy, or XHTTP) rather than a flat multi-node sing-box `{outbounds:[...]}` bundle.
func hasFullXrayBalancerOrRemarks(doc map[string]any) bool {
	if _, ok := getCIMap(doc, "burstObservatory"); ok {
		return true
	}
	if _, ok := getCIMap(doc, "observatory"); ok {
		return true
	}
	if rt, ok := getCIMap(doc, "routing"); ok {
		if bals, ok := getCISlice(rt, "balancers"); ok && len(bals) > 0 {
			return true
		}
	}
	obs, ok := getCISlice(doc, "outbounds")
	if !ok || len(obs) == 0 {
		return false
	}
	xrayProxyCount := 0
	hasNativeXray := false
	for _, it := range obs {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		if _, isSingBox := m["type"].(string); isSingBox {
			return false
		}
		proto := strings.ToLower(strings.TrimSpace(getCIString(m, "protocol")))
		if proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
			continue
		}
		xrayProxyCount++
		if proto == "hysteria" || proto == "hysteria2" {
			hasNativeXray = true
		}
		if ss, ok := getCIMap(m, "streamSettings"); ok {
			netw := strings.ToLower(strings.TrimSpace(getCIString(ss, "network")))
			if netw == "xhttp" || netw == "splithttp" {
				hasNativeXray = true
			}
			if fm, fmOK, _ := jsonFieldCI(ss, "finalmask"); fmOK && fm != nil {
				hasNativeXray = true
			}
			if ts, tsOK, _ := jsonFieldCI(ss, "tlsSettings"); tsOK {
				if tsm, ok := ts.(map[string]any); ok {
					if _, p1, _ := jsonFieldCI(tsm, "pinnedPeerCertificateChainSha256"); p1 {
						hasNativeXray = true
					}
					if _, p2, _ := jsonFieldCI(tsm, "pinnedPeerCertSha256"); p2 {
						hasNativeXray = true
					}
					if _, p3, _ := jsonFieldCI(tsm, "pinnedPeerCertificatePublicKeySha256"); p3 {
						hasNativeXray = true
					}
				}
			}
			if so, ok := getCIMap(ss, "sockopt"); ok {
				if dp, dpOK, _ := jsonFieldCI(so, "dialerProxy"); dpOK && hasNonEmptyJSONValue(dp) {
					hasNativeXray = true
				}
			}
		}
	}
	if xrayProxyCount == 1 && (hasNativeXray || strings.TrimSpace(getCIString(doc, "remarks")) != "") {
		return true
	}
	return false
}

// isBlackholeOnlyXrayConfig returns true for informational/stub Happ JSON cards containing only blackhole/freedom outbounds.
func isBlackholeOnlyXrayConfig(doc map[string]any) bool {
	obs, ok := doc["outbounds"].([]any)
	if !ok || len(obs) == 0 {
		return false
	}
	hasAny := false
	for _, it := range obs {
		m, _ := it.(map[string]any)
		if m == nil {
			continue
		}
		p := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
		if p == "" {
			continue
		}
		hasAny = true
		if p != "blackhole" && p != "freedom" && p != "dns" && p != "loopback" {
			return false
		}
	}
	return hasAny
}

// parseFullXrayConfigProfile parses one complete Xray/Happ JSON config object (such as AUTO #1..#5, LTE-AUTO,
// or single-node Happ JSON with `remarks` + `outbounds`) into a VALTIS Profile.
// Multi-outbound / balancer / XHTTP configs preserve the full sanitized Xray JSON in Profile.RawXrayJSON
// so Xray-core executes the exact balancer, burstObservatory, xmux, and XHTTP transport natively!
func parseFullXrayConfigProfile(doc map[string]any, idx int) (Profile, bool) {
	rawObs, ok := doc["outbounds"].([]any)
	if !ok || len(rawObs) == 0 {
		return Profile{}, false
	}
	var proxyProfiles []Profile
	hasDialerChain := false
	for oi, item := range rawObs {
		m, ok := item.(map[string]any)
		if !ok || m == nil {
			continue
		}
		proto := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
		if proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
			continue
		}
		// Check if any proxy outbound uses internal dialerProxy/proxySettings chaining (common in multi-hop / fragment AUTO configs).
		if ss, ok := m["streamSettings"].(map[string]any); ok {
			if so, ok := ss["sockopt"].(map[string]any); ok {
				if dp, dpOK, _ := jsonFieldCI(so, "dialerProxy"); dpOK && hasNonEmptyJSONValue(dp) {
					hasDialerChain = true
				}
			}
		}
		if ps, psOK, _ := jsonFieldCI(m, "proxySettings"); psOK && ps != nil {
			if pm, ok := ps.(map[string]any); ok {
				if tv, tvOK, _ := jsonFieldCI(pm, "tag"); tvOK && hasNonEmptyJSONValue(tv) {
					hasDialerChain = true
				}
			}
		}
		if xp, ok := parseXrayJSONOutbound(m, oi); ok {
			proxyProfiles = append(proxyProfiles, xp)
		} else if xp, ok := parseXrayJSONOutboundRelaxedForFullConfig(m, oi); ok {
			proxyProfiles = append(proxyProfiles, xp)
		}
	}
	if len(proxyProfiles) == 0 {
		return Profile{}, false
	}

	primary := proxyProfiles[0]
	remarks := strings.TrimSpace(asJSONString(doc["remarks"]))
	if remarks == "" {
		if meta, ok := doc["meta"].(map[string]any); ok {
			remarks = strings.TrimSpace(asJSONString(meta["name"]))
		}
	}
	if remarks != "" {
		primary.Name = remarks
		primary.Country = DetectCountry(remarks)
	}

	hasBalancers := false
	if _, ok := doc["burstObservatory"].(map[string]any); ok {
		hasBalancers = true
	}
	if _, ok := doc["observatory"].(map[string]any); ok {
		hasBalancers = true
	}
	if rt, ok := doc["routing"].(map[string]any); ok {
		if bals, ok := rt["balancers"].([]any); ok && len(bals) > 0 {
			hasBalancers = true
		}
	}

	// Preserve full Xray JSON whenever this profile uses multiple outbounds, balancers/observatory,
	// internal dialerProxy/proxySettings chains, Xray-native hysteria/finalmask, TLS certificate pinning,
	// custom gRPC multiMode/authority, or Xray-only transports (XHTTP / SplitHTTP / ML-KEM).
	hasXrayNativeFeatures := false
	for _, item := range rawObs {
		if m, ok := item.(map[string]any); ok {
			pName := strings.ToLower(strings.TrimSpace(asJSONString(m["protocol"])))
			if pName == "hysteria" || pName == "hysteria2" {
				hasXrayNativeFeatures = true
			}
			if ss, ok := m["streamSettings"].(map[string]any); ok {
				if fm, fmOK, _ := jsonFieldCI(ss, "finalmask"); fmOK && fm != nil {
					hasXrayNativeFeatures = true
				}
				if ts, tsOK, _ := jsonFieldCI(ss, "tlsSettings"); tsOK {
					if tsm, ok := ts.(map[string]any); ok {
						if _, p1, _ := jsonFieldCI(tsm, "pinnedPeerCertificateChainSha256"); p1 {
							hasXrayNativeFeatures = true
						}
						if _, p2, _ := jsonFieldCI(tsm, "pinnedPeerCertSha256"); p2 {
							hasXrayNativeFeatures = true
						}
						if _, p3, _ := jsonFieldCI(tsm, "pinnedPeerCertificatePublicKeySha256"); p3 {
							hasXrayNativeFeatures = true
						}
					}
				}
				if gs, gsOK, _ := jsonFieldCI(ss, "grpcSettings"); gsOK {
					if gsm, ok := gs.(map[string]any); ok {
						if mm, mmOK, _ := jsonFieldCI(gsm, "multiMode"); mmOK && mm == true {
							hasXrayNativeFeatures = true
						}
						if auth, authOK, _ := jsonFieldCI(gsm, "authority"); authOK && hasNonEmptyJSONValue(auth) {
							hasXrayNativeFeatures = true
						}
					}
				}
			}
		}
	}
	needsFullXray := len(proxyProfiles) > 1 || hasBalancers || hasDialerChain || hasXrayNativeFeatures || RequiresXrayCore(primary)
	rawDocBytes, err := json.Marshal(doc)
	if err != nil {
		return Profile{}, false
	}
	if needsFullXray {
		primary.RawXrayJSON = string(rawDocBytes)
	}
	primary.ID = shortID(fmt.Sprintf("xrayfull:%s:%s", primary.Name, string(rawDocBytes)))
	return primary, true
}

// parseXrayJSONOutboundRelaxedForFullConfig extracts display metadata (protocol, host, port, transport)
// for outbounds inside a complete Xray JSON config that use internal dialerProxy/proxySettings chaining
// (which will be executed natively by Xray-core with all referenced sibling outbounds intact).
func parseXrayJSONOutboundRelaxedForFullConfig(raw map[string]any, idx int) (Profile, bool) {
	clone := make(map[string]any, len(raw))
	for k, v := range raw {
		if strings.EqualFold(k, "proxySettings") {
			continue
		}
		if strings.EqualFold(k, "streamSettings") {
			if ss, ok := v.(map[string]any); ok {
				ssCopy := make(map[string]any, len(ss))
				for sk, sv := range ss {
					if strings.EqualFold(sk, "sockopt") {
						if so, ok := sv.(map[string]any); ok {
							soCopy := make(map[string]any, len(so))
							for okk, ovv := range so {
								if !strings.EqualFold(okk, "dialerProxy") {
									soCopy[okk] = ovv
								}
							}
							ssCopy[sk] = soCopy
							continue
						}
					}
					if strings.EqualFold(sk, "tlsSettings") {
						if ts, ok := sv.(map[string]any); ok {
							tsCopy := make(map[string]any, len(ts))
							for tkk, tvv := range ts {
								if strings.EqualFold(tkk, "pinnedPeerCertificateChainSha256") ||
									strings.EqualFold(tkk, "pinnedPeerCertSha256") ||
									strings.EqualFold(tkk, "pinnedPeerCertificatePublicKeySha256") {
									continue
								}
								tsCopy[tkk] = tvv
							}
							ssCopy[sk] = tsCopy
							continue
						}
					}
					ssCopy[sk] = sv
				}
				clone[k] = ssCopy
				continue
			}
		}
		clone[k] = v
	}
	return parseXrayJSONOutbound(clone, idx)
}

// parseXrayJSONOutbound translates an Xray-core JSON outbound (used by Happ / 3x-ui / Remnawave JSON exports)
// into a VALTIS Profile with a ready sing-box / dual-core Xray outbound map.
func parseXrayJSONOutbound(raw map[string]any, idx int) (Profile, bool) {
	proto := strings.ToLower(strings.TrimSpace(asJSONString(raw["protocol"])))
	if proto == "" || proto == "freedom" || proto == "blackhole" || proto == "dns" || proto == "loopback" {
		return Profile{}, false
	}
	settings, _ := raw["settings"].(map[string]any)
	// Reject explicit outbound chaining (proxySettings.tag) fail-closed so exit node never sees client IP directly!
	if rawProxySet, present, conflict := jsonFieldCI(raw, "proxySettings"); conflict {
		return Profile{}, false
	} else if present && rawProxySet != nil {
		pm, ok := rawProxySet.(map[string]any)
		if !ok {
			return Profile{}, false
		}
		if tagVal, tp, tc := jsonFieldCI(pm, "tag"); tc || (tp && hasNonEmptyJSONValue(tagVal)) {
			return Profile{}, false
		}
	}
	var stream map[string]any
	if rawStream, present, conflict := jsonFieldCI(raw, "streamSettings"); conflict {
		return Profile{}, false
	} else if present && rawStream != nil {
		m, ok := rawStream.(map[string]any)
		if !ok {
			// Reject malformed non-object streamSettings fail-closed instead of downgrading to plaintext!
			return Profile{}, false
		}
		stream = m
	}
	tag := strings.TrimSpace(asJSONString(raw["tag"]))
	if tag == "" {
		tag = strings.TrimSpace(asJSONString(raw["remarks"]))
	}

	var host string
	var port int
	var ob map[string]any

	switch proto {
	case "vless", "vmess":
		vnext, _ := settings["vnext"].([]any)
		var uuid, flow, enc, secStr string
		alterID := 0
		if len(vnext) > 0 {
			node, _ := vnext[0].(map[string]any)
			host = strings.TrimSpace(asJSONString(node["address"]))
			port = asJSONInt(node["port"], 443)
			users, _ := node["users"].([]any)
			if host == "" || len(users) == 0 {
				return Profile{}, false
			}
			u0, _ := users[0].(map[string]any)
			uuid = strings.TrimSpace(asJSONString(u0["id"]))
			flow = strings.TrimSpace(asJSONString(u0["flow"]))
			enc = strings.TrimSpace(asJSONString(u0["encryption"]))
			secStr = strings.TrimSpace(asJSONString(u0["security"]))
			alterID = asJSONInt(u0["alterId"], 0)
		} else {
			// Support Xray 26.x flat VLESS/VMess settings syntax (`address`, `port`, `id` without `vnext` array)
			host = strings.TrimSpace(asJSONString(settings["address"]))
			port = asJSONInt(settings["port"], 443)
			uuid = strings.TrimSpace(asJSONString(settings["id"]))
			flow = strings.TrimSpace(asJSONString(settings["flow"]))
			enc = strings.TrimSpace(asJSONString(settings["encryption"]))
			secStr = strings.TrimSpace(asJSONString(settings["security"]))
		}
		if host == "" || uuid == "" {
			return Profile{}, false
		}
		if proto == "vless" {
			ob = map[string]any{
				"type":        "vless",
				"server":      host,
				"server_port": port,
				"uuid":        uuid,
			}
			if flow != "" {
				ob["flow"] = flow
			}
			if enc != "" && !strings.EqualFold(enc, "none") {
				ob["encryption"] = enc
			}
		} else {
			ob = map[string]any{
				"type":        "vmess",
				"server":      host,
				"server_port": port,
				"uuid":        uuid,
				"security":    firstNonEmpty(secStr, "auto"),
				"alter_id":    alterID,
			}
		}
	case "hysteria", "hysteria2":
		// Support Xray 26.x / Happ JSON Hysteria2 outbounds:
		// protocol: "hysteria" | "hysteria2", settings: {version: 2, address, port}, streamSettings.hysteriaSettings.auth
		host = strings.TrimSpace(asJSONString(settings["address"]))
		port = asJSONInt(settings["port"], 443)
		if host == "" {
			if srvs, ok := settings["servers"].([]any); ok && len(srvs) > 0 {
				if node, ok := srvs[0].(map[string]any); ok {
					host = strings.TrimSpace(asJSONString(node["address"]))
					port = asJSONInt(node["port"], 443)
				}
			}
		}
		if host == "" {
			return Profile{}, false
		}
		pass := strings.TrimSpace(firstNonEmpty(asJSONString(settings["auth"]), asJSONString(settings["password"])))
		if stream != nil {
			if hsRaw, hsOK, _ := jsonFieldCI(stream, "hysteriaSettings"); hsOK {
				if hs, ok := hsRaw.(map[string]any); ok {
					if a := strings.TrimSpace(asJSONString(hs["auth"])); a != "" {
						pass = a
					}
				}
			}
		}
		proto = "hysteria2"
		ob = map[string]any{
			"type":        "hysteria2",
			"server":      host,
			"server_port": port,
			"password":    pass,
		}
		if stream != nil {
			if fmRaw, fmOK, _ := jsonFieldCI(stream, "finalmask"); fmOK {
				if fm, ok := fmRaw.(map[string]any); ok {
					if udpArr, ok := fm["udp"].([]any); ok {
						for _, item := range udpArr {
							if um, ok := item.(map[string]any); ok {
								if strings.EqualFold(asJSONString(um["type"]), "salamander") {
									if us, ok := um["settings"].(map[string]any); ok {
										if sp := strings.TrimSpace(asJSONString(us["password"])); sp != "" {
											ob["obfs"] = map[string]any{"type": "salamander", "password": sp}
										}
									}
								}
							}
						}
					}
				}
			}
		}
	case "trojan", "shadowsocks", "socks", "http":
		servers, _ := settings["servers"].([]any)
		if len(servers) == 0 {
			return Profile{}, false
		}
		node, _ := servers[0].(map[string]any)
		host = strings.TrimSpace(asJSONString(node["address"]))
		port = asJSONInt(node["port"], 443)
		if host == "" {
			return Profile{}, false
		}
		switch proto {
		case "trojan":
			pass := strings.TrimSpace(asJSONString(node["password"]))
			if pass == "" {
				return Profile{}, false
			}
			ob = map[string]any{
				"type":        "trojan",
				"server":      host,
				"server_port": port,
				"password":    pass,
			}
		case "shadowsocks":
			pass := strings.TrimSpace(asJSONString(node["password"]))
			method := strings.TrimSpace(asJSONString(node["method"]))
			if pass == "" || method == "" {
				return Profile{}, false
			}
			ob = map[string]any{
				"type":        "shadowsocks",
				"server":      host,
				"server_port": port,
				"method":      method,
				"password":    pass,
			}
		case "socks", "http":
			ob = map[string]any{
				"type":        proto,
				"server":      host,
				"server_port": port,
			}
			if users, ok := node["users"].([]any); ok && len(users) > 0 {
				if u0, ok := users[0].(map[string]any); ok {
					if user := strings.TrimSpace(asJSONString(u0["user"])); user != "" {
						ob["username"] = user
					}
					if pass := strings.TrimSpace(asJSONString(u0["pass"])); pass != "" {
						ob["password"] = pass
					}
				}
			}
		}
	default:
		return Profile{}, false
	}

	if stream != nil {
		// Reject explicit sockopt.dialerProxy chaining fail-closed so real IP is never exposed directly!
		if rawSockopt, sp, sc := jsonFieldCI(stream, "sockopt"); sc {
			return Profile{}, false
		} else if sp && rawSockopt != nil {
			sm, ok := rawSockopt.(map[string]any)
			if !ok {
				return Profile{}, false
			}
			if dpVal, dp, dc := jsonFieldCI(sm, "dialerProxy"); dc || (dp && hasNonEmptyJSONValue(dpVal)) {
				return Profile{}, false
			}
		}

		var sec string
		if rawSec, present, conflict := jsonFieldCI(stream, "security"); conflict {
			return Profile{}, false
		} else if present && rawSec != nil {
			s, ok := rawSec.(string)
			if !ok {
				return Profile{}, false
			}
			sec = strings.ToLower(strings.TrimSpace(s))
		}
		switch sec {
		case "", "none":
		case "tls":
			rawTLS, present, conflict := jsonFieldCI(stream, "tlsSettings")
			if conflict {
				return Profile{}, false
			}
			var tlsSet map[string]any
			if present && rawTLS != nil {
				var ok bool
				tlsSet, ok = rawTLS.(map[string]any)
				if !ok {
					return Profile{}, false
				}
			}
			// Never silently discard explicit Xray TLS certificate pinning (string OR JSON array, any case)!
			for _, pinKey := range []string{"pinnedPeerCertificateChainSha256", "pinnedPeerCertSha256", "pinnedPeerCertificatePublicKeySha256"} {
				if pv, pp, pc := jsonFieldCI(tlsSet, pinKey); pc || (pp && hasNonEmptyJSONValue(pv)) {
					return Profile{}, false
				}
			}
			sni := firstNonEmpty(strings.TrimSpace(asJSONString(tlsSet["serverName"])), host)
			fp := firstNonEmpty(strings.TrimSpace(asJSONString(tlsSet["fingerprint"])), "chrome")
			// Hardened: ignore untrusted allowInsecure=true in imported Xray JSON to prevent MITM downgrade!
			tlsObj := map[string]any{
				"enabled":     true,
				"server_name": sni,
				"insecure":    false,
			}
			// sing-box hysteria2 uses QUIC TLS and rejects uTLS fingerprint blocks.
			if proto != "hysteria2" {
				tlsObj["utls"] = map[string]any{"enabled": true, "fingerprint": fp}
			}
			ob["tls"] = tlsObj
		case "reality":
			rawReal, present, conflict := jsonFieldCI(stream, "realitySettings")
			if conflict || !present {
				return Profile{}, false
			}
			realSet, ok := rawReal.(map[string]any)
			if !ok {
				return Profile{}, false
			}
			sni := firstNonEmpty(strings.TrimSpace(asJSONString(realSet["serverName"])), host)
			fp := firstNonEmpty(strings.TrimSpace(asJSONString(realSet["fingerprint"])), "chrome")
			pbk := strings.TrimSpace(asJSONString(realSet["publicKey"]))
			sid := strings.TrimSpace(asJSONString(realSet["shortId"]))
			if pbk == "" {
				return Profile{}, false
			}
			ob["tls"] = map[string]any{
				"enabled":     true,
				"server_name": sni,
				"utls":        map[string]any{"enabled": true, "fingerprint": fp},
				"reality": map[string]any{
					"enabled":    true,
					"public_key": pbk,
					"short_id":   sid,
				},
			}
		default:
			// Reject unrecognized security modes fail-closed instead of silently downgrading to plaintext!
			return Profile{}, false
		}

		var netType string
		if rawNet, present, conflict := jsonFieldCI(stream, "network"); conflict {
			return Profile{}, false
		} else if present && rawNet != nil {
			s, ok := rawNet.(string)
			if !ok {
				return Profile{}, false
			}
			netType = strings.ToLower(strings.TrimSpace(s))
		}
		switch netType {
		case "", "tcp", "raw", "hysteria", "hysteria2":
		case "ws":
			wsSet, _ := stream["wsSettings"].(map[string]any)
			tr := map[string]any{"type": "ws", "path": firstNonEmpty(strings.TrimSpace(asJSONString(wsSet["path"])), "/")}
			if hdrs, ok := wsSet["headers"].(map[string]any); ok {
				if h := strings.TrimSpace(asJSONString(hdrs["Host"])); h != "" {
					tr["headers"] = map[string]any{"Host": h}
				}
			}
			ob["transport"] = tr
		case "grpc":
			gSet, _ := stream["grpcSettings"].(map[string]any)
			ob["transport"] = map[string]any{
				"type":         "grpc",
				"service_name": strings.TrimSpace(asJSONString(gSet["serviceName"])),
			}
		case "httpupgrade":
			huSet, _ := stream["httpupgradeSettings"].(map[string]any)
			tr := map[string]any{"type": "httpupgrade", "path": firstNonEmpty(strings.TrimSpace(asJSONString(huSet["path"])), "/")}
			if h := strings.TrimSpace(asJSONString(huSet["host"])); h != "" {
				tr["host"] = h
			}
			ob["transport"] = tr
		case "xhttp", "splithttp":
			xSet, _ := stream["xhttpSettings"].(map[string]any)
			if xSet == nil {
				xSet, _ = stream["splithttpSettings"].(map[string]any)
			}
			tr := map[string]any{
				"type": "xhttp",
				"path": firstNonEmpty(strings.TrimSpace(asJSONString(xSet["path"])), "/"),
				"mode": firstNonEmpty(strings.TrimSpace(asJSONString(xSet["mode"])), "auto"),
			}
			if h := strings.TrimSpace(asJSONString(xSet["host"])); h != "" {
				tr["host"] = h
			}
			if extra, ok := xSet["extra"]; ok && extra != nil {
				tr["extra"] = extra
			}
			ob["transport"] = tr
		case "http", "h2":
			hSet, _ := stream["httpSettings"].(map[string]any)
			tr := map[string]any{
				"type": "http",
				"path": firstNonEmpty(strings.TrimSpace(asJSONString(hSet["path"])), "/"),
			}
			if hosts, ok := hSet["host"].([]any); ok && len(hosts) > 0 {
				var hs []string
				for _, hv := range hosts {
					if s := strings.TrimSpace(asJSONString(hv)); s != "" {
						hs = append(hs, s)
					}
				}
				if len(hs) > 0 {
					tr["host"] = hs
				}
			}
			ob["transport"] = tr
		default:
			// Reject unsupported transports (e.g. kcp/quic/h2/domainsocket) instead of silently turning them into plain TCP!
			return Profile{}, false
		}
	}

	if tag == "" {
		tag = fmt.Sprintf("%s %s (%d)", strings.ToUpper(proto), host, idx+1)
	}
	obBytes, _ := json.Marshal(ob)
	return Profile{
		ID:       shortID(fmt.Sprintf("xray:%s:%s:%d:%s:%s", proto, host, port, tag, string(obBytes))),
		Name:     tag,
		Protocol: proto,
		Address:  host,
		Port:     port,
		Country:  DetectCountry(tag),
		Outbound: ob,
	}, true
}

func jsonFieldCI(m map[string]any, key string) (val any, present bool, conflict bool) {
	if m == nil {
		return nil, false, false
	}
	for k, v := range m {
		if strings.EqualFold(k, key) {
			if present {
				return nil, true, true
			}
			val = v
			present = true
		}
	}
	return val, present, false
}

func hasNonEmptyJSONValue(v any) bool {
	if v == nil {
		return false
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x) != ""
	case []any:
		for _, it := range x {
			if hasNonEmptyJSONValue(it) {
				return true
			}
		}
		return false
	case []string:
		for _, it := range x {
			if strings.TrimSpace(it) != "" {
				return true
			}
		}
		return false
	default:
		return true
	}
}

func asJSONString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	default:
		return ""
	}
}

func asJSONInt(v any, def int) int {
	switch x := v.(type) {
	case float64:
		if int(x) > 0 {
			return int(x)
		}
	case int:
		if x > 0 {
			return x
		}
	case string:
		if n, err := strconv.Atoi(strings.TrimSpace(x)); err == nil && n > 0 {
			return n
		}
	}
	return def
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
	for _, pref := range []string{"valtis-aegis://", "aegis://", "anytls://", "valtis://crypt/", "vless://", "vmess://", "trojan://", "ss://", "hy2://", "hysteria2://", "tuic://", "wireguard://", "wg://", "vpn://", "socks://", "socks5://", "{", "["} {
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
