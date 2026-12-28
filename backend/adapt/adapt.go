package adapt

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"runtime"
	"strings"
	"sync"
	"time"

	"valtis-next/backend/netselect"
)

const SingBoxVersion = "1.14.9"

// DeviceFingerprint captures runtime OS/core/network/carrier traits for cross-device diagnostics (Invariant #15).
type DeviceFingerprint struct {
	OS             string                `json:"os"`
	Arch           string                `json:"arch"`
	SingBoxVersion string                `json:"singBoxVersion"`
	NetworkType    netselect.NetworkType `json:"networkType"`
	OperatorMCCMNC string                `json:"operatorMccMnc"`
	CapturedAt     time.Time             `json:"capturedAt"`
}

// CollectFingerprint builds the current device's environment fingerprint.
func CollectFingerprint(operatorMCCMNC string) DeviceFingerprint {
	op := strings.TrimSpace(operatorMCCMNC)
	if op == "" {
		op = "desktop-isp"
	}
	return DeviceFingerprint{
		OS:             runtime.GOOS,
		Arch:           runtime.GOARCH,
		SingBoxVersion: SingBoxVersion,
		NetworkType:    netselect.DetectNetworkType(),
		OperatorMCCMNC: op,
		CapturedAt:     time.Now(),
	}
}

// DeviceProbeSummary captures minimal layer outcomes on one device for side-by-side comparison.
type DeviceProbeSummary struct {
	DeviceName string `json:"deviceName"`
	Protocol   string `json:"protocol"`
	TCPOK      bool   `json:"tcpOk"`
	TLSOK      bool   `json:"tlsOk"`
	ProtoOK    bool   `json:"protoOk"`
	LatencyMs  int    `json:"latencyMs"`
}

// ComparisonVerdict explains why the same location behaves differently across two devices on one network.
type ComparisonVerdict struct {
	Diverged   bool   `json:"diverged"`
	CauseCode  string `json:"causeCode"` // "ok" | "udp_blocked" | "sni_dpi_reset" | "whitelist_block" | "clock_or_dns" | "both_down"
	Summary    string `json:"summary"`
	Suggestion string `json:"suggestion"`
}

// CompareDevices runs cross-device differential diagnosis for Invariant #15.
func CompareDevices(local, peer DeviceProbeSummary) ComparisonVerdict {
	protoName := strings.ToUpper(strings.TrimPrefix(local.Protocol, "valtis-"))
	if protoName == "" {
		protoName = "PROTOCOL"
	}
	if local.ProtoOK && peer.ProtoOK {
		return ComparisonVerdict{
			Diverged:   false,
			CauseCode:  "ok",
			Summary:    fmt.Sprintf("Оба устройства работают стабильно (%s OK: %dms vs %dms)", protoName, local.LatencyMs, peer.LatencyMs),
			Suggestion: "Действий не требуется",
		}
	}
	if !local.ProtoOK && !peer.ProtoOK {
		return ComparisonVerdict{
			Diverged:   false,
			CauseCode:  "both_down",
			Summary:    fmt.Sprintf("Локация недоступна на обоих устройствах (%s FAIL)", protoName),
			Suggestion: "Переключитесь на другую локацию или каскад RU->EU",
		}
	}
	// Local failed while peer succeeded on the same network/operator
	if !local.ProtoOK && peer.ProtoOK {
		if local.TCPOK && !local.TLSOK {
			return ComparisonVerdict{
				Diverged:   true,
				CauseCode:  "sni_dpi_reset",
				Summary:    fmt.Sprintf("На этом устройстве: TCP OK, TLS FAIL; на %s: %s OK -> причина: DPI сбрасывает SNI/uTLS отпечаток", peer.DeviceName, protoName),
				Suggestion: "Смените SNI-донор или uTLS fingerprint в Advanced -> Пакеты",
			}
		}
		if local.TCPOK && !local.ProtoOK {
			pLow := strings.ToLower(strings.TrimSpace(local.Protocol))
			isUDPProto := pLow == "hysteria2" || pLow == "hy2" || pLow == "tuic" || pLow == "wireguard" || pLow == "wg" || pLow == "quic"
			if isUDPProto {
				return ComparisonVerdict{
					Diverged:   true,
					CauseCode:  "udp_blocked",
					Summary:    fmt.Sprintf("На этом устройстве: TCP OK, %s FAIL; на %s: %s OK -> причина: оператор или файрвол блокирует UDP", protoName, peer.DeviceName, protoName),
					Suggestion: "Переключитесь на TCP-протокол (XHTTP Anti-16KB, Vision REALITY или AnyTLS)",
				}
			}
			return ComparisonVerdict{
				Diverged:   true,
				CauseCode:  "protocol_dpi_block",
				Summary:    fmt.Sprintf("На этом устройстве: TCP OK, %s FAIL; на %s: %s OK -> причина: DPI режет рукопожатие протокола или неверный ключ/время ОС", protoName, peer.DeviceName, protoName),
				Suggestion: "Синхронизируйте системное время, обновите подписку или переключите транспорт (XHTTP / gRPC / RU-мост)",
			}
		}
		if !local.TCPOK {
			return ComparisonVerdict{
				Diverged:   true,
				CauseCode:  "whitelist_block",
				Summary:    fmt.Sprintf("На этом устройстве: TCP FAIL; на %s: %s OK -> причина: локальный firewall, Private DNS или whitelist-фильтр", peer.DeviceName, protoName),
				Suggestion: "Проверьте системное время, отключите Private DNS или используйте каскад RU->EU",
			}
		}
	}
	return ComparisonVerdict{
		Diverged:   true,
		CauseCode:  "clock_or_dns",
		Summary:    fmt.Sprintf("На этом устройстве: %s OK; на %s: %s FAIL -> проверьте время ОС, Private DNS или энергосбережение на втором устройстве", protoName, peer.DeviceName, protoName),
		Suggestion: "Синхронизируйте время и отключите ограничения батареи на втором устройстве",
	}
}

