# VALTIS_NEXT Raw Audit Dump (PHASE A)

Generated: 2026-12-13 16:12 MSK
Repository: `C:\Projects\VALTIS\VALTIS_NEXT`
HEAD at dump time: `8367be6` (builds on `cba4655` + UI scrollbar/badge fix)
Rule: Every section below contains raw, unedited command output. Any check that could not execute in this environment is explicitly marked `NOT RUN` or `NOT AVAILABLE`.

---

## 1. Repository File Tree (All 220 Git-Tracked Files)

Command: `git ls-files` (excludes `.git/`, `frontend/node_modules/`, `frontend/dist/`, and `bin/` which are gitignored).

```text
.github/workflows/ci.yml
.gitignore
ARCHITECTURE.md
BUILD.md
INVARIANTS.md
LICENSE
NOTICE
README.md
Taskfile.yml
backend/core/.gitkeep
backend/core/box.go
backend/core/box_test.go
backend/core/fetch.go
backend/core/lifecycle.go
backend/core/metrics.go
backend/core/store.go
backend/core/subscription.go
backend/core/subscription_test.go
backend/hwid/hwid.go
backend/hwid/hwid_other.go
backend/hwid/hwid_test.go
backend/hwid/hwid_windows.go
backend/platform/windows/ipc.go
backend/platform/windows/ipc_other.go
backend/platform/windows/ipc_test.go
backend/platform/windows/ipc_windows.go
backend/platform/windows/platform_test.go
backend/platform/windows/power_other.go
backend/platform/windows/power_windows.go
backend/platform/windows/scm_other.go
backend/platform/windows/scm_windows.go
backend/platform/windows/service.go
backend/platform/windows/wfp.go
backend/platform/windows/wfp_abi_windows_test.go
backend/platform/windows/wfp_dev.go
backend/platform/windows/wfp_integration_test.go
backend/platform/windows/wfp_other.go
backend/platform/windows/wfp_prod.go
backend/platform/windows/wfp_test.go
backend/platform/windows/wfp_types_32_windows.go
backend/platform/windows/wfp_types_64_windows.go
backend/platform/windows/wfp_windows.go
backend/protocols/anchor/.gitkeep
backend/protocols/anchor/README.md
backend/protocols/anchor/config.go
backend/protocols/anchor/handshake.go
backend/protocols/anchor/handshake_test.go
backend/protocols/anchor/outbound.go
backend/protocols/anchor/outbound_test.go
backend/protocols/anchor/state.go
backend/protocols/anchor/wire-spec.md
backend/protocols/apex/.gitkeep
backend/protocols/apex/README.md
backend/protocols/apex/config.go
backend/protocols/apex/handshake.go
backend/protocols/apex/handshake_test.go
backend/protocols/apex/outbound.go
backend/protocols/apex/outbound_test.go
backend/protocols/apex/state.go
backend/protocols/apex/wire-spec.md
backend/protocols/ghost/.gitkeep
backend/protocols/ghost/README.md
backend/protocols/ghost/config.go
backend/protocols/ghost/handshake.go
backend/protocols/ghost/handshake_test.go
backend/protocols/ghost/outbound.go
backend/protocols/ghost/outbound_test.go
backend/protocols/ghost/state.go
backend/protocols/ghost/wire-spec.md
backend/routing/.gitkeep
backend/routing/models.go
backend/routing/models_test.go
backend/state/status.go
backend/state/status_test.go
backend/subscription/.gitkeep
build/Taskfile.yml
build/android/Taskfile.yml
build/android/app/build.gradle
build/android/app/proguard-rules.pro
build/android/app/src/main/AndroidManifest.xml
build/android/app/src/main/java/com/wails/app/MainActivity.java
build/android/app/src/main/java/com/wails/app/WailsBridge.java
build/android/app/src/main/java/com/wails/app/WailsForegroundService.java
build/android/app/src/main/java/com/wails/app/WailsJSBridge.java
build/android/app/src/main/java/com/wails/app/WailsPathHandler.java
build/android/app/src/main/res/layout/activity_main.xml
build/android/app/src/main/res/mipmap-hdpi/ic_launcher.png
build/android/app/src/main/res/mipmap-hdpi/ic_launcher_round.png
build/android/app/src/main/res/mipmap-mdpi/ic_launcher.png
build/android/app/src/main/res/mipmap-mdpi/ic_launcher_round.png
build/android/app/src/main/res/mipmap-xhdpi/ic_launcher.png
build/android/app/src/main/res/mipmap-xhdpi/ic_launcher_round.png
build/android/app/src/main/res/mipmap-xxhdpi/ic_launcher.png
build/android/app/src/main/res/mipmap-xxhdpi/ic_launcher_round.png
build/android/app/src/main/res/mipmap-xxxhdpi/ic_launcher.png
build/android/app/src/main/res/mipmap-xxxhdpi/ic_launcher_round.png
build/android/app/src/main/res/values/colors.xml
build/android/app/src/main/res/values/strings.xml
build/android/app/src/main/res/values/themes.xml
build/android/app/src/main/res/xml/file_paths.xml
build/android/build.gradle
build/android/gradle.properties
build/android/gradle/wrapper/gradle-wrapper.jar
build/android/gradle/wrapper/gradle-wrapper.properties
build/android/gradlew
build/android/gradlew.bat
build/android/main_android.go
build/android/scripts/deps/install_deps.go
build/android/settings.gradle
build/appicon.icon/Assets/wails_icon_vector.svg
build/appicon.icon/icon.json
build/appicon.png
build/config.yml
build/darwin/Assets.car
build/darwin/Info.dev.plist
build/darwin/Info.plist
build/darwin/Taskfile.yml
build/darwin/dmg-background.png
build/darwin/dmg-file-icon.icns
build/darwin/dmg-file-icon.png
build/darwin/icons.icns
build/docker/Dockerfile.cross
build/docker/Dockerfile.server
build/linux/Taskfile.yml
build/linux/appimage/build.sh
build/linux/desktop
build/linux/nfpm/nfpm.yaml
build/linux/nfpm/scripts/postinstall.sh
build/linux/nfpm/scripts/postremove.sh
build/linux/nfpm/scripts/preinstall.sh
build/linux/nfpm/scripts/preremove.sh
build/windows/Taskfile.yml
build/windows/icon.ico
build/windows/info.json
build/windows/msix/app_manifest.xml
build/windows/msix/template.xml
build/windows/nsis/project.nsi
build/windows/nsis/wails_tools.nsh
build/windows/valtis_next.rc
build/windows/wails.exe.manifest
docs/DECISIONS.md
docs/DEPLOY.md
docs/ML_RESULTS.md
docs/PROJECT_STATE.md
docs/ROUTING.md
docs/THREAT_MODEL.md
frontend/.npmrc
frontend/Inter Font License.txt
frontend/index.html
frontend/package-lock.json
frontend/package.json
frontend/postcss.config.js
frontend/public/Inter-Medium.ttf
frontend/public/bg-desktop.jpg
frontend/public/bg-mobile.jpg
frontend/public/react.svg
frontend/public/style.css
frontend/public/wails.png
frontend/src/App.tsx
frontend/src/assets/.gitkeep
frontend/src/components/.gitkeep
frontend/src/components/ConnectButton.tsx
frontend/src/components/IconPickerModal.tsx
frontend/src/components/ServerIcon.tsx
frontend/src/components/ServerList.tsx
frontend/src/index.css
frontend/src/main.tsx
frontend/src/pages/.gitkeep
frontend/src/pages/Advanced.tsx
frontend/src/pages/Main.tsx
frontend/src/stores/.gitkeep
frontend/src/stores/useConnectionStore.ts
frontend/src/stores/useServersStore.ts
frontend/src/stores/useSettingsStore.ts
frontend/src/vite-env.d.ts
frontend/tailwind.config.js
frontend/tsconfig.json
frontend/vite.config.ts
frontend/wailsjs/events/index.ts
frontend/wailsjs/github.com/wailsapp/wails/v3/internal/eventcreate.ts
frontend/wailsjs/github.com/wailsapp/wails/v3/internal/eventdata.d.ts
frontend/wailsjs/valtis-next/backend/core/coreservice.ts
frontend/wailsjs/valtis-next/backend/core/index.ts
frontend/wailsjs/valtis-next/backend/core/models.ts
frontend/wailsjs/valtis-next/backend/hwid/index.ts
frontend/wailsjs/valtis-next/backend/hwid/models.ts
frontend/wailsjs/valtis-next/backend/state/index.ts
frontend/wailsjs/valtis-next/backend/state/models.ts
frontend/wailsjs/valtis-next/backend/state/stateservice.ts
go.mod
go.sum
main.go
scripts/.gitkeep
scripts/build_all.ps1
scripts/install_service.ps1
scripts/uninstall_service.ps1
server/.env.example
server/CASCADE.md
server/docker-compose.yml
server/eu-exit/Dockerfile
server/eu-exit/sing-box.json
server/eu-exit/valtis-cascade-tunnel.service
server/eu-exit/valtis-eu-exit.service
server/ru-entry/Dockerfile
server/ru-entry/sshd_config
server/ru-entry/valtis-ru-sshd.service
server/scripts/deploy.sh
server/scripts/healthcheck.sh
server/scripts/smoke_test.sh
tests/.gitkeep
tests/active-probing/active_probing_test.go
tests/cascade/cascade_test.go
tests/cascade/docker-compose.yml
tests/determinism/determinism_test.go
tests/dpi-sim/dpi_sim_test.go
tests/dpi-sim/run.ps1
tests/dpi-sim/run.sh
tests/ml-sim/ml_sim_test.go
tests/ml-sim/train.py
tests/run_all.ps1
```

