# Protocols, Subscription Headers & Config Matrix (AI Agent Reference)

> Sources: `backend/core/subscription.go`, `backend/core/universal_parser.go`, `backend/core/fetch.go`, `backend/core/client_identity.go`, `backend/core/box.go`, `backend/routing/srs.go`, `backend/dnsconfig/dns.go`

## 1. Supported Input Formats & URI Schemes

### Direct Protocol URIs
| Scheme | Target Core | Key Supported Parameters |
|---|---|---|
| `valtis-aegis://`, `aegis://` | `Xray-core` (Gears 1,4) / `sing-box` (Gears 2,3,5) | `mode`, `gear`, `gears`, `sni`, `pbk`, `sid`, `spx`, `fp`, `pq`, `xmode`, `xpath`, `xhost`, `xpad`, `xobfs`, `xmux`, `anytls_port`, `anytls_sni`, `anytls_pass`, `cdn_addr`, `cdn_domain`, `bridge_addr`, `bridge_sni`, `bridge_only`, `frag`, `features` |
| `vless://` | `sing-box` (TCP/Vision/gRPC/WS/HTTPUpgrade) / `Xray-core` (XHTTP/SplitHTTP/ML-KEM-768) | `encryption`, `flow`, `type`, `security` (`tls`/`reality`), `sni`, `fp`, `pbk`, `sid`, `spx`, `alpn`, `path`, `host`, `serviceName`, `mode`, `extra` |
| `anytls://` | `sing-box 1.14` | `sni`, `alpn`, `fp`, `padding_scheme` |
| `vmess://` | `sing-box` | Base64 JSON v2rayN format (ws/grpc/tcp/tls/sni/alpn) |
| `trojan://` | `sing-box` | `security`, `sni`, `fp`, `alpn`, `type`, `path`, `host`, `serviceName` |
| `ss://` | `sing-box` | SIP002 & legacy Base64 AEAD / 2022 ciphers |
| `hy2://`, `hysteria2://` | `sing-box` | `obfs`, `obfs-password`, `sni`, `upmbps`, `downmbps`, `mport` |
| `tuic://` | `sing-box` | `congestion_control`, `udp_relay_mode`, `alpn`, `sni` |
| `wg://`, `wireguard://` | `sing-box` (`endpoints[]`) | `publickey`, `presharedkey`, `address`, `mtu`, `reserved` |
| `vpn://` (AmneziaWG / Amnezia) | `sing-box` | Base64/zlib Amnezia JSON container unwrapping |
| `socks://`, `socks5://`, `http://` | `sing-box` | `user:pass@host:port` |
| `valtis://crypt/<payload>` | AES-GCM decryptor -> recursive `UnwrapInput()` | Encrypted subscription or key sharing |

### Wrapper Deep Links & Structured Formats
- Auto-unwrapped prefixes: `valtis://add/`, `happ://add/`, `v2raytun://import/`, `hiddify://import/`, `streisand://import/`, `v2box://import/`, `throne://add/`, `sing-box://?url=...`, `clash://?url=...`, `clashmeta://?url=...`.
- Base64 & raw multiline bundles, Clash Meta / Mihomo YAML (`proxies:`), raw sing-box JSON (`outbounds`/`endpoints`), and Xray JSON.
- Explicitly rejected with clear UX message: `happ://crypt...` (proprietary Happ-only encrypted link).

---

## 2. Subscription HTTP Headers & Body Directives (`backend/core/fetch.go`)

### Request Headers Sent by VALTIS
- `User-Agent`: resolved from `ClientSettings.ClientIdentityMode` + `CustomClientName`:
  - `valtis` (default): `Valtis/1.3.0 (sing-box; v2rayN; HiddifyNext)` (with automatic UA fallback list on HTML decoy)
  - `happ`: `Happ/2.4.0/Windows` (strict)
  - `hiddify`: `HiddifyNext/2.5.7 (Windows)` (strict)
  - `v2rayn`: `v2rayN/7.10` (strict)
  - `clash`: `clash-verge/v2.0.3 mihomo/1.19` (strict)
  - `singbox`: `sing-box/1.14.0` (strict)
  - `custom`: exact sanitized user string (strict, max 96 runes, CRLF stripped)
