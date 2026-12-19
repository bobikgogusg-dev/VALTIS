# VALTIS GenUp Protocol Overview

GenUp (`valtis-genup`) is VALTIS_NEXT's maximum-resilience protocol designed for aggressive DPI and ML-based traffic classifiers while staying compatible with `sing-box` (`CustomOutbound`) and URI sharing (`genup://`).

## Architecture

Instead of inventing an unproven cipher from scratch (Invariant #18), GenUp composes four audited components:

| Component | Role | Security / Evasion Property |
|---|---|---|
| **Chameleon** | Per-epoch + per-mutation HKDF polymorphic framing | Zero static magic bytes; AEAD-tag-masked 12B nonce + keystream-masked permuted 8B header |
| **UDPN** | Adaptive carrier (`UDP -> TCP -> TLS`) | Survives UDP blocking and stateful throttling automatically |
| **UPGen** | Deterministic Markov-regime shaper + AR(1) IAT | Holds dual-head 1D-CNN+LSTM accuracy at coin-flip noise floor (`<= 52%`, overhead `<= 15%`) |
| **Adaptive Ladder** | Drop-triggered mutation and fallback | Escalates `MutateFormat -> UDP/TCP/TLS -> GHOST -> ANCHOR -> APEX -> Cascade` |

## URI Format & sing-box JSON

Compact Base64URI:
```text
genup://<base64url(ConfigJSON)>#Warsaw%20GenUp
```

Query URI:
```text
genup://<psk_b64>@eu.example.com:443?pk=<x25519_pub_b64>&sni=www.microsoft.com,www.cloudflare.com&profile=adaptive&transport=auto&seed=42#Warsaw%20GenUp
```

sing-box Outbound JSON:
```json
{
  "type": "valtis-genup",
  "tag": "proxy",
  "server": "eu.example.com",
  "server_port": 443,
  "public_key": "<base64url-32B>",
  "psk": "<base64url-32B>",
  "sni_donors": ["www.microsoft.com", "www.cloudflare.com"],
  "profile": "adaptive",
  "transport": "auto",
  "seed": 42,
  "budget_padding": 0.12
}
```

## Verification Gates

- Unit & determinism tests (`seed=42` x2): `go test -cover ./backend/protocols/genup/...` (`>= 85%`)
- 250-frame zero static header byte audit: `TestGenUpDeterminismSeed42AndZeroStaticHeaderBytes`
- Dual-head 1D-CNN + LSTM + adversarial ML-sim: `go test -v ./tests/ml-sim/...` (`valtis-genup <= 52.00%`)
- Active probing donor camouflage: `TestGenUpActiveProbingAndOutboundDial`
