package probe

import "strings"

// QuickPingMode selects how batch location ping / availability checks are performed.
type QuickPingMode string

const (
	QuickModeSmartUniversal  QuickPingMode = "smart_universal"
	QuickModeCloudflare204   QuickPingMode = "cloudflare_204"
	QuickModeCloudflareTrace QuickPingMode = "cloudflare_trace"
	QuickModeGstatic204      QuickPingMode = "gstatic_204"
	QuickModeDualReal        QuickPingMode = "dual_real"
	QuickModeCustomCF        QuickPingMode = "custom_cloudflare"
	QuickModeAvailability    QuickPingMode = "availability_only"
	QuickModeProtoHandshake  QuickPingMode = "protocol_handshake"
	QuickModeTCPOnly         QuickPingMode = "tcp_only"
)

// PingOrder controls the sequence in which locations are tested during batch ping.
type PingOrder string

const (
	PingOrderTopDown      PingOrder = "top_down"
	PingOrderBottomUp     PingOrder = "bottom_up"
	PingOrderFastestFirst PingOrder = "fastest_first"
	PingOrderInterleaved  PingOrder = "interleaved"
)

// PingModeInfo is the single-source-of-truth catalog entry rendered in Settings and (i) info buttons.
type PingModeInfo struct {
	ID                 QuickPingMode `json:"id"`
	Name               string        `json:"name"`
	ShortLabel         string        `json:"shortLabel"`
	TopRank            int           `json:"topRank"` // 1..5 for Top-5 honest methods, 0 otherwise
	Honest             bool          `json:"honest"`
	IsAvailabilityOnly bool          `json:"isAvailabilityOnly"`
	Recommended        bool          `json:"recommended"`
	Endpoint           string        `json:"endpoint"`
	WhatItChecks       string        `json:"whatItChecks"`
	Pros               string        `json:"pros"`
	Cons               string        `json:"cons"`
}

