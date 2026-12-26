# VALTIS Changelog

Every release has its own unique title, bug-fix breakdown, and usage guide. GitHub Releases automatically pull the matching section from this file.

## [v1.5.0] - 2026-12-26 | Client Ping Modes (Clash/Happ/Karing/v2rayN), Custom Protocol Filters, Refresh Diff, Presets & Startup Auto-Tasks

### Что нового / What's New
- **Методы теста пинга популярных прокси-клиентов (с маркировкой в списке и `(i)`):**
  - **Clash Meta / Mihomo · Unified Delay (Топ #2):** 2-ступенчатый keep-alive прогрев (`unified-delay: true`), измеряющий чистый RTT 2-го запроса без искажения от первичного TCP/TLS рукопожатия.
  - **Happ · Via Proxy 204 (Топ #3):** реальный HTTP 204 через активный туннель с резервом Google 204.
  - Четкая маркировка клиентов у всех 11 режимов: `VALTIS Smart`, `Clash / Mihomo`, `Happ`, `Karing / sing-box`, `v2rayN / Karing`, `Hiddify (CF Trace)`, `Incy / Throne / NekoBox (Dual)`, `Свой URL`, `Доступность 2.0с`, `Handshake`, `Happ/v2rayN TCP`.
- **Настраиваемая панель фильтров протоколов и транспортов (`VLESS`, `XHTTP`, `Vision`, `gRPC`, `WS`, `HTTPUpgrade`, `ML-KEM`, `JSON / Auto`, `Trojan`, ...):**
  - По умолчанию упорядочена от `VLESS` до конца списка; кнопка **«Фильтры»** открывает редактор, где можно менять порядок (`↑`/`↓`), скрывать, переименовывать, добавлять свои фильтры и сбрасывать к стандартным (сохраняется в DPAPI).
- **Отчет об изменениях при обновлении подписки + возврат «как в ключе»:**
  - После обновления подписки в ее шапке появляется сворачиваемая плашка: сколько локаций добавлено (`+N`), сколько убрано (`-M`), какие именно (по клику «подробнее»), и сколько ваших правок (переименований и иконок) сохранено.
  - Кнопка **«Вернуть как в ключе»** (в плашке и в ПКМ-меню подписки) с подтверждением сбрасывает пользовательские имена, иконки, стили и теги обратно к оригиналу из ключа.
- **Сохраняемые пресеты настроек и кастомизации (до 10 штук, с защитой запретов владельца):**
  - В **Настройки -> Кастомизация -> Мои сохраненные пресеты** можно сохранять именованные профили (оформление, карта 2D/3D, фильтры, срок действия, пинг, маршрутизация, DNS, автозапуск, ТСПУ) и применять их глобально или к конкретной подписке. Заблокированные владельцем ключа параметры жестко пропускаются с честным отчетом.
- **Полное сохранение UI и автозадачи при старте (как в других прокси-клиентах):**
  - Режим карты **2D / 3D** и ее свернутость теперь сохраняются в защищенном DPAPI-хранилище (не сбрасываются при переключении вкладок и перезапуске).
  - В **Настройки -> Автоматизация** (с мгновенным автосохранением каждого тумблера): **Запускать вместе с ОС**, **Запускать свернутым в трей**, **Обновлять подписки при открытии**, **Авто-тест пинга при открытии**, **Авто-тест пинга после обновления ключа**, **Фоновое автообновление при вкл. VPN** и **Автоподключение**.

### Исправления / Bug Fixes
- **Автомиграция старых XHTTP-профилей в `state.dat`:** при запуске `v1.5.0` автоматически чинит сохраненные до `1.4.4` XHTTP-локации (`httpupgrade` -> `xhttp`), чтобы сразу корректно отображалось `VLESS · Reality · XHTTP · Xray` даже без ручного обновления подписки.
- **Умные прокси-хештеги локаций** (`#Авто`, `#Игры`, `#YouTube`, `#AI`, `#LTE`, `#РУ-Мост`, `#Прямой`, `#VIP`, `#Работают`) с живым счетчиком и 20 прокси-хештегов репозитория на GitHub.

---

## [v1.4.5] - 2026-12-26 | Smart Proxy-Client Hashtags & All-OS Release

### Что нового / What's New
- **Умные хештеги локаций как в топовых прокси-клиентах:** убраны мертвые пустые кнопки `#VIP #Игры #4K #AI`. Теперь панель хештегов автоматически анализирует реальные локации, теги подписок, инлайн `#теги` в названиях и статус пинга, показывая только актуальные категории с живым счетчиком (`#Авто`, `#Игры`, `#YouTube`, `#AI`, `#LTE`, `#РУ-Мост`, `#Прямой`, `#VIP`, `#Работают`) и цветовой кодировкой. В редакторе локации обновлен набор пресетов (`Авто`, `Игры`, `YouTube`, `AI`, `LTE`, `РУ-Мост`, `VIP`, `4K`, `Работа`, `Резерв`), а поиск поддерживает ввод `#тег`.
- **Прокси-хештеги репозитория на GitHub:** обновлены все 20 тем (`topics`) репозитория под стандарт прокси-клиентов (`vpn-client`, `proxy-client`, `v2ray`, `sing-box`, `xray-core`, `vless`, `xhttp`, `reality`, `anytls`, `trojan`, `shadowsocks`, `hysteria2`, `wireguard`, `anti-dpi`, `privacy`, `windows`, `linux`, `macos`, `cross-platform`, `vpn`).

### Исправления / Bug Fixes
- **Точный бюджет таймаута при активном внешнем VPN (Happ TUN):** сохраняется явный короткий таймаут при вызовах тестов/режимов и пропускается лишний повтор на заблокированном физическом интерфейсе перед 2-м проходом через системный маршрут.
- **Ускоренная сборка macOS в CI:** перевод джобы `build-macos` на `macos-14` устраняет 15-минутное ожидание в очереди раннеров GitHub.

### Включает все изменения v1.4.4
- Срок действия подписки в шапке (с кастомизацией формата, стиля, префикса и порога), свои PNG/WebP/SVG иконки для подписок и локаций, кастомные списки маршрутизации (GitHub / HTTPS / `happ://routing/onadd/...` / `.srs` / JSON / домены), точный бейдж `XHTTP` вместо `HTTPUpgrade`, дедупликация локаций и строгий `Автовыбор` внутри активной подписки без авто-LTE.

---

## [v1.4.4] - 2026-12-26 | Subscription Expiry, Custom PNG Icons, Custom Routing & VPN-ON Ping Fix

### Что нового / What's New
- **Срок действия ключа в шапке подписки (кастомизируемый):** рядом с названием каждой подписки теперь отображается срок действия (`до ДД.ММ.ГГГГ · N дн.`, `Бессрочный ∞` или `Истёк`) с цветовой индикацией (зеленый, желтый при остатке `<= N` дней, красный при `<= 2` дней). Формат (`Дата + дни`, `Только дни`, `Только дата`, `Таймер дн./ч.`, `Скрыть`), стиль плашки (`Бейдж`, `Капсула`, `Текст`), префикс и порог предупреждения настраиваются в **Настройки -> Кастомизация -> Срок действия ключа**, а также индивидуально на каждой подписке кликом по бейджу или через ПКМ.
- **Свои PNG / WebP / JPG / SVG / ICO иконки для подписок и локаций:** клик по иконке подписки в шапке (или ПКМ -> «Сменить иконку») открывает выбор PNG (с сохранением прозрачности), WebP, JPG, SVG, флагов и пресетов. Иконки валидируются (защита от SVG-скриптов и удаленных трекинговых ссылок) и сохраняются после обновлений подписки и перезапуска.
- **Свои списки маршрутизации (GitHub, HTTPS, Happ, `.srs`, JSON, домены):** в **Настройки -> Маршрутизация -> Свои списки маршрутизации** добавлена загрузка правил по ссылкам GitHub (включая `github.com/.../blob/...` с автоконвертацией в raw), любым HTTPS-URL (`.srs`, sing-box JSON, Clash/AdGuard/AntiFilter `.txt`/`.list`), ссылкам `happ://routing/onadd/...` (также работают при прямой вставке в **+ Ключ** / **Из буфера**) и заголовкам подписки (`routing` / `profile-routing-url`). Добавлены готовые 1-click пресеты GitHub (Netflix, Spotify, Instagram/Meta, Claude/Anthropic, Steam Direct, AntiFilter RU) и локальное кэширование для работы оффлайн.
- **Уникальные заголовки и описания релизов на GitHub:** релизный CI теперь автоматически собирает заголовок и подробное описание каждой версии из `CHANGELOG.md` вместо повторяющегося шаблона.

### Исправления / Bug Fixes
- **Точное отображение протокола `XHTTP` вместо ложного `HTTPUpgrade`:** исправлен парсер `parseVLESSURI`, который ранее записывал `transport.type = "httpupgrade"` для узлов `type=xhttp`/`splithttp`. Теперь даже при `hide-server-ip: 1` (когда `rawUri` скрыт владельцем) узлы честно отображаются как `VLESS · Reality · XHTTP · Xray`.
- **Устранено дублирование локаций при импорте и обновлении подписки:** добавлена точная дедупликация в `ParseSubscriptionWithStats` и `replaceSubscriptionProfiles`, а при обновлении по совпадению URL сохраняется исходный `SubID`, исключая удвоение списка локаций.
- **Устранены ложные «Таймаут замера» при включенном VPN (своем или внешнем вроде Happ):** увеличен бюджет замера при активном VPN (`6000ms`), ограничена параллельность (`6` для sing-box, `5` для Xray) чтобы не перегружать туннель, добавлен 1 чистый повтор после паузы `150ms` на транзиентный таймаут, а при активном внешнем TUN (например, `happ-xray`) добавлен автоматический второй проход через системный маршрут (`auto_detect_interface: false`) для узлов, которые провайдер блокирует напрямую.
- **Автовыбор строго внутри активной подписки и без авто-LTE:** `Автовыбор` и `Auto-Switch` больше никогда не перескакивают на локации другого ключа/подписки и не включают автоматически `LTE` / `Мобильные` / `Белые списки` локации (LTE расходуется только при явном ручном выборе пользователя).
- **Актуальный User-Agent и заголовок окна:** обновлен дефолтный UA (`Valtis/1.4.4`) и заголовок окна при смене профиля клиента (`client_identity.go`, убран устаревший суффикс `1.1`).

### Где и как настроить / Where to Find It
- **Срок действия подписки:** клик по бейджу даты в шапке подписки (быстрое переключение формата) или **Настройки -> Кастомизация -> Срок действия ключа**.
- **Свои иконки (PNG/SVG):** клик по иконке слева от названия подписки (или по флагу локации), либо ПКМ -> «Сменить иконку».
- **Кастомная маршрутизация (GitHub / Happ / `.srs`):** **Настройки -> Маршрутизация -> Свои списки маршрутизации**, либо вставьте ссылку `happ://routing/onadd/...` прямо в **+ Ключ**.

---

## [v1.4.3] - 2026-12-26 | Native AUTO & LTE-AUTO Xray JSON Balancers + 3-Language Protocol Guides

### Highlights
- **Native AUTO & LTE-AUTO Xray JSON Balancers:** full support for Happ/INCY JSON arrays (`balancers`, `burstObservatory`, `leastLoad`), `trojan://...?type=xhttp`, and hardened loopback `Xray-core` sidecar execution (`allowInsecure=false`, strict `masterKeyLog`/SSRF/direct-route stripping, `xmux` sanitization, `hide-server-ip` redaction).
- **3-Language Documentation (EN / RU / 中文):** complete user guides and step-by-step instructions for `VALTIS-Aegis`, XHTTP, AnyTLS, AUTO JSON balancers, Smart UA Router, and single-port `:443` deployment.
- **macOS Packaging Reliability:** explicit DMG volume sizing and 4-attempt `hdiutil` retry loop.

---

## [v1.4.2] - 2026-12-26 | Security & Concurrency Hardening (gpt-6.3-astra xhigh Audit)

### Highlights
- **Aegis Autopilot & Tunnel Hardening:** fail-closed loopback wave autopilot probes, atomic gear shift CAS rollback, fail-closed provider policy revocation, and authenticated Windows TProxy mixed inbound.
- **Cross-OS Verification:** full `go test` and `go vet` validation across Windows, Linux, and macOS targets.

---

## [v1.4.0] - 2026-12-25 | Ping 2.0, Per-Subscription Isolation, Custom Sounds & Beginner Guide

### Highlights
- **Ping 2.0:** 9 honest measurement modes (`smart_universal` Top #1 default), spike detection & auto-recheck, custom per-subscription ping mode and endpoints.
- **Per-Subscription Isolated Settings:** independent settings and owner-lock enforcement per subscription without cross-key interference.
- **Beginner Guide & UI Appearance:** interactive "Я новичок" tour + FAQ, custom notification sounds, accent color themes, density, and font scaling.
