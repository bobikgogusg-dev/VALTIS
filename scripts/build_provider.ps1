<#
.SYNOPSIS
Builds a whitelabel branded Windows binary with an embedded Ed25519-signed Provider Mode config.

.EXAMPLE
powershell -ExecutionPolicy Bypass -File scripts\build_provider.ps1 -ProviderConfig scripts\examples\acme-provider.json
#>
param(
    [Parameter(Mandatory = $true)]
    [string]$ProviderConfig,
    [string]$OutputName = "",
    [string]$OutDir = ""
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
$resolvedCfg = Resolve-Path $ProviderConfig
$jsonText = Get-Content -Path $resolvedCfg.Path -Raw -Encoding UTF8
$parsed = $jsonText | ConvertFrom-Json

if ([string]::IsNullOrWhiteSpace($OutputName)) {
    $brandName = $parsed.brand.name
    if ([string]::IsNullOrWhiteSpace($brandName)) { $brandName = "ValtisProvider" }
    $safeName = ($brandName -replace '[^A-Za-z0-9_-]', '')
    if ([string]::IsNullOrWhiteSpace($safeName)) { $safeName = "ValtisProvider" }
    $OutputName = "$safeName.exe"
}

if ([string]::IsNullOrWhiteSpace($OutDir)) {
    $OutDir = Join-Path (Split-Path -Parent $repoRoot) "VALTIS_Builds\providers"
}
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$embedPath = Join-Path $repoRoot "backend\provider\embedded_config.json"
$origEmbed = Get-Content -Path $embedPath -Raw -Encoding UTF8

$utf8NoBom = New-Object System.Text.UTF8Encoding($false)

try {
    Write-Host "[1/4] Embedding signed provider config from $($resolvedCfg.Path)..."
    [System.IO.File]::WriteAllText($embedPath, $jsonText, $utf8NoBom)

    Push-Location $repoRoot
    Write-Host "[2/4] Verifying embedded Ed25519 signature and provider tests..."
    go test ./backend/provider/...
    if ($LASTEXITCODE -ne 0) {
        throw "Provider config validation/tests failed!"
    }

    Write-Host "[3/4] Building production frontend..."
    Push-Location (Join-Path $repoRoot "frontend")
    npm run build
    if ($LASTEXITCODE -ne 0) { throw "Frontend build failed!" }
    Pop-Location

    $goWinres = Get-Command "go-winres" -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $goWinres) {
        throw "go-winres is required for AV1 PE metadata embedding. Install via: go install github.com/tc-hib/go-winres@latest"
    }
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $repoRoot "rsrc_windows_*.syso")
    & $goWinres.Source make --in (Join-Path $repoRoot "winres\winres.json") --arch amd64 --out (Join-Path $repoRoot "rsrc")
    if ($LASTEXITCODE -ne 0) { throw "go-winres failed!" }

    $gitCommit = (git rev-parse --short HEAD 2>$null)
    if ([string]::IsNullOrWhiteSpace($gitCommit)) { $gitCommit = "dev" }
    $gitCommitUnix = (git show -s --format=%ct HEAD 2>$null)
    if ($gitCommitUnix -match '^\d+$') {
        $buildDate = [DateTimeOffset]::FromUnixTimeSeconds([long]$gitCommitUnix).UtcDateTime.ToString("yyyy-MM-ddTHH:mm:ssZ")
    } else {
        $buildDate = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
    }
    $ldflags = "-H windowsgui -checklinkname=0 -X main.version=1.1.0 -X main.commit=$gitCommit -X main.buildDate=$buildDate"

    $outExe = Join-Path $OutDir $OutputName
    Write-Host "[4/4] Compiling whitelabel binary -> $outExe..."
    $env:CGO_ENABLED = "0"
    $env:GOOS = "windows"
    $env:GOARCH = "amd64"
    go build -buildvcs=true -tags "production,with_quic,with_wireguard,with_utls,with_clash_api,with_gvisor,with_external_windivert,with_external_usbip_drivers,wv2runtime.browser,badlinkname" -ldflags $ldflags -o $outExe .
    Remove-Item -Force -ErrorAction SilentlyContinue (Join-Path $repoRoot "rsrc_windows_*.syso")
    if ($LASTEXITCODE -ne 0) {
        throw "go build failed!"
    }

    $hash = (Get-FileHash $outExe -Algorithm SHA256).Hash.ToLower()
    $size = (Get-Item $outExe).Length
    Write-Host "[OK] Built $outExe ($size bytes) SHA256=$hash"
}
finally {
    Write-Host "Restoring vanilla backend/provider/embedded_config.json..."
    [System.IO.File]::WriteAllText($embedPath, $origEmbed, $utf8NoBom)
    if ((Get-Location).Path -eq $repoRoot) { Pop-Location }
}
