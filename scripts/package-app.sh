#!/usr/bin/env bash
# Package a built Commandem.app for distribution outside this Mac.
#
# Local developer builds (menubar/build.sh) are NOT touched: they stay
# ad-hoc/Developer-ID signed without the hardened runtime and without the
# embedded CLI. This script takes the finished .app, copies it to a staging
# directory, embeds a universal `commandem` binary, re-signs everything with
# the hardened runtime and a secure timestamp, verifies, and zips.
#
#   scripts/package-app.sh [--dry-run] [--app PATH] [--out DIR] [--version V]
#                          [--binary PATH] [--entitlements FILE]
#   scripts/package-app.sh --notarize [--dry-run] [--out DIR] [--version V]
#
# Packaging never contacts Apple. Notarisation (the only place `notarytool`
# appears) is a separate, explicit mode that refuses unless
# COMMANDEM_NOTARIZE_APPROVED=1 is set (owner approval) and names a stored
# notarytool credential profile in COMMANDEM_NOTARY_PROFILE.
#
# Identity: from menubar/signing-identity.sh (commandem_codesign_identity;
# honours COMMANDEM_CODESIGN_IDENTITY). Never hardcoded here. A Developer ID
# Application identity is required for notarisation; ad-hoc ("-") is refused.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DRY=0
NOTARIZE=0
APP="${ROOT}/menubar/.build/Commandem.app"
OUT="${ROOT}/menubar/.build/package"
VERSION=""
BINARY="${COMMANDEM_PACKAGE_BINARY:-}"
ENTITLEMENTS="${ROOT}/menubar/Resources/Commandem.entitlements"
IDENTITY_LIB="${COMMANDEM_PACKAGE_IDENTITY_LIB:-${ROOT}/menubar/signing-identity.sh}"

die() { echo "package-app: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1 ;;
    --notarize) NOTARIZE=1 ;;
    --app) APP="${2:?--app needs a path}"; shift ;;
    --out) OUT="${2:?--out needs a path}"; shift ;;
    --version) VERSION="${2:?--version needs a value}"; shift ;;
    --binary) BINARY="${2:?--binary needs a path}"; shift ;;
    --entitlements) ENTITLEMENTS="${2:?--entitlements needs a path}"; shift ;;
    -h|--help) sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
  shift
done

# run: print the exact command; execute it unless --dry-run.
run() {
  printf '+'
  printf ' %q' "$@"
  printf '\n'
  if [ "${DRY}" = 0 ]; then "$@"; fi
}

STAGE="${OUT}/stage"
STAGED_APP="${STAGE}/Commandem.app"
HELPER_REL="Contents/Helpers/commandem"

version_of() {
  if [ -n "${VERSION}" ]; then printf '%s\n' "${VERSION}"; return; fi
  local v
  v="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$1/Contents/Info.plist" 2>/dev/null || true)"
  [ -n "${v}" ] || die "cannot read CFBundleShortVersionString from $1/Contents/Info.plist; pass --version."
  printf '%s\n' "${v}"
}

# ---------------------------------------------------------------- notarize --
if [ "${NOTARIZE}" = 1 ]; then
  [ -d "${STAGED_APP}" ] || [ "${DRY}" = 1 ] || die "no staged app at ${STAGED_APP}; run the package step first."
  SRC_FOR_VERSION="${STAGED_APP}"; [ -d "${SRC_FOR_VERSION}" ] || SRC_FOR_VERSION="${APP}"
  V="$(version_of "${SRC_FOR_VERSION}")"
  ZIP="${OUT}/Commandem-${V}-macos-universal.zip"
  echo "package-app: NOTARIZE would upload to Apple:"
  echo "  file:    ${ZIP}"
  [ -f "${ZIP}" ] && echo "  size:    $(wc -c < "${ZIP}" | tr -d ' ') bytes" || echo "  size:    (zip not present yet)"
  [ -f "${ZIP}.sha256" ] && echo "  sha256:  $(cut -d' ' -f1 < "${ZIP}.sha256")" || true
  echo "  profile: ${COMMANDEM_NOTARY_PROFILE:-<unset>} (notarytool keychain profile)"
  if [ "${COMMANDEM_NOTARIZE_APPROVED:-}" != "1" ]; then
    die "refusing to notarize: COMMANDEM_NOTARIZE_APPROVED=1 is not set. Notarisation uploads the app to Apple and needs the owner's explicit approval."
  fi
  [ -n "${COMMANDEM_NOTARY_PROFILE:-}" ] || die "refusing to notarize: COMMANDEM_NOTARY_PROFILE (a stored notarytool credential profile name) is not set."
  [ -f "${ZIP}" ] || [ "${DRY}" = 1 ] || die "missing ${ZIP}; run the package step first."
  run xcrun notarytool submit "${ZIP}" --keychain-profile "${COMMANDEM_NOTARY_PROFILE}" --wait
  run xcrun stapler staple "${STAGED_APP}"
  run xcrun stapler validate "${STAGED_APP}"
  run /usr/sbin/spctl -a -vv -t exec "${STAGED_APP}"
  run rm -f "${ZIP}" "${ZIP}.sha256"
  run ditto -c -k --keepParent "${STAGED_APP}" "${ZIP}"
  if [ "${DRY}" = 1 ]; then echo "+ (cd ${OUT} && shasum -a 256 $(basename "${ZIP}") > $(basename "${ZIP}").sha256)"
  else (cd "${OUT}" && shasum -a 256 "$(basename "${ZIP}")" > "$(basename "${ZIP}").sha256"); fi
  echo "package-app: notarised artifact: ${ZIP}"
  exit 0
