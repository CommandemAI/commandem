#!/bin/sh
# Outpost node entrypoint: wire git auth (so private clones work headless),
# then hand off to `commandem node`. Kept POSIX-sh + fail-fast.
set -eu

# Private-repo auth without an interactive credential prompt: rewrite the
# GitHub https base to embed a token. GITHUB_TOKEN can be a PAT or a fine-grained
# token with `contents:read` on the repos you host. Public repos need nothing.
if [ -n "${GITHUB_TOKEN:-}" ]; then
    git config --global \
        url."https://x-access-token:${GITHUB_TOKEN}@github.com/".insteadOf \
        "https://github.com/"
    # Don't leak the token into a world-readable global config's process listing.
    git config --global credential.helper "" || true
fi
# A stable identity for any commit an agent makes on the node.
git config --global user.name "${GIT_AUTHOR_NAME:-commandem-node}" || true
git config --global user.email "${GIT_AUTHOR_EMAIL:-node@commandem.local}" || true
# Agents may operate in cloned worktrees owned by a different uid than the run
# user; trust the workspace so git doesn't refuse "dubious ownership".
git config --global --add safe.directory '*' || true

# No args -> the default `node` run. Extra args (e.g. --bootstrap-only) pass through.
if [ "$#" -eq 0 ]; then
    set -- node
fi
exec commandem "$@"
