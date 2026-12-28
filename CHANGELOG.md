# VALTIS Changelog

Every release has its own unique title, bug-fix breakdown, and usage guide. GitHub Releases automatically pull the matching section from this file.

## [v1.5.1] - 2026-12-28 | BETA-TEST: Minimalist & Pro UI Modes + Living Liquid Titanium Badge

**Quick Language Switch / Быстрый выбор языка / 快速切换语言:** [English](#english) | [Русский](#russian) | [中文](#chinese)

---

<a id="english"></a>

### English (v1.5.1 BETA-TEST)

#### What's New
- **Two Perfectly Tuned Interface Modes: Minimalist (Default) & Maximally Expanded (Pro):**
  - **Minimalist (`Минимал`, default):** Studio-grade clean desktop workspace out of the box. Optical vertical centering of an enlarged sculpted Connect button (`168-224px`), clean Active Location card (`Selected` / `Connected` + ping), floating compact Tunnel pill (`TUN`), crisp single action bar (`Servers`, `Paste`, `[Ping Test | Mode v]`, `Refresh`, `+ Key`), clean Search bar, subscription quota bars/expiry badges, and **8 essential Settings tabs** with a 1-click **`All Sections (18)`** expander (and automatic reveal for any deep-linked tab).
  - **Maximally Expanded (`Профи`):** Full power workstation in 1 click from the top header or **Settings -> Customization**: brings back all quick header actions (`Wallpapers`, `Beginner Guide`, `Commands Ctrl+K`, `TSPU Shield`), interactive 3D/2D Route Map, Traffic Counter Bar, Exit IP & Services tester, Protection Dock, Row 2 Ping Mode/Style/Load bar, Hashtags, Protocol & Transport filters, Protocol column, Status Bar, and all 18 Settings tabs without losing search, active ping, or expanded subscriptions.
  - **Smart State Preservation & Clean Upgrade:** Existing `v1.5.0` installs upgrade cleanly into the new **Minimalist** default while preserving every custom Pro panel toggle (`Route Map`, `Traffic Bar`, `Protocol Column`, `Status Bar`) and preventing hidden Pro filters from silently filtering servers in Minimalist mode.
- **Lively `1.5.1 BETA-TEST` Living Liquid Titanium Release Mark:**
  - Upgraded to a continuous `2.4s` zero-pause 3-layer liquid titanium animation (`vtTiFlow` across lettering, polished plate face, and top edge + `vtTiRim` breathing metallic contour adapted to the active theme accent), immediately visible on desktop monitors while shutting down completely under `prefers-reduced-motion` and UI animations OFF.
- **Responsive Polish & 1-Click Migration Fix Included:**
  - Refined header & ServerList container-query layouts down to the minimum `640x460` Wails window with zero button overlap or horizontal scroll; includes the automatic upgrade migration from legacy `always_connect` so 1 click selects when VPN is OFF and switches immediately when VPN is ON; pure **`Valtis/1.5.1`** default User-Agent.

#### AI Engineering & Audit Credits
- **Lead Architect & Subagent Orchestrator:** **Claude Opus 4.6 (XHigh)**
- **Co-Engineering, Visual Design & Independent Audits:** **Gemini 4 Neon (xhigh)** and **GPT 6.3 Astra (xhigh)**
- **Official Telegram Channel:** [`https://t.me/valtis_proxy`](https://t.me/valtis_proxy)

---

<a id="russian"></a>

### Русский (v1.5.1 BETA-TEST)

#### Что нового
- **Два идеально настроенных вида интерфейса: Минималистичный (по умолчанию) и Максимально расширенный (Профи):**
  - **Минималистичный (`Минимал`, по умолчанию):** чистый спокойный интерфейс без визуального шума сразу после установки. Увеличенная оптически центрированная кнопка подключения (`168-224px`), аккуратная карточка локации (`Выбрано` / `Подключено` + пинг), компактная пилюля туннеля (`TUN`), одна четкая строка действий (`Серверы`, `Из буфера`, `[Тест пинга | режим v]`, `Обновить`, `+ Ключ`), поиск, полоски трафика/срока подписок и **8 основных разделов в Настройках** с кнопкой **`Все разделы (18)`** (а при прямом переходе в любой скрытый раздел он автоматически появляется в списке).
  - **Максимально расширенный (`Профи`):** переключение в 1 клик прямо в шапке или в **Настройки -> Кастомизация** мгновенно открывает полный набор инструментов: быстрые кнопки шапки (`Фоны`, `Я новичок`, `Команды Ctrl+K`, `Защита ТСПУ`), 3D/2D-карту маршрута, панель счетчиков трафика, проверку Exit IP и сервисов, панель ТСПУ, 2-ю строку режимов/нагрузки пинга, хештеги, фильтры протоколов, колонку протоколов, нижнюю статус-строку и все 18 разделов настроек (без сброса поиска, пинга и раскрытых подписок).
  - **Безопасное переключение и сохранение настроек:** обновление с `v1.5.0` аккуратно открывается в новом дефолте **Минимал**, сохраняя все ваши индивидуальные тумблеры панелей для режима **Профи**, а активные фильтры из «Профи» не скрывают локации незаметно в режиме «Минимал».
- **Живая переливающаяся плашка `1.5.1 BETA-TEST` («Живой жидкий титан»):**
  - Анимация переработана на непрерывный цикл `2.4с` без длинной паузы: 3 синхронных слоя движения (жидкий перелив букв `BETA-TEST`, световая волна по пластине и верхней грани, дыхание металлического контура под акцент темы), хорошо заметна с первого взгляда и полностью останавливается при выключенных анимациях и `prefers-reduced-motion`.
- **Полировка адаптивности и миграция 1-клика:**
  - Чистая верстка шапки и панели серверов в обоих режимах вплоть до минимального окна `640x460` без наложений и горизонтального скролла; одноразовая миграция старого авто-дефолта `always_connect` (при выкл. VPN 1 клик выбирает, при вкл. VPN переключает); чистый User-Agent **`Valtis/1.5.1`** по умолчанию.

#### Команда ИИ-разработки и аудита
- **Ведущий архитектор и руководитель саб-агентов:** **Claude Opus 4.6 (XHigh)**
- **Помощь в разработке, дизайне и независимом аудите:** **Gemini 4 Neon (xhigh)** и **GPT 6.3 Astra (xhigh)**
- **Официальный Telegram-канал:** [`https://t.me/valtis_proxy`](https://t.me/valtis_proxy)

---

<a id="chinese"></a>

### 中文 (v1.5.1 BETA-TEST)

#### 新增功能
- **两套开箱即用的精细界面模式：极简模式（默认）与专业全功能模式：**
  - **极简模式（`Минимал`，默认）：** 视觉纯净、专注核心连接体验。放大并光学居中的连接按钮（`168-224px`）、简洁节点卡片（状态 + 延迟）、底部紧凑隧道胶囊（`TUN`）、单行操作栏（`服务器`、`剪贴板导入`、`[测速 | 模式 v]`、`刷新`、`+ 密钥`）、简洁搜索栏、订阅流量条与到期标签，以及 **8 个核心设置页签**（附一键展开 **`全部 18 项`**，深链跳转自动显现对应页签）。
  - **专业全功能模式（`Профи`）：** 在顶栏或 **设置 -> 自定义** 一键切换，完整呈现全部专业面板：顶栏快捷入口（壁纸、新手引导、`Ctrl+K` 命令面板、抗封锁护盾）、3D/2D 路由地图、实时流量统计栏、出口 IP 与服务检测、第二行测速/样式/负载控制栏、智能标签、协议过滤、协议列、底部状态栏以及全部 18 个设置页签，切换时不丢失搜索、测速进度与滚动位置。
  - **平滑升级与状态保护：** 从 `v1.5.0` 覆盖升级自动进入默认极简模式，同时完整保留您在专业模式中的各项面板开关，且专业模式中的筛选器不会在极简模式下悄悄隐藏节点。
- **焕新动态 `1.5.1 BETA-TEST` 液态钛金徽章：**
  - 升级为无停顿 `2.4s` 连续三层动效（液态金属文字流光、表面与顶边镜面光波、随主题强调色呼吸的金属边框），在桌面显示器上一眼可见，且完全遵循 `prefers-reduced-motion` 与关闭动画设置。
- **小屏自适应与交互优化：**
  - 优化 `640x460` 最小窗口下的双模式顶栏与工具栏排版，零重叠、零横向溢出；内置旧版单击配置自动迁移（未连接时单击仅选中，已连接时单击即热切换）；默认纯正 **`Valtis/1.5.1`** User-Agent。

#### AI 协同开发与审计致谢
- **主架构师与子智能体总协调：** **Claude Opus 4.6 (XHigh)**
- **协同开发、视觉设计与独立安全审计：** **Gemini 4 Neon (xhigh)** 与 **GPT 6.3 Astra (xhigh)**
- **官方 Telegram 频道：** [`https://t.me/valtis_proxy`](https://t.me/valtis_proxy)

---

## [v1.5.0] - 2026-12-28 | BETA-TEST: Obsidian Glass, 58 3D/2D Wallpapers, Animated 3D/2D Map, Happ-Style Tunnel & No-TUN Proxy, 11-Mode Ping 2.0, Maximum Anonymity & Honest Statuses

**Quick Language Switch / Быстрый выбор языка / 快速切换语言:** [English](#v150-en) | [Русский](#v150-ru) | [中文](#v150-zh)

---

<a id="v150-en"></a>

### English (v1.5.0 BETA-TEST)

#### What's New
- **Titanium `1.5.0 BETA-TEST` Release Mark & Non-Promotional About Section:**
  - Brushed-titanium shimmering `1.5.0 BETA-TEST` badge in the main header (adapts subtly to the active theme accent, disables automatically with `prefers-reduced-motion` or UI animations OFF, clicking jumps smoothly to **System -> About**).
  - High-contrast **About** section (WCAG AA `10.5:1+`) with official links to **GitHub** and the official Telegram channel **[`@valtis_proxy`](https://t.me/valtis_proxy)**.
- **Obsidian Glass, 58 Curated Wallpapers (43 3D + 15 2D 8K) & Panel Transparency Controls (Wallpaper OFF by Default):**
  - Starts in a clean, zero-overhead dark theme (`Wallpaper OFF` by default). Enabling **Show Interface Wallpaper** unlocks `All (58) | 3D (43) | 2D (15) | Custom (0/10)` (14 studio 3D landscapes/cities, 12 3D surreal worlds, 17 stock-free NASA space captures, 15 vector 8K 2D themes, up to 10 custom uploads) with optional accent auto-sync.
  - Dedicated **Panel Transparency** toggle (ON by default, active **only while wallpaper is ON**) + `5%..75%` opacity slider + `Light` / `Balance` / `Glass` presets.
- **Interactive 3D/2D Route Map (`Natural Earth 50m HD`) With Connection Animation:**
  - Smooth connection & switch animation in both 2D and 3D: camera fly-to, glowing tunnel beam draw-in with comet, 3 expanding arrival sonar shockwaves, and country polygon highlight flash, settling back to **`0 RAF/s`** when idle.
  - Inertia 3D globe, cursor-centered 2D zoom, `50m` HD borders, Day/Night terminator layer, clickable nodes, and fullscreen modal.
- **Happ-Style Tunnel Engine & Ordinary Proxy Without TUN (`TUN` Default):**
  - 1-click presets in **Settings -> Tunnel**: **`Auto (Smart)`**, **`Ordinary Proxy (No TUN: SysProxy + HTTP + SOCKS5, zero virtual adapter / zero admin rights)`**, **`Full VPN (TUN, default)`**, **`Hybrid (TUN + Proxy)`**, and **`Local Ports Only`**, plus 1-click `socks5://` and `http://` copy.
  - Advanced TUN engine controls: stack (`Mixed`, `gVisor`, `System`), `Strict Route`, `Auto Route`, MTU presets (`1420` / `1500` / `1380` / `1280`), dynamic port descriptions, and live third-party VPN TUN conflict detection.
- **Quick Ping Switcher, 11-Mode Honest Ping 2.0, Honest Key & Locations Statuses & Crisp Quota Bars:**
  - Dedicated split switcher `[Ping Test | Clash #2 v]` right next to the Ping button in Row 1 (all 11 client modes in 1 click, default **Clash #2**, revamped **VALTIS Smart 2.0** with Happy-Eyeballs hedge, strict **Custom URL**, 6 display styles, and load modes).
  - **Key & Locations** tab is now 100% aligned with Main: probe timeouts and untested nodes show amber `probe timeout (?)` / `untested (?)` with a per-row re-ping button instead of false `"dead"`; red `unavailable` appears only on confirmed transport failure with exact `statusReason`.
  - Fixed false `(2%)` display on `0 B / 150 GB` -> honest `(0%)` with 0-width fill; upgraded translucent glowing fill so spent traffic is clearly visible while centered quota text remains sharp.
- **Smart 1-Click Behavior, Maximum Anonymity, Auto + Wide Manual Controls, Owner Bell & CC0 Sounds:**
  - Default click behavior: when disconnected, 1 click selects (connect via button); when connected, 1 click immediately switches to the clicked location (all 3 click modes configurable).
  - **Maximum Anonymity mode** grays out and blocks non-IP-hiding exits (RU, bridges, whitelists/LTE, direct proxies, all auto-balancers) with instant 1-click return.
  - **Auto + wide manual presets** across TSPU 16 KB (`Auto`, 6 carrier presets, 9 uTLS fingerprints), RU->EU Bridge (`Auto`, 6 route presets, port, 18 RU white SNIs), and VALTIS-Aegis Server Export (12 REALITY SNIs, uTLS, XHTTP mode, port).
  - **Owner Announcements Bell (`!`)** (`valtis-updates`, optional mandatory read), paid-key entitlements, pure **`Valtis/1.5.0`** default User-Agent, and **5 studio CC0 sound packs** (40 MP3s ~200 KB).

#### Security, Reliability & Audit Fixes
- **Fail-Closed Atomic WFP Kill Switch & Multi-Origin Bypass:** Installs new WFP permit + `BLOCK-ALL V4/V6` rules BEFORE deleting old rules (zero leak window); stays locked on unexpected `xray.exe` crash; extracts all IPv4/IPv6 A/AAAA addresses from multi-outbound Xray JSON balancers.
- **Exact JSON Subscriptions & Strict LTE Isolation:** Preserves first broad client routing rule (`tun-in`/`mixed-in`/`http-in`/`proxy-in`), provider observatory URLs (with SSRF guard), TLS pinning, `finalmask`, exact location order, and never selects LTE automatically or crosses subscriptions.
- **Zero-False-Positive Probing & Storage Encryption:** Failed proxy with bare TCP open is never marked working; Windows DPAPI encrypts `deleted_cache.json` and `tunnel_config.json`; enforces `allowInsecure=false` on `trojan://`/`hy2://` import; requires auth on non-loopback LAN proxies; stale loopback proxy cleanup on Windows, Linux, and macOS.
- **In-Place MSI Upgrade & Desktop Icon Safety:** Auto-incremented PE/MSI revision (`1.5.0.<rev>`) upgrades cleanly over older `1.5.0` installs while preserving all keys, settings, and desktop icon position.
- **UI & Wallpaper Hardening:** Image-bomb (100 MP cap), magic-byte, and path-traversal validation for uploaded wallpapers; atomic JSON saves; zero `ResizeObserver`/timer leaks.

#### AI Engineering & Audit Credits
- **Lead Architect & Subagent Orchestrator:** **Claude Opus 4.6 (XHigh)**
- **Co-Engineering, Visual Design & Independent Audits:** **Gemini 4 Neon (xhigh)** and **GPT 6.3 Astra (xhigh)**
- **Official Telegram Channel:** [`https://t.me/valtis_proxy`](https://t.me/valtis_proxy)

---

<a id="v150-ru"></a>

### Русский (v1.5.0 BETA-TEST)

#### Что нового
- **Титановая маркировка `1.5.0 BETA-TEST` и раздел «О программе»:**
  - В главной шапке появилась переливающаяся графитово-титановая плашка `1.5.0 BETA-TEST` с мягким жемчужным бликом под акцент выбранной темы (полностью отключается при `prefers-reduced-motion` и выключенных анимациях; клик ведет прямо в **Система -> О программе**).
  - Обновлен блок **«О программе»** (высокий контраст WCAG AA `10.5:1+`) со спокойными справочными ссылками на **GitHub** и официальный Telegram-канал **[`@valtis_proxy`](https://t.me/valtis_proxy)**.
- **Obsidian Glass, 58 встроенных фонов (43 3D + 15 2D 8K), до 10 своих фото и настройка прозрачности панелей (фон выкл. по умолчанию):**
  - По умолчанию VALTIS открывается в чистой темной теме (`фон выкл.`, 0 расхода GPU/RAM). Тумблер **«Показывать фон интерфейса»** открывает галерею **`Все (58)` | `3D (43)` | `2D (15)` | `Кастомные (N/10)`** (14 студийных 3D-пейзажей/городов, 12 3D-фантастических миров, 17 снимков NASA без стоков, 15 векторных 8K 2D-фонов, до 10 своих фото) с отключаемой авто-подстройкой акцента.
  - Отдельный тумблер **«Прозрачность панелей»** (включен по умолчанию, работает **только при включенном фоне**) + ползунок прозрачности (`5%..75%`) и пресеты (`Легкая`, `Баланс`, `Стекло`).
- **Интерактивная 3D/2D-карта маршрута (`Natural Earth 50m HD`) с анимацией подключения:**
  - Плавная анимация подключения и смены страны в 2D и 3D: перелет камеры, прорисовка светящегося луча с кометой, 3 расходящихся сонар-кольца прибытия и вспышка полигона страны с возвратом в **`0 RAF/с`** в покое.
  - Вращение 3D-глобуса с инерцией, зум к курсору в 2D, HD-границы `50m`, слой День/Ночь, кликабельные узлы и полноэкранный режим.
- **Туннель в стиле Happ и «Обычный Прокси без TUN» (по умолчанию TUN):**
  - Быстрые пресеты в 1 клик в **Настройки -> Туннель**: **`Авто (умный)`**, **`Обычный Прокси (без TUN: SysProxy + HTTP + SOCKS5 без виртуального адаптера и прав админа)`**, **`Полный VPN (TUN, по умолчанию)`**, **`Гибрид (TUN + Прокси)`** и **`Только локальные порты`** + копирование `socks5://` и `http://` в 1 клик.
  - Настройки движка TUN: стек (`Mixed`, `gVisor`, `System`), `Strict Route`, `Auto Route`, пресеты MTU (`1420` / `1500` / `1380` / `1280`), динамические порты в описании и детектор конфликтующих VPN-адаптеров.
- **Быстрый выбор типа пинга, Пинг 2.0 (11 режимов), честный статус локаций и четкие шкалы трафика:**
  - Рядом с кнопкой **`Тест пинга`** в верхней строке добавлена split-кнопка смены режима (`[Тест пинга | Clash #2 v]`: все 11 режимов клиентов в 1 клик, по умолчанию **Clash #2**, переработанный **VALTIS Smart 2.0** с Happy-Eyeballs хеджем, строгий **Свой URL**, 6 стилей отклика и режимы нагрузки).
  - Вкладка **«Ключ и локации»** синхронизирована 1-в-1 с Главной: таймаут замера никогда не подписывается как «мертва» (показывается желтый статус `таймаут замера (?)` с кнопкой перепроверки), а красный статус `недоступна` ставится только при подтвержденном сбое с указанием причины.
  - Убран ложный `(2%)` при `0 Б / 150 ГБ` -> честные `(0%)` без пустой полоски; заливка шкалы трафика сделана четкой полупрозрачной при полностью читаемом тексте по центру.
- **Умный 1-клик, Максимальная анонимность, Авто + широкий ручной выбор, колокольчик (`!`) и CC0-звуки:**
  - По умолчанию 1 клик при выключенном VPN выбирает локацию (включение кнопкой «Подключить»), а при включенном VPN сразу переключает активный туннель (все 3 режима настраиваются).
  - **Максимальная анонимность:** делает серыми и блокирует небезопасные выходы (RU, мосты, белые списки/LTE, прямые прокси, авто-режимы) с возвратом в 1 клик.
  - **Авто + широкий ручной выбор** в ТСПУ 16 КБ (`Авто`, 6 пресетов операторов, 9 uTLS), **Мосте РФ -> ЕС** (`Авто`, 6 маршрутов, порт, 18 белых SNI РФ) и **Параметрах сервера VALTIS-Aegis** (12 REALITY SNI, uTLS, XHTTP, порт).
  - **Колокольчик объявлений (`!`)** (`valtis-updates`, обычный и принудительный режимы), права платных ключей, чистый User-Agent **`Valtis/1.5.0`** по умолчанию и **5 студийных CC0-пакетов звуков** (40 MP3 ~200 КБ).

#### Безопасность, стабильность и аудит кода
- **Fail-closed атомарный WFP Kill Switch и мульти-исходный обход:** новые WFP-правила (вкл. `BLOCK-ALL V4/V6`) устанавливаются ДО удаления старых (нулевое окно утечки); при падении `xray.exe` Kill Switch остается замкнутым; из JSON-балансировщиков извлекаются все IPv4/IPv6 адреса серверов.
- **Точное исполнение JSON-подписок и строгая изоляция LTE:** сохраняется первое широкое клиентское правило (`tun-in`/`mixed-in`/`http-in`/`proxy-in`), observatory URL (с защитой от SSRF), TLS pinning, `finalmask` и точный порядок локаций; автовыбор никогда не тратит LTE и не перескакивает на чужую подписку.
- **Честный пинг и шифрование:** проваленный прокси с открытым TCP-портом никогда не отмечается зеленым; Windows DPAPI шифрует `deleted_cache.json` и `tunnel_config.json`; `allowInsecure=false` на импорте `trojan://`/`hy2://`; обязательная авторизация на LAN-прокси; автоочистка зависшего системного прокси на Windows, Linux и macOS.
- **Обновление MSI поверх без сдвига значков:** авто-инкремент ревизии `1.5.0.<rev>` гарантирует замену бинарников при обновлении поверх `1.5.0`, сохраняя все ключи, настройки и место ярлыка на рабочем столе.
- **Аудит UI и фонов:** защита от image-bomb (лимит 100 МП), проверка сигнатур и path traversal для загружаемых фонов, атомарная запись JSON, ноль утечек `ResizeObserver`/таймеров.

#### Команда ИИ-разработки и аудита
- **Ведущий архитектор и руководитель саб-агентов:** **Claude Opus 4.6 (XHigh)**
- **Помощь в разработке, дизайне и независимом аудите:** **Gemini 4 Neon (xhigh)** и **GPT 6.3 Astra (xhigh)**
- **Официальный Telegram-канал:** [`https://t.me/valtis_proxy`](https://t.me/valtis_proxy)

---

<a id="v150-zh"></a>

### 中文 (v1.5.0 BETA-TEST)

#### 新增功能
- **钛金属光泽 `1.5.0 BETA-TEST` 标识与简洁“关于”信息栏：**
  - 主界面顶栏新增磨砂钛金属流光 `1.5.0 BETA-TEST` 徽章（柔和适配当前主题强调色，开启 `prefers-reduced-motion` 或关闭界面动画时自动静止，点击直达 **系统 -> 关于**）。
  - 升级高对比度 **关于** 区域（WCAG AA `10.5:1+`），提供 **GitHub** 仓库与官方 Telegram 频道 **[`@valtis_proxy`](https://t.me/valtis_proxy)** 的中性参考链接。
- **Obsidian Glass 毛玻璃外观、58 套内置壁纸（43 套 3D + 15 套 2D 8K）与面板透明度调节（壁纸默认关闭）：**
  - 默认以纯净深色界面启动（壁纸关闭，零 GPU/内存额外开销）。开启 **显示界面壁纸** 即可切换 **`全部 (58)` | `3D (43)` | `2D (15)` | `自定义 (0/10)`**（14 套 3D 实景/城市、12 套 3D 奇幻世界、17 张无版权 NASA 深空影像、15 套 8K 2D 矢量主题，最多 10 张自定义图片），支持可选强调色自动同步。
  - 独立 **面板透明** 开关（默认开启，仅在壁纸开启时生效）+ `5%..75%` 透明度滑块与 `轻盈` / `均衡` / `玻璃` 预设。
- **可交互 3D/2D 路由地图（`Natural Earth 50m HD`）与连接动画：**
  - 连接或切换国家/节点时播放平滑动画：镜头飞掠、彗星光束绘制、3 道到达声呐波纹及国家轮廓高亮闪光，动画结束后自动回落至 **`0 RAF/s`** 零占用静默状态。
  - 支持 3D 地球惯性旋转、2D 光标中心缩放、`50m` 高清边界、昼夜分界层、节点点击与全屏地图。
- **类 Happ 隧道引擎与免 TUN 普通代理模式（默认 TUN）：**
  - **设置 -> 隧道** 新增一键预设：**`自动（智能选择）`**、**`普通代理（无 TUN：SysProxy + HTTP + SOCKS5，无需虚拟网卡和管理员权限）`**、**`完整 VPN（TUN，默认）`**、**`混合模式（TUN + 代理）`** 与 **`仅本地端口`**，支持一键复制 `socks5://` 与 `http://` 地址。
  - 进阶 TUN 参数：协议栈（`Mixed`、`gVisor`、`System`）、`Strict Route`、`Auto Route`、MTU 预设（`1420` / `1500` / `1380` / `1280`）、动态端口显示以及第三方 VPN 网卡冲突检测。
- **一键切换测速模式、11 模式真实 Ping 2.0、真实节点状态与高可视流量条：**
  - 顶部测速按钮旁新增合并切换按钮 `[测速 | Clash #2 v]`（一键切换全部 11 种客户端测速模式，默认 **Clash #2**，重构 **VALTIS Smart 2.0** 并引入 Happy-Eyeballs 竞速，严格 **自定义 URL**，6 种延迟显示样式与并发负载挡位）。
  - **密钥与节点** 页签与主列表 100% 同步：测速超时或未测节点显示琥珀色 `测速超时 (?)` / `未检测 (?)` 并提供单行一键重测，绝不再误标“死亡”；仅在确认传输失败时标记红色 `不可用` 并附带精确原因。
  - 修复 `0 B / 150 GB` 误显示 `(2%)` 的问题，改为真实 `(0%)`；增强半透明发光流量进度条对比度，使已用流量清晰可见且居中文字锐利易读。
- **智能单击交互、极限匿名模式、自动 + 广域手动抗封锁、订阅公告铃铛与 CC0 音效：**
  - 默认单击行为：未连接时单击仅选中节点（点击“连接”按钮启动）；已连接时单击其他节点直接热切换（3 种模式可自由配置）。
  - **极限匿名模式**：自动灰显并禁用不隐藏真实 IP 的出口（中转、白名单/LTE、直连代理及全部自动均衡模式），支持一键恢复标准模式。
  - **自动 + 广域手动预设**：覆盖 16 KB 断流防护（自动 + 6 运营商预设 + 9 种 uTLS 指纹）、中转桥接（自动 + 6 路线预设 + 18 个白名单 SNI）与 VALTIS-Aegis 服务端导出（12 个 REALITY SNI、uTLS、XHTTP 模式、端口）。
  - **订阅公告铃铛 (`!`)**（`valtis-updates`，支持普通与强制已读）、商业付费密钥权限、默认纯正 **`Valtis/1.5.0`** User-Agent 以及 **5 套 CC0 工作室级音效包**（40 个 MP3，总计约 200 KB）。

#### 安全、稳定性与代码审计修复
- **Fail-Closed 原子级 WFP 断网保护与多出口绕过：** 切换节点或唤醒时先安装新 WFP 放行规则与 `BLOCK-ALL V4/V6`，再删除旧规则（零泄漏窗口）；`xray.exe` 异常崩溃时保持断网锁定；完整提取多出口 Xray JSON 均衡器的全部 IPv4/IPv6 地址。
- **1:1 执行 JSON 订阅与严格 LTE 隔离：** 保留首条宽泛客户端路由规则、订阅方 `observatory`（含 SSRF 防护）、TLS 证书固定、`finalmask` 与原始节点顺序；自动模式永不消耗 LTE 流量且永不跨订阅跳转。
- **零误报测速与本地加密：** 仅通 TCP 端口但代理失败的节点绝不标绿；Windows DPAPI 加密 `deleted_cache.json` 与 `tunnel_config.json`；导入 `trojan://`/`hy2://` 强制 `allowInsecure=false`；非回环 LAN 代理强制鉴权；Windows/Linux/macOS 异常退出后自动清理残留系统代理。
- **MSI 原位覆盖升级与桌面图标保护：** PE/MSI 版本号自动递增（`1.5.0.<rev>`），覆盖升级保留所有密钥、设置及桌面快捷方式位置。
- **界面与壁纸安全加固：** 自定义壁纸 100 MP 像素炸弹校验、文件头校验与路径穿越防护；JSON 原子落盘；零 `ResizeObserver`/定时器泄漏。

#### AI 协同开发与审计致谢
- **主架构师与子智能体总协调：** **Claude Opus 4.6 (XHigh)**
- **协同开发、视觉设计与独立安全审计：** **Gemini 4 Neon (xhigh)** 与 **GPT 6.3 Astra (xhigh)**
- **官方 Telegram 频道：** [`https://t.me/valtis_proxy`](https://t.me/valtis_proxy)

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
