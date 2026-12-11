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
# `commandem node` listens on loopback by default; inside the container the
# published port reaches it on the container's own address, so listen wide here.
# The host side stays on loopback unless COMMANDEM_NODE_BIND says otherwise
# (docker-compose.yml). The node serves HTTPS (its own pinned certificate unless
# COMMANDEM_NODE_TLS_CERT/KEY or COMMANDEM_NODE_ACME_DOMAIN say otherwise); plain
# HTTP is gated.
#
# No proxy is trusted by default. Plain HTTP is accepted only from this
# container itself and from Tailscale; everything else must use https://.
# A proxy that ends TLS in front of the node is declared, never assumed: set
# COMMANDEM_NODE_TRUSTED_PROXIES to its address or network (for example the
# bridge gateway, 172.18.0.1). Trusting the whole Docker bridge range would
# let any container on the host reach the node over plain HTTP and read the
# bearer token in the clear.
if [ "$#" -eq 0 ]; then
    set -- node --listen "${COMMANDEM_NODE_LISTEN:-0.0.0.0:7375}"
    if [ -n "${COMMANDEM_NODE_TRUSTED_PROXIES:-}" ]; then
        set -- "$@" --behind-proxy --trusted-proxies "${COMMANDEM_NODE_TRUSTED_PROXIES}"
    fi
fi
exec commandem "$@"
