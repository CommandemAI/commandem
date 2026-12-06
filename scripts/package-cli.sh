#!/usr/bin/env bash
# Make a local standalone CLI ZIP from the exact signed helper in a staged app.
# Usage: scripts/package-cli.sh --commit FULL_SHA [--app APP] [--out DIR]
# Run after make package, then use the separately approved make notarize-cli.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
app="$root/menubar/.build/package/stage/Commandem.app"
out="$root/menubar/.build/package/cli"
revision=""

die() { printf 'package-cli: %s\n' "$*" >&2; exit 1; }

release_signature_team() {
  local subject="$1" path="$2" details team
  shift 2
  details="$(codesign -d "$@" --verbose=4 "$path" 2>&1)" || die "$subject signature details are unavailable"
  printf '%s\n' "$details" | grep -Eq '^Authority=Developer ID Application: .+' \
    || die "$subject must be signed with a Developer ID Application identity"
  printf '%s\n' "$details" | grep -Eq '^CodeDirectory .*flags=0x[[:xdigit:]]+\(([^)]*,)?runtime(,[^)]*)?\)' \
    || die "$subject is missing the hardened runtime flag"
  printf '%s\n' "$details" | grep -Eq '^Timestamp=.+' \
    || die "$subject is missing a secure timestamp"
  team="$(printf '%s\n' "$details" | sed -n 's/^TeamIdentifier=//p')"
  [[ "$team" =~ ^[A-Z0-9]{10}$ ]] || die "$subject has an invalid Team ID"
  if [ "$subject" != "staged app" ]; then
    local want=ai.commandem.cli
    case "$subject" in *server*) want=ai.commandem.server ;; esac
    printf '%s\n' "$details" | grep -Fxq "Identifier=$want" \
      || die "$subject must have signing identifier $want"
  fi
  printf '%s\n' "$team"
}

while [ "$#" -gt 0 ]; do
  case "$1" in
    --commit|--app|--out)
      [ "$#" -ge 2 ] && [ -n "$2" ] || die "$1 requires a value"
      case "$1" in
        --commit) revision="$2" ;;
        --app) app="$2" ;;
        --out) out="$2" ;;
      esac
      shift 2 ;;
    -h|--help)
      sed -n '2,4s/^# //p' "$0"
      exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
done

[[ "$revision" =~ ^[0-9a-f]{40}$ ]] || die "pass the full approved release commit with --commit"
plist="$app/Contents/Info.plist"
helper="$app/Contents/Helpers/commandem"
server="$app/Contents/Helpers/commandem-server"
for h in "$helper" "$server"; do
  [ -f "$h" ] && [ -x "$h" ] && [ ! -L "$h" ] || die "missing executable helper in staged app: $h"
done
codesign --verify --deep --strict "$app" || die "app signature verification failed"
app_team="$(release_signature_team "staged app" "$app")"

app_revision="$(/usr/libexec/PlistBuddy -c 'Print :CommandemGitCommit' "$plist")"
[ "$app_revision" = "$revision" ] || die "app commit $app_revision does not match $revision"
version="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$plist")"
build="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$plist")"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9.+-]*$ ]] || die "invalid release version: $version"
[[ "$build" =~ ^[0-9]+$ ]] || die "invalid build number: $build"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/commandem-cli.XXXXXXXX")"
trap 'rm -rf "$tmp"' EXIT
cp -p "$helper" "$tmp/commandem"
cp -p "$server" "$tmp/commandem-server"
for bin in commandem commandem-server; do
  label=CLI; [ "$bin" = commandem ] || label=server
  codesign --verify --strict "$tmp/$bin" || die "$label signature verification failed"
  archs="$(lipo -archs "$tmp/$bin")"
  case "$archs" in
    'arm64 x86_64'|'x86_64 arm64') ;;
    *) die "expected a universal $label, got $archs" ;;
  esac
  for arch in arm64 x86_64; do
    bin_team="$(release_signature_team "$arch $label" "$tmp/$bin" --arch "$arch")"
    [ "$bin_team" = "$app_team" ] || die "$arch $label Team ID does not match staged app Team ID"
    lipo "$tmp/$bin" -thin "$arch" -output "$tmp/$bin.$arch"
    metadata="$(go version -m "$tmp/$bin.$arch")"
    actual="$(printf '%s\n' "$metadata" | awk -F= '$1 ~ /vcs\.revision$/ { print $2 }')"
    [ "$actual" = "$revision" ] || die "$arch $label commit does not match $revision"
    modified="$(printf '%s\n' "$metadata" | awk -F= '$1 ~ /vcs\.modified$/ { print $2 }')"
    [ "$modified" = false ] || die "$arch $label lacks clean source metadata"
  done
done
# The server ships only as the labeled loopback preview; refuse one that does not say so.
server_help="$("$tmp/commandem-server" -h 2>&1)" || die "commandem-server -h failed"
printf '%s\n' "$server_help" | grep -q 'PREVIEW' || die "commandem-server -h does not print PREVIEW"
# Normal CLI startup can recover abandoned sessions, even for a version query.
mkdir -p "$tmp/home" "$tmp/support"
version_json="$(HOME="$tmp/home" COMMANDEM_HOME="$tmp/support" COMMANDEM_SUPPORT_DIR="$tmp/support" \
  "$tmp/commandem" version --json)" || die "could not read CLI version"
cli_version="$(printf '%s\n' "$version_json" | python3 -I -c 'import json, sys; print(json.load(sys.stdin)["version"])')" \
  || die "could not parse CLI version"
[ "$cli_version" = "$version" ] || die "CLI version $cli_version does not match staged app version $version"

git -C "$root" show "$revision:LICENSE" > "$tmp/LICENSE"   || die "cannot read the license from $revision"
git -C "$root" show "$revision:NOTICE" > "$tmp/NOTICE"     || die "cannot read the notice from $revision"

archive="commandem-cli-$version-b$build-macos-universal.zip"
(
  cd "$tmp"
  /usr/bin/zip -q -X "$archive" commandem commandem-server LICENSE NOTICE
  /usr/bin/shasum -a 256 "$archive" > "$archive.sha256"
)
mkdir -p "$out"
mv -f "$tmp/$archive" "$tmp/$archive.sha256" "$out/"
printf 'package-cli: %s\n' "$out/$archive"
printf 'package-cli: local package only. Use the separately approved make notarize-cli before distribution.\n'
