#!/usr/bin/env bash
# Keep push tests within the same package budget as commit checks. Scrub the
# hook's repository pins before Go or its fixture subprocesses can inherit them.
set -uo pipefail
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)" || exit 2
jobs="$(python3 "$script_dir/../go_package_jobs.py")" || exit "$?"
exec go test -p "$jobs" -timeout 30m ./...
