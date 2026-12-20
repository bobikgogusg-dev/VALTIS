package aegis

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// FeatureCategory groups modular protocol extensions so users and providers can build custom features safely.
type FeatureCategory string

const (
	FeatureCategoryObfs      FeatureCategory = "obfs"
	FeatureCategoryTransport FeatureCategory = "transport"
	FeatureCategorySNI       FeatureCategory = "sni"
	FeatureCategoryPadding   FeatureCategory = "padding"
	FeatureCategoryXMux      FeatureCategory = "xmux"
	FeatureCategoryHeader    FeatureCategory = "header"
	FeatureCategoryFragment  FeatureCategory = "fragment"
	FeatureCategorySplit     FeatureCategory = "split"
	FeatureCategoryWave      FeatureCategory = "wave"
)

var validFeatureCategories = []FeatureCategory{
	FeatureCategoryObfs,
	FeatureCategoryTransport,
	FeatureCategorySNI,
	FeatureCategoryPadding,
	FeatureCategoryXMux,
	FeatureCategoryHeader,
	FeatureCategoryFragment,
	FeatureCategorySplit,
	FeatureCategoryWave,
}

// CustomFeature represents one toggleable, user- or provider-created feature module layered onto VALTIS-Aegis.
// Features mutate transport shaping, headers, SNI rotation, xmux churn, padding, or TLS fragmentation
// without ever weakening underlying TLS 1.3 / REALITY / ML-KEM-768 / AnyTLS cryptography.
type CustomFeature struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Category    FeatureCategory `json:"category"`
	Enabled     bool            `json:"enabled"`
	BuiltIn     bool            `json:"builtIn,omitempty"`
	Description string          `json:"description,omitempty"`
	Params      map[string]any  `json:"params,omitempty"`
}

// DefaultBuiltinFeatures returns the battle-tested default feature pipeline shipped out of the box.
// Users can toggle these OR add their own custom features at any time.
func DefaultBuiltinFeatures() []CustomFeature {
	return []CustomFeature{
		{
			ID:          "anti-16kb-xhttp-padding",
			Name:        "Анти-16 КБ (XHTTP Referer Padding)",
			Category:    FeatureCategoryPadding,
			Enabled:     true,
			BuiltIn:     true,
			Description: "Переносит рандомный паддинг XHTTP в заголовки (xPaddingObfsMode) и сбивает счетчик 16 КБ ТСПУ.",
			Params: map[string]any{
				"xPaddingBytes":    "100-900",
				"xPaddingObfsMode": true,
				"xhttpMode":        "auto",
			},
		},
		{
			ID:          "anti-ml-xmux-churn",
			Name:        "Анти-ИИ ротация сессий (Browser XMUX)",
			Category:    FeatureCategoryXMux,
			Enabled:     true,
			BuiltIn:     true,
			Description: "Ограничивает срок жизни и объем каждой TCP/H2-сессии (45-180с, 16-64 переиспользований), имитируя живой Chrome.",
			Params: map[string]any{
				"maxConcurrency":   "1-4",
				"cMaxReuseTimes":   "16-64",
				"hMaxRequestTimes": "32-128",
				"hMaxReusableSecs": "45-180",
			},
		},
		{
			ID:          "tls-disorder-fragment",
			Name:        "Фрагментация ClientHello (TLS Stealth)",
			Category:    FeatureCategoryFragment,
			Enabled:     true,
			BuiltIn:     true,
			Description: "Режет TLS ClientHello на безопасные сегменты 40-90 байт с джиттером 10-35 мс внутри ядра (без zapret).",
			Params: map[string]any{
				"mode":          "stealth",
				"lengthRange":   "40-90",
				"intervalRange": "10-35",
			},
		},
		{
			ID:          "sni-adaptive-rotation",
			Name:        "Авто-ротация SNI доноров при волне",
			Category:    FeatureCategorySNI,
			Enabled:     true,
			BuiltIn:     true,
			Description: "При сбросе TLS/SNI детерминированно переключает донорский SNI из доверенного пула.",
			Params: map[string]any{
				"pool": []any{"www.microsoft.com", "www.apple.com", "dl.google.com", "cdn.jsdelivr.net"},
			},
		},
		{
			ID:          "browser-header-camouflage",
			Name:        "Маскировка HTTP-заголовков под Chrome",
			Category:    FeatureCategoryHeader,
			Enabled:     true,
			BuiltIn:     true,
			Description: "Добавляет реалистичные заголовки браузера и путь REST API для XHTTP.",
			Params: map[string]any{
				"User-Agent":      "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36",
				"Accept-Language": "ru-RU,ru;q=0.9,en-US;q=0.8,en;q=0.7",
			},
		},
		{
			ID:          "asymmetric-downlink-split",
			Name:        "Асимметричный Split Upload/Download",
			Category:    FeatureCategorySplit,
			Enabled:     false,
			BuiltIn:     true,
			Description: "Опционально разделяет исходящий и входящий потоки XHTTP по разным путям/хостам, ломая ML-анализ симметрии.",
			Params: map[string]any{
				"path": "/api/v2/stream",
			},
		},
	}
}

