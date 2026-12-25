package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	ErrHappCryptUnsupported     = errors.New("Зашифрованная ссылка happ://crypt открывается только в приложении Happ. Скопируйте обычную ссылку подписки (https://...) или прямой ключ (vless://, trojan://, hy2://).")
	ErrHTMLSubscriptionResponse = errors.New("Сервер подписки вернул HTML-страницу вместо списка серверов. Проверьте ссылку подписки или переключите User-Agent.")
	ErrHomepageURL              = errors.New("Вы вставили адрес главной страницы сайта, а не ссылку подписки. Скопируйте полную ссылку подписки из бота (обычно содержит /sub/... или токен) либо прямой ключ.")
	embeddedLinkRe              = regexp.MustCompile(`(?i)(?:^|[\s"'<>(\[])((?:happ://add/|v2raytun://import/|hiddify://import/|streisand://import/|v2box://import/|valtis://add/|valtis://crypt/|throne://add/|valtis-aegis://|aegis://|anytls://|vless://|vmess://|trojan://|ss://|hy2://|hysteria2://|tuic://|wireguard://|wg://|vpn://|https?://)\S+)`)
)

// QuickLink represents an actionable external link announced by a subscription provider
// (e.g., personal cabinet, support chat, Telegram channel, announcement page, renewal link).
type QuickLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
	Kind  string `json:"kind"` // "web" | "support" | "telegram" | "announce" | "renew" | "link"
}

// Subscription stores remote subscription metadata (Happ / Remnawave / Marzban / Hiddify headers) and UI pin/collapse state.
type Subscription struct {
	ID                 string      `json:"id"`
	Name               string      `json:"name"`
	URL                string      `json:"url"`
	Description        string      `json:"description,omitempty"`
	WebPageURL         string      `json:"webPageUrl,omitempty"`
	SupportURL         string      `json:"supportUrl,omitempty"`
	AnnounceURL        string      `json:"announceUrl,omitempty"`
	QuickLinks         []QuickLink `json:"quickLinks,omitempty"`
	Upload             int64       `json:"upload"`
	Download           int64       `json:"download"`
	Total              int64       `json:"total"`
	Expire             int64       `json:"expire"`
	UpdatedAt          int64       `json:"updatedAt"`
	ProfileCount       int         `json:"profileCount"`
	Pinned             bool        `json:"pinned,omitempty"`
	Collapsed          bool        `json:"collapsed,omitempty"`
	RoutingProfile     string      `json:"routingProfile,omitempty"`
	HideServerIP       bool        `json:"hideServerIp,omitempty"`
	HideServerIPReason string      `json:"hideServerIpReason,omitempty"`
}

// FetchOptions controls HWID, User-Agent spoofing, and optional active-tunnel proxy routing
// when fetching a subscription URL (even while VPN is connected).
type FetchOptions struct {
	SendHWID        bool
	HWID            string
	DeviceOS        string
	VerOS           string
	DeviceModel     string
	UserAgent       string
	StrictUserAgent bool
	ProxyURL        string // Optional local active VPN proxy (e.g. "http://127.0.0.1:20809" or "socks5://127.0.0.1:20808")
}

