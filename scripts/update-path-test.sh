#!/usr/bin/env bash
# Prove the Sparkle update chain on this Mac, before anything is published:
# an installed build A updates itself to build B from a feed served on
# 127.0.0.1, and a B signed with a different key is rejected.
#
#   scripts/update-path-test.sh [--app PATH] [--work DIR] [--timeout SECS]
#   scripts/update-path-test.sh --prepare DIR [--throwaway-key] [--app PATH]   (host-safe: packages and signs, launches nothing)
#   scripts/update-path-test.sh --run DIR                                      (launches the app: VM guest only)
#
# HOST REFUSAL: running the app (the default mode and --run) refuses unless
# COMMANDEM_IN_VM=1 (the Tart guest) or the owner sets COMMANDEM_ALLOW_HOST_APP_LAUNCH=1
# (owner directive 2026-11-28: nothing that launches an app runs on the owner's desktop;
# the host launched the throwaway app on 2026-12-02). Use `make update-path-test-vm`.
# --throwaway-key signs the "good" feed with a key file generated in DIR (public half
# derived and written into the packaged apps), because the VM has no login keychain.
#
# Uses a built app (default menubar/.build/Commandem.app; build it first with
# menubar/build.sh release). Never notarizes, uploads or publishes; never
# touches /Applications, the real support directory, the owner's running app
# or the login keychain's keys. Signing of B uses the existing "commandem"
# EdDSA key through make-appcast.sh (a keychain dialog may appear); the
# negative control signs with a throwaway key FILE made in the work dir.
#
# Isolation: both builds get a test bundle id (com.scarcrux.commandem.updatetest),
# so their preferences (SUFeedURL override, Sparkle consent keys) live in a
# separate defaults domain that this script deletes at the end. The app runs
# with a private HOME and COMMANDEM_SUPPORT_DIR. Sparkle relaunches B through
# LaunchServices (no private env), so the script kills B as soon as it sees it.
#
# Feed: the app only accepts an https SUFeedURL in its Info.plist, and a
# self-signed https cert cannot be trusted without changing the login
# keychain's trust settings. So Info.plist keeps an https placeholder and the
# test domain carries a SUFeedURL override (Sparkle prefers user defaults over
# Info.plist) pointing at http://127.0.0.1:PORT (ATS does not apply to IP
# literals). Everything else (EdDSA check, version ordering, archive replace,
# relaunch) is the production path. What this cannot cover: https transport
# and the real download host.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP="${ROOT}/menubar/.build/Commandem.app"
WORK=""
MODE=all
PREPARE_DIR=""
THROWAWAY=0
TIMEOUT=240
ID="com.scarcrux.commandem.updatetest"
BIN="${ROOT}/menubar/.build/artifacts/sparkle/Sparkle/bin"
BN_A=1000001
BN_B=1000002

die() { echo "update-path-test: $*" >&2; exit 1; }
while [ $# -gt 0 ]; do
  case "$1" in
    --app) APP="${2:?}"; shift ;;
    --work) WORK="${2:?}"; shift ;;
    --timeout) TIMEOUT="${2:?}"; shift ;;
    --prepare) MODE=prepare; WORK="${2:?}"; shift ;;
    --run) MODE=run; WORK="${2:?}"; shift ;;
    --throwaway-key) THROWAWAY=1 ;;
    -h|--help) sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
  shift
done
if [ "${MODE}" != prepare ] && [ "${COMMANDEM_IN_VM:-}" != 1 ] && [ "${COMMANDEM_ALLOW_HOST_APP_LAUNCH:-}" != 1 ]; then
  die "REFUSED on the host: this test launches the throwaway app, which can take the owner's desktop. Use: make update-path-test-vm (runs it in the Tart VM). The owner can override with COMMANDEM_ALLOW_HOST_APP_LAUNCH=1."
