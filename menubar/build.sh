#!/usr/bin/env bash
# Build the Swift executable then wrap it in a minimal .app bundle so
# LSUIElement (no Dock icon) takes effect and macOS treats the binary
# as an app rather than a stray executable.
set -euo pipefail

cd "$(dirname "$0")"

# iCloud-hygiene self-heal: .build must be a symlink to .build.nosync
# (iCloud excludes .nosync paths, so the churny build dir doesn't
# thrash sync). iCloud reconciliation can evict symlinks across
# reboots; if that happens, re-create the redirect BEFORE swift build
# runs, otherwise it materializes .build/ as a real dir in iCloud
# space and the conflicted-copy storm returns. Idempotent.
[ -d .build.nosync ] || mkdir .build.nosync
if [ ! -L .build ] || [ "$(readlink .build)" != ".build.nosync" ]; then
  echo "iCloud-hygiene: re-creating .build -> .build.nosync symlink"
  [ -e .build ] && [ ! -L .build ] && rm -rf .build
  ln -snf .build.nosync .build
fi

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
# App/Dock icon (generate with: swift Tools/iconGen.swift). The menu
# bar uses an SF Symbol directly in SwiftUI — no bundled image.
[ -f Resources/AppIcon.icns ] && cp Resources/AppIcon.icns "${APP}/Contents/Resources/AppIcon.icns"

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