// UnwrapInput removes quotes/messenger fluff and unwraps Happ/V2RayTun/Hiddify/Clash/Sing-box deep links.
func UnwrapInput(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("Пустое поле: вставьте ключ или ссылку подписки.")
	}
	if len(s) >= 2 && ((strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`)) || (strings.HasPrefix(s, `<`) && strings.HasSuffix(s, `>`))) {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "happ://crypt") {
		return "", ErrHappCryptUnsupported
	}
	if strings.HasPrefix(lower, valtisCryptPrefix) {
		dec, err := DecryptSubscriptionURI(s)
		if err != nil {
			return "", err
		}
		return UnwrapInput(dec)
	}

	prefixes := []string{
		"happ://add/", "v2raytun://import/", "hiddify://import/",
		"streisand://import/", "v2box://import/", "valtis://add/", "throne://add/",
	}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			inner := strings.TrimSpace(s[len(p):])
			if strings.Contains(strings.ToLower(inner), "%3a%2f%2f") {
				if dec, err := url.QueryUnescape(inner); err == nil {
					inner = strings.TrimSpace(dec)
				}
			}
			if (p == "valtis://add/" || p == "throne://add/") && !strings.Contains(inner, "://") {
				if dec, ok := tryDecodeBase64Any(inner); ok {
					return strings.TrimSpace(dec), nil
				}
			}
			return UnwrapInput(inner)
		}
	}

	if strings.HasPrefix(lower, "sing-box://") || strings.HasPrefix(lower, "clash://") || strings.HasPrefix(lower, "clashmeta://") || strings.HasPrefix(lower, "hiddify://") {
		if u, err := url.Parse(s); err == nil {
			q := u.Query()
			for _, key := range []string{"url", "link", "config"} {
				if v := strings.TrimSpace(q.Get(key)); v != "" {
					return UnwrapInput(v)
				}
			}
		}
	}

	if !strings.Contains(s, "\n") && !hasDirectPrefix(lower) {
		if m := embeddedLinkRe.FindStringSubmatch(s); len(m) >= 2 && m[1] != "" {
			return UnwrapInput(m[1])
		}
	}
	return s, nil
}

func hasDirectPrefix(lower string) bool {
	for _, p := range []string{
		"http://", "https://", "valtis-aegis://", "aegis://", "anytls://",
		"vless://", "vmess://", "trojan://", "ss://", "hy2://", "hysteria2://",
		"tuic://", "wireguard://", "wg://", "vpn://", "valtis://crypt/", "socks://", "socks5://", "{", "[",
	} {
		if strings.HasPrefix(lower, p) {
			return true
		}
	}
	if reg := ActiveCustomRegistry(); reg != nil && reg.HasPrefix(lower) {
		return true
	}
	return false
}

// IsSubscriptionURL returns true when the unwrapped string is a single HTTP(S) subscription link.
func IsSubscriptionURL(s string) bool {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "\n") || strings.Contains(s, " ") {
		return false
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "http://") && !strings.HasPrefix(lower, "https://") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return false
	}
	if u.User != nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
		return false
	}
	if net.ParseIP(u.Hostname()) != nil && u.Port() != "" && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
		return false
	}
	return true
}

// FetchSubscription downloads a remote subscription URL with Happ/Remnawave HWID headers,
// optional client User-Agent spoofing, and strict active-VPN proxy routing (zero IP leaks while connected).
func FetchSubscription(subURL string, opts FetchOptions) (*Subscription, []Profile, error) {
	return FetchSubscriptionContext(context.Background(), subURL, opts)
}

// FetchSubscriptionContext downloads a remote subscription URL honoring cancellation via ctx.
// When opts.ProxyURL is set (active VPN tunnel), requests stay strictly inside the tunnel and NEVER
// silently fall back to direct ISP dialing (prevents leaking the user's real IP and subscription token).
func FetchSubscriptionContext(ctx context.Context, subURL string, opts FetchOptions) (*Subscription, []Profile, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	uaList := []string{
		"Valtis/1.1.9 (sing-box; v2rayN; HiddifyNext)",
		"Happ/2.4.0/Windows",
		"v2rayN/7.10 (Valtis/1.1.9)",
		"HiddifyNext/2.5.7 (Valtis/1.1.9)",
	}
	if custom := strings.TrimSpace(opts.UserAgent); custom != "" {
		if opts.StrictUserAgent {
			uaList = []string{custom}
		} else {
			uaList = append([]string{custom}, uaList...)
		}
	}

	seen := map[string]bool{}
	var lastErr error
	for _, ua := range uaList {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if seen[ua] {
			continue
		}
		seen[ua] = true
		sub, profs, err := fetchSubOnce(ctx, subURL, ua, opts)
		if err == nil {
			return sub, profs, nil
		}
		lastErr = err
		if strings.HasPrefix(err.Error(), "Ошибка сети:") || errors.Is(err, ErrHomepageURL) {
			break
		}
		if !errors.Is(err, ErrHTMLSubscriptionResponse) && strings.Contains(err.Error(), "HTTP 403") {
			break
		}
	}
	if lastErr != nil && strings.TrimSpace(opts.ProxyURL) != "" && strings.HasPrefix(lastErr.Error(), "Ошибка сети:") {
		return nil, nil, fmt.Errorf("Не удалось обновить подписку через активный VPN (%v)", lastErr)
	}
	return nil, nil, lastErr
}

func buildSubscriptionHTTPTransport(proxyRaw string) (*http.Transport, error) {
	tr := &http.Transport{
		DialContext: (&net.Dialer{
			Timeout:   10 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ForceAttemptHTTP2:     true,
		DisableKeepAlives:     true,
	}
	if p := strings.TrimSpace(proxyRaw); p != "" {
		pu, err := url.Parse(p)
		if err != nil || pu.Host == "" {
			return nil, fmt.Errorf("некорректный адрес локального VPN-прокси %q (прямой обход заблокирован)", p)
		}
		tr.Proxy = http.ProxyURL(pu)
	}
	return tr, nil
}

func fetchSubOnce(ctx context.Context, subURL, ua string, opts FetchOptions) (*Subscription, []Profile, error) {
	origURL, perr := url.Parse(strings.TrimSpace(subURL))
	if perr != nil || origURL.Host == "" {
		return nil, nil, fmt.Errorf("некорректный URL подписки")
	}
	// Reject plaintext http:// for non-loopback subscription hosts (prevents ISP HWID/token interception)
	if strings.EqualFold(origURL.Scheme, "http") {
		h := strings.ToLower(origURL.Hostname())
		if h != "127.0.0.1" && h != "localhost" && h != "::1" {
			return nil, nil, errors.New("незащищенная подписка http:// заблокирована (используйте https://)")
		}
	}
	tr, terr := buildSubscriptionHTTPTransport(opts.ProxyURL)
	if terr != nil {
		return nil, nil, terr
	}
	defer tr.CloseIdleConnections()
	client := &http.Client{
		Timeout:   20 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("too many redirects")
			}
			// Block HTTPS -> HTTP protocol downgrade on redirects
			if strings.EqualFold(origURL.Scheme, "https") && !strings.EqualFold(req.URL.Scheme, "https") {
				return errors.New("redirect downgrade from https to http blocked")
			}
			// Strip device fingerprint headers on cross-origin redirects
			if !strings.EqualFold(req.URL.Host, origURL.Host) {
				req.Header.Del("x-hwid")
				req.Header.Del("x-device-os")
				req.Header.Del("x-ver-os")
				req.Header.Del("x-device-model")
			}
			return nil
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, subURL, nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")

	if opts.SendHWID && strings.TrimSpace(opts.HWID) != "" {
		req.Header.Set("x-hwid", strings.TrimSpace(opts.HWID))
		if opts.DeviceOS != "" {
			req.Header.Set("x-device-os", opts.DeviceOS)
		}
		if opts.VerOS != "" {
			req.Header.Set("x-ver-os", opts.VerOS)
		}
		if opts.DeviceModel != "" {
			req.Header.Set("x-device-model", opts.DeviceModel)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("Ошибка сети: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 16*1024*1024))
	if err != nil {
		return nil, nil, fmt.Errorf("Ошибка чтения ответа: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, nil, fmt.Errorf("Сервер подписки вернул HTTP %d", resp.StatusCode)
	}

	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if strings.Contains(ct, "text/html") || looksLikeHTML(string(body)) {
		if u, err := url.Parse(subURL); err == nil && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
			return nil, nil, ErrHomepageURL
		}
		return nil, nil, ErrHTMLSubscriptionResponse
	}

	profs, err := ParseSubscription(string(body))
	if err != nil {
		return nil, nil, err
	}

	sub := &Subscription{
		ID:           shortID("sub|" + subURL),
		Name:         extractSubTitle(resp.Header, subURL),
		URL:          subURL,
		UpdatedAt:    time.Now().Unix(),
		ProfileCount: len(profs),
	}
	parseSubUserInfo(resp.Header.Get("subscription-userinfo"), sub)
	parseSubMetadata(resp.Header, string(body), sub)
	for i := range profs {
		profs[i].SubID = sub.ID
	}
	return sub, profs, nil
}

func looksLikeHTML(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return strings.HasPrefix(l, "<!doctype html") || strings.HasPrefix(l, "<html") || strings.Contains(l, "<head>") && strings.Contains(l, "<body")
}

func extractSubTitle(h http.Header, rawURL string) string {
	if t := decodeSubMetaValue(h.Get("profile-title")); t != "" {
		return t
	}
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "Subscription"
}

var metaURLRe = regexp.MustCompile(`(?i)(?:https?://|tg://)[^\s<>"')\]\}]+`)

func decodeSubMetaValue(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(t), "base64:") {
		if dec, ok := tryDecodeBase64Any(strings.TrimSpace(t[7:])); ok && strings.TrimSpace(dec) != "" {
			t = strings.TrimSpace(dec)
		}
	}
	if strings.Contains(t, "%") && !strings.HasPrefix(strings.ToLower(t), "http://") && !strings.HasPrefix(strings.ToLower(t), "https://") && !strings.HasPrefix(strings.ToLower(t), "tg://") {
		if unesc, err := url.QueryUnescape(t); err == nil && strings.TrimSpace(unesc) != "" {
			t = strings.TrimSpace(unesc)
		}
	}
	return strings.TrimSpace(t)
}

func isSafeExternalURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme == "tg" {
		return u.Host != "" || u.Opaque != "" || u.Path != ""
	}
	return (scheme == "https" || scheme == "http") && u.Host != ""
}

func sanitizeMetaURL(raw string) string {
	v := strings.TrimSpace(decodeSubMetaValue(raw))
	v = strings.TrimRight(v, ".,;!?")
	if !isSafeExternalURL(v) {
		return ""
	}
	return v
}

func inferLinkLabelAndKind(rawURL, fallbackLabel, fallbackKind string) (string, string) {
	lower := strings.ToLower(rawURL)
	if strings.HasPrefix(lower, "tg://") || strings.Contains(lower, "t.me/") || strings.Contains(lower, "telegram.me/") {
		if fallbackKind == "support" {
			return "Поддержка TG", "support"
		}
		return "Telegram", "telegram"
	}
	if fallbackLabel != "" {
		return fallbackLabel, fallbackKind
	}
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		return u.Hostname(), "link"
	}
	return "Ссылка", "link"
}