// WhitelistResult reports whether a failed connection matches RU operator whitelist restrictions.
type WhitelistResult struct {
	InWhitelist       bool   `json:"inWhitelist"`
	SuggestCascade    bool   `json:"suggestCascade"`
	ProviderHint      string `json:"providerHint,omitempty"`
	Recommendation    string `json:"recommendation"`
}

// WhitelistDetector checks target IPs against remote-updatable Russian whitelisted cloud prefixes.
type WhitelistDetector struct {
	mu       sync.RWMutex
	prefixes []netip.Prefix
	labels   map[netip.Prefix]string
}

// NewWhitelistDetector initializes default known whitelisted RU cloud ranges (Yandex/VK/Selectel/Timeweb/Beget).
func NewWhitelistDetector() *WhitelistDetector {
	d := &WhitelistDetector{labels: make(map[netip.Prefix]string)}
	d.UpdatePrefixes(map[string]string{
		"5.101.152.0/21":  "Timeweb",
		"5.188.0.0/16":    "Selectel",
		"77.88.0.0/18":    "Yandex.Cloud",
		"84.201.128.0/18": "Yandex.Cloud",
		"87.242.64.0/18":  "VK Cloud",
		"95.163.0.0/16":   "VK Cloud",
		"158.160.0.0/16":  "Yandex.Cloud",
		"185.50.25.0/24":  "Beget",
	})
	return d
}

// UpdatePrefixes replaces whitelisted CIDRs from Provider Remote Config.
func (d *WhitelistDetector) UpdatePrefixes(cidrToProvider map[string]string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.prefixes = d.prefixes[:0]
	d.labels = make(map[netip.Prefix]string, len(cidrToProvider))
	for cidr, label := range cidrToProvider {
		if pfx, err := netip.ParsePrefix(strings.TrimSpace(cidr)); err == nil {
			d.prefixes = append(d.prefixes, pfx)
			d.labels[pfx] = label
		}
	}
}

