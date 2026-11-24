#!/usr/bin/env bash
# Submit the standalone release ZIP to Apple using the owner's approved profile.
# Usage: scripts/notarize-cli.sh --zip PATH [--dry-run]
set -euo pipefail

zip=""
dry=0
die() { printf 'notarize-cli: %s\n' "$*" >&2; exit 1; }

while [ "$#" -gt 0 ]; do
  case "$1" in
    --zip)
      [ "$#" -ge 2 ] && [ -n "$2" ] || die "--zip requires a path"
      zip="$2"
      shift ;;
    --dry-run) dry=1 ;;
    -h|--help)
      sed -n '2,3s/^# //p' "$0"
      exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
  shift
done

[ "${COMMANDEM_NOTARIZE_APPROVED:-}" = 1 ] \
  || die "refusing to upload to Apple without owner approval (COMMANDEM_NOTARIZE_APPROVED=1)"
profile="${COMMANDEM_NOTARY_PROFILE:-}"
[ -n "$profile" ] || die "set COMMANDEM_NOTARY_PROFILE to a stored notarytool credential profile"
[ -n "$zip" ] || die "pass the packaged CLI archive with --zip"
name="${zip##*/}"
[[ "$name" =~ ^commandem-cli-[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9.+-]*-b[0-9]+-macos-universal\.zip$ ]] \
  || die "expected a standalone CLI release archive, got $name"
[ -f "$zip" ] && [ -f "$zip.sha256" ] || die "archive and checksum sidecar are required: $zip"
case "$zip" in /*) ;; *) zip="$PWD/$zip" ;; esac

verify_checksum() {
  local actual
  actual="$(/usr/bin/shasum -a 256 "$zip")" || die "cannot compute archive checksum"
  local checksum="${actual%% *}"
  [ "$(cat "$zip.sha256")" = "$checksum  $name" ] || die "archive checksum does not match $zip.sha256"
  printf '%s\n' "$checksum"
}

checksum="$(verify_checksum)"
printf 'notarize-cli: upload to Apple with notarytool submit'
printf ' %q' "$zip" --keychain-profile "$profile" --wait --output-format json
printf '\nnotarize-cli: sha256 %s\n' "$checksum"
[ "$dry" = 0 ] || exit 0

result="$(xcrun notarytool submit "$zip" --keychain-profile "$profile" --wait --output-format json)" \
  || die "Apple notarytool submission failed"
final_checksum="$(verify_checksum)"
[ "$final_checksum" = "$checksum" ] || die "archive checksum changed during submission"
printf '%s\n' "$result" | python3 -I -c '
import json
import sys
result = json.load(sys.stdin)
status = result.get("status")
submission_id = result.get("id")
if status != "Accepted":
    sys.exit(f"notarize-cli: Apple returned {status} for submission {submission_id}")
print(f"notarize-cli: Apple accepted submission {submission_id}")
'