fi

# ----------------------------------------------------------------- package --
[ -d "${APP}" ] || die "app bundle not found: ${APP} (build it first: ./menubar/build.sh release)."
[ -f "${ENTITLEMENTS}" ] || die "entitlements file not found: ${ENTITLEMENTS}"
[ -f "${IDENTITY_LIB}" ] || die "identity helper not found: ${IDENTITY_LIB}"
# shellcheck disable=SC1090
source "${IDENTITY_LIB}"
IDENTITY="$(commandem_codesign_identity || true)"
if [ -z "${IDENTITY}" ] || [ "${IDENTITY}" = "-" ]; then
  die "no Developer ID signing identity: set COMMANDEM_CODESIGN_IDENTITY or install a Developer ID Application certificate. Refusing to package an ad-hoc build."
fi

V="$(version_of "${APP}")"
ZIP="${OUT}/Commandem-${V}-macos-universal.zip"
echo "package-app: version ${V}; identity ${IDENTITY} (selector only; the certificate label is not printed)"
[ "${DRY}" = 1 ] && echo "package-app: DRY RUN, nothing below is executed"

# 1. universal commandem binary (arm64 + x86_64)
if [ -z "${BINARY}" ]; then
  BUILD_TMP="${OUT}/gobuild"
  GOVER="$(git -C "${ROOT}" describe --tags --always --dirty 2>/dev/null || echo dev)"
  run mkdir -p "${BUILD_TMP}"
  run env CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -C "${ROOT}" -ldflags "-X main.version=${GOVER}" -o "${BUILD_TMP}/commandem-arm64" ./cmd/commandem
  run env CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -C "${ROOT}" -ldflags "-X main.version=${GOVER}" -o "${BUILD_TMP}/commandem-amd64" ./cmd/commandem
  run lipo -create -output "${BUILD_TMP}/commandem" "${BUILD_TMP}/commandem-arm64" "${BUILD_TMP}/commandem-amd64"
  BINARY="${BUILD_TMP}/commandem"
else
  echo "# using prebuilt binary ${BINARY}"
fi

# 2. stage a copy so the built app (and local installs) are never modified
run rm -rf "${STAGE}"
run mkdir -p "${STAGE}"
run ditto "${APP}" "${STAGED_APP}"
run mkdir -p "${STAGED_APP}/Contents/Helpers"
run install -m 0755 "${BINARY}" "${STAGED_APP}/${HELPER_REL}"
if [ "${DRY}" = 0 ]; then
  archs="$(lipo -archs "${STAGED_APP}/${HELPER_REL}")"
  case " ${archs} " in *" arm64 "*) ;; *) die "embedded binary lacks arm64 (${archs})";; esac
  case " ${archs} " in *" x86_64 "*) ;; *) die "embedded binary lacks x86_64 (${archs})";; esac
fi

# 3. sign nested code first, then the bundle (inside-out; no --deep)
run codesign --force --options runtime --timestamp --sign "${IDENTITY}" "${STAGED_APP}/${HELPER_REL}"
run codesign --force --options runtime --timestamp --entitlements "${ENTITLEMENTS}" --sign "${IDENTITY}" "${STAGED_APP}"

# 4. verify (spctl is expected to reject until the app is notarised)
run codesign --verify --deep --strict --verbose=2 "${STAGED_APP}"
run codesign -dv --verbose=2 "${STAGED_APP}"
if [ "${DRY}" = 1 ]; then
  echo "+ /usr/sbin/spctl -a -vv -t exec ${STAGED_APP}   # (expected: rejected, until notarised)"
else
  /usr/sbin/spctl -a -vv -t exec "${STAGED_APP}" || echo "package-app: spctl rejected the app; expected before notarisation."
fi

# 5. artifact + checksum
run mkdir -p "${OUT}"
run rm -f "${ZIP}"
run ditto -c -k --keepParent "${STAGED_APP}" "${ZIP}"
if [ "${DRY}" = 1 ]; then
  echo "+ (cd ${OUT} && shasum -a 256 $(basename "${ZIP}") > $(basename "${ZIP}").sha256)"
else
  (cd "${OUT}" && shasum -a 256 "$(basename "${ZIP}")" > "$(basename "${ZIP}").sha256")
  cat "${ZIP}.sha256"
fi
echo "package-app: artifact ${ZIP}"
echo "package-app: next, only with the owner's approval: COMMANDEM_NOTARIZE_APPROVED=1 COMMANDEM_NOTARY_PROFILE=<profile> make notarize"
