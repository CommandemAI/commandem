#!/usr/bin/env bash
# Sign a local debug binary with the persistent keychain identity and report it.
#
# Why: the Screen Recording (TCC) grant is keyed to the code requirement. An
# ad-hoc signature embeds a changing hash, so the grant stops matching on the
# next rebuild and live captures come out INCOMPLETE. A "Developer ID
# Application" signature has a stable requirement (identifier + team), so one
# grant survives rebuilds. Selection order lives in menubar/signing-identity.sh
# (Developer ID first). This script only signs, reports the authority it
# actually got, and FAILS if a Developer ID was in the keychain but the result
# was signed with something else. It never touches keychain contents.
#
# Usage: scripts/sign-debug.sh <binary> [identifier]
set -uo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN="${1:?usage: sign-debug.sh <binary> [identifier]}"
IDENT="${2:-com.scarcrux.commandem.menubar.debug}"
# shellcheck source=/dev/null
source "${ROOT}/menubar/signing-identity.sh"

LIST="$(/usr/bin/security find-identity -v -p codesigning 2>/dev/null || true)"
DEVID_AVAILABLE=0
printf '%s\n' "${LIST}" | grep -q '"Developer ID Application:' && DEVID_AVAILABLE=1

IDENTITY="$(commandem_codesign_identity || true)"
if [ -z "${IDENTITY}" ] || [ "${IDENTITY}" = "-" ]; then
  IDENTITY="-"
  echo "sign-debug: NOTE no persistent identity selected; signing ad-hoc. A Screen Recording grant will NOT survive the next rebuild (run menubar/setup-signing.sh once)." >&2
fi

/usr/bin/codesign --force --timestamp=none --sign "${IDENTITY}" --identifier "${IDENT}" "${BIN}" >/dev/null 2>&1 \
  || { echo "sign-debug: codesign failed for ${BIN}" >&2; exit 1; }

AUTH="$(/usr/bin/codesign -dvv "${BIN}" 2>&1 | sed -n 's/^Authority=//p' | head -1)"
[ -n "${AUTH}" ] || AUTH="ad-hoc"
echo "sign-debug: ${BIN} signed with: ${AUTH}"

if [ "${DEVID_AVAILABLE}" = 1 ] && [ "${AUTH#Developer ID Application:}" = "${AUTH}" ]; then
  echo "sign-debug: FAIL a Developer ID Application identity is in the keychain but the binary was signed with '${AUTH}' (check COMMANDEM_CODESIGN_IDENTITY)." >&2
  exit 1
fi
[ "${DEVID_AVAILABLE}" = 1 ] || echo "sign-debug: NOTE no Developer ID Application identity in this keychain; fallback identity used." >&2
