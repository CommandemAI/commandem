#!/usr/bin/env bash
# Shared Go-test entry for hooks and Make. Resolve build paths before HOME is
# replaced; even a raw support-path write then stays in this run's private root.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

for argument in "$@"; do
    case "$argument" in
        -args|--args|--) break ;;
        -p|--p|-p=*|--p=*)
            echo "go-test-capped: explicit -p is refused; use COMMANDEM_GO_JOBS (a lower GOFLAGS cap is preserved)" >&2
            exit 2
            ;;
    esac
done

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit 2
# Opt-in: COMMANDEM_GO_TESTS_ON=linux-host (Mission m-b804d195). The whole
# suite (no arguments or --serial-split, no scope file) runs as a hybrid: the
# Linux-safe packages on the AWS Linux test host over SSM and the packages in
# scripts/linux-runner/linux-excluded.txt here, in parallel; a pass is a pass
# of the full scope. Explicit package arguments run on the host only (the
# excluded packages are dropped, so that is a smaller scope). A scoped
# pre-push run (COMMANDEM_GO_TEST_SCOPE_FILE) stays local.
if [ "${COMMANDEM_GO_TESTS_ON:-}" = linux-host ] && [ -z "${COMMANDEM_GO_TEST_SCOPE_FILE:-}" ]; then
    if [ "$#" -eq 0 ] || { [ "$#" -eq 1 ] && [ "$1" = --serial-split ]; }; then
        exec "$script_dir/../linux-runner/hybrid-go-test.sh"
    fi
    exec "$script_dir/../linux-runner/remote-go-test.sh" "$@"
fi
jobs="$(python3 "$script_dir/../go_package_jobs.py")" || exit "$?"
go_bin="$(command -v go)" || exit 127
GOCACHE="${GOCACHE:-$("$go_bin" env GOCACHE)}" || exit "$?"
GOMODCACHE="${GOMODCACHE:-$("$go_bin" env GOMODCACHE)}" || exit "$?"
GOPATH="${GOPATH:-$("$go_bin" env GOPATH)}" || exit "$?"
export GOCACHE GOMODCACHE GOPATH

umask 077
private_root="$(mktemp -d "${TMPDIR:-/tmp}/commandem-go-test.XXXXXX")" || exit "$?"
cleanup() {
    local status=$?
    trap - EXIT HUP INT TERM
    if ! rm -rf -- "$private_root"; then
        echo "go-test-capped: private test directory cleanup failed: $private_root" >&2
        if [ "$status" -eq 0 ]; then status=1; fi
    fi
    exit "$status"
}
trap cleanup EXIT
# Bash waits for its foreground child before running these traps. Keeping Go
# in the caller's process group preserves group cancellation and avoids deleting
# its HOME while it is still running; no independent process tree is introduced.
trap 'exit 129' HUP
trap 'exit 130' INT
trap 'exit 143' TERM
mkdir -m 0700 "$private_root/home" "$private_root/support" || exit "$?"
# Give only Go the private state. The slot CLI must see the caller's locks and log.
# Scrub the chat's Claude profile too (17 false gate failures, 2026-11-21).
private_go=(env -u COMMANDEM_SUPPORT_DIR -u POLARIS_HOME -u POLARIS_SUPPORT_DIR
    -u CFFIXED_USER_HOME -u CLAUDE_CONFIG_DIR
    HOME="$private_root/home" COMMANDEM_HOME="$private_root/support"
    COMMANDEM_REQUIRE_WEB_NODE_MODULES=1 "$go_bin")

umask 022
if [ "$#" -eq 1 ] && [ "$1" = --serial-split ]; then
    shift
    split=1
else
    split=0
fi
if [ "$split" -eq 0 ]; then
    if [ "$#" -eq 0 ]; then
        set -- -timeout 30m ./...
    fi
    "${private_go[@]}" test -p "$jobs" "$@"
    status=$?
    exit "$status"
fi

# --serial-split: THE FULL SUITE IN TWO STEPS (Mission m-df0336ef, 2026-11-26).
# The pre-push hook (go-test-all), `make test` and `make test-go-recorded` use
# it; it takes no other arguments, so it always means the whole `./...` suite.
# Real-screen terminal tests failed in most pre-push runs (pushes 14 to 31,
# 2026-11-25), a different test each time, each passing alone, while up to
# $jobs other packages ran beside them. Owner decision: no retries and no
# quarantine; run the terminal tests on their own after everything else.
#   1. parallel: every package except serial_packages, at -p $jobs, with
#      -skip serial_tests (a no-op in packages that define no such test);
#   2. serial: serial_packages whole, then serial_tests in the packages that
#      define them, each at -p 1 so no other test binary runs alongside.
# The mixed packages are found from the source on every run, so a new
# TestTerminal* anywhere moves to step 2 instead of being skipped. Together
# the steps select exactly the tests `go test ./...` selects; nothing is
# skipped. Both steps always run; the suite fails if either fails.
serial_packages='internal/terminals internal/shellinteg'
serial_tests='^(TestTerminal|TestMCPTerminal|TestSaveSkips)'

