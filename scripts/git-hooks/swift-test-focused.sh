#!/usr/bin/env bash
# Focused Swift test selection for the menubar package (commit-time hook).
#
# Trigger (owner decision 2026-10-15, "Focused tests at commit, full suite
# at the merge batch"): swift-test-menubar used to run the FULL menubar
# `swift test` -- about 3,300 tests, 10-20 min under load -- on every
# commit touching menubar/*.swift. That is far past the commit-hook
# budget. This runs (a) a full package+test BUILD every time (a compile
# check: it catches a cross-module break even when no test exercises the
# broken path) and (b) a FOCUSED `swift test --filter` over just the test
# classes relevant to what changed, plus a small always-run smoke set.
# The full, unfiltered suite moves to the MERGE BATCH: the integration
# lane runs it once before landing (`make swift-test-batch`; see
# docs/dev-workflow.md's commit-conventions / pre-commit section).
#
# WORKBENCH COMMITS ARE COMPILE-ONLY (owner decision 2026-11-12): in a LINKED
# worktree (a workbench: `git rev-parse --git-dir` differs from
# `--git-common-dir`) the hook runs only the compile check (`swift build
# --build-tests`, through the build slot) and SKIPS the focused `swift test
# --filter`; the tests run in the merge batch. In the PRIMARY checkout the
# focused tests run as before. Escape hatches: COMMANDEM_COMMIT_TESTS=1
# forces the focused tests in a workbench; COMMANDEM_FULL_SWIFT_TEST=1 still
# forces the full suite. Every run prints one `swift-test-focused: mode=...`
# line (compile-only | focused | full).
#
# Selection rules (documented here so a future reader can audit them
# without reverse-engineering the regex below):
#   1. A changed TEST file (its path contains /Tests/) contributes its
#      own XCTestCase class names, including indirect subclasses. Ancestry
#      is resolved within that test-target directory, not across targets.
#   2. A changed SOURCE file (anything else under menubar/**/*.swift)
#      contributes every XCTestCase class, across every test target,
#      whose file name starts with the source file's "stem" -- the base
#      type name with at most one trailing generic suffix word (View,
#      Pane, Row, ...) stripped. Example: RoadmapView.swift has stem
#      "Roadmap", so every Roadmap*Tests.swift class runs (RoadmapDoneDocTests,
#      RoadmapSearchTests, RoadmapGlanceProbeTests, ...).
#   3. A fixed SMOKE set always runs, regardless of what changed: see
#      SMOKE_CLASSES below. These are cheap (25 XCTest methods total) and
#      guard breakage a localized diff would not otherwise surface: the
#      Go<->Swift wire-vocabulary contract (WireVocabTests), the stream
#      decode contract (StreamArgumentsTests), the hot-read render-
#      discipline regression gate documented in
#      docs/render-performance.md's render-performance doctrine (RenderStormGuardTests), and two
#      REPO-WIDE scanners that any file can break regardless of its own
#      stem/test coverage -- AgentCopyGuardTests (no hardcoded
#      selected-agent copy anywhere under Sources/) and
#      ResetCompletenessTests (every live @AppStorage key classified for
#      Settings reset). Added 2026-10-21 after a full `make
#      swift-test-full` run on main found 15 real issues across both (10
#      hardcoded-"Claude"-copy sites in AgentBuilderSheet/LiveSnapshot/
#      Snapshot.swift; 5 unclassified commandem.feed/news @AppStorage
#      keys) that had shipped through several commits' focused,
#      stem-matched runs -- neither scanner's own file changed, and no
#      touched file's stem matched either test class, so rule 1/2
#      selected neither.
#   4. If rules 1-2 together select nothing (a change with no obviously
#      related test -- e.g. a build script or a brand-new file with no
#      sibling test yet), the smoke set runs ALONE and the hook says so
#      explicitly. It never silently runs zero tests.
#
# COMMANDEM_FULL_SWIFT_TEST=1 forces the full, unfiltered suite -- a
# named, logged escape hatch (e.g. right before a merge-batch land, or
# when selection looks wrong and you want ground truth).
#
# Two env vars exist purely so the SELECTION LOGIC is unit-testable
# without paying for a real Xcode build (see
# test/e2e/swifttestfocused_test.go): COMMANDEM_SWIFT_TEST_
# FOCUSED_ROOT overrides the repo root (a test points it at a throwaway
# fixture tree shaped like <root>/menubar/{Sources,Tests}/...), and
# COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN=1 computes and prints the selection
# (and the resulting --filter regex) without touching Xcode, `swiftpm.sh`,
# or running a single test. Neither is meant to be set by a human at the
# commit-time hook.
set -uo pipefail

