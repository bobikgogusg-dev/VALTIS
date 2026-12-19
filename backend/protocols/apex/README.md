# VALTIS-APEX (`valtis-apex`)

Go `sing-box` `CustomOutbound` adaptive meta-controller matching [wire-spec.md](wire-spec.md).

## Key Guarantees
- **Fallback Ladder:** `valtis-ghost -> valtis-anchor -> vless-reality -> hysteria2 -> cascade` in `native` mode; standard interoperable transports (`vless-reality -> hysteria2`) in `compat` mode.
- **Anti-Probing Hysteresis:** Never switches on a single dropped packet. Requires failure quorum `K_fail >= 3` plus deterministic randomized dwell `[1.5s..5.0s]` derived strictly from `--seed`.
- **DPI-Profile Health Evaluation:** Evaluates UDP silent drops, TCP RST bursts, SNI blocks, and sustained loss `>= 25%` rather than naive ping.
