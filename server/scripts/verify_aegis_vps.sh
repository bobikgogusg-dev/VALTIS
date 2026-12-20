#!/usr/bin/env bash
# Live VPS Verification & Real-PCAP Capture Script for VALTIS-Aegis
# Run from your operator machine / RU-VDS to verify single-port 443 SNI mux,
# anti-16KB >64KB transfer stability, zero RU-VDS VPN traces, and capture real PCAP for ML-sim.
set -euo pipefail

EU_HOST="${1:-}"
SNI_XHTTP="${2:-www.microsoft.com}"
SNI_VISION="${3:-www.apple.com}"
PCAP_OUT="${4:-/tmp/valtis_aegis_live.pcap}"

if [[ -z "$EU_HOST" ]]; then
  echo "Usage: $0 <EU_OR_RU_HOST> [SNI_XHTTP=www.microsoft.com] [SNI_VISION=www.apple.com] [PCAP_OUT=/tmp/valtis_aegis_live.pcap]"
  exit 1
fi

echo "=== [1/4] Port 443 SNI Multiplexer Handshake Checks ==="
for sni in "$SNI_XHTTP" "$SNI_VISION"; do
  echo -n "Testing TLS 1.3 handshake to ${EU_HOST}:443 (SNI=${sni})... "
  if echo | openssl s_client -connect "${EU_HOST}:443" -servername "$sni" -tls1_3 2>/dev/null | grep -q "Verify return code"; then
    echo "OK"
  else
    echo "FAIL (check nginx-sni-443.conf / firewall / SNI map)"
  fi
done

echo "=== [2/4] Active Probing Camouflage Check ==="
echo -n "Testing unauthorized HTTP probe on ${EU_HOST}:443... "
HTTP_CODE="$(curl -k -s -o /dev/null -w '%{http_code}' --max-time 5 "https://${EU_HOST}/" || true)"
echo "HTTP ${HTTP_CODE} (expected donor web response, zero VPN error banner)"

echo "=== [3/4] Anti-16KB Stall Check (if local VALTIS SOCKS5 127.0.0.1:20808 is running) ==="
if nc -z 127.0.0.1 20808 2>/dev/null; then
  BYTES="$(curl -s --socks5-hostname 127.0.0.1:20808 --max-time 10 "https://speed.cloudflare.com/__down?bytes=65536" | wc -c)"
  echo "Downloaded ${BYTES}/65536 bytes through local tunnel (PASS if == 65536, anti-16KB confirmed)"
else
  echo "Skipped (no local SOCKS5 on 127.0.0.1:20808)"
fi

echo "=== [4/4] Real PCAP Capture Command for ML-sim Validation ==="
echo "To capture live 200+ packet traces on RU-VDS / client for tests/ml-sim/train.py:"
echo "  sudo tcpdump -i any -w ${PCAP_OUT} \"host ${EU_HOST} and tcp port 443\" -c 2000"
echo "Done."
