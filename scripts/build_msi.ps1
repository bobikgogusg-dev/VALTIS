<#
.SYNOPSIS
    Compiles native Windows Installer (.msi) packages for VALTIS (x64, arm64, x86) via WiX Toolset v5.
    Unlike self-extracting .exe wrappers (Inno Setup), .msi is executed directly by Microsoft's signed
    msiexec.exe service without extracting unsigned .tmp executables into %TEMP%.
#>
[CmdletBinding()]
param(
    [ValidateSet("x64", "arm64", "x86", "all")]
    [string]$Arch = "all",
    [string]$Version = "1.5.1",
    [int]$BuildRev = 0,
    [string]$BuildsRoot = "..\VALTIS_Builds"
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path "$PSScriptRoot\..").Path
if ($BuildRev -le 0) {
    try {
        $cnt = [int](git -C $RepoRoot rev-list --count HEAD 2>$null)
        if ($cnt -gt 0) { $BuildRev = [Math]::Min(65534, $cnt) }
    } catch {}
    if ($BuildRev -le 0) { $BuildRev = 2 }
}
if (-not [System.IO.Path]::IsPathRooted($BuildsRoot)) {
    $BuildsAbs = [System.IO.Path]::GetFullPath((Join-Path $RepoRoot $BuildsRoot))
} else {
    $BuildsAbs = $BuildsRoot
}
$OutDir = Join-Path $BuildsAbs "installer"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$toolsDir = Join-Path (Split-Path -Parent $RepoRoot) "_build_tools"
$wixCandidates = @(
    (Join-Path $toolsDir "wix\wix.exe"),
    (Get-Command wix -ErrorAction SilentlyContinue | Select-Object -ExpandProperty Source -First 1)
) | Where-Object { $_ -and (Test-Path $_) }

$wixExe = $wixCandidates | Select-Object -First 1
if (-not $wixExe) {
    throw "WiX Toolset v5 (wix.exe) not found. Install via: dotnet tool install --tool-path ..\_build_tools\wix wix --version 5.0.2"
}

$wixExtDir = Join-Path (Split-Path -Parent $wixExe) "ext_cache"
if (Test-Path $wixExtDir) {
    $env:WIX_EXTENSIONS = $wixExtDir
}

$wxsPath = Join-Path $RepoRoot "build\windows\msi\Product.wxs"
$iconPath = Join-Path $RepoRoot "build\windows\icon.ico"
$licRtf = Join-Path $RepoRoot "build\windows\msi\license.rtf"
$bannerBmp = Join-Path $RepoRoot "build\windows\msi\banner.bmp"
$dialogBmp = Join-Path $RepoRoot "build\windows\msi\dialog.bmp"
$licPath = Join-Path $RepoRoot "LICENSE"
$noticePath = Join-Path $RepoRoot "NOTICE"

$archList = if ($Arch -eq "all") { @("x64", "arm64", "x86") } else { @($Arch) }
$folderMap = @{ x64 = "windows-x64"; arm64 = "windows-arm64"; x86 = "windows-x86" }
$goArchMap = @{ x64 = "amd64"; arm64 = "arm64"; x86 = "386" }
$pfMap = @{ x64 = "ProgramFiles64Folder"; arm64 = "ProgramFiles64Folder"; x86 = "ProgramFilesFolder" }

# Remove legacy installers and older MSI versions ONLY for the requested architecture(s)
Get-ChildItem $OutDir -Filter "VALTIS-Setup-*.exe" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
if ($Arch -eq "all") {
    Get-ChildItem $OutDir -Filter "VALTIS-*.msi" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
} else {
    Get-ChildItem $OutDir -Filter "VALTIS-*-$Arch.msi" -ErrorAction SilentlyContinue | Remove-Item -Force -ErrorAction SilentlyContinue
}

foreach ($a in $archList) {
    $srcExe = Join-Path $BuildsAbs (Join-Path $folderMap[$a] "ValtisNext.exe")
    if (-not (Test-Path $srcExe)) {
        throw "Source binary missing for ${a}: $srcExe"
    }
    $ga = $goArchMap[$a]
    $srcWintun = Join-Path $RepoRoot "build\windows\wintun\$ga\wintun.dll"
    $srcXray = Join-Path $RepoRoot "build\windows\xray\$ga\xray.exe"
    if (-not (Test-Path $srcXray)) {
        & "$RepoRoot\scripts\ensure_xray.ps1" -Arch $ga
    }
    $outMsi = Join-Path $OutDir "VALTIS-$Version-$a.msi"
    $outPdb = Join-Path $OutDir "VALTIS-$Version-$a.wixpdb"

    Write-Host "Building native Windows MSI for windows-$a..." -ForegroundColor Cyan
    Push-Location (Split-Path -Parent $wixExe)
    try {
        & $wixExe build `
            -arch $a `
            -ext WixToolset.UI.wixext `
            -culture ru-RU `
            -d "AppVersion=$Version" `
            -d "BuildRev=$BuildRev" `
            -d "SourceExe=$srcExe" `
            -d "SourceWintun=$srcWintun" `
            -d "SourceXray=$srcXray" `
            -d "IconPath=$iconPath" `
            -d "LicenseRtfPath=$licRtf" `
            -d "BannerBmpPath=$bannerBmp" `
            -d "DialogBmpPath=$dialogBmp" `
            -d "LicensePath=$licPath" `
            -d "NoticePath=$noticePath" `
            -d "ProgramFilesFolderId=$($pfMap[$a])" `
            -o $outMsi `
            $wxsPath
        if ($LASTEXITCODE -ne 0) {
            throw "WiX MSI build failed for $a (exit code $LASTEXITCODE)"
        }
    } finally {
        Pop-Location
    }
    Remove-Item -Force -ErrorAction SilentlyContinue $outPdb
    $fi = Get-Item $outMsi
    $sha = (Get-FileHash -Algorithm SHA256 $outMsi).Hash.ToLowerInvariant()
    Write-Host ("  [OK] {0} ({1:N2} MB) SHA256={2}" -f $fi.Name, ($fi.Length / 1MB), $sha) -ForegroundColor Green
}

# Write SHA256SUMS.txt for all .msi installers
$lines = Get-ChildItem $OutDir -File | Where-Object { $_.Extension -eq ".msi" } | Sort-Object Name | ForEach-Object {
    $h = (Get-FileHash -Algorithm SHA256 $_.FullName).Hash.ToLowerInvariant()
    "$h  $($_.Name)"
}
$sumPath = Join-Path $OutDir "SHA256SUMS.txt"
[System.IO.File]::WriteAllText($sumPath, (($lines -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding($false)))
Write-Host "[OK] MSI SHA256SUMS.txt updated: $sumPath" -ForegroundColor Green
