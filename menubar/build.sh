#!/usr/bin/env bash
# Build the Swift executable then wrap it in a minimal .app bundle so
# LSUIElement (no Dock icon) takes effect and macOS treats the binary
# as an app rather than a stray executable.
set -euo pipefail

cd "$(dirname "$0")"

# Usage: build.sh [debug|release] [install]
#   install -> also copy to /Applications/Polaris.app (the durable
#   location: a stable path so the Launch-at-Login registration and
#   Dock icon survive rebuilds, unlike the wiped .build/ dir).
CONFIG="${1:-release}"
DO_INSTALL="${2:-}"
APP=".build/Polaris.app"

echo "Building (config=${CONFIG})..."
swift build -c "${CONFIG}"

echo "Wrapping in ${APP}..."
rm -rf "${APP}"
mkdir -p "${APP}/Contents/MacOS" "${APP}/Contents/Resources"
cp ".build/${CONFIG}/PolarisMenuBar" "${APP}/Contents/MacOS/Polaris"
cp Resources/Info.plist "${APP}/Contents/Info.plist"
# Icons (generate with: swift Tools/iconGen.swift). The Dock icon is
# the Great Bear constellation; the menu bar uses the Polaris glyph.
[ -f Resources/AppIcon.icns ] && cp Resources/AppIcon.icns "${APP}/Contents/Resources/AppIcon.icns"
[ -f Resources/MenuBarIcon.png ] && cp Resources/MenuBarIcon.png "${APP}/Contents/Resources/MenuBarIcon.png"

RUN_APP="${APP}"
if [ "${DO_INSTALL}" = "install" ]; then
  DEST="/Applications/Polaris.app"
  echo "Installing to ${DEST}..."
  # Quit a running instance so the bundle isn't replaced under it.
  pkill -f "Polaris.app/Contents/MacOS/Polaris" 2>/dev/null || true
  sleep 1
  rm -rf "${DEST}"
  cp -R "${APP}" "${DEST}"
  RUN_APP="${DEST}"
fi

echo ""
echo "Built ${APP}"
if [ "${DO_INSTALL}" = "install" ]; then
  echo "Installed /Applications/Polaris.app (durable: survives rebuilds)"
fi
echo "Run:   open ${RUN_APP}"
echo "Quit:  click the menubar star and choose 'Quit' (or pkill Polaris)"
