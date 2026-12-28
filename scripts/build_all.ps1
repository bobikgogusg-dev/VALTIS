<#
.SYNOPSIS
    Reproducible single-command build and test script for VALTIS_NEXT (Windows x64/x86/arm64).
    Outputs binaries directly into ..\VALTIS_Builds\windows-{x64,x86,arm64}\ValtisNext.exe.
.EXAMPLE
    .\scripts\build_all.ps1
    .\scripts\build_all.ps1 -Arch amd64
#>
[CmdletBinding()]
param(
    [ValidateSet("amd64", "arm64", "386", "all")]
    [string]$Arch = "all",
    [string]$Version = "1.5.1",
    [int]$BuildRev = 0,
    [switch]$SkipTests,
    [string]$OutRoot = "..\VALTIS_Builds"
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path "$PSScriptRoot\..").Path
if (-not [System.IO.Path]::IsPathRooted($OutRoot)) {
    $OutRoot = [System.IO.Path]::GetFullPath((Join-Path $RepoRoot $OutRoot))
}
Set-Location $RepoRoot

$tags = "production,with_quic,with_wireguard,with_utls,with_clash_api,with_gvisor,with_external_windivert,with_external_usbip_drivers,wv2runtime.browser,badlinkname"
$testTags = "with_quic,with_wireguard,with_utls,with_clash_api,with_gvisor,with_external_windivert,with_external_usbip_drivers,badlinkname"
$appVersion = $Version
$buildRev = $BuildRev
if ($buildRev -le 0) {
    $buildRev = 2
    try {
        $cnt = [int](git rev-list --count HEAD 2>$null)
        if ($cnt -gt 0) { $buildRev = [Math]::Min(65534, $cnt) }
    } catch {}
}
$peVersion = "$appVersion.$buildRev"
$gitCommit = (git rev-parse --short HEAD 2>$null)
if ([string]::IsNullOrWhiteSpace($gitCommit)) { $gitCommit = "dev" }
$gitCommitUnix = (git show -s --format=%ct HEAD 2>$null)
if ($gitCommitUnix -match '^\d+$') {
    $buildDate = [DateTimeOffset]::FromUnixTimeSeconds([long]$gitCommitUnix).UtcDateTime.ToString("yyyy-MM-ddTHH:mm:ssZ")
} else {
    $buildDate = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
}
# AV1 build hygiene: keep full symbols (no -s -w), no -trimpath, embed VCS & version metadata;
# use -H windowsgui so Windows does not spawn an empty console window behind the desktop GUI
$ldflags = "-H windowsgui -checklinkname=0 -X main.version=$appVersion -X main.commit=$gitCommit -X main.buildDate=$buildDate"

Write-Host "[1/5] Generating Wails v3 TypeScript bindings..." -ForegroundColor Cyan
if (Get-Command wails3 -ErrorAction SilentlyContinue) {
    wails3 generate bindings -ts -d frontend/wailsjs -clean=true -f "-tags=$testTags"
    if ($LASTEXITCODE -ne 0) { throw "wails3 generate bindings failed" }
} else {
    Write-Warning "wails3 CLI not in PATH; using existing frontend/wailsjs bindings."
}

Write-Host "[2/5] Building React + TypeScript frontend..." -ForegroundColor Cyan
Push-Location "$RepoRoot\frontend"
try {
    if (-not (Test-Path "node_modules")) {
        npm ci --no-audit --no-fund
        if ($LASTEXITCODE -ne 0) { throw "npm ci failed" }
    }
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "frontend build failed" }
} finally {
    Pop-Location
}

if (-not $SkipTests) {
    Write-Host "[3/5] Running go vet and backend tests with coverage..." -ForegroundColor Cyan
    go vet -tags $testTags ./backend/...
    if ($LASTEXITCODE -ne 0) { throw "go vet failed" }

    go test -p 1 -count=1 -cover -tags $testTags -ldflags "-checklinkname=0" ./backend/...
    if ($LASTEXITCODE -ne 0) { throw "backend tests failed" }

    Write-Host "[4/5] Running 7 test harnesses..." -ForegroundColor Cyan
    & "$RepoRoot\tests\run_all.ps1"
    if ($LASTEXITCODE -ne 0) { throw "test harnesses failed" }
} else {
    Write-Host "[3-4/5] Skipping tests (-SkipTests set; verified separately)." -ForegroundColor Yellow
}

