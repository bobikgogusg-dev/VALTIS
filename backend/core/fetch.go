package core

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	utls "github.com/metacubex/utls"

	"valtis-next/backend/packet"
	"valtis-next/backend/probe"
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

// MaxSubscriptionQuotaBars caps visual traffic quota bars rendered per subscription (extras stay in Description).
const MaxSubscriptionQuotaBars = 3

// SubscriptionQuotaBar represents one author-configured traffic/limit progress bar
// (e.g., Main 455 GB / unlimited, LTE 75 MB / 15.0 GB, or a custom 3rd quota bar).
type SubscriptionQuotaBar struct {
	ID         string `json:"id"`
	Label      string `json:"label"`                // Author-customizable title (e.g., "Основной", "LTE", "Игровой")
	UsedBytes  int64  `json:"usedBytes"`            // Spent traffic in bytes
	TotalBytes int64  `json:"totalBytes"`           // Limit in bytes (0 when Unlimited=true)
	Unlimited  bool   `json:"unlimited,omitempty"`  // True when total is 0 / unlimited (∞)
	Kind       string `json:"kind"`                 // "main" | "lte" | "custom"
	UsedText   string `json:"usedText,omitempty"`   // Optional author display text (e.g., "75 МБ")
	TotalText  string `json:"totalText,omitempty"`  // Optional author display text (e.g., "15,0 ГБ" or "∞")
}

// SubscriptionTSPUConfig holds per-subscription TSPU 16 KB & TLS Handshake Shield parameters.
// Can be tuned by the user per subscription OR pre-configured and locked by the key owner via subscription headers.
type SubscriptionTSPUConfig struct {
	Enabled         bool   `json:"enabled"`
	HandshakeShield bool   `json:"handshakeShield"`
	Anti16KBGuard   bool   `json:"anti16kbGuard"`
	FragmentMode    string `json:"fragmentMode"`              // "off" | "stealth" | "aggressive"
	FragmentLength  string `json:"fragmentLength,omitempty"`  // e.g. "40-90" or "10-30"
	FragmentDelay   string `json:"fragmentDelay,omitempty"`   // e.g. "10-35" ms
	PacketsMode     string `json:"packetsMode,omitempty"`     // "auto" | "1-3" | "tlshello"
	XHTTPPadding    bool   `json:"xhttpPadding"`              // Xray XHTTP xPaddingBytes/xPaddingObfsMode anti-16KB burst guard
	UTLSFingerprint string `json:"utlsFingerprint,omitempty"` // "chrome" | "firefox" | "safari" | "randomized"
}

// Normalize clamps fields to safe technical ranges for both sing-box and Xray-core.
func (c *SubscriptionTSPUConfig) Normalize() {
	c.FragmentMode = strings.ToLower(strings.TrimSpace(c.FragmentMode))
	switch c.FragmentMode {
	case "auto", "off", "stealth", "aggressive":
	default:
		c.FragmentMode = "stealth"
	}
	c.FragmentLength = strings.TrimSpace(c.FragmentLength)
	if !packet.ValidateFragLengthRange(c.FragmentLength) {
		if c.FragmentMode == "aggressive" {
			c.FragmentLength = "10-30"
		} else {
			c.FragmentLength = "40-90"
		}
	}
	c.FragmentDelay = strings.TrimSpace(c.FragmentDelay)
	if !packet.ValidateFragDelayRange(c.FragmentDelay) {
		if c.FragmentMode == "aggressive" {
			c.FragmentDelay = "5-20"
		} else {
			c.FragmentDelay = "10-35"
		}
	}
	c.PacketsMode = strings.ToLower(strings.TrimSpace(c.PacketsMode))
	switch c.PacketsMode {
	case "auto", "1-3", "tlshello":
	default:
		c.PacketsMode = "auto"
	}
	c.UTLSFingerprint = strings.ToLower(strings.TrimSpace(c.UTLSFingerprint))
	switch c.UTLSFingerprint {
	case "chrome", "firefox", "safari", "edge", "ios", "android", "360", "qq", "randomized":
	default:
		c.UTLSFingerprint = "chrome"
	}
}

// SubscriptionUpdateCard represents an owner-authored update / announcement card
// delivered via subscription headers (`valtis-updates` / `x-valtis-updates` / `valtis-update-title`).
// Owners can set priority: "optional" (по желанию), "prominent" (заметный значок !), or "mandatory"
// (принудительный: открывает окно объявления и требует подтвердить прочтение).
type SubscriptionUpdateCard struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Body        string `json:"body"`
	Badge       string `json:"badge,omitempty"`       // e.g. "NEW", "ВАЖНО", "v2.0"
	Tone        string `json:"tone,omitempty"`        // "info" | "success" | "warn"
	Priority    string `json:"priority,omitempty"`    // "optional" | "prominent" | "mandatory"
	Mandatory   bool   `json:"mandatory,omitempty"`   // true when owner requires opening/acknowledging
	AccentColor string `json:"accentColor,omitempty"` // optional #RRGGBB custom owner accent
	Icon        string `json:"icon,omitempty"`        // "exclamation" | "bell" | "megaphone" | "sparkles" | "shield" | "flame"
	ButtonLabel string `json:"buttonLabel,omitempty"` // optional CTA button text for URL
	Date        string `json:"date,omitempty"`        // e.g. "26.12.2026"
	URL         string `json:"url,omitempty"`         // validated https:// / http:// / tg:// link
}

// SubscriptionRefreshDiff records exact additions, removals, parameter updates, and preserved user edits after refreshing a subscription.
type SubscriptionRefreshDiff struct {
	UpdatedAt        int64    `json:"updatedAt"`
	AddedNames       []string `json:"addedNames,omitempty"`
	RemovedNames     []string `json:"removedNames,omitempty"`
	UpdatedNames     []string `json:"updatedNames,omitempty"`
	UserRenamedCount int      `json:"userRenamedCount,omitempty"`
	UserIconCount    int      `json:"userIconCount,omitempty"`
	TotalAfter       int      `json:"totalAfter"`
}