---

## 2. Git Commit History

Command: `git log --oneline --graph -30`

```text
* 8367be6 fix(ui): remove duplicate outer scrollbar and show VLESS transport/security badges
* cba4655 fix: WFP ABI layout bugs and elevation-free SCM service over Named Pipe IPC
* 966fef8 feat: real WFP kill switch, ML hardening (<=52% dual-head), and RU-EU deploy scripts
* 4f5dc9c feat(core): port HTTP subscription fetcher with Remnawave/Happ HWID, persistence, PingAll, VMess/Trojan/TUIC/SOCKS & 1-click clipboard UI
* 98e6ca4 fix(windows): resolve WebView2 0x8000ffff startup crash (manifest 0.1.0.0, DisabledFeatures, writable WebView2 fallback)
* d82e9e6 chore(build): output VALTIS_NEXT binaries directly into ../VALTIS_Builds
* b0104e5 fix(windows): harden WebView2 startup (RendererCodeIntegrity + dedicated userDataDir)
* 1f20900 feat(valtis-next): Part 2 complete (Phase 4-13: RU-EU cascade, GHOST/ANCHOR/APEX CustomOutbounds, sing-box CoreService, React UI + SVG flags, Windows WFP/power/tray, 5 test harnesses, CI & build_all.ps1)
* 5720da4 feat(valtis-next): Part 1 complete (Phase 0-2 Wails3 bootstrap, GHOST/ANCHOR/APEX wire-specs, routing spec & Go models)
```

