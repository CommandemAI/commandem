#!/usr/bin/env bash
# Build the Swift executable then wrap it in a minimal .app bundle so
# LSUIElement (no Dock icon) takes effect and macOS treats the binary
# as an app rather than a stray executable.
set -euo pipefail

cd "$(dirname "$0")"

# Run a heavy command under one of this machine's build slots
# (`commandem slot run`, internal/buildslot) so parallel hooks and builds
# cannot pile up (2026-11-12: eight parallel Swift builds, load ~400 on 16
# cores). Falls back to running the command directly when commandem is
# missing or predates the `slot` verb.
slot_run() {
    _slot_bin="$(command -v commandem 2>/dev/null || true)"
    if [ -z "$_slot_bin" ] && [ -n "${HOME:-}" ] && [ -x "$HOME/go/bin/commandem" ]; then
        _slot_bin="$HOME/go/bin/commandem"
    fi
    if [ -n "$_slot_bin" ] && "$_slot_bin" slot --help >/dev/null 2>&1; then
        "$_slot_bin" slot run --label "${SLOT_LABEL:-build}" -- "$@"
    else
        "$@"
    fi
}
SLOT_LABEL="menubar-build"
source ./signing-identity.sh

# The CodeEdit editor dependencies are fetched by SwiftPM from GitHub. If this
# machine has git's safe.bareRepository=explicit (a common hardening), SwiftPM
# can't operate on its bare-repo clones during a (re-)resolve and the build
# fails. Scope safe.bareRepository=all to the git subprocesses SwiftPM spawns --
# this changes NOTHING in the user's global/system git config, it only applies
# to processes launched from this script.
export GIT_CONFIG_COUNT="${GIT_CONFIG_COUNT:-1}"
export GIT_CONFIG_KEY_0="${GIT_CONFIG_KEY_0:-safe.bareRepository}"
export GIT_CONFIG_VALUE_0="${GIT_CONFIG_VALUE_0:-all}"

# Usage: build.sh [debug|release] [install]
#   install -> also copy to /Applications/Commandem.app (the durable
#   location: a stable path so the Launch-at-Login registration and
#   Dock icon survive rebuilds, unlike the wiped .build/ dir).
CONFIG="${1:-release}"
DO_INSTALL="${2:-}"
APP=".build/Commandem.app"

# Refuse to INSTALL from a linked worktree (a `commandem workbench`): its
# tree can be AHEAD of main with unreviewed work, and "install only from
# main HEAD" is a doctrine the hooks enforce (scripts/git-hooks/post-commit
# skips agent/* branches; post-merge installs the landed range) but this
# script never did -- the Go equivalent (`make install` in the Makefile) had
# the same hole, and a workbench install there silently reverted 3 fixes
# already on main. Checked before the (several-minute) build starts, not
# after. Plain `build.sh [debug|release]` (no install) is unaffected --
# building in a workbench to iterate locally is fine; only the durable
# /Applications/Commandem.app swap is gated. COMMANDEM_INSTALL_FROM_WORKTREE=1
# is the named, logged override for a deliberate workbench-local install.
if [ "${DO_INSTALL}" = "install" ]; then
  # --path-format=absolute on BOTH: from a subdirectory (build.sh cds into
  # menubar/), --git-dir prints an absolute path while --git-common-dir prints
  # a RELATIVE one ("../.git"), so a plain string compare read the PRIMARY
  # checkout as a linked worktree and refused every MANUAL
  # `./menubar/build.sh release install` from main HEAD (found 2026-10-14).
  # The post-merge build worker was unaffected: it builds in its own snapshot
  # tree with COMMANDEM_INSTALL_FROM_WORKTREE=1.
  git_dir="$(git rev-parse --path-format=absolute --git-dir 2>/dev/null || true)"
  common_dir="$(git rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
  if [ -n "${git_dir}" ] && [ -n "${common_dir}" ] && [ "${git_dir}" != "${common_dir}" ]; then
    if [ -n "${COMMANDEM_INSTALL_FROM_WORKTREE:-}" ]; then
      echo "build.sh: installing from a linked worktree ($(pwd)) -- COMMANDEM_INSTALL_FROM_WORKTREE=1 set, proceeding deliberately." >&2
    else
      echo "build.sh: refusing to install from a linked worktree ($(pwd))." >&2
      echo "build.sh: install only from the primary checkout's main HEAD (see CLAUDE.md 'Install only from main HEAD')." >&2
      echo "build.sh: set COMMANDEM_INSTALL_FROM_WORKTREE=1 to override deliberately." >&2
      exit 1
    fi
  fi
