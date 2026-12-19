# VALTIS-APEX Wire & Control Specification (`vltis-apex://`, `valtis-apex`)

Status: Specification v1.0 (Part 1 Design Freeze)
Layer: Adaptive Meta-Protocol Orchestrator (`CustomOutbound` controller over `GHOST`, `ANCHOR`, `VLESS+Reality`, `Hysteria2`, and RU-EU Cascade)
Role: Deterministic anti-probing transport selection and multi-tier fallback ladder driven by real DPI-profile telemetry.

---

## 1. URI Scheme & Operating Modes

```text
vltis-apex://<profile-id>@<primary-host>:<port>?mode=<native|compat>&seed=<uint64>&cascade=<entry_id>&ladder=<ghost,anchor,reality,hy2,cascade>#<name>
```

| Parameter | Type | Description |
|---|---|---|
| `mode` | `native` or `compat` | `native`: full ladder starting with `GHOST -> ANCHOR -> standard -> cascade`. `compat`: restricts active transports to standard interoperable protocols (`VLESS+Reality`, `Hysteria2`) for third-party servers. |
| `seed` | `uint64` | Deterministic PRNG seed controlling randomized switch hysteresis delays and probe ordering. |
| `ladder` | ordered list | Explicit fallback priority (default: `ghost -> anchor -> vless-reality -> hysteria2 -> cascade`). |
| `cascade` | optional endpoint ref | Domestic RU entry hop used at the final tier of the ladder when direct foreign paths are blocked by whitelists. |

---

## 2. Control Plane Envelope & Wire Footprint

**APEX adds zero custom magic bytes on the wire.**

- Data traffic travels exclusively through the currently selected child transport (`GHOST`, `ANCHOR`, `VLESS+Reality`, or `Hysteria2`), inheriting that transport's obfuscation and encryption.
- In-band APEX telemetry probes (when running `native` mode against an APEX-aware server) are carried strictly inside the active child tunnel's encrypted control channel as compact binary TLV frames (zero plaintext headers, zero static sizes):

| TLV Field | Size (bytes) | Protected By | Notes |
|---|---|---|---|
| `tlv_type` | 1 | Active child AEAD tunnel | `0x10` DPI_PROBE_REQ, `0x11` DPI_PROBE_ACK, `0x12` LADDER_HINT |
| `probe_seq` | 4 | Active child AEAD tunnel | Monotonic sequence ID |
| `dpi_profile_flags` | 2 | Active child AEAD tunnel | Bitmask: UDP drop, TLS RST, SNI block, high jitter, whitelist suspected |
| `pad_len` | 1 | Active child AEAD tunnel | Deterministic pad `[4..64]` bytes sampled via `PRNG(seed)` |
| `padding` | variable | Active child AEAD tunnel | Random bytes from `PRNG(seed)` |

---

## 3. Handshake, Health-Check & Anti-Probing Switch Algorithm

### 3.1 Handshake & Bootstrap Sequence
1. Load deterministic PRNG `rng = NewPRNG(seed)` and normalize fallback ladder according to `mode` (`native` vs `compat`).
2. Start at ladder index `idx = 0` (in `native`: `VALTIS-GHOST`; in `compat`: `VLESS+Reality`).
3. Delegate initial transport handshake to `ladder[idx]`.
4. Once `ESTABLISHED`, collect passive flow telemetry (handshake RTT, TCP RST rate, UDP silent-drop ratio, throughput collapse). No fixed-interval active polling is used.

### 3.2 Anti-Probing Delayed Switching (Hysteresis)

Switching immediately on the first dropped packet creates an observable oracle that active DPI can exploit to force protocol downgrades. APEX enforces a strict 3-part hysteresis rule:

1. **Failure Quorum (No Single-Drop Switch):** Transport enters `DEGRADED` only after `K_fail >= 3` consecutive anomalous windows OR sustained packet loss `>= 25%` over `>= 2` windows.
2. **Deterministic Randomized Dwell Delay:** Before promoting to `ladder[idx + 1]`, APEX waits:
   ```text
   dwell_ms = 1500 + rng.Intn(3500)   // deterministic uniform [1.5s, 5.0s] given seed + telemetry
   ```
   If the primary transport recovers during `dwell_ms`, the switch is cancelled cleanly.
