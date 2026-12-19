# VALTIS_NEXT Antivirus, PE Hygiene, and Signing Verification Log

Last updated: 2026-12-15
Toolchain: `go1.27.4` (`CGO_ENABLED=0 GOOS=windows`, `-buildvcs=true`, no `-s -w`, no `-trimpath`, no `-H windowsgui`, no UPX, no garble).

---

## 1. PE Structural Analysis: Vanilla Go Baseline vs `ValtisNext.exe` (PHASE AV3)

Both binaries compiled with the exact same `go1.27.4` toolchain (`CGO_ENABLED=0 GOOS=windows GOARCH=amd64`) and inspected using Go stdlib `debug/pe` + `debug/buildinfo` + Shannon entropy calculation.

| PE Property | Baseline (`hello_baseline.exe`) | `ValtisNext.exe` (`windows-x64`) | Assessment |
|---|---|---|---|
| File Size | `2,502,144` bytes | `49,120,768` bytes | Normal for embedded sing-box + Wails v3 + WebView2 assets |
| Overall Shannon Entropy | `6.9381` bits/byte | `6.9841` bits/byte (`+0.046`) | Matches vanilla Go baseline (zero packing/encryption anomaly) |
| `.text` Entropy | `6.2619` | `6.1512` | Normal x86-64 Go code (packed/obfuscated binaries sit near `7.8-8.0`) |
| `.rdata` Entropy | `5.6078` | `6.1042` | Normal read-only strings + type metadata + embedded UI bundle |
| `.data` Entropy | `4.5279` | `6.3032` | Normal initialized data |
| `.symtab` Entropy / COFF Symbols | `5.1178` (`2,647` symbols) | `5.4514` (`44,559` symbols) | Intact, non-stripped standard Go symbols |
| `.zdebug_*` DWARF Sections | 8 sections present | 8 identical sections present | Standard Go compiler DWARF preserved |
| `gopclntab` (`runtime.main`) | Intact (`true`) | Intact (`true`) | Unmodified standard Go pclntab |
| `debug/buildinfo` VCS Metadata | Go `1.27.4` | Go `1.27.4`, `vcs.revision`, `vcs.time` | Embedded via `-buildvcs=true` |
| PE Subsystem | `WINDOWS_CUI (3)` | `WINDOWS_CUI (3)` | Matches vanilla Go default (no `-H windowsgui` anomaly) |
| `.rsrc` Resource Section | Absent (`0` bytes) | **`48,640` bytes** (`go-winres`) | Full `RT_GROUP_ICON`, `RT_MANIFEST` (`asInvoker`), 8-field `RT_VERSION` |
| Imported DLLs / Functions | `1` DLL (`kernel32.dll`, `47` funcs) | `1` DLL (`kernel32.dll`, `50` funcs) | Standard Go runtime imports only (3 extra standard timer/sync funcs) |
| Dangerous Imports Audit | `VirtualAlloc` (Go runtime heap) | `VirtualAlloc` (Go runtime heap only) | **0** `WriteProcessMemory`, **0** `CreateRemoteThread`, **0** `SetWindowsHookEx`, **0** `GetAsyncKeyState`, **0** raw `Nt*`/`Zw*` |
| Compiled Binary LOLBin String Scan | `[]` (`0` hits) | `[]` (`0` hits) | **0** `rundll32.exe`, `powershell -enc`, `regsvr32.exe`, `bitsadmin.exe`, `certutil.exe`, `wmic.exe`, `lsass.exe`, `ntds.dit` |
| Source Code `syscall.NewLazyDLL` Audit | n/a | **`0` remaining** | All Win32 loaders upgraded to `golang.org/x/sys/windows.NewLazySystemDLL` (`LOAD_LIBRARY_SEARCH_SYSTEM32`) |
| Authenticode Security Directory | `0` bytes (`NotSigned`) | `0` bytes (`NotSigned`) | **Pending SignPath Foundation onboarding (see Section 2)** |
| Reproducible Build (2x consecutive) | n/a | `REPRODUCIBLE_MATCH=True` | Byte-for-byte identical SHA-256 across rebuilds of same commit |

