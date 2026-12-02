#!/usr/bin/env bash
# commandem windows-cross-check: pre-push gate that builds and vets the whole
# module for windows/amd64 and windows/arm64 (the Windows half of
# `make cross-check`).
#
# Trigger/evidence: main broke the Windows build twice (internal/testleak and
# an internal/terminals test, 2026-11/12) and nothing noticed, because
# `make cross-check` only ran by hand inside `make ci-local`; no hook or
# hosted CI ran it (docs/known-limitations.md, Windows entry). Owner decision
# 2026-12-02: run it at pre-push.
#
# Mechanism: GOOS=windows go build/vet type-check every package with the
# Windows build tags, so a Unix-only syscall (Setpgid, Flock, Stat_t) in an
# untagged file fails here. vet also covers test sources. The Linux builds
# stay in `make cross-check`.
#
# Skip: when pre-push reports that the pushed range touches no .go file and
# no go.mod/go.sum (COMMANDEM_PUSH_GO_CHANGED=0), Go build results cannot have
# changed. Unknown or unset means run. COMMANDEM_SKIP_CROSS_CHECK=1 skips
# explicitly. Runs through the build slot and the shared package cap
# (scripts/go_package_jobs.py), like the Go test hook.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit 2

# Inner step: one GOARCH, one tool. Runs inside the slot.
if [ "${1:-}" = --inner ]; then
    goarch="$2" tool="$3"
    jobs="$(python3 "$script_dir/../go_package_jobs.py")" || exit $?
    log="$(mktemp "${TMPDIR:-/tmp}/windows-cross-check.XXXXXX")" || exit 2
    trap 'rm -f "$log"' EXIT
    if GOOS=windows GOARCH="$goarch" go "$tool" -p "$jobs" ./... >"$log" 2>&1; then
        exit 0
    fi
    echo "pre-push REFUSED: windows cross-check failed: GOOS=windows GOARCH=$goarch go $tool ./..." >&2
    echo "windows-cross-check: failing files and errors (Unix-only code in an untagged file needs a _windows.go or _unix.go split):" >&2
    sed 's/^/    /' "$log" >&2
    echo "windows-cross-check: reproduce with: make cross-check   (skip once: COMMANDEM_SKIP_CROSS_CHECK=1)" >&2
    exit 1
fi

if [ "${COMMANDEM_SKIP_CROSS_CHECK:-}" = 1 ]; then
    echo "windows-cross-check: skipped (COMMANDEM_SKIP_CROSS_CHECK=1)" >&2
    exit 0
fi
if [ "${COMMANDEM_PUSH_GO_CHANGED:-}" = 0 ]; then
    echo "windows-cross-check: skipped, pushed range touches no .go, go.mod or go.sum" >&2
    exit 0
fi
command -v go >/dev/null 2>&1 || { echo "windows-cross-check: go not found on PATH" >&2; exit 127; }
python3 "$script_dir/../go_package_jobs.py" >/dev/null || exit $?

runner=()
if command -v commandem >/dev/null 2>&1 && commandem slot --help >/dev/null 2>&1; then
    runner=(commandem slot run --priority fast --label cross-check --)
fi
started="$(date +%s)"
for goarch in amd64 arm64; do
    for tool in build vet; do
        ${runner[@]+"${runner[@]}"} bash "${BASH_SOURCE[0]}" --inner "$goarch" "$tool" || exit 1
    done
done
echo "windows-cross-check: OK (windows/amd64 and windows/arm64 build + vet, $(( $(date +%s) - started ))s)" >&2
