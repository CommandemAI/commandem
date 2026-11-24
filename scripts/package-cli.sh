#!/usr/bin/env bash
# Make a local standalone CLI ZIP from the exact signed helper in a staged app.
# Usage: scripts/package-cli.sh --commit FULL_SHA [--app APP] [--out DIR]
# Run after make package. This ZIP requires its own distribution verification.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
app="$root/menubar/.build/package/stage/Commandem.app"
out="$root/menubar/.build/package/cli"
revision=""

die() { printf 'package-cli: %s\n' "$*" >&2; exit 1; }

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
[ -f "$helper" ] && [ -x "$helper" ] && [ ! -L "$helper" ]   || die "missing executable helper in staged app: $helper"
codesign --verify --deep --strict "$app" || die "app signature verification failed"

app_revision="$(/usr/libexec/PlistBuddy -c 'Print :CommandemGitCommit' "$plist")"
[ "$app_revision" = "$revision" ] || die "app commit $app_revision does not match $revision"
version="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleShortVersionString' "$plist")"
build="$(/usr/libexec/PlistBuddy -c 'Print :CFBundleVersion' "$plist")"
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+[A-Za-z0-9.+-]*$ ]] || die "invalid release version: $version"
[[ "$build" =~ ^[0-9]+$ ]] || die "invalid build number: $build"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/commandem-cli.XXXXXXXX")"
trap 'rm -rf "$tmp"' EXIT
cp -p "$helper" "$tmp/commandem"
codesign --verify --strict "$tmp/commandem" || die "CLI signature verification failed"
archs="$(lipo -archs "$tmp/commandem")"
case "$archs" in
  'arm64 x86_64'|'x86_64 arm64') ;;
  *) die "expected a universal CLI, got $archs" ;;
esac
for arch in arm64 x86_64; do
  lipo "$tmp/commandem" -thin "$arch" -output "$tmp/$arch"
  metadata="$(go version -m "$tmp/$arch")"
  actual="$(printf '%s\n' "$metadata" | awk -F= '$1 ~ /vcs\.revision$/ { print $2 }')"
  [ "$actual" = "$revision" ] || die "$arch CLI commit does not match $revision"
  modified="$(printf '%s\n' "$metadata" | awk -F= '$1 ~ /vcs\.modified$/ { print $2 }')"
  [ "$modified" = false ] || die "$arch CLI lacks clean source metadata"
done
git -C "$root" show "$revision:LICENSE" > "$tmp/LICENSE"   || die "cannot read the license from $revision"

archive="Commandem-CLI-$version-b$build-macos-universal.zip"
(
  cd "$tmp"
  /usr/bin/zip -q -X "$archive" commandem LICENSE
  /usr/bin/shasum -a 256 "$archive" > "$archive.sha256"
)
mkdir -p "$out"
mv -f "$tmp/$archive" "$tmp/$archive.sha256" "$out/"
printf 'package-cli: %s\n' "$out/$archive"
printf 'package-cli: local package only. Verify standalone notarization before distribution.\n'
