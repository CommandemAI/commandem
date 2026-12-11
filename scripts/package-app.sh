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
#                          [--build-number N] [--binary PATH] [--entitlements FILE]
#                          [--allow-adhoc] [--release]
#   scripts/package-app.sh --notarize [--dry-run] [--out DIR] [--version V]
#
# --release: the build is a public release. The app must have been built from
# the curated public export tree (make beta-tree) and packaged from inside it:
# the tree must carry release/public-export.marker, have no uncommitted
# tracked changes, and the app's CommandemGitCommit must equal that tree's
# HEAD, so the shipped app names a commit that exists in the public repo.
# COMMANDEM_RELEASE_TREE overrides the tree (default: this checkout). Without
# --release nothing changes: developer and dry-run builds stay as they were.
#
# Packaging never contacts Apple. Notarisation (the only place `notarytool`
# appears) is a separate, explicit mode that refuses unless
# COMMANDEM_NOTARIZE_APPROVED=1 is set (owner approval) and names a stored
# notarytool credential profile in COMMANDEM_NOTARY_PROFILE.
#
# Updates (Sparkle 2): packaging REFUSES unless COMMANDEM_APPCAST_URL (https
# feed URL on the owner's site) and COMMANDEM_SPARKLE_PUBLIC_KEY (the public
# EdDSA key printed by Sparkle's generate_keys) are set; it writes them into
# the staged Info.plist as SUFeedURL and SUPublicEDKey. menubar/build.sh never
# writes them, so developer builds have no updater. There is no default feed.
# CFBundleVersion (Sparkle's comparison key) is set here to a monotonically
# increasing build number: --build-number N, COMMANDEM_BUILD_NUMBER, else
# `scripts/release-version.sh --build` (commit count, plus
# BUILD_NUMBER_BASE in the public export). The marketing version defaults to
# release/version.env (see scripts/release-version.sh), else --version.
# Every staged Mach-O and enclosing code bundle is signed inside-out with
# the hardened runtime and timestamp, then audited before archiving.
#
# Identity: from menubar/signing-identity.sh (commandem_codesign_identity;
# honours COMMANDEM_CODESIGN_IDENTITY). Never hardcoded here. A Developer ID
# Application identity is required for notarisation; ad-hoc ("-") is refused
# unless --allow-adhoc (local verification only): that signs ad-hoc with the
# hardened runtime and no timestamp, warns loudly, and the result can never be
# notarised or distributed.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DRY=0
NOTARIZE=0
ALLOW_ADHOC=0
RELEASE=0
APP="${ROOT}/menubar/.build/Commandem.app"
OUT="${ROOT}/menubar/.build/package"
VERSION=""
BUILD_NUMBER="${COMMANDEM_BUILD_NUMBER:-}"
BINARY="${COMMANDEM_PACKAGE_BINARY:-}"
SERVER_BINARY="${COMMANDEM_PACKAGE_SERVER_BINARY:-}"
ENTITLEMENTS="${ROOT}/menubar/Resources/Commandem.entitlements"
IDENTITY_LIB="${COMMANDEM_PACKAGE_IDENTITY_LIB:-${ROOT}/menubar/signing-identity.sh}"

die() { echo "package-app: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1 ;;
    --notarize) NOTARIZE=1 ;;
    --allow-adhoc) ALLOW_ADHOC=1 ;;
    --release) RELEASE=1 ;;
    --app) APP="${2:?--app needs a path}"; shift ;;
    --out) OUT="${2:?--out needs a path}"; shift ;;
    --version) VERSION="${2:?--version needs a value}"; shift ;;
    --build-number) BUILD_NUMBER="${2:?--build-number needs a value}"; shift ;;
    --binary) BINARY="${2:?--binary needs a path}"; shift ;;
    --server-binary) SERVER_BINARY="${2:?--server-binary needs a path}"; shift ;;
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
SERVER_REL="Contents/Helpers/commandem-server"

version_of() {
  if [ -n "${VERSION}" ]; then printf '%s\n' "${VERSION}"; return; fi
  local v
  # The release constant (release/version.env) wins over the plist, which
  # build.sh stamps from the nearest tag (1.1.0) and so cannot name a beta.
  v="$("${ROOT}/scripts/release-version.sh" --version 2>/dev/null || true)"
  if [ -n "${v}" ]; then printf '%s\n' "${v}"; return; fi
  v="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$1/Contents/Info.plist" 2>/dev/null || true)"
  [ -n "${v}" ] || die "cannot read CFBundleShortVersionString from $1/Contents/Info.plist; pass --version."
  printf '%s\n' "${v}"
}

