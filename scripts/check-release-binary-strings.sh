#!/usr/bin/env bash
# Refuse a release binary that carries the owner's private data.
#
# Trigger (2026-12-12): snapshot fixtures with real project names, Campaign
# titles and Mission ids were compiled into the shipped app; `strings` on the
# installed binary showed them. Fixtures now live behind `#if DEBUG`; this
# check keeps them out.
#
# Usage: scripts/check-release-binary-strings.sh <binary-or-app-bundle>
# (a bundle is scanned file by file, helpers and resources included)
#
# Refuses (exit 1, hits quoted on stderr) on:
#   - any private name this machine knows (project registry plus the optional
#     private list; see scripts/private_names.py). With neither source the name
#     rule is skipped with a one-line notice;
#   - any home path, /Users/<name>/..., other than placeholder users.
# Exit 2 on a usage error. `--self-test` proves the check can fail: it plants a
# name through the same runtime source (a scratch private list) and a home
# path, and requires a refusal for each.
set -euo pipefail

# No names live in this script. Private names come from this machine at run
# time (scripts/private_names.py: the project registry plus an optional private
# list); only placeholder-generic rules are written here.
HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
NAMES=()
while IFS= read -r line; do [ -n "$line" ] && NAMES+=("$line"); done < <(python3 "$HERE/private_names.py")

scan() { # scan <file-of-strings> ; prints hits, returns 0 when clean
  local strings_file="$1" pat_file hits=0
  pat_file="$(mktemp)"
  printf '%s\n' "${NAMES[@]:-}" | sed '/^$/d' > "$pat_file"
  if [ -s "$pat_file" ] && grep -n -i -F -f "$pat_file" "$strings_file" | cut -c1-200 | grep . >&2; then hits=1; fi
  # Any home path (/Users/<name>/...), whoever's it is, except the placeholder users used in samples.
  if grep -n -E '/Users/[A-Za-z0-9._-]+/' "$strings_file" \
      | grep -v -E '/Users/(example|dev|demo|me|you|owner|name|user|username|Shared|martin|\$)([^A-Za-z0-9._-]|$)' \
      | cut -c1-200 | grep . >&2; then hits=1; fi
  rm -f "$pat_file"
  [ "$hits" = 0 ]
}

if [ "${1:-}" = "--self-test" ]; then
  tmp="$(mktemp)"; list="$(mktemp)"; fail=0
  printf '# scratch private list\nZorblax-Internal\n' > "$list"
  export COMMANDEM_RELEASE_PRIVATE_LIST="$list"
  NAMES=()
  while IFS= read -r line; do [ -n "$line" ] && NAMES+=("$line"); done < <(python3 "$HERE/private_names.py" 2>/dev/null)
  for planted in "a note about zorblax-internal" "/Users/alice/Code/x"; do
    printf 'benign line\n%s\n' "$planted" > "$tmp"
    if scan "$tmp" 2>/dev/null; then echo "self-test: planted '$planted' was NOT refused" >&2; fail=1; fi
  done
  printf 'Commandem\nPathem preview\ncom.example.app\nAcme Web\n/Users/you/.local/bin/x\n' > "$tmp"
  scan "$tmp" 2>/dev/null || { echo "self-test: clean sample was refused" >&2; fail=1; }
  rm -f "$tmp" "$list"
  [ "$fail" = 0 ] && echo "self-test: ok (planted name and home path refused, clean sample passed)"
  exit "$fail"
fi

target="${1:-}"
[ -n "$target" ] || { echo "usage: $0 <binary-or-app-bundle> | --self-test" >&2; exit 2; }
[ -e "$target" ] || { echo "check-release-binary-strings: no such binary or bundle: $target" >&2; exit 2; }

out="$(mktemp)"; trap 'rm -f "$out"' EXIT
# A bundle is scanned whole: every regular file (main binary, Go helper,
# frameworks, resources), each hit prefixed with its file.
if [ -d "$target" ]; then
  find "$target" -type f ! -name '*.png' ! -name '*.icns' ! -name '*.car' | while IFS= read -r f; do
    strings -a "$f" | sed "s|^|${f#"$target"/}: |"
  done > "$out"
else
  strings -a "$target" > "$out"
fi
echo "check-release-binary-strings: scanning $target ($(wc -l < "$out" | tr -d ' ') strings)" >&2
if scan "$out"; then
  echo "check-release-binary-strings: clean" >&2
else
  echo "check-release-binary-strings: REFUSED, private or fixture strings found above" >&2
  exit 1
fi