// ValidateFeature guarantees that user- and provider-created features never weaken cryptography,
// inject forbidden keys, or create fixed-interval heartbeats (Invariant #4).
func ValidateFeature(f CustomFeature) error {
	id := strings.TrimSpace(f.ID)
	if id == "" || len(id) > 64 || strings.ContainsAny(id, " \t\r\n/\\") {
		return errors.New("aegis: feature id must be 1..64 non-whitespace characters")
	}
	if strings.TrimSpace(f.Name) == "" {
		return fmt.Errorf("aegis: feature %q requires a non-empty name", id)
	}
	if !slices.Contains(validFeatureCategories, f.Category) {
		return fmt.Errorf("aegis: feature %q has unsupported category %q", id, f.Category)
	}
	for k, v := range f.Params {
		kl := strings.ToLower(strings.TrimSpace(k))
		// Security guardrails: features can NEVER disable TLS verification, weaken encryption, or inject fixed heartbeats.
		switch kl {
		case "allowinsecure", "insecure", "disable_tls", "plaintext", "cipher_none", "skip_verify":
			return fmt.Errorf("aegis: feature %q attempts forbidden security override %q", id, k)
		case "hkeepaliveperiod", "keepalive_interval", "heartbeat_interval":
			if num, ok := toInt64(v); ok && num > 0 {
				return fmt.Errorf("aegis: feature %q sets fixed heartbeat interval %d (forbidden by Invariant #4)", id, num)
			}
		}
	}
	return nil
}