fi

# Bound direct builds as well as hook builds. A positive explicit override lets
# the owner choose a quieter or larger budget for this machine. Validate as
# decimal text without arithmetic or evaluation (including overflow).
SWIFT_JOBS="${COMMANDEM_SWIFT_JOBS:-4}"
if ! [[ "${SWIFT_JOBS}" =~ ^0*[1-9][0-9]*$ ]]; then
  echo "build.sh: COMMANDEM_SWIFT_JOBS must be a positive decimal integer." >&2
  exit 1
fi
SWIFT_BUILD_ARGS=(build -c "${CONFIG}" --jobs "${SWIFT_JOBS}")

echo "Building (config=${CONFIG})..."
# Keep the compiler and linker matched to the selected Xcode SDK. A bare
# `swift` can resolve through swiftly to an older standalone toolchain whose
# linker cannot read the SDK's libSystem.tbd ("unsupported tapi file type").
slot_run ./swiftpm-build-guard.sh ./swiftpm.sh "${SWIFT_BUILD_ARGS[@]}"

echo "Wrapping in ${APP}..."
rm -rf "${APP}"
mkdir -p "${APP}/Contents/MacOS" "${APP}/Contents/Resources"
cp ".build/${CONFIG}/CommandemMenuBar" "${APP}/Contents/MacOS/Commandem"
# The build checkout's absolute path (a home path) is embedded by SwiftPM's
# resource-bundle accessor. Swap it for a neutral prefix, same length, before
# the check and before signing.
if [ "${CONFIG}" = "release" ]; then
  python3 ../scripts/scrub-build-path.py "${APP}/Contents/MacOS/Commandem" \
    "$(cd .. && pwd)" "$(cd .. && git rev-parse --path-format=absolute --git-common-dir 2>/dev/null | sed 's|/\.git$||')" \
    "$(pwd)"
fi
# Copy SwiftPM per-target resource bundles (SwiftTerm's, and the tree-sitter
# grammar packages') into Contents/Resources -- the Apple-standard home for
# resource bundles, and the only in-.app location codesign will SEAL (a bundle
# in Contents/MacOS or at the .app root makes `codesign` reject the whole app
# with "bundle format unrecognized" / "unsealed contents in the bundle root",
# which left the app unsigned -> unable to register for notifications; see the
# codesign step below). NB: the SwiftPM-generated accessor actually resolves
# these from `Bundle.main.bundleURL/<name>.bundle` (the .app root, which we
# can't seal) and then FALLS BACK to the absolute .build path -- so on this
# dev machine the copy here is belt-and-suspenders and the real load is from
# .build. Keeping the copy in the sealed Resources dir means the day that
# accessor (or a distribution build) needs an in-.app bundle, it's already
# there and signed. (The editor's highlight queries are compiled into
# CommandemLanguages, so nothing in the editor path reads these bundles.)
source ./copy-resource-bundles.sh
copy_resource_bundles ".build/${CONFIG}" "${APP}/Contents/Resources"
# Sparkle 2 is a dynamic framework the executable links, so every bundle must
# carry it or dyld refuses to launch the app. Embedding it does NOT enable
# updates: the updater starts only when Info.plist has SUFeedURL and
# SUPublicEDKey, which only scripts/package-app.sh writes. The executable's
# SwiftPM rpath points at the build folder, so add the in-bundle one.
SPARKLE_SRC=".build/${CONFIG}/Sparkle.framework"
[ -d "${SPARKLE_SRC}" ] || { echo "build.sh: ${SPARKLE_SRC} missing after the build; cannot embed Sparkle." >&2; exit 1; }
mkdir -p "${APP}/Contents/Frameworks"
ditto "${SPARKLE_SRC}" "${APP}/Contents/Frameworks/Sparkle.framework"
# commandem-keychain: the Touch ID-per-read Keychain helper (credential routes
# marked `presence: required`). It lives INSIDE the bundle so it is sealed and
# signed with the app; Go finds it at ../Helpers beside the app executable.
KEYCHAIN_HELPER_SRC=".build/${CONFIG}/CommandemKeychain"
[ -f "${KEYCHAIN_HELPER_SRC}" ] || { echo "build.sh: ${KEYCHAIN_HELPER_SRC} missing after the build; cannot bundle the Touch ID helper." >&2; exit 1; }
mkdir -p "${APP}/Contents/Helpers"
cp "${KEYCHAIN_HELPER_SRC}" "${APP}/Contents/Helpers/commandem-keychain"
# commandem: the Go CLI from THIS checkout, so "Install command-line tool"
# (CLIInstaller.bundledCLI) has something to link and the first-run card can
# offer it. -trimpath keeps GOROOT, module-cache and checkout home paths out of
# the shipped binary. Same -ldflags version stamp as `make install`, so `setup cli
# --status` can compare builds. Signed with the rest of the bundle below.
GO_VERSION="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"
GO_HELPER_TMP="$(mktemp -t commandem-cli)"
( cd .. && slot_run go build -trimpath -ldflags "-X main.version=${GO_VERSION}" -o "${GO_HELPER_TMP}" ./cmd/commandem ) \
  || { rm -f "${GO_HELPER_TMP}"; echo "build.sh: go build of the commandem CLI failed; cannot bundle it." >&2; exit 1; }
