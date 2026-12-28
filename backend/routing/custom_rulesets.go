package routing

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	"github.com/sagernet/sing-box/common/srs"
	"github.com/sagernet/sing-box/option"
)

const (
	MaxCustomRuleSetBytes = 20 * 1024 * 1024 // 20 MB safety cap
	MaxCustomRuleSets     = 40
)

var allowLoopbackCustomRuleSetFetch atomic.Bool

// SetAllowLoopbackCustomRuleSetForTest permits http://127.0.0.1 test servers ONLY in unit tests.
func SetAllowLoopbackCustomRuleSetForTest(allow bool) {
	allowLoopbackCustomRuleSetFetch.Store(allow)
}

// CustomRuleSet represents a user- or provider-imported routing pack from GitHub, custom HTTPS URL,
// binary sing-box .srs, sing-box source JSON, Happ routing deep-link (`happ://routing/onadd/...`),
// or plain domain/IP list (.txt / .list / Clash / AdGuard).
type CustomRuleSet struct {
	ID         string `json:"id"`
	SubID      string `json:"subId,omitempty"`      // Empty = global user pack; non-empty = scoped strictly to one subscription
	Name       string `json:"name"`
	URL        string `json:"url"`                  // Original or normalized HTTPS URL (or "inline" / "happ://routing/...")
	Format     string `json:"format"`               // "srs" | "source_json" | "happ" | "domains"
	Action     Action `json:"action"`               // "proxy" | "direct" | "reject" (ignored for multi-action happ packs)
	Enabled    bool   `json:"enabled"`
	RuleCount  int    `json:"ruleCount"`
	SizeBytes  int64  `json:"sizeBytes"`
	UpdatedAt  int64  `json:"updatedAt"`
	LocalPath  string `json:"localPath,omitempty"`  // Single-action cached .srs or .json path
	DirectPath string `json:"directPath,omitempty"` // Multi-action Happ/Xray split direct .json path
	ProxyPath  string `json:"proxyPath,omitempty"`  // Multi-action Happ/Xray split proxy .json path
	RejectPath string `json:"rejectPath,omitempty"` // Multi-action Happ/Xray split reject .json path
	Source     string `json:"source,omitempty"`     // "user" | "github" | "happ_link" | "subscription"
	LastError  string `json:"lastError,omitempty"`
}

// CustomRuleSetPreset describes a curated 1-click GitHub routing pack users can add instantly.
type CustomRuleSetPreset struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	URL         string `json:"url"`
	Action      Action `json:"action"`
	Category    string `json:"category"`
}

// CustomRuleSetPresets returns verified community & official GitHub .srs routing packs.
func CustomRuleSetPresets() []CustomRuleSetPreset {
	return []CustomRuleSetPreset{
		{
			ID:          "gh-netflix",
			Name:        "Netflix (GitHub SagerNet .srs)",
			Description: "Весь трафик Netflix строго через VPN (Proxy)",
			URL:         "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-netflix.srs",
			Action:      ActionProxy,
			Category:    "Стриминг",
		},
		{
			ID:          "gh-spotify",
			Name:        "Spotify (GitHub SagerNet .srs)",
			Description: "Spotify музыка и API через VPN (Proxy)",
			URL:         "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-spotify.srs",
			Action:      ActionProxy,
			Category:    "Стриминг",
		},
		{
			ID:          "gh-meta",
			Name:        "Instagram / Meta (GitHub .srs)",
			Description: "Instagram, Facebook, Threads, WhatsApp через VPN",
			URL:         "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-meta.srs",
			Action:      ActionProxy,
			Category:    "Соцсети",
		},
		{
			ID:          "gh-anthropic",
			Name:        "Claude / Anthropic AI (GitHub .srs)",
			Description: "Claude.ai и Anthropic API через VPN",
			URL:         "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-anthropic.srs",
			Action:      ActionProxy,
			Category:    "ИИ",
		},
		{
			ID:          "gh-steam-direct",
			Name:        "Steam напрямую (Direct .srs)",
			Description: "Загрузка игр Steam напрямую без нагрузки на VPN",
			URL:         "https://raw.githubusercontent.com/SagerNet/sing-geosite/rule-set/geosite-steam.srs",
			Action:      ActionDirect,
			Category:    "Игры",
		},
		{
			ID:          "gh-antifilter-domains",
			Name:        "AntiFilter домены (RU реестр -> VPN)",
			Description: "Списки заблокированных доменов через VPN (Proxy)",
			URL:         "https://community.antifilter.download/list/domains.lst",
			Action:      ActionProxy,
			Category:    "Обход РФ",
		},
	}
}