# COMMANDEM_GO_TEST_SCOPE_FILE (pre-push only; Mission m-8440db10): a file of
# import paths from push-scope.py. Only those packages are tested, after the
# fast global checks (go build ./..., go vet on the changed packages in
# <file minus .packages>.changed). The serial-package rules still apply to
# every selected package. Unset, the whole suite runs exactly as before.
scope_file="${COMMANDEM_GO_TEST_SCOPE_FILE:-}"
if [ -n "$scope_file" ] && [ ! -f "$scope_file" ]; then
    echo "go-test-capped: scope file $scope_file is missing; refusing to guess a scope" >&2
    exit 2
fi
module="$("${private_go[@]}" list -m)" || exit "$?"
listing="$("${private_go[@]}" list -f '{{.ImportPath}}	{{.Dir}}{{range .TestGoFiles}}	{{.}}{{end}}{{range .XTestGoFiles}}	{{.}}{{end}}' ./...)" || exit "$?"
parallel_args=()
whole_args=()
mixed_args=()
while IFS="	" read -r import_path dir test_files; do
    [ -n "$import_path" ] || continue
    if [ -n "$scope_file" ] && ! grep -qxF -- "$import_path" "$scope_file"; then
        continue
    fi
    is_whole=0
    for relative in $serial_packages; do
        [ "$import_path" = "$module/$relative" ] && is_whole=1
    done
    if [ "$is_whole" -eq 1 ]; then
        whole_args+=("$import_path")
        continue
    fi
    parallel_args+=("$import_path")
    [ -n "$test_files" ] || continue
    mixed=0
    old_ifs="$IFS"
    IFS="	"
    for file in $test_files; do
        if grep -Eq "^func ${serial_tests#^}[A-Za-z0-9_]*\(" "$dir/$file"; then
            mixed=1
            break
        fi
    done
    IFS="$old_ifs"
    [ "$mixed" -eq 1 ] && mixed_args+=("$import_path")
done <<EOF
$listing
EOF
if [ -z "$scope_file" ] && [ "${#whole_args[@]}" -ne 2 ]; then
    echo "go-test-capped: serial packages not all found ($serial_packages); refusing a split that could drop tests" >&2
    exit 2
fi

