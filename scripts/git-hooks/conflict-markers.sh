#!/bin/sh
# Conflict-marker gate: refuse a commit whose STAGED text files still hold git
# merge conflict markers (a "<<<<<<<" line, a "=======" line and a ">>>>>>>"
# line, all at the start of a line).
# Trigger: on 2026-11-18 and 2026-11-19 markers committed or left in
# commandem.toml stopped the policy loader for every lane in the project.
# Mechanism: one `git grep --cached` over the staged blobs (binary files
# skipped, no checkout read), so it costs milliseconds. A file must carry all
# three markers to count, which keeps docs that merely quote one from tripping.
# Escape hatch, disclosed: COMMANDEM_SKIP_CONFLICT_CHECK=1 git commit ...
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX
[ "${COMMANDEM_SKIP_CONFLICT_CHECK:-}" = 1 ] && exit 0
[ "$#" -gt 0 ] || exit 0
bad=""
for f in "$@"; do
    out=$(git grep --cached -I -n -E -e '^(<<<<<<<( |$)|>>>>>>>( |$)|=======[[:space:]]*$)' -- "$f" 2>/dev/null) || continue
    # Only a file holding a start, a separator AND an end marker counts.
    lines=$(printf '%s\n' "$out" | awk -F: '
        { t = substr($0, index($0, $3)); n = $2 }
        t ~ /^<<<<<<<( |$)/ { s = 1; l = l n " " }
        t ~ /^=======/      { m = 1; l = l n " " }
        t ~ /^>>>>>>>( |$)/ { e = 1; l = l n " " }
        END { if (s && m && e) print l }')
    [ -n "$lines" ] || continue
    bad="$bad
  $f (marker lines: $lines)"
done
if [ -n "$bad" ]; then
    echo "conflict-markers: refusing to commit unresolved merge conflict markers in:$bad" >&2
    echo "conflict-markers: resolve them (or, for commandem.toml, 'commandem roadmap repair <project> --keep-both' when both sides only appended Missions), then re-stage." >&2
    echo "conflict-markers: if a file legitimately quotes markers, COMMANDEM_SKIP_CONFLICT_CHECK=1 git commit ..." >&2
    exit 1
fi
exit 0