// Subscription stores remote subscription metadata (Happ / Remnawave / Marzban / Hiddify / VALTIS headers)
// plus per-subscription pin/collapse/order/hashtag and TSPU 16 KB owner-governance state.
type Subscription struct {
	ID                  string                  `json:"id"`
	Name                string                  `json:"name"`
	URL                 string                  `json:"url"`
	Description         string                  `json:"description,omitempty"`
	WebPageURL          string                  `json:"webPageUrl,omitempty"`
	SupportURL          string                  `json:"supportUrl,omitempty"`
	AnnounceURL         string                  `json:"announceUrl,omitempty"`
	QuickLinks          []QuickLink             `json:"quickLinks,omitempty"`
	QuotaBars           []SubscriptionQuotaBar  `json:"quotaBars,omitempty"`
	Upload              int64                   `json:"upload"`
	Download            int64                   `json:"download"`
	Total               int64                   `json:"total"`
	Expire              int64                   `json:"expire"`
	UpdatedAt           int64                   `json:"updatedAt"`
	ProfileCount        int                     `json:"profileCount"`
	Pinned              bool                    `json:"pinned,omitempty"`
	Collapsed           bool                    `json:"collapsed,omitempty"`
	OrderIndex          int                     `json:"orderIndex,omitempty"`
	Tags                []string                `json:"tags,omitempty"`
	OwnerTags           []string                `json:"ownerTags,omitempty"`
	OwnerPinned         *bool                   `json:"ownerPinned,omitempty"`
	OwnerOrder          *int                    `json:"ownerOrder,omitempty"`
	PinUserTouched      bool                    `json:"pinUserTouched,omitempty"`
	OrderUserTouched    bool                    `json:"orderUserTouched,omitempty"`
	RoutingProfile      string                  `json:"routingProfile,omitempty"`
	UpdateIntervalHours int                     `json:"updateIntervalHours,omitempty"`
	HideServerIP        bool                    `json:"hideServerIp,omitempty"`
	HideServerIPReason  string                  `json:"hideServerIpReason,omitempty"`
	TSPU                *SubscriptionTSPUConfig  `json:"tspu,omitempty"`
	TSPUUserTouched     bool                     `json:"tspuUserTouched,omitempty"`
	OwnerTSPU           *SubscriptionTSPUConfig  `json:"ownerTspu,omitempty"`
	LockTSPU            bool                     `json:"lockTspu,omitempty"`
	LockTSPUReason      string                   `json:"lockTspuReason,omitempty"`
	Policy              *SubscriptionPolicy      `json:"policy,omitempty"`
	OwnerPolicy         *SubscriptionOwnerPolicy `json:"ownerPolicy,omitempty"`
	CustomIcon          string                   `json:"customIcon,omitempty"`
	OwnerIcon           string                   `json:"ownerIcon,omitempty"`
	IconUserTouched     bool                     `json:"iconUserTouched,omitempty"`
	ExpiryFormat        string                   `json:"expiryFormat,omitempty"`
	ExpiryLabel         string                   `json:"expiryLabel,omitempty"`
	ExpiryWarnDays      int                      `json:"expiryWarnDays,omitempty"`
	ExpiryUserTouched   bool                     `json:"expiryUserTouched,omitempty"`
	RoutingLink         string                   `json:"routingLink,omitempty"`
	LastRefreshDiff     *SubscriptionRefreshDiff `json:"lastRefreshDiff,omitempty"`
	Updates             []SubscriptionUpdateCard `json:"updates,omitempty"`
	UpdatesHash         string                   `json:"updatesHash,omitempty"`
	UpdatesReadHash     string                   `json:"updatesReadHash,omitempty"`
	UpdatesHidden       bool                     `json:"updatesHidden,omitempty"`
	usedFallbackUA      bool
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
	if p := u.Port(); p != "" && (u.Path == "" || u.Path == "/") && u.RawQuery == "" {
		// Standalone HTTP(S) proxy on explicit non-standard port (or IP:port) is a proxy node, not a subscription URL.
		if net.ParseIP(u.Hostname()) != nil || (p != "80" && p != "443") {
			return false
		}
	}
	return true
}

// FetchSubscription downloads a remote subscription URL with Happ/Remnawave HWID headers,
// optional client User-Agent spoofing, and strict active-VPN proxy routing (zero IP leaks while connected).
func FetchSubscription(subURL string, opts FetchOptions) (*Subscription, []Profile, error) {
	return FetchSubscriptionContext(context.Background(), subURL, opts)
}

// FetchSubscriptionContext downloads a remote subscription URL honoring cancellation via ctx.
// Uses Chrome uTLS fingerprint on direct HTTPS requests (prevents Cloudflare/anti-bot HTTP 503 on Go TLS),
// retries transient 503/502/429 responses cleanly, and when opts.ProxyURL is set (active VPN tunnel),
// stays strictly inside the tunnel without leaking the user's real IP.
func FetchSubscriptionContext(ctx context.Context, subURL string, opts FetchOptions) (*Subscription, []Profile, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	uaList := []string{
		"Valtis/1.5.1",
		"Valtis/1.5.1 (Happ/4.7.2; sing-box; v2rayN; HiddifyNext)",
		"Happ/4.7.2/Windows",
		"v2rayN/7.10",
		"HiddifyNext/2.5.7 (Windows)",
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
	for idx, ua := range uaList {
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if seen[ua] {
			continue
		}
		seen[ua] = true
		// First try Chrome uTLS fingerprint on public HTTPS, falling back to standard TLS if needed.
		sub, profs, err := fetchSubOnce(ctx, subURL, ua, opts, true)
		if err == nil {
			if sub != nil && idx > 0 {
				sub.usedFallbackUA = true
			}
			return sub, profs, nil
		}
		if strings.Contains(err.Error(), "HTTP 503") || strings.Contains(err.Error(), "HTTP 502") || strings.Contains(err.Error(), "HTTP 429") || strings.Contains(err.Error(), "utls") {
			// Brief jittered retry with standard TLS / next UA to survive Cloudflare transient 503 or WAF challenge
			select {
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			case <-time.After(time.Duration(250+idx*150) * time.Millisecond):
			}
			if sub2, profs2, err2 := fetchSubOnce(ctx, subURL, ua, opts, false); err2 == nil {
				if sub2 != nil && idx > 0 {
					sub2.usedFallbackUA = true
				}
				return sub2, profs2, nil
			} else {
				err = err2
			}
		}
		lastErr = err
		if errors.Is(err, ErrHomepageURL) {
			break
		}
		if strings.HasPrefix(err.Error(), "Ошибка сети:") && idx >= 1 {
			break
		}
	}
	if lastErr != nil && strings.TrimSpace(opts.ProxyURL) != "" && strings.HasPrefix(lastErr.Error(), "Ошибка сети:") {
		return nil, nil, fmt.Errorf("Не удалось обновить подписку через активный VPN (%v)", lastErr)
	}
	return nil, nil, lastErr
}

var errURLScrubRe = regexp.MustCompile(`(?i)\b(?:https?|socks5?)://[^\s"'<>]+`)

func sanitizeNetworkError(err error, subURL string) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if subURL != "" {
		s = strings.ReplaceAll(s, subURL, redactURLForLog(subURL))
	}
	s = errURLScrubRe.ReplaceAllStringFunc(s, func(m string) string {
		return redactURLForLog(m)
	})
	return s
}

func dialSafePublicTCP(ctx context.Context, dialer *net.Dialer, network, addr string, allowLoopback bool) (net.Conn, error) {
	if allowLoopback {
		return dialer.DialContext(ctx, network, addr)
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	h := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".localhost") ||
		strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".internal") ||
		strings.HasSuffix(h, ".lan") || strings.HasSuffix(h, ".home.arpa") {
		return nil, errors.New("connection to internal host blocked (SSRF protection)")
	}
	if ip := net.ParseIP(h); ip != nil {
		if probe.IsPrivateOrRestrictedIP(ip) {
			return nil, errors.New("connection to private/restricted IP blocked (SSRF protection)")
		}
		return dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, h)
	if err != nil || len(ips) == 0 {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("dns lookup returned no addresses")
	}
	var allowed net.IP
	for _, ip := range ips {
		if probe.IsPrivateOrRestrictedIP(ip.IP) {
			return nil, errors.New("resolved private/restricted IP blocked (SSRF protection)")
		}
		if allowed == nil {
			allowed = ip.IP
		}
	}
	return dialer.DialContext(ctx, network, net.JoinHostPort(allowed.String(), port))
}

