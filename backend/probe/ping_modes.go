package probe

import "strings"

// QuickPingMode selects how batch location ping / availability checks are performed.
type QuickPingMode string

const (
	QuickModeSmartUniversal  QuickPingMode = "smart_universal"
	QuickModeClashUnified    QuickPingMode = "clash_unified"
	QuickModeHappProxy       QuickPingMode = "happ_proxy"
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
	PingOrderFastPriority PingOrder = "fast_priority"
	PingOrderTopDown      PingOrder = "top_down"
	PingOrderBottomUp     PingOrder = "bottom_up"
	PingOrderFastestFirst PingOrder = "fastest_first"
	PingOrderInterleaved  PingOrder = "interleaved"
)

// PingLoadMode controls batch ping concurrency and pacing (from lag-free sequential blocks to full-burst all-at-once).
type PingLoadMode string

const (
	PingLoadDefault   PingLoadMode = "default"
	PingLoadBlocks    PingLoadMode = "blocks"
	PingLoadMedium    PingLoadMode = "medium"
	PingLoadAllAtOnce PingLoadMode = "all_at_once"
)

// PingLoadInfo describes a batch ping concurrency/load profile for UI and (i) tooltips.
type PingLoadInfo struct {
	ID          PingLoadMode `json:"id"`
	Name        string       `json:"name"`
	ShortLabel  string       `json:"shortLabel"`
	Description string       `json:"description"`
}

