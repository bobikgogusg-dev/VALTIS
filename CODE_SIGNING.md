# Code Signing Policy

Free code signing provided by [SignPath.io](https://signpath.io/), certificate by [SignPath Foundation](https://signpath.org/).

## Signing Scope and Process
- Official Windows release installers (`VALTIS-*-x64.msi`, `arm64.msi`, `x86.msi`) and binaries (`ValtisNext.exe` for `amd64`, `arm64`, and `386`) are Authenticode-signed through SignPath.io using the `release-signing` policy.
- All release binaries are built exclusively on GitHub-hosted runners (`windows-latest`) directly from the public source tree in this repository (`.github/workflows/release.yml`) with `-buildvcs=true`, complete PE metadata (`go-winres`), and no stripping or obfuscation.
- Signing requests are reviewed and approved manually by the project maintainer before publication.
- Checksums (`SHA256SUMS.txt`) are always recomputed strictly after Authenticode signing completes and published alongside the signed binaries.

## Eligibility and Governance
- **License:** GNU General Public License v3.0 (GPL-3.0), OSI-approved open-source license.
- **No proprietary components:** Every shipped component is open-source.
- **Privacy:** Telemetry and crash reporting are strictly opt-in (disabled by default); auto-update checks can be disabled by the user.
- **Team Roles:**
  - **Authors / Approvers:** Project maintainer(s) listed in repository governance.
  - **Reviewers:** All release commits are reviewed in version control prior to tagging.

## Verification for Users
After downloading a signed Windows release, verify both the Authenticode signature and SHA-256 checksum:

```powershell
Get-AuthenticodeSignature .\VALTIS-1.1.0-x64.msi
Get-AuthenticodeSignature .\ValtisNext.exe
Get-FileHash .\VALTIS-1.1.0-x64.msi -Algorithm SHA256
```

Expected signed output: `Status: Valid` with signer `CN=SignPath Foundation`.

## Interim Policy While SignPath Onboarding Is Pending
- Public releases are never signed with self-signed certificates (self-signed certificates do not satisfy Windows SmartScreen trust).
- Any pre-onboarding build is explicitly labeled unsigned in release notes and accompanied by `SHA256SUMS.txt` (and optional maintainer GPG signature `SHA256SUMS.txt.asc`) so users can verify binary integrity before running.
