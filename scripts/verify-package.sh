#!/usr/bin/env bash
# Verify a packaged Commandem.app is shaped for notarization. Read-only: it
# never signs, uploads or contacts Apple (spctl evaluates locally).
#
#   scripts/verify-package.sh --zip PATH            # release check (default mode)
#   scripts/verify-package.sh --pre-notarization [--app PATH] [--allow-adhoc] [--require-universal]
#
# Two modes. RELEASE (default) is the post-notarize gate: it unzips the zip
# that will ship (--zip) into a temp dir and checks that app, and it FAILS
# unless `xcrun stapler validate` passes and `spctl -a -vv -t exec` accepts
# it as Notarized Developer ID. --pre-notarization is the dry-run mode for
# the stage before notarizing: it takes --app (or --zip) and records the
# stapler and spctl results as INFO instead of failing. In both modes the
# feed URL must equal the configured release feed (COMMANDEM_APPCAST_URL, else
# the GitHub Releases appcast) and the public key must equal the committed
# release/sparkle-public-ed-key. A sibling <zip>.sha256, if present, must match
# the zip (release mode requires it). The release app executable must have
# arm64 and x86_64 slices. For an RC stage, pass --require-universal to apply
# the same check while retaining support for arm64-only tester stages.
#
# Default app: menubar/.build/package/stage/Commandem.app (what package-app.sh
# writes). Every check prints PASS or FAIL; the exit code is non-zero if any
# FAIL. An ad-hoc signature is refused unless --allow-adhoc, and is then
# reported loudly: it can never be notarized.
#
# Checks: embedded CLI at Contents/Helpers/commandem (executable, arm64, runs);
# embedded Contents/Helpers/commandem-server (executable, arm64, -h says PREVIEW);
# hardened runtime and secure timestamp on every Mach-O slice; Developer ID authority; one Team ID across all signed code; entitlements within
# the allowlist (no debug or library-validation exceptions); Sparkle feed keys
# and an integer build number; license guard; codesign --verify --deep
# --strict; spctl result recorded (rejection is expected before notarization).
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP="${ROOT}/menubar/.build/package/stage/Commandem.app"
ALLOW_ADHOC=0
PRE=0
ZIP=""
APP_GIVEN=0
STAPLER="${COMMANDEM_VERIFY_STAPLER:-xcrun stapler}"
SPCTL="${COMMANDEM_VERIFY_SPCTL:-/usr/sbin/spctl}"
KEYFILE="${COMMANDEM_VERIFY_KEYFILE:-${ROOT}/release/sparkle-public-ed-key}"
EXPECT_FEED="${COMMANDEM_APPCAST_URL:-https://github.com/CommandemAI/commandem/releases/latest/download/appcast.xml}"
LIPO="${COMMANDEM_VERIFY_LIPO:-lipo}"
FAILS=0

REQUIRE_UNIVERSAL=0
while [ $# -gt 0 ]; do
  case "$1" in
    --app) APP="${2:?--app needs a path}"; APP_GIVEN=1; shift ;;
    --zip) ZIP="${2:?--zip needs a path}"; shift ;;
    --pre-notarization) PRE=1 ;;
    --require-universal) REQUIRE_UNIVERSAL=1 ;;
    --allow-adhoc) ALLOW_ADHOC=1 ;;
    -h|--help) sed -n '2,/^set -uo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "verify-package: unknown argument: $1" >&2; exit 2 ;;
  esac
  shift
done

pass() { echo "PASS  $*"; }
fail() { echo "FAIL  $*"; FAILS=$((FAILS + 1)); }
TMPD="$(mktemp -d "${TMPDIR:-/tmp}/verify-package.XXXXXX")"
trap 'rm -rf "${TMPD}"' EXIT
if [ -n "${ZIP}" ]; then
  [ -f "${ZIP}" ] || { echo "verify-package: no zip at ${ZIP}" >&2; exit 2; }
  if [ -f "${ZIP}.sha256" ]; then
    want="$(awk '{print $1; exit}' "${ZIP}.sha256")"
    got="$(shasum -a 256 "${ZIP}" | awk '{print $1}')"
    [ "${want}" = "${got}" ] && pass "zip matches its .sha256" || fail "zip SHA-256 differs from ${ZIP##*/}.sha256 (${got} vs ${want})"
  elif [ "${PRE}" = 0 ]; then
    fail "no ${ZIP##*/}.sha256 beside the zip"
  fi
  /usr/bin/ditto -x -k "${ZIP}" "${TMPD}/unzipped" 2>"${TMPD}/ditto.err" || { echo "verify-package: cannot unzip ${ZIP}: $(head -1 "${TMPD}/ditto.err")" >&2; exit 2; }
  APP="${TMPD}/unzipped/Commandem.app"
  pass "checking the app inside the zip: ${ZIP##*/}"