// PingModeInfo is the single-source-of-truth catalog entry rendered in Settings and (i) info buttons.
type PingModeInfo struct {
	ID                 QuickPingMode `json:"id"`
	Name               string        `json:"name"`
	ShortLabel         string        `json:"shortLabel"`
	ClientOrigin       string        `json:"clientOrigin"` // Official proxy client(s) using this method
	TopRank            int           `json:"topRank"`      // 1..5 for Top-5 honest methods, 0 otherwise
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
	case QuickModeClashUnified:
		return QuickModeClashUnified
	case QuickModeHappProxy:
		return QuickModeHappProxy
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

// NormalizePingOrder clamps unknown values to the default fast-priority order.
func NormalizePingOrder(raw string) PingOrder {
	switch PingOrder(strings.ToLower(strings.TrimSpace(raw))) {
	case PingOrderFastPriority:
		return PingOrderFastPriority
	case PingOrderTopDown:
		return PingOrderTopDown
	case PingOrderBottomUp:
		return PingOrderBottomUp
	case PingOrderFastestFirst:
		return PingOrderFastestFirst
	case PingOrderInterleaved:
		return PingOrderInterleaved
	default:
		return PingOrderFastPriority
	}
}

// NormalizePingLoadMode clamps unknown values to the default balanced mode.
func NormalizePingLoadMode(raw string) PingLoadMode {
	switch PingLoadMode(strings.ToLower(strings.TrimSpace(raw))) {
	case PingLoadBlocks:
		return PingLoadBlocks
	case PingLoadMedium:
		return PingLoadMedium
	case PingLoadAllAtOnce:
		return PingLoadAllAtOnce
	default:
		return PingLoadDefault
	}
}

// PingModeCatalog returns all 11 supported ping and availability modes with official proxy-client attribution.
func PingModeCatalog() []PingModeInfo {
	return []PingModeInfo{
		{
			ID:           QuickModeSmartUniversal,
			Name:         "Умный универсальный (VALTIS Авто)",
			ShortLabel:   "VALTIS Smart",
			ClientOrigin: "VALTIS",
			TopRank:      1,
			Honest:       true,
			Recommended:  true,
			Endpoint:     "Свой / Владелец -> Cloudflare 204 -> Google 204",
			WhatItChecks: "Прогоняет реальный запрос через VPN-туннель по умной цепочке: сначала эндпоинт владельца ключа или ваш URL (если задан), затем Cloudflare 204, и при его недоступности честно переходит на Google 204.",
			Pros:         "Топ #1 по умолчанию: работает без ложных таймаутов даже при блокировке Cloudflare на отдельных узлах, уважает кастомный URL владельца подписки.",
			Cons:         "При резервном переходе на Google 204 пинг занимает на 1-2с больше (но честно помечается как резерв).",
		},
		{
			ID:           QuickModeClashUnified,
			Name:         "Clash / Mihomo · Unified Delay (Keep-Alive)",
			ShortLabel:   "Clash Unified",
			ClientOrigin: "Clash Meta / Mihomo",
			TopRank:      2,
			Honest:       true,
			Endpoint:     "http://cp.cloudflare.com/generate_204 (2-й keep-alive запрос)",
			WhatItChecks: "Фирменный метод Clash Meta / Mihomo (`unified-delay: true`): 1-м запросом прогревает TCP/TLS/REALITY туннель, а 2-м запросом по тому же keep-alive соединению измеряет чистый RTT без шума первичного рукопожатия.",
			Pros:         "Топ #2: честное сравнение разных протоколов (VLESS Vision, XHTTP, gRPC, AnyTLS, Hysteria2) по реальной задержке в работе без перекоса на 1-й пакет.",
			Cons:         "Делает 2 HTTP-запроса внутри одного сокета (чуть дольше при массовом замере 100+ узлов).",
		},
		{
			ID:           QuickModeHappProxy,
			Name:         "Happ · Via Proxy 204",
			ShortLabel:   "Happ Proxy",
			ClientOrigin: "Happ",
			TopRank:      3,
			Honest:       true,
			Endpoint:     "http://cp.cloudflare.com/generate_204 -> Google 204",
			WhatItChecks: "Официальный метод «Via Proxy» из Happ: открывает реальный маршрут через прокси-туннель (включая TLS/REALITY/XHTTP) до HTTP 204 с резервным переходом на Google 204.",
			Pros:         "Топ #3: цифры максимально совпадают с замером «Via Proxy» в приложении Happ, проверяет полный рабочий тракт.",
			Cons:         "Включает время первичного TLS/REALITY рукопожатия (поэтому выше, чем Clash Unified Delay).",
		},
		{
			ID:           QuickModeCloudflare204,
			Name:         "Karing / sing-box · Cloudflare 204 (строгий)",
			ShortLabel:   "Karing / CF 204",
			ClientOrigin: "Karing / sing-box",
			TopRank:      4,
			Honest:       true,
			Endpoint:     "http://cp.cloudflare.com/generate_204",
			WhatItChecks: "Стандартный строгий URLTest из sing-box и Karing: реальный HTTP-запрос через VPN-туннель строго до Cloudflare 204 без подмены на другие сайты.",
			Pros:         "Топ #4: эталон скорости через Anycast Cloudflare, 0 байт тела ответа, строгий контроль доступности Cloudflare.",
			Cons:         "Если на конкретном сервере заблокирован именно Cloudflare, покажет таймаут без авто-переключения на Google.",
		},
		{
			ID:           QuickModeGstatic204,
			Name:         "v2rayN / Karing · Real Delay (Google 204)",
			ShortLabel:   "v2rayN Google",
			ClientOrigin: "v2rayN / Karing",
			TopRank:      5,
			Honest:       true,
			Endpoint:     "http://www.gstatic.com/generate_204",
			WhatItChecks: "Классический Real Delay (真连接延迟) из v2rayN и Karing: проверяет реальный проход через VPN-туннель строго до Google gstatic 204.",
			Pros:         "Топ #5: сразу показывает, открываются ли через эту локацию Google, YouTube и сервисы Android/Chrome.",
			Cons:         "Если Google не отвечает на конкретном сервере, честно вернет таймаут.",
		},
		{
			ID:           QuickModeCloudflareTrace,
			Name:         "Hiddify · CF HTTPS Trace + Exit IP",
			ShortLabel:   "Hiddify Trace",
			ClientOrigin: "Hiddify",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "https://www.cloudflare.com/cdn-cgi/trace",
			WhatItChecks: "Строгий HTTPS/TLS-запрос через туннель (как диагностика Hiddify): проверяет сертификат Cloudflare и возвращает датацентр (colo) и реальный выходной IP узла.",
			Pros:         "Невозможно подделать провайдерским HTTP-перехватом; сразу показывает реальный датацентр и выходной IP (если владелец не скрыл IP).",
			Cons:         "Включает TLS-рукопожатие до Cloudflare, поэтому на 30-70 мс выше чистого HTTP 204.",
		},
		{
			ID:           QuickModeDualReal,
			Name:         "Incy / Throne / NekoBox · Двойной URLTest",
			ShortLabel:   "Incy / Dual",
			ClientOrigin: "Incy / Throne / NekoBox",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Cloudflare 204 + Google 204 (параллельно, среднее)",
			WhatItChecks: "Одновременно запускает реальные 204-запросы через туннель к Cloudflare и Google, требует ответа от обоих и возвращает среднюю задержку (строгий стиль URLTest из Throne/NekoBox/Incy).",
			Pros:         "Подтверждает, что через локацию одновременно работают и Cloudflare, и Google без частичных блокировок.",
			Cons:         "Создает 2 параллельных HTTP-запроса и пометит узел сбойным, если недоступен хотя бы один из двух CDN.",
		},
		{
			ID:           QuickModeCustomCF,
			Name:         "Свой Cloudflare Worker / URL владельца",
			ShortLabel:   "Свой URL",
			ClientOrigin: "Кастом / Владелец",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Пользовательский URL или ping-endpoint владельца подписки",
			WhatItChecks: "Строго проверяет туннель через ваш личный бесплатный Cloudflare Worker или выделенный эндпоинт владельца ключа (ожидает HTTP 200/204 без HTML-заглушек и редиректов).",
			Pros:         "Ноль общих лимитов, свой домен, не попадает под массовые фильтры публичных тест-URL. Готовый 10-строчный скрипт Worker есть в репозитории.",
			Cons:         "Если кастомный URL недоступен, честно вернет ошибку без подмены (при пустом URL откатывается на Cloudflare 204).",
		},
		{
			ID:                 QuickModeAvailability,
			Name:               "Проверка доступности (Жив / Мертв · 2.0с)",
			ShortLabel:         "Доступность",
			ClientOrigin:       "VALTIS Fast Check",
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
			Name:         "Рукопожатие протокола (TLS / VALTIS-Aegis)",
			ShortLabel:   "Handshake",
			ClientOrigin: "TLS / VALTIS-Aegis",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Прямое TLS SNI / VALTIS-Aegis рукопожатие",
			WhatItChecks: "Проверяет TCP + TLS SNI или нативное рукопожатие VALTIS-Aegis до самого сервера без запроса к внешнему HTTP-сайту.",
			Pros:         "Не зависит от доступности Cloudflare/Google и показывает чистую сетевую задержку до самого VPS.",
			Cons:         "Не проверяет, есть ли на самом VPS выход в интернет и не забанен ли его выходной IP.",
		},
		{
			ID:           QuickModeTCPOnly,
			Name:         "Happ / v2rayN · TCP Ping (только порт, может врать)",
			ShortLabel:   "TCP порт",
			ClientOrigin: "Happ / v2rayN (TCP)",
			TopRank:      0,
			Honest:       false,
			Endpoint:     "TCP SYN -> SYN-ACK до host:port",
			WhatItChecks: "Классический TCP Ping из Happ и v2rayN: проверяет только то, что TCP-порт на сервере открыт и отвечает SYN-ACK. НЕ проверяет ключи, UUID, шифрование, REALITY и выход в сеть.",
			Pros:         "Мгновенный (< 1с на 100 узлов) и почти не расходует CPU/RAM.",
			Cons:         "Часто врет: может показать «25ms», даже если ключ просрочен, Xray упал или ТСПУ рвет трафик после рукопожатия. Используйте только для грубой проверки сети.",
		},
	}
}

// PingOrderCatalog returns all selectable batch execution orders.
func PingOrderCatalog() []PingOrderInfo {
	return []PingOrderInfo{
		{
			ID:          PingOrderFastPriority,
			Name:        "Сначала быстрые, затем остальные по очереди (по умолчанию)",
			Description: "Сначала мгновенно проверяет быстрые одиночные локации (мгновенный отклик без ожидания), а затем по приоритету до конца проверяет тяжелые авто-балансировщики и медленные узлы.",
		},
		{
			ID:          PingOrderTopDown,
			Name:        "Сверху вниз",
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

// PingLoadCatalog returns all selectable batch ping load / concurrency profiles.
func PingLoadCatalog() []PingLoadInfo {
	return []PingLoadInfo{
		{
			ID:          PingLoadDefault,
			Name:        "По умолчанию (Сбалансированный)",
			ShortLabel:  "По умолчанию",
			Description: "Стандартный баланс скорости и стабильности: до 12 потоков (6 при активном VPN), плавный поток сверху вниз.",
		},
		{
			ID:          PingLoadBlocks,
			Name:        "Поэтапно блоками (Щадящий, без лагов)",
			ShortLabel:  "Блоками",
			Description: "Проверяет локации аккуратными блоками по 4-5 штук, дожидаясь завершения каждого блока. Ноль лагов на слабом ПК, старом роутере или мобильной точке.",
		},
		{
			ID:          PingLoadMedium,
			Name:        "Средний (Ровный и стабильный)",
			ShortLabel:  "Средний",
			Description: "Умеренная нагрузка: до 6 потоков (4 при активном VPN). Хорошо подходит при нестабильном Wi-Fi или LTE, снижает риск таймаутов от перегруза канала.",
		},
		{
			ID:          PingLoadAllAtOnce,
			Name:        "Все сразу (Максимально быстро)",
			ShortLabel:  "Все сразу",
			Description: "Максимальный параллелизм (до 16 потоков, 8 при активном VPN) для быстрого интернета и мощных ПК. Проверяем весь список за считанные секунды.",
		},
	}
}
