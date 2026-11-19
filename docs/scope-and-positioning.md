# Positioning, power-user test and scope boundary/evolution

> Moved verbatim from the root CLAUDE.md (original line ranges: 3541,4364). Unedited.

## Positioning (the thesis every feature is tested against)

**Commandem is the layer ABOVE the agents, not another agent.** Vendors own
ENGINES; Commandem owns *which engine, on which repo, under which rules, and
what needs you right now*. This is the same bet as "power users, not average
users" -- they are not two decisions, they are one (see below).

**The buyer, stated precisely: the developer with SPRAWL and a TRUST problem.**

- *Sprawl* (many repos / agents / machines / cloud surfaces) -> needs the layer
  above. A person with one repo and one agent does not.
- *Trust problem* (won't ship code to someone else's cloud; won't let an agent
  run unsupervised without a floor) -> needs sovereignty + the RiskyToolDenylist.

Both are power-dev traits; neither is an average-user trait. **Test every
capability against that one sentence.**

**Why vendor proliferation HELPS, not hurts.** Each new vendor surface (Cowork,
Claude Design, Cursor, the Outpost node, ...) is one more place your work lives
-- i.e. MORE of the fragmentation Commandem exists to solve. The more places
work lives, the more you need one place to see it all. So a vendor shipping an
orchestration or design surface is *evidence for* the thesis, not a threat to
it. Anthropic's Cowork will win the mass-market "hand off a task, check in from
my phone" convenience; that user was **never ours** and we do not chase them.
(The audience question already round-tripped once in 2026-07 -- a morning
decision widened the target to non-power users, the evening audit reversed it.
Do not re-litigate. Power devs remain the target.)

**What makes a layer-above defensible** (the only three things a vendor can't
copy):

1. **It spans what no vendor will span.** Anthropic will never show you Gemini's
   runs; Cursor will never show you Cowork's. Only a neutral layer can.
2. **It owns the surface they don't want.** Your local filesystem, your 40+
   repos, your git, your machine. Their products are cloud-shaped by necessity.
3. **It holds the state they can't.** Cross-project memory across ALL agents,
   the attention policy, your guardrails. That context compounds; it's yours.

**The pruning mandate this creates: ROUTE, NEVER REBUILD.** If a vendor does a
thing better, Commandem *dispatches to it* and *absorbs its output* -- it does
not reimplement it. (This is the older "Dispatch, don't reimplement" doctrine,
generalized from agent CLIs to whole products.) Concretely: Cowork becomes an
execution surface folded into `queue`; Claude Design becomes a provider on the
`design` MCP rung. **Kill any feature whose only pitch is "we can also do X."**
Commandem must never try to be the best place to DO the thing -- only the best
place to know what to do and route it. The moment it tries to out-chat Claude
or out-design Claude Design, it loses.

### THE POWER-USER TEST (the concrete gate every feature must pass)

The pruning mandate above is abstract. This is the yes/no filter that
operationalizes it. **For any feature, ask: "can plain `claude` do this?"**

- **YES** -> it is a CONVENIENCE. Don't market it, don't invest in it, and expect
  it to be commoditized (probably by Anthropic, probably soon).
**Do not build the moat from competitor absolutes.** As of the 2026-09-19
official-doc review, Codex has parallel subagents and managed worktrees; Claude
Code has independent agent teams, direct messaging, shared tasks, and hooks;
Copilot SDK has fleet mode; Antigravity has multi-folder projects, worktrees,
scoped permissions, scheduled tasks, and remote control; Cursor has local
worktrees plus parallel multi-repo cloud agents. `fleet-swarm-experiments` (internal, not in this repo)
links the dated sources.

Commandem's evidenced differentiation is the combination below:

| Axis | Commandem's current claim |
|---|---|
| **HETEROGENEOUS** | existing Claude, Codex, Antigravity, Gemini/API, and local adapters under one project-level policy model |
| **FLEET-WIDE** | one attention, queue, memory, and roadmap view across unrelated registered projects rather than one provider's project/workspace |
| **USER-OWNED** | orchestration state and tool execution stay on hardware the user controls; provider inference still sends the context required by that provider |
| **MEASURED** | reproducible batteries and receipts test Commandem's own completion, message, memory, and reviewer controls instead of asserting their safety |

Competitors can add overlapping capabilities. Re-run the official-doc matrix
before a public comparison and claim only the measured combination.

> Superseded (2026-11-06): chat is the main function of the product and is marketed; product shots and marketing center on it, overriding "never market it".

