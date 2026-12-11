#!/usr/bin/env bash
# Build the release disk image: Commandem.app plus an /Applications symlink,
# signed with the same Developer ID identity as the app, optionally notarized
# and stapled. The ZIP stays Sparkle's enclosure; the DMG is the download for
# people (drag to Applications). stdlib/bash and Apple's own tools only.
#
#   scripts/make-dmg.sh [--dry-run] [--notarize] [--app PATH] [--out DIR]
#                       [--version V] [--build-number N]
#
# Run it AFTER `make package` and `make notarize` so the staged app is already
# stapled (default --app is menubar/.build/package/stage/Commandem.app, default
# --out is menubar/.build/package, next to the ZIP). The artifact is
# Commandem-<version>-b<build>-macos-<arch>.dmg plus a .sha256, named like the ZIP.
#
# Without --notarize: build the DMG and sign it (Developer ID required).
# With --notarize: also `notarytool submit --wait`, `stapler staple`, validate,
# Gatekeeper assess, and rewrite the checksum. A real submission REFUSES unless
# COMMANDEM_NOTARIZE_APPROVED=1 (owner approval) is set and COMMANDEM_NOTARY_PROFILE
# (a stored notarytool credential profile, default "commandem") is non-empty, the same guard as
# `make notarize` and notarize-cli.sh.
#
# --dry-run: builds the DMG locally with hdiutil, signs it ad-hoc without a
# timestamp (never a real identity, never Apple), and PRINTS every step a real
# run would take (identity selector, notary profile, artifact paths). It never
# calls notarytool, stapler or the network, and needs no approval variable.
#
# Sparkle: the appcast is unchanged. Sparkle's enclosure is the ZIP; keep the
# DMG out of the appcast archive directory (menubar/.build/appcast).
# Identity: menubar/signing-identity.sh (honors COMMANDEM_CODESIGN_IDENTITY).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DRY=0
NOTARIZE=0
APP="${ROOT}/menubar/.build/package/stage/Commandem.app"
OUT="${ROOT}/menubar/.build/package"
VERSION=""
BUILD_NUMBER="${COMMANDEM_BUILD_NUMBER:-}"
IDENTITY_LIB="${COMMANDEM_PACKAGE_IDENTITY_LIB:-${ROOT}/menubar/signing-identity.sh}"
LIPO="${COMMANDEM_PACKAGE_LIPO:-lipo}"

die() { echo "make-dmg: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1 ;;
    --notarize) NOTARIZE=1 ;;
    --app) APP="${2:?--app needs a path}"; shift ;;
    --out) OUT="${2:?--out needs a path}"; shift ;;
    --version) VERSION="${2:?--version needs a value}"; shift ;;
    --build-number) BUILD_NUMBER="${2:?--build-number needs a value}"; shift ;;
    -h|--help) sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
  shift
done

# The stored notarytool credential profile defaults to "commandem" when the variable
# is unset (an explicitly empty value still refuses). Using it stays approval-gated.
COMMANDEM_NOTARY_PROFILE="${COMMANDEM_NOTARY_PROFILE-commandem}"

# Approval guard first: nothing is built or signed for a refused real submit.
if [ "${NOTARIZE}" = 1 ] && [ "${DRY}" = 0 ]; then
  [ "${COMMANDEM_NOTARIZE_APPROVED:-}" = "1" ] \
    || die "refusing to notarize: COMMANDEM_NOTARIZE_APPROVED=1 is not set. Notarization uploads the disk image to Apple and needs the owner's explicit approval."
  [ -n "${COMMANDEM_NOTARY_PROFILE:-}" ] \
    || die "refusing to notarize: COMMANDEM_NOTARY_PROFILE (a stored notarytool credential profile name) is not set."
fi

[ -d "${APP}" ] || die "app bundle not found: ${APP} (run make package, then make notarize, first)."
PLIST="${APP}/Contents/Info.plist"
plist_get() { /usr/libexec/PlistBuddy -c "Print :$1" "${PLIST}" 2>/dev/null || true; }

if [ -z "${VERSION}" ]; then
  VERSION="$("${ROOT}/scripts/release-version.sh" --version 2>/dev/null || true)"
  [ -n "${VERSION}" ] || VERSION="$(plist_get CFBundleShortVersionString)"
