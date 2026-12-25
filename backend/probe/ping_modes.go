package probe

import "strings"

// QuickPingMode selects how batch location ping / availability checks are performed.
type QuickPingMode string

const (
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

// NormalizeQuickPingMode clamps unknown values to the recommended Cloudflare 204 real URLTest.
func NormalizeQuickPingMode(raw string) QuickPingMode {
	switch QuickPingMode(strings.ToLower(strings.TrimSpace(raw))) {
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
		return QuickModeCloudflare204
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

// PingModeCatalog returns all 8 supported ping and availability modes with honest explanations.
func PingModeCatalog() []PingModeInfo {
	return []PingModeInfo{
		{
			ID:           QuickModeCloudflare204,
			Name:         "Cloudflare 204 Real URLTest",
			ShortLabel:   "CF 204",
			TopRank:      1,
			Honest:       true,
			Recommended:  true,
			Endpoint:     "http://cp.cloudflare.com/generate_204",
			WhatItChecks: "Прогоняет реальный HTTP-запрос через сам VPN-туннель (шифрование, ключи, REALITY/XHTTP, выход в интернет) и принимает только строгий ответ HTTP 204 без редиректов.",
			Pros:         "Топ #1 по скорости и честности: глобальная сеть Anycast Cloudflare, 0 байт тела ответа, не обманывается открытым TCP-портом.",
			Cons:         "Чуть медленнее голого TCP, так как честно поднимает туннель.",
		},
		{
			ID:           QuickModeCloudflareTrace,
			Name:         "Cloudflare HTTPS Trace + Exit IP",
			ShortLabel:   "CF Trace",
			TopRank:      2,
			Honest:       true,
			Endpoint:     "https://www.cloudflare.com/cdn-cgi/trace",
			WhatItChecks: "Делает полноценный HTTPS/TLS-запрос через туннель, проверяет сертификат и возвращает датацентр Cloudflare (colo) и реальный выходной IP.",
			Pros:         "Топ #2: невозможно подделать провайдерским HTTP-редиректом или заглушкой DPI; сразу виден реальный регион выхода (FRA, AMS, HEL).",
			Cons:         "Добавляет 1 TLS-рукопожатие (+20..60 мс к цифре пинга).",
		},
		{
			ID:           QuickModeGstatic204,
			Name:         "Google gstatic 204 Real URLTest",
			ShortLabel:   "Google 204",
			TopRank:      3,
			Honest:       true,
			Endpoint:     "http://www.gstatic.com/generate_204",
			WhatItChecks: "Классический реальный URLTest из v2rayN, Clash и sing-box через туннель до инфраструктуры Google (ожидает строго HTTP 204).",
			Pros:         "Топ #3: сразу подтверждает, что выходной IP не заблокирован у Google и YouTube.",
			Cons:         "На некоторых VPS Google может отвечать дольше Cloudflare.",
		},
		{
			ID:           QuickModeDualReal,
			Name:         "Двойной честный URLTest (CF + Google)",
			ShortLabel:   "CF+Google",
			TopRank:      4,
			Honest:       true,
			Endpoint:     "Cloudflare 204 + Google gstatic 204",
			WhatItChecks: "Проверяет прохождение трафика через туннель сразу до ДВУХ независимых эндпоинтов: Cloudflare и Google. Узел считается зеленым, только если ответили оба.",
			Pros:         "Топ #4: максимальная защита от ложных срабатываний и частичных банов CDN/Google.",
			Cons:         "Выполняет 2 последовательные проверки, занимает чуть больше времени.",
		},
		{
			ID:           QuickModeCustomCF,
			Name:         "Свой Cloudflare Worker / Custom URL",
			ShortLabel:   "My CF",
			TopRank:      5,
			Honest:       true,
			Endpoint:     "Пользовательский URL (напр. https://your-ping.workers.dev/204)",
			WhatItChecks: "Проверяет туннель через ваш личный бесплатный Cloudflare Worker или выделенный эндпоинт провайдера (ожидает HTTP 200/204 без редиректов).",
			Pros:         "Топ #5: ноль общих лимитов, свой домен, не попадает под массовые фильтры публичных тест-URL. Готовый 10-строчный скрипт Worker есть в репозитории.",
			Cons:         "Требует 1 минуту на создание бесплатного воркера (если URL пуст, откатывается на Cloudflare 204).",
		},
		{
			ID:                 QuickModeAvailability,
			Name:               "Проверка доступности (Жив / Мертв)",
			ShortLabel:         "Доступность",
			TopRank:            0,
			Honest:             true,
			IsAvailabilityOnly: true,
			Endpoint:           "http://cp.cloudflare.com/generate_204 (1 проба, 1.8с)",
			WhatItChecks:       "Быстрый честный тест «работает ли локация прямо сейчас»: 1 запрос через туннель с коротким таймаутом 1.8с, без 3-кратного усреднения пинга.",
			Pros:               "В 2-3 раза быстрее полного пинга для списков из 50-150+ локаций; честно проверяет рабочий туннель и сразу помечает «Доступна» или «Не отвечает».",
			Cons:               "Не усредняет 3 пробы и не считает точный jitter (только факт работы узла).",
		},
		{
			ID:           QuickModeProtoHandshake,
			Name:         "Проверка рукопожатия протокола (TLS / Aegis)",
			ShortLabel:   "Handshake",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Прямое TLS SNI / VALTIS-Aegis рукопожатие",
			WhatItChecks: "Проверяет TCP + TLS SNI или нативное рукопожатие VALTIS-Aegis до самого сервера без запроса к внешнему HTTP-сайту.",
			Pros:         "Не зависит от доступности Cloudflare/Google и показывает чистую сетевую задержку до вашего VPS.",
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
