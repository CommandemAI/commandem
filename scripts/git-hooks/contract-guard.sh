#!/usr/bin/env bash
# commandem contract-guard: catch a drifted contract schema/client AT
# COMMIT, not ten minutes later at push.
#
# Trigger/evidence: on 2026-10-20, commit 1aabd256 added fields to
# project.Project (embedded into contract.StreamProject, reachable from
# StreamSnapshotEvent -- see internal/contract/stream.go) without
# regenerating contract/schema/*.v1.json or contract/gen/{typescript,
# kotlin}/*. internal/contract.TestContractSchemasInSync and
# TestContractCSharpInSync only run inside the full `go test ./...`
# suite, which .pre-commit-config.yaml stages at pre-PUSH (the 2026-10-20
# hooks audit moved it off commit to shrink the parallel-session stash
# race -- see that file's go-test-all comment). So the drift was invisible
# at commit time; the push was rejected ~10 minutes later, after the
# commit had already landed locally, and was fixed by 4a6749c9
# regenerating the clients by hand.
#
# Mechanism: the contract generator's type graph -- the only packages
# whose Go types can reach a generated schema/client -- is exactly the
# set `go list -deps ./internal/contract/gen` resolves to within THIS
# module (today: internal/contract, internal/contract/gen,
# internal/project, internal/wiretime). A package outside that set
# cannot affect a generated artifact by construction, so scoping to the
# computed set (rather than a hand-maintained directory regex that would
# silently go stale as the type graph grows, e.g. a future payload
# pulling in a new internal package) stays correct without upkeep.
#
# For each staged .go file we resolve its package import path and test
# membership in that set; go.mod/go.sum changes are treated as always
# relevant (a dependency bump can change serialization/JSON-tag
# behavior project-wide) and any computation failure runs the checks
# rather than silently skipping them -- the same "never guess skip" rule
# go-vet-changed.sh uses for its own fallback.
#
# The checks themselves mirror `make check-contract-clients` plus the two
# Go drift gates: `go test -run InSync ./internal/contract/...` (schema +
# C# artifacts, Go-only, no network) and `python3
# scripts/check_contract_clients.py` (the indexed TypeScript/Kotlin
# clients, offline against the local npm cache -- see that script's own
# header). Both are read-only: on failure this prints the exact
# regenerate commands and exits nonzero; it never writes a file itself.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

# Resolve once before graph discovery or its conservative drift-gate fallback.
# A bad budget is a configuration error, not a reason to launch uncapped Go.
script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit $?
go_jobs="$(python3 "$script_dir/../go_package_jobs.py")" || exit $?

regenerate_help() {
    cat >&2 <<'EOF'
contract-guard: a contract schema/client artifact is out of sync with the
Go type that generates it. Regenerate and re-stage before committing:

    make generate-contract-schema generate-contract-ts generate-contract-kotlin generate-contract-cs generate-contract-swift-news
    python3 scripts/check_contract_clients.py

Then `git add` the regenerated files (contract/schema/*.v1.json,
contract/gen/typescript/*.ts, contract/gen/kotlin/*.kt,
windows/Commandem.Contract/Generated/*.g.cs, contract/gen/swift/*) and
commit again.
EOF
}

run_checks() {
    echo "contract-guard: $1 -- running the contract drift gate" >&2
    status=0
    "$script_dir/go-test-capped.sh" -count=1 -run 'InSync' ./internal/contract/... || status=1
    python3 scripts/check_contract_clients.py || status=1
    if [ "$status" -ne 0 ]; then
        regenerate_help
        exit 1
    fi
    echo "contract-guard: contract schema/clients are in sync" >&2
    exit 0
}

skip() {
    echo "contract-guard: $1 -- skipping (no contract type-graph package touched)" >&2
    exit 0
}

[ "$#" -gt 0 ] || run_checks "no changed files reported (empty/unknown change set)"

go_files=()
for f in "$@"; do
    case "$(basename -- "$f")" in
        go.mod|go.sum) run_checks "$f changed" ;;
    esac
    case "$f" in
        *.go) go_files+=("$f") ;;
    esac
done
[ "${#go_files[@]}" -gt 0 ] || skip "no .go files in the change set"

depset="$(mktemp "${TMPDIR:-/tmp}/commandem-contract-deps.XXXXXX")" || run_checks "mktemp failed"
trap 'rm -f "$depset"' EXIT

go list -p "$go_jobs" -deps ./internal/contract/gen 2>/dev/null \
    | grep '^github.com/CommandemAI/commandem/' > "$depset"
[ -s "$depset" ] || run_checks "could not resolve the contract generator's dependency graph"
sort -u -o "$depset" "$depset"

for f in "${go_files[@]}"; do
    dir="$(dirname -- "$f")"
    [ -d "$dir" ] || continue
    pkg="$(go list -p "$go_jobs" -f '{{.ImportPath}}' "./$dir" 2>/dev/null)" || run_checks "could not resolve a package for $f"
    [ -n "$pkg" ] || continue
    if grep -qx "$pkg" "$depset"; then
        run_checks "$f (package $pkg) is in the contract generator's type graph"
    fi
done

skip "none of the changed packages are in the contract generator's type graph"