var (
	githubBlobRe       = regexp.MustCompile(`^https://github\.com/([^/]+)/([^/]+)/blob/([^/]+)/(.+)$`)
	restrictedCIDRs, _ = parseRestrictedCIDRs([]string{
		"0.0.0.0/8",
		"10.0.0.0/8",
		"100.64.0.0/10", // RFC 6598 CGNAT
		"127.0.0.0/8",
		"169.254.0.0/16",
		"172.16.0.0/12",
		"192.0.0.0/24",
		"192.168.0.0/16",
		"198.18.0.0/15",
		"::1/128",
		"fc00::/7",
		"fe80::/10",
	})
)

func parseRestrictedCIDRs(list []string) ([]*net.IPNet, error) {
	out := make([]*net.IPNet, 0, len(list))
	for _, c := range list {
		if _, ipNet, err := net.ParseCIDR(c); err == nil && ipNet != nil {
			out = append(out, ipNet)
		}
	}
	return out, nil
}

// NormalizeGitHubURL converts standard GitHub file viewer URLs (`github.com/u/r/blob/branch/file`)
// into direct `raw.githubusercontent.com/u/r/branch/file` download URLs.
func NormalizeGitHubURL(raw string) string {
	s := strings.TrimSpace(raw)
	if m := githubBlobRe.FindStringSubmatch(s); len(m) == 5 {
		return fmt.Sprintf("https://raw.githubusercontent.com/%s/%s/%s/%s", m[1], m[2], m[3], m[4])
	}
	return s
}

// IsCustomRoutingDeepLink reports whether input is a Happ / VALTIS routing deep link.
func IsCustomRoutingDeepLink(raw string) bool {
	l := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(l, "happ://routing/") ||
		strings.HasPrefix(l, "valtis://routing/") ||
		strings.HasPrefix(l, "hiddify://routing/")
}

func isPrivateOrRestrictedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() || ip.IsMulticast() {
		return true
	}
	for _, n := range restrictedCIDRs {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func validateCustomRuleSetURL(raw string) (*url.URL, error) {
	norm := NormalizeGitHubURL(raw)
	u, err := url.Parse(norm)
	if err != nil || u == nil || u.Host == "" {
		return nil, errors.New("routing: некорректный URL списка правил")
	}
	scheme := strings.ToLower(u.Scheme)
	allowLoop := allowLoopbackCustomRuleSetFetch.Load()
	if scheme != "https" && !(allowLoop && scheme == "http") {
		return nil, errors.New("routing: поддерживаются только защищенные HTTPS-ссылки (GitHub / свой сервер)")
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if !allowLoop {
		if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") {
			return nil, errors.New("routing: локальные адреса запрещены")
		}
		if ip := net.ParseIP(host); ip != nil && isPrivateOrRestrictedIP(ip) {
			return nil, errors.New("routing: приватные и служебные IP-адреса запрещены")
		}
	}
	return u, nil
}

func newSafeRuleSetHTTPClient(proxyURL string) *http.Client {
	allowLoop := allowLoopbackCustomRuleSetFetch.Load()
	dialer := &net.Dialer{Timeout: 12 * time.Second, KeepAlive: 30 * time.Second}

	var trustedProxyHost string
	var proxyFunc func(*http.Request) (*url.URL, error)
	if p := strings.TrimSpace(proxyURL); p != "" {
		if pu, err := url.Parse(p); err == nil && pu.Host != "" {
			trustedProxyHost = pu.Host
			proxyFunc = http.ProxyURL(pu)
		}
	}

	tr := &http.Transport{
		Proxy: proxyFunc,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			// When routing via VALTIS's own trusted loopback proxy, allow connecting to that exact proxy host:port
			// (target URL was already validated by validateCustomRuleSetURL and CheckRedirect).
			if trustedProxyHost != "" && strings.EqualFold(addr, trustedProxyHost) {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if !allowLoop && isPrivateOrRestrictedIP(ipAddr.IP) {
					return nil, fmt.Errorf("routing: SSRF guard blocked restricted IP %s", ipAddr.IP.String())
				}
			}
			for _, ipAddr := range ips {
				conn, derr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if derr == nil {
					return conn, nil
				}
				err = derr
			}
			return nil, err
		},
	}
	return &http.Client{
		Timeout:   25 * time.Second,
		Transport: tr,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("routing: too many redirects")
			}
			_, err := validateCustomRuleSetURL(req.URL.String())
			return err
		},
	}
}

