#!/usr/bin/env bash
# Generate release notes from git history.
#
# This repo commits under Conventional Commits on a trunk-based workflow, which
# means the history is already structured changelog data -- type, scope,
# subject, and a body explaining WHY. Hand-maintaining CHANGELOG.md alongside
# that duplicates the work and drifts: everything since v1.1.0 (2026-05-31)
# accumulated under a single [Unreleased] heading because nobody re-wrote by
# hand what the commits already said.
#
# Usage:
#   scripts/gen-changelog.sh                  # unreleased: last tag -> HEAD
#   scripts/gen-changelog.sh v1.0.0 v1.1.0    # a specific span
#   scripts/gen-changelog.sh --all            # every tag span, newest first
#
# Prints markdown to stdout. It does NOT write CHANGELOG.md -- review first,
# then paste. Generated notes are a starting draft, not a substitute for
# saying what actually changed for a user.
set -euo pipefail
cd "$(dirname "$0")/.."

# Conventional Commit type -> changelog section. Types absent here (chore,
# style, test, refactor) are deliberately omitted: they are real work but not
# user-visible, and a changelog padded with them stops being read.
section_for() {
  case "$1" in
    feat)  echo "Added" ;;
    fix)   echo "Fixed" ;;
    perf)  echo "Performance" ;;
    docs)  echo "Documentation" ;;
    *)     echo "" ;;
  esac
}

emit_span() {
  local from="$1" to="$2" heading="$3" when="$4"
  local range
  if [ -z "$from" ]; then range="$to"; else range="${from}..${to}"; fi

  local added fixed perf docs breaking
  added=""; fixed=""; perf=""; docs=""; breaking=""

  while IFS= read -r line; do
    [ -z "$line" ] && continue
    # type(scope)!: subject
    local type subject scope bang
    type="$(printf '%s' "$line" | sed -E 's/^([a-z]+)(\(.*\))?!?:.*/\1/')"
    scope=""
    case "$line" in
      *\(*\)*:*) scope="$(printf '%s' "$line" | sed -E 's/^[a-z]+\(([^)]*)\).*/\1/')" ;;
    esac
    bang="$(printf '%s' "$line" | grep -qE '^[a-z]+(\(.*\))?!:' && echo yes || echo no)"
    subject="$(printf '%s' "$line" | sed -E 's/^[a-z]+(\(.*\))?!?:[[:space:]]*//')"
    [ "$type" = "$line" ] && continue   # not a conventional commit

    local entry
    if [ -n "$scope" ]; then entry="- **${scope}**: ${subject}"; else entry="- ${subject}"; fi

    if [ "$bang" = "yes" ]; then breaking="${breaking}${entry}"$'\n'; fi
    case "$(section_for "$type")" in
      Added)         added="${added}${entry}"$'\n' ;;
      Fixed)         fixed="${fixed}${entry}"$'\n' ;;
      Performance)   perf="${perf}${entry}"$'\n' ;;
      Documentation) docs="${docs}${entry}"$'\n' ;;
    esac
  done < <(git log --no-merges --format=%s "$range" 2>/dev/null)

  # A span with nothing user-visible says so rather than printing an empty
  # heading -- an empty section reads as "nothing shipped", which is wrong.
  if [ -z "${added}${fixed}${perf}${docs}" ]; then
    printf '## %s%s\n\n_No user-visible changes (internal work only)._\n\n' "$heading" "$when"
    return
  fi

  printf '## %s%s\n\n' "$heading" "$when"
  [ -n "$breaking" ] && printf '### Breaking\n\n%s\n' "$breaking"
  [ -n "$added" ]    && printf '### Added\n\n%s\n' "$added"
  [ -n "$fixed" ]    && printf '### Fixed\n\n%s\n' "$fixed"
  [ -n "$perf" ]     && printf '### Performance\n\n%s\n' "$perf"
  [ -n "$docs" ]     && printf '### Documentation\n\n%s\n' "$docs"
}

if [ "${1:-}" = "--all" ]; then
  tags="$(git tag --sort=-creatordate | grep -E '^v[0-9]' || true)"
  prev=""
  for t in $tags; do
    if [ -n "$prev" ]; then
      emit_span "$t" "$prev" "[$prev]" " - $(git log -1 --format=%ad --date=short "$prev")"
    fi
    prev="$t"
  done
  [ -n "$prev" ] && emit_span "" "$prev" "[$prev]" " - $(git log -1 --format=%ad --date=short "$prev")"
  exit 0
fi

if [ $# -eq 2 ]; then
  emit_span "$1" "$2" "[$2]" " - $(git log -1 --format=%ad --date=short "$2")"
  exit 0
fi

last_tag="$(git describe --tags --abbrev=0 2>/dev/null || echo "")"
emit_span "$last_tag" "HEAD" "[Unreleased]" \
  "$([ -n "$last_tag" ] && printf ' - since %s (%s)' "$last_tag" "$(git log -1 --format=%ad --date=short "$last_tag")")"
