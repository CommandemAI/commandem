#!/usr/bin/env bash
# Refuse a commit from the PRIMARY checkout when untracked source files sit
# beside it. Enforcement, not instruction: three commits were rejected on
# 2026-09-16 by the same split -- pre-commit stashes UNSTAGED tracked edits
# but leaves UNTRACKED new files in place, so the hook builds a tree holding
# a new file without the edits it depends on, and EVERY committer's swift
# test fails on someone else's half-finished work. A workbench worktree
# (commandem workbench new <agent>) cannot split what it does not hold, and
# it was already documented as the answer; nobody used it. This makes the
# primary say so at the gate, with the command, when it matters.
#
# Not a gate on solo use: a primary checkout with no stray source files
# commits as before, and a linked worktree is exempt (it is the sanctioned
# place, and its untracked files are its own agent's). Escape hatch, named
# and deliberate: COMMANDEM_ALLOW_PRIMARY_COMMIT=1.
set -u
[ "${COMMANDEM_ALLOW_PRIMARY_COMMIT:-}" = "1" ] && exit 0
git_dir=$(git rev-parse --git-dir 2>/dev/null) || exit 0
common=$(git rev-parse --git-common-dir 2>/dev/null) || exit 0
# In a linked worktree --git-dir is .git/worktrees/<name>, not the common dir.
[ "$(cd "$git_dir" && pwd -P)" != "$(cd "$common" && pwd -P)" ] && exit 0
stray=$(git ls-files --others --exclude-standard -- \
  'menubar/Sources/*.swift' 'menubar/Tests/*.swift' 'cmd/*.go' 'internal/*.go' 'test/*.go')
[ -z "$stray" ] && exit 0
cat >&2 <<MSG
commandem: refusing to commit from the primary checkout while untracked
source files sit beside it. The pre-commit stash would hide their tracked
dependencies but leave these in place, so the build check would test a tree
nobody is committing (this rejected three commits on 2026-09-16):

$(printf '  %s\n' $stray)

Either add them to this commit, or commit from your own worktree, which is
what it is for:
  commandem workbench new <agent> Commandem     # once
  commandem workbench land <agent> Commandem    # per logical unit
Escape hatch (deliberate, logged by its name): COMMANDEM_ALLOW_PRIMARY_COMMIT=1
MSG
exit 1