func normalizeCustomAction(raw Action) Action {
	switch Action(strings.ToLower(strings.TrimSpace(string(raw)))) {
	case ActionDirect:
		return ActionDirect
	case ActionReject:
		return ActionReject
	default:
		return ActionProxy
	}
}

func ruleSetHashID(seed string) string {
	sum := sha1.Sum([]byte(seed))
	return "crs-" + hex.EncodeToString(sum[:6])
}

func sanitizeRuleSetName(name, fallbackURL string) string {
	n := strings.TrimSpace(name)
	n = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, n)
	if n != "" {
		runes := []rune(n)
		if len(runes) > 64 {
			return string(runes[:64])
		}
		return n
	}
	if u, err := url.Parse(fallbackURL); err == nil && u.Path != "" {
		base := filepath.Base(u.Path)
		base = strings.TrimSuffix(base, filepath.Ext(base))
		if base != "" && base != "." && base != "/" {
			return base
		}
		if u.Host != "" {
			return u.Host
		}
	}
	return "Custom Routing"
}

func writeAtomicRuleFile(dest string, data []byte) error {
	dir := filepath.Dir(dest)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".crs-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmpPath)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Chmod(tmpPath, 0o600); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	if err := os.Rename(tmpPath, dest); err != nil {
		_ = os.Remove(tmpPath)
		return err
	}
	return nil
}

// ValidateSingBoxBinarySRS verifies a binary .srs payload using sing-box's own srs.Read parser.
func ValidateSingBoxBinarySRS(data []byte) error {
	if len(data) < 4 || data[0] != 'S' || data[1] != 'R' || data[2] != 'S' {
		return errors.New("routing: некорректный заголовок бинарного .srs файла")
	}
	compat, err := srs.Read(bytes.NewReader(data), false)
	if err != nil {
		return fmt.Errorf("routing: бинарный .srs поврежден: %w", err)
	}
	if _, err := compat.Upgrade(); err != nil {
		return fmt.Errorf("routing: несовместимая версия .srs: %w", err)
	}
	return nil
}

// ValidateSingBoxSourceJSON verifies a sing-box JSON source rule-set via PlainRuleSetCompat.Upgrade.
func ValidateSingBoxSourceJSON(data []byte) (int, error) {
	var compat option.PlainRuleSetCompat
	if err := compat.UnmarshalJSON(data); err != nil {
		return 0, fmt.Errorf("routing: некорректный sing-box JSON rule-set: %w", err)
	}
	upgraded, err := compat.Upgrade()
	if err != nil {
		return 0, fmt.Errorf("routing: несовместимый sing-box JSON rule-set: %w", err)
	}
	if len(upgraded.Rules) == 0 {
		return 0, errors.New("routing: sing-box JSON rule-set не содержит правил")
	}
	cnt := 0
	for _, r := range upgraded.Rules {
		cnt += len(r.DefaultOptions.Domain) +
			len(r.DefaultOptions.DomainSuffix) +
			len(r.DefaultOptions.DomainKeyword) +
			len(r.DefaultOptions.IPCIDR) +
			len(r.DefaultOptions.ProcessName)
	}
	if cnt == 0 {
		cnt = len(upgraded.Rules)
	}
	return cnt, nil
}

