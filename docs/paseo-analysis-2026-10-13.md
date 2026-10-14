# Paseo vs Commandem — architecture analysis and takeaways

Source: `https://github.com/getpaseo/paseo`, Apache-2.0, cloned shallow (`--depth 1`) to
`/tmp/paseo-src` on 2026-10-13. Version at clone time: `0.11.2` (CHANGELOG.md), PR numbers
through #6445. Daemon not started, nothing installed, no sign-in performed — all claims below
come from reading source and docs in the clone.

This document fulfills Commandem roadmap Mission 798 ("Verified Paseo comparison and sharpened
mobile positioning") and feeds Missions 784-799 (the mobile competitive snapshot).

Every claim is tagged **[verified]** (read directly in source/docs, path cited) or
**[inferred]** (reasoned from verified facts, not directly read).

---

## 1. Factual architecture summary

### 1.1 Process model — confirmed, not assumed

Paseo is **not** Tauri. Desktop is **Electron**; mobile is **Expo/React Native**; everything
else is Node.js.

- Root `package.json` workspaces: `plugins`, `packages/expo-two-way-audio`, `packages/highlight`,
  `packages/plugin`, `packages/protocol`, `packages/client`, `packages/server`, `packages/app`,
  `packages/relay`, `packages/website`, `packages/desktop`, `packages/cli`
  (`/tmp/paseo-src/package.json:18-30`) **[verified]**.
- `packages/desktop/package.json` devDependency `"electron": "44.2.0"` **[verified]**; no Tauri
  dependency anywhere in the tree (`grep -r tauri` → no hits) **[verified]**.
- `packages/app/package.json`: `"expo": "^54.0.18"`, `"react-native": "0.81.5"` **[verified]**.
  `docs/architecture.md:111` confirms: "Cross-platform React Native app that connects to one or
  more daemons" — iOS, Android, web, and the same bundle powers the Electron desktop's web
  content (`CLAUDE.md:146-190`, the `isWeb`/`isNative`/`getIsElectron()` platform-gate table).
- The daemon (`packages/server`) is a plain Node.js process (`docs/architecture.md:22`, "Daemon
  (Node.js)"). No daemon sandboxing beyond OS user (see §1.9).
- `packages/relay` is a thin E2EE transport layer; the **production relay server is a separate
  Elixir service** (`getpaseo/paseo-relay`, not in this repo) — "The Cloudflare relay
  implementation in this monorepo is retained as legacy code and is not deployed"
  (`docs/architecture.md:183`) **[verified]**.
- Scale: `packages/server/src/**/*.ts` (excluding tests) ≈ 183k LOC; `packages/app/src/**/*.ts*`
  (excluding tests) ≈ 285k LOC; 75 files under `packages/server/src/server/agent/providers/`
  **[verified, wc -l / find counts]**. This is a large, well-resourced, multi-contributor project
  (CHANGELOG PR numbers run to #6445), not a side project — relevant context for how much of its
  surface is realistic to port at Commandem's single-maintainer scale.

### 1.2 Relay and end-to-end encryption

Documented in `SECURITY.md:16-45` and `docs/architecture.md:171-185`, implemented with
`tweetnacl` (`packages/relay/package.json`: `tweetnacl ^1.0.3`, `ws`, `base64-js` — no custom
crypto) **[verified]**.

- **Key exchange**: daemon generates a persistent Curve25519 keypair on first run, stored at
  `$PASEO_HOME/daemon-keypair.json` mode `0600`. Each phone connection generates a **fresh
  ephemeral** Curve25519 keypair and sends `e2ee_hello`. Curve25519 ECDH derives a shared key;
  payloads are NaCl `box` (XSalsa20-Poly1305), format `[24-byte nonce][ciphertext]`
  **[verified, SECURITY.md:22-27]**.
- **Pairing**: the daemon's public key travels in the **URL fragment** of the pairing link
  (`https://app.paseo.sh/#offer=...`), which browsers never send to the server, so the hosted
  `app.paseo.sh` page never sees the key **[verified, SECURITY.md:23]**. QR code or copy-link.
- **What the relay can see**: IP addresses, timing, message sizes, session IDs, and the plaintext
  `e2ee_hello`/`e2ee_ready` handshake frames (public keys only). It cannot read content, forge
  messages, or derive keys **[verified, SECURITY.md:29]**.
- **Honest gaps the docs themselves disclose**: within a live session, "replay protection is not
  yet implemented; the protocol uses random nonces and does not track nonce reuse or message
  counters" (cross-session replay is blocked because each session derives fresh keys, but
  same-session replay is not yet guarded) **[verified, SECURITY.md:39]**. A daemon password, when
  set, is optional for older mobile builds in the current release ("this release still admits
  relay clients that send no credential") **[verified, SECURITY.md:45]**.
- Local (non-relay) daemon trust: binds `127.0.0.1` by default; without a password "anything that
  can reach the daemon socket can control the daemon" — explicitly including other OS users via
  loopback and some forwarding tools **[verified, SECURITY.md:49]**. An optional bcrypt-hashed
  shared-secret password is available (`auth.password` / `PASEO_PASSWORD`). A per-run
  `$PASEO_HOME/local-credential` (mode 0600, written fresh each run, removed on shutdown) lets
  same-machine CLI/desktop auto-authenticate; the doc is explicit that "a same-user process can
  read this credential, so the password protects against network clients and other OS users, not
  processes running as the daemon user" **[verified, SECURITY.md:53]**.
- DNS-rebinding defense: `Host` header allowlist on every HTTP request and WS upgrade
  (`localhost`, `*.localhost`, literal IPs by default; configurable via `hostnames` /
  `PASEO_HOSTNAMES`) **[verified, SECURITY.md:69-73]**.

### 1.3 Agent adapter layer

Two adapter patterns, not one uniform ACP layer. Interfaces defined in
`packages/server/src/server/agent/agent-sdk-types.ts` (`AgentClient`, `AgentSession`) and
documented in `docs/providers.md` **[verified]**:

- **ACP (Agent Client Protocol)** — the *recommended* path for new providers: subclass
  `ACPAgentClient` (`.../agent/providers/acp-agent.ts`), which owns process spawn, stdio
  transport, session lifecycle, streaming, permissions, model discovery. Built-in ACP users:
  Copilot (`copilot-acp-agent.ts`), `GenericACPAgentClient` for user-defined `extends: "acp"`
  custom providers, and `Cursor` via a generic ACP wrapper **[verified, docs/providers.md:39-54]**.
  The **42-entry ACP catalog** (Agoragentic, Amp, Auggie, Cline, Cortex Code, Cursor, Gemini CLI,
  GitHub Copilot, goose, Grok, Junie, Kilo Code, Qwen Code, TRAE, …) is a one-click CLI install
  from the app, listed in `public-docs/supported-providers.md:61-102` **[verified, 42 bulleted
  entries by `grep -c`]**.
- **Direct** — implement `AgentClient`/`AgentSession` yourself when the CLI doesn't speak ACP.
  Core direct providers: `claude` (`providers/claude/agent.ts`), `codex`
  (`codex-app-server-agent.ts`), `opencode`, `pi`, `omp` **[verified, docs/providers.md:56-60]**.
  Claude's provider imports the **official `@anthropic-ai/claude-agent-sdk`** directly
  (`packages/server/package.json`: `"@anthropic-ai/claude-agent-sdk": "0.3.246"`, plus
  `"@anthropic-ai/sdk": "^0.104.2"`) **[verified]** — Paseo talks to Claude Code through
  Anthropic's own published Agent SDK, not by shelling the CLI and parsing `stream-json`.
- **Not every agent uses ACP or a per-CLI parser uniformly** — it's genuinely mixed: 6 native
  built-ins (Claude, Codex, Copilot, OpenCode, Pi, OMP, per `docs/architecture.md:429`), plus
  plugin-shipped providers (Antigravity, Muse Code — `plugins/<id>/` via
  `@getpaseo/plugin/server/provider`), plus the 42 ACP-catalog CLIs, plus user-defined custom
  providers via `extends: "acp"` or `extends: "pi"` **[verified, docs/custom-providers.md
  referenced, docs/providers.md:6-23]**.
- **Approvals/permission prompts per agent**: normalized to a single
  `agent_permission_request`/`agent_permission_resolved` wire pair
  (`docs/architecture.md:279`, `packages/app/src/contexts/session-context.tsx:507-577`)
  **[verified]**, but the *underlying* mode mapping is honestly disclosed as per-provider and
  uneven:
  - **Antigravity has no permission mode at all** — Paseo launches `agy` with
    `--dangerously-skip-permissions` because "Antigravity cannot ask for permission when another
    app drives it. Every tool call, including shell commands, runs without asking."
    **[verified, public-docs/supported-providers.md:28-33]**. This is a vendor limitation, not a
    Paseo choice, and Paseo discloses it with a per-session warning — but it is a real gap in
    the "normalized approvals" story.
  - **ACP permission dialogs can themselves be multi-choice** ("Agents can therefore encode a
    single-choice question as multiple options of the same allow kind. Auto-accept does not
    resolve those chooser requests; they always wait for the user.")
    **[verified, docs/providers.md:47]**.
  - Pi's RPC extension dialogs (`select`/`input`/`editor`/`confirm`) are bridged into the same
    permission-question UI, including chained dialogs (e.g. a select followed by an optional
    comment) **[verified, docs/providers.md:90]**.
  - OpenCode exposes a native "always allow" per-tool option surfaced through Paseo's permission
    UI (`.../providers/opencode/v2/permissions.ts`) **[verified]** — but this is provider-native
    state, not a Paseo-owned, cross-provider persisted policy grant.

### 1.4 Worktree management

Documented end-to-end in `public-docs/worktrees.md` **[verified]**:

- A worktree is one *kind* of workspace (`isolation: "worktree"`); workspaces are the general
  concept. Worktrees live under `$PASEO_HOME/worktrees/<hash-of-source-checkout>/<slug>/`
  (configurable root via `worktrees.root`).
- Three creation modes: `branch-off` (new branch off a base, e.g. `origin/main` — the doc
  explicitly warns to prefix with the remote because local `main` may be stale), `checkout-branch`
  (existing branch), `checkout-pr` (a PR number, auto-detects forge or `--forge <name>`).
- `paseo.json` in the repo root (read from the **committed** base-branch version, so dirty
  branches can't inject config) declares `worktree.setup`/`worktree.teardown` shell scripts,
  named `scripts` (plain, run on demand) and `scripts.*.type: "service"` (daemon-supervised
  long-running processes with auto-assigned or range/portScript-allocated ports, plus a **built-in
  reverse proxy** at deterministic hostnames like
  `http://<script>--<branch>--<project>.localhost:<port>`, with WebSocket upgrade support).
  Services on the same workspace can discover each other's ports/URLs via
  `PASEO_SERVICE_<NAME>_PORT`/`_URL` env vars.
- `setup`/`teardown` get `$PASEO_SOURCE_CHECKOUT_PATH` to reach the original checkout (for
  untracked `.env`, caches). Auto-opened terminals are declarable per worktree.
- Lifecycle: create workspace → setup hooks run → agents run → review diff → merge or archive →
  teardown runs → worktree directory removed when the **last** workspace using it is archived.
- MCP/CLI exposure: `create_workspace` tool, `paseo workspace create --isolation worktree ...`,
  `paseo run --new-workspace worktree --worktree-mode branch-off ...` **[verified, mcp.md:105-114,
  worktrees.md:264]**.

### 1.5 Mobile app

**Framework**: Expo/React Native 0.81.5, Expo Router navigation, same codebase drives iOS,
Android, web, and (as `.electron.*` file variants) the Electron desktop's embedded web content
**[verified, §1.1]**.

**Push notifications**:
- Server side: `packages/server/src/server/push/push-service.ts` posts batches of ≤100 messages
  to **Expo's hosted push relay**, `https://exp.host/--/api/v2/push/send`
  (`push-service.ts:24-25,40-60`) **[verified]**. Invalid/expired tokens
  (`DeviceNotRegistered`/`InvalidCredentials`) trigger automatic token revocation
  (`push-service.ts:93-106`).
- Client side: `packages/app/src/push-notifications/` with native/web split
  (`index.native.ts`, `index.web.ts`), ~110 LOC of subscription logic
  (`internal/subscriptions.ts`) **[verified, file sizes]**.
- **Security-relevant observation**: push payload (title/body/data) transits Expo's cloud relay
  in the clear relative to Paseo — this is *not* covered by Paseo's own E2EE relay design (§1.2).
  The push payload content and routing is a **different trust boundary** than the WebSocket/relay
  channel, and the docs don't call this out explicitly in SECURITY.md **[inferred from source;
  the gap itself is not discussed in SECURITY.md, which only covers the WS/relay channel]**.

**Offline/caching**: `packages/app/src/runtime/replica-cache/` is "typed storage behind the
directory and timeline owners. It never observes or mutates `SessionStore`"
(`docs/architecture.md:117`) **[verified]**. The directory-sync model is sophisticated:
per-entity monotonic sequences, a daemon that "retains only the latest projection per entity and
bounded tombstones, not an event log," cache-first consumer reads that reconcile over the network
path without the caller choosing memory/cache/network explicitly, and persisted accepted commits
sharing one storage transaction with the checkpoint (`docs/architecture.md:118-150`)
**[verified]**. This is a materially more sophisticated offline/sync model than a simple
request-cache — it's closer to a local-first sync engine (sequence numbers + tombstones +
snapshot-on-stale-cursor).

**Approval UX**: permission requests surface as `agent_permission_request` wire messages, handled
in `packages/app/src/contexts/session-context.tsx` (`NotificationPermissionRequest` type,
lines 149-167, 297-307, 564-577) **[verified]**. No dedicated "permission card" component file
was found by name search (`grep` for `PermissionCard`/`QuestionCard` found no hits outside
`session-context.tsx`), suggesting the permission UI is folded into the general timeline/toast
system rather than a standalone review surface — **[inferred, absence of a dedicated component
file; not confirmed by reading the render path itself]**.

**Diff review**: a dedicated, non-trivial subsystem: `packages/app/src/git/diff-pane.tsx` is
called out in `docs/architecture.md:419` as "the canonical wiring site" distinguishing
directory-backed git state (shared across workspaces on the same `cwd`, keyed by
`(serverId, cwd)`) from workspace-owned state (review draft comments, working-diff comparison,
composer attachments — keyed by `workspaceId`) **[verified, architecture.md:394-423]**. Roadmap
Mission 790 ("Phone: inline diff comments and stage or discard hunks") notes Commandem's iOS diff
viewer is currently read-only while Paseo's is not — this is **[inferred/accepted as given]** from
the Mission text, not independently re-verified against the running app (no app was installed per
task constraints), but `packages/app/src/review/store.ts` (`buildReviewDraftKey`,
`docs/architecture.md:413`) **[verified]** confirms draft review comments are a real, modeled
feature server-and-client side, which corroborates the Mission's premise.

### 1.6 Voice — local speech engine identified

`public-docs/voice.md` plus `packages/server/package.json` dependency
`"sherpa-onnx-node": "1.12.28"` **[verified]**:

- **Local STT**: `parakeet-tdt-0.6b-v2-int8` (English-only default) or
  `parakeet-tdt-0.6b-v3-int8` (25 European languages, auto-detected). **Local TTS**:
  `kokoro-en-v0_19`. Both run as ONNX models via `sherpa-onnx-node`, CPU by default, downloaded
  on first daemon start into `$PASEO_HOME/models/local-speech` **[verified, voice.md:21-30]**.
- Voice LLM orchestration reuses whatever agent provider (claude/codex/opencode) is already
  configured — "Paseo reuses agent providers already installed and authenticated on your
  machine... This keeps credentials and execution in your environment and avoids introducing a
  separate cloud-only voice stack" **[verified, voice.md:15-17]**.
- OpenAI is an explicit opt-in alternative for STT/TTS (`providers.openai.stt`/`.tts`, falling
  back to `OPENAI_API_KEY`/`OPENAI_BASE_URL`) **[verified, voice.md:77-106]**.
- MCP stdio bridge is the tooling path for voice tool-calling (`voice.md:24`).
- Honest operational-risk note **in Paseo's own docs**: "Voice mode can launch and control
  agents. Treat voice prompts with the same care as direct agent instructions, especially when
  specifying working directories or destructive operations." **[verified, voice.md:129]**.

### 1.7 MCP surface

`packages/server/src/server/agent/mcp-server.ts` is a "thin MCP adapter that registers the Paseo
tool catalog with the MCP SDK" (`docs/architecture.md:86`) **[verified]**. Critically: **Paseo
tools are NOT implemented as MCP tools internally** — they live in a transport-neutral catalog
under `packages/server/src/server/agent/tools/`, and MCP is "only the fallback adapter"
(`docs/providers.md:66`) **[verified]**. Providers that can accept native tool definitions
(`supportsNativePaseoTools: true`) get the catalog directly and the internal MCP server is
stripped from their launch config to avoid double-registering tools.

Tool catalog (`public-docs/mcp.md`, **[verified]**): agent lifecycle (`create_agent`,
`send_agent_prompt`, `cancel_agent`, `archive_agent`, `kill_agent`, `update_agent`,
`get_agent_status`, `get_agent_activity`, `set_agent_mode`), workspaces (`create_workspace`
— worktree/branch-off/checkout-pr, `list_workspaces`, `rename_workspace`, `archive_workspace`),
workspace scripts (`list/start/stop_workspace_script`), terminals, **schedules and heartbeats**
(two parallel cron-backed tool families, `create_schedule`/`create_heartbeat` etc.), agent
profiles (`list_profiles` — notes field used for orchestrator delegation), providers
(`list_providers`/`list_models`/`inspect_provider`), permissions
(`list_pending_permissions`/`respond_to_permission`), browser automation (opt-in), and a `speak`
voice tool. Per-provider tool policy is configurable (`paseoTools.disabledTools` /
`paseoTools.enabled: false` per provider id) — explicitly **not** a security boundary: "This
setting limits the catalog presented to an agent. It is not a security boundary for an agent that
can access the host through a shell." **[verified, mcp.md:72-74]**.

### 1.8 Plugins

`docs/plugins.md` **[verified]**. Full-code JS/TS plugins (not Paseo's own source-visible,
single-file-script model — see §4 contrast with Commandem):

- Explicit non-sandboxed trust model: "**Trust every plugin you add.** `paseo plugin add` and
  `paseo plugin install` mean 'I trust this codebase.' Plugins are unsandboxed: server code and
  preparation commands run with the daemon user's access on the daemon host, and client
  contributions run inside Paseo." **[verified, plugins.md:7]**.
- `index.server.ts` runs in a subprocess per plugin; `index.client.tsx` runs inside every
  connected app. Strict SDK import-boundary rules (server code can't reach React, client code
  can't reach Node, enforced by a compiler check) **[verified, plugins.md:246-280]**.
- Three install sources: a local directory (`paseo plugin install /path`), a Git repo
  (`git:owner/repo[:subpath]`, optional `--ref`, declared `build` argv-array preparation
  commands — no shell strings, run without a shell), or a **registry**
  (`paseo plugin add owner/slug` — pulls a reviewed artifact from `paseo.sh/plugins`; `search`,
  `install`, `publish` against `PASEO_PLUGIN_REGISTRY`) **[verified, plugins.md:9-220]**.
- Contribution surfaces: RPCs, native app surfaces (sidebar items, header buttons, composer
  pills, timeline item renderers, slash commands, composer attachment sources, settings screens,
  themes), and **providers** (a plugin can register a whole new agent provider, including ACP via
  `runAcpProvider`) **[verified, plugins.md:88-497]**. Antigravity and Muse Code ship as
  built-in plugins following exactly this provider-registration contract
  (`docs/providers.md:6-23`).

### 1.9 Schedules / automation — "Hub"

Two distinct local primitives plus one cloud-adjacent trigger system:

- **Schedules** (`server/schedule/`, `docs/architecture.md:90`): cron-based, start a *new* agent
  each run, inspectable/pausable/resumable/run-once/deletable **[verified]**.
- **Heartbeats**: cron-backed prompts sent back into one *existing* agent so it reassesses and
  continues — deliberately ephemeral (create/delete only over MCP; CLI can only update the cron
  period) **[verified, public-docs/schedules.md, mcp.md:138-156]**.
- **Hub** (`docs/hub.md`, `public-docs/hub/security.md`): an **explicit opt-in** outbound
  connection from one daemon to one Hub, triggered only by `paseo hub connect`. Hub has **zero**
  daemon permissions by default; the `hub.execute` permission (granted explicitly) lets
  GitHub/Slack/Discord/Linear-triggered workflows create workspaces and run agents
  **[verified, hub.md:20-27]**. Hub's own security doc is unusually candid: "Hub authenticates
  triggers, selects workflows, and dispatches agents. **It does not sandbox the provider process
  or make external text safe.**" and "Hub defines no common sandbox abstraction" — guardrails are
  pushed down to **provider-native** per-agent config (Codex `sandbox_mode`/`approval_policy`,
  Claude `disallowedTools`+`sandbox.enabled`, OpenCode `permission.{read,edit,bash,...}`), hand
  authored per named agent in `.paseo/hub.yml`, with the explicit caveat "Provider policy does
  not replace OS filesystem or network isolation. Test the exact provider version and host
  combination you will run." **[verified, public-docs/hub/security.md:9-186]**. There is no
  cross-provider unified floor — the user re-derives an equivalent restriction set per provider,
  by hand, per Hub environment.

### 1.10 The handoff skill

`skills/paseo-handoff/SKILL.md` **[verified, full file read]**. A markdown skill (Claude
Code/Anthropic skill format — `name`/`description`/`user-invocable` frontmatter) that:

- Instructs the agent to read agent profiles (`list_profiles`) before picking a receiving agent,
  pick isolation (plain workspace vs. a new worktree with a derived branch name), and build a
  **fully self-contained briefing** with a fixed template: Task / Context / Relevant files /
  Current state / What was tried / Decisions / Acceptance criteria / Constraints.
- Explicitly preserves task semantics by type ("Investigate-only → 'DO NOT edit files.' Fix →
  'implement the fix.' Refactor → 'refactor, not rewrite.'").
- Launches via `create_agent` with a `[Handoff] <task>` title and the briefing as
  `initialPrompt`, landing in the **subagents track** (a UI concept — a child-agent panel near
  the composer) rather than a new top-level agent, and the skill is told **not** to wait or poll.
- A sibling skill, `skills/paseo-committee/SKILL.md` **[verified, full file read]**, is
  structurally close to Commandem's `commandem audit --judges` committee-audit verb: two agents
  "from contrasting provider families," both get the same analysis-only prompt (hard rule: a
  fixed "do NOT edit, create, or delete any files" suffix appended to every committee-member
  prompt), run in parallel, and a coordinating step resolves disagreements and reports consensus.
  Unlike `commandem audit`, this lives as a **prompt-level skill the orchestrating agent
  executes itself** via MCP tool calls (`create_agent` x2), not as a CLI verb with its own
  dry-run/`--execute`/receipts machinery.

### 1.11 Testing approach

`docs/testing.md`, `docs/qa.md` **[verified, both fully read]**. Notable disciplines:

- **Two test categories, no others**: (1) unit tests with injected ports/adapters and in-memory
  fakes — explicitly bans `vi.mock`, `vi.spyOn` of own exports, JSDOM, RN test renderer,
  monkey-patched globals ("If a test needs any of those, the production module is missing a
  port"); (2) real end-to-end tests against a real daemon/network/browser. "Anything in between
  ... is slop on its way out." **[verified, testing.md:236-243]**.
- File-suffix-routed test categories: `*.test.ts(x)` (unit), `*.browser.test.ts` (real headless
  Chromium via Playwright), `*.e2e.test.ts` (real daemon), `*.real.e2e.test.ts` (hits a real
  provider, needs live creds, explicitly **not** gated by env-var skip — "Live provider smoke
  tests belong in `*.real.e2e.test.ts`, not `*.test.ts`, even when guarded by environment
  variables") **[verified, testing.md:160-175]**.
- A packaged-desktop smoke test launches the **real installed `.deb`/AppImage/RPM**, connects to
  the real Electron renderer over the Chromium debugging protocol, and asserts sandbox posture
  (`NoNewPrivs: 1`, `Seccomp: 2` in `/proc`) on Ubuntu 24.04 under both AppArmor-restricted and
  unrestricted user-namespace configurations **[verified, testing.md:106-121]** — a materially
  deeper release-integrity check than Commandem's own `make verify-install`/`verify-architectures`
  (which check code-signing/arch, not sandbox posture, since Commandem has no Linux sandboxed
  release artifact).
- `docs/qa.md`: PR evidence bar is four questions (works well / regresses anything / tested on
  every affected platform / automated coverage that's real), with an explicit platform matrix
  table (iOS/Android/Web/macOS/Windows/Linux) contributors fill in per PR **[verified, qa.md:1-63]**.
- Explicit prohibition on running full test suites locally ("heavy and will freeze the machine")
  — push to CI for full-suite confidence instead **[verified, CLAUDE.md:122-127, testing.md:182-191]**.

### 1.12 Security-relevant summary (what the daemon exposes)

- **No telemetry**: confirmed both by explicit doc claims ("No Paseo telemetry, tracking, or
  forced account" — `docs/product.md:46`, `README.md:51`, `public-docs/why.md:43`) **and** by the
  absence of any telemetry SDK (`posthog`/`sentry`/`mixpanel`/`amplitude`) in any
  `package.json` across the entire monorepo **[verified, grep across all package.json files,
  zero hits]**.
- **Auth**: optional bcrypt-hashed shared password for the local daemon; Curve25519/NaCl E2EE for
  the relay path; a semantic, additive-only permission model
  (`docs/permissions.md`, **[verified]**): `daemon.read`, `daemon.manage`, `tunnel.manage`,
  `access.manage`, `workspace.read`, `workspace.write`, `workspace.manage`, `automation.manage`,
  `hub.execute`. "Permissions are additive allows. Missing authority denies the operation. Do not
  add deny precedence." Owner/operator/viewer are UI presets expanded to explicit permissions at
  grant time, never persisted as roles **[verified, permissions.md:34]**.
- **Sandboxing**: none at the daemon/process level beyond "run it in a Docker container" (the
  official image runs as a non-root `paseo` user; "The container is the isolation boundary for
  agents" — `docs/docker.md:184-186`) **[verified]**. No seatbelt/sandbox-exec/gVisor/Firecractor
  equivalent for a bare-metal daemon install was found (`grep` for those terms returned zero
  hits outside the `SECURITY.md`/`hub/security.md` prose above) **[verified, negative search]**.
  Guardrails for unattended/Hub-triggered execution are **entirely provider-native, hand-
  configured per named agent**, with the docs repeatedly and honestly stating this is not a
  sandbox (§1.9).
- **HTML-preview sandboxing** is a genuinely careful, narrowly-scoped mitigation: opaque-origin
  iframe, CSP blocking remote fetch/script/frames, storage/cookie APIs throw inside it, and the
  docs **disclose the one known residual gap** (a sandboxed document can still navigate itself,
  leaking page contents + IP via an exfil redirect, because `navigate-to` CSP was dropped from
  CSP Level 3) rather than overclaiming containment **[verified, SECURITY.md:75-85]**.
- No redteam/escape-rate measurement artifact was found (no `docs/*-escape-rate*`,
  `internal/redteam`-equivalent, or labelled-corpus accuracy claim for the guardrail/permission
  system) **[verified, negative search across docs/, public-docs/, and server source for
  "redteam"/"escape rate"/similar terms]**.

---

## 2. Ideas worth taking — ranked by value to Commandem

Each item names the Commandem file/verb/Mission it would change. Apache-2.0 requires attribution
for *copied* code/text, not ideas — nothing here proposes copying Paseo source; where a specific
algorithm (e.g. the E2EE handshake) is worth reusing as a protocol, attribute Paseo/paseo-relay in
the commit message and any design doc, per Apache-2.0 §4(b)-(c) (state changes, retain notices).
None of the below requires copying code since Commandem is Go and Paseo is TypeScript.

### 1. Device-scoped push notification tokens + explicit dedup discipline (High value, cheap)

**Maps to**: Mission 784 (iOS push/APNs). Paseo's push design is small (609 LOC total across
server+client, §1.5) and the two things worth lifting as *patterns* (not code) are: (a) automatic
dead-token pruning keyed off the push provider's own error codes
(`DeviceNotRegistered`/`InvalidCredentials` → revoke, `push-service.ts:93-106`), which Mission 784
should bake into the Go APNs sender from day one rather than retrofitting; (b) the explicit
separation Paseo's docs *don't* draw but should have — push payload content transits a third-
party relay (Expo's) outside the app's own E2EE boundary (§1.5). Commandem's existing web-push
(VAPID, self-hosted, per CLAUDE.md "WEB PUSH ... SHIPPED") already avoids this by not routing
through a third party at all. **Mission 784 should explicitly record, as an acceptance criterion,
that the APNs payload stays minimal (a deep link id, not event content) since Apple's push relay
is itself a third party the way Expo's is for Paseo** — this is a concrete, evidenced lesson from
reading Paseo's design, not a guess.

### 2. Worktree service ports + deterministic reverse-proxy hostnames (High value, moderate cost)

**Maps to**: `internal/worktree` (Commandem's orchestrate/conduct/autopilot `--worktree` isolation)
and indirectly to the `run`/`check_command`/`deploy_command` manifest fields. Commandem's
worktrees are currently throwaway (one agent run, one branch, reviewed and merged/discarded) —
useful for isolating *agent edits*, but there's no equivalent of Paseo's `paseo.json`
`scripts.*` service model: named dev-server scripts, auto-assigned or ranged ports, and a
built-in reverse proxy at a deterministic hostname
(`http://<script>--<branch>--<project>.localhost:<port>`) so **N parallel worktrees can each run
`npm run dev` without colliding on port 3000** and the agent/you can `curl` a stable URL per
worktree. This is directly useful for Commandem's `orchestrate --worktree`/`autopilot --worktree`
+ `--verify "<command>"` pattern: today `--verify` runs a command and checks exit code; it has no
notion of "start this worktree's dev server on an isolated port and hit it." A lightweight Go
port-allocator + reverse-proxy-by-hostname (stdlib `net/http/httputil.ReverseProxy`, no new dep)
living in `internal/worktree` would let `--verify` target a live URL instead of only a shell exit
code — directly useful for the `analyze --against <url>` design-verify pipeline too, which
already screenshots a dev-server URL (`internal/webshot`) but currently assumes the caller
started it and knows the port.

### 3. COMPAT-tagged back-compat shims as a greppable backlog (Low cost, durable payoff)

**Maps to**: Commandem's own contract-resilience doctrine (CLAUDE.md "Contract resilience"
section) and specifically `internal/stream`'s `SchemaVersion` bump rule. Paseo's protocol
discipline (`CLAUDE.md:138-142`, `docs/protocol-compatibility.md`) tags every backward-compat
shim at the exact deletion site: `// COMPAT(name): added in vX, remove after <date>`, with
`rg "COMPAT\("` as the literal cleanup backlog — "untagged back-compat is permanent by accident."
Commandem already has the harder half of this discipline (schema-version ceilings, quarantine-
corrupt, the `contract/vocab.json` single source of truth for wire enums) but has no equivalent
grep-able "this shim has an expiry" convention for e.g. the stream `schema_version` migrations or
the `agentdef` TOML/YAML/JSON codec (`08c97117`, recent commit) back-compat paths. A one-line
`// COMPAT(name): added vX.Y, remove after <date>` convention costs nothing and closes a real gap
(Commandem's own doc admits SchemaVersion is 2 "today" with no tracked removal dates for past
shims).

### 4. Per-device/per-principal permission scoping for the web/control surface (Medium value, non-trivial cost)

**Maps to**: `cmd/commandem/web.go`, `cmd/commandem/httpauth.go`, the `commandem pair` verb.
Paseo's permission model (`docs/permissions.md`, §1.9) separates **principal** (durable identity)
from **credential** (what proves a device represents it) from **grant** (which permissions), with
permissions like `workspace.read` vs `workspace.write` vs `tunnel.manage` vs `access.manage`
addressable independently per paired device. Commandem's `commandem pair` already mints
per-device revocable tokens (`devices.json`, hash-only, per CLAUDE.md), which is structurally
close — but the gate on *mutating* actions today is one global `--allow-dispatch` flag on the
whole web server, not a per-device permission. A natural, incremental extension: let `pair`
optionally mint a **read-only** token (status/queue/recall only) vs a **dispatch** token
(ack/snooze/open/run/stop), so a visitor's phone or a less-trusted device can be paired
read-only without widening the whole server's `--allow-dispatch` posture. This is not yet on the
roadmap (Missions 784-799 don't cover it) — it's closest in spirit to Mission 795 (iOS app lock)
but addresses a different boundary (server-side scoping vs client-side lock) and is worth a new
Mission rather than folding into 795.

### 5. Verified-attribution note on the E2EE handshake shape (informational, not code)

**Not mapped to a Mission** — a documentation note, not a build item. Commandem has no remote-
pairing/E2EE surface today (the web dashboard is bearer-token + optional VAPID push, not an
E2E-encrypted session layer), so there's nothing to port directly. But *if* Commandem ever adds a
genuinely untrusted-relay remote-access mode (the fleet/Outpost docs mention nodes you own, not a
third-party relay, so this is speculative), Paseo's specific choice — persistent server-side
Curve25519 keypair + fresh ephemeral client keypair per connection + public key in a URL
*fragment* so the pairing landing page never sees it — is a clean, already-reviewed pattern to
cite (with attribution per Apache-2.0) rather than re-derive. Flagging this now so it isn't
reinvented from scratch if the Outpost/fleet model ever grows a public relay tier.

### 6. The `paseo-committee` skill's "fixed no-edit suffix on every prompt" habit (Low cost, direct parity check)

**Maps to**: `commandem audit --judges claude,local --execute` (phase 416, per CLAUDE.md). Both
systems independently arrived at the same shape (two contrasting-model judges, analysis only,
synthesized disagreement). One concrete difference worth checking: Paseo's skill hard-codes a
literal suffix appended to **every** committee-member prompt ("This is analysis only. Do NOT edit,
create, or delete any files. Do NOT write code.") as a belt-and-suspenders instruction-level
constraint, separate from whatever tool-level denylist the committee agents run under. Worth
confirming `commandem audit`'s prompt construction (wherever it lives, likely
`internal/` audit code) does the same — an instruction-level "do not edit" alongside the
tool-level floor is cheap and catches the case where a judge is run with looser tool permissions
than intended.

---

## 3. Where Commandem is already stronger (evidenced both sides)

- **Fleet-wide attention fusing non-agent signals.** Paseo's closest analog to Commandem's
  `rules.Bucket`/`commandem status` is `deriveAgentStateBucket`
  (`packages/app/src/utils/sidebar-agent-state.ts`, §1.12-adjacent) — a 5-state bucket
  (`needs_input`/`failed`/`running`/`attention`/`done`) that is **[verified] scoped entirely to
  agent-session state** (`AgentStateBucketInput`). No file or doc in the clone references git
  ahead/behind counts, CI status, HTTP/link/vulnerability monitoring, or roadmap staleness feeding
  into that bucket — a `grep` for "cross-project" across `docs/`, `public-docs/`, and both
  `packages/server/src` and `packages/app/src` TypeScript source returned a single hit, an
  unrelated Hub triggers doc **[verified, negative search]**. Commandem's `rules.Bucket` fuses
  git/gh/claude/vscode/monitor/links/vulns/health into one ranked urgency view
  (`internal/rules`, `internal/snapshot`) — a structurally different and broader claim than
  Paseo's per-agent state, which is honest and real but narrower in scope by design (Paseo is an
  "agentic development environment," per `public-docs/why.md:11`, not a cross-project command
  center).
- **Cross-project memory.** No equivalent of `internal/memory`/`commandem recall`/`--seed` was
  found anywhere in Paseo — agent profiles' `notes` field (§1.7) is a static, hand-written
  per-profile string used for orchestrator delegation, not a searchable corpus of **lessons
  extracted from past sessions across repos** **[verified, no memory/recall/learn-from-history
  concept found in docs or server source]**.
- **A unified, editable cross-agent guardrail floor with a disclosed liftable/non-liftable
  split.** This is the single clearest, most evidenced gap. Paseo's own Hub security doc states
  outright: "Hub defines no common sandbox abstraction" and guardrails are provider-native,
  hand-configured per named agent in `.paseo/hub.yml`, with explicit per-provider schemas
  (`disallowedTools` for Claude, `sandbox_mode` for Codex, `permission.*` for OpenCode) that the
  user must independently keep equivalent across providers **[verified, §1.9]**. Commandem's
  `internal/policy` (`agents.RiskyToolDenylist`, `policy.HardFloor()`) is a single editable floor
  applied uniformly across claude/codex/gemini, with a named liftable/non-liftable split
  (`unsafe_allow` for the liftable remainder, a hard floor that's "never liftable, by any
  source" except an explicit, disclosed owner posture) and a pinned-at-authorization-time
  mechanism closing a specific self-escalation hole (the 2026-07-24 incident recorded in
  CLAUDE.md). Nothing comparable — a single cross-provider contract, let alone a documented
  self-escalation closure — exists in Paseo's architecture.
- **Measured guardrail/retrieval accuracy as a shipped artifact.** Commandem ships
  `internal/redteam` (`docs/guardrail-escape-rate.md`), `internal/rules`'
  `TestAttentionPrecision` (`docs/attention-precision.md`), and retrieval-quality baselines
  (`docs/retrieval-quality.md`, `docs/router-accuracy.md`) — labelled corpora scoring the real
  policy/attention/router code, gated in CI. No equivalent labelled-accuracy artifact exists in
  Paseo; its QA discipline (`docs/qa.md`) is rigorous about *evidence per PR* (screenshots,
  before/after numbers, platform matrices) but does not measure systemic properties like
  guardrail bypass rate or attention-policy precision/recall against a corpus
  **[verified, negative search for "escape rate"/"precision"/"recall" as a measured artifact;
  the project's own rigor is real but aimed at a different target: per-PR correctness, not
  systemic policy accuracy]**.
- **Dollar/token-cost accounting with cache-aware, per-model breakdown.** Commandem's `tokens`
  verb (`internal/tokens`) does cache-hit-rate-aware, per-model-family cost estimation with a
  documented detector-accuracy methodology (`docs/cache-hit-rate-detector-accuracy.md`,
  `docs/waste-detector-accuracy.md`). Paseo's "Usage" feature (CHANGELOG 0.11.0, confirmed by the
  CHANGELOG entries read in §1.1) shows quota windows and per-login usage, which is a real and
  useful feature, but nothing in the docs or CHANGELOG suggests a measured waste/routing-accuracy
  detector comparable to Commandem's `waste` verb **[inferred from CHANGELOG absence; not
  exhaustively verified against Paseo's Usage source, which was not read in full]**.

---

## 4. Where Paseo is stronger — honestly

- **Resourcing and surface breadth.** ~470k LOC of server+app TypeScript (excluding tests),
  native iOS/Android/Electron-desktop/web from one Expo codebase, a self-hostable Docker image, a
  separately-maintained Elixir relay service, a plugin **registry** with moderation, and a Hub
  cloud product — this is a funded, multi-contributor project (PR numbers to #6445) shipping at a
  pace and surface area a single-maintainer Go+Swift project cannot match feature-for-feature
  **[verified, §1.1]**. Commandem's honest response (already reflected in Mission 798's own
  framing) is to compete on the specific, narrower claims in §3, not on raw surface area.
- **Native Android and native-feeling cross-platform mobile from one codebase.** Commandem ships
  iOS native (SwiftUI) + a status-only PWA; Mission 799 ("Decide Android reach") is explicitly
  undecided. Paseo's Expo app gets iOS + Android + web + Electron-desktop-content from one
  TypeScript codebase, including dictation, diff review, and terminal access on Android today
  **[verified, §1.1, 1.5]**.
- **Officially-blessed deep SDK integration for Claude Code.** Paseo imports
  `@anthropic-ai/claude-agent-sdk` directly (§1.3) rather than shelling the `claude` CLI binary
  and parsing `stream-json` output plus a PreToolUse hook, which is Commandem's approach
  (`internal/agents`, `chat.go`). The Agent SDK is Anthropic's own published, intended-for-
  exactly-this-use library (distinct from the raw Messages-API `@anthropic-ai/sdk`, which
  Commandem's own doctrine correctly avoids per its ToS note on reverse-engineering internal
  protocols). **No equivalent official Go SDK for building on Claude Code's agent harness is
  referenced anywhere in Commandem's own dependency doctrine** — worth periodically re-checking
  whether Anthropic publishes one, since Paseo's choice suggests the CLI-shelling approach, while
  necessary today, is not the long-term-preferred integration shape **[inferred: Commandem's
  CLAUDE.md doesn't currently distinguish the Agent SDK from the raw API SDK in its "why no
  anthropic SDK" reasoning; this is a documentation nuance worth tightening, not a verified gap
  in behavior]**.
- **Worktree-as-a-feature depth** (service ports, reverse proxy, setup/teardown hooks, declared
  terminals) is more complete than Commandem's worktree model, which is purpose-built for
  throwaway agent-edit isolation rather than long-lived parallel dev environments (§2 item 2).
- **Local-first voice with a named, swappable ONNX STT/TTS stack and documented multi-language
  support** (§1.6) is more developed than anything in Commandem, which has no voice surface at
  all currently.
- **Plugin provider registration as a first-class extension point.** Paseo's plugin SDK lets a
  third party ship a genuinely new agent *provider* (Antigravity, Muse Code both do this) through
  a documented contract (`docs/plugins.md` §"Contribute a provider"), including ACP providers via
  `runAcpProvider`. Commandem's `internal/agentcli` adapter list (claude/codex/gemini/copilot/
  aider) is currently closed to new providers without a Commandem code change — there's no
  equivalent "ship your own provider as a plugin" extension seam.
- **Release-integrity testing depth for the packaged desktop app.** The real-`.deb`/AppImage/RPM
  smoke test that asserts sandbox posture via `/proc` flags under both restricted and
  unrestricted Linux configurations (§1.11) is more rigorous than anything Commandem's
  `make verify-install`/`verify-architectures` does (which check signing/arch, not runtime
  sandbox posture) — though this is partly because Commandem targets macOS first and has no
  Linux-sandboxed release artifact to test.

---

## 5. Things to avoid — bad patterns found in Paseo

- **"No common sandbox abstraction" for unattended/triggered execution is a real, disclosed
  weakness, not a feature to imitate.** Hub pushes all guardrail responsibility onto the user
  hand-authoring equivalent-but-differently-shaped provider-native restrictions per agent per
  environment (§1.9). This is easy to get subtly wrong (the user's `codex-worker` and
  `claude-restricted` examples in `public-docs/hub/security.md` are *not* equivalent policies —
  one disables web search, the other doesn't; one restricts the filesystem root, the other
  restricts tools) and the docs essentially admit this is a known gap rather than a design
  choice worth copying. Commandem should **not** follow this pattern when any future per-agent
  provider expansion happens — keep the single floor, generalize provider-specific mapping
  underneath it (as `agents.EffectiveDenylist`/`ChatOpts.Unattended` already do), rather than
  letting policy fragment per provider.
- **Push notification payloads routed through a third-party relay (Expo) with no documented
  content-minimization policy.** §1.5's observation: Paseo's own SECURITY.md thoroughly documents
  the WebSocket/relay E2EE boundary but is silent on the separate trust boundary the Expo push
  relay introduces. Don't replicate the silence — if Commandem's APNs sender (Mission 784) sends
  anything beyond a deep-link id in the payload, document that boundary explicitly in
  `docs/known-limitations.md` the way Commandem already does for other honest gaps.
  **Note: Apple's own APNs service occupies the same "third party sees the payload" role Expo's
  relay does for Paseo** — this is not an Expo-specific flaw to avoid, it's a generic
  push-notification-payload-size discipline Commandem should apply regardless of which vendor's
  push gateway it uses.
- **A provider that cannot ask for permission driven in full-access mode by default, with the
  warning living only in a per-session UI banner.** Antigravity/`agy` (§1.3) is launched with
  `--dangerously-skip-permissions` unconditionally because the underlying CLI has no permission
  API when driven externally. This is a vendor limitation Commandem will hit identically for its
  own Antigravity adapter (per `docs/antigravity-adapter-assessment.md`, referenced in CLAUDE.md)
  — the lesson from Paseo's handling is **not** "the warning banner is sufficient disclosure."
  Commandem's existing doctrine (require `--verify`, deny-by-default for unattended, refuse
  claude-only flags for non-claude agents) is already a stricter posture; keep it stricter rather
  than normalizing "full access, disclosed once" as acceptable for any agent lacking a real
  permission surface.
- **Mixing two cron-backed primitives (schedules vs. heartbeats) with asymmetric lifecycle APIs**
  (schedules get pause/resume/update/run-once/logs; heartbeats are create/delete only) is a
  defensible product decision in Paseo's docs but is a reminder for Commandem's own
  `triggers`/`automations` surface: an asymmetric API between two conceptually-similar primitives
  is a usability tax users pay forever. If Commandem ever adds a "heartbeat"-style continuation
  primitive alongside `commandem nudge`/`steer`, give it the same lifecycle verbs as its sibling
  rather than deliberately truncating it for "simplicity," unless there's a hard technical reason
  (Paseo's stated reason — ephemeral, MCP-only — is a design choice, not a constraint).

---

## Sources consulted (file paths, all under `/tmp/paseo-src/` unless noted)

`CLAUDE.md`, `SECURITY.md`, `README.md`, `docs/architecture.md`, `docs/providers.md`,
`docs/permissions.md`, `docs/plugins.md`, `docs/hub.md`, `docs/testing.md`, `docs/qa.md`,
`docs/docker.md`, `docs/product.md`, `public-docs/worktrees.md`, `public-docs/voice.md`,
`public-docs/mcp.md`, `public-docs/schedules.md`, `public-docs/orchestration.md`,
`public-docs/why.md`, `public-docs/supported-providers.md`, `public-docs/hub/security.md`,
`public-docs/connectivity.md`, `skills/paseo-handoff/SKILL.md`, `skills/paseo-committee/SKILL.md`,
`CHANGELOG.md`, `LICENSE`, `package.json` (root + `packages/{server,app,desktop,relay}`),
`packages/server/src/server/push/push-service.ts`,
`packages/app/src/utils/sidebar-agent-state.ts`,
`packages/app/src/contexts/session-context.tsx` (grep + targeted reads),
`packages/server/src/server/agent/agent-sdk-types.ts` (referenced, not fully read),
directory listings of `docs/`, `public-docs/`, `skills/`, `packages/server/src/server/agent/providers/`,
`packages/app/src/push-notifications/`.

Not read in full (budget/scope): `packages/protocol/src/messages.ts` (the actual wire schema
file, ~large), the full `packages/app/src/git/` review/diff implementation, Paseo's own test
suites, `public-docs/sdk/*`, `public-docs/hub/configuration/*`, website/marketing code.