// EffectiveConfig applies all enabled CustomFeatures onto a copy of Config cleanly and deterministically.
func (c Config) EffectiveConfig() (Config, map[string]string) {
	out := c
	out.SNIPool = append([]string(nil), c.SNIPool...)
	out.PaddingScheme = append([]string(nil), c.PaddingScheme...)
	out.GearOrder = append([]GearID(nil), c.GearOrder...)
	out.CustomFeatures = append([]CustomFeature(nil), c.CustomFeatures...)
	headers := make(map[string]string)

	for _, f := range out.CustomFeatures {
		if !f.Enabled {
			continue
		}
		switch f.Category {
		case FeatureCategoryPadding, FeatureCategoryObfs:
			if v, ok := f.Params["xPaddingBytes"].(string); ok && strings.TrimSpace(v) != "" {
				out.XPaddingBytes = strings.TrimSpace(v)
			}
			if v, ok := f.Params["xPaddingObfsMode"].(bool); ok {
				out.XPaddingObfsMode = v
			}
			if v, ok := f.Params["xhttpMode"].(string); ok && strings.TrimSpace(v) != "" {
				out.XHTTPMode = strings.TrimSpace(v)
			}
			if v, ok := f.Params["paddingBudget"].(float64); ok && v >= 0 && v <= MaxPaddingBudget {
				out.PaddingBudget = v
			}
			if scheme := extractStringSlice(f.Params["paddingScheme"]); len(scheme) > 0 {
				out.PaddingScheme = scheme
			}
		case FeatureCategoryXMux:
			out.XMux.Enabled = true
			if v, ok := f.Params["maxConcurrency"].(string); ok && strings.TrimSpace(v) != "" {
				out.XMux.MaxConcurrency = strings.TrimSpace(v)
			}
			if v, ok := f.Params["cMaxReuseTimes"].(string); ok && strings.TrimSpace(v) != "" {
				out.XMux.CMaxReuseTimes = strings.TrimSpace(v)
			}
			if v, ok := f.Params["hMaxRequestTimes"].(string); ok && strings.TrimSpace(v) != "" {
				out.XMux.HMaxRequestTimes = strings.TrimSpace(v)
			}
			if v, ok := f.Params["hMaxReusableSecs"].(string); ok && strings.TrimSpace(v) != "" {
				out.XMux.HMaxReusableSecs = strings.TrimSpace(v)
			}
			out.XMux.HKeepAlivePeriod = 0
		case FeatureCategoryFragment:
			if v, ok := f.Params["mode"].(string); ok && strings.TrimSpace(v) != "" {
				out.TLSFragment.Mode = strings.ToLower(strings.TrimSpace(v))
			}
			if v, ok := f.Params["lengthRange"].(string); ok && strings.TrimSpace(v) != "" {
				out.TLSFragment.LengthRange = strings.TrimSpace(v)
			}
			if v, ok := f.Params["intervalRange"].(string); ok && strings.TrimSpace(v) != "" {
				out.TLSFragment.IntervalRange = strings.TrimSpace(v)
			}
		case FeatureCategorySNI:
			if pool := extractStringSlice(f.Params["pool"]); len(pool) > 0 {
				out.SNIPool = pool
			}
			if v, ok := f.Params["sni"].(string); ok && strings.TrimSpace(v) != "" {
				out.SNI = strings.TrimSpace(v)
			}
			if v, ok := f.Params["fingerprint"].(string); ok && strings.TrimSpace(v) != "" {
				out.Fingerprint = strings.ToLower(strings.TrimSpace(v))
			}
		case FeatureCategoryHeader:
			for hk, hv := range f.Params {
				if sv, ok := hv.(string); ok && strings.TrimSpace(hk) != "" && strings.TrimSpace(sv) != "" {
					headers[strings.TrimSpace(hk)] = strings.TrimSpace(sv)
				}
			}
		case FeatureCategoryTransport:
			if v, ok := f.Params["xhttpMode"].(string); ok && strings.TrimSpace(v) != "" {
				out.XHTTPMode = strings.TrimSpace(v)
			}
			if v, ok := f.Params["xhttpPath"].(string); ok && strings.TrimSpace(v) != "" {
				out.XHTTPPath = strings.TrimSpace(v)
			}
			if v, ok := f.Params["xhttpHost"].(string); ok && strings.TrimSpace(v) != "" {
				out.XHTTPHost = strings.TrimSpace(v)
			}
		case FeatureCategorySplit:
			out.DownloadSplit.Enabled = true
			if v, ok := f.Params["address"].(string); ok && strings.TrimSpace(v) != "" {
				out.DownloadSplit.Address = strings.TrimSpace(v)
			}
			if v, ok := f.Params["path"].(string); ok && strings.TrimSpace(v) != "" {
				out.DownloadSplit.Path = strings.TrimSpace(v)
			}
			if v, ok := f.Params["host"].(string); ok && strings.TrimSpace(v) != "" {
				out.DownloadSplit.Host = strings.TrimSpace(v)
			}
			if v, ok := f.Params["sni"].(string); ok && strings.TrimSpace(v) != "" {
				out.DownloadSplit.SNI = strings.TrimSpace(v)
			}
		}
	}
	return out, headers
}

func extractStringSlice(raw any) []string {
	switch arr := raw.(type) {
	case []string:
		out := make([]string, 0, len(arr))
		for _, s := range arr {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
		return out
	case []any:
		out := make([]string, 0, len(arr))
		for _, item := range arr {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	case string:
		out := make([]string, 0)
		for _, part := range strings.Split(arr, ",") {
			if t := strings.TrimSpace(part); t != "" {
				out = append(out, t)
			}
		}
		return out
	default:
		return nil
	}
}

func toInt64(v any) (int64, bool) {
	switch n := v.(type) {
	case int:
		return int64(n), true
	case int64:
		return n, true
	case float64:
		return int64(n), true
	default:
		return 0, false
	}
}
