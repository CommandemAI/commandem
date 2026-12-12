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
# COMMANDEM_TESTED_TREE_RUNNER=<label>        written into the receipt as runner=
#                                             (hybrid runs: linux-host+mac).
# COMMANDEM_FORCE_TESTS=1                     always answer "run".
# COMMANDEM_TESTED_TREE_TOOLCHAIN=<string>    override the toolchain probe
#                                             (tests; also pins a CI image).
#
# RECEIPT (2026-12-03, Mission m-a7a462a7; fingerprint approach drafted by
# Codex in a scratch file, reviewed and extended here). A receipt is written
# ONLY after a pass and records the environment it passed in:
#   tree, suite, toolchain, binary (sha256 of the commandem binary, or
#   COMMANDEM_TESTED_TREE_BINARY), gates (sha256 over every file in this
#   script's directory, i.e. the gate scripts that ran), epoch, date, and
#   mac (sha256 over the body plus a per-clone key file, 0600). A lookup hits
#   only when tree + toolchain + binary + gates all match, the mac verifies,
#   and the receipt is no older than COMMANDEM_TESTED_TREE_MAX_AGE_SECS
#   (default 604800 = 7 days: the keys cannot see the module cache, the
#   machine or flaky state, so a pass should not outlive a working week) and
#   not dated in the future. Anything else runs the tests.
#   COMMANDEM_TESTED_TREE_NOW=<epoch> overrides the clock (tests).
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


hash() { shasum -a 256 | cut -d ' ' -f 1; }

# Identity of the commandem binary that gates use (content, never the path).
binary_id() {
    local b="${COMMANDEM_TESTED_TREE_BINARY:-}"
    [ -n "$b" ] || b="$(type -P commandem 2>/dev/null || true)"
    if [ -n "$b" ] && [ -f "$b" ]; then hash < "$b"; else printf 'absent'; fi
}

# Identity of the gate scripts: every regular file next to this script.
gates_id() {
    local here f
    here="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)" || return 1
    for f in "$here"/*; do
        [ -f "$f" ] || continue
        printf '%s %s\n' "$(basename -- "$f")" "$(hash < "$f")"
    done | LC_ALL=C sort | hash
}

# The Go compiler and linker bytes plus the env that steers them (reviewed
# from the Codex draft). Skipped when the toolchain string is pinned.
go_id() {
    local go_bin tools path
    [ -z "${COMMANDEM_TESTED_TREE_TOOLCHAIN:-}" ] || { printf 'pinned'; return 0; }
    case "$suite" in go|go-scoped-*) ;; *) printf 'n/a'; return 0 ;; esac
    go_bin="$(type -P go)" || return 1
    tools="$(cd -- "$probe_dir" && go env GOTOOLDIR)" || return 1
    {
        for path in "$go_bin" "$tools/compile" "$tools/link"; do
            hash < "$path" || return 1
        done
        (cd -- "$probe_dir" && go env -json GOOS GOARCH GOFLAGS GOEXPERIMENT CGO_ENABLED CC CXX GOTOOLCHAIN GOWORK) || return 1
    } | hash
}

bin_id="$(binary_id)" || bin_id=""
gates="$(gates_id)" || gates=""
goid="$(go_id)" || goid=""
if [ -z "$bin_id" ] || [ -z "$gates" ] || [ -z "$goid" ]; then
    case "$mode" in check|check-tree) miss identity-unknown "environment identity unknown" ;; esac
    echo "tested-tree: environment identity unknown; not recording" >&2
    exit 1
fi

keyfile="$common/commandem-hook/tested.key"
now_epoch() { printf '%s' "${COMMANDEM_TESTED_TREE_NOW:-$(date +%s)}"; }
# runner= is written only when COMMANDEM_TESTED_TREE_RUNNER names where the
# suite ran (for example linux-host+mac); old receipts have no such line and
# still verify, because the check rebuilds the body from what the receipt says.
receipt_body() { # <epoch> <date> [<runner>]
    printf 'tree=%s\nsuite=%s\ntoolchain=%s\nbinary=%s\ngates=%s\ngo=%s\nepoch=%s\ndate=%s\n' \
        "$tree" "$suite" "$tc" "$bin_id" "$gates" "$goid" "$1" "$2"
    [ -z "${3:-}" ] || printf 'runner=%s\n' "$3"
}
mac_of() { { cat "$keyfile" 2>/dev/null || return 1; printf '%s' "$1"; } | hash; }

# Atomic, 0600, only ever called after a pass.
write_record() {
    local body mac
    mkdir -p "$dir" || return 1
    if [ ! -s "$keyfile" ]; then
        (umask 077; head -c 32 /dev/urandom | od -An -tx1 | tr -d ' \n' > "$keyfile.tmp.$$" && mv "$keyfile.tmp.$$" "$keyfile") || return 1
    fi
    case "${COMMANDEM_TESTED_TREE_RUNNER:-}" in *[!A-Za-z0-9._+-]*) echo "tested-tree: bad COMMANDEM_TESTED_TREE_RUNNER" >&2; return 1 ;; esac
    body="$(receipt_body "$(now_epoch)" "$(date -u +%FT%TZ)" "${COMMANDEM_TESTED_TREE_RUNNER:-}")"
    mac="$(mac_of "$body")" || return 1
    (umask 077; printf '%s\nmac=%s\n' "$body" "$mac" > "$file.tmp.$$") &&
        mv "$file.tmp.$$" "$file" || { rm -f "$file.tmp.$$"; return 1; }
}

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
    write_record || exit 1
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
    file="$dir/$suite.$exp_tree"
    write_record || exit 1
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
    # Verify the receipt byte for byte: rebuild the body from what the
    # receipt claims and the mac from our key. Any edit, missing line, extra
    # line or foreign key fails here.
    r_epoch="$(sed -n 's/^epoch=//p' "$file")"
    r_date="$(sed -n 's/^date=//p' "$file")"
    case "$r_epoch" in ""|*[!0-9]*) miss invalid-receipt "receipt has no valid epoch" ;; esac
    r_runner="$(sed -n 's/^runner=//p' "$file")"
    r_body="$(receipt_body "$r_epoch" "$r_date" "$r_runner")"
    r_mac="$(mac_of "$r_body")" || miss invalid-receipt "receipt key missing"
    [ "$(cat "$file")" = "$r_body"$'\n'"mac=$r_mac" ] ||
        miss invalid-receipt "receipt failed verification (forged, edited, or recorded in another environment)"
    age=$(( $(now_epoch) - r_epoch ))
    max="${COMMANDEM_TESTED_TREE_MAX_AGE_SECS:-604800}"
    [ "$age" -ge -300 ] || miss future "receipt is dated in the future"
    [ "$age" -le "$max" ] || miss stale "receipt is ${age}s old (limit ${max}s)"
    memo hit recorded-pass
    echo "tested-tree: recorded pass for tree $tree ($suite, $r_date, $tc)"
    exit 0
    ;;
*) usage ;;
esac
