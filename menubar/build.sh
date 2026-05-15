#!/usr/bin/env bash
# Build the Swift executable then wrap it in a minimal .app bundle so
# LSUIElement (no Dock icon) takes effect and macOS treats the binary
# as an app rather than a stray executable.
set -euo pipefail

cd "$(dirname "$0")"

CONFIG="${1:-release}"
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

echo ""
echo "Built ${APP}"
echo "Run:   open ${APP}"
echo "Quit:  click the menubar star and choose 'Quit' (or pkill Polaris)"
