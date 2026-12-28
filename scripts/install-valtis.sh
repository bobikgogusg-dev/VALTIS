#!/usr/bin/env bash
set -euo pipefail

# VALTIS Universal Smart Installer for Linux (Ubuntu, Debian, Mint, Astra Linux, ALT Linux,
# RED OS, Fedora, openSUSE, Arch, Manjaro, ChromeOS Crostini), macOS (Apple Silicon & Intel),
# FreeBSD (x64 & ARM64), and OpenBSD (x64).
# Automatically detects OS, distro, CPU architecture, GUI availability, verifies SHA-256,
# and upgrades in-place while preserving all user keys and settings.
#
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/bobikgogusg-dev/VALTIS/main/scripts/install-valtis.sh | bash

REPO="${VALTIS_REPO:-bobikgogusg-dev/VALTIS}"
API_URL="https://api.github.com/repos/${REPO}/releases/latest"

log()  { printf "\033[1;36m[VALTIS]\033[0m %s\n" "$*"; }
warn() { printf "\033[1;33m[WARN]\033[0m %s\n" "$*" >&2; }
err()  { printf "\033[1;31m[ERR]\033[0m %s\n" "$*" >&2; exit 1; }

need_cmd() { command -v "$1" >/dev/null 2>&1; }

sha256_file() {
  if need_cmd sha256sum; then
    sha256sum "$1" | awk '{print tolower($1)}'
  elif need_cmd shasum; then
    shasum -a 256 "$1" | awk '{print tolower($1)}'
  elif need_cmd sha256; then
    sha256 -q "$1" | tr '[:upper:]' '[:lower:]'
  else
    err "No sha256 tool found (sha256sum/shasum/sha256 required for integrity verification)."
  fi
}

download() {
  local url="$1" dst="$2"
  if need_cmd curl; then
    curl -fsSL --retry 3 --connect-timeout 15 --max-time 300 -o "$dst" "$url"
  elif need_cmd wget; then
    wget -q --tries=3 --timeout=30 -O "$dst" "$url"
  else
    err "Neither curl nor wget is installed."
  fi
}

OS_RAW="$(uname -s)"
ARCH_RAW="$(uname -m)"

case "$ARCH_RAW" in
  x86_64|amd64)   ARCH="amd64" ;;
  aarch64|arm64)  ARCH="arm64" ;;
  i386|i686)      ARCH="386" ;;
  armv7l|armv7*)  ARCH="armv7" ;;
  riscv64)        ARCH="riscv64" ;;
  *)              err "Unsupported CPU architecture: ${ARCH_RAW}" ;;
esac

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

log "Fetching latest VALTIS release metadata from GitHub (${REPO})..."
META_JSON="${TMP_DIR}/release.json"
download "$API_URL" "$META_JSON"

