#!/usr/bin/env bash
# Prove the curated public export works for a stranger: stage it with
# release_public.py into a fresh temp dir, then inside that tree run
# go build, go vet, the capped Go suite and the native Swift tests.
# Local only: never pushes, publishes or installs. Usage:
#   scripts/beta-tree-test.sh [--skip-swift] [--keep]
# Env: TREE=<empty path> to choose the directory, HEAVY=<wrapper> to run
# the Swift step through a build-slot wrapper (else `commandem slot run`, or no wrapper when commandem is missing).
set -uo pipefail
skip_swift=0; keep=0
for a in "$@"; do
    case "$a" in
        --skip-swift) skip_swift=1 ;;
        --keep) keep=1 ;;
        *) echo "beta-tree-test: unknown flag $a" >&2; exit 2 ;;
    esac
done
root="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)" || exit 2
tree="${TREE:-$(mktemp -u "${TMPDIR:-/tmp}/commandem-beta-tree-test.XXXXXX")}"
status=0
fail() { echo "beta-tree-test: FAIL $1" >&2; status=1; }

python3 "$root/scripts/release_public.py" --allow "$root/release/public-tree.allow" \
    --stage "$tree" --verify --swift skip || { echo "beta-tree-test: export refused" >&2; exit 1; }
echo "beta-tree-test: exported $(git -C "$tree" ls-files | wc -l | tr -d ' ') files to $tree"
cd "$tree" || exit 2
export GOWORK=off
go build ./... || fail "go build"
go vet ./... || fail "go vet"
scripts/git-hooks/go-test-capped.sh -timeout 40m ./... || fail "Go suite"
if [ "$skip_swift" -eq 0 ]; then
    export COMMANDEM_SWIFT_JOBS=4
    if [ -n "${HEAVY:-}" ]; then
        "$HEAVY" beta-tree-test -- make swift-test-batch || fail "swift-test-batch"
    else
        slot_bin="$(command -v commandem 2>/dev/null || true)"
        [ -z "$slot_bin" ] && [ -x "$HOME/go/bin/commandem" ] && slot_bin="$HOME/go/bin/commandem"
        if [ -n "$slot_bin" ] && "$slot_bin" slot --help >/dev/null 2>&1; then
            "$slot_bin" slot run --label beta-tree-test --priority background -- make swift-test-batch || fail "swift-test-batch"
        else
            make swift-test-batch || fail "swift-test-batch"
        fi
    fi
fi
if [ "$keep" -eq 0 ] && [ "$status" -eq 0 ]; then rm -rf "$tree"; else echo "beta-tree-test: tree kept at $tree"; fi
[ "$status" -eq 0 ] && echo "beta-tree-test: PASS" || echo "beta-tree-test: FAILED"
exit "$status"
