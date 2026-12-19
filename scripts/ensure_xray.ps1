<#
.SYNOPSIS
    Ensures official Xray-core binaries (xray.exe) exist in build\windows\xray\{amd64,arm64,386}\
    for VALTIS dual-core XHTTP + ML-KEM-768 support.
#>
[CmdletBinding()]
param(
    [ValidateSet("amd64", "arm64", "386", "all")]
    [string]$Arch = "all",
    [string]$Version = "v26.11.9"
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path "$PSScriptRoot\..").Path
$archList = if ($Arch -eq "all") { @("amd64", "arm64", "386") } else { @($Arch) }
$zipMap = @{
    amd64 = "Xray-windows-64.zip"
    arm64 = "Xray-windows-arm64-v8a.zip"
    "386" = "Xray-windows-32.zip"
}

foreach ($a in $archList) {
    $destDir = Join-Path $RepoRoot "build\windows\xray\$a"
    $destExe = Join-Path $destDir "xray.exe"
    if ((Test-Path $destExe) -and ((Get-Item $destExe).Length -gt 1MB)) {
        continue
    }
    New-Item -ItemType Directory -Force -Path $destDir | Out-Null
    $zipName = $zipMap[$a]
    $url = "https://github.com/XTLS/Xray-core/releases/download/$Version/$zipName"
    $tmpZip = Join-Path ([System.IO.Path]::GetTempPath()) "valtis-$zipName"
    $tmpExt = Join-Path ([System.IO.Path]::GetTempPath()) "valtis-xray-$a"
    Write-Host "Downloading official Xray-core $Version ($a)..." -ForegroundColor Cyan
    Invoke-WebRequest -Uri $url -OutFile $tmpZip -UseBasicParsing
    if (Test-Path $tmpExt) { Remove-Item $tmpExt -Recurse -Force }
    Expand-Archive -Path $tmpZip -DestinationPath $tmpExt -Force
    Copy-Item (Join-Path $tmpExt "xray.exe") $destExe -Force
    Remove-Item $tmpZip -Force -ErrorAction SilentlyContinue
    Remove-Item $tmpExt -Recurse -Force -ErrorAction SilentlyContinue
    Write-Host "  [OK] Ready: $destExe" -ForegroundColor Green
}
