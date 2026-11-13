#!/usr/bin/env bash
# swift-rerun-failed.sh <full-run-log>
#
# Re-run ONLY the XCTest classes that failed in a previous full
# `make swift-test-full` run (build-optimization findings, 2026-11-12: after a
# failed full run the whole 16-minute suite was rerun to check one or two
# classes, five full runs on Nov 12).
#
# This is a triage tool, not a gate. A batch may rerun only failures, but it
# must still finish with ONE complete `make swift-test-batch` pass on the
# final tree (docs/dev-workflow.md, commit conventions). A green rerun of the failed classes proves nothing about the
# classes that were not rerun.
#
# Failed classes come from the log's XCTest lines:
#   Test Case '-[Module.Class method]' failed (...)
#   <file>:<line>: error: -[Module.Class method] : ...
# Exit: 0 reruns passed (or dry run); 1 nothing to rerun or unreadable log;
# otherwise the swift test exit status.
#
# COMMANDEM_SWIFT_RERUN_DRYRUN=1 prints the filter and runs nothing.
set -uo pipefail

log="${1:-}"
[ -n "$log" ] || { echo "usage: swift-rerun-failed.sh <full-run-log>" >&2; exit 2; }
[ -r "$log" ] || { echo "swift-rerun-failed: cannot read $log" >&2; exit 1; }

classes="$(
    {
        sed -nE "s/^Test Case '-\[([A-Za-z0-9_]+\.)?([A-Za-z0-9_]+) [^]]*\]' failed.*/\2/p" "$log"
        sed -nE 's/.*: error: -\[([A-Za-z0-9_]+\.)?([A-Za-z0-9_]+) [^]]*\].*/\2/p' "$log"
    } | sort -u
)"

if [ -z "$classes" ]; then
    echo "swift-rerun-failed: no failed XCTest class found in $log; run make swift-test-batch instead" >&2
    exit 1
fi

filter="($(printf '%s\n' "$classes" | paste -sd'|' -))"
echo "swift-rerun-failed: $(printf '%s\n' "$classes" | wc -l | tr -d ' ') failed class(es) from $log"
echo "swift-rerun-failed: filter: $filter"

if [ "${COMMANDEM_SWIFT_RERUN_DRYRUN:-}" = "1" ]; then
    exit 0
fi

root="$(cd "$(dirname "$0")/.." && pwd)"
cd "$root/menubar" || exit 1

slot_bin="$(command -v commandem 2>/dev/null || true)"
[ -z "$slot_bin" ] && [ -x "$HOME/go/bin/commandem" ] && slot_bin="$HOME/go/bin/commandem"
if [ -n "$slot_bin" ] && "$slot_bin" slot --help >/dev/null 2>&1; then
    "$slot_bin" slot run --label swift-rerun-failed -- python3 "$root/scripts/native-qualification/with-awake-display.py" -- ./swiftpm.sh test --jobs 2 --filter "$filter"
else
    python3 "$root/scripts/native-qualification/with-awake-display.py" -- ./swiftpm.sh test --jobs 2 --filter "$filter"
fi
rc=$?
echo "swift-rerun-failed: rerun of the failed classes exited $rc. This is NOT the final gate: finish with make swift-test-batch on the final tree." >&2
exit $rc