// parseSubMetadata extracts description/announcements and quick navigation links from
// Happ, Remnawave, Marzban, Hiddify, and v2rayN HTTP headers plus body `#directive` comments.
func parseSubMetadata(h http.Header, rawBody string, sub *Subscription) {
	bodyText := strings.TrimSpace(rawBody)
	if bodyText != "" && !containsKnownScheme(bodyText) {
		if dec, ok := tryDecodeBase64Any(bodyText); ok {
			bodyText = dec
		}
	}

	// Collect optional `#key: value` metadata directives from subscription body comments
	// (supports unlimited multiline `#description:` / `#announce:` continuation lines).
	bodyMeta := map[string]string{}
	lastDescKey := ""
	for _, line := range strings.Split(strings.ReplaceAll(bodyText, "\r\n", "\n"), "\n") {
		l := strings.TrimSpace(line)
		if !strings.HasPrefix(l, "#") {
			lastDescKey = ""
			continue
		}
		bodyLine := strings.TrimSpace(l[1:])
		if kv := strings.SplitN(bodyLine, ":", 2); len(kv) == 2 {
			k := strings.ToLower(strings.TrimSpace(kv[0]))
			v := strings.TrimSpace(kv[1])
			// Treat as key:value only when key looks like a clean metadata token (no spaces)
			if k != "" && !strings.ContainsAny(k, " \t") && v != "" {
				if k == "description" || k == "announce" || k == "profile-description" || k == "subscription-description" || k == "x-description" || k == "notice" {
					if prev, exists := bodyMeta[k]; exists {
						bodyMeta[k] = prev + "\n" + v
					} else {
						bodyMeta[k] = v
					}
					lastDescKey = k
				} else {
					if _, exists := bodyMeta[k]; !exists {
						bodyMeta[k] = v
					}
					lastDescKey = ""
				}
				continue
			}
		}
		// Continuation comment line for multiline description (`# ...`)
		if lastDescKey != "" && bodyLine != "" {
			bodyMeta[lastDescKey] = bodyMeta[lastDescKey] + "\n" + bodyLine
		}
	}

	pickMeta := func(keys ...string) string {
		for _, k := range keys {
			if v := decodeSubMetaValue(h.Get(k)); v != "" {
				return v
			}
			if v := decodeSubMetaValue(bodyMeta[strings.ToLower(k)]); v != "" {
				return v
			}
		}
		return ""
	}

	// 1. Rich Multiline Description / Announcement (unescape \n, strip control bytes, generous 64 KB DoS guard)
	desc := pickMeta("announce", "profile-description", "subscription-description", "description", "x-description", "notice")
	desc = strings.ReplaceAll(desc, `\n`, "\n")
	sub.Description = sanitizeMetadataText(desc, 65536)

	// 1b. Per-Subscription Owner IP Hiding Policy (e.g. HTTP `hide-server-ip: 1` or `#hide-server-ip: true`)
	hideRaw := strings.ToLower(strings.TrimSpace(pickMeta(
		"hide-server-ip", "x-hide-server-ip", "x-valtis-hide-ip",
		"profile-hide-ip", "x-hide-ip", "hide-ip", "hide-settings",
	)))
	if hideRaw == "1" || hideRaw == "true" || hideRaw == "yes" || hideRaw == "on" || hideRaw == "locked" {
		sub.HideServerIP = true
	}
	if reason := pickMeta("hide-server-ip-reason", "x-valtis-hide-ip-reason", "hide-ip-reason"); reason != "" {
		sub.HideServerIPReason = sanitizeMetadataText(reason, 512)
	}

	// 2. Standard Quick Links from headers + body comments
	seen := map[string]bool{}
	var links []QuickLink
	addLink := func(raw, label, kind string) string {
		u := sanitizeMetaURL(raw)
		if u == "" || seen[u] {
			return u
		}
		seen[u] = true
		lbl, k := inferLinkLabelAndKind(u, label, kind)
		links = append(links, QuickLink{Label: lbl, URL: u, Kind: k})
		return u
	}

	sub.WebPageURL = addLink(pickMeta("profile-web-page-url", "web-page-url", "website", "homepage"), "Кабинет", "web")
	sub.SupportURL = addLink(pickMeta("support-url", "profile-support-url", "x-support-url", "support"), "Поддержка", "support")
	sub.AnnounceURL = addLink(pickMeta("announce-url", "announcement-url"), "Подробнее", "announce")
	addLink(pickMeta("telegram-url", "tg-url", "profile-telegram-url", "channel-url"), "Telegram", "telegram")
	addLink(pickMeta("renew-url", "buy-url", "payment-url", "billing-url"), "Продлить", "renew")

	// 3. Extract explicit https:// or tg:// URLs embedded inside unlimited description text
	if sub.Description != "" {
		for _, m := range metaURLRe.FindAllString(sub.Description, 20) {
			addLink(m, "", "link")
		}
	}

	if len(links) > 0 {
		sub.QuickLinks = links
	}
}