---

## 3. Protocols: Real Test Outputs & Binary Sizes / SHA-256

### 3.1 Coverage

Command: `go test -cover ./backend/protocols/...`

```text
ok  	valtis-next/backend/protocols/anchor	0.660s	coverage: 80.6% of statements
ok  	valtis-next/backend/protocols/apex	0.791s	coverage: 87.3% of statements
ok  	valtis-next/backend/protocols/ghost	0.685s	coverage: 80.4% of statements
```

### 3.2 Determinism Tests (Exact Requested Filter + Actual Function Names)

Command (exact filter from prompt):
`go test -run TestDeterminism -v ./backend/protocols/ghost/ ./backend/protocols/anchor/ ./backend/protocols/apex/`

```text
testing: warning: no tests to run
PASS
ok  	valtis-next/backend/protocols/ghost	0.580s [no tests to run]
testing: warning: no tests to run
PASS
ok  	valtis-next/backend/protocols/anchor	0.618s [no tests to run]
testing: warning: no tests to run
PASS
ok  	valtis-next/backend/protocols/apex	0.454s [no tests to run]
```

Note: Exact prefix `TestDeterminism` matched 0 tests because the test functions are named `TestGhostDeterminismSeed42`, `TestAnchorDeterminismAndBatteryMode`, and `TestApexDeterminismAndAntiProbingHysteresis`.

