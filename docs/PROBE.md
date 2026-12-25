# VALTIS v1.2.0 Ping & Availability Engine (8 Modes + Configurable Order)

## 1. Честная проверка без обмана: почему не TCP по умолчанию

Многие прокси-клиенты по умолчанию измеряют только TCP SYN-ACK (время до открытия порта). При работе DPI/ТСПУ это часто обманывает: порт 443 открывается за 20-40 мс, но при TLS-рукопожатии или после первых 16 КБ соединение режется.

В **VALTIS v1.2.0** движок пинга (`backend/probe/ping_modes.go`, `backend/core/urltest.go`, `backend/core/xray_batch_probe.go`) поддерживает **8 режимов** (из них **Топ-5 честных сквозных тестов**, отдельный сверхбыстрый режим **«Доступность»**, протокольное рукопожатие и явно помеченный режим TCP) + **настраиваемый порядок проверки** (по умолчанию строго сверху вниз).

## 2. Все 8 режимов проверки

| # | Код режима | Название | Что проверяет | Статус |
|---|---|---|---|---|
| **Топ #1 (По умолч.)** | `cloudflare_204` | **Cloudflare 204 (URLTest)** | Полный HTTP `GET http://cp.cloudflare.com/generate_204` сквозь зашифрованный туннель; строгий код `2xx`, без редиректов | Честный |
| **Топ #2** | `cloudflare_trace` | **Cloudflare Trace + POP** | Полный HTTPS `GET https://www.cloudflare.com/cdn-cgi/trace` сквозь туннель; проверяет реальный HTTPS и извлекает узел выхода Cloudflare (`colo=FRA`, `AMS`, `HEL` и т.д.) | Честный |
| **Топ #3** | `gstatic_204` | **Google gstatic 204** | Полный HTTP `GET http://www.gstatic.com/generate_204` сквозь туннель; альтернатива Cloudflare с тем же строгим `2xx` | Честный |
| **Топ #4** | `dual_real` | **Двойная проверка (CF + Google)** | Требует успешный ответ и от Cloudflare 204, и от Google gstatic 204; максимальная защита от ложных срабатываний | Честный |
| **Топ #5** | `custom_cloudflare` | **Свой Cloudflare Worker** | Проверяет ваш собственный URL (`https://*.workers.dev/204` или `/trace`), бесплатный лимит 100 000 запросов/день, шаблон в [`server/cloudflare-worker-ping/worker.js`](../server/cloudflare-worker-ping/worker.js) | Честный |
| **Быстрый** | `availability_only` | **Только доступность (Жив / Мертв)** | 1 легкий запрос сквозь туннель с жестким таймаутом `1.8s`; возвращает `Доступна (OK)` или `Недоступна` без замера точных миллисекунд | Честный |
| **Транспорт** | `protocol_handshake` | **Рукопожатие протокола / TLS** | Прямое TLS/REALITY или VALTIS-Aegis рукопожатие с сервером (без внешнего HTTP-сайта) | Частичный |
| **Осторожно** | `tcp_only` | **Только TCP порт (Может врать)** | Только открытие TCP-порта (`host:port`); не проверяет TLS, ключи и выход в интернет, помечен предупреждением в UI | Может врать |

В UI у каждого режима есть индивидуальная кнопка **`(i)`** с объяснением: что проверяет, плюсы, минусы и точный endpoint.

## 3. Порядок проверки локаций (`PingOrder`)

Настраивается в **Настройки -> Пинг и пробы** и сохраняется в зашифрованном DPAPI-хранилище:

1. `top_down` (**По умолчанию**): строго **сверху вниз** в том порядке, как локации расположены в списке пользователя.
2. `bottom_up`: снизу вверх.
3. `fastest_first`: сначала локации с лучшей последней известной задержкой.
4. `interleaved`: чередование разных IP-хостов для максимального параллельного распределения нагрузки.

## 4. Оптимизация скорости XHTTP (Shared Batch Xray Prober)

В `v1.2.0` добавлен `backend/core/xray_batch_probe.go`:
- До **16 уникальных XHTTP-профилей** объединяются в **один** локальный процесс `xray.exe` с 16 аутентифицированными loopback SOCKS5-инбаундами и индивидуальным `routing.rules`.
- Если в пачке есть битый URI, он изолируется и уходит на поштучный fallback, не ломая остальные узлы.
- После завершения батча вызывается `debug.FreeOSMemory()`, чтобы освободить временную память Windows.

## 5. Full Probe, Speed Test и отмена

- **Full Probe (клик по пингу локации):** потоковая 4-слойная диагностика (`TCP -> TLS -> Protocol -> опциональный ICMP`) со стримингом `probe:partial`.
- **Speed Test:** запускается строго вручную по кнопке в модальном окне, скачивает 100 КБ сквозь протокол и показывает Mbps.
- **Мгновенная отмена (`Cancel`):** отменяет все текущие пробы через `context.CancelFunc`, отменённые узлы получают статус `unknown`.

## 6. Wails v3 API (`CoreService`)

- `GetPingModeCatalog() []probe.PingModeInfo`
- `GetPingOrderCatalog() []probe.PingOrderInfo`
- `StartQuickPingAll(force bool) ProbeProgress`
- `StartQuickPingWithMode(modeRaw string, force bool, runToken string) ProbeProgress`
- `CancelQuickPing() bool`
- `StartFullProbe(profileID string, force bool) error`
- `RunSpeedTest(profileID string) (probe.LayerResult, error)`
- `GetProbeSettings() / UpdateProbeSettings(cfg)`
