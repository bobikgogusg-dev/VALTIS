# VALTIS Settings & Locations Handbook (A to Z)

**English** | [Русский](SETTINGS_AND_LOCATIONS.ru.md) | [中文](SETTINGS_AND_LOCATIONS.zh.md) | [Back to User Guide](README.md) | [AI Config Matrix](../ai/PROTOCOLS_AND_CONFIG_MATRIX.md)

## 1. Main Screen & Locations

### Traffic Counter Bar (Above Locations, Happ/Incy-Style)
- Displays live tunnel throughput (`↓` / `↑`), mini speed sparkline, and persistent cumulative lifetime download/upload totals.
- **Custom User-Named Counters (up to 3):** Click **+ Counter**, enter any label (e.g., `Mobile LTE`, `Work`, `Monthly Cap`). Pause/resume, rename, reset, or delete anytime. Stored encrypted at rest via Windows DPAPI.

### Subscriptions, Unlimited Descriptions & Quick Links
- **Multi-Subscription Workspace:** Pin subscriptions to the top, collapse/expand groups, refresh individually, or delete into a 7-day recoverable archive.
- **Unlimited Key Descriptions:** No truncation limit in backend or UI. Long multiline descriptions show 3 clean lines with an **Expand / Collapse** toggle.
- **Quick Links:** Cabinet, support, Telegram, renewal, and announcement buttons are auto-extracted from headers and description URLs.

### Location IP Hiding & Owner IP Lock Policy
- **Hidden by Default:** Server IPs are masked (`•••.•••.•••.•••`) to protect privacy on screen and screenshots.
- **Owner-Locked Subscriptions (`hide-server-ip: 1`):** When a key owner disables IP visibility, VALTIS enforces it strictly for that subscription, shows a lock badge with an honest `(i)` explanation button, and disables raw URI/QR/JSON export for its nodes.
- **Unlocked Subscriptions:** Other subscriptions without an owner lock remain freely toggleable with the eye button so you can inspect IPs whenever permitted.