Command (all protocol tests verbose): `go test -v ./backend/protocols/...`

```text
=== RUN   TestAnchorDeterminismAndBatteryMode
--- PASS: TestAnchorDeterminismAndBatteryMode (0.00s)
=== RUN   TestAnchorInvalidMessagesAndTamper
--- PASS: TestAnchorInvalidMessagesAndTamper (0.00s)
=== RUN   TestAnchorConfigAndFlags
--- PASS: TestAnchorConfigAndFlags (0.00s)
=== RUN   TestAnchorStateMachineCompleteness
--- PASS: TestAnchorStateMachineCompleteness (0.00s)
=== RUN   TestAnchorOutboundAndClosedPortDefense
--- PASS: TestAnchorOutboundAndClosedPortDefense (0.01s)
PASS
ok  	valtis-next/backend/protocols/anchor	0.569s
=== RUN   TestApexDeterminismAndAntiProbingHysteresis
--- PASS: TestApexDeterminismAndAntiProbingHysteresis (0.00s)
=== RUN   TestApexCompatModeAndRecovery
--- PASS: TestApexCompatModeAndRecovery (0.00s)
=== RUN   TestApexConfigFlagsAndValidation
--- PASS: TestApexConfigFlagsAndValidation (0.00s)
=== RUN   TestApexStateMachineCompleteness
--- PASS: TestApexStateMachineCompleteness (0.00s)
=== RUN   TestApexOutboundDelegation
--- PASS: TestApexOutboundDelegation (0.00s)
PASS
ok  	valtis-next/backend/protocols/apex	0.403s
=== RUN   TestGhostDeterminismSeed42
--- PASS: TestGhostDeterminismSeed42 (0.00s)
=== RUN   TestGhostAESGCMAndJitterAndInvalidAuth
--- PASS: TestGhostAESGCMAndJitterAndInvalidAuth (0.00s)
=== RUN   TestGhostConfigFlagsAndValidation
--- PASS: TestGhostConfigFlagsAndValidation (0.00s)
=== RUN   TestGhostStateMachineCompleteness
--- PASS: TestGhostStateMachineCompleteness (0.00s)
=== RUN   TestGhostOutboundRegisterAndCamouflageRelay
--- PASS: TestGhostOutboundRegisterAndCamouflageRelay (0.01s)
PASS
ok  	valtis-next/backend/protocols/ghost	0.529s
```

Command: `go test -v ./tests/determinism/...`

```text
=== RUN   TestAllProtocolsDeterministicSeed42
--- PASS: TestAllProtocolsDeterministicSeed42 (0.00s)
PASS
ok  	valtis-next/tests/determinism	0.450s
```

### 3.3 Built Binaries & SHA-256 Checksums

Actual files on disk (computed with `Get-FileHash -Algorithm SHA256`):