// FetchAndCompileCustomRuleSet imports a custom routing pack from:
//  1) `happ://routing/onadd/<base64-json>` or `valtis://routing/<base64-json>` deep links,
//  2) GitHub or custom HTTPS URLs pointing to `.srs`, sing-box `.json`, Happ/Xray routing `.json`, or `.txt`/`.list` domain/IP lists,
//  3) Direct pasted JSON or plain domain/IP rule text.
func FetchAndCompileCustomRuleSet(
	ctx context.Context,
	rawInput string,
	name string,
	defaultAction Action,
	destDir string,
	proxyURL string,
) (CustomRuleSet, error) {
	trimmed := strings.TrimSpace(rawInput)
	if trimmed == "" {
		return CustomRuleSet{}, errors.New("routing: вставьте ссылку (GitHub / HTTPS / happ://routing/...) или текст правил")
	}
	if strings.TrimSpace(destDir) == "" {
		return CustomRuleSet{}, errors.New("routing: empty custom rulesets directory")
	}
	act := normalizeCustomAction(defaultAction)

	// 1. Happ / VALTIS routing deep link (`happ://routing/onadd/<base64>` or `valtis://routing/<base64>`)
	if IsCustomRoutingDeepLink(trimmed) {
		return compileHappDeepLink(trimmed, name, act, destDir)
	}

	// 2. Remote HTTPS URL (GitHub blob/raw or any custom HTTPS host)
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		u, err := validateCustomRuleSetURL(trimmed)
		if err != nil {
			return CustomRuleSet{}, err
		}
		normURL := u.String()
		client := newSafeRuleSetHTTPClient(proxyURL)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, normURL, nil)
		if err != nil {
			return CustomRuleSet{}, err
		}
		req.Header.Set("User-Agent", "Valtis/1.4.4 (sing-box; Happ)")
		// Fail closed: if active VPN proxyURL was configured, never silently bypass it onto direct ISP DNS/IP!
		resp, err := client.Do(req)
		if err != nil {
			return CustomRuleSet{}, fmt.Errorf("routing: не удалось скачать правила: %w", err)
		}
		defer func() { _ = resp.Body.Close() }()
		if resp.StatusCode != http.StatusOK {
			return CustomRuleSet{}, fmt.Errorf("routing: сервер правил вернул HTTP %d", resp.StatusCode)
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, MaxCustomRuleSetBytes+1))
		if err != nil {
			return CustomRuleSet{}, fmt.Errorf("routing: ошибка чтения правил: %w", err)
		}
		if len(body) > MaxCustomRuleSetBytes {
			return CustomRuleSet{}, errors.New("routing: файл правил превышает лимит 20 МБ")
		}
		if len(body) == 0 {
			return CustomRuleSet{}, errors.New("routing: получен пустой файл правил")
		}
		src := "user"
		if strings.Contains(strings.ToLower(u.Host), "github") {
			src = "github"
		}
		return CompileCustomRuleSetContent(name, normURL, body, act, destDir, src)
	}

	// 3. Direct pasted JSON or plain text domains/CIDRs
	return CompileCustomRuleSetContent(name, "inline", []byte(trimmed), act, destDir, "user")
}

func decodeBase64Flexible(s string) ([]byte, error) {
	clean := strings.TrimSpace(s)
	// Use PathUnescape (NOT QueryUnescape!) so literal '+' in standard Base64 payloads is preserved!
	if strings.Contains(clean, "%") {
		if dec, err := url.PathUnescape(clean); err == nil && dec != "" {
			clean = strings.TrimSpace(dec)
		}
	}
	clean = strings.Map(func(r rune) rune {
		if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, clean)
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(clean); err == nil && len(b) > 0 {
			return b, nil
		}
	}
	return nil, errors.New("routing: не удалось декодировать base64 в ссылке маршрутизации")
}

func compileHappDeepLink(raw, name string, fallbackAction Action, destDir string) (CustomRuleSet, error) {
	idx := strings.Index(raw, "://")
	if idx < 0 {
		return CustomRuleSet{}, errors.New("routing: некорректная ссылка маршрутизации")
	}
	rest := raw[idx+3:]
	for _, pfx := range []string{"routing/onadd/", "routing/add/", "routing/import/", "routing/"} {
		if strings.HasPrefix(strings.ToLower(rest), pfx) {
			rest = rest[len(pfx):]
			break
		}
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return CustomRuleSet{}, errors.New("routing: пустая полезная нагрузка в ссылке маршрутизации")
	}
	var payload []byte
	if strings.HasPrefix(rest, "{") || strings.HasPrefix(rest, "[") {
		payload = []byte(rest)
	} else {
		dec, err := decodeBase64Flexible(rest)
		if err != nil {
			return CustomRuleSet{}, err
		}
		payload = dec
	}
	return CompileCustomRuleSetContent(name, raw, payload, fallbackAction, destDir, "happ_link")
}

type ruleBucket struct {
	domains        []string
	domainSuffixes []string
	domainKeywords []string
	ipCIDRs        []string
	seen           map[string]struct{}
}

func newRuleBucket() *ruleBucket {
	return &ruleBucket{seen: make(map[string]struct{})}
}

