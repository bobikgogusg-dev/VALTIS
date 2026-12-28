<#
.SYNOPSIS
    Cross-compiles lightweight headless valtis-cli (CGO_ENABLED=0) for all desktop, server,
    32-bit Linux, ARMv7, and FreeBSD targets into VALTIS_Builds\cli-headless\.
#>
[CmdletBinding()]
param(
    [string]$Version = "1.5.0",
    [string]$OutDir = "..\VALTIS_Builds\cli-headless"
)

$ErrorActionPreference = "Stop"
$RepoRoot = (Resolve-Path "$PSScriptRoot\..").Path
Set-Location $RepoRoot

$fullOut = if ([System.IO.Path]::IsPathRooted($OutDir)) { $OutDir } else { [System.IO.Path]::GetFullPath((Join-Path $RepoRoot $OutDir)) }
New-Item -ItemType Directory -Force -Path $fullOut | Out-Null

$commit = (git rev-parse --short HEAD 2>$null)
if (-not $commit) { $commit = "dev" }
$bdate = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
$tags = "with_quic,with_wireguard,with_utls,with_clash_api,with_gvisor,with_external_windivert,with_external_usbip_drivers,badlinkname"
$ldflags = "-checklinkname=0 -X main.version=$Version -X main.commit=$commit -X main.buildDate=$bdate"

$targets = @(
    @{ os = "linux";   arch = "amd64"; label = "linux-x64";     ext = "" },
    @{ os = "linux";   arch = "arm64"; label = "linux-arm64";   ext = "" },
    @{ os = "linux";   arch = "386";   label = "linux-x86-32";  ext = "" },
    @{ os = "linux";   arch = "arm";     label = "linux-armv7";   ext = ""; goarm = "7" },
    @{ os = "linux";   arch = "riscv64"; label = "linux-riscv64"; ext = "" },
    @{ os = "freebsd"; arch = "amd64";   label = "freebsd-x64";   ext = "" },
    @{ os = "freebsd"; arch = "arm64";   label = "freebsd-arm64"; ext = "" },
    @{ os = "openbsd"; arch = "amd64";   label = "openbsd-x64";   ext = "" },
    @{ os = "darwin";  arch = "arm64"; label = "macos-arm64";   ext = "" },
    @{ os = "darwin";  arch = "amd64"; label = "macos-intel";   ext = "" },
    @{ os = "windows"; arch = "amd64"; label = "windows-x64";   ext = ".exe" },
    @{ os = "windows"; arch = "arm64"; label = "windows-arm64"; ext = ".exe" },
    @{ os = "windows"; arch = "386";   label = "windows-x86";   ext = ".exe" }
)

foreach ($t in $targets) {
    $env:CGO_ENABLED = "0"
    $env:GOOS = $t.os
    $env:GOARCH = $t.arch
    if ($t.goarm) { $env:GOARM = $t.goarm } else { Remove-Item Env:GOARM -ErrorAction SilentlyContinue }
    $file = "valtis-cli-$Version-$($t.label)$($t.ext)"
    $dst = Join-Path $fullOut $file
    Write-Host "  -> Building $file..." -ForegroundColor Cyan
    go build -buildvcs=true -tags $tags -ldflags $ldflags -o $dst ./cmd/valtis-cli
    if ($LASTEXITCODE -ne 0) { throw "valtis-cli build failed for $($t.label)" }
}
Remove-Item Env:GOARM -ErrorAction SilentlyContinue
$env:GOOS = "windows"; $env:GOARCH = "amd64"

$lines = Get-ChildItem $fullOut -File | Where-Object { $_.Name -ne "SHA256SUMS.txt" } | Sort-Object Name | ForEach-Object {
    $h = (Get-FileHash -Algorithm SHA256 $_.FullName).Hash.ToLowerInvariant()
    "$h  $($_.Name)"
}
[System.IO.File]::WriteAllText((Join-Path $fullOut "SHA256SUMS.txt"), (($lines -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding($false)))
Write-Host "[OK] Built $($targets.Count) valtis-cli binaries in $fullOut" -ForegroundColor Green