### Why `VirtualAlloc` Appears in Both Baseline and `ValtisNext.exe`
Every Go Windows binary imports `VirtualAlloc`, `VirtualFree`, and `VirtualQuery` from `kernel32.dll` inside Go's own memory allocator (`runtime/mem_windows.go`). VALTIS_NEXT never calls `VirtualAlloc` from application code, never touches foreign process memory, and never injects DLLs or shellcode.

### Note on WFP Kill Switch & Windows Notifications Hygiene
- Windows Filtering Platform (`backend/platform/windows/wfp_windows.go`) uses documented `fwpuclnt.dll` APIs loaded via `windows.NewLazySystemDLL` strictly when running with LocalSystem service privileges; unprivileged GUI execution never modifies WFP filters or calls `WinDivert`.
- Desktop notifications (`backend/platform/windows/notify_windows.go`) use pure Win32 `Shell_NotifyIconW` (`NIF_INFO`), avoiding Wails' COM `HKCU\Software\Classes\CLSID\...\LocalServer32` registration key.
- External URL launching (`backend/core/openurl_windows.go`) uses `ShellExecuteW` via `windows.NewLazySystemDLL("shell32.dll")`, with zero child `cmd.exe` / `rundll32.exe` / `powershell.exe` spawning.

---

## 2. Release & VirusTotal Detection Tracking Table (Honest Status)

> Important: VirusTotal detection rates, SignPath Foundation approval, Microsoft WDSI Submission IDs, and SmartScreen cross-PC reputation checks CANNOT be fabricated locally and are updated ONLY after real external execution.

| Version | Date | Commit | Architecture | Size (bytes) | Authenticode Signed | SHA-256 | VirusTotal Detections | SignPath / SmartScreen / WDSI Status |
|---|---|---|---|---|---|---|---|---|
| `1.1.0` (GUI + Inno Setup) | `2026-12-15` | `HEAD` | `windows-x64` (`ValtisNext.exe`, `WINDOWS_GUI`) | `49,125,376` | `No (SignPath pending)` | `e78538bae878223eed41edcd70c21a792b934fd6d5f3e867ce324e23df27d5a9` | `PENDING_USER_UPLOAD` | Local PE hygiene PASS; no console window; SignPath + VT + WDSI pending user |
| `1.1.0` (GUI + Inno Setup) | `2026-12-15` | `HEAD` | `windows-arm64` (`ValtisNext.exe`, `WINDOWS_GUI`) | `45,131,776` | `No (SignPath pending)` | `6e47de9a757b99a1572d330f7c3968fadfcf3426e5c36d087f5cb92bc141b668` | `PENDING_USER_UPLOAD` | Local PE hygiene PASS; no console window; SignPath + VT + WDSI pending user |
| `1.1.0` (GUI + Inno Setup) | `2026-12-15` | `HEAD` | `windows-x86` (`ValtisNext.exe`, `WINDOWS_GUI`) | `46,816,256` | `No (SignPath pending)` | `8781bf754158b6c5ddd5eb0a222d39faf4a80aa9e79e47b730bea762ffebf235` | `PENDING_USER_UPLOAD` | Local PE hygiene PASS; no console window; SignPath + VT + WDSI pending user |
| `1.1.0` (Installer) | `2026-12-15` | `HEAD` | `VALTIS-Setup-1.1.0-x64.exe` (Inno Setup 6.7.3) | `22,703,482` | `No (SignPath pending)` | `75e9636faaadc51dbe07ba4e0b08595540aac9d7b46394314ba50875d5cca2d8` | `PENDING_USER_UPLOAD` | Inno Setup 6.7.3 (`asInvoker`, RU/EN, dark-adaptive, 0 warnings) |
| `1.1.0` (Installer) | `2026-12-15` | `HEAD` | `VALTIS-Setup-1.1.0-arm64.exe` (Inno Setup 6.7.3) | `20,845,244` | `No (SignPath pending)` | `a1c0a7d75a88d762a47b9010caeeb626b48230472ab87cbf5a0f3226c616d82a` | `PENDING_USER_UPLOAD` | Inno Setup 6.7.3 (`asInvoker`, RU/EN, dark-adaptive, 0 warnings) |
| `1.1.0` (Installer) | `2026-12-15` | `HEAD` | `VALTIS-Setup-1.1.0-x86.exe` (Inno Setup 6.7.3) | `21,793,671` | `No (SignPath pending)` | `0752ee153aadb7cc57256f93dc0eb63a4060193efbe0c7670ed9d1e0007f31ea` | `PENDING_USER_UPLOAD` | Inno Setup 6.7.3 (`asInvoker`, RU/EN, dark-adaptive, 0 warnings) |

