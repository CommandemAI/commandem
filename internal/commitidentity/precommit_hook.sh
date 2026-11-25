#!/bin/sh
# commandem commit-identity pre-commit
#
# Refuses a commit whose author email differs from the commit identity chosen
# in Commandem for this repository. The expected address is this repository's
# own git config key `commandem.commitidentity`, written by
# `commandem identity --apply`. A repository without the key passes silently,
# so the hook is inert wherever enforcement is off.
#
# Managed by Commandem: installed, updated and removed by
# `commandem identity --apply`. Dependency-free on purpose (git, sed and tr
# only); it never shells commandem.
#
# Limits: `git commit --no-verify` skips this like every hook, and rebase,
# cherry-pick and am do not run pre-commit. `commandem identity --scan`
# counts what slipped past.

want="$(git config --get commandem.commitidentity 2>/dev/null || true)"
[ -n "$want" ] || exit 0

ident="$(git var GIT_AUTHOR_IDENT 2>/dev/null || true)"
have="$(printf '%s\n' "$ident" | sed -n 's/^.*<\([^>]*\)>.*$/\1/p')"

lower() { printf '%s' "$1" | tr '[:upper:]' '[:lower:]'; }
[ "$(lower "$have")" = "$(lower "$want")" ] && exit 0

{
    echo "commandem: commit refused. The author email is ${have:-not set},"
    echo "commandem: but the commit identity for this repository is $want."
    echo "commandem: To fix it, run:  git config user.email \"$want\""
    echo "commandem: To change or stop this check, run:  commandem identity"
} >&2
exit 1