fi
if [ "${MODE}" != run ]; then
  [ -d "${APP}" ] || die "no app at ${APP}; build it first (menubar/build.sh release)."
  [ -x "${BIN}/sign_update" ] || die "Sparkle tools missing at ${BIN}"
fi
[ -n "${WORK}" ] || WORK="$(mktemp -d /tmp/commandem-update-path.XXXXXX)"
mkdir -p "${WORK}"
WORK="$(cd "${WORK}" && pwd)"
if [ "${MODE}" = run ]; then
  GOODKEY=""; PUB=""
elif [ "${THROWAWAY}" = 1 ]; then
  GOODKEY="${WORK}/good.key"
  python3 -I -c 'import os,base64;print(base64.b64encode(os.urandom(32)).decode())' > "${GOODKEY}"
  chmod 600 "${GOODKEY}"
  PUB="$(python3 -I "${ROOT}/scripts/ed25519_pub.py" "${GOODKEY}")" || die "could not derive the public key"
else
  GOODKEY=""
  PUB="$(tr -d '[:space:]' < "${ROOT}/release/sparkle-public-ed-key")"
fi
PLACEHOLDER_FEED="https://update-path-test.invalid/appcast.xml"
SRVPID=""; APPPID=""

cleanup() {
  [ -z "${SRVPID}" ] || kill "${SRVPID}" 2>/dev/null || true
  pkill -f "${WORK}/install" 2>/dev/null || true
  defaults delete "${ID}" >/dev/null 2>&1 || true
  rm -f "${HOME}/Library/Preferences/${ID}.plist"
}
trap cleanup EXIT

