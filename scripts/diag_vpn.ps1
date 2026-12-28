<#
.SYNOPSIS
  9-step live VPN connection diagnostic for VALTIS_NEXT (unprivileged).
#>
param(
    [int]$SocksPort = 20808,
    [int]$HttpPort = 20809
)

$ErrorActionPreference = 'Continue'
Write-Host "=== VALTIS_NEXT 9-STEP VPN DIAGNOSTIC ===" -ForegroundColor Cyan

# Step 1: Happ / xray.exe active?
Write-Host "`n[1/9] Happ / xray.exe processes & ports 10808/10809:" -ForegroundColor Yellow
$happProcs = Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.ProcessName -match '^(happ|happd|xray)$' }
if ($happProcs) {
    $happProcs | Select-Object ProcessName, Id, Path | Format-Table -AutoSize
} else {
    Write-Host "  OK: No Happ/xray.exe processes running."
}
$happPorts = Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | Where-Object { $_.LocalPort -in @(10808, 10809) }
if ($happPorts) {
    $happPorts | Select-Object LocalAddress, LocalPort, OwningProcess | Format-Table -AutoSize
} else {
    Write-Host "  OK: Ports 10808/10809 free."
}

# Step 2: Conflicting TUN adapters?
Write-Host "`n[2/9] Active VPN/TUN adapters:" -ForegroundColor Yellow
$tuns = Get-NetAdapter -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq 'Up' -and ($_.Name -match 'happ|tun|wintun|xray|wireguard|valtis' -or $_.InterfaceDescription -match 'happ|tun|wintun|wireguard') }
if ($tuns) {
    $tuns | Select-Object Name, InterfaceDescription, Status | Format-Table -AutoSize
} else {
    Write-Host "  OK: No conflicting TUN adapters active."
}

# Step 3: VALTIS ports 20808 / 20809 status
Write-Host "`n[3/9] Local ports $SocksPort (SOCKS5) & $HttpPort (HTTP):" -ForegroundColor Yellow
$vPorts = Get-NetTCPConnection -State Listen -ErrorAction SilentlyContinue | Where-Object { $_.LocalPort -in @($SocksPort, $HttpPort) }
if ($vPorts) {
    $vPorts | ForEach-Object {
        $pn = (Get-Process -Id $_.OwningProcess -ErrorAction SilentlyContinue).ProcessName
        Write-Host ("  LISTEN {0}:{1} PID={2} ({3})" -f $_.LocalAddress, $_.LocalPort, $_.OwningProcess, $pn)
    }
} else {
    Write-Host "  FREE (not listening yet)."
}

# Step 4: ValtisNext / sing-box processes
Write-Host "`n[4/9] ValtisNext / sing-box processes:" -ForegroundColor Yellow
$vProcs = Get-Process -ErrorAction SilentlyContinue | Where-Object { $_.ProcessName -match 'valtis|sing-box' }
if ($vProcs) {
    $vProcs | Select-Object ProcessName, Id, Path | Format-Table -AutoSize
} else {
    Write-Host "  NOT RUNNING."
}

# Step 5: SOCKS5 probe
Write-Host "`n[5/9] Local SOCKS5 probe (127.0.0.1:$SocksPort -> https://ifconfig.me/ip):" -ForegroundColor Yellow
$curlExe = (Get-Command curl.exe -ErrorAction SilentlyContinue).Source
if ($curlExe) {
    $sOut = & $curlExe -sS --max-time 6 --socks5-hostname "127.0.0.1:$SocksPort" https://ifconfig.me/ip 2>&1
    Write-Host "  EXIT=$LASTEXITCODE OUT=$sOut"
} else {
    Write-Host "  curl.exe not found."
}

# Step 6: HTTP probe
Write-Host "`n[6/9] Local HTTP proxy probe (127.0.0.1:$HttpPort -> https://ifconfig.me/ip):" -ForegroundColor Yellow
if ($curlExe) {
    $hOut = & $curlExe -sS --max-time 6 -x "http://127.0.0.1:$HttpPort" https://ifconfig.me/ip 2>&1
    Write-Host "  EXIT=$LASTEXITCODE OUT=$hOut"
}

# Step 7: WinINET System Proxy settings
Write-Host "`n[7/9] Windows WinINET Internet Settings:" -ForegroundColor Yellow
Get-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Internet Settings' | Select-Object ProxyEnable, ProxyServer, ProxyOverride, AutoConfigURL | Format-List

# Step 8: Direct IP vs Proxy IP comparison
Write-Host "`n[8/9] Direct external IP (no proxy) vs Proxy IP:" -ForegroundColor Yellow
if ($curlExe) {
    $directIP = & $curlExe -sS --max-time 6 --noproxy "*" https://ifconfig.me/ip 2>&1
    Write-Host "  DIRECT_IP=$directIP"
}

# Step 9: VALTIS logs & persisted tunnel config (redacting secrets/passwords)
Write-Host "`n[9/9] Persisted tunnel_config.json & startup.log:" -ForegroundColor Yellow
foreach ($dir in @("$env:LOCALAPPDATA\VALTIS_NEXT")) {
    if (Test-Path $dir) {
        Write-Host "  DIR: $dir"
        $tc = Join-Path $dir "tunnel_config.json"
        if (Test-Path $tc) {
            $rawTc = Get-Content $tc -Raw -ErrorAction SilentlyContinue
            if ($rawTc -and $rawTc.TrimStart().StartsWith("VALTIS_DPAPI_V1:")) {
                Write-Host "  tunnel_config.json: [encrypted VALTIS_DPAPI_V1]"
            } elseif ($rawTc) {
                $safeTc = ($rawTc -replace '"(password|username)"\s*:\s*"[^"]*"', '"$1":"[REDACTED]"') -replace '\s+', ' '
                Write-Host ("  tunnel_config.json: " + $safeTc)
            }
        }
        $sl = Join-Path $dir "startup.log"
        if (Test-Path $sl) {
            $lines = Get-Content $sl -Tail 10 -ErrorAction SilentlyContinue
            if ($lines) { Write-Host ("  startup.log tail: " + ($lines -join " | ")) }
        }
    }
}
