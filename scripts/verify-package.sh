#!/usr/bin/env bash
# Verify a packaged Commandem.app is shaped for notarization. Read-only: it
# never signs, uploads or contacts Apple (spctl evaluates locally).
#
#   scripts/verify-package.sh [--app PATH] [--allow-adhoc]
#
# Default app: menubar/.build/package/stage/Commandem.app (what package-app.sh
# writes). Every check prints PASS or FAIL; the exit code is non-zero if any
# FAIL. An ad-hoc signature is refused unless --allow-adhoc, and is then
# reported loudly: it can never be notarized.
#
# Checks: embedded CLI at Contents/Helpers/commandem (executable, arm64, runs);
# hardened runtime flag on the app, the CLI and Sparkle; Developer ID authority
# and secure timestamp; one Team ID across all signed code; entitlements within
# the allowlist (no debug or library-validation exceptions); Sparkle feed keys
# and an integer build number; license guard; codesign --verify --deep
# --strict; spctl result recorded (rejection is expected before notarization).
set -uo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
APP="${ROOT}/menubar/.build/package/stage/Commandem.app"
ALLOW_ADHOC=0
LIPO="${COMMANDEM_VERIFY_LIPO:-lipo}"
FAILS=0

while [ $# -gt 0 ]; do
  case "$1" in
    --app) APP="${2:?--app needs a path}"; shift ;;
    --allow-adhoc) ALLOW_ADHOC=1 ;;
    -h|--help) sed -n '2,/^set -uo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "verify-package: unknown argument: $1" >&2; exit 2 ;;
  esac
  shift
done

pass() { echo "PASS  $*"; }
fail() { echo "FAIL  $*"; FAILS=$((FAILS + 1)); }
[ -d "${APP}" ] || { echo "verify-package: no app at ${APP}" >&2; exit 2; }

HELPER="${APP}/Contents/Helpers/commandem"
FW="${APP}/Contents/Frameworks/Sparkle.framework"
PLIST="${APP}/Contents/Info.plist"

# 1. embedded CLI
if [ -f "${HELPER}" ] && [ -x "${HELPER}" ]; then
  pass "embedded CLI exists and is executable: Contents/Helpers/commandem"
  archs="$("${LIPO}" -archs "${HELPER}" 2>/dev/null || true)"
  case " ${archs} " in *" arm64 "*) pass "embedded CLI has arm64 (${archs})" ;; *) fail "embedded CLI lacks arm64 (${archs:-unreadable})" ;; esac
  if "${HELPER}" --version >/dev/null 2>&1 || "${HELPER}" version >/dev/null 2>&1; then pass "embedded CLI runs"; else fail "embedded CLI does not run"; fi
else
  fail "embedded CLI missing or not executable: Contents/Helpers/commandem"
fi

# 2. signature details per code object
details() { codesign -dv --verbose=4 "$1" 2>&1; }
APP_D="$(details "${APP}")"
for target in "${APP}" "${HELPER}" "${FW}"; do
  [ -e "${target}" ] || continue
  d="$(details "${target}")"
  rel="${target#"${APP}"/}"; [ "${target}" != "${APP}" ] || rel="(app bundle)"
  if printf '%s\n' "${d}" | grep -E '^CodeDirectory .*flags=0x[0-9a-f]+\(' | grep -q 'runtime'; then
    pass "hardened runtime on ${rel}"
  else
    fail "hardened runtime flag missing on ${rel}"
  fi
done
if printf '%s\n' "${APP_D}" | grep -q '^Authority=Developer ID Application:'; then
  pass "signed by a Developer ID Application identity"
  printf '%s\n' "${APP_D}" | grep -q '^Timestamp=' && pass "secure timestamp present" || fail "no secure timestamp (notarization requires one)"
  team="$(printf '%s\n' "${APP_D}" | sed -n 's/^TeamIdentifier=//p')"
  for target in "${HELPER}" "${FW}"; do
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
[ -n "${key}" ] && pass "SUPublicEDKey present" || fail "SUPublicEDKey missing"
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

# 6. seal + Gatekeeper
if codesign --verify --deep --strict "${APP}" 2>/tmp/verify-package.$$.err; then pass "codesign --verify --deep --strict"; else fail "codesign verify: $(head -1 /tmp/verify-package.$$.err)"; fi
rm -f /tmp/verify-package.$$.err
sp="$(/usr/sbin/spctl -a -vv -t exec "${APP}" 2>&1 | tr '\n' ' ')"
echo "INFO  spctl (rejection expected before notarization): ${sp}"

if [ "${FAILS}" = 0 ]; then echo "verify-package: OK"; exit 0; fi
echo "verify-package: ${FAILS} check(s) FAILED" >&2
exit 1