DRYRUN="${COMMANDEM_SWIFT_TEST_FOCUSED_DRYRUN:-}"
SCRIPT_ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
ROOT="${COMMANDEM_SWIFT_TEST_FOCUSED_ROOT:-$SCRIPT_ROOT}"
cd "$ROOT" || exit 1

# Run a heavy command under one of this machine's build slots
# (`commandem slot run`, internal/buildslot) so parallel hooks and builds
# cannot pile up (2026-11-12: eight parallel Swift builds, load ~400 on 16
# cores). Falls back to running the command directly when commandem is
# missing or predates the `slot` verb.
slot_run() {
    _slot_bin="$(command -v commandem 2>/dev/null || true)"
    if [ -z "$_slot_bin" ] && [ -n "${HOME:-}" ] && [ -x "$HOME/go/bin/commandem" ]; then
        _slot_bin="$HOME/go/bin/commandem"
    fi
    if [ -n "$_slot_bin" ] && "$_slot_bin" slot --help >/dev/null 2>&1; then
        "$_slot_bin" slot run --label "${SLOT_LABEL:-build}" -- "$@"
    else
        "$@"
    fi
}
SLOT_LABEL="swift-test-focused"

# All three real build paths (including workbench compile-only) and focused
# tests record pre-state, hold caffeinate -dimsu, and require observed awake.
# Selection dry-run remains display-free. Full mode delegates the complete batch.
native_run() {
    slot_run python3 "$SCRIPT_ROOT/scripts/native-qualification/with-awake-display.py" -- "$@"
}

# Same GIT_* scrub as go-test-all / post-commit / pre-push: git exports an
# absolute GIT_DIR into hook environments, which overrides -C/cwd repo
# discovery in every child -- SwiftPM's own git subprocesses AND the test
# run itself (the 2026-08-13 git-metadata corruption class; full story in
# scripts/git-hooks/pre-push). This hook runs at the COMMIT stage, where
# nothing else sits between git's hook env and the suite, so the scrub is
# MORE load-bearing here than in go-test-all.
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

# HOOK TIMING (2026-11-12, build-optimization findings): commit-time and
# pre-push cost were estimates because no hook logged its own duration. One
# tab-separated line per run goes to <git common dir>/commandem-hook/
# hook-timing.log, shared by every worktree of the repository:
#   start(UTC) end(UTC) seconds hook tree(HEAD^{tree}) exit-code worktree
# Observation only: best-effort, never changes the hook's exit status.
_ct_start="$(date +%s)"
_ct_start_iso="$(date -u +%FT%TZ)"
_ct_hook_timing_log() {
    local rc=$?
    {
        local end dir
        end="$(date +%s)"
        dir="$(cd "$(git rev-parse --git-common-dir)" && pwd -P)/commandem-hook"
        mkdir -p "$dir"
        printf '%s\t%s\t%s\t%s\t%s\t%s\t%s\n' "$_ct_start_iso" "$(date -u +%FT%TZ)" \
            "$((end - _ct_start))" "swift-test-menubar" "$(git rev-parse 'HEAD^{tree}')" "$rc" "$(pwd -P)" \
            >> "$dir/hook-timing.log"
    } 2>/dev/null || true
    return $rc
}
[ "$DRYRUN" = "1" ] || trap _ct_hook_timing_log EXIT

if [ "$DRYRUN" != "1" ] && ! /usr/bin/xcrun --find swift >/dev/null 2>&1; then
    echo "(Xcode Swift not available; skipping menubar test)"
    exit 0
fi

cd menubar || exit 1

# Always-run smoke set -- see rule 3 above. Kept here, not in a separate
# config file, so the list and its rationale never drift apart.
SMOKE_CLASSES=(WireVocabTests StreamArgumentsTests RenderStormGuardTests
               AgentCopyGuardTests ResetCompletenessTests)

# Linked worktree (workbench)? Not a git repo (a test fixture) reads as primary.
IS_WORKBENCH=0
_gd="$(git -C "$ROOT" rev-parse --path-format=absolute --git-dir 2>/dev/null || true)"
_gc="$(git -C "$ROOT" rev-parse --path-format=absolute --git-common-dir 2>/dev/null || true)"
if [ -n "$_gd" ] && [ -n "$_gc" ] && [ "$_gd" != "$_gc" ]; then
    IS_WORKBENCH=1
