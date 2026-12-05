# The Outpost node: the SAME commandem binary run headless on Linux hardware you
# own (a $5 VPS, a home server, a closet box) so agents keep working with your
# Mac closed -- WITHOUT a cloud relay. Unlike deploy/registry (pure Go,
# distroless), the node has two real runtime deps it cannot avoid:
#
#   - git   -- it clones/pulls the repos it hosts (git remotes ARE the sync layer).
#   - claude -- unattended agent runs shell the Claude Code CLI. The node BYOs
#              YOUR subscription via CLAUDE_CODE_OAUTH_TOKEN (see docs/node-deploy.md),
#              so it draws your Max quota, not a metered API key.
#
# So the runtime base is node-slim (for the claude CLI + git), not distroless.
# All mutable state lives under /data (COMMANDEM_HOME) -- mount a volume.

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags "-s -w" \
    -o /out/commandem ./cmd/commandem

# node:bookworm-slim gives us node+npm (for the claude CLI) on a real glibc base.
FROM node:22-bookworm-slim
# git for repo bootstrap; ca-certificates for https clones + Claude API TLS;
# tini as PID 1 so SIGTERM reaches the node (clean web shutdown + runner stop).
RUN apt-get update && apt-get install -y --no-install-recommends \
        git ca-certificates tini \
    && rm -rf /var/lib/apt/lists/*
# The Claude Code CLI: unattended agent runs shell it. Pinned major line;
# re-verify the PreToolUse hook contract on a bump (see CLAUDE.md).
RUN npm install -g @anthropic-ai/claude-code && npm cache clean --force

COPY --from=build /out/commandem /usr/local/bin/commandem
COPY deploy/node/entrypoint.sh /usr/local/bin/node-entrypoint.sh
RUN chmod +x /usr/local/bin/node-entrypoint.sh

# All state (registry, agents.json, workspace clones, logs) under one volume.
ENV COMMANDEM_HOME=/data \
    COMMANDEM_NODE_WORKSPACE=/data/workspace
VOLUME ["/data"]
EXPOSE 7375

# tini reaps zombies + forwards SIGTERM; the entrypoint wires git auth then
# exec's `commandem node`. Config comes from env (see docker-compose.yml):
#   COMMANDEM_WEB_TOKEN, COMMANDEM_NODE_REPOS, CLAUDE_CODE_OAUTH_TOKEN, GITHUB_TOKEN.
# Network: COMMANDEM_NODE_LISTEN (inside the container, default 0.0.0.0:7375) and
# COMMANDEM_NODE_BIND and COMMANDEM_NODE_PORT (the host address and port compose
# publishes on, default 127.0.0.1:7375; the node only repeats them in its startup
# message as a claim). Plain HTTP either way.
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/node-entrypoint.sh"]