TAG="$(grep -m1 '"tag_name"' "$META_JSON" | sed -E 's/.*"tag_name"[[:space:]]*:[[:space:]]*"([^"]+)".*/\1/')"
[[ -n "$TAG" ]] || err "Could not determine latest release tag from GitHub."
VER="${TAG#v}"
BASE_URL="https://github.com/${REPO}/releases/download/${TAG}"

log "Detected release: ${TAG} | OS: ${OS_RAW} | Arch: ${ARCH_RAW} (${ARCH})"

# Download unified SHA256SUMS.txt (fail-closed verification!)
SHA_FILE="${TMP_DIR}/SHA256SUMS.txt"
download "${BASE_URL}/SHA256SUMS.txt" "$SHA_FILE"

verify_sha() {
  local filename="$1" filepath="$2"
  local entries count expected actual
  entries="$(awk -v target="$filename" '{
    h = tolower($1)
    f = $2
    sub(/\r$/, "", f)
    sub(/^\*/, "", f)
    sub(/^\.\//, "", f)
    if (f == target && length(h) == 64 && h ~ /^[0-9a-f]+$/) print h
  }' "$SHA_FILE")"
  count="$(printf '%s\n' "$entries" | sed '/^$/d' | wc -l | tr -d ' ')"
  [[ "$count" -eq 1 ]] || err "Expected exactly 1 valid SHA-256 entry for ${filename} in SHA256SUMS.txt (found ${count})."
  expected="$(printf '%s\n' "$entries" | head -n1)"
  actual="$(sha256_file "$filepath")"
  if [[ "$actual" != "$expected" ]]; then
    err "SHA-256 mismatch for ${filename}! expected=${expected} actual=${actual}"
  fi
  log "SHA-256 verified OK (${actual:0:16}...)"
}

install_cli_binary() {
  local cli_target="$1"
  local archive="VALTIS-${VER}-cli-headless-all.tar.gz"
  local dst="${TMP_DIR}/${archive}"
  log "Downloading Headless CLI bundle (${archive})..."
  download "${BASE_URL}/${archive}" "$dst"
  verify_sha "$archive" "$dst"
  mkdir -p "${TMP_DIR}/cli"
  tar -xzf "$dst" -C "${TMP_DIR}/cli"
  local bin_path
  bin_path="$(find "${TMP_DIR}/cli" -type f -name "valtis-cli-${VER}-${cli_target}" | head -n1 || true)"
  [[ -n "$bin_path" ]] || err "CLI binary for ${cli_target} not found inside archive."
  local install_dir="/usr/local/bin"
  if [[ ! -w "$install_dir" ]] && need_cmd sudo; then
    sudo install -m 0755 "$bin_path" "${install_dir}/valtis-cli"
  elif [[ ! -w "$install_dir" ]] && need_cmd doas; then
    doas install -m 0755 "$bin_path" "${install_dir}/valtis-cli"
  elif [[ -w "$install_dir" ]]; then
    install -m 0755 "$bin_path" "${install_dir}/valtis-cli"
  else
    install_dir="${HOME}/.local/bin"
    mkdir -p "$install_dir"
    install -m 0755 "$bin_path" "${install_dir}/valtis-cli"
  fi
  log "Installed valtis-cli to ${install_dir}/valtis-cli (all settings preserved)."
  "${install_dir}/valtis-cli" --version || true
}

# --- macOS ---
if [[ "$OS_RAW" == "Darwin" ]]; then
  PKG_NAME="VALTIS-${VER}-macos-universal.pkg"
  if [[ "$ARCH" == "arm64" ]]; then
    PKG_NAME="VALTIS-${VER}-macos-arm64.pkg"
  elif [[ "$ARCH" == "amd64" ]]; then
    PKG_NAME="VALTIS-${VER}-macos-amd64.pkg"
  fi
  PKG_PATH="${TMP_DIR}/${PKG_NAME}"
  log "Downloading native macOS installer (${PKG_NAME})..."
  download "${BASE_URL}/${PKG_NAME}" "$PKG_PATH"
  verify_sha "$PKG_NAME" "$PKG_PATH"
  log "Installing VALTIS into /Applications (user keys in ~/Library/Application Support/VALTIS_NEXT are preserved)..."
  sudo installer -pkg "$PKG_PATH" -target /
  log "VALTIS ${TAG} installed cleanly on macOS! Launch from Applications (if Gatekeeper prompts on an unsigned build, use Right-Click -> Open)."
  exit 0
fi

# --- FreeBSD (amd64 & arm64) ---
if [[ "$OS_RAW" == "FreeBSD" ]]; then
  if [[ "$ARCH" == "amd64" ]]; then
    install_cli_binary "freebsd-x64"
  elif [[ "$ARCH" == "arm64" ]]; then
    install_cli_binary "freebsd-arm64"
  else
    err "FreeBSD builds currently target amd64 and arm64 (detected: ${ARCH})."
  fi
  exit 0
fi

# --- OpenBSD (amd64) ---
if [[ "$OS_RAW" == "OpenBSD" ]]; then
  [[ "$ARCH" == "amd64" ]] || err "OpenBSD builds currently target amd64 (detected: ${ARCH})."
  install_cli_binary "openbsd-x64"
  exit 0
fi

# --- Linux (Ubuntu, Debian, Mint, Astra Linux, ALT Linux, RED OS, Fedora, openSUSE, Arch, ChromeOS Crostini, RISC-V, Servers) ---
if [[ "$OS_RAW" == "Linux" ]]; then
  if [[ "$ARCH" == "386" ]]; then
    install_cli_binary "linux-x86-32"
    exit 0
  fi
  if [[ "$ARCH" == "armv7" ]]; then
    install_cli_binary "linux-armv7"
    exit 0
  fi
  if [[ "$ARCH" == "riscv64" ]]; then
    install_cli_binary "linux-riscv64"
    exit 0
  fi

  IS_CHROMEOS=0
  if [[ -e /dev/.cros_milestone ]] || ([[ -r /proc/version ]] && grep -qi "chromeos\|crostini" /proc/version); then
    IS_CHROMEOS=1
    log "ChromeOS Linux container (Crostini) detected."
    warn "Note on ChromeOS: Linux apps inside Crostini work best in local proxy mode (SOCKS5/HTTP); container TUN does not automatically route host Chrome browser traffic."
  fi

  DISTRO_ID="linux"
  DISTRO_NAME="Linux"
  if [[ -r /etc/os-release ]]; then
    # shellcheck disable=SC1091
    . /etc/os-release
    DISTRO_ID="${ID:-linux}"
    DISTRO_NAME="${PRETTY_NAME:-Linux}"
  fi
  log "Linux distribution: ${DISTRO_NAME} (id=${DISTRO_ID})"

  HAS_GUI=0
  if [[ -n "${DISPLAY:-}" || -n "${WAYLAND_DISPLAY:-}" ]]; then
    HAS_GUI=1
  fi
  if [[ "$HAS_GUI" -eq 0 ]]; then
    log "Headless server environment detected (no DISPLAY/WAYLAND_DISPLAY). Installing valtis-cli..."
    if [[ "$ARCH" == "arm64" ]]; then
      install_cli_binary "linux-arm64"
    else
      install_cli_binary "linux-x64"
    fi
    exit 0
  fi

  # Check whether GTK4 + WebKitGTK 6.0 are available (capture ldconfig output once to avoid SIGPIPE under pipefail)
  HAS_GTK4=0
  if need_cmd ldconfig; then
    LD_CACHE="$(ldconfig -p 2>/dev/null || true)"
    if grep -Fq "libgtk-4" <<< "$LD_CACHE" && grep -Fq "libwebkitgtk-6.0" <<< "$LD_CACHE"; then
      HAS_GTK4=1
    fi
  fi

  # Resolve real non-root desktop user HOME when invoked via sudo (curl ... | sudo bash)
  TARGET_HOME="${HOME}"
  if [[ "$(id -u)" -eq 0 && -n "${SUDO_USER:-}" && "${SUDO_USER}" != "root" ]]; then
    REAL_HOME="$(getent passwd "${SUDO_USER}" 2>/dev/null | cut -d: -f6 || true)"
    if [[ -n "$REAL_HOME" && -d "$REAL_HOME" ]]; then
      TARGET_HOME="$REAL_HOME"
    fi
  fi

  SUDO=""
  if [[ "$(id -u)" -ne 0 ]]; then
    if need_cmd sudo; then
      SUDO="sudo"
    elif need_cmd doas; then
      SUDO="doas"
    fi
  fi

  # Make temp dir and .deb readable by _apt sandbox user on Debian/Ubuntu/Astra Linux
  chmod 755 "$TMP_DIR" 2>/dev/null || true

  # Debian / Ubuntu / Mint / Pop!_OS / Astra Linux (.deb)
  if need_cmd dpkg && need_cmd apt-get; then
    DEB_NAME="VALTIS-${VER}-linux-${ARCH}.deb"
    DEB_PATH="${TMP_DIR}/${DEB_NAME}"
    log "Downloading Debian/Ubuntu/Astra package (${DEB_NAME})..."
    download "${BASE_URL}/${DEB_NAME}" "$DEB_PATH"
    verify_sha "$DEB_NAME" "$DEB_PATH"
    chmod 644 "$DEB_PATH" 2>/dev/null || true
    if [[ "$(id -u)" -eq 0 || -n "$SUDO" ]]; then
      if $SUDO apt-get update -qq && $SUDO apt-get install -y "$DEB_PATH"; then
        log "VALTIS ${TAG} installed/upgraded via APT (.deb). All keys in ${TARGET_HOME}/.config/VALTIS_NEXT preserved!"
        exit 0
      fi
    else
      warn "Neither root nor sudo/doas available for APT; falling back to user-local AppImage / tar.gz..."
    fi
    warn "APT could not satisfy GTK4/WebKitGTK-6.0 on ${DISTRO_NAME} (common on Astra Linux 1.7 / Debian 11 / Ubuntu 22.04)."
    warn "Falling back to portable AppImage / tar.gz + valtis-cli..."
  # Fedora / RHEL / Rocky / Alma / openSUSE / RED OS / ALT Linux (.rpm)
  elif need_cmd rpm && ([[ "$(id -u)" -eq 0 || -n "$SUDO" ]]); then
    RPM_NAME="VALTIS-${VER}-linux-${ARCH}.rpm"
    RPM_PATH="${TMP_DIR}/${RPM_NAME}"
    log "Downloading RPM package (${RPM_NAME}) for ${DISTRO_NAME}..."
    download "${BASE_URL}/${RPM_NAME}" "$RPM_PATH"
    verify_sha "$RPM_NAME" "$RPM_PATH"
    chmod 644 "$RPM_PATH" 2>/dev/null || true
    if need_cmd dnf && $SUDO dnf install -y "$RPM_PATH"; then
      log "VALTIS ${TAG} installed/upgraded via DNF (.rpm). All keys preserved!"
      exit 0
    elif need_cmd zypper && $SUDO zypper --non-interactive install --allow-unsigned-rpm "$RPM_PATH"; then
      log "VALTIS ${TAG} installed/upgraded via Zypper (.rpm). All keys preserved!"
      exit 0
    elif need_cmd apt-get && $SUDO apt-get install -y "$RPM_PATH"; then
      log "VALTIS ${TAG} installed/upgraded via ALT apt-rpm. All keys preserved!"
      exit 0
    elif $SUDO rpm -Uvh --replacepkgs "$RPM_PATH"; then
      log "VALTIS ${TAG} installed/upgraded via RPM. All keys preserved!"
      exit 0
    fi
    warn "RPM dependency install did not succeed on ${DISTRO_NAME}; falling back to portable AppImage / tar.gz..."
  fi

  # Universal AppImage fallback (or portable .tar.gz if AppImage is unavailable in the release)
  APP_NAME="VALTIS-${VER}-linux-${ARCH}.AppImage"
  APP_PATH="${TMP_DIR}/${APP_NAME}"
  APP_DIR="${TARGET_HOME}/.local/bin"
  mkdir -p "$APP_DIR"
  if grep -Fq "$APP_NAME" "$SHA_FILE" && download "${BASE_URL}/${APP_NAME}" "$APP_PATH"; then
    verify_sha "$APP_NAME" "$APP_PATH"
    install -m 0755 "$APP_PATH" "${APP_DIR}/valtis.AppImage"
    if [[ "$(id -u)" -eq 0 && -n "${SUDO_USER:-}" && "${SUDO_USER}" != "root" ]]; then
      chown "${SUDO_USER}:${SUDO_USER}" "${APP_DIR}/valtis.AppImage" 2>/dev/null || true
    fi
    log "Installed universal AppImage to ${APP_DIR}/valtis.AppImage"
  else
    TAR_NAME="VALTIS-${VER}-linux-${ARCH}.tar.gz"
    TAR_PATH="${TMP_DIR}/${TAR_NAME}"
    log "AppImage not available; downloading portable Linux tarball (${TAR_NAME})..."
    download "${BASE_URL}/${TAR_NAME}" "$TAR_PATH"
    verify_sha "$TAR_NAME" "$TAR_PATH"
    mkdir -p "${TMP_DIR}/tar"
    tar -xzf "$TAR_PATH" -C "${TMP_DIR}/tar"
    HOME="${TARGET_HOME}" bash "${TMP_DIR}/tar/VALTIS-${VER}-linux-${ARCH}/install.sh"
  fi
  if [[ "$HAS_GTK4" -eq 0 ]]; then
    warn "Note: ${DISTRO_NAME} may lack libwebkitgtk-6.0. Also installing static valtis-cli as guaranteed fallback..."
    if [[ "$ARCH" == "arm64" ]]; then
      install_cli_binary "linux-arm64"
    else
      install_cli_binary "linux-x64"
    fi
  fi
  exit 0
fi

err "Unsupported OS: ${OS_RAW}"
