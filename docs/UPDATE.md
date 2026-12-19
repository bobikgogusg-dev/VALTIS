# VALTIS_NEXT Signed Auto-Update Specification

Updates are verified cryptographically with **Ed25519** + **SHA-256** and support automatic rollback on download corruption or failed post-install verification.

## Manifest Format (`manifest.json`)

Published at the `update_channel` URL defined in the Provider Remote Config:

```json
{
  "version": "1.2.0",
  "released_at": "2026-12-13T16:00:00Z",
  "download_url": "https://provider.example.com/releases/ValtisNext-1.2.0-x64.exe",
  "sha256": "7fb2d94afc5883d9de0aa165101684309bb5e36d307ad15c259ccd233a88acb6",
  "size_bytes": 32823808,
  "release_notes": "WFP Service IPC & packet tuning improvements",
  "public_key": "<base64-ed25519-pubkey>",
  "signature": "<base64-ed25519-signature>"
}
```

## Verification & Rollback Pipeline

1. **Jittered Schedule:** Background update checks run every `24h +/- 2h` deterministically from `seed` (never fixed-interval).
2. **Ed25519 Verification:** `backend/update/updater.go` clears `"signature"`, serializes canonical JSON, and verifies against the provider's pinned Ed25519 public key. Forged or tampered manifests are rejected immediately.
3. **SHA-256 Staging:** The update binary downloads to `<target>.staged` while streaming through SHA-256. Any mismatch deletes `<target>.staged` and returns `ErrHashMismatchRolledBack`.
4. **Atomic Swap + Rollback:** Existing binary is backed up to `<target>.bak` before swap. If the post-install verifier fails, `<target>.bak` is immediately restored byte-for-byte.
