# VALTIS-Aegis Unified Adaptive Protocol Specification

**Type:** `valtis-aegis` (alias `aegis`)  
**URI Scheme:** `valtis-aegis://` (with lossless export to standard `vless://` and `anytls://` links)  
**Core Engines:** `Xray-core v26.11` (`XHTTP` + `REALITY` + `ML-KEM-768` + `xmux`) + `sing-box v1.14` (`VLESS-Vision-REALITY`, `AnyTLS` with `padding_scheme`, `TLS disorder fragment`)

## 1. Design Goal
Replace fragmented custom protocols with a **single adaptive, wave-resilient, zero-from-scratch-crypto protocol** built on audited open-source transports. Every transport gear uses standards-compliant wire formats so the exact same server works seamlessly with **VALTIS** (full 5-gear auto-adaptation) AND third-party clients (**Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket, Nekobox, Mihomo**).

## 2. Five Adaptive Gears (Escalation Ladder)
1. **`xhttp-reality` (Default / Anti-16KB + Anti-ML):** VLESS + XHTTP (SplitHTTP H2) + REALITY + optional post-quantum ML-KEM-768 + `xPaddingObfsMode` + browser-like `xmux` connection churn (`1-4` concurrent, `45-180s` lifetime, `0` fixed keepalive) + optional asymmetric `downloadSettings`.
2. **`vision-reality` (Fast Direct):** VLESS + REALITY + XTLS-Vision (zero TLS-in-TLS, lowest RTT).
3. **`anytls-pad` (Anti-TLS-in-TLS + Anti-DPI):** Native `sing-box` AnyTLS with dynamic `padding_scheme` and in-core TLS ClientHello fragmentation.
4. **`xhttp-cdn` (CDN / Website Camouflage):** VLESS + XHTTP over TLS 1.3 behind Cloudflare / CDN / Caddy / Nginx domain (hides VPS IP from ASN bans and active probers).
5. **`ru-bridge` (Whitelist Survival):** Transparent RU whitelisted entry relay -> EU exit cascade.

## 3. TSPU / GFW Wave Detector State Machine
States: `IDLE -> PROBING -> CONNECTED -> DEGRADED -> SHIFTING -> CONNECTED | CLOSED`. Every state handles `success`, `timeout`, `error`, `close`, and `reset`.

| Wave Classification | Live Wire Symptom | Automatic Response |
|---|---|---|
| `tspu_16kb_stall` | Stream stalls/resets at 10-32 KB | Shift to `xhttp-reality` (`xPaddingObfsMode` + `xmux`) or `xhttp-cdn` |
| `sni_tls_reset` | RST/EOF during TLS handshake | Rotate SNI donor from `sni_pool` + shift to `anytls-pad` / `xhttp-cdn` |
| `asn_whitelist_block` | Immediate SYN timeout | Shift to `ru-bridge` cascade or `xhttp-cdn` |
| `ml_flow_throttle` | Persistent flow throttled | Enforce tighter `xmux` rotation + shift to `xhttp-reality` / `anytls-pad` |
| `udp_quic_block` | UDP silent drop / >=35% loss | Lock transport strictly to TCP:443 HTTP/2 |

## 4. Extensible Custom Features Pipeline
Users and providers can toggle built-in protections or attach custom `CustomFeature` modules (`padding`, `xmux`, `fragment`, `sni`, `header`, `transport`, `split`) with strict security validation: features can never disable TLS verification, weaken ciphers, or enable fixed-interval heartbeats (Invariant #4).