---

## 3. Microsoft Security Intelligence False Positive Submission Template (PHASE AV4)

- **Portal:** https://www.microsoft.com/wdsi/filesubmission (sign in with Microsoft Entra ID, required since 2024-05-20)
- **Submission Type:** `Software developer` (or `File incorrectly detected as malware`)
- **Product:** `Microsoft Defender Antivirus`
- **Detection Name:** `<copy exact Defender alert name, e.g. Trojan:Win32/Wacatac.B!ml>`
- **Attached File(s):** Signed (after SignPath) `ValtisNext.exe` (`windows-x64`, `windows-arm64`, `windows-x86`)
- **Status:** `PENDING_USER_SUBMIT` (Submission ID: `TBD after upload`)

### Copy-Paste Description & Reproducibility Block

```text
VALTIS (ValtisNext.exe) is a free, open-source Windows VPN client licensed under GPL-3.0.
Source repository: https://github.com/<YOUR_GITHUB_USER>/VALTIS_NEXT
Code signing policy: https://github.com/<YOUR_GITHUB_USER>/VALTIS_NEXT/blob/main/CODE_SIGNING.md
Signing status: <Signed by SignPath Foundation / Unsigned pre-release pending SignPath>

The binary is a clean Go + Wails v3 desktop GUI wrapping embedded sing-box networking libraries.
It is NOT packed, NOT obfuscated, and NOT stripped (full Go symbols, DWARF, VCS info, and VS_VERSION_INFO intact).
Zero LOLBins, zero process injection, zero credential access, zero unsigned kernel drivers.

Reproducible build details:
- Toolchain: go1.27.4 (CGO_ENABLED=0 GOOS=windows GOARCH=amd64)
- Resources: go-winres v0.3.3 (winres/winres.json + winres/valtis.manifest)
- Command: go build -buildvcs=true -tags "production,with_quic,with_wireguard,with_utls,with_clash_api,wv2runtime.browser,badlinkname" -ldflags "-checklinkname=0 -X main.version=1.1.0 -X main.commit=<COMMIT> -X main.buildDate=<BUILD_DATE>" -o ValtisNext.exe .
- Commit: <COMMIT>
- SHA-256 (windows-x64): <FINAL_SHA256_FROM_SECTION_5>

Detection appears to be a generic Go/Wails ML false positive. Please analyze and clear this sample.
```

---

## 4. Top-10 Antivirus Vendor Submission Checklist & Template (PHASE AV4)

VirusTotal is an aggregator and does not clear vendor detections itself. Submit false positives individually only to vendors that flag the uploaded sample. Official directory: https://docs.virustotal.com/docs/false-positive-contacts

| # | Vendor | Submission Portal / Contact | Status | Tracking / Ticket ID |
|---|---|---|---|---|
| 1 | Microsoft Defender | https://www.microsoft.com/wdsi/filesubmission | `PENDING_USER_SUBMIT` | `TBD` |
| 2 | Kaspersky | https://opentip.kaspersky.com/ (`Submit to reanalyze`) | `PENDING_USER_SUBMIT` | `TBD` |
| 3 | ESET | `samples@eset.com` (password-protected zip `infected` or ESET web form) | `PENDING_USER_SUBMIT` | `TBD` |
| 4 | Bitdefender | https://www.bitdefender.com/consumer/support/answer/29358/ | `PENDING_USER_SUBMIT` | `TBD` |
| 5 | Avast | https://www.avast.com/false-positive-file-form.php | `PENDING_USER_SUBMIT` | `TBD` |
| 6 | AVG | https://www.avg.com/false-positive-file-form.php | `PENDING_USER_SUBMIT` | `TBD` |
| 7 | McAfee / Trellix | `virus_research@trellix.com` | `PENDING_USER_SUBMIT` | `TBD` |
| 8 | Symantec / Broadcom | https://symsubmit.symantec.com/ | `PENDING_USER_SUBMIT` | `TBD` |
| 9 | Trend Micro | https://success.trendmicro.com/dcx/s/false-positive | `PENDING_USER_SUBMIT` | `TBD` |
| 10 | Sophos | https://support.sophos.com/support/s/filesubmission | `PENDING_USER_SUBMIT` | `TBD` |
| 11 | Fortinet | https://www.fortiguard.com/faq/onlinescanner | `PENDING_USER_SUBMIT` | `TBD` |