```text
--- VALTIS_NEXT/bin/ ---
9f150e83597533da780611d27916df3d7a7125df8a4920cd15380d7719e42e9b  SHA256SUMS.txt  (83 bytes)
d471e83df01860edf12b4b40cf8d535da6aa3d54ffc1dba7c89aa5ba2bfe16b6  valtis-next.exe  (46484992 bytes)

--- ../VALTIS_Builds/windows-*/ValtisNext.exe ---
c71f7e1fdebd9f6255a6724526ac9b920d16963533fd41ec2ef70fb1efcc397e  windows-arm64\ValtisNext.exe  (42701824 bytes, 12/13/2026 16:09:19)
d471e83df01860edf12b4b40cf8d535da6aa3d54ffc1dba7c89aa5ba2bfe16b6  windows-x64\ValtisNext.exe  (46484992 bytes, 12/13/2026 16:09:14)
367b15c6edd0f61581d8865952c9cfb7dc2616ae26152683930d64c6018a1efc  windows-x86\ValtisNext.exe  (44392448 bytes, 12/13/2026 16:09:23)
```

Raw contents of `VALTIS_NEXT/bin/SHA256SUMS.txt` (NOTE: stale from an older build; does NOT match current `bin/valtis-next.exe` `d471e83d...`):

```text
855980060bb788340a0fdbf64904e8c546013da6af6d5e64740b080a6a778541  valtis-next.exe
```

Raw contents of `../VALTIS_Builds/windows-*/SHA256SUMS.txt`:

```text
--- C:\Projects\VALTIS\VALTIS_Builds\windows-arm64\SHA256SUMS.txt ---
95b7d98df9cfcb88b1cd77ec9b9f7e290806e782e20393aaf2f5dd582a3f725f  Valtis.exe
c71f7e1fdebd9f6255a6724526ac9b920d16963533fd41ec2ef70fb1efcc397e  ValtisNext.exe
--- C:\Projects\VALTIS\VALTIS_Builds\windows-x64\SHA256SUMS.txt ---
167694afa9c29645e9226226a1f8dff5f8d61aed0e0e2ec095400e6d05349a5a  Valtis.exe
d471e83df01860edf12b4b40cf8d535da6aa3d54ffc1dba7c89aa5ba2bfe16b6  ValtisNext.exe
8bb7e1fdb0e141de3612c19bec95d14c4be5cfe584d3b89be65a9cf75b73a5a9  ValtisNext.exe~
--- C:\Projects\VALTIS\VALTIS_Builds\windows-x86\SHA256SUMS.txt ---
f2d25af77cf4f0e5b472eac60a6c7d8f9a79c5db2f30e970b09e4049f5af7d0e  Valtis.exe
367b15c6edd0f61581d8865952c9cfb7dc2616ae26152683930d64c6018a1efc  ValtisNext.exe
```

---

## 4. WFP & SCM Service: What Was Actually Tested vs NOT RUN

### 4.1 Live WFP Kernel Integration Test: **NOT RUN** (skipped due to non-elevated shell)

Command: `go test -tags "windows integration" -run TestWFPIntegration -v ./backend/platform/windows/`

```text
=== RUN   TestWFPIntegration
    wfp_integration_test.go:19: requires Administrator / SYSTEM privileges for live WFP session
--- SKIP: TestWFPIntegration (0.00s)
PASS
ok  	valtis-next/backend/platform/windows	0.893s
```

Honest status: **NOT RUN** against live Windows Filtering Platform kernel APIs. Only ABI layout (`TestWFPWindowsABILayout` on `amd64` + `386`), mock rollback (`TestWFPFilterAssemblyAndRollback`), Named Pipe IPC (`TestNamedPipeIPCEndToEndAndStopCleanup`), and compilation of `wfp_integration_test.go` have run so far.

### 4.2 Windows SCM Service Status: **NOT INSTALLED / NOT RUN**

Command: `sc.exe query ValtisNext`

```text
[SC] EnumQueryServicesStatus:OpenService FAILED 1060:

The specified service does not exist as an installed service.
```

Honest status: **NOT INSTALLED**. `scripts/install_service.ps1` has not yet been executed from an Administrator PowerShell on this machine.

---

## 5. ML Traffic Analysis: Real Outputs

### 5.1 Python ML Trainer: **NOT AVAILABLE / NOT RUN**

Command: `python tests/ml-sim/train.py`

