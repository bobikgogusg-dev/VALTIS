package i18n

import (
	"fmt"
	"strings"
	"sync"
)

const (
	LangRU = "ru"
	LangEN = "en"
)

var (
	mu          sync.RWMutex
	currentLang = LangRU
)

var messages = map[string]map[string]string{
	LangRU: {
		"err.service_unavailable":  "Служба ValtisNext не запущена: установите её один раз от имени администратора (scripts\\install_service.ps1)",
		"err.elevation_required":   "Требуются права администратора или служба ValtisNext (LocalSystem)",
		"err.protocol_blocked":     "Протокол %s запрещён политикой провайдера",
		"err.ping_type_blocked":    "Тип пинга %s запрещён политикой провайдера",
		"err.icmp_fallback":        "ICMP требует прав администратора: выполнено переключение на TCP-handshake (порт 443)",
		"err.dns_leak_detected":    "Обнаружена утечка DNS мимо туннеля (%s): подключение остановлено (fail-closed)",
		"err.ipv6_leak_blocked":    "Незащищённый IPv6-трафик заблокирован политикой защиты от утечек",
		"err.update_bad_sig":       "Недействительная Ed25519-подпись манифеста обновления",
		"err.update_bad_hash":      "Контрольная сумма SHA-256 бинарника обновления не совпала: выполнен откат",
		"err.sub_empty":            "Подписка пуста или повреждена: сохранён предыдущий кэш",
		"err.telemetry_disabled":   "Отчёты о сбоях отключены пользователем (opt-in по умолчанию OFF)",
		"err.pool_no_healthy":      "Нет доступных серверов в пуле провайдера",
		"msg.about_title":          "VALTIS_NEXT — модульная VPN-платформа на Go + sing-box",
	},
	LangEN: {
		"err.service_unavailable":  "ValtisNext service is not running: install it once as Administrator (scripts\\install_service.ps1)",
		"err.elevation_required":   "Administrator privileges or ValtisNext (LocalSystem) service required",
		"err.protocol_blocked":     "Protocol %s is blocked by provider policy",
		"err.ping_type_blocked":    "Ping type %s is blocked by provider policy",
		"err.icmp_fallback":        "ICMP requires Administrator privileges: switched automatically to TCP handshake (port 443)",
		"err.dns_leak_detected":    "DNS leak outside tunnel detected (%s): connection aborted (fail-closed)",
		"err.ipv6_leak_blocked":    "Untunneled IPv6 traffic blocked by leak protection policy",
		"err.update_bad_sig":       "Invalid Ed25519 signature on update manifest",
		"err.update_bad_hash":      "Update binary SHA-256 mismatch: rollback completed",
		"err.sub_empty":            "Subscription is empty or corrupted: keeping previous cached servers",
		"err.telemetry_disabled":   "Crash reporting is disabled by user (opt-in default OFF)",
		"err.pool_no_healthy":      "No healthy servers available in provider pool",
		"msg.about_title":          "VALTIS_NEXT modular VPN platform powered by Go + sing-box",
	},
}

// SetLang switches active backend error localization between "ru" and "en".
func SetLang(lang string) string {
	l := normalizeLang(lang)
	mu.Lock()
	currentLang = l
	mu.Unlock()
	return l
}

// GetLang returns the currently active backend language ("ru" or "en").
func GetLang() string {
	mu.RLock()
	defer mu.RUnlock()
	return currentLang
}

// T formats a localized backend message for the currently active language.
func T(code string, args ...any) string {
	return Translate(GetLang(), code, args...)
}

// Translate formats a localized backend message for the requested language.
func Translate(lang, code string, args ...any) string {
	l := normalizeLang(lang)
	tmpl, ok := messages[l][code]
	if !ok {
		if fallback, ok2 := messages[LangEN][code]; ok2 {
			tmpl = fallback
		} else {
			return code
		}
	}
	if len(args) == 0 {
		return tmpl
	}
	return fmt.Sprintf(tmpl, args...)
}

// Errorf returns a localized error using the currently active language.
func Errorf(code string, args ...any) error {
	return fmt.Errorf("%s", T(code, args...))
}

func normalizeLang(lang string) string {
	l := strings.ToLower(strings.TrimSpace(lang))
	if strings.HasPrefix(l, "en") {
		return LangEN
	}
	return LangRU
}