**The uncomfortable implication -- apply this honestly and some of our own verbs
FAIL it.** `commit` (draft a message), `explain`, `write-tests` -- claude does
those. Most pointedly: **`chat` is a PROXY to claude and is NOT a differentiator.**
Keep it (so you don't have to leave the window), but never market it, and never
spend cycles trying to out-chat Claude -- that is a race we lose by definition.
The features that PASS are the ones we already built and under-sell: cross-project
attention, the conductor, cross-project memory, the guardrail floor, the Outpost.

**One trust claim we CAN make (unlike the retracted "code never leaves your
machine"): Commandem NEVER needs root.** Zero sudo / privilege escalation
anywhere; the binary and all state are user-owned. A tool pitching "trust me with
unattended agents on your codebase" while asking for root would be absurd. Keep
it that way -- it's cheap, it's true, and it's checkable.

**The cross-view IS the product.** Not "you can chat here too", but *"across 44
repos, 3 agents, 2 machines and 1 cloud service: here are the 3 things that need
you."* Architecturally this promotes `internal/fleet` (Outpost phase 3) from a
feature to THE centerpiece pattern -- it generalizes from "remote Outpost
nodes" to "EXECUTION SURFACES" (local runs, Outpost nodes, Cowork tasks, next
thing), all folded into one queue + one attention view, namespaced. That
generalization is now CODE: `internal/execsurface` is the ExecutionSurface
interface both the local host (LocalSurface over agents.Store) and each remote
node (NodeSurface over fleet.Node) implement, merged through MergeRuns/
MergeReceipts into queue/attention/activity -- so absorbing a Cowork/Design task
API is implementing the interface once, not a new fold-in per call site.

**"Local-first" is about WHERE ORCHESTRATION RUNS, never about model quality.**
Two things were being conflated, and only one is a moat:

- *Local MODELS* (the `local` / `apple` providers): be realistic -- they are FAR
  behind frontier and will stay behind, even as they improve. They are a
  TOKEN-EFFICIENCY + privacy feature for TRIVIAL tasks only (commit messages,
  suggest chips, cheap classification), which is exactly what `EstimateComplexity`
  + `Route`'s cost-first band already does. **Never market on them.** A power dev
  reading "local-first" as "runs weak local models" is a turn-off, and rightly so.
- *Local ARCHITECTURE / sovereignty* (registry, policy, receipts, and tool
  execution remain user-owned; there is no required Commandem-hosted backend):
  THIS is the useful boundary, and it is orthogonal to model quality. Provider
  inference still receives the context required by that provider. The Outpost
  can run a frontier provider CLI on user-owned hardware, but no real node has
  yet been registered in this installation.

The claim is **frontier providers with a user-owned, provider-neutral governance
and evidence layer**. Do not say “your code never leaves your machine”: hosted
providers receive context, and current Cursor and Antigravity offerings also
document local or self-hosted execution. Say exactly which state and execution
surface remain user-owned.

**Accepted costs (do not flinch at these).** Depth over onboarding (optimize the
500th hour, not the first 5 minutes). The CLI is the product; the GUI is a view
(`--json` everywhere -- they will pipe it and cron it). Escape hatches, not walls
(`--force`, `--allow-web`, `POLARIS_NO_SANDBOX=1`: named, logged, opt-in -- trust
the user). The guided wizard stays a convenience, never the front door. TAM is
capped and growth is slow/organic (OSS/GitHub is the channel, not app stores).
Success is DEPTH OF USE, not signups: a small number of people who would be
genuinely wrecked without it.

## Scope boundary

Commandem coordinates coding projects and lightweight, folder-scoped document
workspaces. It does **not**:

- Replace beacon (beacon stays the alert/notification surface for long-running jobs; commandem reads beacon's history as one status source)
- Become a full PM tool (Notion / Linear stay in their lanes; commandem can optionally sync *out* to them but is not the system of record)
- Manage calendars, email or unrelated administrative work. Folder-scoped
  writing/research starters are the explicit exception recorded below.

If a feature idea pulls commandem toward general PM / task tracking, reject it.

### Scope evolution (recorded honestly, not implicit)

The verb surface grew well past what the layout section enumerates, and
the scope doctrine had gone unmaintained against it. Recording the
in-scope extensions here so they are sanctioned, not silent (the same
standard `brief` was held to):

- **Documents, Simple workspace and Blank starters** (owner request,
  2026-10-04) extend the existing local manifest/registry and Files/Chat
  surfaces to folder-scoped writing, research and lightweight work. They
  create a workspace, not a coding toolchain or automatically queued build.
  Blank means no starter content beyond the manifest and local Git metadata.
  This is not a calendar, email or general PM extension. Explicit engineering
  Health still evaluates coding hygiene; do not claim a document workspace
  passes those checks merely because it was created successfully.

- **MCP server (`commandem mcp`)** is a **third programmatic contact
  surface** alongside `commandem stream` and `commandem <verb>` subprocess
  calls: commandem exposes read-only tools (status, search, health,
  projects, open, monitor, activity, roadmap, and `polaris_recall` --
  the v2 P4 cross-project memory, so an agent in ANY repo can query how
  a problem was solved across all of them (scoped per the agent definition's
  own `--projects`, D10 -- see "How commandem recall scope works"); phase 102 added the rest of
  the observation surface: queue, approvals, repos, context, tokens,
  stalled, skills) to AI agents over stdio JSON-RPC. Every builtin tool is a
  thin adapter over the same verb/internal logic (read-only except `open`
  and the stage-only `commandem_board_post`, whose sender is never the
  owner; no unattended-execution tools; `approvals` omits socket/nonce).
  EXCEPTION, an execution surface: the PLUGIN BRIDGE (phase 294) exposes
  plugins as `plugin_<name>` tools that RUN the plugin with caller args.
  Marketplace plugins are on unless their manifest sets `mcp_tool = false`
  (and keep runPlugin's rails); HAND-DROPPED plugins are off unless named
  in the `mcp_plugins` pref. Calls must name a listed plugin (no path
  traversal); output is capped + redacted. It
  ALSO exposes the recipe library as MCP **prompts** (the `prompts`
  primitive; phase 33): every recipe (builtins + your own) becomes a
  user-selectable prompt / slash command in any MCP client, with two
  arguments (`project`, `input`) and -- the differentiator -- the
  recipe's `{{cwd}}`/`{{diff}}`/`{{status}}`/`{{files}}` placeholders
  filled SERVER-SIDE from the resolved project's real working dir + live
  git, so a client gets a project-context-rendered prompt a context-free
  format (fabric/Dotprompt) cannot produce. This is the "adopt the
  standard that has gravity" answer to recipe interop rather than
  inventing one (see docs/recipe-format.md's interop table).
  `resolveForPrompt` never errors -- an unregistered project name (e.g.
  a starter's not-yet-created project) renders literally with no cwd. It
  ALSO exposes commandem's read-only data as MCP **resources** (the
  `resources` primitive; phase 102): `resources/list` + `resources/read`
  over stable `commandem://` URIs -- `commandem://status` (the attention
  snapshot), `commandem://projects` (the registry), `commandem://memory`
  (cross-project lessons), `commandem://roadmap` (the cross-project
  rollup), and one `commandem://roadmap/<project>` per registered project
  (its full Campaigns + [[mission]] entries). All JSON text, filled
  SERVER-SIDE from the real registry/roadmap/memory/snapshot (no new data
  source), so an agent can @-attach commandem state rather than only call a
  tool. The `resources` capability is advertised in initialize only when
  the handlers are wired (additive; older clients ignore it). Still
  read-only -- resources add no unattended-execution surface. In
  scope -- it's the platform-ambition direction (other Claude projects
  driving commandem) and it stays read-only/dispatch, no new authority.
  Hand-rolled on stdlib (no MCP SDK), consistent with the dep discipline.
  `commandem mcp --install-desktop` wires the server into Claude Desktop's
  `claude_desktop_config.json` in one command (merge-preserving other
  servers + top-level keys, refuses a corrupt file, `--uninstall-desktop`
  reverses it, `--print-config` prints the block to paste) -- the same
  one-command-install ergonomics as `statusline`/`runner --install`, so
  "drive the commandem fleet from Claude Desktop" (status/search/recall/open
  + your recipes) is a single step. The install stays within the read-only
  /dispatch boundary: Desktop observes/recalls/opens, it must NEVER become
  a silent trigger for autopilot/conduct (no human in that loop) -- which
  is why `commandem mcp` exposes `open` but not the unattended-execution
  verbs. The Chrome extension (browser-use agent) is a deliberate NON-goal:
  it can't host stdio MCP or shell the binary, and the only bridge is the
  de-scoped `commandem web` surface.
- **Multi-provider LLM layer (`internal/llm` + `eval-codebase`, `route`,
  `--model auto`)** — SANCTIONED. commandem can call claude (via CLI),
  gemini, openai/codex, a **local** model (`local` provider: any
  OpenAI-compatible server -- ollama / LM Studio / llama.cpp / vLLM --
  via `POLARIS_LOCAL_LLM_URL` + `POLARIS_LOCAL_LLM_MODEL`, reusing the
  OpenAI request+parser), or an **on-device Apple** model (`apple`
  provider: shells the `commandem-generate` Foundation-Models helper, macOS
  26; free/private/zero-config -- see the on-device-generation scope
  bullet), and run a model-comparison harness over a codebase. This is the one feature family that reads as "consuming AI
  itself" rather than "dispatching AI work," and it touches non-Claude
  providers. It is allowed as a deliberate coordination/eval capability
  for the command center, NOT a general-purpose LLM gateway: providers
  are shelled CLIs + stdlib http fallbacks (no provider SDKs), and the
  surface stays "evaluate/compare for a coding decision." If it ever
  grows toward a hosted LLM proxy or non-coding generation, that's the
  line to stop at. Cross-model context parity: `gatherCodebaseSummary`
  feeds CLAUDE.md / AGENTS.md / MEMORY.md into the prompt for EVERY
  provider, and `commandem brief --mirrors` writes AGENTS.md + GEMINI.md
  mirrors of the managed directives -- so switching `--model` to
  gemini/openai isn't lossy (they get the same standing context claude
  loads natively), CLAUDE.md staying the canonical source.
  **Switch-safety is by design + verifiable:** `Provider` is a
  stateless interface that normalizes every backend to
  `Query(prompt) -> (string, error)`, so a claude -> openai -> gemini ->
  local -> claude round-trip carries NO cross-provider state to corrupt;
  each leg stands alone. **Model routing (`--model auto` + `commandem
  route`)** sits on the same stateless `Provider` set: `llm.Route` picks
  the best AVAILABLE backend by a fixed policy (quality-first claude >
  openai > gemini > local > apple, a middle `medium` band local > gemini >
  apple > openai > claude, or cost-first apple > local > gemini > openai >
  claude with `--quality low`, filtered by `--local` / `--max-cost`),
  reading only Available() + cost -- it spends NO tokens to decide.
  `--model auto` resolves through it so every eval/review/analysis verb
  can defer the choice; `commandem route` is the inspectable surface (shows
  the decision + the availability table, `--run` to execute). It is
  routing, not a new authority: same EVAL/REVIEW providers, no SDK.
  COMPLEXITY-AWARE + LOCAL-LEAN (the token-efficiency layer): with no
  explicit `--quality`, `route` estimates the task's tier via
  `llm.EstimateComplexity` (a free, deterministic NLP scorer -- length +
  code/file/step structure + deep-work vs simple-transform wording; NOT a
  model call) and maps trivial/simple -> low, moderate -> medium, hard ->
  high. So a rename routes to a cheap/on-device model and a concurrency
  refactor to the strongest, automatically. The `local` server is
  auto-trusted per its declared capability: `EffectiveLocalTier` reads
  `POLARIS_LOCAL_LLM_TIER` (low|medium|high) if set, else INFERS it from
  the model name's parameter count (`...:32b` -> high, `:7b` -> medium,
  `:3b` -> low), and a capable-enough local model is PROMOTED to the front
  of its band (lean-on-local without config). `LocalAdequacyNote` warns
  when a too-small local model is actually chosen for a harder task (e.g.
  `--local` forcing a 3B onto a hard task) so an underpowered model is
  flagged BEFORE it answers, not discovered after. Apple's fixed-small
  on-device model is never promoted this way -- only the variable-
  capability `local` server. NB: this multi-provider layer is the
  EVAL/REVIEW surface only -- the `autopilot` / `runner` UNATTENDED agent
  runtime's CLAUDE path is claude stream-json + the PreToolUse hook +
  the RiskyToolDenylist floor; switching `--model` (or `auto`) does not
  change those. The INTERACTIVE `chat` proxy is no longer claude-only,
  and neither is the unattended runtime: `autopilot`, `runner`, `approve
  --run`, `orchestrate`, `conduct`, `swarm run` and `op` all route a
  non-claude binding through one seam (`newEngineTurn`,
  cmd/commandem/engine_turn.go; see "Engine seam" in the agent runtime
  section and `design-agent-agnostic-runtime` (internal, not in this repo)).
- **Multi-agent chat proxy (`chat --agent codex|gemini`,
  `internal/agents/agentproxy.go`)** -- SANCTIONED, and a DELIBERATE
  refinement of the "interactive runtime is claude-bound" line (user
  decision, 2026-07). The INTERACTIVE `chat` proxy now drives non-claude
  agents as first-class citizens. The old corollary -- "the UNATTENDED
  runtime stays claude-only because the `--disallowedTools` floor does not
  port" -- went stale the day the per-agent sandbox parity below shipped
  and was corrected 2026-09-17: `autopilot --agent` now drives any
  resume-per-turn adapter under its native sandbox (see the agent runtime
  section). Architecture: the
  claude proxy (`chat.go`) is UNTOUCHED -- it holds one persistent
  `--input-format stream-json` process. Codex and Gemini use a SEPARATE
  proxy (`ChatViaAgent` + a `TurnAgent` adapter per agent) that emits the
  SAME `ChatEvent` NDJSON protocol. Generic follow-ups are buffered locally
  until the active turn completes. Noninteractive Codex retains fresh
  `codex exec --json` / `exec resume` children chained by session id;
  watched, gated Codex uses one `codex app-server --listen stdio://` child
  PER TURN, with an open RPC stdin for approval replies and active steering.
  It advertises `steer` and routes explicit, identified text corrections to
  `turn/steer`; the desktop tags eligible manual busy-time sends. A matching
  turn acknowledgement marks delivery, explicit rejection queues once for
  the next turn, and uncertain delivery is held without automatic replay.
  Plain old-client inputs and task-shaped sends retain FIFO queue semantics.
  Watched Full autonomy also supports steering; Standard bypass, Plan and
  unattended runs do not advertise it. See
  `design-codex-steering-investigation` (internal, not in this repo) for the fake-provider controls,
  dated real-account sample and remaining comparative timing limits. Each
  agent CLI's stream format is an EXTERNAL contract (re-verify on a CLI upgrade), like
  Claude's. Codex's exec/resume path was verified end to end at 0.135
  (full auto-approve via `-s danger-full-access`, the user's chosen posture).
  Gemini (0.44) now has an adapter too, with an honesty caveat:
  Gemini has two verified transports. Unwatched turns retain headless
  `gemini -p -o stream-json`; watched desktop/`--approve` turns use Gemini
  0.59 ACP over stdio, including exact session load, thinking/message/tool
  updates, token usage, and `session/request_permission`. ACP is live-verified
  with API-key auth and a real approved file write. When a key is configured,
  Commandem selects it through an ephemeral system-settings override, leaving
  the user's interactive OAuth selection and transcript home unchanged.
  The SAFETY
  asymmetry is recorded honestly: the claude egress floor
  (`--disallowedTools`) is not portable, so commandem maps `--mode` to each
  agent's native sandbox or owns execution itself -- CROSS-AGENT GUARDRAIL
  PARITY (interactive chat, `autopilot --agent`, and the runner, approve,
  orchestrate, conduct, swarm and op seams through `newEngineTurn`).
  codex: default `-s workspace-write`
  (a real macOS seatbelt sandbox -- BLOCKS NETWORK, verified via `codex
  sandbox curl`; writes are confined to the workspace, the narrow git
  grant below and any operator extra roots, ONLY because Commandem passes
  `sandbox_workspace_write.exclude_slash_tmp=true` and
  `exclude_tmpdir_env_var=true`: codex 0.167.0's DEFAULTS leave /tmp and
  $TMPDIR writable, which a real run proved (engine canary R3,
  2026-11-12; `data-real-engine-canary` (internal, not in this repo)) and which let one run write
  other runs' worktrees under $TMPDIR. For a linked worktree the git grant
  is exactly its own gitdir + the shared objects dir + the run branch's own
  ref directory (refs/heads/polaris/<name>/; a durable lane branch still
  gets all of refs/heads) + their reflogs -- NOT the whole common .git, so
  the primary's config/hooks and other worktrees' gitdirs are read-only. It
  is derived from values recorded at worktree creation. STILL OPEN: the
  object store stays writable, a lane branch can repoint another branch, and
  the required `--verify` gate runs agent-written code UNSANDBOXED, so
  "kernel sandbox" bounds the agent's own tools, not a gated run's tests;
  codex is NOT shown to be stronger than claude's deny-by-name floor; see
  docs/known-limitations.md. The app-server
  watched transport sets the same two exclusions in its workspaceWrite
  policy. Verified with `codex sandbox` only, never a real model turn
  after this change), `plan` => read-only. gemini: watched ACP runs
  inside Commandem's seatbelt (workspace/Gemini-state writes only, Google API
  egress only) and routes mutating tools through the shared grant store;
  unwatched headless keeps native `-s`; `plan` => `--approval-mode plan`.
  local: watched turns give the OpenAI-compatible server four schemas but no
  executor; Commandem confines read/search/exact-edit paths to the project,
  routes edit/shell proposals through shared policy + grants + confirmation,
  and executes an allowed call itself. Plan/unwatched turns send no tools.
  Live qwen3:8b smokes verified a confined read and a real Edit confirmation,
  one-time approval, exact write, and continuation.
  `bypassPermissions` is the explicit opt-out (codex `danger-full-access`
  / gemini bare `--yolo`, no sandbox), disclosed on stderr every run like
  `autopilot --allow-web`. So the denylist-floor CLAIM is now honest
  across agents (a project-audit finding, fixed: `--mode` was silently
  dropped + the default ran full-access).
  `chat --agent grok --approve` (Mission m-0dbd288f, docs/design-agent-
  portability.md) is EXPERIMENTAL and interactive-only: Grok Build speaks
  the same Agent Client Protocol gemini's watched transport does (shared
  `acpengine.go`, so it inherits the identical `sharedDenied`/grant-store
  guardrail path, measured under `gemini-acp` in
  `internal/agents/guardparity_test.go`), run under Grok's own native
  `--sandbox workspace` profile (kernel-enforced filesystem confinement on
  macOS/Linux; network blocking under it is Linux-only per the vendor's own
  docs). The admission gate (`grokACPAdmission`) refuses EVERYTHING else
  outright rather than degrading silently: no resume, no incognito/strict
  privacy, no mode other than default, no model/effort override, no
  steering, and no unattended/unwatched caller at all -- `autopilot --agent
  grok` is refused before it would even confirm. No native live-permission
  round trip against a real, signed-in Grok session has been run; treat
  every behavior claim as unverified until that separately budgeted canary
  happens. `open --agent grok` launches the plain interactive TUI (Grok's
  own default ask-mode, no flags) the same way `open --agent codex/gemini`
  do. The README's "Agent safety
  model" carries the matching per-agent carve-out. See the
  multi-agent-proxy project memory for the derived contracts.
  **Chat tab Persona per engine (Mission m-f7807ca9)** -- a Persona (agent
  definition: instructions plus an optional tool limit) reaches every
  resume-per-turn engine through ONE seam, `internal/agents/personadelivery.go`
  (`PersonaDeliveryFor(engine, route, persona)`: args, overlay/project files,
  injected items, an enforcement grade `enforced|partial|instructed|unsupported`
  and a plain label). The grade and label ride the chat hello (`persona`,
  `persona_enforcement`, `persona_label`; vocab.json `persona_enforcement`) and
  the app shows them in the tab notice and tab tooltip; Swift never predicts
  them. Evidence: 18 real turns, `data-persona-live-checks` (internal, not in this repo) (criteria
  written first), spike `design-persona-engines-spike` (internal, not in this repo). Per path:
  - **Claude**: `--append-system-prompt` + `--tools`. Live check 2026-11-12 (7
    real turns): Claude IGNORES a changed `--append-system-prompt` on `--resume`
    (the session kept the first persona's text), while `--tools` and the MCP strip
    DO apply on resume. So a persona set at session creation keeps its grade, but a
    swap on an existing session also prepends a framed Commandem block to the next
    user turn ONCE (new instructions, 32KB cap; delivery recorded per session in
    `personarecord.go` with a `swapped` marker, `personadelivery_claude.go`) and
    grades `partial`: "Tool limits enforced. New instructions were added to the
    conversation; the earlier persona's instructions remain in history." The app
    offers "Start a new chat" (fresh session, history not carried; one-shot env
    `COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION`) beside "Keep this chat". Live re-check
    with the block (3 turns, haiku): the reply followed the new persona and the block
    was not repeated on the next turn (`data-persona-live-checks` (internal, not in this repo)); n=1, so
    obedience is shown, not guaranteed. An unresolved slug REFUSES
    the chat start (it used to run with no persona). A `Bash(cmd:*)` grant is
    dropped, never widened to bare Bash. A declared but empty allow-list is
    `--tools ""` (no tools), never "no limit". `--tools` does not restrict MCP,
    so a limited persona adds `--strict-mcp-config` with an empty config.
  - **Gemini CLI** (API-key route ONLY): per-turn overlay `GEMINI_CLI_HOME`
    (0700, files 0600, owner GEMINI.md kept first, credentials stay symlinks,
    removed at turn end) with the persona as `.gemini/GEMINI.md`, re-read every
    run incl. after `--resume` and ACP `session/load` (new persona applies,
    history kept), plus a generated `--policy` deny file (engine refuses the
    tool even under yolo) and `--allowed-mcp-server-names` of a name that
    allows none. Grade enforced for WHOLE tools; instructions can be ignored;
    commands inside an allowed tool and unlisted built-ins are not limited. The
    Google sign-in was rejected with the overlay (UNSUPPORTED_CLIENT), so that
    route stays Role-only with a label and the chat is not broken.
  - **Codex app-server (watched)**: `developerInstructions` on a NEW thread only
    (ignored on `thread/resume`); a persona change is appended with
    `thread/inject_items` (instruction-only, the old text stays in history; a
    rejected inject refuses the turn); `config` (`features.shell_tool`,
    `web_search`, MCP servers named in the Codex config) on start AND resume;
    persona turns use `approvalPolicy="untrusted"` (under on-request an
    in-sandbox write ran with no approval request). Grade partial: image
    viewing, sub-agents, other built-ins and project-level MCP servers are not
    limited. `personarecord.go` remembers slug+hash per session (never text).
  - **Codex exec (unwatched)**: persona only at session creation
    (`-c developer_instructions`); `-c features.*`/`web_search` limits on every
    resume; a persona CHANGE on an existing session is refused with a plain
    reason before any process starts (a new session is the owner's action).
  - **Antigravity**: `--agent` + a project-local agent file apply the persona
    and `tools:` only when a conversation is CREATED; `--agent` is ignored on
    `--conversation` resume (A3 and the disambiguating A6). So an open
    conversation keeps what it has and the label says so; the app offers an
    explicit "Start new conversation" (history not carried; one-shot env
    `COMMANDEM_CHAT_PERSONA_NEW_CONVERSATION`). The agent file is written for the
    creation turn only and removed after it (never overwriting a file that is not
    ours); a tool limit with nothing expressible refuses fail-closed.
    NOT live-tested: that a conversation keeps its persona after the file is
    removed, and the read/grep/edit tool names (bash and write are observed).
  Everywhere: a hostile local program running as you can edit these files; this
  is not protection against that.
- **`auto-triage` / `brief-me` / `review`** are AI-analysis sessions over
  project state (dry-run by default, budget-capped -- the guardrail
  doctrine holds). In scope as coding-coordination; they moved commandem
  from *dispatching* AI to also *consuming* it, recorded here like
  `brief` was.
- **Channels + self-management** (`webhook`, `slack`, `notify`, `digest`,
  `backup`, `sync-state`, `plugins`, `focus`, `time`) are coordination
  plumbing or commandem's own state ops, not non-coding work. `digest`'s
  email delivery and `focus`'s timer sit closest to the "non-coding"
  line -- kept because they're observational/notification, not task
  management. `plugins` (user executables under `~/.config/polaris/
  plugins/`) is a sanctioned extension mechanism.
- **Localization (`internal/i18n`)** — SANCTIONED. The high-traffic
  user-facing CLI output localizes (en/es/de seeded) via a stdlib-only
  key→locale→template catalog with a strict English fallback; locale resolves
  from POLARIS_LANG / the `lang` pref / LC_*. The verb surface, flag names,
  JSON fields and golden contracts stay English-only (a machine contract);
  only human-read prose translates. Adding a locale is pure data (a
  good-first-issue). Not non-coding creep -- it's accessibility of the same
  coding-coordination surface.
- **Semantic memory (`internal/memory` embeddings)** — SANCTIONED, OPTIONAL.
  recall / `--seed` upgrade from term-overlap to cosine retrieval when an
  embedding model is configured (POLARIS_EMBED_MODEL, reusing the local-LLM
  URL); unconfigured, the simple path is unchanged. Local-first, stdlib http,
  no SDK -- the same doctrine as the `local` LLM provider. Sharpens the
  cross-project-memory moat, behind an opt-in. Two backends, both
  EXPLICIT (empty POLARIS_EMBED_MODEL = off, the long-standing contract):
  a remote OpenAI-compatible `/v1/embeddings` server (any model name + a
  URL), OR `POLARIS_EMBED_MODEL=apple`, which shells the **on-device
  `commandem-embed` helper** -- Apple's Natural Language embeddings
  (`NLEmbedding.sentenceEmbedding`, with `NLContextualEmbedding` available
  via `POLARIS_EMBED_NL=contextual`). The Apple path needs NO server and
  NO network: it's the lowest-friction way to turn on semantic edges on a
  Mac. The helper is a tiny SwiftPM executable target in `menubar/`
  (`Sources/CommandemEmbed`, Foundation + NaturalLanguage only, no SwiftTerm/UI
  deps); `build.sh install` drops it at `~/go/bin/commandem-embed` next to the
  Go binary, where `memory.appleHelperPath` finds it. This is the
  embedding-PROVIDER seam (like the `local` LLM provider), DISTINCT from the
  menubar's display-only Foundation Models carve-out: a shelled helper that
  legitimately feeds Go-owned state. It now has a GENERATION sibling --
  `commandem-generate` (`Sources/CommandemGenerate`, Foundation + FoundationModels
  only), the on-device text-generation analog, exposed to the Go core as the
  `apple` LLM provider (see the Foundation-Models scope bullet below). Both are
  provider seams that feed Go state; the earlier "on-device generation must
  not" line is superseded by that deliberate, recorded extension.
  NB on quality: `sentenceEmbedding` is the default because mean-pooled
  `NLContextualEmbedding` is anisotropic (every cosine clusters near ~0.9, so
  a similarity threshold can't separate topics); sentence embeddings separate
  related/unrelated cleanly around the existing 0.55 threshold.
- **Code RAG (`internal/coderag` + `commandem context`)** — SANCTIONED, OPTIONAL.
  Semantic retrieval over ONE project's own code/docs: chunk the git-tracked
  files (so .gitignore is honored), rank regions by embedding cosine when
  POLARIS_EMBED_MODEL is set (vectors cached per chunk-content hash under the
  support dir, so a re-query only embeds changed regions), else by term overlap.
  Same opt-in + local-first + no-SDK doctrine as semantic memory; bounded index
  (file-size + chunk ceiling, truncation surfaced). In scope: it indexes the
  code commandem coordinates to feed an agent the right context, NOT a hosted
  vector service. Distinct from `search` (cross-project EXACT grep); `context`
  is single-project and relevance-ranked.
- **On-device AI in the menubar (Foundation Models, macOS 26)** — SANCTIONED,
  Swift-side. `FoundationModelSupport` (the capability gate) +
  `FoundationModelSummarizer` use Apple's on-device model (a system framework,
  not a SPM dep) for DISPLAY-ONLY niceties (a one-line diff/status gloss),
  gated + graceful (nil → cloud/heuristic fallback). This MENUBAR usage must
  never feed attention policy or Go-owned state -- the same carve-out as syntax
  highlighting. Free, private, no network; the most on-thesis "local-first AI"
  surface. Availability is shown in Settings.
- **On-device generation as the `apple` LLM provider (`commandem-generate`)** —
  SANCTIONED, and a DELIBERATE, recorded refinement of the line above. The prior
  doctrine said on-device generation "must not feed Go-owned state"; that was too
  broad. The invariant that actually matters is that ATTENTION POLICY + SAFETY
  state stay deterministic Go (rules.Bucket, the denylist, etc.) -- NOT that the
  already-sanctioned `internal/llm` eval/consume-AI layer can't have a local
  backend. So the Go `llm` provider set gains an `apple` provider that shells the
  `commandem-generate` helper (Apple Foundation Models, macOS 26), exactly parallel
  to the `commandem-embed` embeddings seam: a tiny Foundation-only Swift executable
  the Go core calls, `Available()` gated on a real `--check` probe, off unless the
  helper is installed + Apple Intelligence is ready. It joins Route's COST-FIRST
  order FIRST (free, private, zero-config -- no ollama), so `suggest --generate`
  and any `--model auto`/cost-first task prefer it; it's LAST in quality-first
  (a small model is a last resort behind claude/openai/gemini). This is the
  local-first thesis at its purest -- generation with no cloud, no key, no
  server. The menubar's display-only FM usage above is unchanged; this is a
  separate Go-provider seam in the eval/generate layer, not attention policy.
  One real constraint the layer now handles: the on-device model has a SMALL
  4096-token window (vs the cloud providers' huge one), so a 16 KB diff
  overflows it. `llm.ContextTokens` / `llm.InputCharBudget` make the analysis
  verbs size their input to the CHOSEN provider (commit caps the diff to
  `min(16000, InputCharBudget(provider, reservedOut))`), so on-device actually
  works instead of erroring -- the point of routing to it. `suggest` also has a
  ZERO-SPEND fallback: with no history it synthesizes starter chips, but ONLY on
  a cost-0 provider (apple/local), never silently on cloud quota.
- **Opt-in agent web egress (`autopilot --allow-web`)** — SANCTIONED, guarded.
  A named, logged, off-by-default per-run exception to the egress floor (web
  fetch only); recorded in full under "How the agent runtime works". The
  guardrails-before-autonomy doctrine held: confirmed + logged, never silent.
> Superseded (2026-11-12): the user-facing name Swarm is now Squadron (and Team is now Crew); the `swarm` and `op` verbs have shipped, so "that door stays closed" is dated. The "no self-starting" constraint is unchanged.

- **Operation auto-merge (`op start --execute` / `op integrate --execute`,
  Mission 850 P3, task t-b7732e5f)** — SANCTIONED, and the deliberate,
  RECORDED refinement of the `orchestrate` doctrine line this document states
  elsewhere in full: "broadcast a bounded, isolated, reviewable fan-out YES;
  a self-starting auto-merging swarm NO." An operation's integrator DOES
  auto-merge a landed lane straight onto trunk with `git merge --ff-only`
  (`internal/operationintegrate`) -- on its face the exact "auto-merging"
  half of that NO. It does not cross the line because it is missing the
  OTHER half, "self-starting": every dispatch and every merge traces back to
  one explicit, owner-typed `op start --execute` or `op integrate --execute`
  -- never a daemon, never a schedule (the rollout decision's own gate,
  `design-operation-runner` (internal, not in this repo) "Owner decisions, resolved" item 4) --
  and `op start`/`op integrate` are refused outright inside an unattended
  agent run or a plugin invocation, exactly like `pause`/`resume` already
  were, so a run can never authorize its own operation's merges. It is also
  GATED, not blind: a merge fires only when a lane's own Mission gate
  failed on the project's unmodified trunk and passed on the lane's branch
  (closing the vacuous-gate false-completion this document's own fan-out
  operating policy already names), the stacked full-suite run passed, and
  the operation's AutoIntegrate preference (frozen at authorization, default
  on, overridable per-op or via the global `op_auto_integrate` setting) says
  so -- any gap falls back to `awaiting_review`, never a silent merge. And it
  is OWNER-REVIEWED: the same phased-rollout decision that gated P3 behind a
  demonstrated-safe `op plan` dry run also requires every `op start
  --execute` to be a fresh, explicit human act (never resumed by anything
  but a human typing the command again). So the precise, narrower claim
  this project can make is: no self-starting auto-merge exists anywhere in
  commandem; a USER-STARTED, gated, owner-reviewed one now does, for
  exactly one durable record type (`internal/operation`), never for a bare
  `swarm`/`orchestrate`/`conduct` fan-out, which still never auto-merges
  anything.
- **Richer remote dashboard (`commandem web` /api/project + /api/queue +
  /api/roadmap)** — read-only drill-down (git/checks), the agent-run monitor,
  and the cross-project roadmap rollup (P#13; a lazy-loaded dashboard section
  backed by the shared `computeRoadmapRollup`) over the existing
  bearer-auth/rate-limited server. The queue monitor is since enriched
  (per-run kind/err/out_tokens/started_at + a live-activity line for
  in-flight runs, for the iOS fleet view), and /api/dispatch gained a
  `kill` action (run-id/all/project shapes, run id strictly validated) --
  behind the SAME opt-in `--allow-dispatch` gate as every mutating action,
  so the emergency brake is reachable from the phone with no new
  unauthenticated authority. The same gate covers the phone's "push new
  work" rungs: dispatch `enqueue` (STAGES a task, executes nothing) and
  /api/conduct/plan + /api/conduct/execute (the conductor from the phone:
  /plan runs the dry-run decompose; /execute REQUIRES the previewed
  assigns -- plan-binding, a bare goal is refused -- and detaches the
  fleet, watchable via /api/queue). Free-form shell (`exec`) stays OFF
  this surface: a bearer token must not be a remote shell. Otherwise a
  status-surface extension, in scope. PWA DE-SCOPE REVERSED (owner decision
  2026-10-14): the 2026-07 rule kept the PWA status + web-push only, and it
  drifted far behind (a 2026-10-14 headless capture over real data measured a
  ~25s first paint from unguarded overlapping polls, raw CLI strings and
  shell commands as row text, unlabeled icon buttons, and a 227-run queue
  dump), and a single client that runs in any browser (the approach taken
  by the Paseo project, which uses React Native web and Electron) has the
  advantage of one code path. The web becomes a proper MOBILE-FIRST client that
  also stands in for Android until the native client ships (Mission 799, revised 2026-10-14): it renders the same Go endpoints the
  iOS app uses, with the same dispatch gate (--allow-dispatch, >=32-char
  tokens) and still no free-form shell. CLIENT ARCHITECTURE (owner decision
  2026-10-14, `design-client-architecture` (internal, not in this repo)): native UI per platform
  (SwiftUI on macOS and iOS, Kotlin + Compose on Android, WinUI 3 on
  Windows; Linux gets the CLI, TUI and installable web app) held together by
  ONE versioned API contract with generated client types and a conformance
  suite, built first; the React + TypeScript web client serves any browser
  and stands in on every platform before its native client ships. Design:
  docs/design-web-client.md. P1 SHIPPED (Mission 805): `web/` (React +
  TypeScript, bundled by `web/gen`'s esbuild Go API) with a guarded Poller
  (in-flight + backoff, the direct fix for the measured overlapping-poll
  bug), plain-language label formatting (no raw CLI strings survive to the
> Superseded (2026-11-12): "Needs You" is an inbox label, not a screen; screens follow Plan, Bridge, Review and the names are Fleet, Bridge, Outpost, Crew, Squadron, Log.

> Superseded (2026-11-12): web/src/screens now contains ChatScreen.tsx, DiffScreen.tsx, RoadmapScreen.tsx and PairScreen.tsx (plus Squadron screens), so P2/P3 are at least partly built; the text below is the original plan status.

  UI), and four screens -- Status, Needs You (merged `/api/inbox`), Fleet
  (paged `/api/queue`, never an unbounded dump), and project detail. The
  built `web/dist/app.js`/`app.css` are COMMITTED -- a disclosed, explicit
  exception to the repo-wide `dist/` gitignore rule (`!web/dist/` in
  `.gitignore`) -- because `commandem web` embeds them via `go:embed` and
  `go install` must never need Node/esbuild to produce them
  (`TestGoInstallExcludesWebBuildTooling`, see "Dependencies"). P2/P3 (chat
  streaming, diff viewer, roadmap, scoped-pairing-gated dispatch, web-native
  pairing, push opt-in) remain as designed, not yet built.
- **Declarative triggers (`internal/triggers` + `commandem triggers`)** —
  SANCTIONED, guarded; this is the one nearest the automation-platform line, so
  it is constrained hardest and recorded most carefully. It reacts ONLY to
  commandem's own state -- attention events (rules.Bucket), threshold
  crossings, and agent-run lifecycle events (run_started/finished/failed/
  killed, awaiting_approval, budget_capped, verify_failed, read from the
  run store; `internal/triggers/triggers.go` runEvents) -- it invents no new event
  source -- and its actions are a CLOSED set of existing commandem capabilities:
  notify, slack, or enqueue a PLAN-ONLY agent task. There is deliberately NO
  arbitrary-shell action and NO auto-EXECUTE: `enqueue` only stages work for
  your review (the runner still runs only when you start it), so "guardrails
  before autonomy" and "no silent execution" both hold -- a trigger can get your
  attention or stage work, never run code on its own. It is dry-run by default
  and armed only by a USER-STARTED `--watch` (never a self-starting daemon, the
  same discipline as `notify`/`runner`). In scope as coordination glue over
  commandem's own events; if a future change adds a shell action, an auto-execute
  path, or a non-commandem event source, THAT is the line to stop at.
- **Roadmap PM (`roadmap --board` + the app's Roadmap board/list)** —
  SANCTIONED, and the one deliberate REFINEMENT of the old "not a PM tool"
  line, recorded here in full because it moves a boundary. The old rule
  ("reject PM/task-tracking creep") conflated two different things: being the
  multi-user SYSTEM OF RECORD (still refused) vs. being a local-first
  AUTHORING surface for the coding roadmap (now allowed). Commandem grows a
  lightweight, SINGLE-USER PM layer OVER the existing roadmap Missions: a
  cross-project kanban board (drag a card to restatus, writing back through the
  comment-preserving `roadmap --set` writer) with a Board|List toggle, plus the
  `roadmap --board --json` data behind it. Three red lines keep it from
  becoming a PM tracker: (1) STILL SINGLE-USER -- no assignees/teams/roles
  (there is no one to assign to); (2) STILL CODING WORK -- Missions of the coding
  roadmap, never calendar/email/generic tasks; (3) STILL NOT THE SYSTEM OF
  RECORD -- the data model is deliberately TRACKER-SHAPED (title/status/body +
  an optional canonical link) so it INTEROPERATES with GitHub issues / Linear
  (author locally, `gh issue create` / `sync` up, reflect open/closed back --
  the git model: local authoring, GitHub canonical for sharing), rather than
  siloing. If a future change adds assignees, a non-coding task type, or tries
  to be the shared source of truth, THAT is the line to stop at.

- **Agent-owned reminders** (owner decision D6, 2026-10-15,
  `design-agent-builder` (internal, not in this repo) section 9) — SANCTIONED, a deliberate
  widening of `reminders` from commandem's own time-based state (snoozes,
  focus) to reminders an AGENT can own. Four red lines keep it from
  becoming a calendar: (1) every reminder belongs to an agent AND a
  project/Mission -- no free-floating personal reminder; (2) delivery is
  through commandem's existing `notify`/`inbox` surfaces only, never a new
  channel; (3) no calendar or email integration, ever; (4) every reminder
  is listed and cancellable through the existing `reminders` verb (widened
  scope, same surface, same `--disable <id>` convention). The Contract &
  deadline tracker template (Agent Builder section 3.2, row 10) still
  prefers due-dated roadmap tasks for obligations, since those already
  surface overdue/due-soon; this bullet is the general capability other
  agent definitions can use.

- **Mac-triggered remote `op start` on an Outpost node** (owner decision
  2026-10-29, theater synergy #6 "Operations on the Outpost" --
  orchestration DESIGN.md option B) — SANCTIONED, and the deliberate,
  RECORDED move of a line this very doc used to hold. Trigger: the theater
  synergy design survey found that dispatching a multi-stage `op start
  --execute` on a registered fleet node from the Mac is functionally
  "immediate remote unattended multi-turn execution triggered by one Mac
  HTTP call" -- exactly the shape "How Outpost fleet aggregation works"
  (above) drew as explicitly OUT ("What stays OUT is free-form EXECUTION
  from the Mac... immediate remote command execution IS the 'bearer token
  as remote shell' line, and it is held"). The owner chose to allow it
  anyway, narrowly: `op start <id> --node <name> --execute` now triggers
  dispatch of an operation ALREADY STAGED on the node (never a goal/task
  string -- there is no "bare goal" shape on this surface at all, so
  nothing resembling free-form execution ever reaches it). What is now
  allowed: a single, explicit, owner-typed Mac command can start a
  multi-stage agent operation running unattended on hardware the Mac
  doesn't own the process on. Every guardrail already on the rest of the
  fleet surface is retained unchanged: explicit owner-typed authorization
  only (`--execute`, confirmed once unless `--yes`; no schedule, no
  daemon, nothing self-starting); refused outright inside an unattended
  agent run or a plugin-invoked commandem (`op start` was already
  self-gated for every action; `--node` carves out no exception); the
  node's own `--allow-dispatch` gate and bearer token, unchanged; the
  node's own RiskyToolDenylist floor, quota-gating, and `commandem kill`
  stop sentinel, unchanged; and the Mac still only ever SEES (the existing
  queue/fleet fold-in) and STOPS (`kill --run <node>:<id>`) the resulting
  runs -- it never drives their integration, which stays entirely local to
  the node like every other node-hosted run. See "How Outpost fleet
  aggregation works" above for the full mechanism
  (`fleet.DispatchOpStart`, the node's `/api/dispatch` `"op-start"`
  action) and `docs/node-deploy.md`'s "Running operations on the Outpost"
  for the runbook covering both this path and the plain SSH-and-run-it-
  yourself path it builds on. **UNVERIFIED END TO END**: this is proven
  only against a fake node (`httptest`) in `internal/fleet`'s and
  `cmd/commandem`'s test suites -- no real Outpost node is registered in
  this installation, so the path has never run against actual hardware.

The boundary itself is refined, not erased: still NOT a MULTI-USER PM tool or
system of record, still NOT a beacon replacement, still NOT generic non-coding
task management. Folder-scoped writing and lightweight starters are the
explicitly sanctioned exception recorded in Scope above.
What changed is that the *coding-coordination* surface is broader than first
planned (now including single-user, tracker-interoperable roadmap PM), and
that is recorded rather than denied.

- **Design->code pipeline (`commandem design` + Figma MCP + artifact import) +
  the guided wizard** — SANCTIONED, with the audience question SETTLED after a
  same-day round-trip (2026-07-04, recorded honestly): a morning decision
  briefly widened the target to non-power users; the evening strategy audit
  reversed it. POWER DEVELOPERS REMAIN THE TARGET — the consumer
  design-to-code lane (v0/Lovable/Bolt) is structurally unwinnable for a
  local-first product, and every moat item (fleet command, guardrails,
  sovereignty, BYO subscription) is power-dev value. The pipeline and the
  guided New-project wizard are RETAINED as power-dev conveniences (a fast
  quality-bar'd project start; handing a Figma link / claude.ai artifact /
  mockup to the fleet, verified via analyze --against), never the market
  centerpiece. The hard line is unchanged: commandem wires DESIGN CONTEXT into
  the coding pipeline (remote Figma MCP in .mcp.json, mockups versioned under
  design/); it is NEVER a design EDITOR. Growth channel = OSS/GitHub (v1.0),
  not consumer app stores.
> Superseded (2026-09-11): iOS publishing goes through the owner's company (Scarcrux LLC, App Store/TestFlight), overriding "personal/self-hosted only".

- **Native iOS app (`ios/`)** — SANCTIONED, a THIRD rendering shell alongside
  the CLI and the macOS menubar. It's a thin SwiftUI iPhone/iPad client of the
  Go core's HTTP API (`commandem web`/`control`: /api/status, /api/dispatch,
  ...), the SAME "shell owns no business logic" contract the menubar has with
  `commandem stream` -- the only difference is it reaches the core over the
  network (a phone can't shell the Go binary), not via subprocess. v0.1 is
  setup (URL + Keychain token) + the attention-bucketed status view +
  ack/snooze/open dispatch. Build: XcodeGen from `ios/project.yml` (the
  .xcodeproj is generated, not committed -- same "no committed Xcode project"
  doctrine as the macOS app); verified via `swiftc -typecheck` against the iOS
  SDK (a runnable simulator build needs the matching iOS runtime installed).
  Distribution is personal/self-hosted (install to your own device or
  TestFlight), NOT the public App Store -- so it stays a coordination client,
  not a shipped consumer product.
- **Recipe registry (`commandem registry` + `internal/recipehub`)** — SANCTIONED,
  and the DELIBERATE, RECORDED crossing of the "no backend, ever" line (user
  decision, 2026-07). This is the biggest boundary move in the project, so the
  invariant it must NOT breach is stated first: it holds PUBLIC recipes people
  choose to publish -- NEVER a user's private project data (repos/sessions/
  status). "Your data never leaves your machine" stays literally true; only the
  "zero backend" purity softens. The registry is a small HTTP service
  (`registry serve`, stdlib net/http, Go 1.22+ method-routed mux) that is
  OPEN + SELF-HOSTABLE: commandem runs a canonical public instance, anyone can run
  their own -- crossing the backend line without becoming a locked SaaS, keeping
  the sovereignty DNA. SECURITY IS LOAD-BEARING because recipes are prompts that
  drive coding agents: every submission lands PENDING in a moderation queue and
  is installable only after an admin approves (bearer-token `registry queue/
  approve/reject`); provenance (submitter) travels with the entry; `recipe
  install` PRINTS the recipe + confirms before writing (a prompt is about to
  drive your agent); and the RiskyToolDenylist stays the runtime backstop. A
  submission can't shadow a builtin, and `recipe export` stays builtin-only, so
  a user's private recipes never leak into a published index. Client verbs:
  `recipe search`/`install`/`publish` (registry via `--registry` or
  POLARIS_RECIPE_REGISTRY). Storage is a single flock-guarded index.json via the
  existing store primitives -- NO new DB dep (a real DB is the documented scale
  path, not a day-one need). Phase 2 progress: the DEPLOY path shipped
  (distroless Docker image + fly.toml + Cloudflare Tunnel; `--trust-proxy` reads
  the edge's client-IP header) and GITHUB-OAUTH SUBMITTER IDENTITY shipped
  (`internal/githubauth`): `recipe publish` signs the human in via GitHub's
  DEVICE FLOW (a public client id, no secret -- the flow `gh` uses; token cached
  under the support dir), and the server resolves the token to a VERIFIED login
  by calling GitHub `/user` (no server-side GitHub credentials) -- so the
  submitter is authenticated, not a self-claimed string (Entry.SubmitterVerified;
  a bad token 401s, an absent token stays anonymous/self-claimed via
  `--anonymous --submitter`). The only operator step is registering a GitHub
  OAuth App (device-flow enabled) and setting POLARIS_GITHUB_CLIENT_ID; there is
  no default app id, so GitHub identity is off until configured. Remaining phase
  2: the canonical public HOSTING (domain/TLS/where) -- a real ops decision, not
  code. The line still held: this is a PUBLIC-ARTIFACT registry (recipes +
  plugins), NOT a store of your private work -- the moat that matters is intact.
- **Plugin marketplace (`commandem plugins` + the registry's /v1/plugins)** --
  SANCTIONED (Sept/Oct target; design settled 2026-07 by a three-design,
  three-adversarial-judge panel -- docs/plugin-security.md is the canonical
  honest-claims table; do not make a security claim stronger than that table).
  Plugins are EXECUTABLES, so the model is one notch stricter than recipes on
  every rail: SOURCE-VISIBLE single-file scripts only (`+++ TOML +++` manifest
  frontmatter + script, 512KB cap, interpreter allowlist sh/bash/zsh/python3,
  NO binaries -- a moderator cannot audit bytes they cannot read; osascript
  deliberately excluded); PER-VERSION IMMUTABILITY in the hub (PluginEntry.
  Versions[]; an update pends while the approved version stays installable --
  no rug-pull, no resubmit-DoS, deliberately NOT recipes' overwrite semantics);
  PUBLISH TOKENS (minted at first publish, hash-only server-side, required for
  updates; `registry rekey` is the admin recovery); server-side ADVISORY LINT
  whose red findings gate approval behind an explicit `--override-lint`
  (fatigue can't rubber-stamp silently). Client: `plugins search/show/install/
  remove/publish/init/verify` -- install shows the manifest + a capability box
  with per-row enforced-vs-declared labels + the FULL source, then confirms; a
  capability EXPANSION on update refuses plain `--yes` and demands
  `--accept-capabilities`. Runtime (execPlugin, marketplace-managed only):
  sha256 re-verified against the lockfile (plugins.lock.json) before EVERY
  exec; minimal-env ALLOWLIST (basics + contract + declared env -- allowlist,
  never a blocklist scrub); `network = false` ENFORCED via a narrow
  sandbox-exec deny-network profile, FAIL-CLOSED when sandbox-exec is missing
  (POLARIS_NO_SANDBOX=1 is the logged override) -- the full write-confinement
  profile is deliberately STAGED until deny-network proves reliable; and
  marketplace plugins REFUSE to dispatch inside unattended agent runs
  (POLARIS_AGENT_RUN marker set at RunTurn spawn) -- an honest BEST-EFFORT
  floor in the denylist's class (env can be stripped), while HAND-DROPPED
  plugins stay ungated (the user's own files; trust the user with escape
  hatches). Staged with formats pinned: SSHSIG submitter signatures,
  transparency log, local-go-build compiled tier. The app's Discover dashboard
  gets a Plugins tab whose install goes through a REVIEW SHEET (capabilities +
  lint + full source) -- no blind one-click for executables.
  PLUGIN<->FLEET CONTRACT (made explicit 2026-07, the on-thesis half): every
  plugin gets `COMMANDEM_BIN` ON PURPOSE -- interacting with the fleet is WHY a
  plugin earns its place (a plugin that can't touch the fleet is just a script).
  The paired guard is the `COMMANDEM_PLUGIN=1` marker: a commandem process that
  sees it in its env was spawned BY a plugin and applies `pluginFleetGate`,
  which bounds the interaction to the SAME boundary the MCP server holds --
  OBSERVE + stage-dispatch, never command the fleet into autonomous action. It
  refuses the unattended-execution / outward verbs OUTRIGHT (autopilot, nudge,
  runner, web, control, node, deploy) and the fan-out verbs WITH `--execute`
  (conduct/orchestrate/recipe -- a plugin may PREVIEW a broadcast, not dispatch
  it), while leaving status/queue/recall/search/`enqueue`(stage)/open/ack/
  snooze allowed. Best-effort in the `COMMANDEM_AGENT_RUN` honesty class (a
  plugin could `env -u COMMANDEM_PLUGIN`); it raises the floor, not an airtight
  wall (docs/plugin-security.md). Note a `network = false` plugin ALSO can't
  reach a remote node (the deny-network sandbox blocks the POST), so remote-
  fleet actions need a declared, moderated `network = true`.