fi

if [ "${COMMANDEM_FULL_SWIFT_TEST:-}" = "1" ]; then
    echo "swift-test-focused: mode=full"
    if [ "$DRYRUN" = "1" ]; then
        echo "swift-test-focused: COMMANDEM_FULL_SWIFT_TEST=1 -- would run the complete full suite and mandatory snapshot cohort (dry run)."
        exit 0
    fi
    echo "swift-test-focused: COMMANDEM_FULL_SWIFT_TEST=1 -- running the mandatory full and snapshot batch (escape hatch)."
    native_run ./swiftpm.sh build --build-tests --jobs 2 || exit 1
    slot_run "${MAKE:-make}" -C "$ROOT" swift-test-batch
    exit $?
fi

if [ "$IS_WORKBENCH" = "1" ] && [ "${COMMANDEM_COMMIT_TESTS:-}" != "1" ]; then
    echo "swift-test-focused: mode=compile-only"
    if [ "$DRYRUN" != "1" ]; then
        echo "swift-test-focused: building (package + test targets)..."
        native_run ./swiftpm.sh build --build-tests --jobs 2 || exit 1
    fi
    echo "swift-test-focused: tests skipped because this is a workbench; they run in the merge batch (make swift-test-batch). COMMANDEM_COMMIT_TESTS=1 forces them here."
    exit 0
fi
echo "swift-test-focused: mode=focused"