// PingOrderInfo describes a batch ping ordering strategy for UI and (i) tooltips.
type PingOrderInfo struct {
	ID          PingOrder `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
}

// NormalizeQuickPingMode clamps unknown values to the recommended Smart Universal URLTest.
func NormalizeQuickPingMode(raw string) QuickPingMode {
	switch QuickPingMode(strings.ToLower(strings.TrimSpace(raw))) {
	case QuickModeSmartUniversal:
		return QuickModeSmartUniversal
	case QuickModeCloudflare204:
		return QuickModeCloudflare204
	case QuickModeCloudflareTrace:
		return QuickModeCloudflareTrace
	case QuickModeGstatic204:
		return QuickModeGstatic204
	case QuickModeDualReal:
		return QuickModeDualReal
	case QuickModeCustomCF:
		return QuickModeCustomCF
	case QuickModeAvailability:
		return QuickModeAvailability
	case QuickModeProtoHandshake:
		return QuickModeProtoHandshake
	case QuickModeTCPOnly:
		return QuickModeTCPOnly
	default:
		return QuickModeSmartUniversal
	}
}

// NormalizePingOrder clamps unknown values to the default top-to-bottom order.
func NormalizePingOrder(raw string) PingOrder {
	switch PingOrder(strings.ToLower(strings.TrimSpace(raw))) {
	case PingOrderTopDown:
		return PingOrderTopDown
	case PingOrderBottomUp:
		return PingOrderBottomUp
	case PingOrderFastestFirst:
		return PingOrderFastestFirst
	case PingOrderInterleaved:
		return PingOrderInterleaved
	default:
		return PingOrderTopDown
	}
}

// PingModeCatalog returns all 9 supported ping and availability modes with honest explanations.
func PingModeCatalog() []PingModeInfo {
	return []PingModeInfo{
		{
			ID:           QuickModeSmartUniversal,
			Name:         "Умный универсальный (Авто-режим)",
			ShortLabel:   "Умный авто",
			TopRank:      1,
			Honest:       true,
			Recommended:  true,
			Endpoint:     "Свой / Владелец -> Cloudflare 204 -> Google 204",
			WhatItChecks: "Прогоняет реальный запрос через VPN-туннель по умной цепочке: сначала эндпоинт владельца ключа или ваш URL (если задан), затем Cloudflare 204, и при его недоступности честно переходит на Google 204 с пометкой резервного узла.",
			Pros:         "Топ #1 по умолчанию: работает без ложных таймаутов даже при блокировке Cloudflare на отдельных узлах, уважает кастомный URL владельца подписки и не обманывается открытым TCP-портом.",
			Cons:         "При резервном переходе на Google 204 пинг занимает на 1-2с больше (но честно помечается как резерв).",
		},
		{
			ID:           QuickModeCloudflare204,
			Name:         "Cloudflare 204 (строгий URLTest)",
			ShortLabel:   "CF 204",
			TopRank:      2,
			Honest:       true,
			Endpoint:     "http://cp.cloudflare.com/generate_204",
			WhatItChecks: "Прогоняет реальный HTTP-запрос через VPN-туннель строго до Cloudflare 204 без подмены на другие сайты. Принимает только чистый HTTP 204 без редиректов.",
			Pros:         "Топ #2: эталон скорости и честности через Anycast Cloudflare, 0 байт тела ответа, строгий контроль доступности Cloudflare.",
			Cons:         "Если на конкретном сервере заблокирован именно Cloudflare, покажет таймаут без авто-переключения на Google.",
		},
		{
			ID:           QuickModeCloudflareTrace,
			Name:         "Cloudflare HTTPS Trace + Exit IP",
			ShortLabel:   "CF Trace",
			TopRank:      3,
			Honest:       true,
			Endpoint:     "https://www.cloudflare.com/cdn-cgi/trace",
			WhatItChecks: "Делает строгий HTTPS/TLS-запрос через туннель, проверяет сертификат Cloudflare и возвращает датацентр (colo) и реальный выходной IP узла.",
			Pros:         "Топ #3: невозможно подделать провайдерским HTTP-перехватом; сразу показывает реальный датацентр и выходной IP (если владелец не скрыл IP).",
			Cons:         "Включает TLS-рукопожатие до Cloudflare, поэтому на 30-70 мс выше чистого HTTP 204.",
		},
		{
			ID:           QuickModeGstatic204,
			Name:         "Google gstatic 204 (строгий)",
			ShortLabel:   "Google 204",
			TopRank:      4,
			Honest:       true,
			Endpoint:     "http://www.gstatic.com/generate_204",
			WhatItChecks: "Проверяет реальный проход через VPN-туннель строго до инфраструктуры Google (стандарт Android/Chromium connectivity check) без подмены на Cloudflare.",
			Pros:         "Топ #4: идеально показывает, открываются ли через эту локацию Google, YouTube и Play-сервисы.",
			Cons:         "Если Google не отвечает на конкретном сервере, честно вернет таймаут.",
		},
		{
			ID:           QuickModeDualReal,
			Name:         "Двойная проверка (Cloudflare + Google)",
			ShortLabel:   "CF + Google",
			TopRank:      5,
			Honest:       true,
			Endpoint:     "Cloudflare 204 + Google 204 (параллельно)",
			WhatItChecks: "Одновременно запускает реальные 204-запросы через туннель к Cloudflare и Google и берет более быстрый живой ответ, не удваивая время ожидания.",
			Pros:         "Топ #5: максимальная надежность и честная скорость, защищает от частичной блокировки одного из CDN.",
			Cons:         "Создает 2 параллельных HTTP-запроса на каждую локацию.",
		},
		{
			ID:           QuickModeCustomCF,
			Name:         "Свой Cloudflare Worker / URL владельца",
			ShortLabel:   "Свой URL",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Пользовательский URL или ping-endpoint владельца подписки",
			WhatItChecks: "Строго проверяет туннель через ваш личный бесплатный Cloudflare Worker или выделенный эндпоинт владельца ключа (ожидает HTTP 200/204 без HTML-заглушек и редиректов).",
			Pros:         "Ноль общих лимитов, свой домен, не попадает под массовые фильтры публичных тест-URL. Готовый 10-строчный скрипт Worker есть в репозитории.",
			Cons:         "Если кастомный URL недоступен, честно вернет ошибку без подмены (при пустом URL откатывается на Cloudflare 204).",
		},
		{
			ID:                 QuickModeAvailability,
			Name:               "Проверка доступности (Жив / Мертв)",
			ShortLabel:         "Доступность",
			TopRank:            0,
			Honest:             true,
			IsAvailabilityOnly: true,
			Endpoint:           "Cloudflare 204 -> Google 204 (1 проба, 2.0с)",
			WhatItChecks:       "Быстрый честный тест работы локации прямо сейчас: 1 запрос через туннель с коротким таймаутом 2.0с и резервом на Google 204.",
			Pros:               "В 2-3 раза быстрее полного пинга для списков из 50-150+ локаций; честно проверяет рабочий туннель и сразу помечает «Доступна» или «Не отвечает».",
			Cons:               "Не усредняет несколько проб и не считает точный jitter (только факт работы узла).",
		},
		{
			ID:           QuickModeProtoHandshake,
			Name:         "Проверка рукопожатия протокола (TLS / Aegis)",
			ShortLabel:   "Handshake",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Прямое TLS SNI / VALTIS-Aegis рукопожатие",
			WhatItChecks: "Проверяет TCP + TLS SNI или нативное рукопожатие VALTIS-Aegis до самого сервера без запроса к внешнему HTTP-сайту.",
			Pros:         "Не зависит от доступности Cloudflare/Google и показывает чистую сетевую задержку до самого VPS.",
			Cons:         "Не проверяет, есть ли на самом VPS выход в интернет и не забанен ли его выходной IP.",
		},
		{
			ID:           QuickModeTCPOnly,
			Name:         "TCP Ping (только порт, может врать)",
			ShortLabel:   "TCP порт",
			TopRank:      0,
			Honest:       false,
			Endpoint:     "TCP SYN -> SYN-ACK до host:port",
			WhatItChecks: "Проверяет только то, что TCP-порт на сервере открыт и отвечает SYN-ACK. НЕ проверяет ключи, UUID, шифрование, REALITY и выход в сеть.",
			Pros:         "Мгновенный (< 1с на 100 узлов) и почти не расходует CPU/RAM.",
			Cons:         "Часто врет: может показать «25ms», даже если ключ просрочен, Xray упал или ТСПУ рвет трафик после рукопожатия. Используйте только для грубой проверки сети.",
		},
	}
}

// PingOrderCatalog returns all selectable batch execution orders.
func PingOrderCatalog() []PingOrderInfo {
	return []PingOrderInfo{
		{
			ID:          PingOrderTopDown,
			Name:        "Сверху вниз (по умолчанию)",
			Description: "Проверяет локации строго по порядку сверху вниз, как они отображаются в вашем списке.",
		},
		{
			ID:          PingOrderBottomUp,
			Name:        "Снизу вверх",
			Description: "Начинает проверку с нижних локаций списка и идет вверх.",
		},
		{
			ID:          PingOrderFastestFirst,
			Name:        "Сначала быстрые",
			Description: "Сначала перепроверяет ранее рабочие и быстрые локации, затем непроверенные и мертвые.",
		},
		{
			ID:          PingOrderInterleaved,
			Name:        "Чередование серверов (анти-флуд)",
			Description: "Чередует разные IP-адреса, чтобы не нагружать общий мост несколькими пробами подряд.",
		},
	}
}