install -m 0755 "${GO_HELPER_TMP}" "${APP}/Contents/Helpers/commandem"
rm -f "${GO_HELPER_TMP}"
if ! otool -l "${APP}/Contents/MacOS/Commandem" | grep -q "@executable_path/../Frameworks"; then
  install_name_tool -add_rpath "@executable_path/../Frameworks" "${APP}/Contents/MacOS/Commandem"
fi
cp Resources/Info.plist "${APP}/Contents/Info.plist"

# Stamp the bundle version from git, the way `make install` already stamps the
# Go binary via -ldflags. Without this the plist shipped a hard-coded 0.1.0
# forever: the app reported a version that had been wrong for every release,
# and "which build am I running?" -- the question behind a whole day of
# diagnosing freezes against already-fixed code -- had no answer in the UI.
#
# Short version = the nearest tag (1.1.0). Build = commits since it, so two
# builds from the same tag are still distinguishable, which is what actually
# matters during a working session.
VERSION_DESC="$(git describe --tags --long --dirty 2>/dev/null || echo "v0.0.0-0-gunknown")"
GIT_COMMIT="$(git rev-parse HEAD 2>/dev/null || echo unknown)"
SHORT_VERSION="$(printf '%s' "$VERSION_DESC" | sed -E 's/^v?([0-9]+\.[0-9]+\.[0-9]+).*/\1/')"
BUILD_NUMBER="$(printf '%s' "$VERSION_DESC" | sed -E 's/^v?[0-9]+\.[0-9]+\.[0-9]+-([0-9]+)-.*/\1/')"
case "$SHORT_VERSION" in ''|*[!0-9.]*) SHORT_VERSION="0.0.0" ;; esac
case "$BUILD_NUMBER" in ''|*[!0-9]*) BUILD_NUMBER="0" ;; esac
/usr/libexec/PlistBuddy -c "Set :CFBundleShortVersionString ${SHORT_VERSION}" \
  "${APP}/Contents/Info.plist" >/dev/null 2>&1 || true
/usr/libexec/PlistBuddy -c "Set :CFBundleVersion ${BUILD_NUMBER}" \
  "${APP}/Contents/Info.plist" >/dev/null 2>&1 || true
/usr/libexec/PlistBuddy -c "Add :CommandemGitCommit string ${GIT_COMMIT}" \
  "${APP}/Contents/Info.plist" >/dev/null 2>&1 \
  || /usr/libexec/PlistBuddy -c "Set :CommandemGitCommit ${GIT_COMMIT}" \
       "${APP}/Contents/Info.plist" >/dev/null
echo "  version ${SHORT_VERSION} (${BUILD_NUMBER})  [${VERSION_DESC}]"
# Bundle the changelog for the in-app "What's new" sheet (opt-in reading).
[ -f ../CHANGELOG.md ] && cp ../CHANGELOG.md "${APP}/Contents/Resources/CHANGELOG.md"
# Apache-2.0 section 4(a)/4(d) and the third-party licenses require the license,
# NOTICE and notices to travel with every Object-form distribution. Sparkle's
# framework carries no license file of its own, so its LICENSE (which also
# holds the bundled bsdiff/sais-lite/ed25519 notices) ships as SPARKLE_LICENSE.
for f in LICENSE NOTICE THIRD_PARTY_NOTICES.md THIRD_PARTY_LICENSES.md TRADEMARK.md; do
  [ -f "../${f}" ] || { echo "build.sh: ../${f} missing; the bundle must ship it." >&2; exit 1; }
  cp "../${f}" "${APP}/Contents/Resources/${f}"