# Sparkle compares CFBundleVersion, so it must only ever go up between
# releases. build.sh stamps "commits since the nearest tag", which resets at
# every tag; a package uses the total commit count on the current history.
build_number_of() {
  local n="${BUILD_NUMBER}"
  # Packaging creates a NEW stage, so an old stage cannot supply its number.
  # Notarisation instead consumes the existing staged artifact verbatim.
  if [ -z "${n}" ] && [ "${NOTARIZE}" = 1 ] && [ -f "${STAGED_APP}/Contents/Info.plist" ]; then
    n="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "${STAGED_APP}/Contents/Info.plist" 2>/dev/null || true)"
  fi
  if [ -z "${n}" ]; then
    # A shallow clone counts only the fetched commits: a LOW number that Sparkle
    # would read as older than every release already shipped. Refuse, never emit.
    if [ "$(git -C "${ROOT}" rev-parse --is-shallow-repository 2>/dev/null || echo unknown)" != "false" ]; then
      die "cannot derive a trustworthy build number: ${ROOT} is a shallow clone or not a git checkout (git rev-list --count would be too low). Run 'git fetch --unshallow' or pass --build-number N."
    fi
    n="$("${ROOT}/scripts/release-version.sh" --build HEAD 2>/dev/null || true)"
  fi
  case "${n}" in ''|*[!0-9]*|0|0[0-9]*) die "build number must be a positive integer without leading zeros (got '${n}'); pass --build-number N." ;; esac
  printf '%s\n' "${n}"
}

# The artifact name states what the APP executable is, read from the binary
# (never assumed): arm64 only -> "arm64"; arm64 + x86_64 -> "universal". The
# embedded CLI and Sparkle are universal and do not change the name.
LIPO="${COMMANDEM_PACKAGE_LIPO:-lipo}"
archs_of() {
  local exe="$1/Contents/MacOS/Commandem"
  [ -f "${exe}" ] || die "app executable not found: ${exe}"
  "${LIPO}" -archs "${exe}" 2>/dev/null || true
}
arch_label_of() {
  local archs
  archs="$(archs_of "$1")"
  case " ${archs} " in *" arm64 "*) ;; *) die "app executable architectures '${archs}' do not include arm64; the release is Apple silicon only." ;; esac
  case " ${archs} " in *" x86_64 "*) echo universal ;; *) echo arm64 ;; esac
}

# ---------------------------------------------------------------- notarize --
if [ "${NOTARIZE}" = 1 ]; then
  [ -d "${STAGED_APP}" ] || [ "${DRY}" = 1 ] || die "no staged app at ${STAGED_APP}; run the package step first."
  SRC_FOR_VERSION="${STAGED_APP}"; [ -d "${SRC_FOR_VERSION}" ] || SRC_FOR_VERSION="${APP}"
  V="$(version_of "${SRC_FOR_VERSION}")"
  B="$(build_number_of)"
  ARCH_LABEL="$(arch_label_of "${SRC_FOR_VERSION}")"
  ZIP="${OUT}/Commandem-${V}-b${B}-macos-${ARCH_LABEL}.zip"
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
  echo "package-app: next, the disk image beside it: make dmg DMG_ARGS=--dry-run (then DMG_ARGS=--notarize with approval)"
  exit 0
fi

# ----------------------------------------------------------------- package --
[ -d "${APP}" ] || die "app bundle not found: ${APP} (build it first: ./menubar/build.sh release)."
if [ "${RELEASE}" = 1 ]; then
  TREE="${COMMANDEM_RELEASE_TREE:-${ROOT}}"
  git -C "${TREE}" cat-file -e HEAD:release/public-export.marker 2>/dev/null \
    || die "--release: ${TREE} is not the public export tree (no committed release/public-export.marker). Stage it with 'make beta-tree', then build and package inside it; see docs/dev-workflow.md 'Packaging a release'."
  git -C "${TREE}" diff --quiet HEAD -- 2>/dev/null \
    || die "--release: ${TREE} has uncommitted changes to tracked files; the shipped CommandemGitCommit would not describe the build."
  TREE_HEAD="$(git -C "${TREE}" rev-parse HEAD)"
  APP_COMMIT="$(/usr/libexec/PlistBuddy -c 'Print :CommandemGitCommit' "${APP}/Contents/Info.plist" 2>/dev/null || true)"
  [ "${APP_COMMIT}" = "${TREE_HEAD}" ] \
    || die "--release: the app's CommandemGitCommit (${APP_COMMIT:-missing}) is not the export's HEAD (${TREE_HEAD}). Rebuild the app inside the export tree (./menubar/build.sh release there), then package."
  echo "package-app: release tree ${TREE} at ${TREE_HEAD}; CommandemGitCommit matches"
