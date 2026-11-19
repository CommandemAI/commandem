#!/usr/bin/env bash
# Print the release marketing version and the Sparkle build number.
#
#   scripts/release-version.sh                  # "1.2.0-beta.1 6853"
#   scripts/release-version.sh --version        # marketing version only
#   scripts/release-version.sh --build [REF]    # build number at REF (default HEAD)
#
# Version source: release/version.env (the single constant). Build number:
# total commit count at REF, the same rule package-app.sh uses. Refuses a
# shallow clone, whose count would be too low for Sparkle to order correctly.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/.." && pwd)"
ENVFILE="${COMMANDEM_VERSION_ENV:-${ROOT}/release/version.env}"
die() { echo "release-version: $*" >&2; exit 1; }

marketing() {
  local v
  v="$(sed -n 's/^MARKETING_VERSION=//p' "${ENVFILE}" 2>/dev/null | tail -1)"
  case "${v}" in
    [0-9]*.[0-9]*.[0-9]*) ;;
    *) die "MARKETING_VERSION in ${ENVFILE} must look like 1.2.0 or 1.2.0-beta.1 (got '${v}')" ;;
  esac
  case "${v}" in *[!0-9A-Za-z.-]*) die "MARKETING_VERSION has unexpected characters: ${v}" ;; esac
  printf '%s\n' "${v}"
}

build() {
  local ref="${1:-HEAD}"
  [ "$(git -C "${ROOT}" rev-parse --is-shallow-repository 2>/dev/null || echo unknown)" = false ] \
    || die "shallow clone or not a git checkout: the commit count would be too low; run git fetch --unshallow."
  git -C "${ROOT}" rev-list --count "${ref}"
}

case "${1:-}" in
  --version) marketing ;;
  --build) build "${2:-HEAD}" ;;
  "") printf '%s %s\n' "$(marketing)" "$(build HEAD)" ;;
  *) die "usage: release-version.sh [--version | --build [REF]]" ;;
esac
