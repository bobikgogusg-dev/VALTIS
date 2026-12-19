# VALTIS-ANCHOR (`valtis-anchor`)

Go `sing-box` `CustomOutbound` reference implementation matching [wire-spec.md](wire-spec.md).

## Key Guarantees
- **Noise_NK Cryptography:** `Noise_NK_25519_ChaChaPoly_SHA256` with encrypted 2-byte length prefixes (`k_len`) and zero plaintext headers.
- **Closed-Port Active Probing Defense:** Unauthenticated/replayed probes receive `0` response bytes before silent disconnect (`HandleClosedPortConnection`).
- **Energy Budget & Uniform Keep-Alive:** Non-clustered uniform keep-alive `[22s..58s]` (`[55s..115s]` in battery mode) derived strictly from `--seed`; `--battery-mode` or `<20%` battery disables shaping (`0%` padding).
- **Session Migration:** MOBIKE-like authenticated ticket migration (`BuildMigrateRequest` / `VerifyMigrateRequest`).