# Changed files: whatever pre-commit (or a manual caller) passed us,
# restricted to *.swift under menubar/ that still exist (a deleted file
# selects nothing).
CHANGED=()
for f in "$@"; do
    case "$f" in
        menubar/*.swift)
            rel="${f#menubar/}"
            [ -f "$rel" ] && CHANGED+=("$rel")
            ;;
    esac
done

# Build one ancestry index. The former direct-only regex omitted changed
# subclasses of ProjectPaneFindFixture and accepted XCTestCaseLike prefixes.
# This is a static class selector, not a Swift type checker. Unknown/ambiguous
# ancestors and cycles remain excluded; package+test compilation stays below.
#
# LOCALE: the awk scanner below walks source BYTE BY BYTE via substr(line, i,
# 1) -- it wants a byte-oriented scan, not a locale-aware character one. A
# Codex lane found that under an inherited UTF-8 locale (e.g.
# LC_ALL=en_US.UTF-8, or an odd/unset LANG in some CI-shaped environments)
# that same per-byte substr() walk makes awk attempt a multibyte-aware towc()
# conversion, which dies outright on real non-ASCII content already in the
# tree (ChatInteractionEvidenceTests.swift's arrow glyph: "awk: towc:
# multibyte conversion failure") -- aborting the hook before any test runs,
# with NO test executed at all (not even the smoke set). `./swiftpm.sh`
# itself is a Swift invocation with its own, unrelated locale needs, so this
# pins LC_ALL=C only on the text-processing commands in this selection
# pipeline (find/awk/sort below), via a per-command `LC_ALL=C cmd...`
# assignment prefix rather than exporting it process-wide -- swiftpm.sh's
# later invocations keep whatever locale the caller/environment set. Verified: this exact selector exits 1
# under en_US.UTF-8 before this fix and 0 with identical selection after,
# both without and with LC_ALL/LANG explicitly unset (the described "odd/
# unset LANG" shape) -- see the commit message for the exact repro.
ALL_TEST_FILES="$(LC_ALL=C find Tests GestureSupport/Tests RelaunchSupport/Tests -name '*.swift' 2>/dev/null)"
TEST_FILES=()
while IFS= read -r tf; do
    [ -n "$tf" ] && TEST_FILES+=("$tf")
done <<< "$ALL_TEST_FILES"
CLASS_INDEX=""
if [ -n "$ALL_TEST_FILES" ]; then
    CLASS_INDEX="$(LC_ALL=C awk '
        function target(path, pieces, n, i, prefix) {
            n = split(path, pieces, "/")
            for (i = 1; i <= n; i++) {
                prefix = prefix (i == 1 ? "" : "/") pieces[i]
                if (pieces[i] == "Tests" && i < n)
                    return prefix "/" pieces[i + 1]
            }
            return path
        }
        function save_class(key) {
            key = declTarget SUBSEP declName
            if ((key in parent) && parent[key] != declParent)
                ambiguous[key] = 1
            parent[key] = declParent
            classTarget[key] = declTarget
            total++
            files[total] = FILENAME
            names[total] = declName
            keys[total] = key
            declaration = 0
        }
        function token(word) {
            if (!declaration) {
                if (word == "class") declaration = 1
                return
            }
            if (declaration == 1) {
                if (word !~ /^[A-Za-z_][A-Za-z0-9_]*$/) {
                    declaration = 0
                    return
                }
                declName = word
                declTarget = target(FILENAME)
                declParent = ""
                genericDepth = 0
                declaration = 2
                return
            }
            if (declaration == 2) {
                if (word == "<") { genericDepth++; return }
                if (genericDepth) {
                    if (word == ">") genericDepth--
                    return
                }
                if (word == ":") declaration = 3
                else if (word == "{") save_class()
                else declaration = 0
                return
            }
            if (declaration == 3) {
                if (word ~ /^[A-Za-z_][A-Za-z0-9_.]*$/) {
                    # Swift puts its superclass before protocol conformances.
                    # Generic arguments and later protocols are not parents.
                    declParent = word
                    declaration = 4
                } else declaration = 0
                return
            }
            if (word == "{") save_class()
        }
        function scan(line, i, c, pair, word) {
            i = 1
            while (i <= length(line)) {
                c = substr(line, i, 1)
                pair = substr(line, i, 2)
                if (commentDepth) {
                    if (pair == "/*") { commentDepth++; i += 2 }
                    else if (pair == "*/") { commentDepth--; i += 2 }
                    else i++
                } else if (tripleString) {
                    if (substr(line, i, 3) == "\"\"\"") { tripleString = 0; i += 3 }
                    else i++
                } else if (quotedString) {
                    if (c == "\\") i += 2
                    else { if (c == "\"") quotedString = 0; i++ }
                } else if (pair == "//") return
                else if (pair == "/*") { commentDepth = 1; i += 2 }
                else if (substr(line, i, 3) == "\"\"\"") { tripleString = 1; i += 3 }
                else if (c == "\"") { quotedString = 1; i++ }
                else if (c ~ /[[:space:]]/) i++
                else if (c ~ /[A-Za-z_]/) {
                    word = c
                    i++
                    while (i <= length(line) && substr(line, i, 1) ~ /[A-Za-z0-9_.]/) {
                        word = word substr(line, i, 1)
                        i++
                    }
                    token(word)
                } else { token(c); i++ }
            }
        }
        function inherits_test(key, hops, walk) {
            walk = ++walkNumber
            for (hops = 0; hops <= total; hops++) {
                if (!(key in parent) || ambiguous[key] || visited[key] == walk)
                    return 0
                visited[key] = walk
                if (parent[key] == "XCTestCase" || parent[key] == "XCTest.XCTestCase")
                    return 1
                key = classTarget[key] SUBSEP parent[key]
            }
            return 0
        }
        FNR == 1 {
            declaration = commentDepth = quotedString = tripleString = 0
        }
        { scan($0) }
        END {
            for (i = 1; i <= total; i++) {
                outputKey = files[i] SUBSEP names[i]
                if (!emitted[outputKey] && inherits_test(keys[i])) {
                    print files[i] "\t" names[i]
                    emitted[outputKey] = 1
                }
            }
        }
    ' "${TEST_FILES[@]+"${TEST_FILES[@]}"}")" || exit 1
fi

extract_classes() {
    printf '%s\n' "$CLASS_INDEX" | LC_ALL=C awk -F '\t' -v file="$1" '$1 == file { print $2 }'
}

SELECTED=("${SMOKE_CLASSES[@]}")
FOCUSED=()