Write-Host "[5/5] Compiling Windows binaries into $OutRoot..." -ForegroundColor Cyan
$archList = if ($Arch -eq "all") { @("amd64", "arm64", "386") } else { @($Arch) }
$folderMap = @{ amd64 = "windows-x64"; arm64 = "windows-arm64"; "386" = "windows-x86" }
$goWinres = Get-Command "go-winres" -ErrorAction SilentlyContinue | Select-Object -First 1
if (-not $goWinres) {
    throw "go-winres is required for AV1 PE metadata embedding. Install via: go install github.com/tc-hib/go-winres@latest"
}

New-Item -ItemType Directory -Force -Path $OutRoot | Out-Null

# Keep VALTIS_Builds clean: remove obsolete non-Windows folders, legacy Qt Valtis.exe, and stale test caches
foreach ($staleDir in @("android-apk", "linux-x64", "linux-arm64", "macos-x64", "macos-arm64", "providers")) {
    $p = Join-Path $OutRoot $staleDir
    if (Test-Path $p) { Remove-Item $p -Recurse -Force -ErrorAction SilentlyContinue }
}
if (Test-Path "$RepoRoot\bin") {
    Remove-Item "$RepoRoot\bin" -Recurse -Force -ErrorAction SilentlyContinue
}

foreach ($a in $archList) {
    $dir = Join-Path $OutRoot $folderMap[$a]
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    # Clean legacy binaries and stray data caches inside target architecture folder
    foreach ($legacy in @("Valtis.exe", "valtis_data", "valtis_next_data")) {
        $lp = Join-Path $dir $legacy
        if (Test-Path $lp) { Remove-Item $lp -Recurse -Force -ErrorAction SilentlyContinue }
    }
    $exe = Join-Path $dir "ValtisNext.exe"
    Remove-Item -Force -ErrorAction SilentlyContinue "$RepoRoot\rsrc_windows_*.syso"

    try {
        & $goWinres.Source make --in "$RepoRoot\winres\winres.json" --arch $a --file-version $peVersion --product-version $peVersion --out "$RepoRoot\rsrc"
        if ($LASTEXITCODE -ne 0) { throw "go-winres failed for $a" }

        $env:GOOS = "windows"
        $env:GOARCH = $a
        $env:CGO_ENABLED = "0"

        Write-Host "  -> Compiling $($folderMap[$a])\ValtisNext.exe (version=$appVersion commit=$gitCommit)..." -ForegroundColor Cyan
        go build -buildvcs=true -tags $tags -ldflags $ldflags -o $exe .
        if ($LASTEXITCODE -ne 0) { throw "go build failed for $a" }
    } finally {
        Remove-Item -Force -ErrorAction SilentlyContinue "$RepoRoot\rsrc_windows_*.syso"
    }

    # Bundle official signed WireGuard wintun.dll next to ValtisNext.exe for real Wintun TUN mode
    $wintunSrc = Join-Path $RepoRoot "build\windows\wintun\$a\wintun.dll"
    if (Test-Path $wintunSrc) {
        Copy-Item $wintunSrc (Join-Path $dir "wintun.dll") -Force
    }

    # Bundle official Xray-core sidecar in core\xray.exe for native XHTTP + ML-KEM-768 support
    $xraySrc = Join-Path $RepoRoot "build\windows\xray\$a\xray.exe"
    if (-not (Test-Path $xraySrc) -and (Test-Path "$RepoRoot\scripts\ensure_xray.ps1")) {
        & "$RepoRoot\scripts\ensure_xray.ps1" -Arch $a
    }
    if (Test-Path $xraySrc) {
        $coreDir = Join-Path $dir "core"
        New-Item -ItemType Directory -Force -Path $coreDir | Out-Null
        Copy-Item $xraySrc (Join-Path $coreDir "xray.exe") -Force
    }

    # Clean stray backup artifacts (e.g. *.exe~) before generating SHA256SUMS.txt
    Get-ChildItem $dir -Filter "*.exe~" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue

    # Write combined SHA256SUMS.txt covering ValtisNext.exe, wintun.dll, and core/xray.exe
    $tracked = @()
    foreach ($rel in @("ValtisNext.exe", "wintun.dll", "core\xray.exe")) {
        $full = Join-Path $dir $rel
        if (Test-Path $full) {
            $h = (Get-FileHash -Algorithm SHA256 $full).Hash.ToLowerInvariant()
            $normRel = $rel -replace '\\', '/'
            $tracked += "$h  $normRel"
        }
    }
    $sumFile = Join-Path $dir "SHA256SUMS.txt"
    [System.IO.File]::WriteAllText($sumFile, (($tracked -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding($false)))
    Write-Host "  [OK] Ready: $exe" -ForegroundColor Green
}

# Write concise clean README.txt inside VALTIS_Builds
$readmeContent = @"
VALTIS $appVersion (Windows Desktop Builds, commit $gitCommit)
=========================================================

Recommended native Windows Installer (.msi via Microsoft msiexec.exe, custom install path, TUN service, Xray-core):
  installer\VALTIS-$appVersion-x64.msi      (Windows 10/11 64-bit)
  installer\VALTIS-$appVersion-arm64.msi    (Windows ARM64)
  installer\VALTIS-$appVersion-x86.msi      (Windows 32-bit)

Portable folders (ValtisNext.exe + wintun.dll + core\xray.exe):
  windows-x64\ValtisNext.exe
  windows-arm64\ValtisNext.exe
  windows-x86\ValtisNext.exe

All checksums are verified in SHA256SUMS.txt inside each folder.
"@
[System.IO.File]::WriteAllText((Join-Path $OutRoot "README.txt"), $readmeContent, (New-Object System.Text.UTF8Encoding($false)))

$extraDirs = @()

# Build native Windows Installer (.msi via WiX v5 -> Microsoft msiexec.exe, zero %TEMP% self-extract issues)
$wixCheck = @(
    (Join-Path (Split-Path -Parent $RepoRoot) "_build_tools\wix\wix.exe"),
    (Get-Command wix -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source -First 1)
) | Where-Object { $_ -and (Test-Path $_) } | Select-Object -First 1

$installerDir = Join-Path $OutRoot "installer"
$instArch = switch ($Arch) {
    "amd64" { "x64" }
    "arm64" { "arm64" }
    "386"   { "x86" }
    default { "all" }
}
if ($wixCheck -and (Test-Path "$RepoRoot\scripts\build_msi.ps1")) {
    Write-Host "[6/7] Building native Windows Installer (.msi) packages (rev $buildRev)..." -ForegroundColor Cyan
    & "$RepoRoot\scripts\build_msi.ps1" -Arch $instArch -Version $appVersion -BuildRev $buildRev -BuildsRoot $OutRoot
    if ($LASTEXITCODE -ne 0) { throw "WiX MSI installer build failed" }
}
foreach ($instScript in @("install-valtis.ps1", "install-valtis.sh")) {
    $srcScript = Join-Path $RepoRoot "scripts\$instScript"
    if (Test-Path $srcScript) {
        New-Item -ItemType Directory -Force -Path $installerDir | Out-Null
        Copy-Item $srcScript (Join-Path $installerDir $instScript) -Force
    }
}

# Strict SHA-256 verification gate: fail build immediately on any checksum mismatch
Write-Host "[7/7] Verifying SHA256SUMS.txt across all output directories..." -ForegroundColor Cyan
$verifyDirs = ($archList | ForEach-Object { Join-Path $OutRoot $folderMap[$_] }) + $extraDirs + @($installerDir)
foreach ($vd in $verifyDirs) {
    $sf = Join-Path $vd "SHA256SUMS.txt"
    if (-not (Test-Path $sf)) { continue }
    foreach ($line in (Get-Content $sf | Where-Object { $_.Trim() -ne "" })) {
        $parts = $line -split '\s+', 2
        if ($parts.Count -ne 2) { throw "Malformed SHA256SUMS line in ${sf}: $line" }
        $expected = $parts[0].ToLowerInvariant()
        $target = Join-Path $vd $parts[1].Trim()
        if (-not (Test-Path $target)) { throw "SHA256SUMS references missing file: $target" }
        $actual = (Get-FileHash -Algorithm SHA256 $target).Hash.ToLowerInvariant()
        if ($actual -ne $expected) {
            throw "SHA256 MISMATCH for ${target}: expected=$expected actual=$actual"
        }
    }
    Write-Host "  [OK] SHA256 verified: $sf" -ForegroundColor Green
}

Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