done
SPARKLE_LICENSE_SRC=".build/checkouts/Sparkle/LICENSE"
[ -f "${SPARKLE_LICENSE_SRC}" ] || { echo "build.sh: ${SPARKLE_LICENSE_SRC} missing; cannot ship Sparkle's license." >&2; exit 1; }
cp "${SPARKLE_LICENSE_SRC}" "${APP}/Contents/Resources/SPARKLE_LICENSE"
# Build-specific notes power the stale-build sheet. Unlike CHANGELOG.md, this
# ledger carries each visible commit's build ordinal, so an old running process
# can show exactly what the already-installed update adds.
../scripts/gen-build-changes.py "${APP}/Contents/Resources/BuildChanges.json"
# App/Dock icon (generate with: swift Tools/iconGen.swift). The menu
# bar uses an SF Symbol directly in SwiftUI — no bundled image.
[ -f Resources/AppIcon.icns ] && cp Resources/AppIcon.icns "${APP}/Contents/Resources/AppIcon.icns"

# Fail before installing a bundle or helper that needs Rosetta on Apple silicon.
ARCH_ARTIFACTS=("${APP}")
for helper in CommandemEmbed CommandemGenerate CommandemTouchID CommandemKeychain; do
  if [ -f ".build/${CONFIG}/${helper}" ]; then
    ARCH_ARTIFACTS+=(".build/${CONFIG}/${helper}")
  fi
done
python3 ../scripts/verify-architectures.py "${ARCH_ARTIFACTS[@]}"

# Licence gate on the finished app: an unlicensed editor package (bundle or
# code) must never ship. Fails the build instead of signing or installing it.
python3 -I ../scripts/check_no_codeedit_languages.py app "${APP}" \
  || { echo "build.sh: the app contains an unlicensed package; refusing to sign or install it." >&2; exit 1; }

# A release app (main binary, Go helper, frameworks, resources) must carry no
# fixture or private data (snapshot fixtures are `#if DEBUG`). Refuses before
# anything is signed or installed.
if [ "${CONFIG}" = "release" ]; then
  ../scripts/check-release-binary-strings.sh "${APP}" \
    || { echo "build.sh: the release binary carries private or fixture strings; refusing." >&2; exit 1; }
fi

# Codesign the ASSEMBLED bundle. `swift build` only linker-signs the
# executable, which leaves the bundle with `Info.plist=not bound` and no sealed
# resources -- an incoherent identity. UNUserNotificationCenter refuses to
# register such an app, so it never appears in Notification settings,
# `requestAuthorization` never prompts, and EVERY notification falls back to the
# `osascript` path -- which macOS attributes to Script Editor, so clicking one
# opens a broken Script Editor document instead of Commandem. Signing the whole
# bundle binds the Info.plist and seals resources. The certificate-backed
# identity is ALSO required for TCC: an ad-hoc designated requirement includes
# the changing code hash, so Accessibility and Screen Recording grants stop
# matching after every rebuild. --deep covers embedded SwiftPM libraries.
SIGNING_IDENTITY="$(commandem_codesign_identity || true)"
if [ -z "${SIGNING_IDENTITY}" ]; then
  SIGNING_IDENTITY="-"
fi

if [ "${SIGNING_IDENTITY}" = "-" ]; then
  if [ "${DO_INSTALL}" = "install" ] && [ -z "${COMMANDEM_ALLOW_ADHOC_SIGNING:-}" ]; then
    echo "build.sh: refusing an ad-hoc install because macOS privacy grants would break on the next rebuild." >&2
    echo "Run ./setup-signing.sh once, or set COMMANDEM_CODESIGN_IDENTITY to an existing identity." >&2
    echo "For an intentionally disposable install only, set COMMANDEM_ALLOW_ADHOC_SIGNING=1." >&2
    exit 1
  fi
  echo "Codesigning ${APP} (ad-hoc; TCC grants will not survive rebuilds)..."
else
  # Do not print the certificate label: Apple development identities commonly
  # contain a person's name. The selector returns the non-identifying hash.
  echo "Codesigning ${APP} (persistent keychain identity)..."
fi
# Bundle Swift back-deployment libraries before signing. A build-host toolchain
# path can mask a missing runtime until the app reaches a Mac without Xcode.
if [ "${CONFIG}" = "release" ]; then
  python3 -I ../scripts/verify-bundle-linkage.py "${APP}" --embed-swift="${SIGNING_IDENTITY}"
fi
codesign --force --deep --timestamp=none --sign "${SIGNING_IDENTITY}" "${APP}" 2>/dev/null \
  || { echo "build.sh: codesign failed; refusing to install an incoherent app bundle." >&2; exit 1; }