func parseSubUserInfo(header string, sub *Subscription) {
	for _, part := range strings.Split(header, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		v, err := strconv.ParseInt(strings.TrimSpace(kv[1]), 10, 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(kv[0])) {
		case "upload":
			sub.Upload = v
		case "download":
			sub.Download = v
		case "total":
			sub.Total = v
		case "expire":
			sub.Expire = v
		}
	}
}

// Additional protocol parsers: VMess, Trojan, TUIC, WireGuard, SOCKS5, HTTP proxy.

func parseVMessURI(raw string) (Profile, error) {
	b64 := strings.TrimSpace(strings.TrimPrefix(raw, "vmess://"))
	dec, ok := tryDecodeBase64Any(b64)
	if !ok {
		return Profile{}, errors.New("vmess: invalid base64 payload")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(dec), &m); err != nil {
		return Profile{}, fmt.Errorf("vmess: invalid json: %w", err)
	}
	host := fmt.Sprint(m["add"])
	uuid := fmt.Sprint(m["id"])
	if host == "" || host == "<nil>" || uuid == "" || uuid == "<nil>" {
		return Profile{}, errors.New("vmess: missing add or id")
	}
	port := parsePortOr(fmt.Sprint(m["port"]), 443)
	name := firstNonEmpty(fmt.Sprint(m["ps"]), "VMess "+host)
	if name == "<nil>" {
		name = "VMess " + host
	}
	ob := map[string]any{
		"type":        "vmess",
		"server":      host,
		"server_port": port,
		"uuid":        uuid,
		"security":    "auto",
		"alter_id":    0,
	}
	if strings.EqualFold(fmt.Sprint(m["tls"]), "tls") {
		ob["tls"] = map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(fmt.Sprint(m["sni"]), host),
		}
	}
	if strings.EqualFold(fmt.Sprint(m["net"]), "ws") {
		ob["transport"] = map[string]any{
			"type": "ws",
			"path": firstNonEmpty(fmt.Sprint(m["path"]), "/"),
		}
	}
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "vmess",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}

func parseTrojanURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("trojan: invalid uri: %w", err)
	}
	pass := strings.TrimSpace(u.User.Username())
	host := strings.TrimSpace(u.Hostname())
	if pass == "" || host == "" {
		return Profile{}, errors.New("trojan: missing password or host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	name := decodeFrag(u.Fragment, "Trojan "+host)
	ob := map[string]any{
		"type":        "trojan",
		"server":      host,
		"server_port": port,
		"password":    pass,
		"tls": map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(q.Get("sni"), host),
			"insecure":    q.Get("allowInsecure") == "1" || q.Get("insecure") == "1",
		},
	}
	if strings.EqualFold(q.Get("type"), "ws") {
		ob["transport"] = map[string]any{
			"type": "ws",
			"path": firstNonEmpty(q.Get("path"), "/"),
		}
	}
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "trojan",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}

func parseTUICURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("tuic: invalid uri: %w", err)
	}
	uuid := strings.TrimSpace(u.User.Username())
	pass, _ := u.User.Password()
	host := strings.TrimSpace(u.Hostname())
	if uuid == "" || host == "" {
		return Profile{}, errors.New("tuic: missing uuid or host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	name := decodeFrag(u.Fragment, "TUIC "+host)
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "tuic",
		Address:  host,
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: map[string]any{
			"type":               "tuic",
			"server":             host,
			"server_port":        port,
			"uuid":               uuid,
			"password":           pass,
			"congestion_control": firstNonEmpty(q.Get("congestion_control"), "bbr"),
			"tls": map[string]any{
				"enabled":     true,
				"server_name": firstNonEmpty(q.Get("sni"), host),
				"alpn":        []string{"h3"},
			},
		},
	}, nil
}

func parseSOCKSURI(raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" {
		return Profile{}, errors.New("socks: invalid uri")
	}
	port := parsePortOr(u.Port(), 1080)
	name := decodeFrag(u.Fragment, "SOCKS "+u.Hostname())
	ob := map[string]any{
		"type":        "socks",
		"server":      u.Hostname(),
		"server_port": port,
		"version":     "5",
	}
	if u.User != nil {
		ob["username"] = u.User.Username()
		if p, ok := u.User.Password(); ok {
			ob["password"] = p
		}
	}
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "socks",
		Address:  u.Hostname(),
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}
