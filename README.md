# VALTIS 1.1

Open-source Windows VPN client built on **Wails v3 + Go + React/TypeScript** with an embedded **sing-box 1.14** core (including native **AnyTLS**), bundled **Xray-core** sidecar (XHTTP / ML-KEM-768), native **Wintun TUN** Windows service, deterministic smart routing (`.srs` rule-sets, Multi-Hop, split tunneling), and the unified wave-adaptive **VALTIS-Aegis** protocol (`valtis-aegis://`, 5 interoperable gears with custom feature pipeline and cross-client export to Happ, v2rayN, Hiddify, V2RayTun, Shadowrocket, Nekobox, and Mihomo).

> **Note:** Desktop-first (Windows primary). **iOS is explicitly excluded.**

## Code Signing Policy

Free code signing provided by [SignPath.io](https://signpath.io/), certificate by [SignPath Foundation](https://signpath.org/). See [CODE_SIGNING.md](CODE_SIGNING.md) for the complete signing policy and verification instructions.

## Tech Stack

- **Desktop Shell & Bridge:** Wails v3 (`github.com/wailsapp/wails/v3 v3.1.0`) with generated TypeScript bindings (`frontend/wailsjs/`).
- **Backend & Core:** Go 1.23+ (verified on Go 1.27.4) + embedded `sing-box` (`CustomOutbound` protocol adapters, deterministic routing engine, unified state machine).
- **Frontend:** React 18 + TypeScript + Vite 8 + Tailwind CSS + Zustand (see [ARCHITECTURE.md](ARCHITECTURE.md) and [docs/DECISIONS.md](docs/DECISIONS.md)).

## Repository Overview

- [INVARIANTS.md](INVARIANTS.md) - 10 non-negotiable engineering and security invariants.
- [ARCHITECTURE.md](ARCHITECTURE.md) - System diagram, module boundaries, and frontend stack ADRs.
- [docs/DECISIONS.md](docs/DECISIONS.md) - Architecture Decision Records (ADR log).
- [docs/THREAT_MODEL.md](docs/THREAT_MODEL.md) - Threat matrix (passive DPI, active probing, ML traffic analysis, whitelists).
- [docs/ROUTING.md](docs/ROUTING.md) - Deterministic routing hierarchy, split DNS, app split-tunneling, and fallback cascade.
- Protocol wire specification:
  - [backend/protocols/aegis/wire-spec.md](backend/protocols/aegis/wire-spec.md) - Unified wave-adaptive VALTIS-Aegis specification (5 gears, custom features, ML/DPI defense, client interoperability matrix).

## Prerequisites

- Go 1.23+ (verified on Go 1.27.4)
- Node.js 20+ and npm
- Wails v3 CLI (`go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0`)
- `go-winres` (`go install github.com/tc-hib/go-winres@v0.3.3`)
- Windows 10/11 with Microsoft Edge WebView2 Runtime

## Build & Run

```powershell
# Recommended reproducible multi-arch Windows build (embeds PE metadata via go-winres, runs tests, verifies SHA256SUMS.txt)
powershell -ExecutionPolicy Bypass -File .\scripts\build_all.ps1 -Arch amd64

# Development mode (hot reload)
cd frontend && npm install && cd ..
wails3 generate bindings -ts -d frontend/wailsjs
wails3 dev
```

## Antivirus & SmartScreen

Official Windows installers (`VALTIS-*-x64.msi`, `arm64.msi`, `x86.msi`) and binaries are built exclusively on GitHub-hosted runners (`windows-latest`) via [`.github/workflows/release.yml`](.github/workflows/release.yml) and configured for Authenticode signing via **SignPath Foundation** (see [CODE_SIGNING.md](CODE_SIGNING.md) and [docs/AV_RESULTS.md](docs/AV_RESULTS.md)).

> **Current pre-onboarding note:** While SignPath Foundation onboarding is pending, local or draft Windows builds are unsigned (`Status: NotSigned`). Always verify `SHA256SUMS.txt` before running any downloaded binary.

### 1. Verify Integrity & Signature Before Running

```powershell
# Compare against the official SHA256SUMS.txt published with the release
Get-FileHash .\ValtisNext.exe -Algorithm SHA256

# For signed releases (after SignPath onboarding), Status must be Valid (CN=SignPath Foundation)
Get-AuthenticodeSignature .\ValtisNext.exe
```

### 2. Windows SmartScreen Prompt
If Windows SmartScreen displays an "Unrecognized app" warning on a freshly published release:
1. Verify the SHA-256 hash matches `SHA256SUMS.txt` (and for signed releases verify `Get-AuthenticodeSignature` reports `Valid`).
2. Only after verification passes, click **More info** -> **Run anyway**.

### 3. Reporting a False Positive or Adding an Exclusion
Go binaries embedding networking stacks and WebView2 can occasionally trigger generic ML heuristics (such as `Wacatac.B!ml` or `ML.Attribute.HighConfidence`).
1. First verify the SHA-256 checksum against `SHA256SUMS.txt`.
2. Report the false positive to Microsoft Security Intelligence: https://www.microsoft.com/wdsi/filesubmission (see copy-paste templates in [docs/AV_RESULTS.md](docs/AV_RESULTS.md)).
3. Only after checksum verification passes, if you still need a local Microsoft Defender exclusion for the verified folder:
   - Open **Windows Security -> Virus & threat protection -> Manage settings -> Exclusions -> Add or remove exclusions -> Folder** and select the verified `VALTIS_NEXT` folder.

## License

Licensed under the GNU General Public License v3.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
