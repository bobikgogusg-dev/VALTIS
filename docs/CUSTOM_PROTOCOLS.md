# VALTIS_NEXT Custom Protocol Registry Guide

VPN providers can ship custom branded protocols layered on top of audited built-in VALTIS bases (`valtis-ghost`, `valtis-anchor`, `valtis-apex`) through their Ed25519-signed Provider Remote Config without recompiling the client.

## Security Rules

1. **Whitelist Only:** Custom protocols are accepted exclusively from Ed25519-verified provider configs.
2. **Audited Bases Only:** `base` must be one of `valtis-ghost`, `valtis-anchor`, or `valtis-apex`.
3. **Zero Crypto Downgrades:**
   - `cipher`: only `chacha20-poly1305` or `aes-256-gcm` (`none`, `rc4`, `plain` are rejected).
   - `kex`: only `x25519`.
   - `padding_budget`: strictly `[0.00..0.15]`.
   - `mtu`: strictly `[576..1500]`.
   - `uri_prefix`: must end with `://` and cannot collide with built-in schemes (`vless://`, `ss://`, `vltis-ghost://`, etc.).

---

## 10 Provider Custom Protocol Examples

### 1. AcmeVPN Stealth AES-GCM (`acme-vpn://`)
```json
{
  "name": "acme-stealth-v1",
  "uri_prefix": "acme-vpn://",
  "base": "valtis-ghost",
  "overrides": {
    "cipher": "aes-256-gcm",
    "kex": "x25519",
    "padding_budget": 0.10,
    "sni_pool": ["cdn.acme.com", "static.acme.com"],
    "fragment": "stealth",
    "uTLS": "chrome"
  },
  "notes": "AcmeVPN flagship stealth profile for desktop"
}
```

### 2. Mobile Battery Saver (`acme-eco://`)
```json
{
  "name": "acme-eco-v1",
  "uri_prefix": "acme-eco://",
  "base": "valtis-anchor",
  "overrides": {
    "cipher": "chacha20-poly1305",
    "kex": "x25519",
    "battery_mode": true,
    "seed": 1024
  },
  "notes": "Zero shaping overhead for LTE/5G battery conservation"
}
```

### 3. Adaptive Auto-Ladder (`acme-auto://`)
```json
{
  "name": "acme-auto-v1",
  "uri_prefix": "acme-auto://",
  "base": "valtis-apex",
  "overrides": {
    "seed": 2026
  },
  "notes": "Adaptive GHOST -> ANCHOR -> VLESS+Reality failover"
}
```

### 4. Low-Latency Gaming Profile (`game-turbo://`)
```json
{
  "name": "game-turbo-v1",
  "uri_prefix": "game-turbo://",
  "base": "valtis-ghost",
  "overrides": {
    "cipher": "chacha20-poly1305",
    "kex": "x25519",
    "padding_budget": 0.03,
    "fragment": "off",
    "mtu": 1380,
    "uTLS": "chrome"
  },
  "notes": "Minimal 3% padding for UDP gaming sessions"
}
```

### 5. Aggressive TSPU Fragmentation (`ghost-frag://`)
```json
{
  "name": "ghost-frag-v1",
  "uri_prefix": "ghost-frag://",
  "base": "valtis-ghost",
  "overrides": {
    "cipher": "chacha20-poly1305",
    "kex": "x25519",
    "padding_budget": 0.14,
    "sni_pool": ["www.microsoft.com", "www.apple.com", "cloudflare.com"],
    "fragment": "aggressive",
    "uTLS": "firefox"
  },
  "notes": "Aggressive ClientHello fragmentation for strict ISP links"
}
```

### 6. Corporate Safari Mimicry (`corp-safari://`)
```json
{
  "name": "corp-safari-v1",
  "uri_prefix": "corp-safari://",
  "base": "valtis-ghost",
  "overrides": {
    "cipher": "aes-256-gcm",
    "kex": "x25519",
    "padding_budget": 0.12,
    "sni_pool": ["www.apple.com", "icloud.com"],
    "fragment": "stealth",
    "uTLS": "safari",
    "alpn": ["h2", "http/1.1"]
  },
  "notes": "Matches macOS/Safari TLS fingerprint in enterprise networks"
}
```

### 7. Whitelist-Only RU-EU Cascade Profile (`ru-cascade://`)
```json
{
  "name": "ru-cascade-v1",
  "uri_prefix": "ru-cascade://",
  "base": "valtis-anchor",
  "overrides": {
    "cipher": "chacha20-poly1305",
    "kex": "x25519",
    "battery_mode": false,
    "mtu": 1400,
    "seed": 777
  },
  "notes": "TCP-based Noise_NK tuned for RU-entry -> EU-exit SSH reverse tunnels"
}
```

### 8. Randomized Fingerprint Research Profile (`rand-tls://`)
```json
{
  "name": "rand-tls-v1",
  "uri_prefix": "rand-tls://",
  "base": "valtis-ghost",
  "overrides": {
    "cipher": "aes-256-gcm",
    "kex": "x25519",
    "padding_budget": 0.11,
    "uTLS": "randomized",
    "fragment": "stealth"
  },
  "notes": "Deterministic randomized uTLS fingerprint"
}
```

### 9. High-MTU Fiber Streaming (`fiber-stream://`)
```json
{
  "name": "fiber-stream-v1",
  "uri_prefix": "fiber-stream://",
  "base": "valtis-ghost",
  "overrides": {
    "cipher": "aes-256-gcm",
    "kex": "x25519",
    "padding_budget": 0.08,
    "mtu": 1480,
    "alpn": ["h2"],
    "uTLS": "chrome"
  },
  "notes": "Optimized for 4K video over gigabit fiber with AES-NI"
}
```

### 10. Compat Fallback Hybrid (`hybrid-link://`)
```json
{
  "name": "hybrid-link-v1",
  "uri_prefix": "hybrid-link://",
  "base": "valtis-apex",
  "overrides": {
    "seed": 4242
  },
  "compat_uri": "vless://00000000-0000-0000-0000-000000000000@eu.example.com:443?security=reality&pbk=demo&sni=www.microsoft.com#Compat",
  "notes": "Native APEX with documented VLESS+Reality fallback URI for third-party clients"
}
```

---

## URI Encoding Formats

Providers can issue links in either format:

1. **Base64URL JSON:**
   `acme-vpn://eyJzZXJ2ZXIiOiIxOTguNTEuMTAwLjEwIiwic2VydmVyX3BvcnQiOjQ0MywicHNrIjoiLi4uIn0#Warsaw`
2. **Authority URI:**
   `acme-vpn://<base64url-pubkey>@198.51.100.10:443?psk=<base64url-psk>&seed=42#Warsaw`
