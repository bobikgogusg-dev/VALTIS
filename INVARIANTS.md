# VALTIS_NEXT Invariants

All engineering, protocol, routing, and UI decisions in `VALTIS_NEXT` must satisfy these 11 invariants without exception.

1. **Determinism.** Every randomization (padding sizes, inter-packet delays, rotation thresholds, fallback switch delays, keep-alive jitter) is strictly deterministic for a given `seed` via explicit PRNG instances (`math/rand/v2` or seeded `math/rand.New`). Calling `math/rand.Seed(time.Now())` or unseeded global PRNG in protocol paths is forbidden.
2. **Zero Statistical Outliers.** No anomalous packet behavior (unbounded size spikes, uncharacteristic timing bursts, or periodic beacons). All packet lengths and inter-arrival times remain within configured target distributions.
3. **State Machine Completeness.** Every protocol and client connection state defines explicit transitions for `success`, `timeout`, and `error` (plus explicit cancellation/shutdown). Unhandled transitions are defects.
4. **Minimal Detection Artifacts.** Zero fixed magic bytes on the wire, zero static packet/frame sizes, zero fixed-interval heartbeats, zero plaintext protocol banners.
5. **Single Source of Truth.** Connection state, subscription parsing, protocol orchestration, and routing evaluation live exclusively in the Go backend (`backend/`). React (`frontend/`) is strictly a view and command dispatch layer over Wails v3 bindings.
6. **sing-box Core Integration.** The network engine is `sing-box` embedded as a Go library. Custom protocols (`GHOST`, `ANCHOR`, `APEX`) integrate via `CustomOutbound` / outbound adapters.
7. **Interoperability & Compatibility.** Standard URI schemes (`vltis-ghost://`, `vltis-anchor://`, `vltis-apex://`, plus `vless://`, `vmess://`, `trojan://`, `ss://`, `hy2://`, `tuic://`, `wg://`) and sing-box outbound JSON remain supported so third-party tooling can interoperate.
8. **Legal Hygiene.** Licensed under GNU GPL-3.0 (`LICENSE`). `NOTICE` retains explicit upstream attribution to Throne (`https://github.com/throneproj/Throne`).
9. **iOS Excluded.** Zero iOS targets, iOS build manifests, Swift/Objective-C wrappers, or `build/ios` directories anywhere in the repository.
10. **Zero Fabricated Artifacts.** Every file, build, test, or metric referenced in reports must physically exist and be verified directly in this repository.
11. **Provider & User Config Parity.** Every setting available to the end user is also configurable by a VPN provider via signed remote config with strict precedence: `defaults < provider remote config < user override (only when allowed and not locked by provider)`.
