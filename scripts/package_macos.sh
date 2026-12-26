#!/usr/bin/env bash
set -euo pipefail

# Packages native macOS .app bundle, .dmg (drag-to-Applications), and .pkg installer for VALTIS.
# Usage:
#   package_macos.sh <arm64|amd64|universal> <version> <valtis_binary> <xray_binary> <out_dir>

ARCH="${1:?missing arch (arm64|amd64|universal)}"
VERSION="${2:?missing version}"
BIN_PATH="${3:?missing valtis binary path}"
XRAY_PATH="${4:?missing xray binary path}"
OUT_DIR="${5:?missing output directory}"

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
ICON_PNG="${REPO_ROOT}/build/appicon.png"
mkdir -p "$OUT_DIR"

TMP_WORK="$(mktemp -d)"
trap 'rm -rf "$TMP_WORK"' EXIT

# 1. Generate multi-resolution macOS AppIcon.icns using native sips + iconutil (Apple iconset sizes: 16, 32, 128, 256, 512)
ICONSET="${TMP_WORK}/AppIcon.iconset"
mkdir -p "$ICONSET"
for sz in 16 32 128 256 512; do
  sips -z "$sz" "$sz" "$ICON_PNG" --out "${ICONSET}/icon_${sz}x${sz}.png" >/dev/null
  sz2=$((sz * 2))
  sips -z "$sz2" "$sz2" "$ICON_PNG" --out "${ICONSET}/icon_${sz}x${sz}@2x.png" >/dev/null
done
iconutil -c icns "$ICONSET" -o "${TMP_WORK}/AppIcon.icns"

# 2. Assemble VALTIS.app bundle
APP_BUNDLE="${TMP_WORK}/VALTIS.app"
mkdir -p "${APP_BUNDLE}/Contents/MacOS" "${APP_BUNDLE}/Contents/Resources/core"
cp -f "$BIN_PATH" "${APP_BUNDLE}/Contents/MacOS/ValtisNext"
cp -f "$XRAY_PATH" "${APP_BUNDLE}/Contents/Resources/core/xray"
cp -f "${TMP_WORK}/AppIcon.icns" "${APP_BUNDLE}/Contents/Resources/AppIcon.icns"
cp -f "${REPO_ROOT}/LICENSE" "${APP_BUNDLE}/Contents/Resources/LICENSE"
chmod 755 "${APP_BUNDLE}/Contents/MacOS/ValtisNext" "${APP_BUNDLE}/Contents/Resources/core/xray"

cat > "${APP_BUNDLE}/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>VALTIS</string>
  <key>CFBundleDisplayName</key>
  <string>VALTIS</string>
  <key>CFBundleIdentifier</key>
  <string>org.valtis.vpn</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleExecutable</key>
  <string>ValtisNext</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key>
  <true/>
  <key>CFBundleURLTypes</key>
  <array>
    <dict>
      <key>CFBundleURLName</key>
      <string>VALTIS Deep Link</string>
      <key>CFBundleURLSchemes</key>
      <array>
        <string>valtis</string>
        <string>valtis-aegis</string>
      </array>
    </dict>
  </array>
</dict>
</plist>
EOF

# Ad-hoc sign so Apple Silicon (arm64) executes cleanly without Mach-O signature kill
codesign --force --deep --sign - "${APP_BUNDLE}"

# 3. Create native .dmg installer (with Applications symlink)
DMG_STAGE="${TMP_WORK}/dmg-stage"
mkdir -p "$DMG_STAGE"
cp -R "$APP_BUNDLE" "${DMG_STAGE}/VALTIS.app"
ln -s /Applications "${DMG_STAGE}/Applications"

DMG_OUT="${OUT_DIR}/VALTIS-${VERSION}-macos-${ARCH}.dmg"
rm -f "$DMG_OUT"
# Explicitly size DMG with +128 MiB headroom so hdiutil never underestimates fat universal bundles
# (UDZO compresses unused image blocks to near-zero overhead).
STAGE_MB="$(du -sm "$DMG_STAGE" | awk '{print $1}')"
DMG_SIZE_MB="$((STAGE_MB + 128))"
# Retry up to 4 times because macOS Spotlight/mds occasionally holds the mounted DMG ("Resource busy") on CI runners.
DMG_OK=0
for attempt in 1 2 3 4; do
  rm -f "$DMG_OUT"
  if hdiutil create \
    -volname "VALTIS ${VERSION}" \
    -srcfolder "$DMG_STAGE" \
    -size "${DMG_SIZE_MB}m" \
    -fs HFS+ \
    -ov -format UDZO \
    "$DMG_OUT"; then
    DMG_OK=1
    break
  fi
  echo "[WARN] hdiutil attempt ${attempt} failed (likely macOS Spotlight Resource busy); retrying in 6s..."
  sleep 6
done
if [ "$DMG_OK" -ne 1 ]; then
  echo "[ERR] hdiutil create failed after 4 attempts" >&2
  exit 1
fi
echo "[OK] Built DMG: $DMG_OUT"

# 4. Create native .pkg installer (installs to /Applications/VALTIS.app)
PKG_OUT="${OUT_DIR}/VALTIS-${VERSION}-macos-${ARCH}.pkg"
rm -f "$PKG_OUT"
pkgbuild \
  --component "$APP_BUNDLE" \
  --install-location /Applications \
  --identifier "org.valtis.vpn.pkg" \
  --version "$VERSION" \
  "$PKG_OUT"
echo "[OK] Built PKG: $PKG_OUT"
