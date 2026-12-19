# VALTIS-GHOST (`valtis-ghost`)

Go `sing-box` `CustomOutbound` reference implementation matching [wire-spec.md](wire-spec.md).

## Key Guarantees
- **Zero Fixed Signatures:** Polymorphic wire header field permutation and ChaCha20 XOR masking derived via `HKDF-SHA256(PSK, epoch_id)`.
- **Deterministic Shaping:** 3-component GMM packet-size shaper and bounded lognormal IAT jitter seeded strictly from `Config.Seed` (`--seed`), hard-capped at `<= 15%` throughput overhead (`--budget-padding`).
- **Camouflage Mode:** Time-bucketed HMAC-SHA256 auth token inside handshake; unauthenticated probes transparently splice to the configured live SNI donor (`HandleCamouflageConnection`).
- **PFS Cryptography:** X25519 + ChaCha20-Poly1305 (or AES-256-GCM) with HKDF chain-key ratchet (`Session.Ratchet()`).

## CLI Flags
- `--seed <int64>`: Explicit PRNG seed (default `42`).
- `--budget-padding <0.00..0.15>`: Max padding + jitter throughput overhead (default `0.10`).
- `--battery-mode`: Accepted for flag parity (no-op on GHOST).
