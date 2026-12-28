#!/usr/bin/env bash
set -euo pipefail

# Packages native Linux installers (.deb, .rpm, .AppImage, .tar.gz) for VALTIS.
# Usage: package_linux.sh <amd64|arm64> <version> <valtis_binary> <xray_binary> <out_dir>

ARCH="${1:?missing arch (amd64|arm64)}"
VERSION="${2:?missing version}"
BIN_PATH="${3:?missing valtis binary path}"
XRAY_PATH="${4:?missing xray binary path}"
OUT_DIR="${5:?missing output directory}"

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ICON_PNG="${REPO_ROOT}/build/appicon.png"
mkdir -p "$OUT_DIR"

TMP_WORK="$(mktemp -d)"
trap 'rm -rf "$TMP_WORK"' EXIT

# 1. Shared .desktop entry & post-install script (grants CAP_NET_ADMIN for rootless Linux TUN)
cat > "${TMP_WORK}/valtis.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Name=VALTIS
GenericName=VPN Client
Comment=Open-source adaptive multi-protocol VPN client (sing-box + Xray + VALTIS-Aegis)
Exec=/usr/bin/valtis %u
Icon=valtis
Terminal=false
Categories=Network;Security;
MimeType=x-scheme-handler/valtis;x-scheme-handler/valtis-aegis;
StartupWMClass=ValtisNext
EOF

cat > "${TMP_WORK}/postinstall.sh" <<'EOF'
#!/bin/sh
set -e
if command -v update-desktop-database >/dev/null 2>&1; then
  update-desktop-database -q /usr/share/applications || true
fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then
  gtk-update-icon-cache -q /usr/share/icons/hicolor || true
fi
echo "VALTIS installed. Mixed/System Proxy works unprivileged; for system-wide TUN run with pkexec/sudo."
EOF
chmod 755 "${TMP_WORK}/postinstall.sh"

# 2. Build native .deb and .rpm via nfpm
NFPM_BIN="$(command -v nfpm || echo "${HOME}/go/bin/nfpm")"
if [[ ! -x "$NFPM_BIN" ]]; then
  echo "Installing nfpm for .deb and .rpm packaging..."
  go install github.com/goreleaser/nfpm/v2/cmd/nfpm@v2.41.2
  NFPM_BIN="$(go env GOPATH)/bin/nfpm"
fi

cat > "${TMP_WORK}/nfpm.yaml" <<EOF
name: valtis
arch: ${ARCH}
platform: linux
version: ${VERSION}
section: net
priority: optional
maintainer: VALTIS Project <security@valtis.app>
description: |
  VALTIS VPN Client (sing-box 1.14 + Xray-core + VALTIS-Aegis).
  Desktop VPN client with smart routing, 8-mode honest ping, spike recheck, and anti-DPI protection.
homepage: https://github.com/bobikgogusg-dev/VALTIS
license: GPL-3.0-only
contents:
  - src: ${BIN_PATH}
    dst: /usr/bin/valtis
    file_info:
      mode: 0755
  - src: ${XRAY_PATH}
    dst: /usr/lib/valtis/core/xray
    file_info:
      mode: 0755
  - src: ${TMP_WORK}/valtis.desktop
    dst: /usr/share/applications/valtis.desktop
    file_info:
      mode: 0644
  - src: ${ICON_PNG}
    dst: /usr/share/icons/hicolor/256x256/apps/valtis.png
    file_info:
      mode: 0644
  - src: ${REPO_ROOT}/LICENSE
    dst: /usr/share/doc/valtis/LICENSE
    file_info:
      mode: 0644
overrides:
  deb:
    depends:
      - libgtk-4-1
      - libwebkitgtk-6.0-4 | libwebkit2gtk-4.1-0
    recommends:
      - libcap2-bin
      - libnotify-bin
  rpm:
    depends:
      - gtk4
      - webkitgtk6.0
scripts:
  postinstall: ${TMP_WORK}/postinstall.sh
EOF

DEB_OUT="${OUT_DIR}/VALTIS-${VERSION}-linux-${ARCH}.deb"
RPM_OUT="${OUT_DIR}/VALTIS-${VERSION}-linux-${ARCH}.rpm"
"$NFPM_BIN" pkg --config "${TMP_WORK}/nfpm.yaml" --packager deb --target "$DEB_OUT"
"$NFPM_BIN" pkg --config "${TMP_WORK}/nfpm.yaml" --packager rpm --target "$RPM_OUT"
echo "[OK] Built DEB: $DEB_OUT"
echo "[OK] Built RPM: $RPM_OUT"

# 3. Build portable .tar.gz with user install/uninstall helpers
TAR_STAGE="${TMP_WORK}/VALTIS-${VERSION}-linux-${ARCH}"
mkdir -p "${TAR_STAGE}/core"
cp -f "$BIN_PATH" "${TAR_STAGE}/valtis"
cp -f "$XRAY_PATH" "${TAR_STAGE}/core/xray"
cp -f "$ICON_PNG" "${TAR_STAGE}/valtis.png"
cp -f "${REPO_ROOT}/LICENSE" "${TAR_STAGE}/LICENSE"
chmod 755 "${TAR_STAGE}/valtis" "${TAR_STAGE}/core/xray"

