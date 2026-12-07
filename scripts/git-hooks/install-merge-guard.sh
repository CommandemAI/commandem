#!/usr/bin/env bash
# Install the mandatory merge admission backstop without discarding other hooks.
set -eu
source_hook="$(cd "$(dirname "$0")" && pwd)/primary-write-window.sh"
hook_dir="$(git rev-parse --git-path hooks)"
target="$hook_dir/pre-merge-commit"
if [[ -L "$target" ]] || { [[ -e "$target" ]] && ! cmp -s "$source_hook" "$target" && ! grep -q '^# Commandem primary write window hook$' "$target"; }; then
    echo "commandem: required merge guard NOT installed: existing pre-merge-commit preserved. Review and chain the existing hook before retrying; hook installation failed." >&2
    exit 1
fi
mkdir -p "$hook_dir"
install -m 0755 "$source_hook" "$target"