elif [ "${PRE}" = 0 ]; then
  fail "release mode verifies the zip that ships: pass --zip PATH (or --pre-notarization for a stage app)"
fi
[ -d "${APP}" ] || { echo "verify-package: no app at ${APP}" >&2; exit 2; }

HELPER="${APP}/Contents/Helpers/commandem"
SERVER="${APP}/Contents/Helpers/commandem-server"
FW="${APP}/Contents/Frameworks/Sparkle.framework"
PLIST="${APP}/Contents/Info.plist"

# The release app itself must run on both architectures, independently of its helpers.
if [ "${PRE}" = 0 ] || [ "${REQUIRE_UNIVERSAL}" = 1 ]; then
  app_executable="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleExecutable' "${PLIST}" 2>/dev/null || true)"
  case "${app_executable}" in
    ""|.|..|*/*) fail "CFBundleExecutable must name a file in Contents/MacOS" ;;
    *)
      app_binary="${APP}/Contents/MacOS/${app_executable}"
      if [ -f "${app_binary}" ] && [ -x "${app_binary}" ]; then
        if app_archs="$("${LIPO}" -archs "${app_binary}" 2>/dev/null)"; then
          case " ${app_archs} " in
            *" arm64 x86_64 "*|*" x86_64 arm64 "*)
              pass "app executable is universal (${app_archs})" ;;
            *) fail "app executable must contain arm64 and x86_64 (${app_archs:-unreadable})" ;;
          esac
        else
          fail "app executable architectures could not be read"
        fi
      else
        fail "app executable missing or not executable: Contents/MacOS/${app_executable}"
      fi
      ;;
  esac
fi

# 1. embedded CLI
if [ -f "${HELPER}" ] && [ -x "${HELPER}" ]; then
  pass "embedded CLI exists and is executable: Contents/Helpers/commandem"
  archs="$("${LIPO}" -archs "${HELPER}" 2>/dev/null || true)"
  case " ${archs} " in *" arm64 "*) pass "embedded CLI has arm64 (${archs})" ;; *) fail "embedded CLI lacks arm64 (${archs:-unreadable})" ;; esac
  if "${HELPER}" --version >/dev/null 2>&1 || "${HELPER}" version >/dev/null 2>&1; then pass "embedded CLI runs"; else fail "embedded CLI does not run"; fi
else
  fail "embedded CLI missing or not executable: Contents/Helpers/commandem"
fi

# 1b. embedded commandem-server: the loopback-only PREVIEW, labeled as such
if [ -f "${SERVER}" ] && [ -x "${SERVER}" ]; then
  pass "embedded server exists and is executable: Contents/Helpers/commandem-server"
  sarchs="$("${LIPO}" -archs "${SERVER}" 2>/dev/null || true)"
  case " ${sarchs} " in *" arm64 "*) pass "embedded server has arm64 (${sarchs})" ;; *) fail "embedded server lacks arm64 (${sarchs:-unreadable})" ;; esac
  # Capture first, then grep: `-h | grep -q` under pipefail fails on SIGPIPE when the
  # server is still writing after the match, so a correct package read as a failure.
  server_help="$("${SERVER}" -h 2>&1 || true)"
  case "${server_help}" in *PREVIEW*) server_preview=1 ;; *) server_preview=0 ;; esac
  if [ "${server_preview}" = 1 ]; then pass "embedded server -h says PREVIEW"; else fail "embedded server -h does not say PREVIEW"; fi
else
  fail "embedded server missing or not executable: Contents/Helpers/commandem-server"
fi

# 2. signature details per code object
details() { codesign -dv --verbose=4 "$1" 2>&1; }
APP_D="$(details "${APP}")"
audit_flags=()
if [ "${ALLOW_ADHOC}" = 1 ]; then audit_flags+=(--allow-adhoc); fi
python3 -I "${ROOT}/scripts/bundle-signatures.py" verify "${APP}" ${audit_flags[@]+"${audit_flags[@]}"} || FAILS=$((FAILS + 1))
if printf '%s\n' "${APP_D}" | grep -q '^Authority=Developer ID Application:'; then
  pass "signed by a Developer ID Application identity"
  printf '%s\n' "${APP_D}" | grep -q '^Timestamp=' && pass "secure timestamp present" || fail "no secure timestamp (notarization requires one)"
  team="$(printf '%s\n' "${APP_D}" | sed -n 's/^TeamIdentifier=//p')"
  for target in "${HELPER}" "${SERVER}" "${FW}"; do
    [ -e "${target}" ] || continue
    t="$(details "${target}" | sed -n 's/^TeamIdentifier=//p')"
    [ "${t}" = "${team}" ] && pass "same Team ID on ${target#"${APP}"/}" || fail "Team ID differs on ${target#"${APP}"/} (${t} vs ${team})"
  done
elif [ "${ALLOW_ADHOC}" = 1 ]; then
  echo "WARN  ************************************************************"
  echo "WARN  AD-HOC SIGNATURE: this app can NOT be notarized or distributed."
  echo "WARN  ************************************************************"
else
  fail "no Developer ID Application authority (ad-hoc or other identity); pass --allow-adhoc only for local checks"
fi

# 3. entitlements: allowlist only
ents="$(codesign -d --entitlements - --xml "${APP}" 2>/dev/null || true)"
bad=0
for key in $(printf '%s\n' "${ents}" | grep -o '<key>[^<]*</key>' | sed 's/<[^>]*>//g'); do
  case "${key}" in
    com.apple.security.device.audio-input|com.apple.security.automation.apple-events) ;;
    *) fail "entitlement outside the allowlist: ${key}"; bad=1 ;;
  esac
done
[ "${bad}" = 0 ] && pass "entitlements within the allowlist"

# 4. update channel + build number
feed="$(/usr/libexec/PlistBuddy -c 'Print :SUFeedURL' "${PLIST}" 2>/dev/null || true)"
key="$(/usr/libexec/PlistBuddy -c 'Print :SUPublicEDKey' "${PLIST}" 2>/dev/null || true)"
case "${feed}" in https://?*) pass "SUFeedURL is https" ;; *) fail "SUFeedURL missing or not https" ;; esac
[ "${feed}" = "${EXPECT_FEED}" ] && pass "SUFeedURL is the configured release feed" || fail "SUFeedURL is not the configured release feed (got '${feed}', want '${EXPECT_FEED}')"
[ -n "${key}" ] && pass "SUPublicEDKey present" || fail "SUPublicEDKey missing"
expect_key="$(tr -d '[:space:]' < "${KEYFILE}" 2>/dev/null || true)"
if [ -z "${expect_key}" ]; then fail "committed Sparkle public key missing or empty: ${KEYFILE}"
elif [ "${key}" = "${expect_key}" ]; then pass "SUPublicEDKey matches the committed Sparkle public key"
else fail "SUPublicEDKey does not match the committed Sparkle public key"; fi
bn="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "${PLIST}" 2>/dev/null || true)"
case "${bn}" in ''|*[!0-9]*|0|0[0-9]*) fail "CFBundleVersion must be a positive integer (got '${bn}')" ;; *) pass "CFBundleVersion ${bn}" ;; esac

# 5. license guard
if [ "${COMMANDEM_VERIFY_SKIP_LICENSE:-}" = 1 ]; then
  echo "SKIP  license guard (COMMANDEM_VERIFY_SKIP_LICENSE=1, fixtures only)"
elif python3 -I "${ROOT}/scripts/check_no_codeedit_languages.py" app "${APP}" >/dev/null 2>&1; then
  pass "license guard: no unlicensed package in the app"
else
  fail "license guard rejected the app"
fi

# 5b. license and notice files shipped in the bundle
if [ "${COMMANDEM_VERIFY_SKIP_LICENSE:-}" = 1 ]; then
  echo "SKIP  bundled notices (COMMANDEM_VERIFY_SKIP_LICENSE=1, fixtures only)"
elif nmsg="$("${ROOT}/scripts/check-bundle-notices.sh" "${APP}" 2>&1 >/dev/null)"; then
  pass "bundled license and notice files present"
else
  fail "bundled notices: $(echo "${nmsg}" | tr '\n' ' ')"
fi

# 6. seal + Gatekeeper
if codesign --verify --deep --strict "${APP}" 2>/tmp/verify-package.$$.err; then pass "codesign --verify --deep --strict"; else fail "codesign verify: $(head -1 /tmp/verify-package.$$.err)"; fi
rm -f /tmp/verify-package.$$.err
read -r -a STAPLER_CMD <<<"${STAPLER}"
st="$("${STAPLER_CMD[@]}" validate "${APP}" 2>&1)"; st_rc=$?
sp="$("${SPCTL}" -a -vv -t exec "${APP}" 2>&1)"; sp_rc=$?
sp="$(printf '%s' "${sp}" | tr '\n' ' ')"
if [ "${PRE}" = 1 ]; then
  echo "INFO  stapler validate (failure expected before notarization, rc=${st_rc})"
  echo "INFO  spctl (rejection expected before notarization): ${sp}"
else
  [ "${st_rc}" = 0 ] && pass "stapler validate: ticket stapled" || fail "stapler validate failed (not notarized and stapled): $(printf '%s' "${st}" | tail -1)"
  if [ "${sp_rc}" = 0 ] && printf '%s' "${sp}" | grep -q 'accepted' && printf '%s' "${sp}" | grep -q 'Notarized Developer ID'; then
    pass "spctl accepts the app as Notarized Developer ID"
  else
    fail "spctl does not accept the app as Notarized Developer ID: ${sp}"
  fi
fi

if [ "${FAILS}" = 0 ]; then echo "verify-package: OK"; exit 0; fi
echo "verify-package: ${FAILS} check(s) FAILED" >&2
exit 1
