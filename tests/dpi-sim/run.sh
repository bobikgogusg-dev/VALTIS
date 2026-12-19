#!/usr/bin/env bash
set -euo pipefail
ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT_DIR"
TAGS="with_quic,with_wireguard,with_utls,with_clash_api,with_external_windivert,with_external_usbip_drivers,badlinkname"
# Optional live zapret/nfqws hook when running on a Linux root testbed:
# if command -v nfqws >/dev/null 2>&1; then echo "[dpi-sim] nfqws available for live netfilter emulation"; fi
go test -count=1 -v -tags "$TAGS" -ldflags "-checklinkname=0" ./tests/dpi-sim/...
