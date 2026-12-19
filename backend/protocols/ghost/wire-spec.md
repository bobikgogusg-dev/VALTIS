# VALTIS-GHOST Wire Specification (`vltis-ghost://`, `valtis-ghost`)

Status: Specification v1.0 (Part 1 Design Freeze)
Transport: UDP-first (primary), TCP + TLS 1.3 fallback (uTLS browser profile)
Role: High-throughput stealth transport with polymorphic framing, Reality-like camouflage, deterministic GMM shaping, and multi-hop cascade support.

---

## 1. URI Scheme & Configuration Parameters

```text
vltis-ghost://<base64url-pubkey>@<host>:<port>?psk=<id>&sni=<donor_pool>&seed=<uint64>&pad=<0..15>&chain=<hops>#<name>
```

| Parameter | Type | Description |
|---|---|---|
| `pubkey` | 32-byte X25519 (base64url) | Server static X25519 public key |
| `psk` | 32-byte secret (referenced by config) | Pre-shared obfuscation key for polymorphic header derivation (never sent on wire) |
| `sni` | comma-separated hostnames | Dynamic pool of TLS 1.3 SNI donors for Camouflage Mode |
| `seed` | `uint64` | Deterministic PRNG seed controlling GMM packet lengths, IAT delays, and rotation thresholds |
| `pad` | float (`0.0` to `0.15`) | Max padding + jitter throughput budget (hard ceiling `<= 15%`) |
| `chain` | optional array of hops | Cascade descriptor (e.g. `entry(PL/RU) -> exit(EU/RU)`) with end-to-end encryption |

---

## 2. Polymorphic Wire Format & Packet Table

**Zero fixed magic bytes, zero static packet sizes.**

At session start, both endpoints derive a per-epoch header keystream:
```text
epoch_salt = HKDF-SHA256(IKM = PSK, salt = epoch_id || direction, info = "valtis-ghost-poly-v1", L = 32)
```
Header field ordering and byte-masking (`XOR` with `ChaCha20(epoch_salt, packet_nonce)`) are permuted deterministically from `epoch_salt`. No plaintext magic tag or static length offset exists on the wire.

### 2.1 Encrypted Wire Frame Layout (Logical Pre-Permutation)

| Field | Size (bytes) | Protected By | Notes |
|---|---|---|---|
| `ephemeral_nonce` | 12 | Unencrypted random / HKDF-masked | Unique per packet (`epoch_id[4] || counter[8]` masked by `HKDF(PSK)` stream; never reused) |
| `poly_header` | 8 | AEAD AAD + XOR keystream | Encodes `frame_type` (1B), `stream_id` (2B), `payload_len` (2B), `pad_len` (2B), `flags` (1B); field permutation determined by `epoch_salt` |
| `ciphertext` | variable (`0..1320`) | ChaCha20-Poly1305 or AES-256-GCM | Application payload or cascade inner capsule (`chain`) |
| `padding` | variable (`L_pad`) | Encrypted inside AEAD payload | Drawn deterministically from session GMM sampler; zero constant-size packets |
| `aead_tag` | 16 | AEAD authentication tag | Covers `poly_header` (AAD) + `ciphertext || padding` |

Total wire packet size `S` is sampled from a 3-component Gaussian Mixture Model (GMM) fitted to real QUIC/HTTP3 traffic:
- Component 1 (ACK/control-like): `mu = 96 B, sigma = 24 B, w = 0.25`
- Component 2 (medium request/response): `mu = 540 B, sigma = 140 B, w = 0.30`
- Component 3 (bulk MTU segment): `mu = 1260 B, sigma = 85 B, w = 0.45`
- Clamped to `[max(min_frame, 64), path_mtu - 28]`.

### 2.2 Polymorphic Rotation Trigger (Anomaly-Driven, Non-Periodic)