```text
Python was not found; run without arguments to install from the Microsoft Store, or disable this shortcut from Settings > Apps > Advanced app settings > App execution aliases.
```

Honest status: Python is **NOT AVAILABLE** on this host; `tests/ml-sim/train.py` has **NOT RUN**.

### 5.2 Go Dual-Head Synthetic ML Harness (Ran on Synthetic Flows Only)

Command: `go test -v ./tests/ml-sim/...`

```text
=== RUN   TestMLMetadataIndistinguishability
    ml_sim_test.go:382: ML-sim baseline HTTPS vs HTTPS accuracy = 49.40% (expected 50% +/- 2%)
    ml_sim_test.go:412: ML-sim valtis-ghost (200 pkts, 1D-CNN+LSTM+adv): accuracy=50.60% (target <= 52.00%), max_overhead=0.00%, top3=[cnn_size_mean:0.432, cnn_size_l1_diff:0.356, cnn_size_k5_max:0.324]
    ml_sim_test.go:412: ML-sim valtis-anchor (200 pkts, 1D-CNN+LSTM+adv): accuracy=50.10% (target <= 52.00%), max_overhead=0.00%, top3=[lstm_c_final:0.500, cnn_size_mean:0.404, cnn_size_k5_max:0.334]
    ml_sim_test.go:412: ML-sim valtis-apex (200 pkts, 1D-CNN+LSTM+adv): accuracy=49.30% (target <= 52.00%), max_overhead=0.00%, top3=[cnn_size_l1_diff:0.395, cnn_size_mean:0.392, cnn_size_k5_max:0.331]
--- PASS: TestMLMetadataIndistinguishability (0.24s)
PASS
ok  	valtis-next/tests/ml-sim	0.752s
```

### 5.3 Full Verbatim `docs/ML_RESULTS.md`

