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

// NormalizeQuickPingMode clamps unknown values to the default Clash Unified Delay (#2).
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
		return QuickModeClashUnified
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
			ID:           QuickModeClashUnified,
			Name:         "Clash / Mihomo · Unified Delay (по умолчанию)",
			ShortLabel:   "Clash Unified",
			ClientOrigin: "Clash Meta / Mihomo",
			TopRank:      2,
			Honest:       true,
			Recommended:  true,
			Endpoint:     "Cloudflare 204 -> Google 204 (2-й keep-alive запрос)",
			WhatItChecks: "Режим по умолчанию (Топ #2, как `unified-delay: true` в Clash Meta / Mihomo): 1-м запросом прогревает TCP/TLS/REALITY туннель, а 2-м запросом по тому же keep-alive сокету (с проверкой повторного использования) измеряет реальную рабочую HTTP-задержку.",
			Pros:         "Топ #2 (по умолчанию): честное сравнение разных протоколов (VLESS Vision, XHTTP, gRPC, AnyTLS, Hysteria2) без завышения на холодное рукопожатие, с резервом на Google 204.",
			Cons:         "Выполняет 2 HTTP-запроса внутри одного сокета; если сервер закрыл keep-alive, честно помечается как холодный замер.",
		},
		{
			ID:           QuickModeSmartUniversal,
			Name:         "VALTIS Smart 2.0 (прогретый keep-alive + резерв)",
			ShortLabel:   "VALTIS Smart",
			ClientOrigin: "VALTIS",
			TopRank:      1,
			Honest:       true,
			Recommended:  false,
			Endpoint:     "Свой / Владелец -> Cloudflare 204 -> Google 204 (прогретый 2-й запрос)",
			WhatItChecks: "Переработанный адаптивный метод VALTIS: сначала прогревает туннель 1-м запросом (запоминая время подключения отдельно), а основной пинг измеряет 2-м запросом по тому же прогретому соединению с быстрым резервом на Google 204.",
			Pros:         "Топ #1 (переработан): больше не завышает задержку на холодный TLS/XHTTP, уважает URL владельца/пользователя и автоматически переходит на резерв при сбое одного сайта.",
			Cons:         "При резервном переходе на Google 204 занимает чуть больше общего времени, но честно показывает реальный источник ответа.",
		},
		{
			ID:           QuickModeHappProxy,
			Name:         "Happ · Via Proxy 204 (холодный полный запрос)",
			ShortLabel:   "Happ Proxy",
			ClientOrigin: "Happ",
			TopRank:      3,
			Honest:       true,
			Endpoint:     "http://cp.cloudflare.com/generate_204 -> Google 204",
			WhatItChecks: "Полный холодный HTTP 204 запрос через прокси-туннель (включает TCP/TLS/REALITY/XHTTP установку соединения и ответ сайта) с резервом на Google 204.",
			Pros:         "Топ #3: показывает полное время первого отклика (cold connect + HTTP 204) с явной пометкой источника при переходе на резерв.",
			Cons:         "Включает время первичного рукопожатия, поэтому цифры выше, чем в прогретых режимах Clash #2 и VALTIS Smart 2.0.",
		},
		{
			ID:           QuickModeCloudflare204,
			Name:         "Karing / sing-box · Cloudflare 204 (строгий)",
			ShortLabel:   "Karing / CF 204",
			ClientOrigin: "Karing / sing-box",
			TopRank:      4,
			Honest:       true,
			Endpoint:     "http://cp.cloudflare.com/generate_204",
			WhatItChecks: "Строгий URLTest из sing-box и Karing: реальный HTTP-запрос через VPN-туннель строго до Cloudflare 204 без подмены на другие сайты.",
			Pros:         "Топ #4: чистый контроль доступности Cloudflare 204 с нулевым телом ответа.",
			Cons:         "Если на конкретном узле фильтруется Cloudflare, честно вернет ошибку или таймаут без авто-переключения на Google.",
		},
		{
			ID:           QuickModeGstatic204,
			Name:         "v2rayN / Karing · Real Delay (Google 204)",
			ShortLabel:   "v2rayN Google",
			ClientOrigin: "v2rayN / Karing",
			TopRank:      5,
			Honest:       true,
			Endpoint:     "http://www.gstatic.com/generate_204",
			WhatItChecks: "Классический Real Delay из v2rayN и Karing: проверяет реальный проход через VPN-туннель строго до Google gstatic 204.",
			Pros:         "Топ #5: показывает доступность и задержку базового Google 204 через конкретную локацию.",
			Cons:         "Проверяет только gstatic 204; при сбое Google честно вернет ошибку без подмены.",
		},
		{
			ID:           QuickModeCloudflareTrace,
			Name:         "Hiddify · CF HTTPS Trace + Exit IP",
			ShortLabel:   "Hiddify Trace",
			ClientOrigin: "Hiddify",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "https://www.cloudflare.com/cdn-cgi/trace",
			WhatItChecks: "Строгий HTTPS/TLS-запрос через туннель (как диагностика Hiddify): проверяет сертификат Cloudflare и возвращает датацентр (colo) и выходной IP узла.",
			Pros:         "Невозможно подделать провайдерским HTTP-перехватом; показывает реальный датацентр POP и выходной IP (если IP не скрыт владельцем).",
			Cons:         "Включает полное TLS-рукопожатие до Cloudflare, поэтому задержка выше чистого HTTP 204.",
		},
		{
			ID:           QuickModeDualReal,
			Name:         "Incy / Throne / NekoBox · Двойной URLTest",
			ShortLabel:   "Incy / Dual",
			ClientOrigin: "Incy / Throne / NekoBox",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Cloudflare 204 + Google 204 (параллельно, среднее)",
			WhatItChecks: "Одновременно запускает реальные 204-запросы через туннель к Cloudflare и Google, требует ответа от обоих и возвращает среднюю задержку (при ответе только одного честно сообщает об этом).",
			Pros:         "Подтверждает одновременную доступность Cloudflare и Google без частичных блокировок.",
			Cons:         "Создает 2 параллельных запроса и помечает частичный отказ, если один из двух CDN не ответил.",
		},
		{
			ID:           QuickModeCustomCF,
			Name:         "Свой Cloudflare Worker / HTTPS URL",
			ShortLabel:   "Свой URL",
			ClientOrigin: "Кастом / Владелец",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Ваш HTTPS URL (или ping-endpoint владельца подписки)",
			WhatItChecks: "Строго проверяет туннель через ваш личный HTTPS URL / Cloudflare Worker (ожидает HTTP 204 или не-HTML 200 без редиректов, показывает точный HTTP-код и X-Valtis-Colo).",
			Pros:         "Собственный домен, прогретый keep-alive замер и точная диагностика HTTP-кодов без тихой подмены на Cloudflare 204.",
			Cons:         "Требует указанного публичного https:// URL (готовый скрипт лежит в server/cloudflare-worker-ping/worker.js).",
		},
		{
			ID:                 QuickModeAvailability,
			Name:               "Проверка доступности (Жив / Мертв · 3.5с)",
			ShortLabel:         "Доступность",
			ClientOrigin:       "VALTIS Fast Check",
			TopRank:            0,
			Honest:             true,
			IsAvailabilityOnly: true,
			Endpoint:           "Владелец/Свой -> Cloudflare 204 -> Google 204 (3.5с, не затирает пинг)",
			WhatItChecks:       "Быстрая честная проверка работоспособности локации прямо сейчас с таймаутом 3.5с и параллельным резервом на Google 204. Не затирает ранее измеренный пинг.",
			Pros:               "Успевает проверить холодные XHTTP и Авто-балансировщики без ложных Н/Д, отделяет ошибки DNS/таймаут от реально неработающих узлов.",
			Cons:               "Проверяет факт работы канала без усреднения нескольких проб и расчета jitter.",
		},
		{
			ID:           QuickModeProtoHandshake,
			Name:         "Рукопожатие до сервера (TLS / QUIC / Aegis)",
			ShortLabel:   "Handshake",
			ClientOrigin: "TLS / QUIC / Aegis",
			TopRank:      0,
			Honest:       true,
			Endpoint:     "Прямое TLS / UDP / VALTIS-Aegis рукопожатие до узла",
			WhatItChecks: "Проверяет прямое сетевое рукопожатие до самого VPS без запроса к внешнему HTTP-сайту (для VLESS/Trojan/VMess проверяет TLS, для HY2/TUIC проверяет UDP-ответ, но не выход в интернет).",
			Pros:         "Не зависит от доступности Cloudflare/Google и показывает чистую сетевую задержку до VPS.",
			Cons:         "Не проверяет UUID/авторизацию ключа и наличие выхода в интернет на самом сервере.",
		},
		{
			ID:           QuickModeTCPOnly,
			Name:         "Happ / v2rayN · TCP Ping (только порт, может врать)",
			ShortLabel:   "TCP порт",
			ClientOrigin: "Happ / v2rayN (TCP)",
			TopRank:      0,
			Honest:       false,
			Endpoint:     "TCP SYN -> SYN-ACK до host:port",
			WhatItChecks: "Классический TCP Ping из Happ и v2rayN: проверяет только то, что TCP-порт открыт и отвечает SYN-ACK. НЕ проверяет ключи, UUID, шифрование, REALITY и выход в сеть.",
			Pros:         "Мгновенный (< 1с на 100 узлов) и почти не расходует CPU/RAM.",
			Cons:         "Часто врет: может показать «25ms», даже если ключ просрочен, Xray упал или ТСПУ рвет трафик после рукопожатия. Не засчитывается в #Работают.",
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
