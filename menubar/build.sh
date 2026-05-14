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
mkdir -p "${APP}/Contents/MacOS"
cp ".build/${CONFIG}/PolarisMenuBar" "${APP}/Contents/MacOS/Polaris"
cp Resources/Info.plist "${APP}/Contents/Info.plist"

echo ""
echo "Built ${APP}"
echo "Run:   open ${APP}"
echo "Quit:  click the menubar star and choose 'Quit polaris menubar' (or pkill Polaris)"
