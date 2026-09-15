#!/usr/bin/env bash
# Run SwiftPM with the selected Xcode toolchain, working around Xcode installs
# where the separately downloaded Metal compiler is visible to xcrun but not to
# SwiftPM's default Swift Build engine.
set -euo pipefail

ARGS=("$@")
DEVELOPER_PATH="$(/usr/bin/xcode-select -p)"
DEFAULT_METAL="${DEVELOPER_PATH}/Toolchains/XcodeDefault.xctoolchain/usr/bin/metal"

# Detect the routing mismatch itself rather than guessing from an Xcode
# version. Once Apple/SwiftPM route the default engine to the downloaded
# cryptex toolchain correctly, this fallback switches off automatically.
if [[ "${ARGS[0]:-}" == "build" || "${ARGS[0]:-}" == "test" ]] \
    && [ -x "${DEFAULT_METAL}" ] \
    && ! "${DEFAULT_METAL}" --version >/dev/null 2>&1 \
    && /usr/bin/xcrun metal --version >/dev/null 2>&1; then
  echo "Using SwiftPM native build engine (downloaded Metal toolchain routing workaround)."
  ARGS+=(--build-system native)
fi

exec /usr/bin/xcrun --toolchain XcodeDefault swift "${ARGS[@]}"
