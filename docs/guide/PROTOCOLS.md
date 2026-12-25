# Protocols in VALTIS: VALTIS-Aegis (XHTTP) & All Supported Formats

**English** | [Русский](PROTOCOLS.ru.md) | [Back to User Guide](README.md) | [AI Technical Spec](../ai/VALTIS_AEGIS_XHTTP_SPEC.md)

## Why VALTIS-Aegis Exists (Tuned XHTTP + 5-Gear Adaptive Profile)

Single-transport VPNs fail whenever censors rotate blocking methods:
- **16 KB TCP Stalls:** Drop long TCP flows right after the first 16-24 KB.
- **UDP/QUIC Blocks:** Kill Hysteria2, TUIC, and WireGuard completely.
- **ML Traffic Classifiers:** Detect VPNs via long-lived flows, fixed heartbeat intervals, and uniform packet sizes.
- **Mobile ASN Whitelists:** Only permit traffic to domestic/whitelisted SNIs and IP ranges.

**`VALTIS-Aegis`** solves this without inventing a fragile proprietary cipher. It unifies **5 audited, interoperable transport gears** managed by a **Live Wave Autopilot**:

1. **`xhttp-reality` (Default):** VLESS + XHTTP (SplitHTTP) + REALITY + optional ML-KEM-768 + `xPaddingObfsMode` + browser-like `xmux` rotation (60-240s short H2/TCP sessions, zero idle keep-alive pings). Defeats 16 KB TCP stalls and ML flow classifiers.
2. **`vision-reality`:** VLESS + REALITY + XTLS-Vision + TLS ClientHello fragmentation. Lowest latency for gaming and 4K streaming.
3. **`anytls-pad`:** Native `sing-box 1.14` AnyTLS with dynamic padding schemes. Defeats TLS-in-TLS and packet-length classifiers without Xray.
4. **`xhttp-cdn`:** VLESS + XHTTP over TLS 1.3 behind a CDN or real web domain. Hides your VPS IP from ASN bans and active probers.
5. **`ru-bridge`:** Transparent whitelisted domestic entry cascade -> EU exit (`BridgeOnly` mode keeps the exit IP hidden from clients). Survives strict mobile LTE whitelists.

All 5 gears remain compatible with third-party clients (Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket) via 1-click export or the bundled Smart User-Agent Subscription Router.

---

## Complete Supported Protocol Matrix

| Protocol / Format | URI Scheme / Format | Engine | Best Use Case |
|---|---|---|---|
| **VALTIS-Aegis** | `valtis-aegis://`, `aegis://` | `Xray-core` + `sing-box` | Best default for strict DPI, LTE, and automatic wave survival |
| **VLESS** (REALITY, Vision, XHTTP, gRPC, WS, TLS) | `vless://` | `sing-box` / `Xray-core` | Fast, universal modern proxy transport |
| **AnyTLS** | `anytls://` | `sing-box 1.14` | Anti-GFW / anti-TLS-in-TLS with dynamic padding |
| **VMess** | `vmess://` | `sing-box` | Legacy compatibility |
| **Trojan** | `trojan://` | `sing-box` | Clean TLS 443 camouflage |
| **Shadowsocks** | `ss://` | `sing-box` | Lightweight speed on unrestricted networks |
| **Hysteria2** | `hy2://`, `hysteria2://` | `sing-box` | High throughput on lossy networks (UDP/QUIC) |
| **TUIC** | `tuic://` | `sing-box` | Low-latency QUIC alternative |
| **WireGuard** | `wg://`, `wireguard://` | `sing-box` | Fast L3 tunnel for private/corporate networks |
| **AmneziaWG / AmneziaVPN** | `vpn://` | `sing-box` | Obfuscated WireGuard |
| **SOCKS5 / HTTP** | `socks://`, `socks5://`, `http://` | `sing-box` | Standard proxies and upstream hops |
| **Clash Meta / Mihomo YAML** | YAML subscription | Parser -> `sing-box` | Direct import of Clash YAML subscriptions |
| **Raw JSON** | sing-box / Xray JSON | `sing-box` / `Xray` | Direct JSON import and inline editing |
| **Encrypted VALTIS Links** | `valtis://crypt/...` | AES-GCM | Sharing subscriptions without exposing raw URLs |
| **Third-Party Deep Links** | `happ://add/...`, `v2raytun://import/...`, `hiddify://import/...`, `streisand://import/...`, `v2box://import/...` | Auto-unwrapped | Paste directly from any bot or cabinet |
