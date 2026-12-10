#!/usr/bin/env bash
# Run SwiftPM with the selected Xcode toolchain, working around Xcode installs
# where the separately downloaded Metal compiler is visible to xcrun but not to
# SwiftPM's default Swift Build engine.
set -euo pipefail

ARGS=("$@")
if [[ "${1:-}" == build || "${1:-}" == test ]]; then
  explicit_jobs=false
  for arg in "${@:2}"; do
    case "$arg" in
      --) break ;;
      --jobs|--jobs=*|-j|-j=*|-j[0-9]*) explicit_jobs=true; break ;;
    esac
  done
  if ! "$explicit_jobs"; then
    ARGS=("$1" --jobs "${COMMANDEM_SWIFT_JOBS:-2}" "${@:2}")
  fi
fi
PACKAGE_DIR="$(cd "$(dirname "$0")" && pwd)"
# Always run SwiftPM from the package directory. Several tree-sitter grammar
# packages probe for their scanner with a path relative to the working
# directory (see src/scanner.c and LanguageSupport/README.md); started from
# anywhere else that probe is false and the link fails.
cd "${PACKAGE_DIR}"
DEVELOPER_PATH="$(/usr/bin/xcode-select -p)"
DEFAULT_METAL="${DEVELOPER_PATH}/Toolchains/XcodeDefault.xctoolchain/usr/bin/metal"

# xcrun can pass its selected SDKROOT through Git to an otherwise ordinary
# hook. Warn on the known CLT/full-Xcode mismatch, without rewriting the
# environment: the same value can be an intentional caller override.
case "${SDKROOT:-}" in
  /Library/Developer/CommandLineTools/SDKs/MacOSX*.sdk)
    if [[ -d "${DEVELOPER_PATH}/Platforms/MacOSX.platform/Developer/SDKs/MacOSX.sdk" ]]; then
      echo "swiftpm: inherited Command Line Tools SDKROOT with full Xcode selected. Keeping SDKROOT as supplied. For an Xcode SDK, rerun with 'xcrun --sdk macosx git …' (for a Git hook)." >&2
    fi
    ;;
esac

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
    && ! "${DEFAULT_METAL}" --version >/dev/null 2>&1; then
  if (unset TOOLCHAINS; /usr/bin/xcrun metal --version >/dev/null 2>&1); then
    echo "Using SwiftPM native build engine (downloaded Metal toolchain routing workaround)."
    ARGS+=(--build-system native)
  elif (unset TOOLCHAINS; /usr/bin/xcrun --kill-cache >/dev/null 2>&1 || true; /usr/bin/xcrun metal --version >/dev/null 2>&1); then
    # STALE XCRUN LOOKUP CACHE (2026-10-20 audit): on this host the probe
    # above failed not because the downloaded toolchain was actually
    # missing, but because xcrun's own lookup cache was stale --
    # `xcrun --kill-cache` followed by the SAME probe succeeded by hand
    # (`xcodebuild -showComponent MetalToolchain` reported the toolchain
    # as installed the whole time). Retry once, best-effort (the kill-cache
    # call's own exit status is ignored; only the re-probe decides).
    echo "Using SwiftPM native build engine (downloaded Metal toolchain routing workaround, recovered via xcrun --kill-cache)."
    ARGS+=(--build-system native)
  else
    # Still failing after the retry. A real Metal toolchain MAY be
    # installed and selectable by its own identifier
    # (`xcodebuild -showComponent MetalToolchain` reports a
    # "Toolchain Identifier:"), but whether SwiftPM's native engine
    # actually honors a TOOLCHAINS override scoped to just its Metal
    # compile step is UNVERIFIED -- confirming that needs a real build,
    # which this script cannot run to find out (see
    # docs/design-swift-toolchain-probe.md's own refuted-first-proposal
    # history: a previous guess about Metal toolchain pinning was flatly
    # wrong when checked against the real tool). Per the project's causal
    # doctrine ("if you cannot name the mechanism, ship the INSTRUMENT that
    # will name it instead of a guess"), this stays a DISCLOSED, UNACTED
    # diagnostic -- it reports what it found and falls through to the
    # known XcodeDefault-stub failure mode rather than silently guessing a
    # route change that might build something subtly wrong.
    toolchain_id=""
    toolchain_id="$(/usr/bin/xcodebuild -showComponent MetalToolchain 2>/dev/null \
      | sed -n 's/^[[:space:]]*Toolchain Identifier:[[:space:]]*//p' | head -1)" || true
    if [ -n "${toolchain_id}" ] \
        && (unset TOOLCHAINS; /usr/bin/xcrun --toolchain "${toolchain_id}" metal --version >/dev/null 2>&1); then
      echo "Automatic downloaded-Metal routing still failed after xcrun --kill-cache; found an installed Metal toolchain (${toolchain_id}) selectable by its own identifier, but explicit-identifier native routing is unverified (no real build available here to confirm SwiftPM honors a step-scoped TOOLCHAINS) and is deliberately NOT taken -- see docs/design-swift-toolchain-probe.md. Falling back to XcodeDefault."
    else
      echo "Automatic downloaded-Metal routing still failed after xcrun --kill-cache, and no alternate Metal toolchain route was available. Falling back to XcodeDefault."
    fi
  fi