# --- rule 1: a changed test file contributes its own classes ---
# The ${arr[@]+"${arr[@]}"} guard below (repeated at each array expansion
# that can legitimately be empty) works around a real bash 3.2 bug: macOS
# ships bash 3.2 as /bin/bash, where "${arr[@]}" on a ZERO-element array
# throws "unbound variable" under `set -u`, even though ${#arr[@]} (just
# the count) does not. Fixed upstream in bash 4.4+; this script targets
# the shell that's actually on PATH at commit time.
for f in "${CHANGED[@]+"${CHANGED[@]}"}"; do
    case "$f" in
        */Tests/*)
            while IFS= read -r cls; do
                [ -n "$cls" ] || continue
                SELECTED+=("$cls")
                FOCUSED+=("$cls (own file: $f)")
            done < <(extract_classes "$f")
            ;;
    esac
done

# --- rule 2: a changed source file contributes stem-matched classes ---
SUFFIXES=(View Pane Row Model Store Manager Controller Service Doc Window
          Card Bar Section List Dialog Sheet Tab Monitor Proxy Watch Guard
          Probe Button Field Picker Menu Overlay Panel Header Footer Cell Item)

for f in "${CHANGED[@]+"${CHANGED[@]}"}"; do
    case "$f" in
        */Tests/*) continue ;;  # already handled by rule 1
    esac
    base="$(basename "$f" .swift)"
    stems=("$base")
    for suf in "${SUFFIXES[@]}"; do
        case "$base" in
            *"$suf")
                stem="${base%"$suf"}"
                [ ${#stem} -ge 4 ] && stems+=("$stem")
                ;;
        esac
    done
    for stem in "${stems[@]}"; do
        while IFS= read -r tf; do
            [ -n "$tf" ] || continue
            tbase="$(basename "$tf" .swift)"
            case "$tbase" in
                "$stem"*)
                    while IFS= read -r cls; do
                        [ -n "$cls" ] || continue
                        SELECTED+=("$cls")
                        FOCUSED+=("$cls (stem \"$stem\" <- $f)")
                    done < <(extract_classes "$tf")
                    ;;
            esac
        done <<< "$ALL_TEST_FILES"
    done
done

# Dedupe, preserving nothing in particular -- order doesn't matter for a
# regex alternation. Built with a read loop, NOT `arr=($(cmd))`: FOCUSED
# entries contain spaces (the "(stem \"X\" <- file)" annotation), and an
# unquoted `$(...)` inside an array literal word-splits on every space, not
# just every newline -- silently turning one annotated entry into several
# bogus array elements and inflating the printed count below.
UNIQUE_SELECTED=()
while IFS= read -r line; do
    [ -n "$line" ] || continue
    UNIQUE_SELECTED+=("$line")
done < <(printf '%s\n' "${SELECTED[@]+"${SELECTED[@]}"}" | LC_ALL=C sort -u)
UNIQUE_FOCUSED=()
while IFS= read -r line; do
    [ -n "$line" ] || continue
    UNIQUE_FOCUSED+=("$line")
done < <(printf '%s\n' "${FOCUSED[@]+"${FOCUSED[@]}"}" | LC_ALL=C sort -u)

if [ "$DRYRUN" != "1" ]; then
    echo "swift-test-focused: building (package + test targets)..."
    native_run ./swiftpm.sh build --build-tests --jobs 2 || exit 1
fi

if [ "${#FOCUSED[@]}" -eq 0 ]; then
    echo "swift-test-focused: no changed file matched a test class or stem;" \
         "running the smoke set ONLY (${#SMOKE_CLASSES[@]} classes:" \
         "${SMOKE_CLASSES[*]}). Full suite runs at the merge batch" \
         "(make swift-test-batch)."
else
    n_files=$(printf '%s\n' "${CHANGED[@]+"${CHANGED[@]}"}" | LC_ALL=C sort -u | wc -l | tr -d ' ')
    echo "swift-test-focused: focused: ${#UNIQUE_SELECTED[@]} classes" \
         "(${#UNIQUE_FOCUSED[@]} from $n_files changed file(s), plus" \
         "${#SMOKE_CLASSES[@]} always-run smoke classes). Full suite runs" \
         "at the merge batch (make swift-test-batch)."
fi

# swift test's --filter is a regex SEARCH (not an anchored full match)
# against the fully-qualified "<test-target>.<test-case>/<test>" string
# (see `make menubar-chat-test`'s existing `--filter
# CodexModelSwitchIntegrationTests`, a bare class name) -- so an
# alternation of exact class names, unanchored, selects every method on
# every matching class without needing to know the target or method name.
FILTER="$(printf '%s|' "${UNIQUE_SELECTED[@]+"${UNIQUE_SELECTED[@]}"}")"
FILTER="${FILTER%|}"
FILTER="(${FILTER})"

if [ "$DRYRUN" = "1" ]; then
    echo "swift-test-focused: filter: $FILTER"
    exit 0
fi

echo "swift-test-focused: SnapshotTests is mandatory once per merge batch (make swift-test-batch)."
native_run ./swiftpm.sh test --jobs 2 --skip '(^|\.)SnapshotTests/' --filter "$FILTER"