### Honest 8-Mode Ping, 1-Click Availability & Top-Down Order
- **Quick Ping (Top-5 Honest Methods + 3 Extra Modes):** Defaults to **Cloudflare 204 (`cloudflare_204`, Top #1)** over the real encrypted tunnel (strict `2xx`, zero redirects) and checks locations **top-to-bottom (`top_down`)** by default. Switch modes directly from the toolbar or **Settings -> Ping & Probe**:
  1. `Cloudflare 204` (Top #1, Default)
  2. `Cloudflare Trace + POP` (Top #2, verifies real HTTPS and displays the exit POP tag like `CF:FRA`)
  3. `Google gstatic 204` (Top #3)
  4. `Dual Check (Cloudflare + Google)` (Top #4, zero false positives)
  5. `Custom Cloudflare Worker` (Top #5, deploy your own free Worker from `server/cloudflare-worker-ping/worker.js`)
  6. `Availability Only` (1-click **Availability** button: fast `1.8s` alive/dead check showing `Available (OK)` / `Unavailable`)
  7. `Protocol / TLS Handshake`
  8. `TCP Only` (explicitly marked as potentially misleading when DPI resets TLS)
- **Configurable Order, Spike Auto-Recheck & `(i)` Guides:** Choose `top_down` (default), `bottom_up`, `fastest_first`, or `interleaved`. Sudden ping spikes are automatically detected against each location's previous baseline and jitter; configure `Recheck & Mark` (default), `Mark Only`, or `Off` plus custom `+ms` / multiplier thresholds (`+80ms / x2.0` default), with inline `(i)` explanations on spiked rows.
- **Full Probe (click latency badge):** Streams TCP -> TLS -> Protocol -> optional ICMP layers, plus a manual **Speed Test** button.
- **Per-Location Customization (Right-Click):** Rename, custom SVG flag/icon/image, card dividers/badges/fonts, tags, groups, drag-and-drop ordering, Raw JSON editor, and 7-day deleted archive restore.

---

## 2. All Settings Tabs (A to Z)

- **Security:** Handshake shield (uTLS + ClientHello fragment + TFO off), Anti-16KB TLS record split, ON/OFF Transition Guard, WFP Kill Switch (`ValtisNext` service), DNS Fail-Closed, IPv6 block, and DNS/IPv6/WebRTC leak tests.
- **VALTIS-Aegis:** 5-gear selector, 1-click Maximum Privacy preset, X25519 REALITY + AnyTLS key generator, RU -> EU bridge wizard (`BridgeOnly`), Live Wave Autopilot status, and Custom Feature constructor.
- **Tunnel:** Mode selector (`TUN valtis-tun0`, `Mixed`, `System Proxy`, `SOCKS5`, `HTTP`, `TProxy`), ports, TUN service installer, 9-step diagnostics, and LAN sharing (with anti-LAN-SSRF guard).
- **Key & Locations:** Subscription expiry dates, quota bars, alive/dead counts, device HWID, and 7-day archive recovery.
- **Routing:** Presets (`Smart`, `RU Direct`, `Global`, `Direct`, `Custom`), 1-click toggles (RU Direct, YouTube, Discord, ChatGPT/AI, Telegram, AdBlock, **Anti-Spyware / Trackers**), binary `.srs` rule-set sync, Multi-Hop (`Entry -> Exit`), per-subscription routing profile, and live rule evaluator.
- **Split Tunneling:** Per-process Windows routing (`off` / `bypass` / `on`).
- **DNS:** DoH presets (Cloudflare, Google, Quad9, Custom), FakeDNS, split RU DNS, ad + spyware DNS sinkhole, and `ipv4_only` strategy.
- **Connections:** Live flow table by process/domain, per-connection kill, and 1-click add-to-routing-rules.
- **Automation:** Auto-Select, Auto-Switch on degradation, OS startup auto-connect (`HKCU Run`), **Background Subscription Auto-Refresh** (runs with +/-2h jitter even while VPN is connected without dropping the tunnel), and Auto-Protocol (Wi-Fi/LTE/5G).
- **Ping & Probe / Packets / Customization:** All 8 ping modes (Top-5 honest + Availability-Only + Handshake + TCP) with `(i)` guides, execution order (`top_down` default), ping spike handling (`recheck` / `mark_only` / `off`) & thresholds, custom Cloudflare Worker URL, Full Probe layers, MTU (auto-clamped `<= 1360` on LTE/5G), padding budget (`<= 15%`), uTLS fingerprint, SNI donor pool, and card styling.
- **Statistics / Core Logs / Notifications / Shortcuts / Provider:** Charts, sanitized log export, toast & OS notifications, hotkeys (`Ctrl+K`, `Ctrl+,`, `Ctrl+Shift+C`, `Ctrl+R`, `Ctrl+Q`), and signed Provider Mode.
- **System:** **Animations ON/OFF**, **Default IP Hiding**, **Mandatory HWID Binding** (always enabled, cannot be disabled, `(i)` info button), **Client Identity / User-Agent Spoofing** (VALTIS, Happ, Hiddify Next, v2rayN, Clash Meta, sing-box, or custom name), **Window Width & Height Customization** (presets + exact inputs + edge dragging), Close-to-Tray, Proxy Guard, Battery Mode, RU/EN language, `.valtis-backup` / WebDAV sync, Ed25519 signed updates, and opt-in scrubbed crash reporting.

## Per-Subscription TSPU 16 KB Protection & Owner Governance

- **Per-subscription TSPU 16 KB tuning:** Inside **Security**, pick any subscription (or Global for standalone keys) to tune TLS Handshake Shield, 16 KB Record Split (`sing-box`), REALITY-safe `1-3` packet fragmentation + `XHTTP Padding Obfs` (`Xray-core`), fragment length/delay, and uTLS fingerprint.
- **Key-admin lock gate:** When a subscription owner sends `lock-tspu-settings: 1` (plus optional `lock-tspu-reason`), VALTIS enforces the lock strictly in the Go backend and displays a clear banner showing which key admin locked it, with a **Back** button and an instant multi-subscription switcher showing which other subscriptions are editable or also locked.
- **Pins, ordering, and hashtags:** Subscriptions support pinning, up/down sequence ordering, and `#hashtags` (both owner defaults via `sub-pinned`, `sub-order`, `sub-tags`, `hide-server-ip`, `traffic-bar-1..3` and user edits preserved across refreshes).