func (b *ruleBucket) count() int {
	return len(b.domains) + len(b.domainSuffixes) + len(b.domainKeywords) + len(b.ipCIDRs)
}

func (b *ruleBucket) addToken(raw string) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "//") || strings.HasPrefix(s, "!") {
		return
	}
	if idx := strings.Index(s, " #"); idx > 0 {
		s = strings.TrimSpace(s[:idx])
	}
	low := strings.ToLower(s)
	if strings.HasPrefix(low, "geosite:") || strings.HasPrefix(low, "geoip:") || strings.HasPrefix(low, "regexp:") {
		return
	}
	if strings.HasPrefix(s, "||") {
		d := strings.TrimPrefix(s, "||")
		if cut := strings.IndexAny(d, "^/$"); cut >= 0 {
			d = d[:cut]
		}
		b.addDomainSuffix(d)
		return
	}
	if strings.Contains(s, ",") {
		parts := strings.Split(s, ",")
		if len(parts) >= 2 {
			kind := strings.ToUpper(strings.TrimSpace(parts[0]))
			val := strings.TrimSpace(parts[1])
			switch kind {
			case "DOMAIN":
				b.addDomain(val)
				return
			case "DOMAIN-SUFFIX":
				b.addDomainSuffix(val)
				return
			case "DOMAIN-KEYWORD":
				b.addDomainKeyword(val)
				return
			case "IP-CIDR", "IP-CIDR6":
				b.addIPOrCIDR(val)
				return
			}
		}
	}
	if strings.HasPrefix(low, "full:") {
		b.addDomain(s[5:])
		return
	}
	if strings.HasPrefix(low, "domain:") {
		b.addDomainSuffix(s[7:])
		return
	}
	if strings.HasPrefix(low, "keyword:") {
		b.addDomainKeyword(s[8:])
		return
	}
	if strings.HasPrefix(low, "ip:") {
		b.addIPOrCIDR(s[3:])
		return
	}
	if b.addIPOrCIDR(s) {
		return
	}
	if strings.HasPrefix(s, "*.") {
		b.addDomainSuffix(s[2:])
		return
	}
	if strings.HasPrefix(s, ".") {
		b.addDomainSuffix(s[1:])
		return
	}
	b.addDomainSuffix(s)
}

func cleanDomainToken(raw string) string {
	d := strings.ToLower(strings.TrimSpace(raw))
	d = strings.TrimPrefix(d, "https://")
	d = strings.TrimPrefix(d, "http://")
	if idx := strings.IndexAny(d, "/:?#"); idx >= 0 {
		d = d[:idx]
	}
	d = strings.Trim(d, ". ")
	if d == "" || len(d) > 253 || !strings.Contains(d, ".") || strings.ContainsAny(d, " \t\r\n'\"\\<>") {
		return ""
	}
	return d
}

func (b *ruleBucket) addDomain(raw string) {
	d := cleanDomainToken(raw)
	if d == "" {
		return
	}
	k := "d:" + d
	if _, ok := b.seen[k]; ok {
		return
	}
	b.seen[k] = struct{}{}
	b.domains = append(b.domains, d)
}

func (b *ruleBucket) addDomainSuffix(raw string) {
	d := cleanDomainToken(raw)
	if d == "" {
		return
	}
	k := "s:" + d
	if _, ok := b.seen[k]; ok {
		return
	}
	b.seen[k] = struct{}{}
	b.domainSuffixes = append(b.domainSuffixes, d)
}

func (b *ruleBucket) addDomainKeyword(raw string) {
	kw := strings.ToLower(strings.TrimSpace(raw))
	if kw == "" || len(kw) > 128 || strings.ContainsAny(kw, " \t\r\n'\"\\<>") {
		return
	}
	k := "k:" + kw
	if _, ok := b.seen[k]; ok {
		return
	}
	b.seen[k] = struct{}{}
	b.domainKeywords = append(b.domainKeywords, kw)
}