func dialUTLSChromeHTTP11Safe(allowLoopback bool) func(ctx context.Context, network, addr string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(addr)
		if err != nil {
			host = addr
		}
		rawConn, err := dialSafePublicTCP(ctx, dialer, network, addr, allowLoopback)
		if err != nil {
			return nil, err
		}
		spec, err := utls.UTLSIdToSpec(utls.HelloChrome_Auto)
		if err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		for _, ext := range spec.Extensions {
			if alpn, ok := ext.(*utls.ALPNExtension); ok {
				alpn.AlpnProtocols = []string{"http/1.1"}
			}
		}
		uConn := utls.UClient(rawConn, &utls.Config{
			ServerName: host,
			MinVersion: tls.VersionTLS12,
		}, utls.HelloCustom)
		if err := uConn.ApplyPreset(&spec); err != nil {
			_ = rawConn.Close()
			return nil, err
		}
		if err := uConn.HandshakeContext(ctx); err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("utls handshake: %w", err)
		}
		return uConn, nil
	}
}

func buildSubscriptionHTTPTransport(proxyRaw string, useChromeUTLS bool, targetHost string, allowLoopback bool) (*http.Transport, error) {
	baseDialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			return dialSafePublicTCP(ctx, baseDialer, network, addr, allowLoopback)
		},
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ForceAttemptHTTP2:     true,
		DisableKeepAlives:     true,
	}
	if p := strings.TrimSpace(proxyRaw); p != "" {
		pu, err := url.Parse(p)
		if err != nil || pu.Host == "" {
			return nil, errors.New("некорректный адрес локального VPN-прокси (прямой обход заблокирован)")
		}
		tr.DialContext = baseDialer.DialContext
		tr.Proxy = http.ProxyURL(pu)
		return tr, nil
	}
	// On direct public HTTPS requests (including when an external TUN adapter like Happ is active),
	// use Chrome uTLS ClientHello so Cloudflare/DDoS-Guard panels never reject Go's default TLS with HTTP 503.
	// If an explicit environment proxy is active (e.g. external VPN in System Proxy mode), honor it cleanly.
	lh := strings.ToLower(strings.TrimSpace(targetHost))
	isLocal := lh == "127.0.0.1" || lh == "localhost" || lh == "::1" || net.ParseIP(lh) != nil
	hasEnvProxy := false
	if targetHost != "" {
		if probeReq, perr := http.NewRequest(http.MethodGet, "https://"+targetHost, nil); perr == nil {
			if ep, _ := http.ProxyFromEnvironment(probeReq); ep != nil {
				hasEnvProxy = true
			}
		}
	}
	if useChromeUTLS && !isLocal && !hasEnvProxy {
		tr.ForceAttemptHTTP2 = false
		tr.DialTLSContext = dialUTLSChromeHTTP11Safe(allowLoopback)
	} else {
		tr.Proxy = http.ProxyFromEnvironment
		if hasEnvProxy {
			tr.DialContext = baseDialer.DialContext
		}
	}
	return tr, nil
}

func fetchSubOnce(ctx context.Context, subURL, ua string, opts FetchOptions, useChromeUTLS bool) (*Subscription, []Profile, error) {
	origURL, perr := url.Parse(strings.TrimSpace(subURL))
	if perr != nil || origURL.Host == "" {
		return nil, nil, fmt.Errorf("некорректный URL подписки")
	}
	origHostLow := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(origURL.Hostname()), "."))
	origIsLoopback := origHostLow == "127.0.0.1" || origHostLow == "localhost" || origHostLow == "::1"
	if strings.EqualFold(origURL.Scheme, "http") && !origIsLoopback {
		return nil, nil, errors.New("незащищенная подписка http:// заблокирована (используйте https://)")
	}
	tr, terr := buildSubscriptionHTTPTransport(opts.ProxyURL, useChromeUTLS && strings.EqualFold(origURL.Scheme, "https"), origURL.Hostname(), origIsLoopback)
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
			// Block HTTPS -> HTTP protocol downgrade and loopback-http -> external-http redirect
			if !strings.EqualFold(req.URL.Scheme, "https") {
				rh := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.URL.Hostname()), "."))
				if !origIsLoopback || (rh != "127.0.0.1" && rh != "localhost" && rh != "::1") {
					return errors.New("redirect to plaintext http blocked")
				}
			}
			// Block SSRF redirects to loopback/private/link-local/metadata addresses when original URL was public
			if !origIsLoopback {
				rh := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(req.URL.Hostname()), "."))
				if rh == "" || rh == "localhost" || strings.HasSuffix(rh, ".localhost") ||
					strings.HasSuffix(rh, ".local") || strings.HasSuffix(rh, ".internal") ||
					strings.HasSuffix(rh, ".lan") || strings.HasSuffix(rh, ".home.arpa") {
					return errors.New("redirect to internal host blocked (SSRF protection)")
				}
				if rip := net.ParseIP(rh); rip != nil && probe.IsPrivateOrRestrictedIP(rip) {
					return errors.New("redirect to private IP blocked (SSRF protection)")
				}
			}
			// Strip device fingerprint headers and Referer (prevents subscription token leak!) on cross-origin redirects
			if !strings.EqualFold(req.URL.Host, origURL.Host) {
				req.Header.Del("x-hwid")
				req.Header.Del("x-device-os")
				req.Header.Del("x-ver-os")
				req.Header.Del("x-device-model")
				req.Header.Del("Referer")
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
		return nil, nil, fmt.Errorf("Ошибка сети: %s", sanitizeNetworkError(err, subURL))
	}
	defer resp.Body.Close()

	const maxSubBodyBytes = 16 * 1024 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxSubBodyBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("Ошибка чтения ответа: %s", sanitizeNetworkError(err, subURL))
	}
	if len(body) > maxSubBodyBytes {
		return nil, nil, errors.New("размер подписки превышает безопасный лимит 16 МБ (обновление отменено во избежание потери локаций)")
	}
	if resp.StatusCode == http.StatusPartialContent || strings.TrimSpace(resp.Header.Get("Content-Range")) != "" {
		return nil, nil, errors.New("сервер подписки вернул неполный ответ (HTTP 206 Partial Content); обновление отменено ради сохранности локаций")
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
	if t := sanitizeMetadataText(decodeSubMetaValue(h.Get("profile-title")), 128); t != "" {
		return t
	}
	if u, err := url.Parse(rawURL); err == nil && u.Hostname() != "" {
		return sanitizeMetadataText(u.Hostname(), 128)
	}
	return "Subscription"
}

var metaURLRe = regexp.MustCompile(`(?i)(?:https?://|tg://)[^\s<>"')\]\}]+`)

func decodeSubMetaValue(raw string) string {
	t := strings.TrimSpace(raw)
	if t == "" {
		return ""
	}
	wasBase64 := false
	if strings.HasPrefix(strings.ToLower(t), "base64:") {
		if dec, ok := tryDecodeBase64Any(strings.TrimSpace(t[7:])); ok && strings.TrimSpace(dec) != "" {
			t = strings.TrimSpace(dec)
			wasBase64 = true
		}
	}
	// Never double-unescape base64 payloads (preserves valid percent-encoded URLs like %D0%... inside JSON updates!)
	if !wasBase64 && strings.Contains(t, "%") && !strings.HasPrefix(strings.ToLower(t), "http://") && !strings.HasPrefix(strings.ToLower(t), "https://") && !strings.HasPrefix(strings.ToLower(t), "tg://") {
		if unesc, err := url.PathUnescape(t); err == nil && strings.TrimSpace(unesc) != "" {
			t = strings.TrimSpace(unesc)
		}
	}
	return strings.TrimSpace(t)
}

