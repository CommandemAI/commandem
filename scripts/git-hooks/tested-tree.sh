#!/usr/bin/env bash
# tested-tree.sh record|check <suite> [<treeish>]
#
# A recorded pass keyed by git TREE hash, so the same bytes are not tested
# twice (build-optimization findings, 2026-11-12: pre-push ran the full
# `go test ./...` on every push, with no memory of the batch having passed
# the identical tree).
#
#   record <suite>  after the full suite PASSED: write
#                   <git common dir>/commandem-hook/tested/<suite>.<tree>
#                   holding tree, suite, toolchain and date. Refuses (exit 1)
#                   on a dirty working tree: a pass of different bytes is not
#                   a pass of this tree.
#   check <suite>   exit 0 ONLY when a record exists for exactly this tree and
#                   suite, written under the same toolchain, the working tree
#                   is clean (untracked files count), and the run is not
#                   forced. Prints why on stdout. Exit 1 for anything else:
#                   any doubt means "run the tests as today".
#
# <treeish> defaults to HEAD. Suites in use: go, swift-full.
#
# COMMANDEM_FORCE_TESTS=1                     always answer "run".
# COMMANDEM_TESTED_TREE_TOOLCHAIN=<string>    override the toolchain probe
#                                             (tests; also pins a CI image).
#
# Not a security boundary: anyone who can write the git dir can write a
# record. It removes redundant work between honest runs on one machine.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

mode="${1:-}"
suite="${2:-}"
treeish="${3:-HEAD}"

usage() { echo "usage: tested-tree.sh record|check <suite> [<treeish>]" >&2; exit 2; }
[ -n "$mode" ] && [ -n "$suite" ] || usage
case "$suite" in *[!A-Za-z0-9._-]*) echo "tested-tree: bad suite name" >&2; exit 2 ;; esac

toolchain() {
    if [ -n "${COMMANDEM_TESTED_TREE_TOOLCHAIN:-}" ]; then
        printf '%s' "$COMMANDEM_TESTED_TREE_TOOLCHAIN"
        return
    fi
    case "$suite" in
        go) go version 2>/dev/null ;;
        swift-full) { /usr/bin/xcrun swift --version 2>&1 | tr '\n' ' '; } 2>/dev/null ;;
        *) printf 'unknown' ;;
    esac
}

common="$(cd "$(git rev-parse --git-common-dir 2>/dev/null)" 2>/dev/null && pwd -P)" || {
    echo "tested-tree: not a git repository; run the tests" >&2; exit 1; }
tree="$(git rev-parse --verify -q "${treeish}^{tree}" 2>/dev/null)" || {
    echo "tested-tree: cannot resolve ${treeish}; run the tests" >&2; exit 1; }
tc="$(toolchain)"
[ -n "$tc" ] || { echo "tested-tree: toolchain unknown; run the tests" >&2; exit 1; }
dir="$common/commandem-hook/tested"
file="$dir/$suite.$tree"

clean() { [ -z "$(git status --porcelain --untracked-files=all 2>/dev/null)" ]; }

case "$mode" in
record)
    if ! clean; then
        echo "tested-tree: working tree is dirty; not recording a pass for tree $tree" >&2
        exit 1
    fi
    mkdir -p "$dir" || exit 1
    printf 'tree=%s\nsuite=%s\ntoolchain=%s\ndate=%s\n' "$tree" "$suite" "$tc" "$(date -u +%FT%TZ)" > "$file.tmp.$$" \
        && mv "$file.tmp.$$" "$file" || { rm -f "$file.tmp.$$"; exit 1; }
    echo "tested-tree: recorded $suite pass for tree $tree"
    ;;
check)
    if [ "${COMMANDEM_FORCE_TESTS:-}" = "1" ]; then
        echo "tested-tree: COMMANDEM_FORCE_TESTS=1; running the tests"
        exit 1
    fi
    if ! clean; then
        echo "tested-tree: working tree is dirty; running the tests"
        exit 1
    fi
    [ -f "$file" ] || { echo "tested-tree: no recorded $suite pass for tree $tree; running the tests"; exit 1; }
    rec_tc="$(sed -n 's/^toolchain=//p' "$file")"
    if [ "$rec_tc" != "$tc" ]; then
        echo "tested-tree: recorded under a different toolchain; running the tests"
        exit 1
    fi
    echo "tested-tree: recorded pass for tree $tree ($suite, $(sed -n 's/^date=//p' "$file"), $tc)"
    exit 0
    ;;
*) usage ;;
esac
