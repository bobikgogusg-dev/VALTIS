# VALTIS_NEXT Provider Mode (Whitelabel & Remote Config)

Provider Mode lets any VPN operator turn `VALTIS_NEXT` into a branded, policy-controlled client either dynamically at runtime (via signed Remote Config URL) or at build time (via `scripts/build_provider.ps1`). When no provider config is active, the client runs as vanilla `VALTIS_NEXT`.

## Precedence Rule (Invariant #11)

`defaults < provider remote config < user override (only when not locked and within provider bounds)`

## Remote Config JSON Schema

```json
{
  "version": 1,
  "provider_id": "acme-vpn",
  "public_key": "<base64-ed25519-pubkey>",
  "signature": "<base64-ed25519-signature>",
  "brand": {
    "name": "AcmeVPN",
    "logo_url": "https://provider.example.com/logo.svg",
    "colors": {
      "primary": "#FF6B00",
      "secondary": "#00E5FF",
      "bg": "#07090F",
      "surface": "#111623",
      "text": "#FFFFFF"
    },
    "show_powered_by": true
  },
  "subscription_url": "https://provider.example.com/sub/{uuid}",
  "ping_endpoint": "https://provider.example.com/ping",
  "allowed_ping_types": ["tcp", "tls", "protocol"],
  "allowed_protocols": ["valtis-ghost", "valtis-anchor", "acme-stealth-v1"],
  "locked_settings": {
    "mtu": 1420,
    "padding_budget": 0.12
  },
  "custom_protocols": [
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
      }
    }
  ],
  "routing": { "rules": [] },
  "update_channel": "https://provider.example.com/updates/manifest.json"
}
```

## Security & Caching

1. **Ed25519 Signature Verification:** `backend/provider/remote_config.go` clears `"signature"`, serializes canonical JSON, and verifies the Ed25519 signature before applying branding, locks, or custom protocols. Unsigned or tampered configs are rejected.
2. **Local Cache + Jittered Refresh:** Validated configs are stored in `provider_config_cache.json` and refreshed every `24h +/- 2h` deterministically (no fixed-interval heartbeat).
3. **Locked Settings:** `locked_settings` are enforced in Go (`backend/provider/locks.go` + `backend/packet/tuning.go`) so UI modifications cannot bypass provider policy.
4. **Live Branding:** `frontend/src/components/BrandingProvider.tsx` applies CSS custom properties (`--valtis-primary`, `--valtis-secondary`, `--valtis-bg`, `--valtis-surface`, `--valtis-text`), brand title, and logo without restarting the app.

## Whitelabel Build Mode

```powershell
powershell -ExecutionPolicy Bypass -File scripts\build_provider.ps1 -ProviderConfig scripts\examples\acme-provider.json
```

This embeds the signed provider manifest into `backend/provider/embedded_config.json`, compiles `../VALTIS_Builds/providers/<BrandName>.exe` with `-tags production`, and restores `embedded_config.json` back to vanilla `{}` automatically.