func sanitizeUpdateTone(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "success", "green", "ok":
		return "success"
	case "warn", "warning", "amber", "important":
		return "warn"
	default:
		return "info"
	}
}

func parseOwnerUpdatesMetadata(pickMeta func(keys ...string) string, sub *Subscription) {
	if sub == nil {
		return
	}
	var parsed []SubscriptionUpdateCard

	// Format A: JSON array or single JSON object in `valtis-updates` / `x-valtis-updates` / `sub-updates` / `changelog` / `valtis-announce`
	// Parse JSON BEFORE converting literal `\n` so valid JSON string escapes are never corrupted!
	rawUpdates := strings.TrimSpace(pickMeta("valtis-updates", "x-valtis-updates", "sub-updates", "profile-updates", "x-valtis-changelog", "changelog", "valtis-announce", "x-valtis-announce"))
	if rawUpdates != "" {
		if strings.HasPrefix(rawUpdates, "[") {
			var arr []SubscriptionUpdateCard
			if json.Unmarshal([]byte(rawUpdates), &arr) == nil {
				parsed = append(parsed, arr...)
			}
		} else if strings.HasPrefix(rawUpdates, "{") {
			var one SubscriptionUpdateCard
			if json.Unmarshal([]byte(rawUpdates), &one) == nil {
				parsed = append(parsed, one)
			}
		} else {
			// Plain text fallback: "Title | Body" or multiline text
			plain := strings.ReplaceAll(rawUpdates, `\n`, "\n")
			title := "Объявление"
			body := plain
			if parts := strings.SplitN(plain, "|", 2); len(parts) == 2 && strings.TrimSpace(parts[0]) != "" && strings.TrimSpace(parts[1]) != "" {
				title = strings.TrimSpace(parts[0])
				body = strings.TrimSpace(parts[1])
			}
			parsed = append(parsed, SubscriptionUpdateCard{
				Title: title,
				Body:  body,
				Badge: "NEW",
				Tone:  "info",
			})
		}
	}

	// Format B: Simple individual headers (`valtis-update-title` + `valtis-update-body` + optional badge/tone/priority/mandatory/color/icon/date/url)
	uTitle := strings.TrimSpace(pickMeta("valtis-update-title", "x-valtis-update-title", "update-title", "announce-title"))
	uBody := strings.TrimSpace(pickMeta("valtis-update-body", "x-valtis-update-body", "update-body", "announce-body"))
	defaultPriority := strings.ToLower(strings.TrimSpace(pickMeta("valtis-update-priority", "x-valtis-update-priority", "update-priority", "announce-priority")))
	defaultMandatory := false
	if rawMand := pickMeta("valtis-update-mandatory", "x-valtis-update-mandatory", "update-mandatory", "announce-mandatory"); rawMand != "" {
		if v, ok := parseMetaBool(rawMand); ok && v {
			defaultMandatory = true
		}
	}
	defaultColor := strings.ToUpper(strings.TrimSpace(pickMeta("valtis-update-color", "x-valtis-update-color", "announce-color")))
	defaultIcon := strings.ToLower(strings.TrimSpace(pickMeta("valtis-update-icon", "x-valtis-update-icon", "announce-icon")))
	defaultBtnLabel := strings.TrimSpace(pickMeta("valtis-update-button", "x-valtis-update-button", "announce-button"))

	if uTitle != "" || uBody != "" {
		uBody = strings.ReplaceAll(uBody, `\n`, "\n")
		parsed = append(parsed, SubscriptionUpdateCard{
			Title:       firstNonEmpty(uTitle, "Объявление"),
			Body:        uBody,
			Badge:       strings.TrimSpace(pickMeta("valtis-update-badge", "x-valtis-update-badge")),
			Tone:        strings.TrimSpace(pickMeta("valtis-update-tone", "x-valtis-update-tone")),
			Priority:    defaultPriority,
			Mandatory:   defaultMandatory,
			AccentColor: defaultColor,
			Icon:        defaultIcon,
			ButtonLabel: defaultBtnLabel,
			Date:        strings.TrimSpace(pickMeta("valtis-update-date", "x-valtis-update-date")),
			URL:         strings.TrimSpace(pickMeta("valtis-update-url", "x-valtis-update-url", "announce-url")),
		})
	}

	if len(parsed) == 0 {
		return
	}

	normalizeUpdatePriority := func(raw string, mandatory bool) (string, bool) {
		if mandatory {
			return "mandatory", true
		}
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "mandatory", "force", "required", "critical", "принудительно":
			return "mandatory", true
		case "prominent", "high", "important", "notice", "заметно":
			return "prominent", false
		default:
			return "optional", false
		}
	}
	normalizeUpdateIcon := func(raw string) string {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "exclamation", "bell", "megaphone", "sparkles", "shield", "flame":
			return strings.ToLower(strings.TrimSpace(raw))
		default:
			return ""
		}
	}

	const maxUpdateCards = 5
	clean := make([]SubscriptionUpdateCard, 0, min(len(parsed), maxUpdateCards))
	var hashBuf strings.Builder
	for i, c := range parsed {
		if len(clean) >= maxUpdateCards {
			break
		}
		title := sanitizeMetadataText(c.Title, 120)
		body := sanitizeMetadataText(strings.ReplaceAll(c.Body, `\n`, "\n"), 4096)
		if title == "" && body == "" {
			continue
		}
		if title == "" {
			title = fmt.Sprintf("Объявление #%d", i+1)
		}
		badge := sanitizeMetadataText(c.Badge, 24)
		dateStr := sanitizeMetadataText(c.Date, 32)
		tone := sanitizeUpdateTone(c.Tone)
		rawPrio := firstNonEmpty(c.Priority, defaultPriority)
		prio, isMand := normalizeUpdatePriority(rawPrio, c.Mandatory || defaultMandatory)
		color := strings.ToUpper(strings.TrimSpace(firstNonEmpty(c.AccentColor, defaultColor)))
		if !hexColorRe.MatchString(color) {
			color = ""
		}
		icon := normalizeUpdateIcon(firstNonEmpty(c.Icon, defaultIcon))
		btnLabel := sanitizeMetadataText(firstNonEmpty(c.ButtonLabel, defaultBtnLabel), 32)
		safeURL := sanitizeMetaURL(c.URL)
		cid := sanitizeMetadataText(c.ID, 48)
		if cid == "" {
			cid = shortID(fmt.Sprintf("upd|%d|%s|%s|%s", i, title, body, dateStr))
		}
		card := SubscriptionUpdateCard{
			ID:          cid,
			Title:       title,
			Body:        body,
			Badge:       badge,
			Tone:        tone,
			Priority:    prio,
			Mandatory:   isMand,
			AccentColor: color,
			Icon:        icon,
			ButtonLabel: btnLabel,
			Date:        dateStr,
			URL:         safeURL,
		}
		clean = append(clean, card)
		// Hash ALL rendered & priority fields so owner edits/escalations re-trigger the unread bell!
		hashBuf.WriteString(card.ID)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.Title)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.Body)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.Badge)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.Tone)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.Priority)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.AccentColor)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.Icon)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.ButtonLabel)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.Date)
		hashBuf.WriteByte('|')
		hashBuf.WriteString(card.URL)
		hashBuf.WriteByte('\n')
	}
	if len(clean) > 0 {
		sub.Updates = clean
		sub.UpdatesHash = shortID("subupd|" + hashBuf.String())
	}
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
	// (supports unlimited multiline `#description:` / `#announce:` continuation lines using O(n) builders).
	bodyMeta := map[string]string{}
	descBuilders := map[string]*strings.Builder{}
	isKnownDirectiveKey := func(k string) bool {
		if strings.HasPrefix(k, "valtis-") || strings.HasPrefix(k, "x-") ||
			strings.HasPrefix(k, "lock-") || strings.HasPrefix(k, "tspu-") ||
			strings.HasPrefix(k, "profile-") || strings.HasPrefix(k, "subscription-") ||
			strings.HasPrefix(k, "sub-") || strings.HasPrefix(k, "routing-") ||
			strings.HasPrefix(k, "ping-") || strings.HasPrefix(k, "dns-") ||
			strings.HasPrefix(k, "tunnel-") || strings.HasPrefix(k, "hide-") ||
			strings.HasPrefix(k, "update-") || strings.HasPrefix(k, "announce-") ||
			strings.HasPrefix(k, "quota-") || strings.HasPrefix(k, "traffic-") ||
			strings.HasPrefix(k, "expiry-") || strings.HasPrefix(k, "allow-") ||
			strings.HasPrefix(k, "allowed-") || strings.HasPrefix(k, "key-") ||
			strings.HasPrefix(k, "owner-") || strings.HasPrefix(k, "provider-") ||
			strings.HasPrefix(k, "force-") || strings.HasPrefix(k, "auto-") {
			return true
		}
		switch k {
		case "description", "announce", "notice", "title", "support-url", "web-page-url",
			"changelog", "routing", "dns", "tunnel", "tags", "order", "pinned", "icon":
			return true
		}
		return false
	}
	appendDesc := func(key, text string) {
		b := descBuilders[key]
		if b == nil {
			b = &strings.Builder{}
			descBuilders[key] = b
		}
		if b.Len() >= 65536 {
			return
		}
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		rem := 65536 - b.Len()
		if len(text) > rem {
			text = text[:rem]
		}
		b.WriteString(text)
	}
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
			// Inside a multiline #announce/#description block, keep prose lines with colons
			// (e.g. `#Важно: ...`, `#12:00: ...`, `#LTE: 75 МБ / 15 ГБ`) as continuation text unless key is a known directive!
			isURLScheme := k == "http" || k == "https" || k == "tg" || k == "mailto"
			isQuotaContinuation := lastDescKey != "" && quotaLineRe.MatchString(bodyLine)
			treatAsDirective := k != "" && !isURLScheme && !isQuotaContinuation && !strings.ContainsAny(k, " \t/\\") && v != "" &&
				(lastDescKey == "" || isKnownDirectiveKey(k))
			if treatAsDirective {
				if k == "description" || k == "announce" || k == "profile-description" || k == "subscription-description" || k == "x-description" || k == "notice" {
					appendDesc(k, v)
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
		// Continuation comment line for multiline description (`# ...`), skipping separator lines (`#--- ... ---`)
		if lastDescKey != "" && bodyLine != "" && !strings.HasPrefix(bodyLine, "---") && !strings.HasPrefix(bodyLine, "===") {
			appendDesc(lastDescKey, bodyLine)
		}
	}
	for k, b := range descBuilders {
		bodyMeta[k] = b.String()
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

	// Fallback body `#profile-title:` and `#subscription-userinfo:` when HTTP headers didn't supply them.
	if strings.TrimSpace(h.Get("profile-title")) == "" {
		if bt := pickMeta("profile-title", "x-profile-title", "title"); bt != "" {
			sub.Name = sanitizeMetadataText(bt, 128)
		}
	}
	if strings.TrimSpace(h.Get("subscription-userinfo")) == "" {
		if bu := pickMeta("subscription-userinfo", "x-subscription-userinfo"); bu != "" {
			parseSubUserInfo(bu, sub)
		}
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

	// 1c. Per-Subscription Owner TSPU 16 KB Policy & Admin Lock (`lock-tspu-settings`, `tspu-16kb`, `tspu-fragment`, etc.)
	parseOwnerTSPUMetadata(pickMeta, sub)

	// 1c-2. Per-Subscription Owner Update / Changelog Cards (`valtis-updates`, `x-valtis-updates`, `valtis-update-title`/`body`)
	parseOwnerUpdatesMetadata(pickMeta, sub)

	// 1d. Per-Subscription Owner Pin, Sequence Order, Hashtags, Routing Profile, and Update Interval
	if pinRaw := strings.ToLower(strings.TrimSpace(pickMeta("sub-pinned", "x-valtis-pinned", "profile-pinned", "pinned"))); pinRaw != "" {
		if v, ok := parseMetaBool(pinRaw); ok {
			sub.OwnerPinned = &v
			sub.Pinned = v
		}
	}
	if ordRaw := strings.TrimSpace(pickMeta("sub-order", "x-valtis-order", "profile-order", "sub-priority")); ordRaw != "" {
		if n, err := strconv.Atoi(ordRaw); err == nil && n >= 0 && n <= 10000 {
			sub.OwnerOrder = &n
			sub.OrderIndex = n
		}
	}
	if tagsRaw := pickMeta("sub-tags", "x-valtis-tags", "profile-tags", "hashtags", "tags"); tagsRaw != "" {
		parsedTags := SanitizeSubTags(splitMetaTags(tagsRaw))
		if len(parsedTags) > 0 {
			sub.OwnerTags = parsedTags
			sub.Tags = append([]string(nil), parsedTags...)
		}
	}
	if rProf := strings.ToLower(strings.TrimSpace(pickMeta("profile-routing", "routing-profile", "x-valtis-routing", "valtis-routing", "routing"))); rProf != "" {
		switch rProf {
		case "global", "direct", "ru_direct", "smart", "custom":
			sub.RoutingProfile = rProf
		}
	}
	if updRaw := strings.TrimSpace(pickMeta("profile-update-interval", "x-valtis-update-interval")); updRaw != "" {
		if hrs, err := strconv.Atoi(updRaw); err == nil && hrs >= 1 && hrs <= 168 {
			sub.UpdateIntervalHours = hrs
		}
	}

	// 1e. Per-Subscription Owner Policies & Locks (Ping, Routing, DNS, Tunnel, AutoRefresh)
	parseOwnerPolicyMetadata(pickMeta, sub)

	// 1f. Optional Owner Subscription Icon & Expiry Display Defaults (strictly validated; zero remote HTTP tracking pixels)
	if iconRaw := pickMeta("sub-icon", "profile-icon", "x-valtis-icon"); iconRaw != "" {
		if validIcon, err := ValidateCustomIcon(iconRaw); err == nil && validIcon != "" {
			sub.OwnerIcon = validIcon
			sub.CustomIcon = validIcon
		}
	}
	if expFmt := pickMeta("sub-expire-format", "x-valtis-expire-format"); expFmt != "" {
		if norm := NormalizeExpiryFormat(expFmt, true); norm != "" {
			sub.ExpiryFormat = norm
		}
	}
	if expLbl := pickMeta("sub-expire-label", "x-valtis-expire-label"); expLbl != "" {
		sub.ExpiryLabel = SanitizeExpiryLabel(expLbl)
	}
	// Optional Happ / custom remote routing rule-set link from subscription headers
	if rLink := strings.TrimSpace(pickMeta("routing", "profile-routing-url", "x-valtis-routing-url", "routing-ruleset")); rLink != "" {
		low := strings.ToLower(rLink)
		if strings.HasPrefix(low, "happ://routing/") || strings.HasPrefix(low, "valtis://routing/") || strings.HasPrefix(low, "https://") {
			sub.RoutingLink = rLink
		}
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

	// 4. Author-customizable Subscription Traffic Quota Bars (up to MaxSubscriptionQuotaBars = 3)
	// Supports:
	//   - Main bar from `subscription-userinfo` with optional custom title (`traffic-bar-title`, `x-traffic-title`)
	//   - Extra author bars via HTTP headers or `#` directives: `traffic-bar-1..3`, `x-valtis-bar-1..3`, `x-lte-userinfo`, `lte-userinfo`
	//   - Automatic promotion of quota lines in description (e.g. `LTE: 75 МБ / 15,0 ГБ`) up to 3 total visual bars;
	//     any 4th+ quota line stays cleanly inside Description text.
	sub.QuotaBars = parseSubQuotaBars(h, bodyMeta, sub)
}

var (
	quotaLineRe = regexp.MustCompile(`(?i)^\s*(?:[^\p{L}\p{N}]*\s*)?([\p{L}\p{N}][\p{L}\p{N}\s._+-]{0,28}?)\s*:\s*([0-9]+(?:[.,][0-9]+)?)\s*(TB|GB|MB|KB|B|ТБ|ГБ|МБ|КБ|Б)\s*/\s*(?:(∞|inf|unlimited|безлимит)|([0-9]+(?:[.,][0-9]+)?)\s*(TB|GB|MB|KB|B|ТБ|ГБ|МБ|КБ|Б))\s*$`)
	byteTokenRe = regexp.MustCompile(`(?i)^\s*([0-9]+(?:[.,][0-9]+)?)\s*(TB|GB|MB|KB|B|ТБ|ГБ|МБ|КБ|Б)?\s*$`)
)

func parseHumanBytes(raw string) (int64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	m := byteTokenRe.FindStringSubmatch(s)
	if len(m) < 2 {
		return 0, false
	}
	numStr := strings.ReplaceAll(m[1], ",", ".")
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return 0, false
	}
	unit := strings.ToUpper(strings.TrimSpace(m[2]))
	var mul float64 = 1
	switch unit {
	case "KB", "КБ":
		mul = 1024
	case "MB", "МБ":
		mul = 1024 * 1024
	case "GB", "ГБ":
		mul = 1024 * 1024 * 1024
	case "TB", "ТБ":
		mul = 1024 * 1024 * 1024 * 1024
	}
	return int64(math.Round(val * mul)), true
}

func isUnlimitedToken(s string) bool {
	l := strings.ToLower(strings.TrimSpace(s))
	return l == "" || l == "0" || l == "∞" || l == "inf" || l == "unlimited" || l == "безлимит"
}

func inferQuotaKind(label string, idx int) string {
	l := strings.ToLower(strings.TrimSpace(label))
	if strings.Contains(l, "lte") || strings.Contains(l, "моб") || strings.Contains(l, "4g") || strings.Contains(l, "5g") || strings.Contains(l, "белые") {
		return "lte"
	}
	if idx == 0 {
		return "main"
	}
	return "custom"
}

func parseQuotaBarDirective(id, raw, defaultLabel string, idx int) (SubscriptionQuotaBar, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return SubscriptionQuotaBar{}, false
	}
	// Format A: pipe-separated `Label|Used|Total` (e.g. `LTE|75MB|15GB` or `Основной|455GB|∞`)
	if strings.Contains(s, "|") {
		parts := strings.Split(s, "|")
		if len(parts) >= 3 {
			label := sanitizeMetadataText(parts[0], 48)
			if label == "" {
				label = defaultLabel
			}
			usedStr := strings.TrimSpace(parts[1])
			totalStr := strings.TrimSpace(parts[2])
			used, okU := parseHumanBytes(usedStr)
			if !okU {
				return SubscriptionQuotaBar{}, false
			}
			unlim := isUnlimitedToken(totalStr)
			var total int64
			if !unlim {
				if tb, okT := parseHumanBytes(totalStr); okT && tb > 0 {
					total = tb
				} else {
					unlim = true
				}
			}
			tText := totalStr
			if unlim {
				tText = "∞"
			}
			return SubscriptionQuotaBar{
				ID:         id,
				Label:      label,
				UsedBytes:  used,
				TotalBytes: total,
				Unlimited:  unlim,
				Kind:       inferQuotaKind(label, idx),
				UsedText:   usedStr,
				TotalText:  tText,
			}, true
		}
	}
	// Format B: key=value; semicolon syntax (`name=LTE; upload=0; download=78643200; total=16106127360`)
	if strings.Contains(s, "=") {
		var up, down, total int64
		name := defaultLabel
		found := false
		for _, part := range strings.Split(s, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) != 2 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(kv[0]))
			v := strings.TrimSpace(kv[1])
			switch k {
			case "name", "title", "label":
				if clean := sanitizeMetadataText(v, 48); clean != "" {
					name = clean
				}
			case "upload":
				if n, ok := parseHumanBytes(v); ok {
					up = n
					found = true
				}
			case "download", "used":
				if n, ok := parseHumanBytes(v); ok {
					down = n
					found = true
				}
			case "total", "limit":
				if isUnlimitedToken(v) {
					total = 0
					found = true
				} else if n, ok := parseHumanBytes(v); ok {
					total = n
					found = true
				}
			}
		}
		if found {
			return SubscriptionQuotaBar{
				ID:         id,
				Label:      name,
				UsedBytes:  up + down,
				TotalBytes: total,
				Unlimited:  total <= 0,
				Kind:       inferQuotaKind(name, idx),
			}, true
		}
	}
	return SubscriptionQuotaBar{}, false
}

