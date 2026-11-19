#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
source ./signing-identity.sh

fixture=$'  1) DEVHASH "Apple Development: Redacted (TEAM)"\n  2) LOCALHASH "Commandem Local Development"\n  3) DISTHASH "Developer ID Application: Redacted (TEAM)"\n     3 valid identities found'
got="$(printf '%s\n' "${fixture}" | commandem_select_codesign_identity)"
[ "${got}" = "DISTHASH" ] || { echo "expected Developer ID Application identity, got ${got}" >&2; exit 1; }

fixture=$'  1) DEVHASH "Apple Development: Redacted (TEAM)"\n  2) LOCALHASH "Commandem Local Development"'
got="$(printf '%s\n' "${fixture}" | commandem_select_codesign_identity)"
[ "${got}" = "LOCALHASH" ] || { echo "expected repository-local identity, got ${got}" >&2; exit 1; }

fixture=$'  1) DEVHASH "Apple Development: Redacted (TEAM)"'
got="$(printf '%s\n' "${fixture}" | commandem_select_codesign_identity)"
[ "${got}" = "DEVHASH" ] || { echo "expected development fallback, got ${got}" >&2; exit 1; }

fixture=$'  1) OTHERHASH "Unrelated Identity"'
if printf '%s\n' "${fixture}" | commandem_select_codesign_identity >/dev/null; then
  echo "an unrelated identity must not be selected" >&2
  exit 1
fi

got="$(COMMANDEM_CODESIGN_IDENTITY=EXPLICIT commandem_codesign_identity)"
[ "${got}" = "EXPLICIT" ] || { echo "explicit identity override lost" >&2; exit 1; }

# sign-debug.sh must refuse an identity whose requirement embeds a cdhash (an
# ad-hoc "-" override), because that grant would not persist. Seen red here.
tmpbin="$(mktemp /tmp/commandem-signdebug.XXXXXX)"
cp /bin/echo "${tmpbin}"
if COMMANDEM_CODESIGN_IDENTITY=- ./sign-debug.sh "${tmpbin}" >/dev/null 2>&1; then
  rm -f "${tmpbin}"
  echo "sign-debug.sh accepted an ad-hoc identity" >&2
  exit 1
fi
rm -f "${tmpbin}"

echo "signing identity selection: PASS"