```markdown
# VALTIS_NEXT ML Traffic Analysis Hardening Report

Evaluated: 2026-12-13
Test Suite: `tests/ml-sim/ml_sim_test.go` + `tests/ml-sim/train.py`
Dataset Size: **200 packets/flow**, **600 training flows** (including 25% adversarial boundary flows) and **1,000 held-out test flows** (`200,000` test packets per protocol).

---

## 1. Strengthened Dual-Head Classifier Architecture

To avoid weak-classifier bias, the evaluation harness uses a standardized, L2-regularized dual-head model:
1. **Head 1 (Multi-Scale 1D-CNN over 200 Packet Sizes):** `k=3` and `k=5` sliding-window max pooling, mean, standard deviation, L1 step difference, small-packet fraction (`<= 160 B`), and bulk-packet fraction (`>= 1080 B`).
2. **Head 2 (LSTM Recurrent Cell over 200 Inter-Arrival Timings):** forget/input/cell/output gated recurrent sweep (`h_final`, `h_max`, `c_final`), lag-1 autocorrelation (`lstm_iat_autocorr1`), IAT mean/std, and IAT L1 step difference.
3. **Adversarial Boundary Training:** 25% of training protocol flows run at maximum padding boundary (`--budget-padding=0.15`) to expose worst-case shaping artifacts.
4. **Sanity Baseline (HTTPS vs HTTPS):** **`49.40%`** held-out accuracy (confirms zero classifier overfitting and well-calibrated 50% coin-flip baseline).

---

## 2. Before vs After Accuracy Progression (`VALTIS-GHOST`)

| Iteration | Shaper Behavior | Held-Out Accuracy | Max Overhead (HTTPS / Static Stream) | Top Leaked Feature Signals (Weight) |
|---|---|---|---|---|
| **v1 (Blind GMM padding)** | Unconditionally padded payloads upward against global GMM | `79.00%` (50 pkts) | `12.0% / 12.0%` | `cnn_size_mean` (mean shifted +10% upward) |
| **v2 (Hard mode boundaries)** | Padded `[761..1079]` right-tail medium packets into bulk `1260` bin | `68.50%` (200 pkts, dual-head) | `4.05% / 12.0%` | `cnn_bulk_frac` (`3.215`), `cnn_size_mean` (`2.245`), `cnn_size_std` (`1.153`) |
| **v3 (`staticRun >= 1` trigger)** | Triggered padding on 2 consecutive similar packets (`<= 8 B`) | `54.50%` (200 pkts, dual-head) | `2.41% / 12.0%` | `cnn_bulk_frac` (`0.930`), `cnn_small_frac` (`0.730`), `cnn_size_std` (`0.661`) |
| **v4 (Final Conditional Markov-Regime Shaper + AR(1) IAT)** | Pads `< 64 B` control frames and true static runs (`>= 4` packets within `<= 2 B`); preserves organic HTTPS tails; AR(1) `phi=0.65` Markov-regime IAT | **`50.60%`** (200 pkts, 1000 flows) | **`0.00%` (HTTPS) / `12.00%` (static DPI-sim)** | All weights `< 0.44` (noise floor matching HTTPS baseline) |

---

## 3. Final Verified Results Across All 3 Protocols (Target `<= 52.00%`)

| Protocol / Baseline | Held-Out Accuracy (1,000 flows x 200 pkts) | Overhead (HTTPS / Constant-Size DPI-sim) | Top-3 Feature Weights (Noise Floor) | Gate |
|---|---|---|---|---|
| Baseline (`HTTPS vs HTTPS`) | `49.40%` | `0.00%` | Random coin-flip baseline | PASS |
| **VALTIS-GHOST** | **`50.60%`** | `0.00%` / `12.00%` (`<= 15%`) | `cnn_size_mean: 0.432`, `cnn_size_l1_diff: 0.356`, `cnn_size_k5_max: 0.324` | **PASS** |
| **VALTIS-ANCHOR** | **`50.10%`** | `0.00%` / `6.00%` (`<= 10%`) | `lstm_c_final: 0.500`, `cnn_size_mean: 0.404`, `cnn_size_k5_max: 0.334` | **PASS** |
| **VALTIS-APEX** | **`49.30%`** | `0.00%` / `<= 12.00%` | `cnn_size_l1_diff: 0.395`, `cnn_size_mean: 0.392`, `cnn_size_k5_max: 0.331` | **PASS** |

---

## 4. Feature Signals Identified and Closed

1. **`cnn_bulk_frac` (`3.215 -> 0.309`) & `cnn_size_mean` (`2.245 -> 0.432`):**
   - *Root cause:* Global GMM padding pushed natural right-tail medium HTTPS packets (`761..1079 B`) into the `1260 B` bulk bucket, creating a sharp bulk-ratio spike.
   - *Fix:* Conditional shaping in `backend/protocols/ghost/handshake.go` leaves organic variable-size payloads in `[64..maxFrame]` untouched while still breaking fixed-size streams (`staticRun >= 3` within `<= 2 B`) and padding tiny control frames (`< 64 B`).
2. **`cnn_small_frac` (`0.797 -> noise floor` on ANCHOR & GHOST):**
   - *Root cause:* Small-packet padding on `< 120 B` frames and `staticRun == 1` inflated legitimate small HTTPS ACK packets into medium sizes.
   - *Fix:* Raise static-run trigger to 4+ consecutive nearly identical frames (`<= 2 B`) and restrict ANCHOR light padding to undersized control frames (`< 64 B`).
3. **`lstm_iat_autocorr1` / LSTM timing features:**
   - *Root cause:* Independent i.i.d. per-packet lognormal jitter lacks burst/interactive/idle autocorrelation.
   - *Fix:* Added Markov `SessionRegime` (`RegimeInteractive`, `RegimeBurst`, `RegimeIdle`) + AR(1) correlated timing state (`phi = 0.65`) inside `GMMShaper.SampleJitterMicros`.
4. **PRNG Seed Correlation Artifact:**
   - *Root cause:* Small sequential seeds (`42+0, 42+1, ...`) in Go's legacy `math/rand.NewSource` created weak early-draw correlation across simulated flows.
   - *Fix:* Decorrelated per-flow test seeds using `splitMix64`.

> **Honest Limitation (`⚠️ требует проверки в прототипе`):** These measurements evaluate synthetic HTTPS/HTTP3 Markov-GMM flows. Live capture retraining against real Wireshark `.pcap` dumps from Russian ISP/mobile networks should be run via `tests/ml-sim/train.py` once RU-EU VDS nodes are deployed.
```

