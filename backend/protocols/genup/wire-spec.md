# VALTIS GenUp Wire Specification (v1.0)

GenUp is a composite censorship-resistant protocol built from proven building blocks (Invariant #18) and registered as a sing-box `CustomOutbound` (`valtis-genup` / `genup`).

## 1. Composite Building Blocks

1. **Chameleon Polymorphic Framing (`DeriveChameleonFormat`):**
   - Keys derived strictly via `HKDF-SHA256(PSK, epochID || mutationGen, "valtis-genup-chameleon-v1")`.
   - Permutes all 5 logical header fields (`frameType`, `streamID`, `payloadLen`, `padLen`, `flags`) per epoch and per mutation generation.
   - Masks the 8-byte header using `HMAC-SHA256(EpochSalt, "valtis-genup-hdr-v1" || rawNonce)[:8]`.
   - Masks the 12-byte wire nonce using AEAD-tag-keyed masking (`HMAC-SHA256(MaskKey, "valtis-genup-nonce-mask-v1" || aeadTag)[:12]`), guaranteeing **zero constant header bytes** at any offset `0..15`.
2. **UDPN Carrier Layer (`TransportUDP -> TransportTCP -> TransportTLS`):**
   - Supports UDP-first datagram transport with automatic rotation to TCP and TLS 1.3 camouflage if UDP is dropped or throttled.
3. **UPGen Adaptive Shaper (`UPGenShaper`):**
   - Deterministic Markov-regime shaper seeded strictly from `Config.Seed` (`rand.New(rand.NewSource(seed))`).
   - Conditional padding breaks constant-size streams (`staticRun >= 3`) and pads tiny control frames (`< 64 B`) while keeping cumulative overhead `<= 15%` and preserving organic HTTPS packet-size distributions.
   - AR(1) correlated inter-arrival jitter (`phi = 0.65`) reproduces HTTPS/HTTP3 burstiness.
   - Ciphertext + deterministic high-entropy padding maintains Shannon entropy `>= 7.8 bits/byte`.
4. **Adaptive Engine (`AdaptiveController`):**
   - Consecutive drop threshold (`AdaptiveTriggerDrops`, default 2):
     1. Mutate Chameleon wire format (`MutateFormat()`).
     2. Rotate carrier (`UDP -> TCP -> TLS`).
     3. Step down fallback ladder (`valtis-genup -> valtis-ghost -> valtis-anchor -> valtis-apex -> cascade`).

## 2. Handshake & Active Probing Defense

- Client sends 48-byte zero-magic `ClientHello`:
  `[32B X25519 client ephemeral public key || 16B HMAC-SHA256(PSK, "valtis-genup-hello-v1" || sniDonor || epochSlot30s || pub)]`.
- Session keys derived from `HKDF-SHA256(X25519(clientEph, serverStatic), PSK, "valtis-genup-session-v1")` with ChaCha20-Poly1305 AEAD and periodic PFS ratcheting (`Ratchet()`).
- Unauthorized probes without a valid HMAC tag within `+/- 1` 30-second window are transparently spliced to the configured live SNI donor (`HandleProbingConnection`).

## 3. Complete State Machine

States: `IDLE`, `HANDSHAKING`, `ACTIVE`, `MUTATING`, `FALLBACK`, `CLOSED`.
Every state defines deterministic transitions for `START`, `SUCCESS`, `TIMEOUT`, `ERROR`, `DPI_DETECTED`, `MUTATED`, `FALLBACK`, `CLOSE`, and `RESET`.

## 4. Compatibility

- URI: `genup://<base64url(json)>#Name` or `genup://<psk>@<host>:<port>?pk=<pubkey>&sni=<donors>&profile=adaptive&seed=42#Name`.
- sing-box outbound JSON: `"type": "valtis-genup"` (alias `"genup"`).
