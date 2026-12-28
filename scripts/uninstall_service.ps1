<#
.SYNOPSIS
Stops and removes the `ValtisNext` Windows Service (automatically removing any active WFP kill-switch filters).
#>
$ErrorActionPreference = "Stop"

$principal = New-Object Security.Principal.WindowsPrincipal([Security.Principal.WindowsIdentity]::GetCurrent())
if (-not $principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Write-Error "Run scripts\uninstall_service.ps1 from an Administrator PowerShell."
    exit 1
}

$serviceName = "ValtisNext"
$existing = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
if ($null -eq $existing) {
    Write-Host "Service '$serviceName' is not installed."
    exit 0
}

if ($existing.Status -ne "Stopped") {
    Write-Host "Stopping '$serviceName' (releasing WFP kill-switch filters)..."
    & sc.exe stop $serviceName
    $deadline = (Get-Date).AddSeconds(15)
    while ((Get-Date) -lt $deadline) {
        $cur = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
        if ($null -eq $cur -or $cur.Status -eq "Stopped") { break }
        Start-Sleep -Milliseconds 300
    }
    $cur = Get-Service -Name $serviceName -ErrorAction SilentlyContinue
    if ($null -ne $cur -and $cur.Status -ne "Stopped") {
        Write-Warning "Service '$serviceName' is still in state $($cur.Status) after 15s; proceeding with sc.exe delete."
    }
}

Write-Host "Deleting service '$serviceName'..."
& sc.exe delete $serviceName
if ($LASTEXITCODE -ne 0) {
    Write-Error "sc.exe delete failed with exit code $LASTEXITCODE"
    exit $LASTEXITCODE
}

Write-Host "Service '$serviceName' removed cleanly."
