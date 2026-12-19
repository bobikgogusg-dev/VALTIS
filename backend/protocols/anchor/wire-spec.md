# VALTIS-ANCHOR Wire Specification (`vltis-anchor://`, `valtis-anchor`)

Status: Specification v1.0 (Part 1 Design Freeze)
Transport: TCP (primary) or QUIC with controlled jittered keep-alive
Role: Ultra-reliable, battery-conscious transport with Noise_NK cryptography, seamless Wi-Fi <-> cellular session migration, whitelist cascade compatibility, and silent closed-port defense against active probing.

---

## 1. URI Scheme & Configuration Parameters

```text
vltis-anchor://<base64url-server-pubkey>@<host>:<port>?transport=<tcp|quic>&seed=<uint64>&battery=<auto|low>&cascade=<0|1>#<name>
```

| Parameter | Type | Description |
|---|---|---|
| `server-pubkey` | 32-byte X25519 (base64url) | Server static Noise_NK public key `rs` |
| `transport` | `tcp` or `quic` | Underlying carrier (default `tcp` for stability under UDP throttling) |
| `seed` | `uint64` | Deterministic PRNG seed for uniform keep-alive jitter and light padding |
| `battery` | `auto` or `low` | Energy budget mode; when device battery `< 20%` (or `--battery-mode`), disables generative shaping completely |
| `cascade` | `0` or `1` | Enables domestic whitelist-entry cascade traversal |

---

## 2. Wire Format & Packet Table

**Zero fixed magic bytes, zero static packet sizes.**

After Noise_NK completes, every frame's 2-byte length prefix is encrypted with a dedicated header AEAD/keystream derived from the Noise transport split (`k_len`), preventing static header inspection or cleartext length clustering.

### 2.1 Transport Frame Layout

| Field | Size (bytes) | Protected By | Notes |
|---|---|---|---|
| `enc_frame_len` | 2 + 16 (tag) | ChaCha20-Poly1305 (`k_len`, `n_len`) | Encrypted total length of inner record (`payload + pad + meta`); indistinguishable from random stream bytes |
| `frame_type` | 1 | ChaCha20-Poly1305 (`k_data`, `n_data`) | `0x01` DATA, `0x02` KEEPALIVE, `0x03` MIGRATE_REQ, `0x04` MIGRATE_ACK, `0x05` CLOSE |
| `session_ticket_id` | 8 (only on `MIGRATE_*`) | ChaCha20-Poly1305 (`k_data`, `n_data`) | Opaque encrypted session identifier for MOBIKE-like migration |
| `payload` | variable (`0..16300`) | ChaCha20-Poly1305 (`k_data`, `n_data`) | Tunneled stream bytes |
| `padding` | variable (`0..L_pad`) | ChaCha20-Poly1305 (`k_data`, `n_data`) | Uniformly sampled from `PRNG(seed)` in normal mode; `0` bytes in `--battery-mode` (`< 20%` battery) |
| `data_tag` | 16 | AEAD authentication tag | Authenticates `frame_type || payload || padding` |

---

## 3. Handshake (`Noise_NK_25519_ChaChaPoly_SHA256`) & Migration

### 3.1 Initial Handshake (1-RTT)

```text
Noise_NK_25519_ChaChaPoly_SHA256:
  <- s                     (Server static public key known out-of-band via URI)
  ...
  -> e, es                 (Client sends ephemeral E_c + AEAD-encrypted init payload + random pad)
  <- e, ee                 (Server replies ephemeral E_s + AEAD-encrypted session ticket + random pad)
```

1. **Client -> Server (`Msg1`):**
   - Generates ephemeral `(e_c, E_c)`, computes `es = DH(e_c, rs)`.
   - Encrypts client metadata (`protocol_caps`, `timestamp_bucket`, optional `resume_ticket`, deterministic pad `[16..96]` bytes from `PRNG(seed)`).
   - No fixed header precedes `E_c`; first 32 bytes are uniform Elligator/X25519 ephemeral key bytes.
2. **Active Probing Defense (Closed-Port Behavior):**
   - Server validates `Msg1` AEAD tag and `timestamp_bucket` (`+-30s`) plus replay cache in constant time.
   - **On any failure (bad tag, truncated bytes, replay, garbage probe):** Server sends **ZERO bytes**, immediately drops/resets with OS-indistinguishable silent discard (or TCP RST matching closed port policy), preventing any protocol oracle.
3. **Server -> Client (`Msg2`):**
   - Generates `(e_s, E_s)`, computes `ee = DH(e_s, E_c)`, splits Noise cipher states into `(c_send, c_recv)` plus header-length keys `(k_len_c, k_len_s)`.
   - Issues an AEAD-encrypted opaque `session_ticket` (valid 24h, rotated on use) for fast resumption and path migration.

### 3.2 Session Resumption & MOBIKE-Like Migration (Wi-Fi <-> Cellular)

When the OS reports an interface change (e.g. Wi-Fi -> 5G/LTE) or client IP changes:
1. Client opens a new socket/path without tearing down upper-layer TCP streams.
2. Client sends `MIGRATE_REQ` encrypted under current session key + `session_ticket` + fresh challenge nonce `N_m`.
3. Server verifies ticket and AEAD tag, binds the existing tunnel context to the new 5-tuple, and replies `MIGRATE_ACK(N_m)` over the new path.
4. Old socket is drained and closed with zero plaintext leak during handoff.

