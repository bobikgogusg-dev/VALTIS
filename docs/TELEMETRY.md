# VALTIS_NEXT Privacy-First Crash Reporting

Crash reporting in `VALTIS_NEXT` is strictly **opt-in (OFF by default)** and **manual-send only** (never transmitted automatically in the background).

## What Is Collected (Locally Only Until User Clicks "Send report")

- `timestampUtc`: UTC timestamp of the crash.
- `osVersion`: OS and CPU architecture (`windows/amd64`, `windows/arm64`, `windows/386`).
- `clientVersion`: VALTIS_NEXT build version.
- `protocolVersion`: Active protocol name/version (e.g. `valtis-ghost/1.0`).
- `stackTrace`: Automatically scrubbed Go stack trace.

## What Is Strictly Excluded & Scrubbed

`backend/telemetry/telemetry.go` applies regex scrubbing before saving or previewing any report:

- **Zero IP addresses** (IPv4 and IPv6 replaced with `[REDACTED_IP]`).
- **Zero UUIDs** (replaced with `[REDACTED_UUID]`).
- **Zero hostnames or VPN server addresses** (replaced with `[REDACTED_HOST]`).
- **Zero URLs or VPN URIs** (`https://`, `vless://`, `vltis-*://`, etc. replaced with `[REDACTED_URI]`).
- **Zero local Windows usernames** (`C:\Users\<name>` replaced with `C:\Users\[REDACTED_USER]`).

## Why It Is Safe

1. Opt-in defaults to `false`; `SendReport` returns `ErrOptInDisabled` unless explicitly enabled in `Advanced -> Система`.
2. Users see the **exact JSON payload** (`PreviewJSON`) in the UI before clicking **"Отправить отчёт / Send report"**.
3. No background telemetry beacon or analytics SDK exists anywhere in the binary (Invariant #4).
