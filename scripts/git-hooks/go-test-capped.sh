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
export HOME="$private_root/home" COMMANDEM_HOME="$private_root/support"
unset COMMANDEM_SUPPORT_DIR POLARIS_HOME POLARIS_SUPPORT_DIR CFFIXED_USER_HOME
# A caller inside a Commandem chat carries that chat's Claude profile; Go tests
# would resolve it as the "default" account (17 false gate failures, 2026-11-21).
unset CLAUDE_CONFIG_DIR

if [ "$#" -eq 0 ]; then
    set -- -timeout 30m ./...
fi
umask 022
"$go_bin" test -p "$jobs" "$@"
status=$?
exit "$status"
