#!/usr/bin/env bash
set -euo pipefail

# VALTIS_NEXT One-Command RU-EU Cascade Deployment Script
# Runs from operator workstation: uploads sing-box.json & systemd units to EU-VDS,
# restarts valtis-eu-exit, starts reverse SSH tunnel (ssh -R) to RU-VDS, and runs healthcheck.sh.

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SERVER_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
ENV_FILE="${ENV_FILE:-${SERVER_DIR}/.env}"

if [[ ! -f "${ENV_FILE}" ]]; then
  echo "[deploy] ERROR: ${ENV_FILE} not found. Copy server/.env.example to server/.env and fill in RU_HOST/EU_HOST." >&2
  exit 1
fi

# shellcheck disable=SC1090
source "${ENV_FILE}"

: "${RU_HOST:?RU_HOST must be set in .env}"
: "${EU_HOST:?EU_HOST must be set in .env}"
: "${SSH_KEY_PATH:?SSH_KEY_PATH must be set in .env (operator admin key for EU-VDS)}"
: "${TUNNEL_SSH_KEY_PATH:?TUNNEL_SSH_KEY_PATH must be set in .env (dedicated low-privilege key for EU->RU tunnel user only)}"
: "${SINGBOX_CONFIG_PATH:?SINGBOX_CONFIG_PATH must be set in .env}"

EU_SSH_USER="${EU_SSH_USER:-root}"
RU_SSH_PORT="${RU_SSH_PORT:-22}"
RU_PUBLIC_PORT="${RU_PUBLIC_PORT:-443}"
EU_LOCAL_PORT="${EU_LOCAL_PORT:-8443}"

RESOLVED_KEY="${SSH_KEY_PATH}"
if [[ "${RESOLVED_KEY}" != /* ]]; then
  RESOLVED_KEY="${SERVER_DIR}/${RESOLVED_KEY#./}"
fi
RESOLVED_TUNNEL_KEY="${TUNNEL_SSH_KEY_PATH}"
if [[ "${RESOLVED_TUNNEL_KEY}" != /* ]]; then
  RESOLVED_TUNNEL_KEY="${SERVER_DIR}/${RESOLVED_TUNNEL_KEY#./}"
fi
RESOLVED_CFG="${SINGBOX_CONFIG_PATH}"
if [[ "${RESOLVED_CFG}" != /* ]]; then
  RESOLVED_CFG="${SERVER_DIR}/${RESOLVED_CFG#./}"
fi

if [[ ! -f "${RESOLVED_KEY}" ]]; then
  echo "[deploy] ERROR: Operator SSH key not found at ${RESOLVED_KEY}" >&2
  exit 1
fi
if [[ ! -f "${RESOLVED_TUNNEL_KEY}" ]]; then
  echo "[deploy] ERROR: Dedicated tunnel SSH key not found at ${RESOLVED_TUNNEL_KEY}" >&2
  exit 1
fi
if [[ "$(realpath "${RESOLVED_KEY}")" == "$(realpath "${RESOLVED_TUNNEL_KEY}")" ]]; then
  echo "[deploy] ERROR: TUNNEL_SSH_KEY_PATH must be a separate low-privilege key, not the operator admin SSH_KEY_PATH." >&2
  exit 1
fi
if [[ ! -f "${RESOLVED_CFG}" ]]; then
  echo "[deploy] ERROR: sing-box config not found at ${RESOLVED_CFG}" >&2
  exit 1
fi

SSH_OPTS=(-i "${RESOLVED_KEY}" -o BatchMode=yes -o ConnectTimeout=15 -o ServerAliveInterval=10 -o StrictHostKeyChecking=accept-new)

echo "[deploy] 1/5 Preparing /etc/valtis on EU-VDS (${EU_SSH_USER}@${EU_HOST})..."
ssh "${SSH_OPTS[@]}" "${EU_SSH_USER}@${EU_HOST}" "mkdir -p /etc/valtis && chmod 700 /etc/valtis"

echo "[deploy] 2/5 Copying sing-box.json, dedicated tunnel key, systemd units, and healthcheck.sh to EU-VDS..."
scp "${SSH_OPTS[@]}" "${RESOLVED_CFG}" "${EU_SSH_USER}@${EU_HOST}:/etc/valtis/sing-box.json"
scp "${SSH_OPTS[@]}" "${RESOLVED_TUNNEL_KEY}" "${EU_SSH_USER}@${EU_HOST}:/etc/valtis/ru_entry_ed25519"
scp "${SSH_OPTS[@]}" "${SERVER_DIR}/eu-exit/valtis-eu-exit.service" "${EU_SSH_USER}@${EU_HOST}:/etc/systemd/system/valtis-eu-exit.service"
scp "${SSH_OPTS[@]}" "${SERVER_DIR}/eu-exit/valtis-cascade-tunnel.service" "${EU_SSH_USER}@${EU_HOST}:/etc/systemd/system/valtis-cascade-tunnel.service"
scp "${SSH_OPTS[@]}" "${SCRIPT_DIR}/healthcheck.sh" "${EU_SSH_USER}@${EU_HOST}:/usr/local/bin/valtis-healthcheck.sh"

echo "[deploy] 3/5 Writing /etc/valtis/cascade.env on EU-VDS..."
ssh "${SSH_OPTS[@]}" "${EU_SSH_USER}@${EU_HOST}" bash -s -- "${RU_HOST}" "${RU_SSH_PORT}" "${RU_PUBLIC_PORT}" "${EU_LOCAL_PORT}" <<'EOF'
set -euo pipefail
chmod 600 /etc/valtis/ru_entry_ed25519
chmod +x /usr/local/bin/valtis-healthcheck.sh
cat >/etc/valtis/cascade.env <<ENVEOF
RU_ENTRY_IP=$1
RU_ENTRY_SSH_PORT=$2
RU_PUBLIC_PORT=$3
EU_LOCAL_PORT=$4
ENVEOF
chmod 600 /etc/valtis/cascade.env
EOF

echo "[deploy] 4/5 Reloading systemd, restarting valtis-eu-exit and reverse SSH tunnel (ssh -R)..."
ssh "${SSH_OPTS[@]}" "${EU_SSH_USER}@${EU_HOST}" "systemctl daemon-reload && systemctl enable --now valtis-eu-exit.service && systemctl restart valtis-eu-exit.service && systemctl enable --now valtis-cascade-tunnel.service && systemctl restart valtis-cascade-tunnel.service"

echo "[deploy] 5/5 Running cascade healthcheck.sh on EU-VDS..."
ssh "${SSH_OPTS[@]}" "${EU_SSH_USER}@${EU_HOST}" bash -s -- "${RU_HOST}" "${RU_PUBLIC_PORT}" "${EU_LOCAL_PORT}" <<'EOF'
set -euo pipefail
RU_ENTRY_HOST="$1" RU_ENTRY_PORT="$2" EU_LOCAL_PORT="$3" /usr/local/bin/valtis-healthcheck.sh
EOF

echo "[deploy] PASS: RU-EU cascade deployed and verified."
