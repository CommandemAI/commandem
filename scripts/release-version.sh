#!/usr/bin/env bash
# Print the release marketing version and the Sparkle build number.
#
#   scripts/release-version.sh                  # "1.0.0-beta.1 6853"
#   scripts/release-version.sh --version        # marketing version only
#   scripts/release-version.sh --build [REF]    # build number at REF (default HEAD)
#   scripts/release-version.sh --set-date YYYY-MM-DD
#       # stamp the CHANGELOG.md heading "## [<version>] - ..." with that
#       # release date (replaces "Unreleased (draft, ...)"); the only mode
#       # that writes a file, and only CHANGELOG.md.
#
# Version source: release/version.env (the single constant). Build number:
# total commit count at REF (plus BUILD_NUMBER_BASE in the public export, see
# release/version.env), the same rule package-app.sh uses. Refuses a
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
    *) die "MARKETING_VERSION in ${ENVFILE} must look like 1.0.0 or 1.0.0-beta.1 (got '${v}')" ;;
  esac
  case "${v}" in *[!0-9A-Za-z.-]*) die "MARKETING_VERSION has unexpected characters: ${v}" ;; esac
  printf '%s\n' "${v}"
}

build() {
  local ref="${1:-HEAD}"
  [ "$(git -C "${ROOT}" rev-parse --is-shallow-repository 2>/dev/null || echo unknown)" = false ] \
    || die "shallow clone or not a git checkout: the commit count would be too low; run git fetch --unshallow."
  local count base
  count="$(git -C "${ROOT}" rev-list --count "${ref}")"
  # The public export is a fresh one-commit history (count restarts at 1). The
  # export adds release/public-export.marker; with it, the number is
  # BUILD_NUMBER_BASE + commits, always above any private-history count. The
  # max() keeps it monotonic if the count ever passes the base.
  if git -C "${ROOT}" cat-file -e "${ref}:release/public-export.marker" 2>/dev/null; then
    base="$(sed -n 's/^BUILD_NUMBER_BASE=//p' "${ENVFILE}" 2>/dev/null | tail -1)"
    case "${base}" in ''|*[!0-9]*) die "BUILD_NUMBER_BASE in ${ENVFILE} must be a number (got '${base}')" ;; esac
    count=$(( count + base > count ? count + base : count ))
  fi
  printf '%s\n' "${count}"
}

set_date() {
  local day="${1:-}" v changelog tmp
  case "${day}" in
    [0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]) ;;
    *) die "--set-date needs YYYY-MM-DD (got '${day}')" ;;
  esac
  python3 -c 'import datetime,sys; datetime.date.fromisoformat(sys.argv[1])' "${day}" 2>/dev/null \
    || die "--set-date: '${day}' is not a real calendar date"
  v="$(marketing)"
  changelog="${COMMANDEM_CHANGELOG:-${ROOT}/CHANGELOG.md}"
  [ -f "${changelog}" ] || die "no changelog at ${changelog}"
  grep -qF "## [${v}] - " "${changelog}" || die "no heading '## [${v}] - ...' in ${changelog}; add one for ${v} first"
  tmp="$(mktemp "${changelog}.XXXXXX")"
  V="${v}" D="${day}" awk 'index($0, "## [" ENVIRON["V"] "] - ") == 1 { print "## [" ENVIRON["V"] "] - " ENVIRON["D"]; next } { print }' "${changelog}" > "${tmp}" \
    && mv "${tmp}" "${changelog}" || { rm -f "${tmp}"; die "could not rewrite ${changelog}"; }
  printf '%s\n' "release-version: ${changelog##*/} heading for ${v} dated ${day}"
}

case "${1:-}" in
  --set-date) set_date "${2:-}" ;;
  --version) marketing ;;
  --build) build "${2:-HEAD}" ;;
  "") printf '%s %s\n' "$(marketing)" "$(build HEAD)" ;;
  *) die "usage: release-version.sh [--version | --build [REF] | --set-date YYYY-MM-DD]" ;;
esac
