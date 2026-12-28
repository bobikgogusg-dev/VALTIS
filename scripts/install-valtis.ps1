<#
.SYNOPSIS
    VALTIS Universal Smart Installer & In-Place Updater for Windows 10 / Windows 11 (x64, ARM64, x86 32-bit).
    Automatically detects CPU architecture, preserves all existing keys/subscriptions/settings in
    %LOCALAPPDATA%\VALTIS_NEXT, verifies SHA-256 checksums, and upgrades cleanly via Microsoft msiexec.exe.
.EXAMPLE
    irm https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.ps1 | iex
#>
[CmdletBinding()]
param(
    [string]$Repo = "bobikgogusg-dev/VALTIS",
    [string]$Version = "latest",
    [switch]$Silent,
    [switch]$Force
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.SecurityProtocolType]::Tls12

function Write-Info($msg) { Write-Host "[VALTIS] $msg" -ForegroundColor Cyan }
function Write-Ok($msg)   { Write-Host "[OK]     $msg" -ForegroundColor Green }
function Write-Warn($msg) { Write-Host "[WARN]   $msg" -ForegroundColor Yellow }

# 1. Detect Windows version & native architecture cleanly (works on PS 5.1 + PS 7, Win 10/11, x64 / ARM64 / x86)
$archTag = $null
try {
    $envArch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    switch ($envArch.ToUpperInvariant()) {
        "ARM64" { $archTag = "arm64" }
        "AMD64" { $archTag = "x64" }
        "X86"   { $archTag = "x86" }
    }
} catch {}
if (-not $archTag) {
    try {
        $cpuArch = (Get-CimInstance Win32_Processor -ErrorAction SilentlyContinue | Select-Object -First 1).Architecture
        switch ([int]$cpuArch) {
            12 { $archTag = "arm64" }
            9  { $archTag = "x64" }
            0  { $archTag = "x86" }
        }
    } catch {}
}
if (-not $archTag) {
    $osArch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString().ToLower()
    switch ($osArch) {
        "x64"   { $archTag = "x64" }
        "arm64" { $archTag = "arm64" }
        "x86"   { $archTag = "x86" }
        default { throw "Unsupported Windows architecture: $osArch" }
    }
}
$osCaption = (Get-CimInstance Win32_OperatingSystem -ErrorAction SilentlyContinue).Caption
if (-not $osCaption) { $osCaption = "Windows" }
Write-Info "Detected: $osCaption ($archTag)"

# 2. Check existing installation (both 64-bit and WOW6432Node hives) & remind user data is preserved
$existingPath = $null
$installedExeVer = $null
foreach ($regKey in @("HKLM:\Software\VALTIS", "HKLM:\Software\WOW6432Node\VALTIS")) {
    try {
        $p = (Get-ItemProperty $regKey -Name "InstalledPath" -ErrorAction SilentlyContinue).InstalledPath
        if ($p) { $existingPath = $p; break }
    } catch {}
}
if ($existingPath) {
    $exeFile = Join-Path $existingPath "ValtisNext.exe"
    if (Test-Path $exeFile) {
        try { $installedExeVer = (Get-Item $exeFile).VersionInfo.ProductVersion } catch {}
    }
}
$dataDir = Join-Path $env:LOCALAPPDATA "VALTIS_NEXT"
if ($existingPath) {
    Write-Info "Existing VALTIS installation found at: $existingPath (version=$installedExeVer, in-place upgrade mode)."
}
if (Test-Path (Join-Path $dataDir "valtis_next_data.json")) {
    Write-Ok "Existing keys, subscriptions & settings found in $dataDir and will be preserved 100%."
}

# 3. Query GitHub Releases for latest version
$apiUrl = if ($Version -eq "latest") {
    "https://api.github.com/repos/$Repo/releases/latest"
} else {
    $tagVal = if ($Version.StartsWith("v")) { $Version } else { "v$Version" }
    "https://api.github.com/repos/$Repo/releases/tags/$tagVal"
}
Write-Info "Checking GitHub Releases ($Repo)..."
$rel = Invoke-RestMethod -Uri $apiUrl -Headers @{ "User-Agent" = "VALTIS-Installer" } -TimeoutSec 25
$tag = $rel.tag_name
$ver = $tag.TrimStart("v")
$msiName = "VALTIS-$ver-$archTag.msi"
$msiAsset = $rel.assets | Where-Object { $_.name -eq $msiName } | Select-Object -First 1
$shaAsset = $rel.assets | Where-Object { $_.name -eq "SHA256SUMS.txt" } | Select-Object -First 1
if (-not $msiAsset) { throw "Installer asset '$msiName' not found in release $tag." }
if (-not $shaAsset) { throw "SHA256SUMS.txt not found in release $tag (aborting fail-closed)." }

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("valtis-setup-" + [Guid]::NewGuid().ToString("N").Substring(0, 8))
New-Item -ItemType Directory -Force -Path $tmpDir | Out-Null

