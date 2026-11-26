#!/usr/bin/env bash
# One command from a checkout to a verified, UNNOTARIZED beta package.
#
#   scripts/beta-package.sh [--skip-build] [--app PATH] [--out DIR]
#
# 1. builds the app (menubar/build.sh release; never installs; runs under the
#    shared Swift build lock with COMMANDEM_SWIFT_JOBS=4) unless --skip-build
# 2. scripts/package-app.sh: embeds the CLI, hardened runtime, signs inside-out
#    with the Developer ID identity if the keychain has one, else AD-HOC with a
#    loud warning (--allow-adhoc)
# 3. scripts/verify-package.sh on the staged app
#
# It never submits to Apple, uploads, publishes or touches /Applications.
# Update channel: the appcast defaults to
# https://github.com/CommandemAI/commandem/releases/latest/download/appcast.xml
# (override with COMMANDEM_APPCAST_URL); the public key comes from
# release/sparkle-public-ed-key or COMMANDEM_SPARKLE_PUBLIC_KEY. If no key is
# available, a placeholder is used and the output goes to a
# "local-check" directory so it cannot be mistaken for a releasable artifact.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
SKIP_BUILD=0
APP="${ROOT}/menubar/.build/Commandem.app"
OUT="${ROOT}/menubar/.build/beta-package"
while [ $# -gt 0 ]; do
  case "$1" in
    --skip-build) SKIP_BUILD=1 ;;
    --app) APP="${2:?--app needs a path}"; SKIP_BUILD=1; shift ;;
    --out) OUT="${2:?--out needs a path}"; shift ;;
    -h|--help) sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "beta-package: unknown argument: $1" >&2; exit 1 ;;
  esac
  shift
done

# The public half of the Commandem update key (keychain account "commandem",
# generated 2026-11-18) is committed; it is public by design. The private half
# stays in the owner's login Keychain and is never read here.
KEYFILE="${ROOT}/release/sparkle-public-ed-key"
if [ -z "${COMMANDEM_SPARKLE_PUBLIC_KEY:-}" ] && [ -s "${KEYFILE}" ]; then
  export COMMANDEM_SPARKLE_PUBLIC_KEY="$(tr -d '[:space:]' < "${KEYFILE}")"
fi
# The default feed is the GitHub Releases appcast; COMMANDEM_APPCAST_URL overrides.
export COMMANDEM_APPCAST_URL="${COMMANDEM_APPCAST_URL:-https://github.com/CommandemAI/commandem/releases/latest/download/appcast.xml}"
if [ -z "${COMMANDEM_SPARKLE_PUBLIC_KEY:-}" ]; then
  export COMMANDEM_SPARKLE_PUBLIC_KEY="${COMMANDEM_SPARKLE_PUBLIC_KEY:-LOCALCHECKONLYNOTAREALKEY=}"
  OUT="${OUT}-local-check"
  echo "beta-package: NOTE no update channel configured; using placeholders, output ${OUT} is NOT releasable." >&2
fi

if [ "${SKIP_BUILD}" = 0 ]; then
  echo "beta-package: building the app (release, not installed)"
  # build.sh holds a build slot itself (label menubar-build, background priority);
  # the old machine-wide lockf is gone. Each tree has its own .build, and SwiftPM
  # serializes two invocations in the same .build on its own lock.
  COMMANDEM_SWIFT_JOBS="${COMMANDEM_SWIFT_JOBS:-4}" "${ROOT}/menubar/build.sh" release
fi

"${ROOT}/scripts/package-app.sh" --allow-adhoc --app "${APP}" --out "${OUT}"
"${ROOT}/scripts/verify-package.sh" --pre-notarization --allow-adhoc --app "${OUT}/stage/Commandem.app"
echo "beta-package: UNNOTARIZED. Next steps need the owner's approval: make notarize, appcast, upload."
