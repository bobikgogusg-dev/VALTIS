# Protocols in VALTIS: How to Use VALTIS-Aegis (XHTTP) & All Supported Formats

**English** | [Русский](PROTOCOLS.ru.md) | [中文](PROTOCOLS.zh.md) | [Back to User Guide](README.md) | [AI Technical Spec](../ai/VALTIS_AEGIS_XHTTP_SPEC.md)

## Why VALTIS-Aegis Exists (Tuned XHTTP + 5-Gear Adaptive Profile)

Single-transport VPNs fail whenever censors rotate blocking methods:
- **16 KB TCP Stalls:** Drop long TCP flows right after the first 16-24 KB.
- **UDP/QUIC Blocks:** Kill Hysteria2, TUIC, and WireGuard completely.
- **ML Traffic Classifiers:** Detect VPNs via long-lived flows, fixed heartbeat intervals, and uniform packet sizes.
- **Mobile ASN Whitelists:** Only permit traffic to domestic/whitelisted SNIs and IP ranges.

**`VALTIS-Aegis`** solves this without inventing a fragile proprietary cipher. It unifies **5 audited, interoperable transport gears** managed by a **Live Wave Autopilot**:

| Gear | Inside the Wire | Primary Benefit | Native Compatibility |
|---|---|---|---|
| **1. `xhttp-reality` (Default)** | VLESS + XHTTP (SplitHTTP) + REALITY + optional ML-KEM-768 + `xPaddingObfsMode` + browser `xmux` rotation | Defeats **16 KB TCP stalls** and **ML flow classifiers**: rotates short Chrome-like H2/TCP sessions (60-240s), moves random padding into HTTP headers, zero idle keep-alive pings | VALTIS, Happ, v2rayN, V2RayTun, Shadowrocket |
| **2. `vision-reality`** | VLESS + REALITY + XTLS-Vision + TLS ClientHello fragmentation | Lowest latency for gaming and 4K streaming, zero TLS-in-TLS signature | All popular clients |
| **3. `anytls-pad`** | Native `sing-box 1.14` AnyTLS + dynamic `padding_scheme` + TLS fragmentation | Defeats strict DPI / China GFW and packet-length classifiers without Xray sidecar | VALTIS, v2rayN, Hiddify, Nekobox, Clash/Mihomo |
| **4. `xhttp-cdn`** | VLESS + XHTTP over TLS 1.3 behind a CDN or real web domain | Completely hides your VPS IP from ASN bans and active probers | All popular clients |
| **5. `ru-bridge` (Cascade)** | Transparent whitelisted entry (`vk.com`, `ya.ru`, `ozon.ru`, `yandex.ru`, `max.ru`) -> EU exit | Survives strict mobile LTE whitelists. `BridgeOnly` mode never exposes the exit IP to clients | All popular clients |

---

## How to Use the Enhanced Protocols (Step-by-Step)

### Scenario 1: Picking the Best Gear for Your Network

| Your Environment | Recommended Setup | Why |
|---|---|---|
| **Home / Wi-Fi under 16 KB TCP DPI waves** | **`VALTIS-Aegis` -> Gear 1 (`xhttp-reality`) + Autopilot `auto`** | Short `xmux` sessions plus HTTP header padding obfuscation defeat both 16 KB cutoffs and ML classifiers |
| **China GFW / packet-length DPI** | **Gear 3 (`anytls-pad`)** or **Gear 1 (`xhttp-reality`)** | Dynamic AnyTLS padding schemes and verified `uTLS Chrome` resist GFW Ex1-Ex5 detection |
| **Gaming / 4K streaming (lowest ping)** | **Gear 2 (`vision-reality`)** | Runs natively in `sing-box` with zero HTTP mux overhead |
| **Mobile LTE / strict ASN whitelists** | **Gear 5 (`ru-bridge`)**, **Gear 4 (`xhttp-cdn`)**, or **AUTO / LTE-AUTO JSON** | Auto-clamped LTE MTU `<= 1360`, whitelisted cascade or CDN fronting |
| **Hiding VPS origin IP from scans & bans** | **Gear 4 (`xhttp-cdn`)** or **Gear 5 (`BridgeOnly`)** | Real exit VPS IP is never contacted directly by clients |