try {
    $shaPath = Join-Path $tmpDir "SHA256SUMS.txt"
    $msiPath = Join-Path $tmpDir $msiName

    Write-Info "Downloading SHA256SUMS.txt..."
    Invoke-WebRequest -Uri $shaAsset.browser_download_url -OutFile $shaPath -TimeoutSec 30 -UseBasicParsing

    Write-Info "Downloading $msiName ($([math]::Round($msiAsset.size / 1MB, 2)) MB)..."
    Invoke-WebRequest -Uri $msiAsset.browser_download_url -OutFile $msiPath -TimeoutSec 300 -UseBasicParsing

    # 4. Strict fail-closed SHA-256 verification (exact literal filename + 64-hex digest)
    $checksumEntries = @()
    foreach ($line in (Get-Content $shaPath)) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(\./)?(.+?)\s*$') {
            if ($Matches[3] -eq $msiName) {
                $checksumEntries += $Matches[1].ToLower()
            }
        }
    }
    if ($checksumEntries.Count -ne 1) {
        throw "Expected exactly 1 SHA-256 checksum entry for $msiName in SHA256SUMS.txt (found $($checksumEntries.Count))."
    }
    $expectedSha = $checksumEntries[0]
    $actualSha = (Get-FileHash -Algorithm SHA256 -Path $msiPath).Hash.ToLower()
    if ($actualSha -ne $expectedSha) {
        throw "SHA-256 integrity check FAILED for $msiName! expected=$expectedSha actual=$actualSha"
    }
    Write-Ok "SHA-256 verified OK ($($actualSha.Substring(0, 16))...)"

    # 5. Gracefully close running desktop GUI ValtisNext.exe (ignore Session 0 Windows SCM service!)
    $expectedExe = if ($existingPath) { Join-Path $existingPath "ValtisNext.exe" } else { $null }
    $running = @(Get-Process -Name "ValtisNext" -ErrorAction SilentlyContinue | Where-Object {
        if ($_.SessionId -eq 0) { return $false }
        if (-not $expectedExe) { return $true }
        try { return ($_.Path -and ($_.Path.ToLower() -eq $expectedExe.ToLower())) } catch { return $false }
    })
    if ($running.Count -gt 0) {
        Write-Info "Requesting graceful quit of running VALTIS desktop GUI (works even when minimized to tray)..."
        $quitExe = $expectedExe
        if (-not $quitExe -or -not (Test-Path $quitExe)) {
            try { $quitExe = $running[0].Path } catch { $quitExe = $null }
        }
        if ($quitExe -and (Test-Path $quitExe)) {
            try { Start-Process -FilePath $quitExe -ArgumentList "--quit" -WindowStyle Hidden -ErrorAction SilentlyContinue | Out-Null } catch {}
        }
        foreach ($p in $running) { try { $p.CloseMainWindow() | Out-Null } catch {} }
        $deadline = (Get-Date).AddSeconds(8)
        while ((Get-Date) -lt $deadline) {
            $still = @($running | Where-Object { -not $_.HasExited })
            if ($still.Count -eq 0) { break }
            Start-Sleep -Milliseconds 300
        }
        $still = @($running | Where-Object { -not $_.HasExited })
        if ($still.Count -gt 0) {
            throw "VALTIS is still running (PID $($still[0].Id)). Please close VALTIS from the system tray (Right-Click -> Exit) and re-run the installer."
        }
    }

    # 6. Launch native Windows Installer from trusted System32 absolute path (prevents PATH hijacking)
    $msiexecPath = Join-Path $env:SystemRoot "System32\msiexec.exe"
    if (-not (Test-Path $msiexecPath)) { throw "Trusted Windows Installer not found at $msiexecPath" }
    $msiArgs = if ($Silent) {
        @("/i", "`"$msiPath`"", "/passive", "/norestart")
    } else {
        @("/i", "`"$msiPath`"")
    }
    Write-Info "Launching Windows Installer ($msiName)..."
    $proc = Start-Process -FilePath $msiexecPath -ArgumentList $msiArgs -Wait -PassThru
    if ($proc.ExitCode -eq 0) {
        Write-Ok "VALTIS $tag installed/upgraded cleanly! All keys and settings preserved."
    } elseif ($proc.ExitCode -eq 3010) {
        Write-Ok "VALTIS $tag installed/upgraded (reboot recommended to finish updating the Windows TUN service). All keys and settings preserved."
    } else {
        throw "Windows Installer exited with code $($proc.ExitCode)."
    }
} finally {
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
}