// Evaluate checks whether serverIP is in whitelist and recommends RU->EU cascade if unreachable.
func (d *WhitelistDetector) Evaluate(serverIP string, tcpOK bool) WhitelistResult {
	addr, err := netip.ParseAddr(strings.TrimSpace(serverIP))
	if err != nil {
		return WhitelistResult{
			InWhitelist:    false,
			SuggestCascade: !tcpOK,
			Recommendation: "Используйте каскад RU->EU при блокировке прямого доступа",
		}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, pfx := range d.prefixes {
		if pfx.Contains(addr) {
			return WhitelistResult{
				InWhitelist:    true,
				SuggestCascade: false,
				ProviderHint:   d.labels[pfx],
				Recommendation: fmt.Sprintf("IP входит в whitelist-диапазон (%s)", d.labels[pfx]),
			}
		}
	}
	if !tcpOK {
		return WhitelistResult{
			InWhitelist:    false,
			SuggestCascade: true,
			Recommendation: "Использовать каскад RU->EU (прямой IP вне белого списка оператора)",
		}
	}
	return WhitelistResult{
		InWhitelist:    false,
		SuggestCascade: false,
		Recommendation: "Прямое подключение доступно",
	}
}

// WorkingCache remembers when a location last worked on a given network key ("работала N часов назад").
type WorkingCache struct {
	mu    sync.RWMutex
	seen  map[string]time.Time
	nowFn func() time.Time
}

// NewWorkingCache creates a network-scoped working history cache.
func NewWorkingCache() *WorkingCache {
	return &WorkingCache{
		seen:  make(map[string]time.Time),
		nowFn: time.Now,
	}
}

// MarkWorked records that locationID succeeded on networkKey.
func (c *WorkingCache) MarkWorked(networkKey, locationID string) {
	c.mu.Lock()
	c.seen[networkKey+"|"+locationID] = c.nowFn()
	c.mu.Unlock()
}

// LastWorkedLabel returns a human-readable Russian status ("работала N часов назад") or empty if unseen.
func (c *WorkingCache) LastWorkedLabel(networkKey, locationID string) string {
	c.mu.RLock()
	ts, ok := c.seen[networkKey+"|"+locationID]
	now := c.nowFn()
	c.mu.RUnlock()
	if !ok {
		return ""
	}
	d := now.Sub(ts)
	if d < time.Minute {
		return "работала только что"
	}
	if d < time.Hour {
		return fmt.Sprintf("работала %d мин назад", int(d.Minutes()))
	}
	hours := int(d.Hours())
	if hours < 24 {
		return fmt.Sprintf("работала %d ч назад", hours)
	}
	return fmt.Sprintf("работала %d дн назад", hours/24)
}

// URIValidationResult reports friendly validation status and ignored unknown query parameters.
type URIValidationResult struct {
	Valid         bool     `json:"valid"`
	Scheme        string   `json:"scheme"`
	IgnoredParams []string `json:"ignoredParams,omitempty"`
	ErrorMsg      string   `json:"errorMsg,omitempty"`
}

var knownQueryParams = map[string]bool{
	"type": true, "security": true, "sni": true, "fp": true, "pbk": true, "sid": true,
	"spx": true, "flow": true, "path": true, "host": true, "serviceName": true, "mode": true,
	"alpn": true, "insecure": true, "allowInsecure": true, "obfs": true, "obfs-password": true,
	"congestion_control": true, "udp_relay_mode": true, "encryption": true, "headerType": true,
	"extra": true,
	"v_font": true, "v_accent": true, "v_color": true, "v_group": true, "v_badge": true,
	"v_sep": true, "v_sep_title": true, "v_sep_style": true, "v_sep_font": true, "v_sep_color": true,
	"v_icon": true,
}

var supportedSchemes = map[string]bool{
	"vless": true, "vmess": true, "ss": true, "trojan": true,
	"hysteria2": true, "hy2": true, "tuic": true,
	"wireguard": true, "wg": true, "vpn": true,
	"socks": true, "socks5": true,
	"valtis-aegis": true, "aegis": true, "anytls": true,
	"http": true, "https": true, "happ": true, "v2raytun": true,
	"valtis": true, "hiddify": true, "streisand": true, "v2box": true, "throne": true,
}

// ValidateURI checks URI / multiline URI list / Base64 / JSON subscription input with friendly diagnostics
// (never "unknown deeplink") and logs unknown query parameters without failing.
func ValidateURI(raw string) URIValidationResult {
	s := strings.TrimSpace(raw)
	if s == "" {
		return URIValidationResult{Valid: false, ErrorMsg: "Пустая строка: вставьте ссылку подписки (https://...) или ключ VPN"}
	}
	// JSON config
	if strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[") {
		var tmp any
		if err := json.Unmarshal([]byte(s), &tmp); err != nil {
			return URIValidationResult{Valid: false, Scheme: "json", ErrorMsg: fmt.Sprintf("Некорректный JSON-конфиг: %v", err)}
		}
		return URIValidationResult{Valid: true, Scheme: "json"}
	}
	// Multiline list of URIs / comments: validate the first non-comment URI line cleanly
	if strings.ContainsAny(s, "\r\n") {
		var firstLine string
		for _, ln := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
			t := strings.TrimSpace(ln)
			if t == "" || strings.HasPrefix(t, "#") {
				continue
			}
			if strings.Contains(t, "://") {
				firstLine = t
				break
			}
		}
		if firstLine != "" {
			return ValidateURI(firstLine)
		}
	}
	// Base64 subscription blob (no scheme prefix)
	if !strings.Contains(s, "://") {
		for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
			if dec, err := enc.DecodeString(s); err == nil && strings.Contains(string(dec), "://") {
				return URIValidationResult{Valid: true, Scheme: "base64"}
			}
		}
		return URIValidationResult{Valid: false, ErrorMsg: "Неверный формат ключа: отсутствует схема (valtis-aegis://, vless://, anytls://, https://...) и не является Base64-подпиской"}
	}

	u, err := url.Parse(s)
	if err != nil {
		return URIValidationResult{Valid: false, ErrorMsg: fmt.Sprintf("Синтаксическая ошибка URI: %v", err)}
	}
	scheme := strings.ToLower(u.Scheme)
	if !supportedSchemes[scheme] {
		return URIValidationResult{
			Valid:    false,
			Scheme:   scheme,
			ErrorMsg: fmt.Sprintf("Неподдерживаемая схема %q (поддерживаются valtis-aegis, vless, anytls, vmess, ss, trojan, hy2, tuic, wg, https)", scheme),
		}
	}
	if u.Host == "" && u.Opaque == "" && u.Path == "" {
		return URIValidationResult{Valid: false, Scheme: scheme, ErrorMsg: fmt.Sprintf("В ссылке %s:// отсутствует адрес сервера", scheme)}
	}

	var ignored []string
	for k := range u.Query() {
		if !knownQueryParams[k] {
			ignored = append(ignored, k)
		}
	}
	return URIValidationResult{
		Valid:         true,
		Scheme:        scheme,
		IgnoredParams: ignored,
	}
}
