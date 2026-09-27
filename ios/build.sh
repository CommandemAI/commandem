#!/usr/bin/env bash
# Generate the Xcode project from project.yml and (optionally) build it.
#   ./build.sh            -> xcodegen generate (open Commandem.xcodeproj after)
#   ./build.sh build      -> also compile for the iOS Simulator
#
# The .xcodeproj is GENERATED, not committed (see .gitignore) -- the same
# "no committed Xcode project" doctrine the macOS app follows. project.yml is
# the git-friendly source of truth.
set -euo pipefail
cd "$(dirname "$0")"

if ! command -v xcodegen >/dev/null 2>&1; then
  echo "xcodegen not found. Install it: brew install xcodegen" >&2
  exit 1
fi

echo "Generating Commandem.xcodeproj from project.yml…"
../scripts/ios_device.py generate

if [ "${1:-}" = "build" ]; then
  # Compile-only against the simulator SDK (no signing, no device runtime
  # needed). Requires the matching iOS simulator runtime for a runnable build.
  echo "Building for the iOS Simulator…"
  xcodebuild -project Commandem.xcodeproj -scheme Commandem \
    -sdk iphonesimulator -derivedDataPath build \
    CODE_SIGNING_ALLOWED=NO build
fi

echo "Done. Open Commandem.xcodeproj in Xcode, select a Team once if needed,"
echo "pick a simulator or your iPhone, and Run. Future regeneration preserves that local Team."
