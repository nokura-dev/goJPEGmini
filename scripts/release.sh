#!/usr/bin/env bash
set -euo pipefail

# Local macOS release packaging script for goJPEGmini (no GitHub Actions).
# Produces:
#   macos/goJPEGmini-<VERSION>-macos-arm64.zip
#   windows/goJPEGmini-<VERSION>-windows-x64.zip
#   SHA256SUMS.txt

ROOT_DIR="$(cd "$(dirname "$0")/.." && pwd)"
VERSION="${VERSION:-1.0-dev.4}"
MAC_DIST_DIR="$ROOT_DIR/macos"
WIN_DIST_DIR="$ROOT_DIR/windows"
MAC_ZIP_NAME="goJPEGmini-${VERSION}-macos-arm64.zip"
WIN_ZIP_NAME="goJPEGmini-${VERSION}-windows-x64.zip"
STAGE_DIR="$(mktemp -d "${TMPDIR:-/tmp}/gojpegmini-release-XXXXXX")"
trap 'rm -rf "$STAGE_DIR"' EXIT

echo "==> Building frontend..."
npm --prefix "$ROOT_DIR/frontend" run build

rm -rf "$ROOT_DIR/dist" "$MAC_DIST_DIR" "$WIN_DIST_DIR"
mkdir -p "$MAC_DIST_DIR" "$WIN_DIST_DIR"

# ------------------------------------------------------------------
# 1. macOS Apple Silicon (macos-arm64) .app bundle -> ZIP
# ------------------------------------------------------------------
echo "==> Building goJPEGmini (macos-arm64)..."
MAC_STAGE="$STAGE_DIR/goJPEGmini-${VERSION}-macos-arm64"
APP_DIR="$MAC_STAGE/goJPEGmini.app"
mkdir -p "$APP_DIR/Contents/MacOS/bin/darwin-arm64" "$APP_DIR/Contents/Resources"

(
  cd "$ROOT_DIR"
  GOOS=darwin GOARCH=arm64 go build \
    -ldflags="-s -w" \
    -o "$APP_DIR/Contents/MacOS/goJPEGmini" .
)

if [[ -f "$ROOT_DIR/assets/icon.icns" ]]; then
  cp "$ROOT_DIR/assets/icon.icns" "$APP_DIR/Contents/Resources/icon.icns"
fi

cat > "$APP_DIR/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleName</key>
  <string>goJPEGmini</string>
  <key>CFBundleDisplayName</key>
  <string>goJPEGmini</string>
  <key>CFBundleIdentifier</key>
  <string>jp.nokura.gojpegmini</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleExecutable</key>
  <string>goJPEGmini</string>
  <key>CFBundleIconFile</key>
  <string>icon.icns</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

if [[ -d "$ROOT_DIR/bin/darwin-arm64" ]]; then
  cp -a "$ROOT_DIR/bin/darwin-arm64/." "$APP_DIR/Contents/MacOS/bin/darwin-arm64/"
else
  echo "WARNING: bin/darwin-arm64 not found; macOS package will miss native binaries."
fi

cp "$ROOT_DIR/LICENSE" "$ROOT_DIR/THIRD_PARTY_NOTICES" "$ROOT_DIR/README.md" "$MAC_STAGE/"

echo "==> Ad-hoc signing goJPEGmini.app..."
codesign --force --deep --sign - "$APP_DIR" 2>/dev/null || echo "WARNING: codesign skipped or failed."

(cd "$STAGE_DIR" && zip -r -y -q "$MAC_DIST_DIR/$MAC_ZIP_NAME" "goJPEGmini-${VERSION}-macos-arm64")
echo "    Created macos/$MAC_ZIP_NAME"

# ------------------------------------------------------------------
# 2. Windows x64 (windows-x64) portable + install.ps1 -> ZIP
# ------------------------------------------------------------------
echo "==> Cross-building goJPEGmini.exe (windows-x64)..."
WIN_STAGE="$STAGE_DIR/goJPEGmini-${VERSION}-windows-x64"
mkdir -p "$WIN_STAGE"

(
  cd "$ROOT_DIR"
  GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build \
    -ldflags="-s -w -H windowsgui" \
    -o "$WIN_STAGE/goJPEGmini.exe" .
)

cp "$ROOT_DIR/scripts/install.ps1" "$WIN_STAGE/install.ps1"
cp "$ROOT_DIR/LICENSE" "$ROOT_DIR/THIRD_PARTY_NOTICES" "$ROOT_DIR/README.md" "$WIN_STAGE/"
if [[ -f "$ROOT_DIR/assets/icon.ico" ]]; then
  cp "$ROOT_DIR/assets/icon.ico" "$WIN_STAGE/icon.ico"
fi

if [[ -d "$ROOT_DIR/bin/windows-amd64" ]]; then
  mkdir -p "$WIN_STAGE/bin/windows-amd64"
  cp -a "$ROOT_DIR/bin/windows-amd64/." "$WIN_STAGE/bin/windows-amd64/"
else
  echo "WARNING: bin/windows-amd64 not found; run mingw-w64 cross-build to bundle Windows native binaries."
fi

(cd "$STAGE_DIR" && zip -r -q "$WIN_DIST_DIR/$WIN_ZIP_NAME" "goJPEGmini-${VERSION}-windows-x64")
echo "    Created windows/$WIN_ZIP_NAME"

# ------------------------------------------------------------------
# 3. Checksums
# ------------------------------------------------------------------
echo "==> Generating SHA256SUMS.txt..."
(cd "$ROOT_DIR" && shasum -a 256 "macos/$MAC_ZIP_NAME" "windows/$WIN_ZIP_NAME" > SHA256SUMS.txt)
cat "$ROOT_DIR/SHA256SUMS.txt"
ls -lh "$MAC_DIST_DIR" "$WIN_DIST_DIR" "$ROOT_DIR/SHA256SUMS.txt"