fi
python3 -I "${ROOT}/scripts/check_no_codeedit_languages.py" app "${APP}" >&2 \
  || die "the app contains an unlicensed package (see above); refusing to package it."
"${ROOT}/scripts/check-bundle-notices.sh" "${APP}" >&2 \
  || die "the app is missing license or notice files (rebuild with menubar/build.sh); refusing to package it."
[ -f "${ENTITLEMENTS}" ] || die "entitlements file not found: ${ENTITLEMENTS}"
[ -f "${IDENTITY_LIB}" ] || die "identity helper not found: ${IDENTITY_LIB}"
# shellcheck disable=SC1090
source "${IDENTITY_LIB}"
IDENTITY="$(commandem_codesign_identity || true)"
TS_FLAG="--timestamp"
if [ -z "${IDENTITY}" ] || [ "${IDENTITY}" = "-" ]; then
  [ "${ALLOW_ADHOC}" = 1 ] || die "no Developer ID signing identity: set COMMANDEM_CODESIGN_IDENTITY or install a Developer ID Application certificate. Refusing to package an ad-hoc build (--allow-adhoc is for local verification only)."
  IDENTITY="-"; TS_FLAG="--timestamp=none"
  echo "package-app: WARNING: AD-HOC signing (--allow-adhoc). This package can NOT be notarised or distributed." >&2
fi

# Updates are not optional for a distributed package: a build with no update
# channel cannot be fixed in the field. Name what is missing, never default it.
FEED_URL="${COMMANDEM_APPCAST_URL:-}"
SPARKLE_KEY="${COMMANDEM_SPARKLE_PUBLIC_KEY:-}"
[ -n "${FEED_URL}" ] || die "refusing to package for distribution: COMMANDEM_APPCAST_URL (the https appcast feed URL on the owner's site) is not set."
[ -n "${SPARKLE_KEY}" ] || die "refusing to package for distribution: COMMANDEM_SPARKLE_PUBLIC_KEY (the public EdDSA key from Sparkle's generate_keys) is not set."
case "${FEED_URL}" in https://?*) ;; *) die "refusing to package for distribution: COMMANDEM_APPCAST_URL must be an https URL." ;; esac
SPARKLE_FW_REL="Contents/Frameworks/Sparkle.framework"
[ -d "${APP}/${SPARKLE_FW_REL}" ] || die "no Sparkle.framework in ${APP}/Contents/Frameworks; rebuild with menubar/build.sh (it embeds the framework)."

V="$(version_of "${APP}")"
B="$(build_number_of)"
ARCH_LABEL="$(arch_label_of "${APP}")"
ARCHS_SEEN="$(archs_of "${APP}")"
python3 -I "${ROOT}/scripts/verify-bundle-linkage.py" "${APP}" >&2 \
  || die "the app has unresolved or non-portable Mach-O dependencies."
ZIP="${OUT}/Commandem-${V}-b${B}-macos-${ARCH_LABEL}.zip"
echo "package-app: app executable architectures: ${ARCHS_SEEN} (artifact name: ${ARCH_LABEL}); embedded CLI and Sparkle are universal"
echo "package-app: version ${V} build ${B}; identity ${IDENTITY} (selector only; the certificate label is not printed)"
echo "package-app: updater feed ${FEED_URL}; public key (not secret) ${SPARKLE_KEY}"
[ "${DRY}" = 1 ] && echo "package-app: DRY RUN, nothing below is executed"

