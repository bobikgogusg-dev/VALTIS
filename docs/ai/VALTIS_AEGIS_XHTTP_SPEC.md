# VALTIS-Aegis & Tuned XHTTP Technical Specification (AI Agent Reference)

> Source package: `backend/protocols/aegis/` (`config.go`, `outbound.go`, `interop.go`, `features.go`, `shaper.go`, `wave.go`)
> Live controller: `backend/core/aegis_autopilot.go`, `backend/core/aegis_service.go`
> Server stack: `server/eu-exit/` (`nginx-sni-443.conf`, `haproxy-sni-443.cfg`, `xray-aegis.json`, `sing-box.json`, `docker-compose.aegis.yml`), `server/sub-router/main.go`

## 1. Design Philosophy & Threat Targets

`VALTIS-Aegis` is a **5-gear standards-interoperable adaptive transport suite** engineered specifically against:
1. **TSPU 16 KB TCP Stream Stalls:** DPI boxes cutting sustained TCP flows after 16-24 KB.
2. **UDP/QUIC Blanket Drops:** Regional/ISP UDP throttling or port-443 QUIC blocks.
3. **TLS-in-TLS & Packet-Length ML Classifiers:** Joint size-distribution (1D-CNN) and inter-arrival timing (LSTM) neural classifiers.
4. **Active Probing & Replay Attacks:** Censor probes connecting to `:443` with malformed TLS/HTTP or replayed ClientHello packets.
5. **Mobile ASN Whitelists:** Cellular networks permitting only domestic SNIs and whitelisted autonomous systems.

Crucially, every gear uses **audited, widely supported wire formats** so third-party clients (Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket, Nekobox, Mihomo) can connect to the **exact same VPS**.

---

## 2. The 5 Gears (Exact Technical Parameters)

