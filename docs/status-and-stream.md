# Layout, status/open/ack/stream mechanics, recall scope

> Moved verbatim from the root CLAUDE.md (original line ranges: 802,822 2087,2345 2748,2761). Unedited.

## Project layout (current)

Commandem is **Go** (one binary). `cmd/commandem/*.go` is the verb surface;
`internal/` is the logic. The cobra command tree (cmd/commandem/cobracmd.go)
and the verb files are the source of truth for the command set; the
**Verb index** below mirrors it (every verb is listed there, guarded by
`TestEveryVerbDocumented` so the doc can't silently drift behind the
surface). The detailed sections above are selective; the index is complete.

Four top-level RENDERING SHELLS sit around the Go core, each thin (shell
owns no business logic, per the menubar's own doctrine below): `cmd/
commandem` (the CLI/TUI itself), `menubar/` (the macOS Swift app), `ios/`
(the native iOS/iPadOS app), and -- the fourth, added by Mission 805,
docs/design-web-client.md -- `web/` (the React + TypeScript mobile-first
web client: `web/src` built by `web/gen`'s esbuild Go API into the
committed `web/dist/`, `go:embed`ded and served by `commandem web` in
place of the old inline-JS dashboard). All four consume the same `/api/*`
surface (or, for the CLI, the same Go packages directly) and add no new
authority of their own; the Go-core tree below (`cmd/commandem/` +
`internal/`) predates `web/` and does not list it.


Scale check (kept honest): the verb surface has outgrown the old "~80
subcommands across ~50 verb files" figure (2026-11-12: 405 non-test `.go`
files in `cmd/commandem`, counted with `ls cmd/commandem/*.go | grep -vc
_test`; count verbs from `commandem --help`, not from this doc).
That growth is in scope (see "Scope evolution" under Scope boundary),
but it pulled domain logic into `cmd/commandem`, which had drifted to ~2x
the LOC of `internal/`. The `internal/health` and `internal/snapshot`
extractions (2026-06) are the correction: logic that several verbs share
belongs in `internal/`, with the verb file kept thin (flags + printing).
The direction of travel for any further fat verb file (doctor, digest,
time, llm) is the same -- extract when a second consumer appears.

```
polaris/
├── go.mod                            - deps: x/sync, BurntSushi/toml,
│                                       charmbracelet/bubbletea+lipgloss,
│                                       spf13/cobra+pflag
├── cmd/commandem/                      - verb dispatch via cobra +
│   ├── main.go                         core (main, execute)
│   ├── status.go                       status pipeline + stream
│   ├── state.go                        ack/snooze state persistence
│   ├── verbs.go                        dispatch/observation verbs
│   ├── chat.go chathook.go             chat proxy + permission hook
│   ├── cobracmd.go                     cobra wiring + leafCobra
│   ├── control.go web.go httpauth.go   control + web servers, shared
│   │                                    bearer-auth + per-IP rate limiter
│   ├── doctor.go                        registry audit
│   ├── health.go monitor.go            thin health verb (logic in
│   │                                    internal/health) + HTTP monitoring
│   ├── runner.go agentq.go agents.go   agent runtime verbs
│   ├── agentkill.go                    kill/stop agent runtime
│   ├── brief.go search.go              brief sync + cross-project search
│   └── usage.go account.go config.go stats.go version.go
└── internal/
    ├── project/        - shared merged Project/Git/Claude types
    ├── rules/          - attention policy (Bucket/Focus/Suggest/Hash/Tags)
    ├── actions/        - dispatch primitives (open/run/stop/...)
    ├── agents/         - chat proxy, interactive-approval gate,
    │                     per-project concurrency lock, rate-limit +
    │                     quota model, agent State store, RunTurn
    ├── autopilot/      - run-to-goal loop (auto-approve + auto-continue);
    │                     pure + injectable, drives agents.RunTurn
    ├── fleet/          - Mac-side registry of remote Outpost nodes
    │                     (nodes.json) + read-only HTTP pull of each node's
    │                     /api/queue, folded into `queue` (Outpost phase 3)
    ├── execsurface/    - the ONE ExecutionSurface seam: LocalSurface (agents.
    │                     Store) + NodeSurface (fleet.Node) each implement
    │                     Runs()/Receipts()/Name()/Kind(), and MergeRuns/
    │                     MergeReceipts fold them into queue/attention/activity
    │                     through one interface (was two ad-hoc adapters). A
    │                     future Cowork/Design surface plugs in here -- route,
    │                     never rebuild
    ├── brief/          - CLAUDE.md managed-block writer + the directives
    │                     source (Load/ScaffoldDirectives) and AtomicWrite
    ├── health/         - engineering-hygiene checks + auto-fix + finding
    │                     state (the `commandem health` verb is a thin shell)
    ├── snapshot/       - merged cross-source fetch+merge+cache pipeline
    │                     (Fetch/FetchFresh; nine cmd consumers)
    ├── roadmap/        - cross-project roadmap DOMAIN logic (Progress/Rollup/
    │                     Board) shared by the roadmap verb, digest, the web
    │                     /api/roadmap endpoint, and the MCP tool (extracted
    │                     from cmd/commandem/roadmap.go once 2-3 cross-file
    │                     consumers appeared -- the internal/health precedent)
    ├── mcp/            - the MCP server's TRANSPORT half: JSON-RPC 2.0 wire
    │                     types, protocol negotiation, and the stdio Serve loop.
    │                     Owns no capability -- the tools/prompts are passed in as
    │                     Handlers, so tool bodies stay thin adapters in cmd
    │                     (extracted from cmd/commandem/mcp.go's ~950-LOC verb)
    ├── cache/          - file-backed snapshot cache (5s TTL)
    ├── log/            - leveled diagnostic logging (POLARIS_LOG_LEVEL)
    ├── watch/          - .git/index mtime monitor for cache invalidation
    ├── checks/ longrun/ launchd/ match/ monitor/ links/ registry/ tui/ sync/notion/
    ├── icloud/         - iCloud conflicted-copy finder (backs doctor's sweep)
    ├── claudebin/      - claude binary location + version detection
    ├── store/          - WriteAtomic + AppendLine durability primitives
    ├── stream/         - NDJSON encoder + schema + diff
    ├── support/        - support-dir path resolution
    └── sources/        - git, gh, claude, polaris, vscode
                          (each Fetch(ctx) -> per-project state);
                          codex + gemini are SESSION sources for the
                          cross-agent graph (cwd-scoped readers of
                          ~/.codex/sessions + ~/.gemini/tmp/.../chats),
                          not status sources
```

> Superseded (2026-11-12): internal/support/support.go:113,116 and :154-173 resolve the support dir to `.../commandem/` (COMMANDEM_HOME, legacy POLARIS_HOME) with the old `polaris` dir migrated or used as a fallback; `polaris/` is only the legacy path.

State + the agent store stay inline (state.json / agents.json /
ratelimit.jsonl / quota_samples.jsonl / the `projects/` registry, all
under `~/Library/Application Support/polaris/`). Each store calls
`internal/store`'s WriteAtomic / AppendLine (shipped `c2df16a` +
`bf280bc`); the helpers cover the durability + parent-mkdir +
audit-trail patterns. See "Migration trigger status" below.

## How `commandem status` works

1. `cmdStatus` (cmd/commandem/status.go) calls `snapshot.Fetch`
   (`internal/snapshot`), which fans out across the registered
   `internal/sources/*` in parallel (`errgroup`), each returning
   per-project state keyed by working_dir, merged into one view. The
   commandem registry is the project source of record; git/gh/claude/
   vscode augment it (the beacon `--json` source was retired).
2. `internal/rules`: `rules.Bucket` sorts each project into
   **attention** (failing checks / finished long-run awaiting review /
   error / agent-planned / PR to review / a pending interactive
   tool-approval -- a chat/agent "Allow bash?" gate blocks the turn
   until you answer, so `project.PendingApprovals > 0`, merged from the
   approvals registry in `internal/snapshot`, elevates it), **active**,
   or **idle**
   (displayed "Idle"; the internal bucket token is still `quiet`).
   "active" is presence-inclusive: a running long-run OR a *focused*
   project. `rules.Focus` = open in VS Code (the `vscode` source) or
   recent Claude/chat activity (default 30m; the `focus_window`
   settings.toml pref tunes it EVERYWHERE -- ApplyEnv seeds the env for
   the Go core and the app adopts it via `prefs --json` at launch, so
   the menubar marker agrees; an explicit COMMANDEM_FOCUS_WINDOW env
   still wins CLI-side as the per-invocation hatch). Focus
   is strictly AMBIENT: it only promotes idle->active and adds the
   `rules.FocusTag` "working ..." annotation; it never produces
   attention and never notifies. `rules.Suggest` returns the one
   opinionated next-step string; `rules.Urgency` ranks an attention
   project by the SAME reason chain Suggest walks (approvals >
   stalled > monitor-down > links > agent-plan > killed > review >
   error > failing-checks > finished-run), so the attention bucket
   is sorted most-urgent-first (stable by name within a tier) in
   both `commandem status` and the menubar (which reads the
   Go-computed `urgency` field, additive/omitempty). `status --top N`
   shows only the N most-urgent items. `rules.Hash` backs ack
   auto-invalidation (Focus is excluded, so acks don't thrash as
   editors open/close); `rules.Tags` the per-source annotations.
3. `--json` nests under `{"sources": {"<name>": [...]}}` so sources
   fold in additively without a schema break.
4. State (ack/snooze) is applied during bucketing via `isMuted`.

## How `commandem open` (and the other dispatch verbs) work

`open` was the first dispatch verb; the surface is now broad
(open/run/stop/ask/approve/chat/...). Project resolution is shared
(`resolveProject` / registry lookup): exact name -> unique
prefix -> unique substring (case-insensitive), ambiguity prints
candidates and bails. Dispatch primitives live in `internal/actions/`
(the second-dispatch-verb migration trigger fired and was honored).
The claude target drives Terminal.app via `osascript`.

## How `commandem ack` and `commandem snooze` work

First state persistence. Both commands write to `~/Library/Application Support/polaris/state.json` via atomic write (tmp + rename), schema `{"schema_version":1,"acked":{...},"snoozed":{...}}`.

1. **`commandem ack <pattern>`** captures a SHA-256 of the project's attention-relevant fields (check_results for periodic; last_completion + error + running_pid for long-running) and stores it alongside an ack timestamp. While the hash matches on next status, the project is suppressed from the attention bucket. If the project's state changes (new check failure, new completion, error), the hash differs and the ack is auto-invalidated.
2. **`commandem snooze <pattern> [--for <duration>]`** stores an `until` timestamp (default 24h, Go syntax: `1h`, `30m`, `24h`). While `time.Now()` is before `until`, the project is suppressed.
3. **`commandem status`** loads state at the start of bucketing, applies suppression via `isMuted`, and shows a `Muted: N acked, M snoozed` footer when anything is suppressed.

Pattern resolution is shared between `ack`, `snooze`, and `open` via `resolveProject` (in `cmd/commandem/verbs.go`).

`stateDir()` uses `internal/support.Dir()`: `COMMANDEM_HOME` (or legacy
`POLARIS_HOME`) overrides the base; otherwise macOS uses
`~/Library/Application Support/commandem/`, and Linux/other platforms use
`$XDG_DATA_HOME/commandem` or `~/.local/share/commandem`. The old `polaris`
macOS directory is migrated when the current directory is absent.
`commandem measure --history` reads `measurements.jsonl` under that base.
The phase-342 snapshot is `data-measure-history` (internal, not in this repo)l`; regenerate its
audit with `python3 scripts/context_audit.py`.

Migration trigger: when state grows beyond ack+snooze (history, configuration, multiple registries, claude session tracking), extract into `internal/store/` with a small Store interface. **(Trigger fired and was honored: `internal/store/` shipped as two narrow primitives -- WriteAtomic + AppendLine -- not a Store interface. See "Migration trigger status" for the rationale on rejecting the interface.)**

**Stdlib `flag` quirk worth knowing (historical):** flags used to need to precede positional arguments — `commandem snooze --for 1h foo` worked; `commandem snooze foo --for 1h` did not. This stdlib limitation was fixed by the cobra migration: dispatch in `abe1392`, then per-verb native cobra/pflag flags (`leafCobra`, completed `92057f2`). Both orderings now work for every verb. The note is kept as the record of why the doctrine carried this caveat for so long.

## How `commandem stream` works

Long-lived NDJSON emitter on stdout. Foundation for any always-on consumer (menubar shell, watch loops, future Raycast plugin) — and useful standalone for `commandem stream | jq` debugging.

Protocol (one JSON object per line, `\n`-delimited):

1. `{"event":"hello","schema_version":1,"ts":"..."}` — emitted once at startup.
2. `{"event":"snapshot","projects":[...],"ts":"..."}` — full project list with merged source state.
3. `{"event":"attention_enter","project":"<name>","ts":"..."}` — a project just entered the attention bucket.
4. `{"event":"attention_leave","project":"<name>","ts":"..."}` — a project just left the attention bucket (e.g., acked, snoozed, or state changed back to quiet/active).
5. `{"event":"error","message":"...","ts":"..."}` — a source-level error occurred. Stream continues; the next tick retries.

Polling interval: `--interval` flag, default 3s, floor 250ms (faster cadence overwhelms the source fan-out and gives no real responsiveness gain). State (ack/snooze) is re-read on every tick so changes from `commandem ack` in another shell take effect immediately.

SIGINT / SIGTERM exit cleanly via `signal.NotifyContext`. The snapshot pipeline (`snapshot.Fetch` / `snapshot.FetchFresh` in `internal/snapshot`) is shared with `cmdStatus` so the two surfaces stay in lockstep on what counts as attention.

Migration trigger: when a second always-on consumer needs the stream (menubar + something else, or one of them needs richer events like per-source `change` deltas), extract the protocol/encoder into `internal/stream/`. **(Trigger fired and was honored: `internal/stream/` shipped `fc1e672` as Encoder + SchemaVersion + IsLoopback + Diff.)** The `schema_version` **bump rule lives in one place -- the `SchemaVersion` doc comment in `internal/stream/stream.go`** (with a changelog): bump ONLY on a breaking change (renamed/removed event, or a changed payload shape an existing consumer parses); additive events and additive optional fields do NOT bump, because consumers ignore unknown events and unknown keys by contract. SchemaVersion is 2 today (the `approvals` event bumped it under an earlier "bump on any new event" reading; the additive per-project `bucket` field correctly did not). The menubar reads the hello `schema_version` and warns once if the stream is newer than the app was built against (`streamSchemaVersionBuiltAgainst`), turning the field from decorative into a diagnostic.

Chat stream note: a historical `message` event (`"historical":true`) that was read from Commandem's own kept copy (`internal/chatcopy`) instead of the agent's session files also carries the additive field `"history_source":"commandem_copy"`. Absent for every other message; clients may label it and must ignore it otherwise. See `docs/design-chat-fallback-copy.md`.

## How commandem recall scope works

Cross-project memory (`commandem remember`/`commandem recall`, `autopilot
--seed`'s `buildMemorySeed`, and the MCP `commandem_recall` tool) is
**fleet-wide by default** — a lesson recorded for one project is retrievable
from any other, the cross-project moat. D10 (owner decision, 2026-10-15)
made that default a **preference** instead of a hardcoded behavior, with a
disclosed precedence chain and a privacy opt-out, both measured against
`internal/ctxeval`'s retrieval-quality corpus (`retrieval-quality` (internal, not in this repo)).

**Four named scopes** (`internal/memory.Scope`): `fleet` (every project,
the default), `project` (the caller's own project only), `project+general`
(the caller's own project plus untagged/"general" lessons — entries with no
`Project` at all), and `theater` (theater synergy #4, 2026-10-29: every
project sharing a cross-project THEATER, `registry.Campaign.Theater`, with
the caller — bare `theater` derives the allowed-project set from the
caller's OWN theater membership, unioned across every theater it belongs
to when more than one; an explicit `theater:<name>` names one directly,
independent of the caller's own membership). `internal/memory.SearchScoped`
(and, for `theater`, the allowed-project-set-aware
`internal/memory.SearchScopedInSet`) is the shared primitive every surface
funnels through.

**Precedence (highest first):**

1. An explicit **per-call override** — `recall --scope fleet|project|
   project+general|theater|theater:<name>` on the CLI. An invalid value
   here is a real error (a typo in a flag you just typed should be loud),
   and that holds for `theater:<name>` too: naming a theater the registry
   has never heard of errors the same way. The ONE asymmetry: the SAME
   unresolvable theater name reached via the `recall_scope` PREFERENCE
   (layer 3 below) degrades to fleet instead of erroring — a stale config
   value must never hard-fail recall, the same leniency every other
   invalid preference value already gets.
2. An **agent definition's own declared project scope** — on the MCP
   surface, a `commandem mcp --projects <names>` restriction (compiled from
   a `commandem.agent`'s `[[mcp_servers]].projects`, see
   `design-agent-builder` (internal, not in this repo) section 4.2's "D10" allowlist clamp)
   governs independently, since that process is always spawned FOR one
   agent definition's scope. `mcpClampRecallResults` is both the project
   clamp AND the enforcement point for layer-4's opt-out on this surface —
   see its doc comment for why a separate filter there would be dead code.
3. The **`recall_scope` global preference** (`settings.toml`, via `prefs
   recall_scope <value>` / `prefs --json`; default `fleet`). A hand-edited,
   invalid preference value degrades to `fleet` rather than erroring —
   recall must never hard-fail over a stale config value nobody is actively
   looking at.
4. **Built-in default: `fleet`.**

A `project`/`project+general`/bare `theater` scope with no determinable
caller project (e.g. `commandem recall` run outside any registered repo)
**degrades to `fleet`**, disclosed in the reason — never a silent empty
result. A caller project that resolves but belongs to NO theater at all
degrades the same way, equally disclosed (an explicit `theater:<name>` has
no such case — it never depends on the caller's own membership). The
caller project is inferred from cwd the same way `commandem tell` infers
its sender (`projectForCwdName`).

**Orthogonal: the `[memory] share` per-project opt-out** (`commandem.toml`,
`registry.MemorySharedOrDefault`) controls whether a project's OWN lessons
may be recalled by OTHER projects, regardless of which scope they used — a
project always sees its own lessons, even with `share = false`. Explicit
`share` always wins; unset defaults to `false` when `[privacy]
classification` is `confidential`/`restricted` (a privacy-sensitive project
opts out without a second knob) and `true` otherwise. Enforced in
`cmd/commandem`'s `excludeUnshared` (the real, load-bearing filter — the CLI
has no pre-existing project-set clamp to lean on the way MCP does).

**Self-describing output** (every recall result states which scope applied
and why): the CLI prints `commandem: recall scope: <scope> (<reason>)` to
stderr and nests a `"scope":{"scope":...,"project":...,"reason":...}` object
in `--json`; under `theater` scope that object additionally carries
`"theaters":[...]` — the actual theater name(s) the resolution matched
(disclosed as a union, never collapsed to one, when the caller belongs to
more than one). The MCP tool adds `scope`/`scope_reason` to its JSON result.


## Planned shape (SUPERSEDED -- retained as historical record)

The layout below was the original plan. All of it shipped; the actual
layout (documented in "Project layout" above) supersedes it. Beacon
as a source was retired (see "Beacon-source retirement"). The multi-
source fan-out, `internal/store/`, `internal/actions/`, and the
registry all landed as planned or better.

## Tuning suggested actions

`rules.Suggest(p)` (in `internal/rules/`) decides the one short string shown under each "attention" row; `rules.Bucket` is the attention/active/idle policy (focus-aware: `rules.Focus` promotes a focused project idle→active and `rules.FocusTag` annotates it; ambient only, never attention/notify), `rules.Hash` the ack-invalidation hash, `rules.Tags` the per-source annotations. Edit `internal/rules/` to change attention policy. Heuristic is opinionated — gh review / agent-planned → attention; failing periodic checks → investigate; finished long-run → review + queue; error → debug; open-in-VS-Code or recent Claude/chat → active (not idle). The package exists for cohesion (several sources feed it: git/gh/claude/agent/vscode); a true rules *table* (vs. branches) is still YAGNI until the policy genuinely needs data-driven configurability.

This attention policy is MEASURED, not asserted (benchmark-roadmap B7): `internal/rules`' `TestAttentionPrecision` scores a labelled synthetic fixture against the real `Bucket`/`AttentionReason` and computes precision/recall PER REASON (approvals, stalled, monitor-down, links, agent-plan, killed, review, error, failing-checks, finished-run) plus overall, gated so a `Bucket` change can't silently make a reason noisier or blinder. The published table (`attention-precision` (internal, not in this repo), regenerable via `COMMANDEM_UPDATE_ATTENTION_DOC=1`) names `finished-run` (the urgency-45 floor) as the reason most likely to be noise. The benchmark is measurement only -- it never modifies the policy.


