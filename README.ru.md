# VALTIS

**Language / Язык / 语言:** [English](README.md) | **Русский** | [中文](README.zh.md)  
**Быстрые ссылки:** [Последний релиз (`v1.5.1 BETA`)](https://github.com/bobikgogusg-dev/VALTIS/releases/latest) | [О VALTIS и чем он лучше других](docs/guide/ABOUT_VALTIS.ru.md) | [Руководство от А до Я](docs/guide/README.ru.md) | [Список изменений (EN/RU/中文)](CHANGELOG.md) | [Для ИИ-агентов (`llms.txt`)](llms.txt) | [Telegram (`@valtis_proxy`)](https://t.me/valtis_proxy)

Open-source кроссплатформенный VPN-клиент для ПК (**Windows 10/11, Linux вкл. Astra Linux / ALT Linux / РЕД ОС, macOS + консольный CLI**) на базе **Wails v3 + Go + React/TypeScript** со встроенным ядром **sing-box 1.14** (включая нативный **AnyTLS**), встроенным сайдкаром **Xray-core** (XHTTP + постквантовый ML-KEM-768 + единый пакетный пробер), нативной Windows-службой **Wintun TUN** / Linux TUN (`CAP_NET_ADMIN`) + GNOME/KDE прокси / macOS `networksetup` + `utun`, WFP Kill Switch, **двумя настроенными видами интерфейса (`Минималистичный` по умолчанию и `Максимально расширенный` в 1 клик)**, умной маршрутизацией (`.srs` рулсеты, Multi-Hop, split tunneling, анти-шпионский блок трекеров), **11-режимным честным движком Пинг 2.0 и проверкой доступности** (по умолчанию **Clash #2**, **VALTIS Smart 2.0**, строгий Свой URL, 6 стилей отклика, кликабельный значок ошибки `?`), **умным 1-кликом по локациям** (настраивается), **режимом Максимальной анонимности** (делает серыми и отключает небезопасные/RU/мосты/белые списки/прямые прокси и все авто-режимы с честным возвратом в 1 клик), **нативным User-Agent `Valtis/1.5.1` по умолчанию**, **колокольчиком объявлений от владельца ключа (`!`) с принудительным и обычным режимами**, **правами платных ключей и изолированными настройками подписок** (добавление 2-го ключа никогда не сбрасывает 1-й), **5 студийными CC0 звуковыми пакетами** (+ загрузка своих `.wav`/`.mp3`/`.ogg` + DND + шаблоны), **расширенной кастомизацией интерфейса Obsidian Glass** (58 встроенных фонов 43 3D + 15 2D 8K + до 10 своих фото, фон выкл. по умолчанию с настройкой прозрачности панелей, авто-акцент, 5 тем, 3 формы углов, плотность, масштаб шрифта, скрытие колонок/флагов/виджетов), интерактивным гидом **«Я новичок» и FAQ**, интерактивной 3D/2D-картой Natural Earth 50m HD с анимацией подключения, полноэкранным режимом и слоем День/Ночь, точным учетом только VPN-трафика по локациям (+ до 3 своих счетчиков), фоновым обновлением подписок при включенном VPN и единым волно-адаптивным протоколом **`VALTIS-Aegis`** (`valtis-aegis://`).

> **Платформы:** Windows 10/11 (`x64`, `ARM64`, `x86` 32-bit `.msi` с обновлением поверх и сохранением всех ключей + portable `.zip`), Linux (`x64`, `ARM64`: `.deb` для Ubuntu/Debian/Mint/Astra Linux/ChromeOS Crostini, `.rpm` для Fedora/RHEL/РЕД ОС/ALT Linux/openSUSE, `.AppImage`, `.tar.gz`), macOS 12+ (`Apple Silicon`, `Intel`, `Universal`: `.dmg`, `.pkg`) + консольный `valtis-cli` (13 таргетов: `linux-x64/arm64/386/armv7/riscv64`, `freebsd-x64/arm64`, `openbsd-x64`, `macos`, `windows`). **iOS, Windows 7/8.1, ReactOS, Haiku, NetBSD и Solaris/illumos не поддерживаются.**

## Почему VALTIS лучше других прокси-клиентов (коротко)

- **Где лучше других в целом:** 100% открытый исходный код (**GPLv3**, **0 телеметрии**), сразу **2 ядра в одном окне** (`sing-box 1.14` + `Xray-core`, клиент сам выбирает нужное ядро под каждый ключ и JSON-балансировщик), **11 честных режимов Пинг 2.0** (методы Clash #2, VALTIS Smart 2.0, Happ, Karing, v2rayN, Hiddify, Incy, строгий Свой URL) и волно-адаптивный протокол **`VALTIS-Aegis`** (5 передач на порту `:443` + живой автопилот обхода волн ТСПУ).
- **Почему топ для пользователей:**
  - **Зашел, вставил ключ и все:** по умолчанию чистый режим **Минимал** (кнопка **«Вставить и подключиться»**, выбор всех 11 режимов пинга прямо с главного экрана, 14 главных вкладок Настроек + `Еще (4)`), а в 1 клик открывается **Профи** (3D/2D-карта с анимацией, счетчики трафика, проверка Exit IP и сервисов, 58 фонов выкл. по умолчанию, 5 студийных CC0-звуков).
  - **Ноль утечек и Макс. анонимность:** атомарный **WFP Kill Switch** на Windows (держится даже при падении `xray.exe`), блок IPv6/WebRTC/STUN/трекеров, шифрование ключей через **DPAPI** и режим **Максимальная анонимность в 1 клик** (делает серыми и блокирует РФ-выходы, RU-мосты, LTE/белые списки, прямые прокси и авто-режимы, а при возврате восстанавливает прежние настройки).
  - **Удобство без конфликтов:** системный **TUN** без постоянных UAC или **Обычный прокси без TUN** в 1 клик (без прав админа), чистое выключение без зависаний и без поломки другого VPN-клиента, строгая изоляция ключей (автовыбор никогда не тратит квоту **LTE**) и обновление `.msi` поверх без потери ключей.
- **Почему топ для владельцев VPN и админов ключей:**
  - **Защита серверов и ключей в ядре:** `hide-server-ip: 1` (IP скрыт в UI, логах, пробах, уведомлениях и бэкапах), независимый `lock-export: 1` (блок URI, QR, JSON, пула, бэкапа и архива), обязательный `x-hwid` и честный User-Agent `Valtis/1.5.1`.
  - **Полное управление и связь с юзерами:** замки разделов только на свой ключ (`lock-routing`, `lock-dns`, `lock-tunnel`, `lock-tspu`, `lock-ping`, `lock-split`, `lock-customization`, `lock-speedtest`, `lock-autoswitch`, `allowed-protocols`), **колокольчик объявлений (`valtis-updates`, с режимом `mandatory`)**, бейджи тарифа (`valtis-plan`), до 3 полосок квот (вкл. LTE), Ed25519 Whitelabel, свой CF Worker пинг и **Smart User-Agent Router** (1 ссылка на все клиенты).
- **Читать подробнее (с таблицей сравнения, примерами заголовков и честными ограничениями):** [О VALTIS для пользователей и админов (RU)](docs/guide/ABOUT_VALTIS.ru.md) | [Полная техническая матрица (EN)](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md)

## Умная автоустановка (сама определяет ОС, дистрибутив и архитектуру + проверка SHA-256)

- **Windows 10/11 (PowerShell, x64 / ARM64 / x86):**
  ```powershell
  irm https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.ps1 | iex
  ```
- **Linux (Ubuntu, Debian, Mint, Astra Linux, ALT Linux, РЕД ОС, Fedora, openSUSE, Arch, ChromeOS Crostini, RISC-V) + macOS + FreeBSD + OpenBSD** *(на OpenBSD сначала выполните `doas pkg_add curl bash`)*:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.sh | bash
  ```

### Честная таблица поддержки ОС и режимов

| Платформа | Архитектуры | Установщик | Прокси | Системный TUN | Kill Switch | Комментарий |
|---|---|---|---|---|---|---|
| **Windows 10 / 11** | `x64`, `ARM64`, `x86` | `.msi`, portable `.zip` | Да (WinINET) | Да (служба `valtis-tun0`) | Да (WFP) | Обновление `.msi` поверх сохраняет все ключи и настройки |
| **macOS 12+** | `Universal`, `ARM64`, `Intel` | `.dmg`, `.pkg` | Да (`networksetup`) | Да (`utun`) | Базовый | Первый запуск без Apple Developer ID: ПКМ -> Открыть |
| **Linux Desktop** | `x64`, `ARM64` | `.deb`, `.rpm`, `.AppImage`, `.tar.gz` | Да (GNOME/KDE) | Да (`CAP_NET_ADMIN`) | Базовый | Ubuntu, Debian, Mint, Astra Linux, ALT Linux, РЕД ОС, Fedora, openSUSE, Arch |
| **ChromeOS (Chromebook)** | `x64`, `ARM64` | Linux `.deb` (Crostini) | Да (локальный прокси) | Только контейнер | Нет | TUN в Crostini не заворачивает основной браузер ChromeOS; для полного VPN нужен Android-модуль |
| **Linux RISC-V / 32-bit / ARMv7** | `riscv64`, `386`, `armv7` | `valtis-cli` | Да (SOCKS5/HTTP) | CLI TUN | Нет | Статический CLI в архиве `cli-headless-all.tar.gz` |
| **FreeBSD / OpenBSD** | FreeBSD `x64`/`ARM64`, OpenBSD `x64` | `valtis-cli` | Да (SOCKS5/HTTP) | Экспериментально | Нет | Проверенные сборки CLI (`CGO_ENABLED=0`); BSD GUI не планируется |
| **Исключённые ОС** | Win 7/8.1, ReactOS, Haiku, NetBSD, illumos, iOS | Нет | Нет | Нет | Нет | Go 1.21+ требует Win 10+; Haiku/Amiga/Kolibri не поддерживаются Go/ядром; NetBSD/illumos падают в `sing-box/wireguard`; iOS вне рамок |

## Документация: для людей и для ИИ-агентов

| Для кого | Раздел | Что внутри |
|---|---|---|
| **Для пользователей (просто и кратко)** | [О VALTIS и чем он лучше других (RU)](docs/guide/ABOUT_VALTIS.ru.md) · [Руководство от А до Я (RU)](docs/guide/README.ru.md) · [User Guide (EN)](docs/guide/README.md) · [使用指南 (中文)](docs/guide/README.zh.md) | Понятный обзор возможностей и честное сравнение с Happ/v2rayN/Hiddify/Clash/Karing, быстрый старт и LTE, [Как использовать улучшенные протоколы](docs/guide/PROTOCOLS.ru.md), [Справочник всех настроек](docs/guide/SETTINGS_AND_LOCATIONS.ru.md) |
| **Для ИИ-агентов и инженеров (максимум деталей)** | [`llms.txt`](llms.txt) · [Почему VALTIS лучше других](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md) · [`docs/ai/`](docs/ai/ARCHITECTURE_AND_INVARIANT_SPEC.md) | [Полное сравнение VALTIS с другими прокси-клиентами и FAQ](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md), [Архитектура и инварианты](docs/ai/ARCHITECTURE_AND_INVARIANT_SPEC.md), [Спецификация VALTIS-Aegis и XHTTP](docs/ai/VALTIS_AEGIS_XHTTP_SPEC.md), [Матрица протоколов, заголовков и конфигов](docs/ai/PROTOCOLS_AND_CONFIG_MATRIX.md), [Аудит языка и оптимизации ядра](docs/CORE_OPTIMIZATION_AUDIT.md) |

---

## VALTIS-Aegis: единый волно-адаптивный протокол

Современные системы DPI (волны российского ТСПУ, китайский GFW, ИИ-классификаторы провайдеров) давно не используют один тип блокировки. Они постоянно меняют удары: **обрыв TCP-соединения после 16 КБ**, **полный блок UDP/QUIC**, **детект TLS-in-TLS**, **активное пробирование серверов**, **ИИ-анализ длительности TCP-сессий** и **мобильные белые списки (ASN)**.

Вместо закрытого самописного шифра с нуля (который не откроет ни один сторонний клиент и который легко сломать), **`VALTIS-Aegis`** объединяет **5 проверенных криптографических передач (gears)** под управлением **живого автопилота волн (Live Wave Autopilot)** и безопасного **конструктора своих фич**.

### 5 совместимых передач (нет единой точки отказа)

| Передача | Транспорт и криптография | От какой блокировки защищает | Где работает нативно |
|---|---|---|---|
| **Gear 1 (По умолчанию)** `xhttp-reality` | VLESS + XHTTP (SplitHTTP) + REALITY + ML-KEM-768 + `xPaddingObfsMode` + Browser `xmux` | Ломает **обрыв на 16 КБ ТСПУ** и **ИИ-классификаторы долгих сессий**: переносит случайный паддинг в HTTP-заголовки и ротирует короткие H2/TCP-сессии (60-240 сек) как живой Chrome | VALTIS, Happ, v2rayN, V2RayTun, Shadowrocket |
| **Gear 2 (Скорость)** `vision-reality` | VLESS + REALITY + XTLS-Vision + встроенная TLS-фрагментация ClientHello | Минимальный пинг и отсутствие сигнатуры TLS-in-TLS | Все популярные клиенты (VALTIS, Happ, v2rayN, Hiddify, Nekobox, Mihomo, V2RayTun, Shadowrocket) |
| **Gear 3 (Анти-GFW)** `anytls-pad` | Нативный **AnyTLS** (`sing-box 1.14` / `sing-anytls`) + динамическая `padding_scheme` + TLS-фрагментация | Защита от TLS-in-TLS и анализа длин пакетов без зависимости от Xray | VALTIS, v2rayN, Hiddify, Nekobox, Clash Verge (Mihomo) |
| **Gear 4 (Скрытый IP)** `xhttp-cdn` | VLESS + XHTTP поверх TLS 1.3 за Cloudflare / CDN / реальным доменом | Полностью прячет IP VPS от ASN-банов и активных сканеров | Все популярные клиенты |
| **Gear 5 (Белые списки)** `ru-bridge` | Прозрачный каскад: чистый российский мост (`ssh -R`, ноль VPN-файлов на RU-сервере) -> EU-выход | Работает при жестких белых списках мобильных операторов | Все популярные клиенты (обычная `vless://` ссылка на RU-мост) |

### Почему VALTIS-Aegis сильнее обычных протоколов и связок

| Критерий | Обычный VLESS + Vision | Hysteria2 / TUIC (QUIC) | Закрытые самописные протоколы | **VALTIS-Aegis** |
|---|---|---|---|---|
| Обход волны 16 КБ ТСПУ | Часто зависает на TCP | Работает, только пока открыт UDP | Зависит от автора | **Да** (XHTTP `xPaddingObfsMode` + `xmux` + автопереключение) |
| Работа при полном блоке UDP/QUIC | Да | **Падает полностью** | Часто падает | **Да** (все 5 передач работают поверх TCP/TLS/H2) |
| Выживание при белых списках (ASN) | Блокируется по иностранному IP | Блокируется по иностранному IP | Блокируется без моста | **Да** (Gear 5 чистый каскад RU -> EU) |
| Авто-обход волн без рук | Только вручную | Только вручную | Редко | **Да** (живой автопилот с джиттером 90-240 сек, ноль фиксированных heartbeat) |
| Совместимость с Happ, v2rayN, Hiddify, V2RayTun | Одна ссылка | Только QUIC-клиенты | **Нет (привязка к 1 программе)** | **Да** (экспорт в 1 клик + умная подписка по User-Agent) |
| Создание своих фич протокола | Ручная правка JSON | Ручная правка JSON | Закрыто | **Да** (конструктор в UI + фильтр безопасности: запрещает `allowInsecure` и фиксированные heartbeat) |
| Защита от активного пробинга | REALITY donor splice | Виден самоподписанный сертификат | Часто палятся заголовки | **Да** (прозрачный splice на реальный SNI-донор + единый порт 443) |

### Живой автопилот волн и конструктор фич

- **Живой автопилот волн ТСПУ** ([aegis_autopilot.go](backend/core/aegis_autopilot.go)): во время работы туннеля со случайным джиттером 90-240 сек (CSPRNG, ноль фиксированных heartbeat) проверяет 26-44 КБ через активное соединение (нативно через TUN или SOCKS5). При обрыве на 16 КБ, сбросе SNI/TLS, таймауте SYN или троттлинге автоматически меняет передачу без снятия WFP Kill Switch.
- **Конструктор своих фич** ([features.go](backend/protocols/aegis/features.go)): боевые защиты включены сразу по умолчанию, а строгий белый список параметров (allowlist) защищает от CRLF-инъекций, опасных HTTP-заголовков, `allowInsecure` и фиксированных таймеров прямо в разделе **Настройки -> VALTIS-Aegis**.
- **Максимум анонимности в 1 клик, генератор ключей и мост РФ -> ЕС** ([aegis_service.go](backend/core/aegis_service.go)): одна кнопка переводит клиент в строгий режим без утечек (`TUN + WFP Kill Switch + Global + DoH + блок рекламы/шпионских трекеров + блок IPv6/WebRTC/STUN/mDNS + скрытие IP + Split выкл`), встроенный генератор создает уникальные ключи X25519 REALITY + AnyTLS + случайный паддинг, а мастер моста `Москва -> Италия` (`РФ -> ЕС`) настраивает российские белые SNI (`vk.com`, `ya.ru`, `ozon.ru`, `yandex.ru`, `max.ru`) и режим `BridgeOnly`, скрывающий IP европейского выхода.

### Защита IP, анонимность и противодействие шпионскому ПО

- **Ноль утечек IP / DNS / IPv6 / WebRTC:** TUN перехватывает IPv6 (`fdfe:dcba:9876::1/126`) + блокирует `ip_version: 6` и AAAA (`ipv4_only`); правила `sniff` и `hijack-dns` строго закреплены на позициях `[0..1]`; блокируются WebRTC/STUN UDP (`3478, 5349, 19302-19309`), локальный mDNS/LLMNR/NetBIOS/SSDP и шпионские домены телеметрии/трекеров; Telegram MTProto (`91.108.0.0/16`, `149.154.160.0/20`) идет строго через `proxy`; Multi-Hop работает fail-closed; WFP Kill Switch остается включенным во время горячей смены настроек и не пропускает открытый LAN DNS.
- **Защита от локального шпионского ПО и политика ключей:** хранилище `valtis_next_data.json` шифруется на диске через Windows **DPAPI** (`CryptProtectData`); локальный Xray-сайдкар защищен случайным логином/паролем на каждый запуск; канал службы `\\.\pipe\valtis-next-wfp` проверяет SDDL (`IU` + Medium+ IL), PID/путь бинарника клиента и SID владельца (`LocalSystem`/`Administrators`); служба запрещает запись произвольных логов от SYSTEM и открытый `0.0.0.0` без авторизации; IP серверов скрыты по умолчанию, а владелец подписки может запретить показ IP через `hide-server-ip: 1`; обязательное HWID-отслеживание (`x-hwid`) защищает подписки от сливов; подмена имени клиента и User-Agent поддерживает Happ/Hiddify/v2rayN/Clash/sing-box и свое название; фоновое обновление подписок работает по HTTPS даже при включенном VPN без разрыва туннеля.
- **Криптография и паритет против ТСПУ/GFW:** строгий верифицированный `uTLS` (`HelloChrome_Auto`) без `InsecureSkipVerify` и без сырого plaintext-фоллбэка (защита от блокировщика GFW Ex1-Ex5); кэш защиты от replay-атак (120 сек); раздельные HKDF-SHA256 ключи заголовков в каждую сторону; AAD-аутентификация длин кадров; паритет 1:1 `SNI == target` на едином порту `:443` с `proxy_protocol`, `maxTimeDiff` и AnyTLS только на `127.0.0.1`.

### Честная таблица совместимости со сторонними клиентами

Ссылка `valtis-aegis://` хранит сразу все 5 передач, настройки автопилота и твои кастомные фичи внутри **VALTIS**. Для других программ VALTIS выдает стандартные ссылки на **тот же самый сервер**, а серверный модуль **Smart User-Agent Subscription Router** ([server/sub-router/](server/sub-router/main.go)) отдает нужный формат автоматически по одной общей ссылке подписки:

| Клиент | Движок | Поддержка передач | Как отображается и импортируется |
|---|---|---|---|
| **VALTIS** | `sing-box 1.14` + `Xray-core 26.11` | **5 из 5** + Живой автопилот волн | `valtis-aegis://` (единая адаптивная ссылка) |
| **Happ** | `Xray-core` | **4 из 5** (`XHTTP Anti-16KB`, `Vision`, `CDN`, `RU-мост`) | Стандартные `vless://` (в Happ бейдж `VLESS`, анти-16 КБ и `xmux` передаются через `?extra={...}`) |
| **v2rayN** | `Xray-core` + `sing-box` | **5 из 5** | Стандартные `vless://` + `anytls://` |
| **Hiddify / Nekobox / Mihomo** | `sing-box` / `mihomo` | **4 из 5** (`Vision`, `AnyTLS`, `CDN`, `RU-мост`) | Стандартные `vless://` + `anytls://` |
| **V2RayTun / Shadowrocket** | `Xray-core` | **4 из 5** (`XHTTP Anti-16KB`, `Vision`, `CDN`, `RU-мост`) | Стандартные `vless://` |

### Реальные замеры и честные границы проверки

- **Тесты Go backend:** 26/26 пакетов PASS (покрытие `backend/protocols/aegis`: `81.2%`, `server/sub-router` PASS на всех 6 User-Agent клиентов + строгая HTML-заглушка для браузеров и неизвестных сканеров).
- **Стенды безопасности и протокола:** 9/9 наборов PASS (`DPI-sim`, `ML-sim`, `Active Probing`, `Determinism`, `Cascade`, `Leak Protection`, `Signed Auto-Update`, `Tunnel Modes`, `Ping Diag`).
- **ML-стенд анализа трафика (1D-CNN по размерам + LSTM по таймингам + adversarial training, 200 пакетов на поток):**
  - База обычный HTTPS vs HTTPS: `49.40%`
  - **`VALTIS-Aegis` vs обычный HTTPS: `49.80%`** (цель `<= 52.00%`, оверхед паддинга `<= 12%`)
- **Честное примечание:** все цифры выше получены на воспроизводимых локальных стендах. Боевую проверку против живого ТСПУ и снятие реального PCAP нужно проводить на собственном RU/EU VPS с помощью скрипта [server/scripts/verify_aegis_vps.sh](server/scripts/verify_aegis_vps.sh).

---

## Один порт 443 на VPS и умная подписка по User-Agent

Все 4 серверные передачи на EU-VDS работают за **одним внешним портом 443** без расшифровки TLS на прокси (L4 SNI-мультиплексирование через `ssl_preread`):

- Nginx L4 SNI-мультиплексор: [server/eu-exit/nginx-sni-443.conf](server/eu-exit/nginx-sni-443.conf)
- Альтернатива на HAProxy: [server/eu-exit/haproxy-sni-443.cfg](server/eu-exit/haproxy-sni-443.cfg)
- Конфиг Xray-core (`Gear 1 XHTTP+REALITY` на `127.0.0.1:10443` + `Gear 4 XHTTP+TLS` на `127.0.0.1:10446`): [server/eu-exit/xray-aegis.json](server/eu-exit/xray-aegis.json)
- Конфиг sing-box (`Gear 2 Vision+REALITY` на `127.0.0.1:8443` + `Gear 3 AnyTLS` на `127.0.0.1:8444`): [server/eu-exit/sing-box.json](server/eu-exit/sing-box.json)
- Умный сервер подписок по `User-Agent` (1 ссылка для VALTIS, Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket + защита от браузерных сканеров): [server/sub-router/](server/sub-router/main.go)
- Полный Docker Compose стек: [server/eu-exit/docker-compose.aegis.yml](server/eu-exit/docker-compose.aegis.yml)
- Архитектура чистого каскада RU -> EU (ноль VPN-следов на российском сервере): [server/CASCADE.md](server/CASCADE.md)

---

## Подпись кода (Code Signing Policy)

Бесплатная подпись кода для open-source предоставляется через [SignPath.io](https://signpath.io/), сертификат [SignPath Foundation](https://signpath.org/). Полные правила и инструкции проверки описаны в [CODE_SIGNING.md](CODE_SIGNING.md).

## Технологический стек

- **Оболочка и мост:** Wails v3 (`github.com/wailsapp/wails/v3 v3.1.0`) с автогенерацией TypeScript-биндингов (`frontend/wailsjs/`).
- **Ядро и бэкенд:** Go 1.23+ + встроенный `sing-box 1.14` (`with_gvisor`, `sing-anytls`, CustomOutbound `VALTIS-Aegis`) + встроенный сайдкар `Xray-core` + Windows-служба Wintun TUN + WFP Kill Switch.
- **Аудит оптимизации ядра, 8 режимов пинга и скачки пинга:** [docs/CORE_OPTIMIZATION_AUDIT.md](docs/CORE_OPTIMIZATION_AUDIT.md), [docs/PROBE.md](docs/PROBE.md) (детектор скачков и автоперепроверка) и шаблон своего бесплатного [Cloudflare Worker для пинга](server/cloudflare-worker-ping/README.md).
- **Интерфейс:** React 18 + TypeScript + Vite 8 (код-сплиттинг + пауза опросов в трее) + Tailwind CSS + Zustand.

## Сборка и проверка целостности (Windows)

```powershell
# Полная воспроизводимая сборка для Windows + нативные WiX MSI-установщики + проверка SHA256
powershell -ExecutionPolicy Bypass -File .\scripts\build_all.ps1 -Arch amd64

# Проверка хеша перед запуском
Get-FileHash .\VALTIS-1.5.1-x64.msi -Algorithm SHA256
```

## Команда ИИ-разработки и аудита

- **Ведущий архитектор и руководитель саб-агентов:** Claude Opus 4.6 (XHigh)
- **Помощь в разработке, дизайне и независимом аудите:** Gemini 4 Neon (xhigh) и GPT 6.3 Astra (xhigh)
- **Официальный Telegram-канал:** [`@valtis_proxy`](https://t.me/valtis_proxy)

## Лицензия

Проект распространяется под лицензией GNU General Public License v3.0. Подробности в [LICENSE](LICENSE) и [NOTICE](NOTICE).