- **Mandatory Hardware Binding (cannot be disabled):**
  - `x-hwid`: 32-char lowercase hex SHA-256 derived from Windows machine identity (`backend/hwid/`).
  - `x-device-os`, `x-ver-os`, `x-device-model`.
  - **Security guard:** stripped automatically on cross-origin HTTP redirects; non-loopback `http://` subscriptions and `https -> http` redirect downgrades are strictly rejected.

### Response Headers & `#key: value` Body Directives Parsed by VALTIS
| Header / Body Directive | Purpose | Notes |
|---|---|---|
| `profile-title` | Subscription display title | Supports `base64:` prefix and URL-encoding |
| `subscription-userinfo` | `upload=..; download=..; total=..; expire=..` | Main quota bar & expiry date |
| `traffic-bar-title`, `x-traffic-title`, `traffic-bar-1..3`, `x-valtis-bar-1..3`, `x-lte-userinfo` | **Author-customizable quota bars (up to 3)** | Pipe syntax `Label\|Used\|Total` (e.g. `LTE\|75MB\|15GB`) or `name=LTE; upload=0; download=...; total=...`; lines like `LTE: 75 МБ / 15,0 ГБ` in description also auto-promote up to 3 visual bars (4th+ stay in description) |
| `announce`, `profile-description`, `subscription-description`, `description`, `x-description`, `notice` | **Unlimited subscription description** | Zero character cap; supports `\n`, multiline `#description:` + continuation `# ...` lines; UI shows 3-line clamp + Expand/Collapse |
| `hide-server-ip`, `x-hide-server-ip`, `x-valtis-hide-ip`, `profile-hide-ip`, `x-hide-ip`, `hide-ip`, `hide-settings` | **Per-subscription Owner IP Lock** | Values `1`/`true`/`yes`/`on`/`locked` set `Subscription.HideServerIP = true`. Locks IP masking & raw export for THIS subscription only while leaving unlocked subscriptions freely toggleable |
| `hide-server-ip-reason`, `x-valtis-hide-ip-reason`, `hide-ip-reason` | Custom owner explanation text | Shown inside the honest `(i)` dialog next to the lock badge |
| `profile-web-page-url`, `support-url`, `announce-url`, `telegram-url`, `renew-url` | Actionable quick links | Strictly validated for `https://`, `http://`, or `tg://` only; up to 20 URLs also auto-extracted from description |

---

## 3. Sing-Box Security, Routing, DNS & LTE Matrix (`box.go`, `srs.go`, `dns.go`)

### Deterministic Route Rule Ordering (Guaranteed by `BuildSingBoxJSON`)
1. `rules[0]`: `{"action": "sniff"}`
2. `rules[1]`: `{"protocol": "dns", "action": "hijack-dns"}`
3. `xrayDirectRules`: exact `process_path` (`core\xray.exe`) + `XrayBypassHost` IPv4/IPv6 CIDR exclusion (prevents TUN loop and basename spoofing)
4. `guardRules`:
   - Anti-LAN-SSRF (when `AllowLAN=true`): rejects RFC1918 clients targeting `127.0.0.0/8`, `::1/128`, `169.254.0.0/16`
   - Multicast/broadcast/mDNS/LLMNR/NetBIOS/SSDP reject (`224.0.0.0/4`, `255.255.255.255/32`, `ff00::/8`, UDP `137, 138, 1900, 5353, 5355`)
   - IPv6 leak reject (`ip_version: 6 -> reject`, TUN ULA `fdfe:dcba:9876::1/126`)
   - WebRTC/STUN UDP reject (`3478, 5349, 19302-19309`)
5. Service `.srs` / curated domain toggles (`BlockAds`, `BlockSpyware` telemetry/tracker rejection, `YouTubeProxy`, `DiscordProxy`, `AIProxy`, `TelegramProxy` + AS62041 CIDRs, `RUDirect`)
6. Routing profile rules (`global`, `direct`, `ru_direct`, `smart`, `custom`) + Split Tunneling (`off`, `bypass`, `on`)

### DNS & Anti-Spyware Matrix
- Global DNS strategy: `"strategy": "ipv4_only"` + `"independent_cache": true`.
- `BlockAds` + `BlockSpyware` reject advertising networks AND OS/browser/mobile telemetry & fingerprinting domains (`telemetry.microsoft.com`, `vortex.data.microsoft.com`, `watson.telemetry.microsoft.com`, `settings-win.data.microsoft.com`, `events.data.microsoft.com`, `metrics.icloud.com`, `app-measurement.com`, `firebaselogging.googleapis.com`, `appsflyer.com`, `adjust.com`, `branch.io`, `mixpanel.com`, `amplitude.com`, `hotjar.com`, `fullstory.com`, `clarity.ms`, `scorecardresearch.com`, `top-fwz1.mail.ru`, `counter.yadro.ru`, `pixel.vk.com`).
- In `ProfileGlobal` or Multi-Hop (`ChainEntryOutbound != nil`), `RUDirectDNS` is forcibly disabled so zero `.ru` DNS queries ever leak to the ISP.