fi

SWIFT=(/usr/bin/xcrun --toolchain XcodeDefault swift)

run_tests_with_watchdog() {
  local arg bin_dir bundle plist principal private_dir="" status=0 skip_build=false
  local -a location_options=() discovery_options=()
  # Ask SwiftPM for the test product directory using its own build settings.
  # Keep the actual test selection and execution options on the test command.
  while [[ $# -gt 0 ]]; do
    arg="$1"
    shift
    case "$arg" in
      -c|--configuration|--scratch-path|--build-path|--triple|--sdk|--toolchain|--swift-sdk|--build-system)
        location_options+=("$arg" "$1")
        discovery_options+=("$arg" "$1")
        shift
        ;;
      --configuration=*|--scratch-path=*|--build-path=*|--triple=*|--sdk=*|--toolchain=*|--swift-sdk=*|--build-system=*)
        location_options+=("$arg")
        discovery_options+=("$arg")
        ;;
      --jobs|-j)
        location_options+=("$arg" "$1")
        discovery_options+=("$arg" "$1")
        shift
        ;;
      --jobs=*|-j=*|-j[0-9]*) location_options+=("$arg"); discovery_options+=("$arg") ;;
      --disable-sandbox) location_options+=("$arg"); discovery_options+=("$arg") ;;
      --filter|--skip|--specifier|-s|--xunit-output|--attachments-path) shift ;;
      --filter=*|--skip=*|--specifier=*|--xunit-output=*|--attachments-path=*) ;;
      --skip-build) skip_build=true ;;
      --help|-h|-help|--version|list|last|--list-tests|-l|--show-codecov-path|--show-code-coverage-path|--show-coverage-path|--disable-xctest)
        exec "${SWIFT[@]}" "${ARGS[@]}"
        ;;
      *) discovery_options+=("$arg") ;;
    esac
  done

  if ! "$skip_build"; then
    # Discovery builds the same test product with the caller's compiler flags
    # but does not run test cases. SwiftPM then runs its normal test pipeline.
    "${SWIFT[@]}" test ${discovery_options[@]+"${discovery_options[@]}"} --list-tests >/dev/null
    ARGS+=(--skip-build)
  fi
  bin_dir="$("${SWIFT[@]}" build --show-bin-path ${location_options[@]+"${location_options[@]}"})"
  bundle="$bin_dir/CommandemMenuBarPackageTests.xctest"
  plist="$bundle/Contents/Info.plist"
  [[ -d "$bundle/Contents" ]] || { echo "XCTest watchdog: missing test bundle at $bundle" >&2; return 1; }
  if [[ ! -e "$plist" ]]; then
    /usr/bin/plutil -create xml1 "$plist"
  fi
  principal="$(/usr/bin/plutil -extract NSPrincipalClass raw "$plist" 2>/dev/null || true)"
  case "$principal" in
    "") /usr/bin/plutil -insert NSPrincipalClass -string CommandemXCTestHangWatchdog "$plist" ;;
    CommandemXCTestHangWatchdog) ;;
    *) echo "XCTest watchdog: $bundle already declares NSPrincipalClass $principal" >&2; return 1 ;;
  esac

  if [[ -z "${COMMANDEM_XCTEST_WATCHDOG_DIR:-}" ]]; then
    local support="${COMMANDEM_SUPPORT_DIR:-${COMMANDEM_HOME:-}}"
    if [[ -n "$support" ]]; then
      mkdir -p "$support"
      private_dir="$(mktemp -d "$support/xctest-watchdog.XXXXXX")"
    else
      private_dir="$(mktemp -d "${TMPDIR:-/tmp}/commandem-xctest-watchdog.XXXXXX")"
    fi
    export COMMANDEM_XCTEST_WATCHDOG_DIR="$private_dir"
  fi

  "${SWIFT[@]}" "${ARGS[@]}" || status=$?
  # Preserve reports for diagnosis. Remove empty directories from clean runs.
  if [[ -n "$private_dir" ]]; then
    rmdir "$private_dir" 2>/dev/null || true
  fi
  return "$status"
}

if [[ "${ARGS[0]:-}" == test ]]; then
  run_tests_with_watchdog "${ARGS[@]:1}"
else
  exec "${SWIFT[@]}" "${ARGS[@]}"
fi
