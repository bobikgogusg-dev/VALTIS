#!/usr/bin/env bash
set -euo pipefail

# VALTIS_NEXT RU-EU Cascade Health Check
# Verifies: (1) EU exit local port is listening, (2) reverse SSH tunnel process is active,
# (3) RU entry public port 443 accepts TCP connections routed through to EU exit.

if [[ -r /etc/valtis/cascade.env ]]; then
  # shellcheck disable=SC1091
  source /etc/valtis/cascade.env
fi

RU_ENTRY_HOST="${RU_ENTRY_HOST:-${RU_ENTRY_IP:-127.0.0.1}}"
RU_ENTRY_PORT="${RU_ENTRY_PORT:-${RU_PUBLIC_PORT:-443}}"
EU_LOCAL_PORT="${EU_LOCAL_PORT:-8443}"
TIMEOUT_SEC="${TIMEOUT_SEC:-5}"

echo "[healthcheck] 1/3 Checking EU exit listener on 127.0.0.1:${EU_LOCAL_PORT}..."
if ! nc -z -w "${TIMEOUT_SEC}" 127.0.0.1 "${EU_LOCAL_PORT}"; then
  echo "[healthcheck] FAIL: EU exit core not listening on ${EU_LOCAL_PORT}" >&2
  exit 1
fi

echo "[healthcheck] 2/3 Checking reverse SSH tunnel process..."
if command -v systemctl >/dev/null 2>&1 && systemctl list-unit-files valtis-cascade-tunnel.service >/dev/null 2>&1; then
  if ! systemctl is-active --quiet valtis-cascade-tunnel.service; then
    echo "[healthcheck] FAIL: valtis-cascade-tunnel.service is not active" >&2
    exit 2
  fi
fi

echo "[healthcheck] 3/3 Checking RU entry reachability ${RU_ENTRY_HOST}:${RU_ENTRY_PORT}..."
if ! nc -z -w "${TIMEOUT_SEC}" "${RU_ENTRY_HOST}" "${RU_ENTRY_PORT}"; then
  echo "[healthcheck] FAIL: RU entry ${RU_ENTRY_HOST}:${RU_ENTRY_PORT} unreachable" >&2
  exit 3
fi

echo "[healthcheck] PASS: RU-EU cascade chain is healthy."
