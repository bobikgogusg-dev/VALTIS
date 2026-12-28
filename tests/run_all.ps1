$ErrorActionPreference = 'Stop'
$root = Resolve-Path "$PSScriptRoot\.."
Set-Location $root

$tags = 'with_quic,with_wireguard,with_utls,with_clash_api,with_gvisor,with_external_windivert,with_external_usbip_drivers,badlinkname'
$suites = @(
    @{ Name = '1. DPI-sim'; Path = './tests/dpi-sim/...' },
    @{ Name = '2. ML-sim (1D-CNN <= 55%)'; Path = './tests/ml-sim/...' },
    @{ Name = '3. Active Probing'; Path = './tests/active-probing/...' },
    @{ Name = '4. Determinism (seed=42 x2)'; Path = './tests/determinism/...' },
    @{ Name = '5. Cascade (RU clean + EU exit)'; Path = './tests/cascade/...' },
    @{ Name = '6. Leak Protection (DNS fail-closed)'; Path = './tests/leaks/...' },
    @{ Name = '7. Signed Auto-Update (Ed25519 + Rollback)'; Path = './tests/update/...' },
    @{ Name = '8. Tunnel Modes (SOCKS5/HTTP/Mixed + Provider)'; Path = './tests/tunnel/...' }
)

foreach ($s in $suites) {
    Write-Host "=== Running $($s.Name) ===" -ForegroundColor Cyan
    go test -count=1 -v -tags $tags -ldflags "-checklinkname=0" $s.Path
    if ($LASTEXITCODE -ne 0) {
        throw "Test suite failed: $($s.Name)"
    }
}
Write-Host "ALL 8 TEST HARNESSES PASSED." -ForegroundColor Green