### LTE / Cellular Adaptation
- `netselect.DetectNetworkType()` classifies physical uplinks (`ethernet`, `wifi`, `lte`, `5g`, ignoring virtual TUN/Hyper-V/Docker adapters).
- When `NetworkLTE` or `Network5G` is detected, `BuildSingBoxJSON` automatically clamps TUN MTU `<= 1360` (prevents GTP/IPv6 encapsulation fragmentation stalls) and `Auto-Protocol` recommends `ru-bridge` / `xhttp-reality`.
- **QUIC Safety (`hysteria2`, `tuic`):** `packet.TuningConfig.ApplyToOutbound` strictly skips `tls.utls` and TCP fragmentation on QUIC transports (preventing `sing-quic` `"unsupported usage for uTLS"` dial errors).

## 5. Subscription Owner Adaptation & Per-Subscription TSPU 16 KB Governance (`v1.3.1+`)

VPN subscription owners can adapt their subscription completely for VALTIS using standard HTTP response headers OR `#key: value` directives inside the subscription body:

| Header / `#` Directive | Values | Behavior |
|---|---|---|
| `lock-tspu-settings` / `x-valtis-lock-tspu` | `1` / `true` | Locks TSPU 16 KB settings on this subscription (enforced server-side in `CoreService.UpdateSubscriptionTSPU`). UI shows the Admin Lock Gate with Back button and multi-subscription switcher. |
| `lock-tspu-reason` / `x-valtis-lock-tspu-reason` | UTF-8 text (<=512B) | Optional administrator message displayed in the lock banner. |
| `tspu-16kb` / `x-valtis-tspu-16kb` | `1` / `0` | Enables/disables 16 KB anti-TSPU record split + Xray `1-3` packet split + XHTTP padding. |
| `tspu-handshake` / `x-valtis-tspu-handshake` | `1` / `0` | Enables/disables uTLS + ClientHello fragment + TFO Off. |
| `tspu-fragment` / `x-valtis-tspu-fragment` | `off` / `stealth` / `aggressive` | Selects fragmentation aggressiveness (`40-90` / `10-35ms` vs `10-30` / `5-20ms`). |
| `tspu-fragment-length`, `tspu-fragment-delay` | `min-max` (e.g. `10-30`, `5-20`) | Fine-grained Xray `freedom` fragment range. |
| `tspu-packets` / `x-valtis-tspu-packets` | `auto` / `1-3` / `tlshello` | `auto` selects REALITY-safe `1-3` on REALITY and `tlshello` on TLS. |
| `tspu-xhttp-padding` / `x-valtis-xhttp-padding` | `1` / `0` | Ensures XHTTP `extra.xPaddingBytes` (`100-1000`) + `xPaddingObfsMode: true`. |
| `tspu-utls` / `x-valtis-utls` | `chrome` / `firefox` / `safari` / `randomized` | Per-subscription uTLS browser fingerprint. |
| `sub-pinned` / `x-valtis-pinned` | `1` / `0` | Default pin state (never overwrites once user clicks Pin manually). |
| `sub-order` / `x-valtis-order` | integer `0..10000` | Default subscription sequence priority (never overwrites once user reorders). |
| `sub-tags` / `x-valtis-tags` / `hashtags` | `#VIP, #LTE, #4K` | Owner hashtags merged cleanly with user hashtags (filterable in toolbar). |
| `hide-server-ip` / `x-valtis-hide-ip` | `1` / `true` | Blocks IP/raw URI display, export, pool leak, and deleted-cache leak. |
| `traffic-bar-1..3`, `x-lte-userinfo` | `Label\|Used\|Total` | Up to 3 visual quota bars (e.g. Main + LTE + Custom); 4th+ stay in description. |
| `profile-routing` / `profile-update-interval` | `smart\|ru_direct\|global\|direct`, `1..168` h | Recommended routing preset and refresh interval. |
