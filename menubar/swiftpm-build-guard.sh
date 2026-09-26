#!/usr/bin/env bash
# Preserve SwiftPM's complete output while making dependency-graph regressions
# fatal on the production build path. SwiftPM currently warns (then succeeds)
# for duplicate package identities, but documents that this will become an
# error. A transitive SwiftLint plugin is also a release-input regression: it
# downloads and executes tooling that Commandem does not need at runtime.
set -euo pipefail

if [ "$#" -eq 0 ]; then
  echo "usage: swiftpm-build-guard.sh <swift build command...>" >&2
  exit 2
fi

BUILD_LOG="$(mktemp "${TMPDIR:-/tmp}/commandem-swiftpm-build.XXXXXX")"
cleanup() {
  case "${BUILD_LOG}" in
    "${TMPDIR:-/tmp}"/commandem-swiftpm-build.*) rm -f -- "${BUILD_LOG}" ;;
  esac
}
trap cleanup EXIT

set +e
"$@" 2>&1 | tee "${BUILD_LOG}"
BUILD_STATUS=${PIPESTATUS[0]}
set -e

if [ "${BUILD_STATUS}" -ne 0 ]; then
  exit "${BUILD_STATUS}"
fi

# Keep these signatures deliberately narrow. Ordinary compiler warnings remain
# visible but do not fail a release; only the dependency mechanisms that caused
# Mission 574 do. Matching any SwiftLint activity enforces the stronger product
# contract that a transitive linter never runs during a Commandem build.
if /usr/bin/grep -Eiq \
  "multiple similar targets|conflict[^[:cntrl:]]*identit|unused dependenc|dependency '[^']+' is not used by any target|SwiftLint" \
  "${BUILD_LOG}"; then
  echo "release build rejected: ambiguous/unused SwiftPM dependency or SwiftLint activity detected" >&2
  /usr/bin/grep -Ei \
    "multiple similar targets|conflict[^[:cntrl:]]*identit|unused dependenc|dependency '[^']+' is not used by any target|SwiftLint" \
    "${BUILD_LOG}" >&2 || true
  exit 1
fi

echo "SwiftPM dependency gate passed (unique identities; no unused dependency or SwiftLint activity)."