### Copy-Paste Vendor Email / Web Form Text

```text
Subject: False Positive Report - VALTIS Open-Source VPN Client (GPL-3.0)

Hello Security Team,

Our open-source Windows desktop VPN client VALTIS (ValtisNext.exe, licensed under GPL-3.0) is being flagged as a false positive.

- VirusTotal Report URL: <INSERT_VT_URL>
- File Name: ValtisNext.exe
- SHA-256: <INSERT_FINAL_SHA256>
- Source Code (GPL-3.0): https://github.com/<YOUR_GITHUB_USER>/VALTIS_NEXT
- Code Signing Policy: https://github.com/<YOUR_GITHUB_USER>/VALTIS_NEXT/blob/main/CODE_SIGNING.md
- Signing Status: <Signed by SignPath Foundation / Unsigned pre-onboarding>
- Build Stack: Go 1.27.4 + Wails v3 + sing-box (unstripped, unpacked, reproducible build)

Please review and whitelist this false positive. Thank you!
```

---

## 5. Final AV5 Verification Summary (Local PASS vs Pending External Gates)

### Verified Locally (PASS)
- `go-winres` v0.3.3 embeds `RT_GROUP_ICON`, `RT_MANIFEST` (`asInvoker`, Win10/11 compat, DPI PerMonitorV2), and all 8 `VS_VERSION_INFO` fields on all 3 architectures (`windows-x64`, `windows-arm64`, `windows-x86`).
- Zero `-s -w`, `-w -s`, `-trimpath`, `-H windowsgui`, `garble`, or `UPX` in build scripts and Taskfiles (`STRIP_OBFUSCATION_HITS=0`).
- Zero LOLBins in Go sources (`LOLBIN_HITS=0`) and zero LOLBin strings inside compiled `ValtisNext.exe` (`BinaryStringLOLBinScan=[]`).
- Zero `syscall.NewLazyDLL` or direct `syscall.Syscall` left in `backend/` (`LAZY_SYSCALL_HITS=0`); all Win32 loaders use `golang.org/x/sys/windows.NewLazySystemDLL`.
- Byte-for-byte reproducible build verified across 2 consecutive `amd64` builds (`REPRODUCIBLE_MATCH=True`).
- PE structural entropy matches vanilla `go1.27.4` baseline (`Overall: 6.9841 vs 6.9381`, `.text: 6.1512 vs 6.2619`), non-stripped `gopclntab` + `44,559` COFF symbols intact, 1 imported DLL (`kernel32.dll`).
- Full test suite PASS: `29/29` Go packages (`backend/probe` 85.6%, `backend/state` 100.0%), `8/8` test harnesses, `tsc && vite build` PASS, all 5 `SHA256SUMS.txt` verified.
- Unprivileged live smoke test on `VALTIS_Builds/windows-x64/ValtisNext.exe`: `ALIVE_AFTER_3S=True`, `STRAY_CACHE_DB=False`.
- `CODE_SIGNING.md`, `.github/workflows/ci.yml`, `.github/workflows/release.yml` (SignPath `sign-windows` + post-sign `SHA256SUMS.txt`), and `README.md` `Antivirus & SmartScreen` section ready.

### External Gates Pending User Action (Cannot Be Run Locally)
1. **Push repo to GitHub & apply to SignPath Foundation:** https://signpath.org/apply using `CODE_SIGNING.md`, install SignPath GitHub App, add the 5 `SIGNPATH_*` GitHub Actions secrets, and tag a release (`v1.1.0-rc1`) so `Get-AuthenticodeSignature .\ValtisNext.exe` returns `Status: Valid` (`CN=SignPath Foundation`).
2. **Upload signed (or current) `ValtisNext.exe` to VirusTotal:** record real detection ratio & vendor names into Section 2 above.
3. **Submit false positives with Microsoft Entra ID:** https://www.microsoft.com/wdsi/filesubmission (using the Section 3 template) and only the specific AV vendors that flag on VirusTotal (Section 4), then validate SmartScreen on a second Windows PC.
