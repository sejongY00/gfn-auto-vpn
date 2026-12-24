#!/usr/bin/env bash
set -euo pipefail

APP_PATH="${1:-dist/GFN Auto VPN.app}"
OUT_DMG="${2:-dist/GFN-Auto-VPN-macos-universal.dmg}"
VOL_NAME="${3:-GFN Auto VPN}"

if [[ ! -d "$APP_PATH" ]]; then
  echo "Error: macOS app bundle not found: $APP_PATH" >&2
  exit 1
fi

APP_NAME="$(basename "$APP_PATH")"
STAGING_DIR="$(mktemp -d)"
trap 'rm -rf "$STAGING_DIR"' EXIT

# Preserve permissions, symlinks, and code signature when copying the .app bundle.
ditto "$APP_PATH" "$STAGING_DIR/$APP_NAME"
ln -s /Applications "$STAGING_DIR/Applications"

# Apply the app icon as the mounted DMG volume icon when available.
ICON_SRC="$APP_PATH/Contents/Resources/AppIcon.icns"
if [[ -f "$ICON_SRC" ]]; then
  cp "$ICON_SRC" "$STAGING_DIR/.VolumeIcon.icns"
  if command -v SetFile >/dev/null 2>&1; then
    SetFile -a C "$STAGING_DIR" >/dev/null 2>&1 || true
  fi
fi

mkdir -p "$(dirname "$OUT_DMG")"
rm -f "$OUT_DMG"

hdiutil create \
  -volname "$VOL_NAME" \
  -srcfolder "$STAGING_DIR" \
  -fs HFS+ \
  -ov \
  -format UDZO \
  -imagekey zlib-level=9 \
  "$OUT_DMG"

# Do NOT ad-hoc codesign the .dmg container: macOS Gatekeeper rejects
# ad-hoc-signed downloaded DMGs before mounting, whereas unsigned DMGs mount normally.
ls -lh "$OUT_DMG"