func parseSubQuotaBars(h http.Header, bodyMeta map[string]string, sub *Subscription) []SubscriptionQuotaBar {
	pick := func(keys ...string) string {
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

	bars := make([]SubscriptionQuotaBar, 0, MaxSubscriptionQuotaBars)
	seenLabels := map[string]bool{}
	addBar := func(bar SubscriptionQuotaBar) {
		if len(bars) >= MaxSubscriptionQuotaBars {
			return
		}
		lk := strings.ToLower(strings.TrimSpace(bar.Label))
		if lk != "" && seenLabels[lk] {
			return
		}
		if lk != "" {
			seenLabels[lk] = true
		}
		bars = append(bars, bar)
	}

	// Bar 1: explicit `traffic-bar-1` OR built from standard `subscription-userinfo`
	if raw1 := pick("traffic-bar-1", "x-valtis-bar-1", "x-traffic-bar-1"); raw1 != "" {
		if b, ok := parseQuotaBarDirective("bar-1", raw1, "Основной", 0); ok {
			addBar(b)
		}
	}
	if len(bars) == 0 && (sub.Upload > 0 || sub.Download > 0 || sub.Total > 0 || pick("subscription-userinfo", "x-subscription-userinfo") != "") {
		title := sanitizeMetadataText(pick("traffic-bar-title", "x-traffic-title", "x-valtis-bar-1-title"), 48)
		used := sub.Upload + sub.Download
		addBar(SubscriptionQuotaBar{
			ID:         "main",
			Label:      title,
			UsedBytes:  used,
			TotalBytes: sub.Total,
			Unlimited:  sub.Total <= 0,
			Kind:       "main",
		})
	}

	// Bar 2: explicit LTE / custom bar header
	if raw2 := pick("traffic-bar-2", "x-valtis-bar-2", "x-traffic-bar-2", "x-lte-userinfo", "lte-userinfo", "x-valtis-lte"); raw2 != "" {
		if b, ok := parseQuotaBarDirective("bar-2", raw2, "LTE", 1); ok {
			addBar(b)
		}
	}

	// Bar 3: explicit 3rd custom bar header
	if raw3 := pick("traffic-bar-3", "x-valtis-bar-3", "x-traffic-bar-3"); raw3 != "" {
		if b, ok := parseQuotaBarDirective("bar-3", raw3, "Лимит", 2); ok {
			addBar(b)
		}
	}

	// Smart auto-extraction from description lines (e.g., `LTE: 75 МБ / 15,0 ГБ`) up to 3 total visual bars.
	// Promoted lines are cleanly stripped from sub.Description to avoid visual duplication,
	// while any 4th+ quota line naturally remains inside sub.Description untouched.
	if len(bars) < MaxSubscriptionQuotaBars && sub.Description != "" {
		origLines := strings.Split(sub.Description, "\n")
		keptLines := make([]string, 0, len(origLines))
		promoted := false
		for i, rawLine := range origLines {
			if len(bars) >= MaxSubscriptionQuotaBars {
				keptLines = append(keptLines, rawLine)
				continue
			}
			m := quotaLineRe.FindStringSubmatch(strings.TrimSpace(rawLine))
			if len(m) < 7 {
				keptLines = append(keptLines, rawLine)
				continue
			}
			label := sanitizeMetadataText(m[1], 32)
			usedText := strings.TrimSpace(m[2] + " " + m[3])
			usedBytes, okU := parseHumanBytes(usedText)
			if !okU || label == "" {
				keptLines = append(keptLines, rawLine)
				continue
			}
			unlim := strings.TrimSpace(m[4]) != ""
			var totalBytes int64
			totalText := "∞"
			if !unlim {
				totalText = strings.TrimSpace(m[5] + " " + m[6])
				if tb, okT := parseHumanBytes(totalText); okT && tb > 0 {
					totalBytes = tb
				} else {
					unlim = true
					totalText = "∞"
				}
			}
			beforeCount := len(bars)
			addBar(SubscriptionQuotaBar{
				ID:         fmt.Sprintf("desc-bar-%d", i+1),
				Label:      label,
				UsedBytes:  usedBytes,
				TotalBytes: totalBytes,
				Unlimited:  unlim,
				Kind:       inferQuotaKind(label, len(bars)),
				UsedText:   usedText,
				TotalText:  totalText,
			})
			if len(bars) > beforeCount {
				promoted = true
			} else {
				keptLines = append(keptLines, rawLine)
			}
		}
		if promoted {
			sub.Description = strings.TrimSpace(strings.Join(keptLines, "\n"))
		}
	}

	return bars
}

func parseSubUserInfo(header string, sub *Subscription) {
	var usedFallback int64
	hasUpOrDown := false
	for _, part := range strings.Split(header, ";") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		rawVal := strings.TrimSpace(kv[1])
		v, err := strconv.ParseInt(rawVal, 10, 64)
		if err != nil {
			if f, ferr := strconv.ParseFloat(rawVal, 64); ferr == nil && !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 {
				v = int64(math.Round(f))
			} else if hb, ok := parseHumanBytes(rawVal); ok {
				v = hb
			} else {
				continue
			}
		}
		if v < 0 {
			v = 0
		}
		switch strings.ToLower(strings.TrimSpace(kv[0])) {
		case "upload":
			sub.Upload = v
			hasUpOrDown = true
		case "download":
			sub.Download = v
			hasUpOrDown = true
		case "used":
			usedFallback = v
		case "total":
			sub.Total = v
		case "expire":
			sub.Expire = v
		}
	}
	if !hasUpOrDown && usedFallback > 0 {
		sub.Download = usedFallback
	}
}

