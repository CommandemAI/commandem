#!/usr/bin/env bash
# Check: a debug binary is signed with the Developer ID when one is available,
# and the helper fails when it is available but not used. Skips (exit 0, loud)
# on a machine with no Developer ID, where there is nothing to prove.
set -uo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HELPER="${ROOT}/scripts/sign-debug.sh"
fail() { echo "sign-debug-test: FAIL $*" >&2; exit 1; }
[ -x "${HELPER}" ] || fail "missing ${HELPER}"
/usr/bin/security find-identity -v -p codesigning 2>/dev/null | grep -q '"Developer ID Application:' \
  || { echo "sign-debug-test: SKIP no Developer ID Application identity on this machine"; exit 0; }
T="$(mktemp -d /tmp/sign-debug-test.XXXXXX)"; trap 'rm -rf "${T}"' EXIT
cp /usr/bin/true "${T}/bin"
out="$("${HELPER}" "${T}/bin" 2>&1)" || fail "default run failed: ${out}"
echo "${out}"
case "${out}" in *"signed with: Developer ID Application:"*) ;; *) fail "not signed with Developer ID";; esac
# Control: forcing ad-hoc while a Developer ID exists must be refused.
cp /usr/bin/true "${T}/bin2"
if COMMANDEM_CODESIGN_IDENTITY=- "${HELPER}" "${T}/bin2" >/dev/null 2>&1; then
  fail "ad-hoc signing with a Developer ID available was not refused"
fi
echo "sign-debug-test: PASS"