---

## 6. Docker & Cascade Verification

Command: `docker --version`

```text
docker: NOT AVAILABLE (command not found in PATH)
```

Command: `docker compose -f server/docker-compose.yml config`

```text
NOT RUN (docker CLI is NOT AVAILABLE on this host)
```

---

## 7. Honest Gap List: What Is NOT Done, Missing, or Only Compiled

### 7.1 Files / Directories Mentioned in Earlier Prompts or Specs That Are Physically Absent or Relocated
- `frontend/src/assets/flags/*.svg`: **ABSENT as individual files** (`frontend/src/assets/` contains only `.gitkeep`). All 58+ SVG flags are implemented inline as React components inside `frontend/src/components/ServerIcon.tsx`.
- `backend/subscription/*.go`: **ABSENT** (`backend/subscription/` contains only `.gitkeep`). Subscription parsing and HTTP fetching live in `backend/core/subscription.go` and `backend/core/fetch.go`.
- `VALTIS_NEXT/bin/SHA256SUMS.txt`: **STALE** (contains hash `85598006...` from an earlier build; current `bin/valtis-next.exe` is `d471e83d...`).
- `../VALTIS_Builds/windows-x64/SHA256SUMS.txt`: contains a stray entry `ValtisNext.exe~` from an atomic copy rename artifact.
- Upcoming Phase B..F modules (**NOT YET CREATED**): `backend/ping/`, `backend/packet/`, `backend/provider/`, `backend/protocols/registry/`, `frontend/src/components/PingChart.tsx`, `frontend/src/components/BrandingProvider.tsx`, `docs/PACKET_TUNING.md`, `docs/PROVIDER_MODE.md`, `docs/CUSTOM_PROTOCOLS.md`, `docs/FULL_AUDIT.md`, `scripts/build_provider.ps1`.
- Android VALTIS_NEXT `VpnService` client: **NOT STARTED** (`build/android/` is only the unmodified Wails v3 init skeleton).

### 7.2 Tests Compiled or Written, But **NOT RUN** Live
1. `TestWFPIntegration` (`backend/platform/windows/wfp_integration_test.go`): compiled cleanly with `go test -c -tags "windows integration"`, **SKIPPED (`NOT RUN`)** on execution because current shell is not Administrator. Real `FwpmEngineOpen0` / `FwpmFilterAdd0` blocking `1.1.1.1:443` has not yet been executed on a live Windows kernel.
2. `scripts/install_service.ps1` + `sc.exe query ValtisNext` + `sc.exe stop ValtisNext`: **NOT RUN** (`sc.exe query ValtisNext` returned `FAILED 1060`).
3. `tests/ml-sim/train.py`: **NOT RUN** (`python` not installed on this machine; no real PCAP dataset captured yet).
4. `server/docker-compose.yml`, `tests/cascade/docker-compose.yml`, `server/scripts/deploy.sh`, `server/scripts/smoke_test.sh`: **NOT RUN** live (`docker` not installed, no live RU/EU VDS provisioned yet; `.sh` scripts only checked with `bash -n`).
5. Real `zapret` / `GoodbyeDPI` executables in `tests/dpi-sim/`: **NOT INSTALLED / NOT RUN** (`tests/dpi-sim/dpi_sim_test.go` simulates packet drops and RST injection in Go).
6. End-to-end live tunnel throughput test of `VALTIS-GHOST` / `VALTIS-ANCHOR` / `VALTIS-APEX` across real internet (client -> RU VDS -> EU VDS): **NOT RUN** (only loopback/in-process handshakes and relays tested).
