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
#   check-tree <suite> <tree> [<export-dir>]
#                   check an explicit tree id without a live cleanliness check.
#                   If provided, probe the toolchain in the verified export
#                   so Go resolves the pushed version of go.mod.
#   record-export <suite> <tree> <dir>
#                   record a pass for <tree> after the suite ran in <dir>, an
#                   export of exactly that tree. Refuses (exit 1) unless <dir>
#                   is still a clean checkout whose HEAD tree is <tree>: a
#                   pass is recorded for the tree that was tested, never for
#                   whatever the live HEAD is at the end of the run.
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
dir="$common/commandem-hook/tested"
file="$dir/$suite.$tree"

# Timestamp, suite, exact tree, outcome, reason. Observation is best-effort.
memo() {
    (
        umask 077
        mkdir -p "$common/commandem-hook" &&
            printf '%s\t%s\t%s\t%s\t%s\n' "$(date -u +%FT%TZ)" "$suite" "$tree" "$1" "$2" \
                >> "$common/commandem-hook/tested-tree-memo.log"
    ) 2>/dev/null || true
}

miss() {
    memo miss "$1"
    printf 'tested-tree: %s; running the tests\n' "$2"
    exit 1
}

probe_dir=.
case "$mode" in
    record-export) probe_dir="${4:-.}" ;;
    check-tree)
        if [ -n "${4:-}" ]; then
            probe_dir="$4"
            [ "$(git -C "$probe_dir" rev-parse --verify -q 'HEAD^{tree}' 2>/dev/null)" = "$tree" ] ||
                miss export-mismatch "export HEAD differs from tree $tree"
        fi
        ;;
esac
tc="$(cd -- "$probe_dir" && toolchain)" || tc=""
if [ -z "$tc" ]; then
    case "$mode" in check|check-tree) miss toolchain-unknown "toolchain unknown" ;; esac
    echo "tested-tree: toolchain unknown; run the tests" >&2
    exit 1
fi

# Full object id only: an abbreviation or a ref name is ambiguous.
is_full_id() { case "$1" in *[!0-9a-f]*|"") return 1 ;; esac; [ "${#1}" = 40 ] || [ "${#1}" = 64 ]; }

clean() {
    local status
    status="$(git "$@" status --porcelain --untracked-files=all 2>/dev/null)" &&
        [ -z "$status" ]
}

case "$mode" in
record)
    if [ "$(git rev-parse --verify -q 'HEAD^{tree}')" != "$tree" ]; then
        echo "tested-tree: checkout HEAD differs from tree $tree; not recording a pass" >&2
        exit 1
    fi
    if ! clean; then
        echo "tested-tree: working tree is dirty; not recording a pass for tree $tree" >&2
        exit 1
    fi
    mkdir -p "$dir" || exit 1
    printf 'tree=%s\nsuite=%s\ntoolchain=%s\ndate=%s\n' "$tree" "$suite" "$tc" "$(date -u +%FT%TZ)" > "$file.tmp.$$" \
        && mv "$file.tmp.$$" "$file" || { rm -f "$file.tmp.$$"; exit 1; }
    echo "tested-tree: recorded $suite pass for tree $tree"
    ;;
record-export)
    exp_tree="$treeish"
    exp_dir="${4:-}"
    is_full_id "$exp_tree" || { echo "tested-tree: record-export needs a full tree id; not recording" >&2; exit 1; }
    [ -n "$exp_dir" ] && [ -d "$exp_dir" ] || { echo "tested-tree: export dir missing; not recording" >&2; exit 1; }
    got="$(git -C "$exp_dir" rev-parse --verify -q 'HEAD^{tree}' 2>/dev/null)" || got=""
    if [ "$got" != "$exp_tree" ]; then
        echo "tested-tree: export HEAD tree '$got' is not the tested tree $exp_tree; not recording" >&2
        exit 1
    fi
    if ! clean -C "$exp_dir"; then
        echo "tested-tree: export was modified during the run; not recording a pass for tree $exp_tree" >&2
        exit 1
    fi
    [ "$(git cat-file -t "$exp_tree" 2>/dev/null)" = tree ] || { echo "tested-tree: $exp_tree is not a tree in this repository; not recording" >&2; exit 1; }
    mkdir -p "$dir" || exit 1
    file="$dir/$suite.$exp_tree"
    printf 'tree=%s\nsuite=%s\ntoolchain=%s\ndate=%s\n' "$exp_tree" "$suite" "$tc" "$(date -u +%FT%TZ)" > "$file.tmp.$$" \
        && mv "$file.tmp.$$" "$file" || { rm -f "$file.tmp.$$"; exit 1; }
    echo "tested-tree: recorded $suite pass for tree $exp_tree"
    ;;
check|check-tree)
    if [ "${COMMANDEM_FORCE_TESTS:-}" = "1" ]; then
        miss forced "COMMANDEM_FORCE_TESTS=1"
    fi
    if [ "$mode" = check ]; then
        [ "$(git rev-parse --verify -q 'HEAD^{tree}')" = "$tree" ] ||
            miss checkout-mismatch "checkout HEAD differs from tree $tree"
        clean || miss dirty "working tree is dirty or could not be checked"
    fi
    [ -f "$file" ] || miss missing "no recorded $suite pass for tree $tree"
    if [ "$(sed -n 's/^tree=//p' "$file")" != "$tree" ] ||
        [ "$(sed -n 's/^suite=//p' "$file")" != "$suite" ]; then
        miss mismatched-record "record does not identify $suite tree $tree"
    fi
    rec_tc="$(sed -n 's/^toolchain=//p' "$file")"
    [ "$rec_tc" = "$tc" ] || miss toolchain-mismatch "recorded under a different toolchain"
    memo hit recorded-pass
    echo "tested-tree: recorded pass for tree $tree ($suite, $(sed -n 's/^date=//p' "$file"), $tc)"
    exit 0
    ;;
*) usage ;;
esac