# 1. two packages: ad-hoc signed, same Sparkle key, build numbers A < B.
package() { # build-number out-dir
  COMMANDEM_CODESIGN_IDENTITY=- COMMANDEM_APPCAST_URL="${PLACEHOLDER_FEED}" \
  COMMANDEM_SPARKLE_PUBLIC_KEY="${PUB}" \
    "${ROOT}/scripts/package-app.sh" --allow-adhoc --app "${APP}" --out "$2" \
      --version 0.0.0-updatetest --build-number "$1" >"${WORK}/package-$1.log" 2>&1 \
    || { tail -20 "${WORK}/package-$1.log" >&2; die "package-app failed for build $1"; }
  # Test bundle id (separate defaults domain), then re-seal ad hoc, inside-out.
  local st="$2/stage/Commandem.app" fw
  plutil -replace CFBundleIdentifier -string "${ID}" "${st}/Contents/Info.plist"
  fw="${st}/Contents/Frameworks/Sparkle.framework/Versions/B"
  [ -d "${fw}" ] || fw="$(ls -d "${st}"/Contents/Frameworks/Sparkle.framework/Versions/[A-Z] | head -1)"
  for x in "${fw}"/XPCServices/*.xpc "${fw}/Autoupdate" "${fw}/Updater.app" "${st}/Contents/Frameworks/Sparkle.framework" "${st}/Contents/Helpers/commandem"; do
    [ -e "$x" ] && codesign --force --sign - "$x" >/dev/null 2>&1
  done
  codesign --force --sign - "${st}" >/dev/null 2>&1
  codesign --verify --deep --strict "${st}" || die "re-sealed build $1 does not verify"
  rm -f "$2/stage/Commandem-0.0.0-updatetest-b$1-macos-arm64.zip"
  ditto -c -k --keepParent "${st}" "$2/Commandem-0.0.0-updatetest-b$1-macos-arm64.zip"
}
if [ "${MODE}" = run ]; then
  PORT="$(cat "${WORK}/port")"; PREFIX="http://127.0.0.1:${PORT}/"
else
echo "== packaging A (build ${BN_A}) and B (build ${BN_B})"
package "${BN_A}" "${WORK}/pkgA"
package "${BN_B}" "${WORK}/pkgB"
ZIP_B="$(ls "${WORK}"/pkgB/Commandem-*-b${BN_B}-*.zip)"

PORT="$(python3 -c 'import socket;s=socket.socket();s.bind(("127.0.0.1",0));print(s.getsockname()[1])')"
PREFIX="http://127.0.0.1:${PORT}/"
echo "${PORT}" > "${WORK}/port"

# 2. appcast for B only, signed by the real Commandem key (Keychain).
mkdir -p "${WORK}/feed-good"
cp "${ZIP_B}" "${WORK}/feed-good/"
echo "== generating appcast (signs with ${GOODKEY:-the keychain account 'commandem'})"
"${ROOT}/scripts/make-appcast.sh" --archives "${WORK}/feed-good" --download-url-prefix "${PREFIX}good/" ${GOODKEY:+--ed-key-file "${GOODKEY}"} >"${WORK}/appcast.log" 2>&1 \
  || { cat "${WORK}/appcast.log" >&2; die "make-appcast failed"; }
SIG="$(sed -n 's/.*sparkle:edSignature="\([^"]*\)".*/\1/p' "${WORK}/feed-good/appcast.xml" | head -1)"
[ -n "${SIG}" ] || SIG="$(sed -n 's|.*<sparkle:edSignature>\(.*\)</sparkle:edSignature>.*|\1|p' "${WORK}/feed-good/appcast.xml" | head -1)"
[ -n "${SIG}" ] || die "no edSignature in generated appcast"

# 3. negative feed: same archive and appcast, signature from a throwaway key.
mkdir -p "${WORK}/feed-bad"
cp "${ZIP_B}" "${WORK}/feed-bad/"
python3 -c 'import os,base64;print(base64.b64encode(os.urandom(32)).decode())' > "${WORK}/throwaway.key"
chmod 600 "${WORK}/throwaway.key"
BADSIG="$("${BIN}/sign_update" --ed-key-file "${WORK}/throwaway.key" -p "${ZIP_B}")"
[ -n "${BADSIG}" ] && [ "${BADSIG}" != "${SIG}" ] || die "throwaway signature not produced or equals the real one"
sed -e "s|${SIG}|${BADSIG}|" -e "s|/good/|/bad/|g" "${WORK}/feed-good/appcast.xml" > "${WORK}/feed-bad/appcast.xml"
grep -q "${BADSIG}" "${WORK}/feed-bad/appcast.xml" || die "could not build the negative appcast"
fi
if [ "${MODE}" = prepare ]; then
  echo "prepared: ${WORK} (apps, signed feeds, port ${PORT}); nothing was launched"
  exit 0
fi
mkdir -p "${WORK}/serve"
ln -sfn "${WORK}/feed-good" "${WORK}/serve/good"
ln -sfn "${WORK}/feed-bad" "${WORK}/serve/bad"
python3 -I -m http.server "${PORT}" --bind 127.0.0.1 -d "${WORK}/serve" >"${WORK}/server.log" 2>&1 &
SRVPID=$!

# 4. run an installed A against a feed; wait for the outcome.
version_of() { /usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$1/Contents/Info.plist"; }
run_case() { # name feed-subdir  -> sets RESULT_VERSION
  local name="$1" dir="$2" inst="${WORK}/install-$1" home="${WORK}/home-$1"
  rm -rf "${inst}" "${home}"; mkdir -p "${inst}" "${home}/support"
  ditto "${WORK}/pkgA/stage/Commandem.app" "${inst}/Commandem.app"
  defaults delete "${ID}" >/dev/null 2>&1 || true
  defaults write "${ID}" SUFeedURL -string "${PREFIX}${dir}/appcast.xml"
  defaults write "${ID}" SUEnableAutomaticChecks -bool true
  defaults write "${ID}" SUAutomaticallyUpdate -bool true
  defaults write "${ID}" SUSendProfileInfo -bool false
  echo "== case ${name}: installed A=$(version_of "${inst}/Commandem.app"), feed ${PREFIX}${dir}/appcast.xml"
  if [ "${COMMANDEM_IN_VM:-}" = 1 ]; then
    # Guest: start the app in the logged-in GUI session (launchctl asuser), as the other guest gates do.
    rm -f "${WORK}/app.pid"
    {
      echo '#!/bin/sh'
      echo "export HOME='${home}' COMMANDEM_HOME='${home}/support' COMMANDEM_SUPPORT_DIR='${home}/support'"
      echo "'${inst}/Commandem.app/Contents/MacOS/Commandem' > '${WORK}/app-${name}.log' 2>&1 &"
      echo "echo \$! > '${WORK}/app.pid'"
      echo "wait \$!"
    } > "${WORK}/wrap-${name}.sh"; chmod +x "${WORK}/wrap-${name}.sh"
    sudo -n launchctl asuser "$(id -u)" sudo -n -u "$(id -un)" -H "${WORK}/wrap-${name}.sh" &
    for _ in $(seq 1 50); do [ -s "${WORK}/app.pid" ] && break; sleep 0.2; done
    APPPID="$(cat "${WORK}/app.pid" 2>/dev/null || true)"
    [ -n "${APPPID}" ] || die "the app wrapper never started in the guest GUI session"
  else
    HOME="${home}" COMMANDEM_HOME="${home}/support" COMMANDEM_SUPPORT_DIR="${home}/support" \
      "${inst}/Commandem.app/Contents/MacOS/Commandem" >"${WORK}/app-${name}.log" 2>&1 &
    APPPID=$!
  fi
  # Sparkle's automatic mode downloads and verifies in the background, then
  # installs when the app quits. Wait until the archive was fetched, give the
  # verification a few seconds, quit A the way a user would (SIGTERM), then
  # wait for the installer to finish (or not) and read the installed version.
  local waited=0
  while [ "${waited}" -lt "${TIMEOUT}" ]; do
    grep -q "GET /${dir}/.*\.zip" "${WORK}/server.log" && break
    sleep 2; waited=$((waited + 2))
  done
  sleep 20
  kill "${APPPID}" 2>/dev/null || true
  waited=0
  while [ "${waited}" -lt 60 ]; do
    [ "$(version_of "${inst}/Commandem.app")" = "${BN_B}" ] && break
    sleep 2; waited=$((waited + 2))
  done
  RESULT_VERSION="$(version_of "${inst}/Commandem.app")"
  sleep 3
  # Kill the relaunched B (it was started by Sparkle without the private env).
  pkill -f "${inst}/Commandem.app/Contents/MacOS/Commandem" 2>/dev/null || true
  sleep 1
  pkill -9 -f "${inst}/Commandem.app/Contents" 2>/dev/null || true
  grep -ai "sparkle\|signature\|update" "${WORK}/app-${name}.log" | head -8 || true
  echo "   server saw: $(grep -o "GET /${dir}/[^ ]*" "${WORK}/server.log" | sort | uniq -c | tr '\n' ';')"
}

FAIL=0
run_case good good
if [ "${RESULT_VERSION}" = "${BN_B}" ]; then echo "PASS  positive: A (${BN_A}) updated itself to B (${RESULT_VERSION}) from the signed feed"
else echo "FAIL  positive: installed build is ${RESULT_VERSION}, expected ${BN_B}"; FAIL=1; fi

run_case bad bad
# Control validity: the bad archive must actually have been fetched, or the
# "rejection" could just be a feed that never reached the updater.
grep -q "GET /bad/.*\.zip" "${WORK}/server.log" || { echo "FAIL  negative: the throwaway-signed archive was never downloaded, so the control proves nothing"; FAIL=1; }
if [ "${RESULT_VERSION}" = "${BN_A}" ]; then echo "PASS  negative: B signed with another key was NOT installed (still ${RESULT_VERSION})"
else echo "FAIL  negative: installed build is ${RESULT_VERSION}; a wrongly signed update was accepted"; FAIL=1; fi
echo "logs and artifacts: ${WORK}"
exit "${FAIL}"
