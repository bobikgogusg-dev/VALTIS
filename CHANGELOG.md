# VALTIS Changelog

Every release has its own unique title, bug-fix breakdown, and usage guide. GitHub Releases automatically pull the matching section from this file.

## [v1.5.0] - 2026-12-28 | Obsidian Glass, 58 3D/2D Wallpapers, Interactive 3D/2D Map, Maximum Anonymity, 1-Click Switch, Owner Bell & Studio CC0 Sounds

### Что нового / What's New
- **Obsidian Glass, 58 встроенных фонов (43 3D + 15 2D 8K) и до 10 своих фото (фон выкл. по умолчанию):**
  - По умолчанию VALTIS открывается в чистой темной теме (`фон выкл.`, 0 расхода GPU/RAM). Включатель **«Показывать фон интерфейса»** в **Настройки -> Кастомизация -> Фоны** (или клик по любой карточке) включает эффект матового стекла Obsidian Glass с защитой контраста текста (WCAG AA), размытием и затемнением.
  - Галерея разделена на **`Все (58)` | `3D (43)` | `2D (15)` | `Кастомные (N/10)`** с фильтрами по темам и поиском: 14 оригинальных 3D-пейзажей и ночных городов VALTIS, 12 фотореалистичных 3D-фантастических миров, 17 подлинных снимков космоса и Земли NASA (`PD-USGov-NASA`, без стоков и водяных знаков), 15 векторных 8K 2D-фонов (0 КБ растра) и загрузка до 10 своих PNG/JPG/WebP. Авто-подстройка акцента темы под выбранный фон отключается в 1 клик.
- **Интерактивная 3D/2D-карта маршрута (`Natural Earth 50m HD` + полноэкранный режим):**
  - Вращение 3D-глобуса с инерцией, плавный зум колесом/`+`/`-`/2x-кликом (`1.0x..3.8x` в 3D, `1.0x..6.0x` с центровкой на курсоре в 2D), ленивая подгрузка HD-границ `countries-50m.json`, слой День/Ночь, дуга и дистанция в км, кликабельные серверные узлы (с учетом Макс. анонимности и политик ключа) и полноэкранная карта (`Esc`/`+`/`-`/`0`). Ноль нагрузки на GPU/CPU в покое (`0 RAF/с`).
- **Переключение и подключение локаций в 1 клик + Режим Максимальной анонимности:**
  - По умолчанию клик по локации сразу подключает или переключает активный туннель на нее (настраивается в **Настройки**).
  - **Максимальная анонимность:** автоматически делает серыми и блокирует локации, которые не скрывают реальный IP (RU-выходы, мосты, белые списки/LTE, прямые прокси и все авто-балансировщики), с честным пояснением и возвратом в обычный режим в 1 клик.
