#!/usr/bin/env bash
# Generate appcast.xml for a directory of packaged, notarised archives with
# Sparkle's `generate_appcast`.
#
#   scripts/make-appcast.sh [--dry-run] [--archives DIR] [--tool PATH]
#                           [--download-url-prefix URL] [--ed-key-file FILE]
#
# --ed-key-file is for the update-path negative control ONLY (a throwaway key
# file made by scripts/update-path-test.sh); releases always use the Keychain.
#
# generate_appcast signs each archive with the EdDSA PRIVATE key that Sparkle's
# generate_keys stored in the owner's login Keychain under the Commandem account
# (COMMANDEM_SPARKLE_ACCOUNT, default "commandem"; Sparkle's default "ed25519"
# account holds a different app's key). This
# script never reads, prints or passes that key: it does not use --ed-key-file
# or -s, and it has no flag that could carry one. It writes appcast.xml into
# the archives directory and uploads nothing. Publishing the archives and the
# appcast to the owner's site is a separate, owner-approved action.
#
# Download URL prefix: --download-url-prefix, else the directory part of
# COMMANDEM_APPCAST_URL (archives hosted beside the feed). No default URL.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
DRY=0
ARCHIVES="${ROOT}/menubar/.build/appcast"
TOOL="${COMMANDEM_GENERATE_APPCAST:-${ROOT}/menubar/.build/artifacts/sparkle/Sparkle/bin/generate_appcast}"
PREFIX=""
KEYFILE=""
ACCOUNT="${COMMANDEM_SPARKLE_ACCOUNT:-commandem}"

die() { echo "make-appcast: $*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --dry-run) DRY=1 ;;
    --archives) ARCHIVES="${2:?--archives needs a directory}"; shift ;;
    --tool) TOOL="${2:?--tool needs a path}"; shift ;;
    --download-url-prefix) PREFIX="${2:?--download-url-prefix needs a URL}"; shift ;;
    --ed-key-file) KEYFILE="${2:?--ed-key-file needs a path}"; shift ;;
    -h|--help) sed -n '2,/^set -euo/p' "$0" | sed '$d' | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) die "unknown argument: $1" ;;
  esac
  shift
done

if [ -z "${PREFIX}" ]; then
  FEED="${COMMANDEM_APPCAST_URL:-}"
  [ -n "${FEED}" ] || die "set COMMANDEM_APPCAST_URL or pass --download-url-prefix (where the archives will be hosted)."
  PREFIX="${FEED%/*}/"
fi
# https only, with one exception: a loopback prefix, used by
# scripts/update-path-test.sh to serve a throwaway feed on this Mac.
case "${PREFIX}" in https://?*|http://127.0.0.1:*) ;; *) die "download URL prefix must be an https URL." ;; esac
case "${PREFIX}" in */) ;; *) PREFIX="${PREFIX}/" ;; esac
# A key file may only sign the loopback negative-control feed; a real https
# release must sign from the Keychain, never from a file on disk.
if [ -n "${KEYFILE}" ]; then
  case "${PREFIX}" in http://127.0.0.1:*) ;; *) die "--ed-key-file is only allowed with a loopback (http://127.0.0.1:) prefix; real releases sign from the Keychain." ;; esac
fi

[ -d "${ARCHIVES}" ] || [ "${DRY}" = 1 ] || die "archives directory not found: ${ARCHIVES}"
for archive in "${ARCHIVES}"/commandem-cli-*.zip "${ARCHIVES}"/Commandem-CLI-*.zip; do
  [ -f "$archive" ] || continue
  die "standalone CLI archive ${archive##*/} belongs outside the Sparkle appcast directory."
done
if [ "${DRY}" = 0 ]; then
  [ -x "${TOOL}" ] || die "generate_appcast not found at ${TOOL}; run 'swift package resolve' in menubar/ or pass --tool."
  ls "${ARCHIVES}"/Commandem-*-macos-*.zip >/dev/null 2>&1 || die "no Commandem-*-macos-*.zip in ${ARCHIVES}."
fi

echo "make-appcast: signs with the EdDSA key in your login Keychain (never read or printed here); uploads nothing."
printf '+'
printf ' %q' "${TOOL}" --download-url-prefix "${PREFIX}" -o "${ARCHIVES}/appcast.xml" ${KEYFILE:+--ed-key-file "${KEYFILE}"} --account "${ACCOUNT}" "${ARCHIVES}"
printf '\n'
if [ "${DRY}" = 1 ]; then echo "make-appcast: DRY RUN, nothing executed"; exit 0; fi
"${TOOL}" --download-url-prefix "${PREFIX}" -o "${ARCHIVES}/appcast.xml" ${KEYFILE:+--ed-key-file "${KEYFILE}"} --account "${ACCOUNT}" "${ARCHIVES}"
# generate_appcast infers hardware requirements from the app's architecture
# slices (its --help: "detecting which architecture slices are available") and
# writes <sparkle:hardwareRequirements>arm64</sparkle:hardwareRequirements>
# (Sparkle/SUAppcastItem.h, SUConstants.h in the pinned checkout), so Intel
# Macs are not offered an arm64-only build. Verify it rather than assume it.
python3 - "${ARCHIVES}" <<'PYCODE'
import pathlib, sys, urllib.parse, xml.etree.ElementTree as ET
archives = pathlib.Path(sys.argv[1])
namespace = "{http://www.andymatuschak.org/xml-namespaces/sparkle}"
try:
    root = ET.parse(archives / "appcast.xml").getroot()
    required = {path.name for path in archives.glob("Commandem-*-macos-arm64.zip")}
    seen = set()
    for item in root.iter("item"):
        for enclosure in item.findall("enclosure"):
            name = pathlib.PurePosixPath(urllib.parse.unquote(urllib.parse.urlsplit(enclosure.get("url", "")).path)).name
            if not name.endswith("-macos-arm64.zip"):
                continue
            if item.findtext(namespace + "hardwareRequirements", "").strip() != "arm64":
                raise ValueError(name + " lacks its own arm64 hardwareRequirements")
            seen.add(name)
    missing = required - seen
    if missing:
        raise ValueError("arm64 enclosure missing: " + ", ".join(sorted(missing)))
except (OSError, ET.ParseError, ValueError) as error:
    sys.exit("make-appcast: " + str(error))
PYCODE
echo "make-appcast: wrote ${ARCHIVES}/appcast.xml (review it, then upload as a separate owner-approved step)"