### Gear 1 (Default): `xhttp-reality` (Tuned XHTTP Anti-16KB + Anti-ML)
- **Wire stack:** VLESS + XHTTP (`SplitHTTP`) + REALITY (X25519) + optional VLESS post-quantum `ML-KEM-768` encryption.
- **Anti-16KB & Anti-ML tuning (default):**
  - `xhttp_mode`: `"auto"` (supports `packet-up`, `stream-up`, `stream-one`)
  - `xhttp_path`: `"/static/js/app"` (benign asset path)
  - `x_padding_bytes`: `"100-960"`
  - `x_padding_obfs_mode`: `true` (moves random padding out of URL query strings into browser-like HTTP `Referer` / headers, eliminating path-length ML signals)
  - `xmux` (strictly Xray `26.11+` valid; `maxConnections: 0` omitted when `maxConcurrency` is set):
    - `maxConcurrency`: `"8-16"`
    - `cMaxReuseTimes`: `"16-64"`
    - `hMaxRequestTimes`: `"64-256"`
    - `hMaxReusableSecs`: `"60-240"` (forces Chrome-like short-lived TCP/H2 rotation against flow-longevity ML)
    - `hKeepAlivePeriod`: `-1` (explicitly disables idle H2/H3 keep-alive pings; Invariant #4)
  - Optional `download_split` (`downloadSettings`): routes downlink over a separate host/path/CDN to break bidirectional flow symmetry.
  - Optional Xray `freedom` dialer fragmenter (`tlshello`, length `"40-90"`, interval `"10-35"` ms) when `tls_fragment.mode` is `disorder` or `aggressive`.

### Gear 2: `vision-reality` (Lowest Latency Direct)
- **Wire stack:** VLESS + REALITY + `xtls-rprx-vision` + in-core TLS ClientHello fragmentation (`fragment: true`, `record_fragment: true`, `tcp_fast_open: false`).
- **Engine:** Embedded `sing-box 1.14` (zero sidecar overhead).

### Gear 3: `anytls-pad` (Anti-TLS-in-TLS / Anti-GFW)
- **Wire stack:** Native `sing-box 1.14` `anytls` outbound + randomized non-default `padding_scheme` (`RandomAnyTLSPaddingScheme()`, avoiding static `30-30`/`9-9` signatures) + dedicated `anytls_sni` matching the VPS TLS cert CN/SAN.

### Gear 4: `xhttp-cdn` (Hidden VPS Origin IP)
- **Wire stack:** VLESS + XHTTP over verified TLS 1.3 behind Cloudflare / CDN / Nginx / Caddy domain.
- **Security:** `allowInsecure` is strictly hardcoded to `false` across both Xray and sing-box builders.

### Gear 5: `ru-bridge` (Mobile Whitelist Cascade, e.g. Moscow -> EU)
- **Wire stack:** Domestic whitelisted RU entry VM (`ssh -R` reverse tunnel, zero VPN binaries/keys stored on RU VM) -> EU exit VPS.
- **SNI Pool:** `["vk.com", "ya.ru", "ozon.ru", "yandex.ru", "max.ru"]`.
- **`BridgeOnly` mode:** When `bridge_only=true`, exported client bundles omit the hidden EU exit IP completely.

---

## 3. Native Wire Primitives (`shaper.go`) & Cryptography

- **ClientHello (`BuildClientHello`):** 112-byte high-entropy frame with zero static magic bytes:
  - `[0:16]` random nonce
  - `[16:48]` ephemeral X25519 pubkey XOR `HKDF-mask(psk, nonce)`
  - `[48:80]` HMAC-SHA256 tag over `(pub, nonce, tail, sni, timeSlot30s)`
  - `[80:112]` authenticated random camouflage tail
- **Replay Defense:** `ReplayCache` tracks `[48]byte(nonce || tag)` for `replayTTLSec = 120s`.
- **Active Probing Splice (`HandleProbingConnection`):** Unauthorized/plaintext probes (`0x16 0x03`, `GET `, `POST `, `SSH-`, etc.) splice immediately (0ms oracle delay) to the genuine SNI donor with full TCP `CloseWrite()` half-close parity.
- **Framing & Shaping:** Distinct HKDF-SHA256 directional length-header keys (eliminates two-time pad), AAD-authenticated frame lengths, ChaCha20-Poly1305 AEAD, and Markov regime `TrafficShaper` strictly capped at `<= 12%` padding overhead (`MaxPaddingBudget = 0.15`).

---

## 4. Live Wave Autopilot (`backend/core/aegis_autopilot.go`)

- Runs only while connected to an Aegis profile in `mode == "auto"`.
- **Jittered schedule:** CSPRNG-seeded `90..240s` intervals (zero fixed heartbeats).
- **Fail-closed probe transport:** Downloads `26..44 KB` (exceeds 16 KB TSPU cutoff) over rotated HTTPS endpoints strictly through a verified local loopback SOCKS5 or HTTP tunnel proxy (carrying configured tunnel auth credentials; direct OS dialing is forbidden so teardown races can never leak probes over the ISP NIC; sing-box `guardRules` pin `ValtisNext` probe traffic to `outbound: proxy` even under Split Tunneling). Manual probes bind to `ap.sessionCtx`, cancelled immediately on disconnect/profile switch.
- **Escalation:** `WaveDetector` classifies `stall_16kb`, `tls_reset`, `syn_timeout`, or `throttle`. On confirmed wave, `Gearbox.ShiftNext()` advances along `GearOrder`, syncs fallback gear via `SetPendingGear`, updates `RawURI`/`Outbound`/`Address`/`Port` atomically with CAS rollback, and triggers fenced `reloadActiveProfileFenced()` with `BeginReload()` keeping WFP Kill Switch armed. In `mode == "pinned"`, consecutive degraded samples remain in `StateDegraded` and never trigger tunnel restarts.

---

## 5. Custom Feature Constructor & Security Guardrails (`features.go`)

Users and providers can attach modular `CustomFeature` extensions in `aegis.Config.CustomFeatures`.
Strict validation (`ValidateFeature`):
- **Allowlisted categories only:** `padding`, `xmux`, `fragment`, `header`, `sni`, `download_split`.
- **Hard-blocked unsafe overrides:** `allowInsecure`, `insecure`, `skipCertVerify`, `hKeepAlivePeriod > 0`, CRLF (`\r`/`\n`) in header keys/values, forbidden headers (`Host`, `Content-Length`, `Transfer-Encoding`, `Proxy-Authorization`, `Authorization`), padding budget `> 0.15`.

---

## 6. Single-Port `:443` L4 SNI Multiplexer & Smart UA Subscription Router

- **Single Port `:443`:** Nginx `stream` (`ssl_preread on`) or HAProxy (`tcp-request content accept if { req_ssl_hello_type 1 }`) demultiplexes SNI at L4 with zero TLS termination:
  - REALITY XHTTP SNI -> `127.0.0.1:10443` (Xray with `proxy_protocol` + `maxTimeDiff`)
  - REALITY Vision SNI -> `127.0.0.1:8443` (sing-box)
  - AnyTLS cert SNI -> `127.0.0.1:8444` (sing-box AnyTLS, loopback-only)
  - CDN / Web SNI -> `127.0.0.1:10446` (Xray XHTTP+TLS)
- **Smart User-Agent Subscription Router (`server/sub-router/main.go`):**
  - `Valtis/*` -> `valtis-aegis://` (5/5 gears + Autopilot)
  - `Happ/*`, `V2RayTun/*`, `Shadowrocket/*` -> 4 standard `vless://` URIs (`XHTTP+xmux`, `Vision`, `CDN`, `RU-Bridge`)
  - `v2rayN/*` -> all 5 (`vless://` + `anytls://`)
  - `Hiddify*`, `NekoBox*`, `clash*`, `mihomo*`, `sing-box*` -> 4 (`Vision`, `AnyTLS`, `CDN`, `RU-Bridge`)
  - Web browsers / unknown scanners -> benign HTML decoy page (HTTP 200) revealing zero VPN endpoints.

---

## 7. Verified Test Metrics (Local Reproducible Harnesses)

- **ML Classifier (1D-CNN size head + LSTM timing head + adversarial training, 200 pkts/flow):**
  - Baseline legitimate HTTPS vs HTTPS: `49.40%`
  - `VALTIS-Aegis` vs legitimate HTTPS: `49.80%` (gate `<= 52.00%`, overhead `<= 12%`)
- **DPI-sim & Active Probing:** `100%` pass (zero plaintext SNI leaks, zero magic bytes, immediate donor splice).
- *Note:* Real-world ISP TSPU & PCAP validation must be executed on live RU/EU VDS using `server/scripts/verify_aegis_vps.sh`.
