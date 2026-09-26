#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
source ./signing-identity.sh

fixture=$'  1) DEVHASH "Apple Development: Redacted (TEAM)"\n  2) LOCALHASH "Commandem Local Development"\n  3) DISTHASH "Developer ID Application: Redacted (TEAM)"\n     3 valid identities found'
got="$(printf '%s\n' "${fixture}" | commandem_select_codesign_identity)"
[ "${got}" = "LOCALHASH" ] || { echo "expected repository-local identity, got ${got}" >&2; exit 1; }

fixture=$'  1) DISTHASH "Developer ID Application: Redacted (TEAM)"\n  2) DEVHASH "Apple Development: Redacted (TEAM)"'
got="$(printf '%s\n' "${fixture}" | commandem_select_codesign_identity)"
[ "${got}" = "DEVHASH" ] || { echo "expected development identity, got ${got}" >&2; exit 1; }

fixture=$'  1) DISTHASH "Developer ID Application: Redacted (TEAM)"'
got="$(printf '%s\n' "${fixture}" | commandem_select_codesign_identity)"
[ "${got}" = "DISTHASH" ] || { echo "expected distribution fallback, got ${got}" >&2; exit 1; }

fixture=$'  1) OTHERHASH "Unrelated Identity"'
if printf '%s\n' "${fixture}" | commandem_select_codesign_identity >/dev/null; then
  echo "an unrelated identity must not be selected" >&2
  exit 1
fi

got="$(COMMANDEM_CODESIGN_IDENTITY=EXPLICIT commandem_codesign_identity)"
[ "${got}" = "EXPLICIT" ] || { echo "explicit identity override lost" >&2; exit 1; }

echo "signing identity selection: PASS"