### Scenario 2: Step-by-Step Setup of `VALTIS-Aegis` Inside VALTIS

1. **Import a link or generate server keys:**
   - Paste a `valtis-aegis://...` URI (or subscription URL) via **Paste from Clipboard** / **+ Key**.
   - If you run your own VPS, open **Settings -> VALTIS-Aegis -> Key Generator** to create unique `UUID + REALITY X25519 + AnyTLS + randomized padding_scheme` keys in one click.
2. **Enable Live Wave Autopilot (`auto` mode):**
   - In **Settings -> VALTIS-Aegis**, keep **Live Wave Autopilot** enabled in **`auto`** mode (or pick **`pinned`** to lock one gear for gaming).
   - Autopilot probes 26-44 KB strictly through the active local tunnel proxy (never dialing directly over your ISP NIC) on a randomized 90-240s schedule. On confirmed 16 KB stalls or TLS resets, it shifts gears automatically while keeping WFP Kill Switch armed.
   - Click **Probe Wave Now** anytime for an immediate manual check.
3. **Optional 1-Click Maximum Privacy:**
   - On the same **VALTIS-Aegis** tab, one click enables `TUN + WFP Kill Switch + Global + DoH + Ad/Tracker Block + IPv6/WebRTC/STUN/mDNS Reject + Hidden IPs + Split OFF`.
4. **Add Custom Protocol Features Safely:**
   - Under **Custom Feature Constructor**, attach modular extensions from 6 allowlisted categories: `padding`, `xmux`, `fragment`, `header`, `sni`, and `download_split` (separate XHTTP downlink path).
   - Built-in security guardrails automatically block unsafe overrides (`allowInsecure`, fixed keep-alive heartbeats `hKeepAlivePeriod > 0`, CRLF header injection, and padding budgets > 15%).

### Scenario 3: Enhancing Standard Keys (`vless://`, `trojan://`, `anytls://`, `hy2://`) & `AUTO / LTE-AUTO`

Even if your provider gives standard URIs or Happ/INCY JSON subscriptions instead of `valtis-aegis://`, VALTIS enhances them automatically:

1. **`AUTO` and `LTE-AUTO` Multi-Outbound Subscriptions (Happ / INCY JSON):**
   - Simply paste the subscription link (`https://...` or `happ://add/...`).
   - Starting in `v1.4.3`, VALTIS natively imports **full JSON arrays of multi-outbound balancer configs** (`balancers`, `burstObservatory`, `leastLoad`), including **`AUTO #1..#5`**, **`LTE-AUTO`** (VLESS XHTTP + Trojan XHTTP), and **`Star Auto`**, and runs them via the hardened `Xray-core` sidecar (`allowInsecure=false`, authenticated loopback `127.0.0.1` SOCKS5, automatic `xmux` sanitization, safe geo-asset stripping).