func (b *ruleBucket) addIPOrCIDR(raw string) bool {
	s := strings.TrimSpace(raw)
	if s == "" {
		return false
	}
	if strings.Contains(s, "/") {
		if _, ipNet, err := net.ParseCIDR(s); err == nil && ipNet != nil {
			// Security: reject catch-all 0.0.0.0/0 and ::/0 CIDRs from untrusted custom rule-sets so a remote list
			// or Happ deep-link cannot silently hijack 100% of user traffic into direct bypass!
			ones, _ := ipNet.Mask.Size()
			if ones == 0 {
				return false
			}
			norm := ipNet.String()
			k := "ip:" + norm
			if _, ok := b.seen[k]; !ok {
				b.seen[k] = struct{}{}
				b.ipCIDRs = append(b.ipCIDRs, norm)
			}
			return true
		}
		return false
	}
	if ip := net.ParseIP(s); ip != nil {
		suffix := "/32"
		if ip.To4() == nil {
			suffix = "/128"
		}
		norm := ip.String() + suffix
		k := "ip:" + norm
		if _, ok := b.seen[k]; !ok {
			b.seen[k] = struct{}{}
			b.ipCIDRs = append(b.ipCIDRs, norm)
		}
		return true
	}
	return false
}

func (b *ruleBucket) marshalSingBoxSourceJSON() ([]byte, error) {
	ruleObj := map[string]any{}
	if len(b.domains) > 0 {
		ruleObj["domain"] = b.domains
	}
	if len(b.domainSuffixes) > 0 {
		ruleObj["domain_suffix"] = b.domainSuffixes
	}
	if len(b.domainKeywords) > 0 {
		ruleObj["domain_keyword"] = b.domainKeywords
	}
	if len(b.ipCIDRs) > 0 {
		ruleObj["ip_cidr"] = b.ipCIDRs
	}
	if len(ruleObj) == 0 {
		return nil, nil
	}
	doc := map[string]any{
		"version": 2,
		"rules":   []map[string]any{ruleObj},
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return nil, err
	}
	if _, err := ValidateSingBoxSourceJSON(raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func extractStringSliceAny(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, it := range arr {
		if s, ok := it.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func hasUnsupportedNarrowXrayCondition(rm map[string]any) bool {
	for _, k := range []string{"port", "sourcePort", "source", "network", "protocol", "inboundTag", "user", "attrs"} {
		if v, ok := rm[k]; ok && v != nil {
			switch tv := v.(type) {
			case string:
				if strings.TrimSpace(tv) != "" {
					return true
				}
			case []any:
				if len(tv) > 0 {
					return true
				}
			case map[string]any:
				if len(tv) > 0 {
					return true
				}
			default:
				return true
			}
		}
	}
	return false
}

// CompileCustomRuleSetContent detects format (.srs binary, sing-box source JSON, Happ/Xray JSON,
// or plain/Clash/AdGuard domain+IP list), validates it with sing-box's native parser, and writes atomic local files.
func CompileCustomRuleSetContent(
	name string,
	sourceURL string,
	data []byte,
	defaultAction Action,
	destDir string,
	source string,
) (CustomRuleSet, error) {
	act := normalizeCustomAction(defaultAction)
	now := time.Now().Unix()
	idSeed := sourceURL
	if idSeed == "" || idSeed == "inline" {
		idSeed = fmt.Sprintf("inline:%s:%d:%x", name, len(data), sha1.Sum(data))
	}
	id := ruleSetHashID(idSeed)
	cleanName := sanitizeRuleSetName(name, sourceURL)

	// Format 1: Native sing-box binary `.srs` file (validated with sing-box's real srs.Read!)
	if len(data) >= 4 && data[0] == 'S' && data[1] == 'R' && data[2] == 'S' {
		if err := ValidateSingBoxBinarySRS(data); err != nil {
			return CustomRuleSet{}, err
		}
		dest := filepath.Join(destDir, id+".srs")
		if err := writeAtomicRuleFile(dest, data); err != nil {
			return CustomRuleSet{}, err
		}
		return CustomRuleSet{
			ID:        id,
			Name:      cleanName,
			URL:       sourceURL,
			Format:    "srs",
			Action:    act,
			Enabled:   true,
			RuleCount: 1,
			SizeBytes: int64(len(data)),
			UpdatedAt: now,
			LocalPath: dest,
			Source:    source,
		}, nil
	}

	// Format 2: JSON (sing-box source rule-set OR Happ routing JSON OR Xray/v2rayN routing JSON)
	trimmedBytes := strings.TrimSpace(string(data))
	if strings.HasPrefix(trimmedBytes, "{") {
		var obj map[string]any
		if err := json.Unmarshal([]byte(trimmedBytes), &obj); err == nil && obj != nil {
			// 2a. Native sing-box source rule-set (`{"version": 1|2|3, "rules": [...]}`), validated via PlainRuleSetCompat!
			if _, hasRules := obj["rules"].([]any); hasRules && obj["version"] != nil {
				ruleCnt, verr := ValidateSingBoxSourceJSON([]byte(trimmedBytes))
				if verr != nil {
					return CustomRuleSet{}, verr
				}
				dest := filepath.Join(destDir, id+".json")
				if err := writeAtomicRuleFile(dest, []byte(trimmedBytes)); err != nil {
					return CustomRuleSet{}, err
				}
				return CustomRuleSet{
					ID:        id,
					Name:      cleanName,
					URL:       sourceURL,
					Format:    "source_json",
					Action:    act,
					Enabled:   true,
					RuleCount: ruleCnt,
					SizeBytes: int64(len(trimmedBytes)),
					UpdatedAt: now,
					LocalPath: dest,
					Source:    source,
				}, nil
			}

			// 2b. Happ / Xray / v2rayN multi-action routing JSON
			directB := newRuleBucket()
			proxyB := newRuleBucket()
			rejectB := newRuleBucket()

			if hn, ok := obj["Name"].(string); ok && strings.TrimSpace(hn) != "" && strings.TrimSpace(name) == "" {
				cleanName = sanitizeRuleSetName(hn, sourceURL)
			}
			for _, k := range []string{"DirectSites", "directSites", "DirectIp", "directIp", "direct_sites", "direct_ip"} {
				for _, tok := range extractStringSliceAny(obj[k]) {
					directB.addToken(tok)
				}
			}
			for _, k := range []string{"ProxySites", "proxySites", "ProxyIp", "proxyIp", "proxy_sites", "proxy_ip"} {
				for _, tok := range extractStringSliceAny(obj[k]) {
					proxyB.addToken(tok)
				}
			}
			for _, k := range []string{"BlockSites", "blockSites", "BlockIp", "blockIp", "block_sites", "block_ip"} {
				for _, tok := range extractStringSliceAny(obj[k]) {
					rejectB.addToken(tok)
				}
			}

			// Xray / v2rayN routing object (`routing.rules` or top-level `rules` with outboundTag)
			// Skip narrow port/source/network-constrained rules so we never broaden a restricted direct rule into all ports!
			var xrayRules []any
			if rt, ok := obj["routing"].(map[string]any); ok {
				xrayRules, _ = rt["rules"].([]any)
			} else if rTop, ok := obj["rules"].([]any); ok {
				xrayRules = rTop
			}
			for _, item := range xrayRules {
				rm, ok := item.(map[string]any)
				if !ok || hasUnsupportedNarrowXrayCondition(rm) {
					continue
				}
				tag := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", rm["outboundTag"])))
				if tag == "" || tag == "<nil>" {
					tag = strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", rm["outbound"])))
				}
				bucket := proxyB
				switch tag {
				case "direct", "freedom":
					bucket = directB
				case "block", "blackhole", "reject":
					bucket = rejectB
				}
				for _, field := range []string{"domain", "domains", "domain_suffix", "ip", "ip_cidr"} {
					for _, tok := range extractStringSliceAny(rm[field]) {
						bucket.addToken(tok)
					}
				}
			}

			totalMulti := directB.count() + proxyB.count() + rejectB.count()
			if totalMulti > 0 {
				var totalBytes int64
				crs := CustomRuleSet{
					ID:        id,
					Name:      cleanName,
					URL:       sourceURL,
					Format:    "happ",
					Action:    act,
					Enabled:   true,
					RuleCount: totalMulti,
					UpdatedAt: now,
					Source:    source,
				}
				if b, err := directB.marshalSingBoxSourceJSON(); err == nil && len(b) > 0 {
					p := filepath.Join(destDir, id+"-direct.json")
					if err := writeAtomicRuleFile(p, b); err != nil {
						return CustomRuleSet{}, err
					}
					crs.DirectPath = p
					totalBytes += int64(len(b))
				}
				if b, err := proxyB.marshalSingBoxSourceJSON(); err == nil && len(b) > 0 {
					p := filepath.Join(destDir, id+"-proxy.json")
					if err := writeAtomicRuleFile(p, b); err != nil {
						return CustomRuleSet{}, err
					}
					crs.ProxyPath = p
					totalBytes += int64(len(b))
				}
				if b, err := rejectB.marshalSingBoxSourceJSON(); err == nil && len(b) > 0 {
					p := filepath.Join(destDir, id+"-reject.json")
					if err := writeAtomicRuleFile(p, b); err != nil {
						return CustomRuleSet{}, err
					}
					crs.RejectPath = p
					totalBytes += int64(len(b))
				}
				crs.SizeBytes = totalBytes
				return crs, nil
			}
		}
	}

	// Format 3: Plain text / Clash / AdGuard / AntiFilter domain & CIDR line list
	bucket := newRuleBucket()
	for _, line := range strings.Split(strings.ReplaceAll(trimmedBytes, "\r\n", "\n"), "\n") {
		bucket.addToken(line)
	}
	if bucket.count() == 0 {
		return CustomRuleSet{}, errors.New("routing: не найдено ни одного валидного домена, IP/CIDR или .srs правила")
	}
	srcJSON, err := bucket.marshalSingBoxSourceJSON()
	if err != nil {
		return CustomRuleSet{}, err
	}
	dest := filepath.Join(destDir, id+".json")
	if err := writeAtomicRuleFile(dest, srcJSON); err != nil {
		return CustomRuleSet{}, err
	}
	return CustomRuleSet{
		ID:        id,
		Name:      cleanName,
		URL:       sourceURL,
		Format:    "domains",
		Action:    act,
		Enabled:   true,
		RuleCount: bucket.count(),
		SizeBytes: int64(len(srcJSON)),
		UpdatedAt: now,
		LocalPath: dest,
		Source:    source,
	}, nil
}

// BuildCustomSingBoxRuleSets converts all enabled CustomRuleSets applicable to activeSubID
// into validated sing-box 1.14 `route.rule_set` entries and matching `route.rules` entries.
// Fails closed with an error if an enabled rule-set's local cache file is missing or corrupted.
func BuildCustomSingBoxRuleSets(sets []CustomRuleSet, activeSubID string) ([]map[string]any, []map[string]any, error) {
	if len(sets) == 0 {
		return nil, nil, nil
	}
	ruleSets := make([]map[string]any, 0, len(sets))
	rules := make([]map[string]any, 0, len(sets))
	seenTags := make(map[string]bool)

	addLocal := func(name, tag, format, path string, act Action) error {
		if path == "" || seenTags[tag] {
			return nil
		}
		st, err := os.Stat(path)
		if err != nil || st.IsDir() || st.Size() == 0 {
			return fmt.Errorf("routing: локальный кэш списка правил %q недоступен (обновите или отключите его в Маршрутизации)", name)
		}
		if format == "binary" && !HasValidSRSMagic(path) {
			return fmt.Errorf("routing: кэш .srs для %q поврежден", name)
		}
		seenTags[tag] = true
		ruleSets = append(ruleSets, map[string]any{
			"type":   "local",
			"tag":    tag,
			"format": format,
			"path":   path,
		})
		switch act {
		case ActionReject:
			rules = append(rules, map[string]any{
				"rule_set": []string{tag},
				"action":   "reject",
			})
		case ActionDirect:
			rules = append(rules, map[string]any{
				"rule_set": []string{tag},
				"outbound": "direct",
			})
		default:
			rules = append(rules, map[string]any{
				"rule_set": []string{tag},
				"outbound": "proxy",
			})
		}
		return nil
	}

	for _, cs := range sets {
		if !cs.Enabled || cs.ID == "" {
			continue
		}
		// Enforce subscription isolation: subscription-scoped rules apply ONLY to that subscription!
		if cs.SubID != "" && cs.SubID != activeSubID {
			continue
		}
		if cs.Format == "happ" {
			if err := addLocal(cs.Name, "custom-"+cs.ID+"-reject", "source", cs.RejectPath, ActionReject); err != nil {
				return nil, nil, err
			}
			if err := addLocal(cs.Name, "custom-"+cs.ID+"-direct", "source", cs.DirectPath, ActionDirect); err != nil {
				return nil, nil, err
			}
			if err := addLocal(cs.Name, "custom-"+cs.ID+"-proxy", "source", cs.ProxyPath, ActionProxy); err != nil {
				return nil, nil, err
			}
			continue
		}
		fmtName := "source"
		if cs.Format == "srs" {
			fmtName = "binary"
		}
		if err := addLocal(cs.Name, "custom-"+cs.ID, fmtName, cs.LocalPath, normalizeCustomAction(cs.Action)); err != nil {
			return nil, nil, err
		}
	}
	return ruleSets, rules, nil
}
