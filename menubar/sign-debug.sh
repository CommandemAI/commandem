#!/usr/bin/env bash
# sign-debug.sh BINARY [IDENTIFIER]
#
# Signs a local debug or live-harness binary so the macOS Screen Recording
# grant (TCC) survives rebuilds. TCC keys a grant to the code's designated
# requirement. An ad-hoc signature embeds a changing content hash, so a grant
# made against one build never matches the next. A Developer ID signature has
# a designated requirement of identifier + Apple anchor + team id, which is
# identical across rebuilds.
#
# Identity choice is menubar/signing-identity.sh (Developer ID Application
# first, then the repo-local identity, then Apple Development). This script
# only reads the keychain; it never creates or changes a certificate.
#
# Exit codes: 0 signed with a persistent identity, 3 signed ad-hoc (loud note,
# grant will NOT persist), 1 signing failed. Callers that need a persistent
# grant (make your-day) treat 3 as a hard stop unless
# COMMANDEM_ALLOW_ADHOC_SIGNING=1.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
bin="${1:?usage: sign-debug.sh BINARY [IDENTIFIER]}"
ident_id="${2:-com.scarcrux.commandem.menubar.debug}"
# shellcheck source=signing-identity.sh
source "${here}/signing-identity.sh"

identity="$(commandem_codesign_identity || true)"
if [ -z "${identity}" ]; then
  echo "commandem: NOTE no persistent signing identity found; signing ${bin##*/} ad-hoc." >&2
  echo "commandem: NOTE the Screen Recording grant will NOT survive the next rebuild." >&2
  echo "commandem: NOTE install the Developer ID Application certificate, or run menubar/setup-signing.sh." >&2
  /usr/bin/codesign --force --timestamp=none --sign - --identifier "${ident_id}" "${bin}" >/dev/null 2>&1 \
    || { echo "sign-debug.sh: ad-hoc codesign failed" >&2; exit 1; }
  exit 3
fi

/usr/bin/codesign --force --timestamp=none --sign "${identity}" --identifier "${ident_id}" "${bin}" >/dev/null 2>&1 \
  || { echo "sign-debug.sh: codesign with the persistent identity failed" >&2; exit 1; }

# Report the stable requirement without printing a certificate common name.
requirement="$(/usr/bin/codesign -d -r- "${bin}" 2>&1 | sed -n "s/^[# ]*designated => //p")"
case "${requirement}" in
  *cdhash*) echo "sign-debug.sh: designated requirement still embeds a cdhash; grants will not persist" >&2; exit 1 ;;
esac
echo "commandem: debug binary signed with a persistent identity (${ident_id})."
echo "commandem: requirement: ${requirement}"