---

## 4. Keep-Alive Jitter & Energy Budget

**Zero fixed-interval heartbeats (Invariant #4).**

- **Uniform Non-Clustered Keep-Alive:** Next keep-alive interval `T_ka` is drawn uniformly from `[22s, 58s]` using `PRNG(seed)` (`22000 + rng.Intn(36000)` ms), and reset whenever any real user data frame is sent. If real traffic flows, zero keep-alive frames are emitted.
- **Battery Energy Budget:**
  - **Normal mode (`battery >= 20%`):** Light uniform padding (`<= 6%` throughput overhead) + jittered keep-alive `[22s, 58s]`.
  - **Low-battery mode (`battery < 20%` or `--battery-mode`):** Generative shaping and padding are **disabled completely (`0%` padding overhead)**, and idle keep-alive window relaxes to `[55s, 115s]` uniform jitter to minimize radio wakeups.

| Mode | Padding Overhead | Keep-Alive Jitter Window |
|---|---|---|
| Normal (`battery >= 20%`) | `<= 6%` throughput | Uniform `[22s, 58s]` (suppressed during data flow) |
| Battery Saver (`battery < 20%`) | `0%` (shaping disabled) | Uniform `[55s, 115s]` (suppressed during data flow) |

---

## 5. Complete State Machine

Every state defines explicit `success`, `timeout`, and `error` transitions.

| State | Event / Outcome | Next State | Action |
|---|---|---|---|
| `IDLE` | `connect` (success) | `HANDSHAKE` | Seed PRNG from `seed`, open TCP/QUIC carrier, send `Noise_NK Msg1` |
| `IDLE` | `timeout` | `IDLE` | No-op (already idle) |
| `IDLE` | `error` (invalid URI/key) | `FAILED` | Return configuration error |
| `HANDSHAKE` | `Msg2` valid (success) | `ACTIVE` | Install split Noise keys + `session_ticket`, schedule uniform `T_ka` |
| `HANDSHAKE` | `timeout` (`3000 ms`) | `FAILED` | Close socket, zeroize ephemeral state, emit `handshake_timeout` |
| `HANDSHAKE` | `error` (RST / AEAD fail) | `FAILED` | Close socket, zeroize state, emit `handshake_error` |
| `ACTIVE` | frame read/write (success) | `ACTIVE` | Forward payload, reset `T_ka` timer |
| `ACTIVE` | interface/IP change detected | `MIGRATING` | Pause outbound flush, open new path, send `MIGRATE_REQ` |
| `ACTIVE` | `timeout` (keep-alive unanswered after `4000 ms`) | `RESUMING` | Attempt fast ticket resumption on fresh socket |
| `ACTIVE` | `error` (socket EOF / AEAD fail) | `RESUMING` | Preserve ticket, initiate session resumption |
| `MIGRATING` | `MIGRATE_ACK` valid (success) | `ACTIVE` | Switch active socket, flush buffered frames |
| `MIGRATING` | `timeout` (`2500 ms`) | `RESUMING` | Fall back to full ticket resumption |
| `MIGRATING` | `error` (new path refused) | `FAILED` | Abort migration, report `migrate_error` |
| `RESUMING` | ticket accepted (success) | `ACTIVE` | Restore cipher state, resume forwarding |
| `RESUMING` | `timeout` (`3500 ms`) | `FAILED` | Drop stale ticket, notify APEX/caller |
| `RESUMING` | `error` (ticket expired/rejected) | `HANDSHAKE` | Discard ticket, perform clean 1-RTT Noise_NK handshake (max 1 retry, else `FAILED`) |
| `FAILED` | `reset` / `disconnect` | `IDLE` | Zeroize all key material |

---

## 6. Threat Model Coverage

1. **Passive DPI:** Encrypted length headers (`k_len`), zero plaintext protocol fields, zero static frame sizes, and pure random-looking `Noise_NK` ephemeral keys leave no static byte signatures.
2. **Active Probing:** Invalid/replayed `Msg1` probes receive zero response bytes (closed-port behavior) with constant-time AEAD checks and replay cache, preventing server fingerprinting.
3. **ML Traffic Analysis:** Non-clustered uniform keep-alive intervals (suppressed when real traffic is active) eliminate periodic heartbeat spikes; normal-mode light padding smooths small control frames within `<= 6%` overhead.
4. **Whitelist / Allowlist Filtering:** `cascade=1` runs ANCHOR cleanly over a whitelisted domestic RU entry tunnel into an EU exit node without altering Noise_NK end-to-end security.

---

## 7. Verification Scenarios

1. **Closed-Port Active Probing Test:** Send HTTP `GET /`, TLS ClientHello, and bit-flipped `Msg1` to ANCHOR server port. Assert server transmits `0` bytes back and produces identical timing/disconnect behavior across all invalid probes.
2. **Determinism & Battery Mode Test:** Run ANCHOR twice with `--seed 777` and inspect generated keep-alive intervals and padding lengths (diff = empty). Then run with `--battery-mode` and verify `0` padding bytes are emitted (`0%` shaping overhead).
3. **Network Migration Test:** Establish an active stream over local socket A, switch client source address/port to socket B via `MIGRATE_REQ`, and assert zero dropped stream bytes and `ACTIVE -> MIGRATING -> ACTIVE` state log.
