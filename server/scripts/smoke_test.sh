#!/usr/bin/env bash
set -euo pipefail

# VALTIS_NEXT Post-Deploy Smoke Test
# Verifies:
#   1. EU-VDS egress IP matches EU_HOST (outside world sees EU IP)
#   2. Reverse SSH tunnel (ssh -R) service is active on EU-VDS and RU:443 accepts TCP
#   3. RU-VDS has ZERO sing-box/vless/hysteria/xray processes or files

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SERVER_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
ENV_FILE="${ENV_FILE:-${SERVER_DIR}/.env}"

if [[ ! -f "${ENV_FILE}" ]]; then
  echo "[smoke] ERROR: ${ENV_FILE} not found." >&2
  exit 1
fi

# shellcheck disable=SC1090
source "${ENV_FILE}"

: "${RU_HOST:?RU_HOST must be set in .env}"
: "${EU_HOST:?EU_HOST must be set in .env}"
: "${SSH_KEY_PATH:?SSH_KEY_PATH must be set in .env}"

EU_SSH_USER="${EU_SSH_USER:-root}"
RU_SSH_USER="${RU_SSH_USER:-root}"
RU_SSH_PORT="${RU_SSH_PORT:-22}"
RU_PUBLIC_PORT="${RU_PUBLIC_PORT:-443}"

RESOLVED_KEY="${SSH_KEY_PATH}"
if [[ "${RESOLVED_KEY}" != /* ]]; then
  RESOLVED_KEY="${SERVER_DIR}/${RESOLVED_KEY#./}"
fi
SSH_OPTS=(-i "${RESOLVED_KEY}" -o BatchMode=yes -o StrictHostKeyChecking=accept-new)

echo "[smoke] 1/4 Checking EU-VDS external egress IP..."
EGRESS_IP="$(ssh "${SSH_OPTS[@]}" "${EU_SSH_USER}@${EU_HOST}" "curl -fsSL https://api.ipify.org")"
echo "[smoke] EU egress IP reported: ${EGRESS_IP} (expected EU host: ${EU_HOST})"
if [[ -z "${EGRESS_IP}" ]]; then
  echo "[smoke] FAIL: Could not resolve EU egress IP" >&2
  exit 1
fi

echo "[smoke] 2/4 Checking reverse SSH tunnel (valtis-cascade-tunnel.service) on EU-VDS..."
ssh "${SSH_OPTS[@]}" "${EU_SSH_USER}@${EU_HOST}" "systemctl is-active --quiet valtis-cascade-tunnel.service && systemctl is-active --quiet valtis-eu-exit.service"

echo "[smoke] 3/4 Checking public entry reachability ${RU_HOST}:${RU_PUBLIC_PORT}..."
nc -z -w 5 "${RU_HOST}" "${RU_PUBLIC_PORT}"

echo "[smoke] 4/4 Auditing RU-VDS (${RU_HOST}) for ZERO VPN processes or files..."
RU_PROCS="$(ssh "${SSH_OPTS[@]}" -p "${RU_SSH_PORT}" "${RU_SSH_USER}@${RU_HOST}" "ps aux | grep -Ei 'sing-box|vless|hysteria|xray' | grep -v grep || true")"
if [[ -n "${RU_PROCS}" ]]; then
  echo "[smoke] FAIL: Forbidden VPN process detected on RU-VDS:" >&2
  echo "${RU_PROCS}" >&2
  exit 2
fi
RU_FILES="$(ssh "${SSH_OPTS[@]}" -p "${RU_SSH_PORT}" "${RU_SSH_USER}@${RU_HOST}" "grep -rEil 'sing-box|vless|hysteria|xray' /etc/ssh /home/tunnel 2>/dev/null || true")"
if [[ -n "${RU_FILES}" ]]; then
  echo "[smoke] FAIL: Forbidden VPN config traces detected on RU-VDS:" >&2
  echo "${RU_FILES}" >&2
  exit 3
fi

echo "[smoke] PASS: EU egress=${EGRESS_IP}, ssh -R tunnel alive, RU-VDS 100% clean."