cat > "${TAR_STAGE}/install.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
SRC_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
INSTALL_DIR="${HOME}/.local/share/valtis"
BIN_DIR="${HOME}/.local/bin"
mkdir -p "${INSTALL_DIR}/core" "${BIN_DIR}" "${HOME}/.local/share/applications" "${HOME}/.local/share/icons/hicolor/256x256/apps"
cp -f "${SRC_DIR}/valtis" "${INSTALL_DIR}/valtis"
cp -f "${SRC_DIR}/core/xray" "${INSTALL_DIR}/core/xray"
cp -f "${SRC_DIR}/valtis.png" "${HOME}/.local/share/icons/hicolor/256x256/apps/valtis.png"
chmod 755 "${INSTALL_DIR}/valtis" "${INSTALL_DIR}/core/xray"
ln -sf "${INSTALL_DIR}/valtis" "${BIN_DIR}/valtis"
cat > "${HOME}/.local/share/applications/valtis.desktop" <<DESK
[Desktop Entry]
Type=Application
Name=VALTIS
Comment=Open-source adaptive VPN client
Exec=${INSTALL_DIR}/valtis %u
Icon=valtis
Terminal=false
Categories=Network;Security;
MimeType=x-scheme-handler/valtis;x-scheme-handler/valtis-aegis;
DESK
echo "VALTIS installed to ${INSTALL_DIR}. Optional TUN without sudo:"
echo "  sudo setcap cap_net_admin,cap_net_bind_service=+ep ${INSTALL_DIR}/valtis"
EOF

cat > "${TAR_STAGE}/uninstall.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
rm -rf "${HOME}/.local/share/valtis" "${HOME}/.local/bin/valtis" "${HOME}/.local/share/applications/valtis.desktop" "${HOME}/.local/share/icons/hicolor/256x256/apps/valtis.png"
echo "VALTIS uninstalled."
EOF
chmod 755 "${TAR_STAGE}/install.sh" "${TAR_STAGE}/uninstall.sh"

TAR_OUT="${OUT_DIR}/VALTIS-${VERSION}-linux-${ARCH}.tar.gz"
tar -C "$TMP_WORK" -czf "$TAR_OUT" "VALTIS-${VERSION}-linux-${ARCH}"
echo "[OK] Built TAR.GZ: $TAR_OUT"

# 4. Build universal .AppImage (works on Arch, Manjaro, SteamOS, Fedora, Ubuntu, etc.)
APPDIR="${TMP_WORK}/VALTIS.AppDir"
mkdir -p "${APPDIR}/usr/bin/core" "${APPDIR}/usr/share/icons/hicolor/256x256/apps"
cp -f "$BIN_PATH" "${APPDIR}/usr/bin/valtis"
cp -f "$XRAY_PATH" "${APPDIR}/usr/bin/core/xray"
cp -f "$ICON_PNG" "${APPDIR}/valtis.png"
cp -f "$ICON_PNG" "${APPDIR}/.DirIcon"
cp -f "$ICON_PNG" "${APPDIR}/usr/share/icons/hicolor/256x256/apps/valtis.png"
chmod 755 "${APPDIR}/usr/bin/valtis" "${APPDIR}/usr/bin/core/xray"

cat > "${APPDIR}/valtis.desktop" <<'EOF'
[Desktop Entry]
Type=Application
Name=VALTIS
Exec=valtis %u
Icon=valtis
Terminal=false
Categories=Network;
EOF

cat > "${APPDIR}/AppRun" <<'EOF'
#!/bin/sh
HERE="$(dirname "$(readlink -f "${0}")")"
exec "${HERE}/usr/bin/valtis" "$@"
EOF
chmod 755 "${APPDIR}/AppRun"

APPIMAGE_ARCH="x86_64"
APPIMAGETOOL_TAG="${APPIMAGETOOL_TAG:-1.9.0}"
APPIMAGETOOL_SHA256_DEFAULT="46fdd785094c7f6e545b61afcfb0f3d98d8eab243f644b4b17698c01d06083d1"
if [[ "$ARCH" == "arm64" ]]; then
  APPIMAGE_ARCH="aarch64"
  APPIMAGETOOL_SHA256_DEFAULT="04f45ea45b5aa07bb2b071aed9dbf7a5185d3953b11b47358c1311f11ea94a96"
fi
EXPECTED_TOOL_SHA="${APPIMAGETOOL_SHA256:-$APPIMAGETOOL_SHA256_DEFAULT}"
TOOL_URL="https://github.com/AppImage/appimagetool/releases/download/${APPIMAGETOOL_TAG}/appimagetool-${APPIMAGE_ARCH}.AppImage"
TOOL_BIN="${TMP_WORK}/appimagetool"
if curl -fsSL --retry 3 --connect-timeout 15 --max-time 180 "$TOOL_URL" -o "$TOOL_BIN"; then
  ACTUAL_TOOL_SHA="$(sha256sum "$TOOL_BIN" | awk '{print tolower($1)}')"
  if [[ "$ACTUAL_TOOL_SHA" != "$EXPECTED_TOOL_SHA" ]]; then
    echo "[ERR] appimagetool ${APPIMAGETOOL_TAG} (${APPIMAGE_ARCH}) SHA-256 mismatch: expected=${EXPECTED_TOOL_SHA} actual=${ACTUAL_TOOL_SHA}" >&2
    rm -f "$TOOL_BIN"
    exit 1
  fi
  chmod +x "$TOOL_BIN"
  APPIMAGE_OUT="${OUT_DIR}/VALTIS-${VERSION}-linux-${ARCH}.AppImage"
  ARCH="${APPIMAGE_ARCH}" APPIMAGE_EXTRACT_AND_RUN=1 "$TOOL_BIN" --no-appstream "$APPDIR" "$APPIMAGE_OUT"
  chmod 755 "$APPIMAGE_OUT"
  echo "[OK] Built AppImage (verified appimagetool ${APPIMAGETOOL_TAG}): $APPIMAGE_OUT"
else
  echo "[WARN] Could not download appimagetool ${APPIMAGETOOL_TAG}; skipping AppImage for ${ARCH}" >&2
fi
