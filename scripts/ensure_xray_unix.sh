#!/usr/bin/env bash
set -euo pipefail

# Downloads official Xray-core binary for Linux or macOS and verifies SHA-256 against upstream .dgst.
# Usage: ensure_xray_unix.sh <linux|darwin> <amd64|arm64> <dest_binary_path> [version]

OS_NAME="${1:?missing os (linux|darwin)}"
ARCH_NAME="${2:?missing arch (amd64|arm64)}"
DEST_PATH="${3:?missing destination path}"
VERSION="${4:-v26.11.9}"

if [[ -f "$DEST_PATH" ]] && [[ $(wc -c < "$DEST_PATH") -gt 1000000 ]]; then
  chmod +x "$DEST_PATH"
  echo "[OK] Existing Xray binary ready: $DEST_PATH"
  exit 0
fi

case "${OS_NAME}-${ARCH_NAME}" in
  linux-amd64)  ZIP_NAME="Xray-linux-64.zip" ;;
  linux-arm64)  ZIP_NAME="Xray-linux-arm64-v8a.zip" ;;
  darwin-amd64) ZIP_NAME="Xray-macos-64.zip" ;;
  darwin-arm64) ZIP_NAME="Xray-macos-arm64-v8a.zip" ;;
  *)
    echo "Unsupported Xray target: ${OS_NAME}-${ARCH_NAME}" >&2
    exit 1
    ;;
esac

BASE_URL="https://github.com/XTLS/Xray-core/releases/download/${VERSION}"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

echo "Downloading official Xray-core ${VERSION} (${OS_NAME}/${ARCH_NAME})..."
curl -fsSL --retry 3 "${BASE_URL}/${ZIP_NAME}" -o "${TMP_DIR}/${ZIP_NAME}"
curl -fsSL --retry 3 "${BASE_URL}/${ZIP_NAME}.dgst" -o "${TMP_DIR}/${ZIP_NAME}.dgst"

EXPECTED_SHA="$(awk -F'= ' '/^SHA2-256=/{print $2}' "${TMP_DIR}/${ZIP_NAME}.dgst" | tr -d '\r\n ')"
if [[ ! "$EXPECTED_SHA" =~ ^[0-9a-fA-F]{64}$ ]]; then
  echo "Failed to parse valid 64-hex SHA2-256 checksum from ${ZIP_NAME}.dgst (fail-closed)" >&2
  exit 1
fi
if command -v sha256sum >/dev/null 2>&1; then
  ACTUAL_SHA="$(sha256sum "${TMP_DIR}/${ZIP_NAME}" | awk '{print $1}')"
else
  ACTUAL_SHA="$(shasum -a 256 "${TMP_DIR}/${ZIP_NAME}" | awk '{print $1}')"
fi
ACTUAL_LOWER="$(printf '%s' "$ACTUAL_SHA" | tr '[:upper:]' '[:lower:]')"
EXPECTED_LOWER="$(printf '%s' "$EXPECTED_SHA" | tr '[:upper:]' '[:lower:]')"
if [[ "$ACTUAL_LOWER" != "$EXPECTED_LOWER" ]]; then
  echo "SHA-256 mismatch for ${ZIP_NAME}: got ${ACTUAL_SHA}, expected ${EXPECTED_SHA}" >&2
  exit 1
fi
echo "[OK] Verified upstream SHA-256 for ${ZIP_NAME}"

unzip -q -o "${TMP_DIR}/${ZIP_NAME}" xray -d "${TMP_DIR}/extract"
mkdir -p "$(dirname "$DEST_PATH")"
cp -f "${TMP_DIR}/extract/xray" "$DEST_PATH"
chmod 755 "$DEST_PATH"
echo "[OK] Installed Xray binary: $DEST_PATH"
