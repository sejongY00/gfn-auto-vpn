#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
mkdir -p dist

APP_VERSION="${APP_VERSION:-}"
if [[ -z "$APP_VERSION" ]]; then
  APP_VERSION="$(git describe --tags --abbrev=0 2>/dev/null | sed 's/^[vV]//' || true)"
fi
if [[ -z "$APP_VERSION" ]]; then
  APP_VERSION="1.0.0"
fi
APP_TAG="v${APP_VERSION}"
LDFLAGS_COMMON="-s -w -X main.AppVersion=${APP_VERSION}"
DMG_PATH="dist/GFN-Auto-VPN-${APP_TAG}-macos-universal.dmg"
WIN_EXE_PATH="dist/GFN-Auto-VPN-${APP_TAG}-windows-amd64.exe"
LINUX_BIN_PATH="dist/gfn-auto-vpn-${APP_TAG}-steamdeck-linux-amd64"

echo "=== 0. Building shadcn/ui + Hallmark Frontend (v${APP_VERSION}, Vite -> ./ui) ==="
(cd frontend && npm run build)

echo "=== 1. Building macOS Native App (Universal arm64 + amd64, Cocoa WKWebView) ==="
CGO_ENABLED=1 GOOS=darwin GOARCH=arm64 go build -ldflags="${LDFLAGS_COMMON}" -o dist/gfn-auto-vpn-macos-arm64 .
CGO_ENABLED=1 GOOS=darwin GOARCH=amd64 go build -ldflags="${LDFLAGS_COMMON}" -o dist/gfn-auto-vpn-macos-amd64 .

APP_DIR="dist/GFN Auto VPN.app"
rm -rf "$APP_DIR"
mkdir -p "$APP_DIR/Contents/MacOS" "$APP_DIR/Contents/Resources"

# Combine into a Universal macOS binary inside the .app bundle
lipo -create -output "$APP_DIR/Contents/MacOS/GFN Auto VPN" \
  dist/gfn-auto-vpn-macos-arm64 \
  dist/gfn-auto-vpn-macos-amd64

# Generate AppIcon.icns using native macOS tools (swift + sips + iconutil)
ICON_TMP="$(mktemp -d)"
trap 'rm -rf "$ICON_TMP"' EXIT
if swift scripts/make_icon.swift "$ICON_TMP/icon_1024.png" 2>/dev/null; then
  ICONSET="$ICON_TMP/AppIcon.iconset"
  mkdir -p "$ICONSET"
  for sz in 16 32 128 256 512; do
    sips -z "$sz" "$sz" "$ICON_TMP/icon_1024.png" --out "$ICONSET/icon_${sz}x${sz}.png" >/dev/null
    sz2=$((sz * 2))
    sips -z "$sz2" "$sz2" "$ICON_TMP/icon_1024.png" --out "$ICONSET/icon_${sz}x${sz}@2x.png" >/dev/null
  done
  iconutil -c icns "$ICONSET" -o "$APP_DIR/Contents/Resources/AppIcon.icns"
fi

cat > "$APP_DIR/Contents/Info.plist" << EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>ko</string>
  <key>CFBundleDisplayName</key>
  <string>GFN Auto VPN</string>
  <key>CFBundleExecutable</key>
  <string>GFN Auto VPN</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon</string>
  <key>CFBundleIdentifier</key>
  <string>com.local.gfn-auto-vpn</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>GFN Auto VPN</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${APP_VERSION}</string>
  <key>CFBundleVersion</key>
  <string>1</string>
  <key>LSMinimumSystemVersion</key>
  <string>12.0</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
EOF

# Ad-hoc sign the macOS .app bundle so it runs smoothly locally
codesign --force --deep --sign - "$APP_DIR" >/dev/null 2>&1 || true

echo "=== 1.5. Packaging macOS Universal DMG ==="
bash scripts/make_dmg.sh "$APP_DIR" "$DMG_PATH" "GFN Auto VPN"

if [[ "${1:-}" != "--macos-only" ]]; then
  echo "=== 2. Building Windows Native GUI Executable (WebView2, no console window) ==="
  go run scripts/gen_winres.go
  CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-H=windowsgui ${LDFLAGS_COMMON}" -o "$WIN_EXE_PATH" .

  echo "=== 3. Building Steam Deck / Linux Executable (App-window + -cli mode) ==="
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="${LDFLAGS_COMMON}" -o "$LINUX_BIN_PATH" .
fi

echo ""
echo "=== Build Complete ==="
ls -lh dist/
