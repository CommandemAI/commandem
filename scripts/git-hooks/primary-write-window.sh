#!/usr/bin/env bash
# Commandem primary write window hook
set -eu

git_dir="$(git rev-parse --absolute-git-dir)"
common_dir="$(git rev-parse --path-format=absolute --git-common-dir)"
if ! [[ "$git_dir" -ef "$common_dir" ]]; then
    exit 0
fi

unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_OBJECT_DIRECTORY GIT_COMMON_DIR GIT_PREFIX
binary="$(command -v commandem || true)"
if [[ -z "$binary" && -n "${HOME:-}" && -x "$HOME/go/bin/commandem" ]]; then
    binary="$HOME/go/bin/commandem"
fi
if [[ -z "$binary" && -x ./commandem ]]; then
    binary=./commandem
fi
if [[ -z "$binary" ]]; then
    echo "commandem: cannot check the primary Git write window. Install Commandem or run make hooks." >&2
    exit 1
fi

code=0
reply="$("$binary" window check </dev/null 2>&1)" || code=$?
if [[ "$code" == 0 ]]; then
    [[ -z "$reply" ]] || printf '%s\n' "$reply" >&2
    exit 0
fi
# A clone can gain the hooks before its installed CLI has the public verb.
# The W2 protocol checks the same lease. Accept only a recognized reply.
if [[ "$reply" == 'commandem: unknown window action "check"' ]]; then
    fallback=0
    legacy_reply="$("$binary" --internal-write-window-preflight </dev/null 2>&1)" || fallback=$?
    protocol=commandem-write-window-preflight-v1
    if [[ "$legacy_reply" == "$protocol" ]]; then
        exit "$fallback"
    elif [[ "$legacy_reply" == "$protocol"$'\n'* ]]; then
        printf '%s\n' "${legacy_reply#*$'\n'}" >&2
        exit "$fallback"
    fi
fi
printf '%s\n' "$reply" >&2
exit "$code"
