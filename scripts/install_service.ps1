<#
.SYNOPSIS
Registers and starts the LocalSystem Windows Service `ValtisNext` for elevation-free WFP Kill Switch.

.EXAMPLE
powershell -ExecutionPolicy Bypass -File scripts\install_service.ps1
#>
param(
    [string]$ExePath = ""
)

$ErrorActionPreference = "Stop"

# Verify Administrator elevation (only needed once during service installation)
$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Error "Run scripts\install_service.ps1 from an Administrator PowerShell (one-time setup)."
    exit 1
}

$repoRoot = Split-Path -Parent $PSScriptRoot
if ([string]::IsNullOrWhiteSpace($ExePath)) {
    $candidates = @(
        (Join-Path $env:ProgramFiles "VALTIS\ValtisNext.exe"),
        (Join-Path (Split-Path -Parent $repoRoot) "VALTIS_Builds\windows-x64\ValtisNext.exe"),
        (Join-Path $repoRoot "bin\valtis-next.exe")
    )
    foreach ($c in $candidates) {
        if (Test-Path $c) {
            $ExePath = (Resolve-Path $c).Path
            break
        }
    }
}

if ([string]::IsNullOrWhiteSpace($ExePath) -or -not (Test-Path $ExePath)) {
    Write-Error "ValtisNext.exe not found. Build first via scripts\build_all.ps1 or pass -ExePath <path>."
    exit 1
}

$serviceName = "ValtisNext"

# Clean up legacy service name or existing registration cleanly
foreach ($name in @($serviceName, "ValtisNextService")) {
    $existing = Get-Service -Name $name -ErrorAction SilentlyContinue
    if ($null -ne $existing) {
        if ($existing.Status -ne "Stopped") {
            Write-Host "Stopping existing service $name..."
            & sc.exe stop $name | Out-Null
            $deadline = (Get-Date).AddSeconds(15)
            while ((Get-Date) -lt $deadline) {
                $st = (Get-Service -Name $name -ErrorAction SilentlyContinue).Status
                if ($st -eq "Stopped") { break }
                Start-Sleep -Milliseconds 300
            }
        }
        Write-Host "Removing previous registration $name..."
        & sc.exe delete $name | Out-Null
        Start-Sleep -Seconds 1
    }
}

# Properly quote ExePath with spaces for native sc.exe argv parsing (PowerShell strips unescaped inner quotes)
$escapedBinPath = '\"' + $ExePath + '\" --service'
Write-Host "Creating LocalSystem Windows Service '$serviceName' -> `"$ExePath`" --service"
& sc.exe create $serviceName binPath= $escapedBinPath start= auto obj= LocalSystem DisplayName= "VALTIS TUN & WFP Service"
if ($LASTEXITCODE -ne 0) {
    Write-Error "sc.exe create failed with exit code $LASTEXITCODE"
    exit $LASTEXITCODE
}

& sc.exe description $serviceName "Manages Windows Filtering Platform (WFP) kill-switch filters under LocalSystem so ValtisNext GUI runs without Administrator privileges." | Out-Null
& sc.exe failure $serviceName reset= 60 actions= restart/3000/restart/5000/restart/10000 | Out-Null

Write-Host "Starting service '$serviceName'..."
& sc.exe start $serviceName
if ($LASTEXITCODE -ne 0) {
    Write-Error "sc.exe start failed with exit code $LASTEXITCODE"
    exit $LASTEXITCODE
}

Start-Sleep -Seconds 1
Write-Host ""
Write-Host "=== sc.exe query $serviceName ==="
& sc.exe query $serviceName
Write-Host ""
Write-Host "DONE. You can now launch ValtisNext.exe as a normal user (no Administrator required)."