3. **Deterministic Telemetry Replay:** Given identical `(seed, telemetry_event_stream)`, APEX produces the exact same sequence of states, dwell delays, and selected transports (100% deterministic, Invariant #1).

### 3.3 Fallback Ladder

```text
Tier 0: VALTIS-GHOST (UDP-first, TCP/TLS fallback)     [native only]
   |  (blocked / sustained loss / DPI anomaly)
   v
Tier 1: VALTIS-ANCHOR (Noise_NK TCP/QUIC, low power)   [native only]
   |  (foreign IP/port throttled)
   v
Tier 2: VLESS + Reality (uTLS) -> Hysteria2            [native + compat]
   |  (direct foreign IP blocked by mobile whitelist)
   v
Tier 3: RU-EU Cascade (ANCHOR/GHOST via RU entry)      [whitelist bypass]
```

---

## 4. Overhead Budget

- APEX itself introduces **<= 1.5% additional throughput overhead** (passive telemetry is zero-wire-cost; on-demand DPI-profile probes fire only on anomaly detection, never on a fixed timer).
- Combined overhead (APEX + active child transport) never exceeds the active child transport's hard cap (`<= 15%` for GHOST, `<= 6%` for ANCHOR normal, `0%` for ANCHOR battery-saver).

---

## 5. Complete State Machine

Every state defines explicit `success`, `timeout`, and `error` transitions.

| State | Event / Outcome | Next State | Action |
|---|---|---|---|
| `IDLE` | `start` (success) | `PROBING` | Init `rng(seed)`, select `idx = 0` (`native` or `compat`), dial `ladder[0]` |
| `IDLE` | `timeout` | `IDLE` | No-op |
| `IDLE` | `error` (empty ladder / invalid config) | `FAILED` | Emit `config_error` |
| `PROBING` | child handshake valid (success) | `ACTIVE` | Bind data plane to `ladder[idx]`, reset failure counters |
| `PROBING` | `timeout` (child handshake timeout) | `SWITCH_WAIT` | Record timeout in DPI profile, compute deterministic `dwell_ms` |
| `PROBING` | `error` (RST / unreachable / auth fail) | `SWITCH_WAIT` | Record error in DPI profile, compute deterministic `dwell_ms` |
| `ACTIVE` | normal traffic (success) | `ACTIVE` | Update passive RTT/loss telemetry |
| `ACTIVE` | failure quorum met (`K_fail >= 3`) | `DEGRADED` | Start on-demand DPI-profile probe |
| `ACTIVE` | `timeout` (child idle/stall timeout) | `DEGRADED` | Escalate to `DEGRADED` (do not switch instantaneously) |
| `ACTIVE` | `error` (fatal child drop) | `SWITCH_WAIT` | Compute deterministic `dwell_ms` before advancing ladder |
| `DEGRADED` | probe & traffic healthy (success) | `ACTIVE` | Reset `K_fail = 0`, stay on current tier |
| `DEGRADED` | `timeout` (probe unanswered) | `SWITCH_WAIT` | Schedule deterministic randomized dwell before tier switch |
| `DEGRADED` | `error` (RST / DPI block confirmed) | `SWITCH_WAIT` | Schedule deterministic randomized dwell before tier switch |
| `SWITCH_WAIT` | recovery signal during `dwell_ms` (success) | `ACTIVE` | Cancel switch, remain on current tier |
| `SWITCH_WAIT` | `dwell_ms` elapsed & `idx + 1 < len(ladder)` | `PROBING` | Advance `idx = idx + 1`, dial next tier in ladder |
| `SWITCH_WAIT` | `dwell_ms` elapsed & ladder exhausted (`timeout`) | `COOLDOWN` | Wait deterministic backoff `[4s..10s]` before wrapping to `idx = 0` |
| `SWITCH_WAIT` | `error` (user disconnect / fatal OS net down) | `IDLE` | Stop all child transports cleanly |
| `COOLDOWN` | network restored / backoff complete (success) | `PROBING` | Reset `idx = 0`, restart ladder |
| `COOLDOWN` | `timeout` (max retry cycles exceeded) | `FAILED` | Notify UI (`all_transports_blocked`) |
| `COOLDOWN` | `error` (disconnect requested) | `IDLE` | Stop cleanly |
| `FAILED` | `reset` / `reconnect` | `IDLE` | Clear failure history |

---

## 6. Threat Model Coverage

1. **Passive DPI:** Delegates 100% of wire framing to obfuscated child transports (`GHOST`/`ANCHOR`/`Reality`/`Hysteria2`) with zero APEX plaintext signatures or fixed probe intervals.
2. **Active Probing / Downgrade Attacks:** Failure quorum (`K_fail >= 3`) + deterministic randomized `dwell_ms` `[1.5s, 5.0s]` prevent an active censor from triggering instant observable protocol switches via single synthetic packet drops.
3. **ML Traffic Analysis:** Event-driven passive telemetry removes periodic control traffic; child transport shaping keeps packet length/IAT distributions inside normal HTTPS/HTTP3 profiles.
4. **Whitelist / Allowlist Filtering:** When Tiers 0-2 fail against foreign endpoints (characteristic of mobile allowlists), APEX automatically advances to Tier 3 (RU-EU cascade) without manual user intervention.

---

## 7. Verification Scenarios

1. **Deterministic Replay Test:** Feed an identical synthetic telemetry sequence (UDP drop -> TLS RST -> cascade success) twice with `--seed 9001`. Assert identical transition timestamps, identical `dwell_ms` values, and identical final tier selection.
2. **Anti-Probing Hysteresis Test:** Inject a single synthetic packet drop and verify APEX remains in `ACTIVE` (zero switch). Inject 3 consecutive drops and verify APEX transitions `ACTIVE -> DEGRADED -> SWITCH_WAIT -> PROBING(anchor)` only after `dwell_ms >= 1500 ms`.
3. **Compat Mode Test:** Configure `mode=compat` and verify `GHOST` and `ANCHOR` are excluded from the active ladder while `VLESS+Reality -> Hysteria2` executes cleanly.