Format rotation (`epoch_id = epoch_id + 1`) NEVER fires on a fixed wall-clock timer (Invariant #4). Instead, rotation triggers when any statistical detector fires:
1. Sliding window KS-distance between observed outbound packet lengths and target GMM exceeds `tau_len` (default `0.12`).
2. Observed consecutive packet loss or RST burst exceeds `tau_loss` (`>= 3` drops in 16 packets).
3. Ratchet byte counter reaches `B_rot = 64 MiB + PRNG(seed).Int63n(32 MiB)` (non-fixed threshold).

---

## 3. Handshake & Cryptographic Schedule

### 3.1 Primitives
- **Key Exchange:** `X25519` (`crypto/ecdh`) with ephemeral client keypair `(e_c, E_c)` and server static `(s_s, S_s)` + ephemeral `(e_s, E_s)`.
- **Cipher:** `ChaCha20-Poly1305` (default) or `AES-256-GCM` (when hardware AES-NI is present).
- **KDF & PFS Ratchet:** `HKDF-SHA256` chain key ratchet (`CK_{n+1}, MK_n = HKDF(CK_n, "ratchet")`) providing Perfect Forward Secrecy on every epoch rotation.

### 3.2 Handshake Flow (Camouflage Mode)

1. **SNI Donor Selection:** Client selects donor hostname `D_i` from `sni` pool using `PRNG(seed)` weighted by donor reachability.
2. **Client Initial (UDP or TCP/TLS fallback):**
   - Client constructs a browser-conformant TLS 1.3 ClientHello (uTLS Chrome/Firefox profile) targeting `D_i`, OR a QUIC-mimicking Initial datagram over UDP.
   - Inside the `SessionID` (32 bytes) or encrypted extension slot, client embeds a 16-byte short-lived auth token:
     ```text
     ts_bucket = floor(unix_sec / 30)
     auth_tag  = Trunc16(HMAC-SHA256(PSK, E_c || ts_bucket || D_i))
     ```
     followed by `E_c` masked with `HKDF(PSK, auth_tag)` so the bytes are indistinguishable from uniform random TLS `SessionID` / `KeyShare`.
3. **Server Verification & Active-Probe Deflection:**
   - Server checks `ts_bucket in {now-1, now, now+1}` and verifies `auth_tag` in constant time, rejecting replayed `auth_tag` values via a bounded LRU replay filter.
   - **If invalid / missing:** Server enters **Camouflage Relay** and transparently splices the raw TCP/UDP stream to the real upstream `D_i:443`. An active prober sees the genuine TLS certificate, HTTP response, and timing profile of `D_i`.
   - **If valid:** Server generates `(e_s, E_s)`, computes:
     ```text
     ss1 = X25519(s_s, E_c)
     ss2 = X25519(e_s, E_c)
     master = HKDF-SHA256(ss1 || ss2 || PSK, "valtis-ghost-hs-v1")
     ```
     and replies with `E_s` + AEAD-encrypted `ServerConfirm` (containing `epoch_0`, initial ratchet key, and optional `chain` hop confirmation).
4. **Cascade End-to-End Encryption (`chain`):**
   - When `chain` specifies multiple hops (e.g. `entry -> exit`), the outer GHOST tunnel terminates at `entry`, while an inner GHOST AEAD capsule keyed directly to `exit` `S_exit` travels opaquely through `entry`. Neither transit provider nor `entry` sees plaintext payload.

---

## 4. Padding & Jitter Throughput Budget

| Control | Deterministic Formula (`PRNG(seed)`) | Hard Overhead Cap |
|---|---|---|
| Adversarial Padding | `pad_len = max(0, clamp(sample_GMM(rng), payload_len, mtu) - payload_len)` throttled by token bucket | `<= 12%` of payload bytes over rolling 1 MiB window |
| Inter-Packet Jitter | `delta_ms = sample_lognormal(rng, mu=0.8, sigma=0.45)` capped at `14 ms` on interactive flows; `0 ms` when queue depth > 8 | `<= 3%` effective throughput reduction |
| **Combined Budget** | Controlled by `--budget-padding` (`0.00..0.15`, default `0.10`) | **`<= 15%` total throughput overhead (hard invariant)** |

---

## 5. Complete State Machine

Every state explicitly defines `success`, `timeout`, and `error` transitions.

| State | Event / Outcome | Next State | Action |
|---|---|---|---|
| `INIT` | `start` (success) | `HANDSHAKE_UDP` | Seed PRNG from config `seed`, derive `epoch_0`, send UDP Client Initial |
| `INIT` | `timeout` | `CLOSED` | Emit `init_timeout` error |
| `INIT` | `error` (bad config/key) | `CLOSED` | Reject invalid PSK/pubkey, zeroize key material |
| `HANDSHAKE_UDP` | `ServerConfirm` valid (success) | `ESTABLISHED` | Install AEAD keys, start GMM shaper and ratchet counter |
| `HANDSHAKE_UDP` | `timeout` (`1200 ms + rng(0..400 ms)`) | `HANDSHAKE_TLS` | UDP blocked/throttled; switch to TCP/TLS 1.3 uTLS fallback |
| `HANDSHAKE_UDP` | `error` (ICMP unreachable / auth fail) | `HANDSHAKE_TLS` | Log transport failure, attempt TCP/TLS fallback |
| `HANDSHAKE_TLS` | `ServerConfirm` valid (success) | `ESTABLISHED` | Install AEAD keys over TLS carrier |
| `HANDSHAKE_TLS` | `timeout` (`2500 ms + rng(0..600 ms)`) | `CLOSED` | Tear down socket, report `handshake_timeout` to APEX/caller |
| `HANDSHAKE_TLS` | `error` (RST / cert mismatch / auth fail) | `CLOSED` | Zeroize ephemeral keys, report `handshake_error` |
| `ESTABLISHED` | data frame valid (success) | `ESTABLISHED` | Forward payload, update sliding KS & loss telemetry |
| `ESTABLISHED` | anomaly trigger (KS / loss / `B_rot`) | `ROTATING` | Initiate in-band polymorphic epoch + PFS ratchet |
| `ESTABLISHED` | `timeout` (idle read/write > `T_idle`) | `DEGRADED` | Probe liveness with jittered control frame |
| `ESTABLISHED` | `error` (AEAD failure / socket EOF) | `CLOSED` | Zeroize session keys, signal `transport_error` |
| `ROTATING` | `EpochAck` valid (success) | `ESTABLISHED` | Commit `epoch_id + 1`, wipe old keys |
| `ROTATING` | `timeout` (`1500 ms`) | `DEGRADED` | Retain previous epoch briefly, escalate probe |
| `ROTATING` | `error` (ratchet/AEAD error) | `CLOSED` | Abort session safely, zeroize keys |
| `DEGRADED` | liveness probe ack (success) | `ESTABLISHED` | Resume normal forwarding |
| `DEGRADED` | `timeout` (`3000 ms + rng(0..800 ms)`) | `CLOSED` | Close degraded path so APEX escalates fallback |
| `DEGRADED` | `error` (socket closed/reset) | `CLOSED` | Close and report `link_lost` |
| `CLOSED` | `reset` | `INIT` | Re-initialize fresh ephemeral keys |

---

## 6. Threat Model Coverage

1. **Passive DPI:** Polymorphic per-epoch header masking + zero fixed magic bytes + uTLS browser ClientHello on TCP fallback defeat signature/regex and static-offset DPI rules (including TSPU QUIC/TLS heuristics).
2. **Active Probing:** Missing/invalid/replayed `auth_tag` triggers transparent stream relay to live SNI donor `D_i:443`. Server never emits a custom error packet or TLS alert distinguishable from the donor.
3. **ML Traffic Analysis:** Seeded 3-component GMM size shaping + bounded lognormal IAT jitter match normal HTTPS/HTTP3 packet distributions within the `<= 15%` overhead cap, targeting 1D-CNN accuracy `<= 55%`.
4. **Whitelist / Allowlist Filtering:** Dynamic SNI donor pool + `chain` cascade field allow traffic to enter via a whitelisted domestic hop before reaching the foreign exit with full end-to-end encryption.

---

## 7. Verification Scenarios

1. **Determinism Test:** Run client + server twice with `--seed 42 --budget-padding 0.10` over an identical 100 KB byte stream. Assert identical sequence of wire frame lengths, padding counts, and epoch rotation points (diff = empty).
2. **Active Probing Deflection Test:** Send raw `curl --resolve <donor>:443:<ghost_ip> https://<donor>` and mutated replay of a captured ClientHello without valid `auth_tag`. Assert response certificate and HTTP status match the real donor site byte-for-byte.
3. **Throughput Budget & Anomaly Rotation Test:** Stream 10 MB through GHOST with `--budget-padding 0.12`. Assert total wire overhead `<= 15%` and verify polymorphic epoch rotation triggers when synthetic packet loss (`>= 3/16`) is injected without any fixed timer firing.