// Additional protocol parsers: VMess, Trojan, TUIC, WireGuard, SOCKS5, HTTP proxy.

func parseVMessURI(raw string) (Profile, error) {
	b64 := strings.TrimSpace(raw)
	if len(b64) >= 8 && strings.EqualFold(b64[:8], "vmess://") {
		b64 = strings.TrimSpace(b64[8:])
	}
	// Support both standard base64-JSON vmess:// and URI-style vmess://uuid@host:port?...#Name
	if strings.Contains(b64, "@") {
		if u, rawFrag, _, err := parseTolerantProxyURI(raw); err == nil && u.Hostname() != "" && u.User != nil && u.User.Username() != "" {
			host := strings.TrimSpace(u.Hostname())
			uid := strings.TrimSpace(u.User.Username())
			port := parsePortOr(u.Port(), 443)
			q := u.Query()
			name := decodeFrag(rawFrag, "VMess "+host)
			ob := map[string]any{
				"type":        "vmess",
				"server":      host,
				"server_port": port,
				"uuid":        uid,
				"security":    firstNonEmpty(q.Get("encryption"), "auto"),
				"alter_id":    0,
			}
			if strings.EqualFold(q.Get("security"), "tls") || strings.EqualFold(q.Get("tls"), "1") {
				ob["tls"] = map[string]any{"enabled": true, "server_name": firstNonEmpty(q.Get("sni"), firstNonEmpty(q.Get("host"), host))}
			}
			switch strings.ToLower(strings.TrimSpace(q.Get("type"))) {
			case "ws":
				tr := map[string]any{"type": "ws", "path": firstNonEmpty(q.Get("path"), "/")}
				if h := strings.TrimSpace(q.Get("host")); h != "" {
					tr["headers"] = map[string]any{"Host": h}
				}
				ob["transport"] = tr
			case "grpc":
				tr := map[string]any{"type": "grpc"}
				if sn := firstNonEmpty(strings.TrimSpace(q.Get("serviceName")), strings.TrimSpace(q.Get("path"))); sn != "" {
					tr["service_name"] = sn
				}
				ob["transport"] = tr
			case "httpupgrade":
				tr := map[string]any{"type": "httpupgrade", "path": firstNonEmpty(strings.TrimSpace(q.Get("path")), "/")}
				if h := strings.TrimSpace(q.Get("host")); h != "" {
					tr["host"] = h
				}
				ob["transport"] = tr
			case "xhttp", "splithttp":
				tr := map[string]any{"type": "xhttp", "path": firstNonEmpty(strings.TrimSpace(q.Get("path")), "/"), "mode": firstNonEmpty(strings.TrimSpace(q.Get("mode")), "auto")}
				if h := strings.TrimSpace(q.Get("host")); h != "" {
					tr["host"] = h
				}
				ob["transport"] = tr
			}
			return Profile{
				ID: shortID(raw), Name: name, Protocol: "vmess",
				Address: host, Port: port, Country: DetectCountry(name),
				RawURI: raw, Outbound: ob,
			}, nil
		}
	}
	if hashIdx := strings.Index(b64, "#"); hashIdx >= 0 {
		b64 = b64[:hashIdx]
	}
	dec, ok := tryDecodeBase64Any(b64)
	if !ok {
		return Profile{}, errors.New("vmess: invalid base64 payload")
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(dec), &m); err != nil {
		return Profile{}, fmt.Errorf("vmess: invalid json: %w", err)
	}
	host := strings.TrimSpace(asJSONString(m["add"]))
	uuid := strings.TrimSpace(asJSONString(m["id"]))
	if host == "" || uuid == "" {
		return Profile{}, errors.New("vmess: missing add or id")
	}
	portStr := ""
	switch pv := m["port"].(type) {
	case float64:
		portStr = strconv.Itoa(int(pv))
	case string:
		portStr = pv
	default:
		portStr = asJSONString(pv)
	}
	port := parsePortOr(portStr, 443)
	name := firstNonEmpty(strings.TrimSpace(asJSONString(m["ps"])), "VMess "+host)
	ob := map[string]any{
		"type":        "vmess",
		"server":      host,
		"server_port": port,
		"uuid":        uuid,
		"security":    firstNonEmpty(strings.TrimSpace(asJSONString(m["scy"])), "auto"),
		"alter_id":    0,
	}
	if aidStr := strings.TrimSpace(asJSONString(m["aid"])); aidStr != "" {
		if aid, err := strconv.Atoi(aidStr); err == nil && aid >= 0 && aid <= 64 {
			ob["alter_id"] = aid
		}
	}
	wsHost := strings.TrimSpace(asJSONString(m["host"]))
	sni := firstNonEmpty(firstNonEmpty(strings.TrimSpace(asJSONString(m["sni"])), wsHost), host)
	if strings.EqualFold(strings.TrimSpace(asJSONString(m["tls"])), "tls") {
		ob["tls"] = map[string]any{
			"enabled":     true,
			"server_name": sni,
		}
	}
	switch strings.ToLower(strings.TrimSpace(asJSONString(m["net"]))) {
	case "ws":
		tr := map[string]any{
			"type": "ws",
			"path": firstNonEmpty(strings.TrimSpace(asJSONString(m["path"])), "/"),
		}
		if wsHost != "" {
			tr["headers"] = map[string]any{"Host": wsHost}
		}
		ob["transport"] = tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if sn := firstNonEmpty(strings.TrimSpace(asJSONString(m["path"])), strings.TrimSpace(asJSONString(m["serviceName"]))); sn != "" {
			tr["service_name"] = sn
		}
		ob["transport"] = tr
	case "httpupgrade":
		tr := map[string]any{
			"type": "httpupgrade",
			"path": firstNonEmpty(strings.TrimSpace(asJSONString(m["path"])), "/"),
		}
		if wsHost != "" {
			tr["host"] = wsHost
		}
		ob["transport"] = tr
	case "xhttp", "splithttp":
		tr := map[string]any{
			"type": "xhttp",
			"path": firstNonEmpty(strings.TrimSpace(asJSONString(m["path"])), "/"),
			"mode": firstNonEmpty(strings.TrimSpace(asJSONString(m["mode"])), "auto"),
		}
		if wsHost != "" {
			tr["host"] = wsHost
		}
		ob["transport"] = tr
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
	u, rawFrag, _, err := parseTolerantProxyURI(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("trojan: invalid uri: %w", err)
	}
	pass := ""
	if u.User != nil {
		pass = u.User.Username()
		if pw, hasPw := u.User.Password(); hasPw {
			pass = pass + ":" + pw
		}
		pass = strings.TrimSpace(pass)
	}
	host := strings.TrimSpace(u.Hostname())
	if pass == "" || host == "" {
		return Profile{}, errors.New("trojan: missing password or host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	name := decodeFrag(rawFrag, "Trojan "+host)
	ob := map[string]any{
		"type":        "trojan",
		"server":      host,
		"server_port": port,
		"password":    pass,
		"tls": map[string]any{
			"enabled":     true,
			"server_name": firstNonEmpty(q.Get("sni"), host),
			// Hardened: ignore untrusted allowInsecure=1 / insecure=1 from imported URIs to prevent MITM downgrade.
			"insecure": false,
		},
	}
	switch strings.ToLower(strings.TrimSpace(q.Get("type"))) {
	case "ws":
		tr := map[string]any{"type": "ws", "path": firstNonEmpty(q.Get("path"), "/")}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			tr["headers"] = map[string]any{"Host": h}
		}
		ob["transport"] = tr
	case "grpc":
		tr := map[string]any{"type": "grpc"}
		if sn := strings.TrimSpace(q.Get("serviceName")); sn != "" {
			tr["service_name"] = sn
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
		tr := map[string]any{
			"type": "xhttp",
			"path": firstNonEmpty(strings.TrimSpace(q.Get("path")), "/"),
			"mode": firstNonEmpty(strings.TrimSpace(q.Get("mode")), "auto"),
		}
		if h := strings.TrimSpace(q.Get("host")); h != "" {
			tr["host"] = h
		}
		ob["transport"] = tr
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
	u, rawFrag, _, err := parseTolerantProxyURI(raw)
	if err != nil {
		return Profile{}, fmt.Errorf("tuic: invalid uri: %w", err)
	}
	if u.User == nil {
		return Profile{}, errors.New("tuic: missing uuid or host")
	}
	uuid := strings.TrimSpace(u.User.Username())
	pass, _ := u.User.Password()
	host := strings.TrimSpace(u.Hostname())
	if uuid == "" || host == "" {
		return Profile{}, errors.New("tuic: missing uuid or host")
	}
	port := parsePortOr(u.Port(), 443)
	q := u.Query()
	name := decodeFrag(rawFrag, "TUIC "+host)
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
	u, rawFrag, _, err := parseTolerantProxyURI(raw)
	if err != nil || u.Hostname() == "" {
		return Profile{}, errors.New("socks: invalid uri")
	}
	port := parsePortOr(u.Port(), 1080)
	name := decodeFrag(rawFrag, "SOCKS "+u.Hostname())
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

func parseHTTPProxyURI(raw string) (Profile, error) {
	u, rawFrag, _, err := parseTolerantProxyURI(raw)
	if err != nil || u.Hostname() == "" {
		return Profile{}, errors.New("http-proxy: invalid uri")
	}
	// Only treat http(s):// as a proxy node when it specifies explicit credentials or a non-standard port or fragment
	isHTTPS := strings.EqualFold(u.Scheme, "https")
	defaultPort := 8080
	if isHTTPS {
		defaultPort = 443
	}
	port := parsePortOr(u.Port(), defaultPort)
	if u.User == nil && u.Port() == "" {
		return Profile{}, errors.New("http-proxy: plain webpage url is not a proxy node")
	}
	name := decodeFrag(rawFrag, "HTTP "+u.Hostname())
	ob := map[string]any{
		"type":        "http",
		"server":      u.Hostname(),
		"server_port": port,
	}
	if u.User != nil {
		ob["username"] = u.User.Username()
		if p, ok := u.User.Password(); ok {
			ob["password"] = p
		}
	}
	if isHTTPS {
		ob["tls"] = map[string]any{
			"enabled":     true,
			"server_name": u.Hostname(),
		}
	}
	return Profile{
		ID:       shortID(raw),
		Name:     name,
		Protocol: "http",
		Address:  u.Hostname(),
		Port:     port,
		Country:  DetectCountry(name),
		RawURI:   raw,
		Outbound: ob,
	}, nil
}
