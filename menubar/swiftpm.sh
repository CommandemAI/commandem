#!/usr/bin/env bash
# Run SwiftPM with the selected Xcode toolchain, working around Xcode installs
# where the separately downloaded Metal compiler is visible to xcrun but not to
# SwiftPM's default Swift Build engine.
set -euo pipefail

ARGS=("$@")
PACKAGE_DIR="$(cd "$(dirname "$0")" && pwd)"
DEVELOPER_PATH="$(/usr/bin/xcode-select -p)"
DEFAULT_METAL="${DEVELOPER_PATH}/Toolchains/XcodeDefault.xctoolchain/usr/bin/metal"

# Keep compiler module caches with SwiftPM's other package-local artifacts.
# A workspace-confined coding agent may write this repository but not the
# user's ~/.cache/clang directory. Letting Swift choose that global default
# made an ordinary `make menubar-test` require a broad Bash approval before it
# could even compile Package.swift. Callers can still supply either variable
# explicitly when they deliberately want a shared cache.
MODULE_CACHE="${PACKAGE_DIR}/.build/module-cache"
mkdir -p "${MODULE_CACHE}"
export CLANG_MODULE_CACHE_PATH="${CLANG_MODULE_CACHE_PATH:-${MODULE_CACHE}}"
export SWIFTPM_MODULECACHE_OVERRIDE="${SWIFTPM_MODULECACHE_OVERRIDE:-${MODULE_CACHE}}"

# SwiftPM applies a second sandbox around manifest/plugin evaluation. macOS
# refuses that nested sandbox when this script is already running inside an
# agent workspace sandbox. Detect the actual capability: ordinary Terminal
# builds retain SwiftPM's sandbox, while an already-confined caller relies on
# its outer boundary and avoids a pointless permission escalation.
if [[ "${ARGS[0]:-}" == "build" || "${ARGS[0]:-}" == "test" ]] \
    && ! /usr/bin/sandbox-exec -p '(version 1) (allow default)' /usr/bin/true >/dev/null 2>&1; then
  ARGS+=(--disable-sandbox)
fi

# Detect the routing mismatch itself rather than guessing from an Xcode
# version. Once Apple/SwiftPM route the default engine to the downloaded
# cryptex toolchain correctly, this fallback switches off automatically.
# Ignore a custom TOOLCHAINS only for this automatic downloaded-Metal lookup.
# Explicitly pinning Metal to XcodeDefault misses the working cryptex toolchain;
# final Swift below still pins XcodeDefault and keeps the caller's environment.
if [[ "${ARGS[0]:-}" == "build" || "${ARGS[0]:-}" == "test" ]] \
    && [ -x "${DEFAULT_METAL}" ] \
    && ! "${DEFAULT_METAL}" --version >/dev/null 2>&1 \
    && (unset TOOLCHAINS; /usr/bin/xcrun metal --version >/dev/null 2>&1); then
  echo "Using SwiftPM native build engine (downloaded Metal toolchain routing workaround)."
  ARGS+=(--build-system native)
fi

exec /usr/bin/xcrun --toolchain XcodeDefault swift "${ARGS[@]}"
