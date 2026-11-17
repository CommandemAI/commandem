#!/usr/bin/env bash
# Sourced by build.sh. copy_resource_bundles SRC_DIR DEST_DIR copies SwiftPM
# resource bundles into the app's Contents/Resources.
#
# SwiftPM never deletes the bundle of a package that was removed from the graph,
# so a long-lived .build directory still holds CodeEditLanguages_*.bundle (and
# anything else we dropped). Those two packages have no licence and must never
# ship (scripts/check_no_codeedit_languages.py); skip them even when present.
copy_resource_bundles() {
  local src="$1" dest="$2" b
  for b in "${src}"/*.bundle; do
    [ -e "$b" ] || continue
    case "$(basename "$b")" in
      CodeEditLanguages*|CodeEditSymbols*)
        echo "build.sh: skipping stale unlicensed bundle $(basename "$b")" >&2
        continue ;;
    esac
    cp -R "$b" "${dest}/"
  done
}