fi
[ -n "${VERSION}" ] || die "cannot determine the version; pass --version."
[ -n "${BUILD_NUMBER}" ] || BUILD_NUMBER="$(plist_get CFBundleVersion)"
case "${BUILD_NUMBER}" in ''|*[!0-9]*|0|0[0-9]*) die "build number must be a positive integer (got '${BUILD_NUMBER}'); pass --build-number N." ;; esac

archs="$("${LIPO}" -archs "${APP}/Contents/MacOS/Commandem" 2>/dev/null || true)"
case " ${archs} " in *" arm64 "*) ;; *) die "app executable architectures '${archs}' do not include arm64." ;; esac
case " ${archs} " in *" x86_64 "*) ARCH=universal ;; *) ARCH=arm64 ;; esac

BASE="Commandem-${VERSION}-b${BUILD_NUMBER}-macos-${ARCH}"
DMG="${OUT}/${BASE}.dmg"
ZIP="${OUT}/${BASE}.zip"

[ -f "${IDENTITY_LIB}" ] || die "identity helper not found: ${IDENTITY_LIB}"
# shellcheck disable=SC1090
source "${IDENTITY_LIB}"
IDENTITY=""
if [ "${DRY}" = 1 ]; then
  SIGN_ID="-"; TS_FLAG="--timestamp=none"   # dry run: no identity lookup, never a real identity
else
  IDENTITY="$(commandem_codesign_identity || true)"
  { [ -n "${IDENTITY}" ] && [ "${IDENTITY}" != "-" ]; } \
    || die "no Developer ID signing identity: set COMMANDEM_CODESIGN_IDENTITY or install a Developer ID Application certificate."
  SIGN_ID="${IDENTITY}"; TS_FLAG="--timestamp"
fi

[ "${DRY}" = 1 ] && echo "make-dmg: DRY RUN: the image is built locally and signed ad-hoc; notarytool, stapler and uploads are only printed"
echo "make-dmg: version ${VERSION} build ${BUILD_NUMBER} arch ${ARCH}"
echo "make-dmg: identity ${IDENTITY:-<not looked up in a dry run>} (selector only); this run signs with ${SIGN_ID}"
echo "make-dmg: notary profile ${COMMANDEM_NOTARY_PROFILE:-<unset>} (notarytool keychain profile)"
echo "make-dmg: app ${APP}"
echo "make-dmg: dmg ${DMG}"

mkdir -p "${OUT}"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/commandem-dmg.XXXXXX")"
trap 'rm -rf "${WORK}"' EXIT
mkdir "${WORK}/root"
ditto "${APP}" "${WORK}/root/Commandem.app"
ln -s /Applications "${WORK}/root/Applications"
rm -f "${DMG}" "${DMG}.sha256"
hdiutil create -quiet -volname "Commandem" -srcfolder "${WORK}/root" -fs HFS+ -format UDZO -ov "${DMG}"
codesign --force ${TS_FLAG} --sign "${SIGN_ID}" "${DMG}"
codesign --verify --verbose=2 "${DMG}"

checksum() { (cd "${OUT}" && shasum -a 256 "$(basename "${DMG}")" > "$(basename "${DMG}").sha256"); }
checksum

if [ "${NOTARIZE}" = 1 ]; then
  if [ "${DRY}" = 1 ]; then
    echo "+ xcrun notarytool submit ${DMG} --keychain-profile ${COMMANDEM_NOTARY_PROFILE:-<unset>} --wait   # NOT run"
    echo "+ xcrun stapler staple ${DMG}   # NOT run"
    echo "+ xcrun stapler validate ${DMG}   # NOT run"
    echo "+ /usr/sbin/spctl -a -vv -t open --context context:primary-signature ${DMG}   # NOT run"
    echo "+ (cd ${OUT} && shasum -a 256 $(basename "${DMG}") > $(basename "${DMG}").sha256)   # after stapling"
  else
    xcrun notarytool submit "${DMG}" --keychain-profile "${COMMANDEM_NOTARY_PROFILE}" --wait
    xcrun stapler staple "${DMG}"
    xcrun stapler validate "${DMG}"
    /usr/sbin/spctl -a -vv -t open --context context:primary-signature "${DMG}"
    checksum
  fi
fi

echo "make-dmg: release artifacts (upload is a separate, owner-approved step):"
for f in "${ZIP}" "${DMG}"; do
  if [ -f "${f}" ]; then
    if [ -f "${f}.sha256" ]; then echo "  $(cat "${f}.sha256")"; else echo "  $(basename "${f}")"; fi
  else
    echo "  $(basename "${f}")  (not present yet)"
  fi
done