# 1. universal commandem binary (arm64 + x86_64)
if [ -z "${BINARY}" ]; then
  BUILD_TMP="${OUT}/gobuild"
  run mkdir -p "${BUILD_TMP}"
  run env CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -C "${ROOT}" -ldflags "-X main.version=${V}" -o "${BUILD_TMP}/commandem-arm64" ./cmd/commandem
  run env CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -C "${ROOT}" -ldflags "-X main.version=${V}" -o "${BUILD_TMP}/commandem-amd64" ./cmd/commandem
  run lipo -create -output "${BUILD_TMP}/commandem" "${BUILD_TMP}/commandem-arm64" "${BUILD_TMP}/commandem-amd64"
  BINARY="${BUILD_TMP}/commandem"
else
  echo "# using prebuilt binary ${BINARY}"
fi

# 1b. universal commandem-server (the loopback-only PREVIEW intake service)
if [ -z "${SERVER_BINARY}" ]; then
  [ -n "${BUILD_TMP:-}" ] \
    || die "--binary needs a matching --server-binary (the beta bundle ships commandem-server)."
  run env CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -C "${ROOT}" -o "${BUILD_TMP}/commandem-server-arm64" ./cmd/commandem-server
  run env CGO_ENABLED=0 GOOS=darwin GOARCH=amd64 go build -C "${ROOT}" -o "${BUILD_TMP}/commandem-server-amd64" ./cmd/commandem-server
  run lipo -create -output "${BUILD_TMP}/commandem-server" "${BUILD_TMP}/commandem-server-arm64" "${BUILD_TMP}/commandem-server-amd64"
  SERVER_BINARY="${BUILD_TMP}/commandem-server"
else
  echo "# using prebuilt server binary ${SERVER_BINARY}"
fi

# 2. stage a copy so the built app (and local installs) are never modified
run rm -rf "${STAGE}"
run mkdir -p "${STAGE}"
run ditto "${APP}" "${STAGED_APP}"
run mkdir -p "${STAGED_APP}/Contents/Helpers"
run install -m 0755 "${BINARY}" "${STAGED_APP}/${HELPER_REL}"
run install -m 0755 "${SERVER_BINARY}" "${STAGED_APP}/${SERVER_REL}"
if [ "${DRY}" = 0 ]; then
  for rel in "${HELPER_REL}" "${SERVER_REL}"; do
    archs="$(lipo -archs "${STAGED_APP}/${rel}")"
    case " ${archs} " in *" arm64 "*) ;; *) die "embedded ${rel##*/} lacks arm64 (${archs})";; esac
    case " ${archs} " in *" x86_64 "*) ;; *) die "embedded ${rel##*/} lacks x86_64 (${archs})";; esac
  done
fi

# Recheck after adding the final CLI helper, before any staged signature.
run python3 -I "${ROOT}/scripts/verify-bundle-linkage.py" "${STAGED_APP}"

# 2b. Info.plist: Sparkle keys + monotonic build number, BEFORE any signature
# (signing seals the plist). plutil -replace inserts or overwrites.
PLIST_PATH="${STAGED_APP}/Contents/Info.plist"
run plutil -replace SUFeedURL -string "${FEED_URL}" "${PLIST_PATH}"
run plutil -replace SUPublicEDKey -string "${SPARKLE_KEY}" "${PLIST_PATH}"
run plutil -replace CFBundleVersion -string "${B}" "${PLIST_PATH}"
# The marketing version shown to people (and in the appcast) is the release
# constant, not the nearest-tag stamp build.sh left in the plist.
run plutil -replace CFBundleShortVersionString -string "${V}" "${PLIST_PATH}"

# 3. sign nested code first, then the bundle (inside-out; no --deep)
if [ "${DRY}" = 1 ]; then
  python3 -I "${ROOT}/scripts/bundle-signatures.py" sign "${APP}" "${STAGED_APP}" --identity="${IDENTITY}" --dry-run
else
  python3 -I "${ROOT}/scripts/bundle-signatures.py" sign "${STAGED_APP}" "${STAGED_APP}" --identity="${IDENTITY}"
fi
run codesign --force --options runtime ${TS_FLAG} --entitlements "${ENTITLEMENTS}" --sign "${IDENTITY}" "${STAGED_APP}"

# 4. verify (spctl is expected to reject until the app is notarised)
run codesign --verify --deep --strict --verbose=2 "${STAGED_APP}"
audit_flags=()
if [ "${IDENTITY}" = "-" ]; then audit_flags+=(--allow-adhoc); fi
run python3 -I "${ROOT}/scripts/bundle-signatures.py" verify "${STAGED_APP}" ${audit_flags[@]+"${audit_flags[@]}"}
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
