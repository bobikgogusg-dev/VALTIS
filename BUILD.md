# Building VALTIS_NEXT

Step-by-step guide to reproduce `bin/valtis-next.exe` from a clean Windows 10/11 workstation.

## 1. Required SDKs & Tools

1. **Go 1.23+** (verified on Go 1.27.4) - https://go.dev/dl/
2. **Node.js 20+ (with npm)** - https://nodejs.org/
3. **Wails v3.1.0 CLI**:
   ```powershell
   go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0
   wails3 version
   ```
4. **Microsoft Edge WebView2 Runtime** (preinstalled on Windows 10/11).

## 2. One-Command Build + Full Verification

From the repository root (`VALTIS_NEXT/`):

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\build_all.ps1
```

This script executes:
1. `wails3 generate bindings -ts -d frontend/wailsjs -clean=true`
2. `npm ci && npm run build` (`tsc && vite build --mode production`)
3. `go vet` and `go test -cover ./backend/...`
4. All 5 test harnesses via `.\tests\run_all.ps1` (DPI-sim, ML-sim, active-probing, determinism, cascade)
5. Production binary build with AV-clean tags (`with_external_windivert,wv2runtime.browser`) and `SHA256SUMS.txt` generation.

## 3. Output Artifact Paths

- Windows x64 executable: `bin/valtis-next.exe`
- Checksum manifest: `bin/SHA256SUMS.txt`

## 4. Development Mode (Hot Reload)

```powershell
wails3 dev
```
