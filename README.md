# VALTIS

**Language / Язык / 语言:** **English** | [Русский](README.ru.md) | [中文](README.zh.md)  
**Quick Links:** [Latest Release (`v1.5.1 BETA`)](https://github.com/bobikgogusg-dev/VALTIS/releases/latest) | [About & Why VALTIS (RU)](docs/guide/ABOUT_VALTIS.ru.md) | [Why VALTIS vs Others (EN)](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md) | [User Guide A-Z](docs/guide/README.md) | [Changelog (EN/RU/中文)](CHANGELOG.md) | [For AI Agents (`llms.txt`)](llms.txt) | [Telegram (`@valtis_proxy`)](https://t.me/valtis_proxy)

Open-source cross-platform desktop VPN client (**Windows 10/11, Linux incl. Astra Linux / ALT Linux / RED OS, macOS + Headless CLI**) built on **Wails v3 + Go + React/TypeScript** with an embedded **sing-box 1.14** core (including native **AnyTLS**), bundled **Xray-core** sidecar (XHTTP + ML-KEM-768 + shared batch prober), native **Wintun TUN** Windows service / Linux `CAP_NET_ADMIN` TUN / macOS `networksetup` & `utun`, WFP Kill Switch, **two curated UI modes (`Minimalist` default + `Maximally Expanded Pro` in 1 click)**, deterministic smart routing (`.srs` rule-sets, Multi-Hop, split tunneling, anti-spyware blocking), **11-mode honest Ping 2.0 & Availability engine** (default **Clash #2**, **VALTIS Smart 2.0**, strict Custom URL, 6 display styles, compact `?` click-to-reping errors), **smart 1-click location select/switch** (configurable), **Maximum Anonymity mode** (grays out non-IP-hiding exits, RU bridges, whitelists/LTE, direct proxies, and auto-balancers with instant 1-click return), **pure `Valtis/1.5.1` default client identity**, **subscription owner announcements Bell (`!`) & mandatory notices**, **paid-key entitlements & isolated per-subscription locks** (adding a 2nd key never resets the 1st), **5 studio CC0 sound packs** (+ user `.wav`/`.mp3`/`.ogg` upload + DND + templates), **Obsidian Glass UI customization** (58 curated wallpapers: 43 3D + 15 2D 8K + up to 10 custom uploads, OFF by default with instant ON/OFF toggle & panel transparency control, optional auto-accent sync, 5 surface themes, 3 corner styles, density, font scale, column/flag/widget toggles), interactive **Beginner Tour & FAQ**, interactive Natural Earth 50m HD 3D/2D route map with connection animation, fullscreen mode & Day/Night layer, strict proxy-only & per-location traffic counters (+ up to 3 custom counters), background subscription refresh while VPN is connected, and the unified wave-adaptive **`VALTIS-Aegis`** protocol (`valtis-aegis://`).

> **Platform scope:** Windows 10/11 (`x64`, `ARM64`, `x86` 32-bit via `.msi` in-place upgrade + portable `.zip`), Linux (`x64`, `ARM64` via `.deb` for Ubuntu/Debian/Mint/Astra Linux/ChromeOS Crostini, `.rpm` for Fedora/RHEL/RED OS/ALT Linux/openSUSE, `.AppImage`, `.tar.gz`), macOS 12+ (`Apple Silicon`, `Intel`, `Universal` via `.dmg`, `.pkg`), plus headless `valtis-cli` (13 targets: `linux-x64/arm64/386/armv7/riscv64`, `freebsd-x64/arm64`, `openbsd-x64`, `macos`, `windows`). **iOS, Windows 7/8.1, ReactOS, Haiku, NetBSD, and Solaris/illumos are explicitly unsupported.**

## Why VALTIS Is Better Than Other Proxy Clients

- **Where VALTIS wins overall:** 100% open source (**GPLv3**, **0 telemetry**), embeds **both `sing-box 1.14` and `Xray-core`** with automatic core selection (no manual switching), runs **11 honest client ping modes** in one place (default Clash #2, VALTIS Smart 2.0, Happ, Karing, v2rayN, Hiddify, Incy, strict Custom URL), and ships the 5-gear wave-adaptive **`VALTIS-Aegis`** protocol with live anti-DPI autopilot.
- **Why it is top for everyday users:**
  - **Paste key and go:** clean **Minimalist** mode by default (1-click **Paste & Connect**, portal Ping switcher right on the home screen, 14 core Settings tabs + `More (4)`) and 1-click **Pro** mode (3D/2D animated route map, traffic counters, Exit IP tester, 58 wallpapers OFF by default, 5 CC0 sound packs).
  - **Zero-leak protection:** atomic fail-closed **WFP Kill Switch** (Windows), IPv6/WebRTC/STUN/tracker blocking, DPAPI encrypted storage, and 1-click **Maximum Anonymity** mode (grays out RU exits, bridges, whitelists/LTE, direct proxies, and auto-balancers; restores previous settings on return).
  - **Flexible & safe networking:** system **TUN** without UAC prompts (via `ValtisNext` service) OR 1-click **Ordinary Proxy without TUN** (no admin rights), clean non-blocking disconnect that never breaks another VPN client's proxy, strict multi-key isolation (auto mode never wastes LTE quota), and in-place `.msi` upgrades that preserve all keys.
- **Why it is top for VPN owners & key admins:**
  - **Anti-leak key protection:** `hide-server-ip: 1` inside the core (UI, logs, probes, notifications, backups), independent `lock-export: 1` (blocks URI, QR, JSON, pool, backup, archive restore), mandatory `x-hwid`, and pure `Valtis/1.5.1` default User-Agent.
  - **Per-subscription locks & direct user channel:** granular section locks (`lock-routing`, `lock-dns`, `lock-tunnel`, `lock-tspu`, `lock-ping`, `lock-split`, `lock-customization`, `lock-speedtest`, `lock-autoswitch`, `allowed-protocols`), **Announcements Bell (`valtis-updates`, optional `mandatory`)**, tariff badges (`valtis-plan`), up to 3 quota bars (including LTE), Ed25519 Whitelabel, custom CF Worker ping, and 1-link **Smart User-Agent Router** for all major clients.
- **Read full breakdown & honest limits:** [О VALTIS для пользователей и админов (RU)](docs/guide/ABOUT_VALTIS.ru.md) | [Full Comparison Matrix & FAQ (EN)](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md)

## Smart Auto-Install (Auto-Detects OS, Distro & Arch + SHA-256 Verify)

- **Windows 10/11 (PowerShell, x64 / ARM64 / x86):**
  ```powershell
  irm https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.ps1 | iex
  ```
- **Linux (Ubuntu, Debian, Mint, Astra Linux, ALT Linux, RED OS, Fedora, openSUSE, Arch, ChromeOS Crostini, RISC-V) + macOS + FreeBSD + OpenBSD** *(on OpenBSD run `doas pkg_add curl bash` first)*:
  ```bash
  curl -fsSL https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.sh | bash
  ```

### Platform Support Matrix (Honest Capabilities)

| Platform | Architectures | Installer | Proxy Mode | System TUN | Kill Switch | Notes |
|---|---|---|---|---|---|---|
| **Windows 10 / 11** | `x64`, `ARM64`, `x86` | `.msi`, portable `.zip` | Yes (WinINET) | Yes (`valtis-tun0` service) | Yes (WFP) | In-place MSI upgrade preserves all keys & settings |
| **macOS 12+** | `Universal`, `ARM64`, `Intel` | `.dmg`, `.pkg` | Yes (`networksetup`) | Yes (`utun`) | Advisory | First launch without Apple Developer ID: Right-Click -> Open |
| **Linux Desktop** | `x64`, `ARM64` | `.deb`, `.rpm`, `.AppImage`, `.tar.gz` | Yes (GNOME/KDE) | Yes (`CAP_NET_ADMIN`) | Advisory | Ubuntu, Debian, Mint, Astra Linux, ALT Linux, RED OS, Fedora, openSUSE, Arch |
| **ChromeOS (Chromebook)** | `x64`, `ARM64` | Linux `.deb` (Crostini) | Yes (local proxy) | Container only | No | Crostini TUN does not route host ChromeOS traffic directly; full system VPN requires Android layer |
| **Linux RISC-V / 32-bit / ARMv7** | `riscv64`, `386`, `armv7` | `valtis-cli` | Yes (SOCKS5/HTTP) | CLI TUN | No | Static zero-CGO CLI inside `cli-headless-all.tar.gz` |
| **FreeBSD / OpenBSD** | FreeBSD `x64`/`ARM64`, OpenBSD `x64` | `valtis-cli` | Yes (SOCKS5/HTTP) | Experimental | No | Verified `CGO_ENABLED=0` CLI builds; BSD GUI is not planned |
| **Excluded OSes** | Win 7/8.1, ReactOS, Haiku, NetBSD, illumos, iOS | Not built | No | No | No | Go 1.21+ requires Win 10+; Haiku/Amiga/Kolibri lack Go/VPN stack; NetBSD/illumos fail in `sing-box/wireguard`; iOS out of scope |

## Documentation Hub (Humans vs AI Agents)

| Audience | Start Here | What You Get |
|---|---|---|
| **Users (Plain & Concise)** | [About & Why VALTIS (RU)](docs/guide/ABOUT_VALTIS.ru.md) · [User Guide A-Z (EN)](docs/guide/README.md) · [Руководство (RU)](docs/guide/README.ru.md) · [使用指南 (中文)](docs/guide/README.zh.md) | Plain-language overview & comparison with other clients, quickstart MSI setup, [Protocols & How-To Guide](docs/guide/PROTOCOLS.md) (`VALTIS-Aegis` XHTTP + AUTO/LTE-AUTO JSON + all 12+ protocols), [Settings & Locations A-Z](docs/guide/SETTINGS_AND_LOCATIONS.md) |
| **AI Agents & Engineers (Full Technical Spec)** | [`llms.txt`](llms.txt) · [Why VALTIS vs Other Clients](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md) · [`docs/ai/`](docs/ai/ARCHITECTURE_AND_INVARIANT_SPEC.md) | [Why VALTIS Outperforms Other Proxy Clients (FAQ & Matrix)](docs/ai/WHY_VALTIS_VS_OTHER_CLIENTS.md), [Architecture & Invariants](docs/ai/ARCHITECTURE_AND_INVARIANT_SPEC.md), [VALTIS-Aegis & XHTTP Spec](docs/ai/VALTIS_AEGIS_XHTTP_SPEC.md), [Protocols, Headers & Config Matrix](docs/ai/PROTOCOLS_AND_CONFIG_MATRIX.md), [Core Optimization Audit](docs/CORE_OPTIMIZATION_AUDIT.md) |

---

## VALTIS-Aegis: Unified Wave-Adaptive Protocol

Modern DPI systems (Russian TSPU waves, Chinese GFW, ISP ML classifiers) do not rely on a single blocking technique. They rotate attacks: **16 KB TCP stream stalls**, **UDP/QUIC drops**, **TLS-in-TLS fingerprinting**, **active server probing**, **ML flow-longevity classification**, and **mobile ASN whitelists**.

Instead of inventing an unproven closed cipher that no other client can open, **`VALTIS-Aegis`** unifies **5 audited, standards-compliant transport gears** behind one adaptive controller (**Live Wave Autopilot**) and a safe **Custom Feature Constructor**.

### 5 Interoperable Gears (Zero Single Point of Failure)

| Gear | Transport & Crypto | Primary Defense | Works Natively In |
|---|---|---|---|
| **Gear 1 (Default)** `xhttp-reality` | VLESS + XHTTP (SplitHTTP) + REALITY + ML-KEM-768 + `xPaddingObfsMode` + Browser `xmux` | Defeats **16 KB TSPU stalls** and **ML long-flow classifiers** by rotating short Chrome-like H2/TCP sessions (60-240s) and moving random padding into HTTP headers | VALTIS, Happ, v2rayN, V2RayTun, Shadowrocket |
| **Gear 2 (Speed)** `vision-reality` | VLESS + REALITY + XTLS-Vision + in-core TLS ClientHello fragmentation | Lowest latency, zero TLS-in-TLS signature | All popular clients (VALTIS, Happ, v2rayN, Hiddify, Nekobox, Mihomo, V2RayTun, Shadowrocket) |
| **Gear 3 (Anti-GFW)** `anytls-pad` | Native **AnyTLS** (`sing-box 1.14` / `sing-anytls`) + dynamic `padding_scheme` + TLS fragmentation | Defeats TLS-in-TLS and packet-length classifiers without Xray | VALTIS, v2rayN, Hiddify, Nekobox, Clash Verge (Mihomo) |
| **Gear 4 (Hidden IP)** `xhttp-cdn` | VLESS + XHTTP over TLS 1.3 behind Cloudflare / CDN / real web domain | Completely hides VPS IP from ASN bans and active probers | All popular clients |
| **Gear 5 (Whitelists)** `ru-bridge` | Transparent RU Whitelisted Entry -> Reverse SSH (`ssh -R`, zero VPN files on RU VM) -> EU Exit | Survives strict mobile ASN whitelists | All popular clients (standard `vless://` pointing to RU bridge) |

### Why VALTIS-Aegis Is Stronger Than Single-Protocol Setups

| Capability | Plain VLESS + Vision | Hysteria2 / TUIC (QUIC) | Closed Proprietary Protocols | **VALTIS-Aegis** |
|---|---|---|---|---|
| Survives 16 KB TCP TSPU wave | Often stalls on TCP | Bypassed if UDP is open | Depends on author | **Yes** (XHTTP `xPaddingObfsMode` + `xmux` + auto-shift) |
| Survives total UDP/QUIC block | Yes | **Broken** | Often broken | **Yes** (100% TCP/TLS/H2 gears) |
| Survives mobile ASN whitelists | Blocked by foreign IP | Blocked by foreign IP | Blocked without relay | **Yes** (Gear 5 clean RU-EU cascade) |
| Live automatic wave adaptation | Manual switch only | Manual switch only | Rare | **Yes** (jittered background Wave Autopilot, zero fixed heartbeats) |
| Works in Happ, v2rayN, Hiddify, V2RayTun | Single link | Only QUIC clients | **No (locked to 1 app)** | **Yes** (1-click export + Smart User-Agent subscription) |
| User/provider custom features | Manual raw JSON | Manual raw JSON | Closed | **Yes** (UI constructor with security guardrails: blocks `allowInsecure` and fixed heartbeats) |
| Active probing camouflage | REALITY donor splice | Self-signed cert visible | Often fingerprintable | **Yes** (transparent donor splice + single-port 443 L4 SNI mux) |

### Live Wave Detector Autopilot & Custom Features

- **Live Wave Autopilot** ([aegis_autopilot.go](backend/core/aegis_autopilot.go)): runs on a CSPRNG-seeded jittered schedule (90-240s, zero fixed heartbeat intervals) while connected, probes 26-44 KB across rotated HTTPS endpoints through the active tunnel (native over TUN or via SOCKS5), detects 16 KB stalls, TLS/SNI resets, SYN timeouts, and flow throttling, then hot-reloads the tunnel onto the next configured gear while keeping the WFP Kill Switch armed.
- **Custom Feature Constructor** ([features.go](backend/protocols/aegis/features.go)): ships with battle-tuned protections enabled by default and uses a strict per-category allowlist (blocking CRLF injection, forbidden HTTP headers, `allowInsecure`, and fixed heartbeats) right inside **Settings -> VALTIS-Aegis**.
- **1-Click Maximum Privacy, Keygen & RU -> EU Bridge** ([aegis_service.go](backend/core/aegis_service.go)): switch the entire client in one click to zero-leak anonymity mode (`TUN + WFP Kill Switch + Global + DoH + Block Ads/Spyware/Trackers + Block IPv6/WebRTC/STUN/mDNS + Hidden IPs + Split OFF`), generate unique X25519 REALITY + AnyTLS + randomized padding keys, or configure a hardened `Moscow -> Italy` (`RU -> EU`) bridge with domestic whitelisted SNIs (`vk.com`, `ya.ru`, `ozon.ru`, `yandex.ru`, `max.ru`) and `BridgeOnly` mode that never exposes your EU exit IP.

### Red-Team Anonymity, IP-Leak & Anti-Spyware Hardening

- **Zero-Leak Tunnel & Routing:** IPv6 ULA capture (`fdfe:dcba:9876::1/126`) + `ip_version: 6` reject + `ipv4_only` DNS strategy; `sniff` and `hijack-dns` strictly pinned at rules `[0..1]`; WebRTC/STUN UDP (`3478, 5349, 19302-19309`) and LAN broadcast/mDNS/LLMNR/NetBIOS/SSDP rejected; anti-spyware & OS/tracker domain blocking enabled by default; Telegram MTProto CIDRs (`91.108.0.0/16`, `149.154.160.0/20`) routed through `proxy` instead of RU Direct; Multi-Hop fails closed; WFP Kill Switch stays armed across hot-reloads and omits blanket RFC1918 LAN DNS permits.
- **Anti-Spyware, IP Policy & Local Host Defense:** `valtis_next_data.json` encrypted at rest via Windows **DPAPI** (`CryptProtectData`); loopback Xray sidecar enforces per-launch random SOCKS5 credentials; Named Pipe `\\.\pipe\valtis-next-wfp` enforces `IU` + Medium+ Mandatory Integrity SDDL plus bidirectional PID/binary and owner-SID (`LocalSystem`/`Administrators`) verification against pipe squatting; SYSTEM TUN host disables arbitrary log file paths and unauthenticated `0.0.0.0` listeners; server IPs are hidden by default and subscription owners can lock IP visibility per key via `hide-server-ip: 1`; mandatory device HWID binding (`x-hwid`) protects provider subscriptions; optional client identity / User-Agent spoofing supports Happ/Hiddify/v2rayN/Clash/sing-box/custom names; subscription fetch enforces HTTPS-only with cross-origin header stripping and works cleanly in the background while VPN is connected.
- **Cryptography & Anti-DPI Parity:** Strict verified `uTLS` (`HelloChrome_Auto`) with zero `InsecureSkipVerify` or raw plaintext fallback (prevents China GFW Ex1-Ex5 fully-encrypted blocking); 120s ClientHello replay cache; distinct HKDF-SHA256 directional length-header keys (eliminates two-time pad); AAD-authenticated frame lengths; 1:1 REALITY `SNI == target` parity on single-port `:443` SNI mux with `proxy_protocol` + `maxTimeDiff` + loopback-only AnyTLS.

### Honest Cross-Client Compatibility

`valtis-aegis://` carries all 5 gears, Wave Autopilot settings, and custom features in one URI inside **VALTIS**. For third-party clients, VALTIS exports standard links pointing to the **exact same VPS**, and the bundled **Smart User-Agent Subscription Router** ([server/sub-router/](server/sub-router/main.go)) serves one subscription URL that automatically adapts to each client:

| Client | Engine | Supported Gears | Import Format |
|---|---|---|---|
| **VALTIS** | `sing-box 1.14` + `Xray-core 26.11` | **5 / 5** + Live Wave Autopilot | `valtis-aegis://` |
| **Happ** | `Xray-core` | **4 / 5** (`XHTTP Anti-16KB`, `Vision`, `CDN`, `RU-Bridge`) | Standard `vless://` (shown as `VLESS` with `?extra={xmux, xPaddingObfsMode, ...}`) |
| **v2rayN** | `Xray-core` + `sing-box` | **5 / 5** | Standard `vless://` + `anytls://` |
| **Hiddify / Nekobox / Mihomo** | `sing-box` / `mihomo` | **4 / 5** (`Vision`, `AnyTLS`, `CDN`, `RU-Bridge`) | Standard `vless://` + `anytls://` |
| **V2RayTun / Shadowrocket** | `Xray-core` | **4 / 5** (`XHTTP Anti-16KB`, `Vision`, `CDN`, `RU-Bridge`) | Standard `vless://` |

### Verified Benchmarks & Honest Validation Scope

- **Go backend tests:** 26/26 backend packages PASS (`backend/protocols/aegis` statement coverage: `81.2%`, `server/sub-router` PASS across all 6 client User-Agents + strict browser/unknown decoy).
- **Security & protocol harnesses:** 9/9 test suites PASS (`DPI-sim`, `ML-sim`, `Active Probing`, `Determinism`, `Cascade`, `Leak Protection`, `Signed Auto-Update`, `Tunnel Modes`, `Ping Diag`).
- **ML traffic analysis harness (1D-CNN size head + LSTM timing head + adversarial training, 200 packets/flow):**
  - Baseline legitimate HTTPS vs HTTPS: `49.40%`
  - **`VALTIS-Aegis` vs legitimate HTTPS: `49.80%`** (target `<= 52.00%`, max padding overhead `<= 12%`)
- **Transparency note:** All benchmark numbers above come from local reproducible test harnesses. Live validation against real ISP TSPU equipment and real-world PCAP capture must be executed on your own RU/EU VPS using [server/scripts/verify_aegis_vps.sh](server/scripts/verify_aegis_vps.sh).

---

## Single-Port 443 VPS Deployment & Smart Subscription

All 4 EU server gears run behind **one public TCP port 443** with zero TLS termination via L4 SNI multiplexing (`ssl_preread`):

- Nginx L4 SNI multiplexer: [server/eu-exit/nginx-sni-443.conf](server/eu-exit/nginx-sni-443.conf)
- HAProxy alternative: [server/eu-exit/haproxy-sni-443.cfg](server/eu-exit/haproxy-sni-443.cfg)
- Xray-core server config (Gear 1 XHTTP+REALITY on `127.0.0.1:10443` + Gear 4 XHTTP+TLS on `127.0.0.1:10446`): [server/eu-exit/xray-aegis.json](server/eu-exit/xray-aegis.json)
- sing-box server config (Gear 2 Vision+REALITY on `127.0.0.1:8443` + Gear 3 AnyTLS on `127.0.0.1:8444`): [server/eu-exit/sing-box.json](server/eu-exit/sing-box.json)
- Smart User-Agent subscription server (1 URL for VALTIS, Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket + browser decoy): [server/sub-router/](server/sub-router/main.go)
- Full Docker Compose stack: [server/eu-exit/docker-compose.aegis.yml](server/eu-exit/docker-compose.aegis.yml)
- Clean RU-EU cascade blueprint (zero VPN binaries on RU entry VM): [server/CASCADE.md](server/CASCADE.md)

---

## Code Signing Policy

Free code signing provided by [SignPath.io](https://signpath.io/), certificate by [SignPath Foundation](https://signpath.org/). See [CODE_SIGNING.md](CODE_SIGNING.md) for the complete signing policy and verification instructions.

## Tech Stack

- **Desktop Shell & Bridge:** Wails v3 (`github.com/wailsapp/wails/v3 v3.1.0`) with generated TypeScript bindings (`frontend/wailsjs/`).
- **Backend & Core:** Go 1.23+ + embedded `sing-box 1.14` (`with_gvisor`, `sing-anytls`, `VALTIS-Aegis` CustomOutbound) + bundled `Xray-core` sidecar + Wintun TUN Windows Service + WFP Kill Switch.
- **Frontend:** React 18 + TypeScript + Vite 8 + Tailwind CSS + Zustand.

## Repository Documentation

- [INVARIANTS.md](INVARIANTS.md) - Non-negotiable engineering and security invariants.
- [ARCHITECTURE.md](ARCHITECTURE.md) - System architecture, module boundaries, and design decisions.
- [backend/protocols/aegis/wire-spec.md](backend/protocols/aegis/wire-spec.md) - Complete `VALTIS-Aegis` wire specification.
- [docs/THREAT_MODEL.md](docs/THREAT_MODEL.md) - Threat matrix (passive DPI, active probing, ML analysis, whitelists).
- [docs/ROUTING.md](docs/ROUTING.md) - Deterministic routing hierarchy, split DNS, app split-tunneling, and fallback cascade.
- [docs/CORE_OPTIMIZATION_AUDIT.md](docs/CORE_OPTIMIZATION_AUDIT.md) - Language & core optimization audit (Go/sing-box/Xray/Wails, shared batch Xray prober, GOMEMLIMIT, tray CPU pause, Vite code-splitting).
- [docs/PROBE.md](docs/PROBE.md) - 8-Mode Honest Ping & Availability Engine, Top-5 methods, configurable execution order (`top_down` default), ping spike detection & auto-recheck, and [Cloudflare Worker template](server/cloudflare-worker-ping/README.md).
- [docs/DECISIONS.md](docs/DECISIONS.md) - Architecture Decision Records (ADR log).

## Build & Run (Windows)

```powershell
# Full reproducible multi-arch Windows build + native WiX MSI installers + SHA256 verification
powershell -ExecutionPolicy Bypass -File .\scripts\build_all.ps1 -Arch amd64

# Development mode (hot reload)
cd frontend && npm install && cd ..
wails3 generate bindings -ts -d frontend/wailsjs
wails3 dev
```

## Antivirus, SmartScreen & Verification

Official Windows installers (`VALTIS-*-x64.msi`, `arm64.msi`, `x86.msi`) are native Windows Installer packages executed by Microsoft `msiexec.exe` (no self-extracting `%TEMP%` wrapper). Release builds are produced via [`.github/workflows/release.yml`](.github/workflows/release.yml) and configured for Authenticode signing via **SignPath Foundation** (see [CODE_SIGNING.md](CODE_SIGNING.md)).

```powershell
# Always verify SHA-256 against SHA256SUMS.txt
Get-FileHash .\VALTIS-1.5.1-x64.msi -Algorithm SHA256

# For SignPath-signed releases, verify Authenticode status is Valid
Get-AuthenticodeSignature .\ValtisNext.exe
```

## AI Engineering & Audit Credits

- **Lead Architect & Subagent Orchestrator:** Claude Opus 4.6 (XHigh)
- **Co-Engineering, Visual Design & Independent Audits:** Gemini 4 Neon (xhigh), GPT 6.3 Astra (xhigh)
- **Official Telegram Channel:** [`@valtis_proxy`](https://t.me/valtis_proxy)

## License

Licensed under the GNU General Public License v3.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
