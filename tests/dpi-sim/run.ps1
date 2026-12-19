$ErrorActionPreference = 'Stop'
$root = Resolve-Path "$PSScriptRoot\..\.."
Set-Location $root
$tags = 'with_quic,with_wireguard,with_utls,with_clash_api,badlinkname'
go test -count=1 -v -tags $tags -ldflags "-checklinkname=0" ./tests/dpi-sim/...