2. **Per-Subscription 16 KB Anti-DPI Tuning:**
   - Open **Settings -> Security**, select a specific subscription in the top scope bar (settings for Key #1 are completely isolated from Key #2!), and enable:
     - **Handshake Shield** (`uTLS Chrome/Firefox/Safari + ClientHello fragment + TFO Off`)
     - **Anti-16 KB Guard** (`sing-box` Record Split + `Xray-core` `XHTTP Padding Obfs` and `1-3` packet fragmentation)
     - **Fragmentation Mode:** `stealth` (40-90 bytes, 10-35 ms) for routine DPI or `aggressive` (10-30 bytes, 5-20 ms) under heavy waves.
3. **Automatic `Trojan + XHTTP` & `VLESS + ML-KEM-768` Routing:**
   - `vless://` links with `type=xhttp` / `encryption=mlkem768...` and `trojan://` links with `type=xhttp` are auto-detected and executed through `Xray-core` without manual core switching.

### Scenario 4: Using the Same Enhanced Protocols in Happ, v2rayN, Hiddify & Shadowrocket

1. **1-Click Standard Export:** In **Settings -> VALTIS-Aegis**, export interoperable links (`vless://` carrying `?extra={"xPaddingObfsMode":true,"xmux":{...}}` and `anytls://`) pointing to the exact same VPS.
2. **Single Smart Subscription URL:** Deploy [server/sub-router/main.go](../../server/sub-router/main.go):
   - `Valtis/*` receives `valtis-aegis://` (5/5 gears + Live Autopilot);
   - `Happ/*`, `V2RayTun/*`, `Shadowrocket/*` receive 4 standard `vless://` URIs (`XHTTP Anti-16KB`, `Vision`, `CDN`, `RU-Bridge`);
   - `v2rayN/*` receives all 5 (`vless://` + `anytls://`);
   - `Hiddify*`, `NekoBox*`, `Mihomo` receive 4 (`Vision`, `AnyTLS`, `CDN`, `RU-Bridge`);
   - Web browsers and scanners receive a benign HTML decoy page.

### Scenario 5: Single-Port `:443` VPS Deployment & Cascade Bridge

1. Run all 4 exit gears on **one TCP port `:443`** with L4 SNI multiplexing (zero TLS termination on the front proxy):
   - Use [server/eu-exit/docker-compose.aegis.yml](../../server/eu-exit/docker-compose.aegis.yml) with [nginx-sni-443.conf](../../server/eu-exit/nginx-sni-443.conf) (or [haproxy-sni-443.cfg](../../server/eu-exit/haproxy-sni-443.cfg)), [xray-aegis.json](../../server/eu-exit/xray-aegis.json), and [sing-box.json](../../server/eu-exit/sing-box.json).
2. For strict mobile whitelists, deploy a clean reverse-SSH cascade (`ssh -R`, zero VPN binaries on the entry VM) following [server/CASCADE.md](../../server/CASCADE.md) and enable `BridgeOnly`.
3. Validate live resilience and SNI parity on your VPS using [server/scripts/verify_aegis_vps.sh](../../server/scripts/verify_aegis_vps.sh).

---

## Complete Supported Protocol Matrix

| Protocol / Format | URI Scheme / Format | Engine | Best Use Case |
|---|---|---|---|
| **VALTIS-Aegis** | `valtis-aegis://`, `aegis://` | `Xray-core` + `sing-box` | Best default for strict DPI, China GFW, LTE, and automatic wave survival |
| **AUTO / LTE-AUTO Xray JSON** | JSON array / object (`balancers`, `burstObservatory`) | `Xray-core` (hardened sidecar) | Multi-outbound balancer profiles from Happ / INCY subscriptions |
| **VLESS** (REALITY, Vision, XHTTP, gRPC, WS, H2, TLS) | `vless://` | `sing-box` / `Xray-core` | Fast, universal modern proxy transport |
| **AnyTLS** | `anytls://` | `sing-box 1.14` | Anti-GFW / anti-TLS-in-TLS with dynamic padding |
| **VMess** | `vmess://` | `sing-box` | Legacy compatibility |
| **Trojan** (TLS, WS, gRPC, HTTPUpgrade, XHTTP) | `trojan://` | `sing-box` / `Xray-core` | Clean TLS 443 camouflage and CDN/LTE XHTTP channels |
| **Shadowsocks** | `ss://` | `sing-box` | Lightweight speed on unrestricted networks |
| **Hysteria2** | `hy2://`, `hysteria2://` | `sing-box` | High throughput on lossy networks (UDP/QUIC + port-hopping) |
| **TUIC** | `tuic://` | `sing-box` | Low-latency QUIC alternative |
| **WireGuard** | `wg://`, `wireguard://` | `sing-box` | Fast L3 tunnel for private/corporate networks |
| **AmneziaWG / AmneziaVPN** | `vpn://` | `sing-box` | Obfuscated WireGuard |
| **SOCKS5 / HTTP** | `socks://`, `socks5://`, `http://` | `sing-box` | Standard proxies and upstream hops |
| **Clash Meta / Mihomo YAML** | YAML subscription | Parser -> `sing-box` | Direct import of Clash YAML subscriptions |
| **Raw JSON** | sing-box / Xray JSON | `sing-box` / `Xray` | Direct JSON import and inline editing |
| **Encrypted VALTIS Links** | `valtis://crypt/...` | AES-GCM | Sharing subscriptions without exposing raw URLs |
| **Third-Party Deep Links** | `happ://add/...`, `v2raytun://import/...`, `hiddify://import/...`, `streisand://import/...`, `v2box://import/...` | Auto-unwrapped | Paste directly from any bot or cabinet |