RUN_APP="${APP}"
if [ "${DO_INSTALL}" = "install" ]; then
  DEST="/Applications/Commandem.app"
  echo "Installing to ${DEST}..."
  if pgrep -f "Commandem.app/Contents/MacOS/Commandem" >/dev/null 2>&1; then
    # NEVER kill a running instance (this is now the DEFAULT for every install,
    # manual OR the post-commit hook). Shooting the app mid-session to swap
    # bundles reads as a crash, loses window state, and -- with agent sessions
    # committing to this repo -- was taking the user's app down under them. So a
    # build NEVER auto-restarts the app: atomic-swap the bundle instead (APFS
    # keeps the running process's now-unlinked files open, safe), and the
    # PERSISTENT "Relaunch to update" menu banner hands the relaunch to the
    # user, when THEY choose. The ONLY force-replace escape hatch is an explicit
    # COMMANDEM_INSTALL_KILL=1 (named + opt-in, never the default).
    if [ -n "${COMMANDEM_INSTALL_KILL:-}" ]; then
      pkill -f "Commandem.app/Contents/MacOS/Commandem" 2>/dev/null || true
      sleep 1
      rm -rf "${DEST}"
      cp -R "${APP}" "${DEST}"
    else
      OLD="${DEST}.old.$$"
      mv "${DEST}" "${OLD}" 2>/dev/null || true
      cp -R "${APP}" "${DEST}"
      rm -rf "${OLD}"
      osascript -e 'display notification "New build installed. Relaunch Commandem to pick it up." with title "Commandem updated"' 2>/dev/null || true
      echo "Installed ${DEST} (running instance left alive; relaunch from the menu to pick it up)"
    fi
  else
    # No running instance to preserve -- a plain clean replace.
    rm -rf "${DEST}"
    cp -R "${APP}" "${DEST}"
  fi
  RUN_APP="${DEST}"

  # Install the on-device embedding helper next to the commandem binary so the Go
  # core's `apple` embedding provider finds it (it looks beside its own
  # executable and on PATH). ~/go/bin is where `make install` puts commandem.
  HELPER_SRC=".build/${CONFIG}/CommandemEmbed"
  HELPER_DEST="${HOME}/go/bin/commandem-embed"
  if [ -f "${HELPER_SRC}" ]; then
    mkdir -p "${HOME}/go/bin"
    cp "${HELPER_SRC}" "${HELPER_DEST}"
    echo "Installed ${HELPER_DEST} (Apple on-device embeddings for the session graph + code RAG)"
  fi

  # Install the on-device GENERATION helper the same way, so the Go core's
  # `apple` LLM provider finds it beside the commandem binary (the generation
  # analog of commandem-embed; powers `suggest --generate` + cost-first routing).
  GEN_SRC=".build/${CONFIG}/CommandemGenerate"
  GEN_DEST="${HOME}/go/bin/commandem-generate"
  if [ -f "${GEN_SRC}" ]; then
    mkdir -p "${HOME}/go/bin"
    cp "${GEN_SRC}" "${GEN_DEST}"
    echo "Installed ${GEN_DEST} (Apple on-device generation for the apple LLM provider)"
  fi

  # Install the Touch ID / Secure Enclave factor helper (CapBroker phase 136
  # option 2). Unlike the embed/generate helpers, this one MUST be codesigned:
  # Secure Enclave key creation (SecKeyCreateRandomKey with kSecAttrTokenID
  # SecureEnclave) is refused for an unsigned binary (errSecMissingEntitlement).
  # This helper does not own durable TCC grants, so ad-hoc signing remains
  # sufficient for Secure Enclave key creation.
  TID_SRC=".build/${CONFIG}/CommandemTouchID"
  TID_DEST="${HOME}/go/bin/commandem-touchid"
  if [ -f "${TID_SRC}" ]; then
    mkdir -p "${HOME}/go/bin"
    cp "${TID_SRC}" "${TID_DEST}"
    codesign --force --sign - "${TID_DEST}" 2>/dev/null \
      && echo "Installed ${TID_DEST} (Touch ID / Secure Enclave factor for the CapBroker, codesigned)" \
      || echo "Installed ${TID_DEST} (WARNING: codesign failed; Secure Enclave key creation may be refused)"
  fi
fi

echo ""
echo "Built ${APP}"
if [ "${DO_INSTALL}" = "install" ]; then
  echo "Installed /Applications/Commandem.app (durable: survives rebuilds)"
fi
echo "Run:   open ${RUN_APP}"
echo "Quit:  click the menubar star and choose 'Quit' (or pkill Commandem)"