- **Пинг 2.0 (11 режимов клиентов), кнопка `?` для перепроверки, колокольчик объявлений (`!`) и 5 студийных CC0-звуков:**
  - По умолчанию выбран **Clash Meta / Mihomo (#2)**; полностью переработан **VALTIS Smart 2.0**; добавлен строгий **Свой URL** и 6 стилей отклика. При сбое замера локация получает компактный значок `?` с уведомлением и мгновенной одиночной перепроверкой по клику.
  - **Колокольчик объявлений от владельца ключа (`🔔` / `!`):** поддержка обычных и принудительных объявлений (`mandatory`), прав платных ключей, нативного User-Agent **`Valtis/1.5.0`** по умолчанию и честных подсказок при ограничениях владельца.
  - **5 студийных CC0-пакетов звуков** (40 легких MP3 ~200 КБ суммарно) + загрузка своих `.wav`/`.mp3`/`.ogg`, режим «Не беспокоить» и шаблоны уведомлений.
- **Ключевые удобства и автоматизация v1.5.0:**
  - Кнопка пинга рядом с каждым ключом, 4 профиля нагрузки (`По умолчанию`, `Поэтапно блоками`, `Средний`, `Все сразу`), умные хештеги (`#Работают`, `#Таймаут`, `#Не работают`, `#Авто`, `#LTE`, `#Игры`, `#YouTube`, `#AI`), настраиваемая панель протоколов (`VLESS`, `XHTTP`, `Vision`, `gRPC`, ...), сохраняемые пресеты (до 10, с защитой запретов владельца), полупрозрачные шкалы лимитов и автозадачи при старте.
- **English Summary (v1.5.0):**
  - **Obsidian Glass & 58 Curated Wallpapers (OFF by default):** `All (58) | 3D (43) | 2D (15) | Custom (0/10)` switcher (14 original 3D scenes, 12 3D surreal worlds, 17 authentic NASA space/Earth photos, 15 zero-KB infinite-8K 2D vectors, up to 10 custom uploads), optional auto-accent theme sync, zero GPU/RAM overhead when OFF.
  - **Interactive 3D/2D Route Map:** inertia globe drag, cursor-centered 2D zoom, lazy `countries-50m.json` HD borders, Solar Day/Night terminator, clickable hubs, fullscreen modal, and `0 RAF/s` idle cost.
  - **Privacy, UX & Audio:** 1-click connect/switch default, Maximum Anonymity exit filter, pure `Valtis/1.5.0` User-Agent default, owner announcement Bell (`!`) & mandatory notices, paid-key entitlements, 11-mode Ping 2.0 (Clash #2 default, VALTIS Smart 2.0, clickable `?` re-ping), and 5 studio CC0 sound packs.

### Исправления и аудит безопасности (независимый аудит кода) / Security & Bug Fixes
- **Жесткая проверка фонов, карты и UI (27 закрытых замечаний аудита):** валидация заголовков, декодирования и 100 МП лимита для загружаемых фонов (защита от image bombs и path traversal), атомарное сохранение JSON-настроек, ноль утечек `ResizeObserver`/таймеров, защищенные ссылки и строгий контраст текста в Obsidian Glass.
- **Fail-closed WFP Kill Switch и мульти-исходный TUN bypass:**
  - При неожиданном падении `xray.exe` WFP Kill Switch остается включенным (fail-closed) до переподключения или явного нажатия «Отключить».
  - Замена WFP-фильтров при смене сервера или выходе из сна теперь выполняется атомарно: новые правила (включая `BLOCK-ALL V4/V6`) устанавливаются ДО удаления старых (нулевое окно утечки) с откатом при сбое.
  - Из мульти-исходных Xray JSON балансировщиков (`Авто #1` и др.) извлекаются ВСЕ адреса серверов (IPv4 + IPv6 A/AAAA) для `route_exclude_address`, `dns-direct` и WFP Kill Switch.
- **Точное выполнение JSON-подписок и строгая изоляция LTE:**
  - Исправлен выбор балансировщика по умолчанию в `buildHardenedFullXrayConfig`: используется ПЕРВОЕ широкое клиентское правило (учитывая `tun-in`, `mixed-in`, `http-in`, `proxy-in`) вместо перезаписи последним узким правилом; сохраняются провайдерские `http://` observatory URL (с защитой от SSRF) и TLS certificate pinning / `finalmask` / `hysteria2`.
  - Убраны неконтролируемые фоллбеки на `profiles[0]` при подключении, удалении или импорте: LTE-локации никогда не выбираются автоматически. Разделены выбранный в UI профиль (`activeProfileID`) и реально работающая сессия (`runningProfileID`).
  - По умолчанию сохраняется точный порядок локаций из ключа подписки даже после ротации параметров/ID на сервере.
- **Честный быстрый пинг без ложных срабатываний и понятные кнопки:**
  - Кнопка пинга получила наглядную иконку спидометра (`Тест пинга` в шапке и `Пинг` рядом с каждым ключом).
  - Устранен ложноположительный статус: проваленный прокси с ответившим голым TCP-портом больше НИКОГДА не отмечается рабочим/зеленым (`ProtocolWorking=false`, `LocationAlive=false`).
  - В режимах `VALTIS Smart`, `Happ Via Proxy` и `Доступность` добавлен параллельный Happy-Eyeballs хедж (~950 мс): медленный Cloudflare больше не «съедает» бюджет резервного `gstatic 204`; тяжелые JSON-балансировщики проверяются параллельно и не блокируют быстрые узлы.
- **Шифрование хранилищ и защита от типовых уязвимостей прокси-клиентов:**
  - Windows DPAPI шифрование расширено на `deleted_cache.json` (с сохранением `RawXrayJSON` для восстановления) и `tunnel_config.json`.
  - Принудительная проверка TLS (`allowInsecure=false`) на импорте `trojan://` и `hy2://`, обязательные логин/пароль для не-loopback LAN прокси, фоновое обновление подписок при подключении через локальный прокси-инбаунд, честный статус `unverified` для непроверенного DNS и семантическое сравнение версий в апдейтере (`1.5.0`).
- **Надежное обновление Windows MSI поверх `1.5.0` и сохранность значков на рабочем столе:**
  - Автоматический инкремент 4-й цифры версии PE/MSI (`1.5.0.<rev>`) гарантирует замену `ValtisNext.exe` при обновлении поверх существующей `1.5.0`, не сдвигая ярлык VALTIS и соседние значки на рабочем столе и сохраняя все ключи и настройки.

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