slot_bin="$(command -v commandem 2>/dev/null || true)"
if [ -n "$slot_bin" ] && ! "$slot_bin" slot --help >/dev/null 2>&1; then slot_bin=""; fi
# Pre-push supplies the source Git directory because its export is disposable.
common="$(git rev-parse --git-common-dir 2>/dev/null)" || common=""
log_dir="${COMMANDEM_GO_TEST_LOG_DIR:-${common:+$common/commandem-hook}}"
status=0
step() {
    local name="$1" shown="$2" package_count="$3" started elapsed rc run="${private_root##*/}"
    local -a runner=("${private_go[@]}")
    shift 3
    started="$(date +%s)"
    echo "go-test-capped: step $name: $shown" >&2
    if [ -n "$slot_bin" ]; then
        runner=("$slot_bin" slot run --label "go-test-capped:$name")
        if [ -n "${COMMANDEM_SLOT_PRIORITY:-}" ]; then
            runner+=(--priority "$COMMANDEM_SLOT_PRIORITY")
        fi
        runner+=(-- "${private_go[@]}")
    fi
    # COMMANDEM_GO_TEST_JSON_OUT (opt-in, nightly only; Mission m-b804d195):
    # append every raw `go test -json` event, so per-test Elapsed is kept for
    # every package. Unset, the pipeline below is exactly the pre-push one.
    if [ -n "${COMMANDEM_GO_TEST_JSON_OUT:-}" ]; then
        COMMANDEM_SLOT_GO_TEST_TOTAL="$package_count" "${runner[@]}" test -json "$@" \
            | tee -a "$COMMANDEM_GO_TEST_JSON_OUT" \
            | python3 "$script_dir/go-test-events.py" "$name" "$log_dir" "$run"
    else
        COMMANDEM_SLOT_GO_TEST_TOTAL="$package_count" "${runner[@]}" test -json "$@" \
            | python3 "$script_dir/go-test-events.py" "$name" "$log_dir" "$run"
    fi
    rc=${PIPESTATUS[0]}
    elapsed="$(($(date +%s) - started))"
    if [ -n "$log_dir" ]; then
        (umask 077; mkdir -p "$log_dir" &&
            printf '{"kind":"step","run":"%s","step":"%s","seconds":%s,"exit_code":%s,"time":"%s"}\n' \
                "$run" "$name" "$elapsed" "$rc" "$(date -u +%FT%TZ)" >> "$log_dir/go-test-timing.jsonl") ||
            echo "go-test-capped: could not append step timing" >&2
    fi
    echo "go-test-capped: step $name exit=$rc seconds=$elapsed" >&2
    [ "$rc" -eq 0 ] || status="$rc"
}
if [ -n "$scope_file" ]; then
    echo "go-test-capped: SCOPED run: ${#parallel_args[@]}+${#whole_args[@]} selected packages (scope $scope_file)" >&2
    started="$(date +%s)"
    if [ -n "$slot_bin" ]; then
        "$slot_bin" slot run --label "go-test-capped:build" -- "${private_go[@]}" build ./... || status=$?
    else
        "${private_go[@]}" build ./... || status=$?
    fi
    changed_pkgs=()
    if [ -f "${scope_file%.packages}.changed" ]; then
        while IFS= read -r line; do [ -n "$line" ] && changed_pkgs+=("$line"); done < "${scope_file%.packages}.changed"
    fi
    if [ "${#changed_pkgs[@]}" -gt 0 ]; then
        if [ -n "$slot_bin" ]; then
            "$slot_bin" slot run --label "go-test-capped:vet" -- "${private_go[@]}" vet "${changed_pkgs[@]}" || status=$?
        else
            "${private_go[@]}" vet "${changed_pkgs[@]}" || status=$?
        fi
    fi
    # Fast docs checks named by push-scope.py (PREFIX.checks). They run even
    # when no Go test package is selected (a docs-only push).
    checks_file="${scope_file%.packages}.checks"
    if [ -f "$checks_file" ]; then
        in_scope() { grep -qxF -- "$module/$1" "$scope_file"; }
        run_check() {
            local label="$1"; shift
            echo "go-test-capped: fast check $label" >&2
            if [ -n "$slot_bin" ]; then
                "$slot_bin" slot run --label "go-test-capped:$label" -- "$@" || status=$?
            else
                "$@" || status=$?
            fi
        }
        while IFS= read -r check; do
            case "$check" in
                docs-freshness)
                    # Blocking by default. COMMANDEM_DOCS_FRESHNESS_ADVISORY=1
                    # (disclosed escape) reports a red check without failing.
                    if [ -f scripts/verify_docs_freshness.py ]; then
                        before="$status"
                        run_check docs-freshness python3 scripts/verify_docs_freshness.py
                        if [ "$status" != "$before" ] && [ "${COMMANDEM_DOCS_FRESHNESS_ADVISORY:-}" = 1 ]; then
                            status="$before"
                            echo "go-test-capped: WARNING docs-freshness is red (advisory: COMMANDEM_DOCS_FRESHNESS_ADVISORY=1)" >&2
                        fi
                    fi ;;
                cli-contract)
                    in_scope cmd/commandem ||
                        run_check cli-goldens "${private_go[@]}" test -count=1 -timeout 10m \
                            -run '^(TestGoldenOutputs|TestEveryVerbDocumented|TestFlagPlaceholderIsSane)$' ./cmd/commandem
                    in_scope test/e2e ||
                        run_check site-pin "${private_go[@]}" test -count=1 -timeout 10m \
                            -run '^(TestSiteReferenceCLIContract|TestSiteReferenceIdentityInventory)$' ./test/e2e ;;
            esac
        done < "$checks_file"
    fi
    echo "go-test-capped: global checks (build, vet ${#changed_pkgs[@]} changed, docs checks) seconds=$(($(date +%s) - started)) exit=$status" >&2
fi
if [ "${#parallel_args[@]}" -gt 0 ]; then
    step parallel "go test -p $jobs -timeout 30m -skip '$serial_tests' <${#parallel_args[@]} packages>" \
        "${#parallel_args[@]}" \
        -p "$jobs" -timeout 30m -skip "$serial_tests" "${parallel_args[@]}"
fi
if [ "${#whole_args[@]}" -gt 0 ]; then
    step serial-packages "go test -p 1 -timeout 30m ${whole_args[*]}" \
        "${#whole_args[@]}" \
        -p 1 -timeout 30m "${whole_args[@]}"
fi
if [ "${#mixed_args[@]}" -gt 0 ]; then
    step serial-tests "go test -p 1 -timeout 30m -run '$serial_tests' ${mixed_args[*]}" \
        "${#mixed_args[@]}" \
        -p 1 -timeout 30m -run "$serial_tests" "${mixed_args[@]}"
fi
exit "$status"
