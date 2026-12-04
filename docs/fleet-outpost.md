# Outpost fleet aggregation and the mobile read+converse flow

> Moved verbatim from the root CLAUDE.md (original line ranges: 3344,3540). Unedited.

## How Outpost fleet aggregation works (phase 3)

The Outpost `commandem node` (a headless Linux box that runs agent
work) was v1-standalone: it owned its runs and the Mac couldn't see
them. Phase 3 closes that WITHOUT a cloud relay and WITHOUT iCloud
(nodes are Linux; iCloud sync is Mac-only). The apex model holds --
the Mac is the command center, the node an execution surface -- so
aggregation is a Mac-side READ of each node's own web API, not a
bidirectional state merge.

- **`internal/fleet` + `nodes.json`.** `commandem fleet add <name>
  <url> --token-file F` registers a node (name + web base URL +
  bearer token) in `nodes.json` under the support dir. It is a
  SECRET file (0600 -- it holds node bearer tokens) and is
  DELIBERATELY excluded from `sync-state`'s iCloud set (an
  allowlist, so it's out by default; a note in `syncableFiles`
  guards against a future add). `fleet` / `fleet ls` lists nodes +
  reachability + run counts; `fleet rm` unregisters.

> Superseded (2026-11-12): the surfaces are named Fleet, Bridge, Outpost, Crew, Squadron and Log, and screens follow Plan, Bridge, Review; there is no Agents window or Runs/Monitor screen name in the new set.

- **The merge is Go-side, at the verb layer -- so the whole Mac
  surface inherits it for free.** The menubar + iOS read the queue
  from the LOCAL CLI (`commandem queue --json`), not HTTP, so folding
  remote runs into `queueOnce` (cmd/commandem/agentq.go) AND
  `handleQueue` (/api/queue, for the phone) makes node runs appear in
  the Agents window, the home feed, and the iOS fleet view with ZERO
  Swift changes. `remoteRunsForQueue` pulls each node's existing `GET
  /api/queue` concurrently (bounded fan-out + per-node timeout),
  converts each to an in-memory `agents.AgentRun` (never persisted),
  and namespaces the id `<node>:<run_id>` -- because a node-local id
  (unix+random) can collide across nodes and the queue keys runs by
  id. `AgentRun.Node` carries the origin (additive/omitempty).

- **Offline-tolerant by construction.** A dead or slow node is
  skipped this refresh with a stderr note (`noteUnreachableNodes`),
  never blocking the disk-hot local listing -- the same discipline as
  the snapshot source fan-out. With no nodes registered the whole path
  is a cheap no-op.

- **Kill-through (the one mutation).** `commandem kill --run
  <node>:<id>` detects the namespace, looks the node up, and POSTs to
  its EXISTING `/api/dispatch {"action":"kill","flags":{"run":<id>}}`
  (un-namespaced) -- the node enforces its own run-id validation +
  `--allow-dispatch` gate. So the Mac (and the phone's kill action,
  which rides the same endpoint) can stop a run anywhere in the fleet.

- **Attention fold-in (the "one attention view" half).** The queue
  SHOWS remote runs, but a node's failed / awaiting-approval run used to
  never raise ATTENTION on the Mac -- it lived only in `commandem queue`,
  not `commandem status`. `fleetAttention` (cmd/commandem/fleet.go) closes
  that: it reuses the same bounded, offline-tolerant `remoteRunsForQueue`
  pull, keeps the runs that need you (failed / awaiting-approval, via the
  pure `filterFleetAttention`), and `commandem status` renders them as a
  "Fleet needs attention" section (namespaced `<node>:<id>`, so
  `kill --run` targets one) plus an additive `fleet_attention` key in
  `status --json` (the frozen `sources` shape is untouched). A NO-OP when
  no nodes are registered (the common case costs nothing). This is the
  milestone's "fold nodes into one queue + attention view" realized for
  the CLI attention surface; the live `stream` now folds it too (the
  `snapshot` event carries an additive `fleet_attention` key, pulled at
  most every `fleetPullInterval` (20s) so a fast stream cadence never
  hammers nodes, and omitted when empty so the wire is unchanged for
  older consumers), so the menubar/phone mirror the same cross-surface
  attention without each doing its own per-tick node pull -- the "one
  attention view" milestone realized for the live feed, not just the CLI.

- **Scope extended deliberately (user decision, 2026-07): remote-enqueue
  is now IN, at the safest rung only.** `commandem enqueue <node>:<project>
  "<task>"` STAGES a task on a registered node over its OWN gated
  `/api/dispatch` (`fleet.EnqueueRemote`), mirroring the `kill --run
  <node>:<id>` through-path -- routed remote ONLY when the prefix is a
  REGISTERED node, so a local project whose name contains ':' still
  resolves locally. This does NOT breach "a bearer token must not be a
  remote shell": the endpoint it hits is the SAME one the phone already
  uses, `enqueue` STAGES a durable AgentRun (phase queued) and executes
  NOTHING, and the node's own runner runs it later under the node's
  guardrails (denylist floor, quota-gating, plan-only unless the node
  opted into `--auto-execute`). What stays OUT is free-form EXECUTION from
  the Mac (a remote `exec`, or `conduct --execute` targeting a node) --
  immediate remote command execution IS the "bearer token as remote shell"
  line, and it is held for everything except the one narrow, guardrailed
  exception below (`op start --node`, owner decision 2026-10-29): there is
  still no remote shell, no free-form goal/task reaching a node from this
  surface, and no new authority for enqueue/kill. So the Mac now SEES
  (queue fold-in), STOPS (KillRemote), PUSHES the safest kind of new work
  (EnqueueRemote), and -- as of the named exception -- DISPATCHES an
  ALREADY-STAGED operation to a node it owns; it still does not run
  arbitrary commands there.

- **Scope moved deliberately (owner decision 2026-10-29): Mac-triggered
  `op start` on a registered fleet node is now IN** (theater synergy #6,
  "Operations on the Outpost", orchestration DESIGN.md option B). This is
  the one place that line above is actually crossed -- recorded honestly
  rather than folded into the enqueue bullet's language, because enqueue
  stages inert text while this triggers real, unattended, multi-turn
  execution on the node. `op start <id> --node <name> --execute` POSTs
  `{"action":"op-start","flags":{"op":"<id>"}}` to the node's OWN gated
  `/api/dispatch` (`fleet.DispatchOpStart`, mirroring `EnqueueRemote`'s
  shape exactly), which the node maps to `commandem op start <id>
  --execute --yes --detach` (--detach forced server-side, since a
  multi-stage operation's real dispatch+integrate loop outlives the
  dispatch handler's bounded 30s HTTP context). Every other guardrail is
  unchanged and still holds: explicit, owner-typed authorization only
  (`--execute`, confirmed once unless `--yes` -- no schedule, no daemon);
  refused outright inside an unattended agent run or a plugin-invoked
  commandem (`op start` is already self-gated for every action, `--node`
  carves out no exception); the node's own `--allow-dispatch` gate and
  bearer token, unchanged; plan-bound like `conduct --execute` (the
  request carries ONLY an operation id -- no goal/task text ever reaches
  this surface, so a bare goal has nothing to attach to; the plan must
  already exist, staged on the NODE via `op plan --stage` run there, per
  `docs/node-deploy.md`'s runbook); the node's own RiskyToolDenylist floor,
  quota-gating, and `commandem kill` stop sentinel, unchanged; and the Mac
  still only ever SEES (queue/fleet fold-in) and STOPS (`kill --run
  <node>:<id>`) the resulting runs, never drives their integration (that
  stays entirely local to the node, same as every other node-hosted run).
  **Unverified end to end**: proven only against a fake node (`httptest`)
  in `internal/fleet`'s and `cmd/commandem`'s tests -- no real Outpost node
  is registered in this installation, so the path has never run against
  actual hardware.

- **Activity-feed folding (SHIPPED).** The last read-only piece of "one
  queue, one attention view": the Mac already SEES a node's LIVE runs in
  `queue`; now its FINISHED work shows in the feed too. `fleet.FetchReceipts`
  pulls each node's receipts from the SAME `GET /api/queue` response
  (runs + receipts share one round-trip via `fetchQueue`), and the
  `commandem activity` verb folds them into the cross-project feed as
  `run` events namespaced `<node>:<project>` (control-stripped like the
  queue fold-in; an undated receipt is dropped). Because the menubar home
  feed reads `commandem activity --json`, node receipts appear there with
  ZERO Swift changes -- the same free-fold-in the queue path used. Only
  the UNSCOPED cross-project feed folds remote in (a `<pattern>`-scoped
  feed stays local -- a node's runs aren't tied to a local project);
  offline-tolerant (a dead node is noted on stderr, never blocks the
  disk-hot local feed); a no-op with no nodes registered.

## Local models over an Outpost and from the phone (Mission m-8edbf066)

- **Phone and web: supported.** `/api/chat` routes `agent: "local"` through the
  same turn-agent path as every other provider, and the session list, history
  and picker include Local. It works wherever `commandem web` runs next to the
  local model server (`COMMANDEM_LOCAL_LLM_URL` or a discovered ollama, LM
  Studio or llama.cpp). Pinned by `TestWebChatLocalTurnStreamsLikeAnyProvider`.
- **Outpost: not supported.** The Mac sees, stops and stages tasks on a node; it
  does not start a chat there or choose the node's provider. `enqueue --agent
  <provider> <node>:<project>` is refused ("not supported until the node
  dispatch contract carries providers"), and `--agent local` is refused earlier
  because unattended local turns have no tools. Pinned by
  `TestEnqueueOnAnOutpostRefusesALocalAgent`. Running a local model for a node's
  own runner would need the dispatch contract to carry a provider first.

## How the v0.2 mobile read+converse flow works

The Mobile remote access milestone's core rung: READ a project's Claude
chats from the phone AND CONVERSE (resume + send a turn) over the same
bearer-auth'd, Tailscale-frontable `commandem web` server as the rest of
`/api`. Three endpoints in `cmd/commandem/web_chat.go`, all
transport-agnostic (they don't know or care whether the reader reached
them over Tailscale, a Cloudflare Tunnel, WireGuard, or the LAN):

- `GET  /api/sessions?project=X` -- list a project's chat sessions (read-only).
- `GET  /api/session?project=X&id=Y` -- one session's user/assistant turns,
  parsed from the `~/.claude` transcript by `readTranscriptMessages`
  (text only; tool_use/tool_result/system lines skipped; torn trailing
  lines ignored) -- enough to render the conversation before resuming it.
- `POST /api/chat  {project,resume,message,idempotency_key,...}` -- resume a
  session (or start fresh when `resume` is "") and send ONE turn, streaming
  the `agents.ChatEvent` NDJSON straight to the response as claude produces
  it. One HTTP request = one turn: the handler feeds exactly the message
  then EOF, so the proxy runs the turn, streams events (delta / assistant
  `message` / `result`, including the new session id to resume next time),
  and returns. The turn is bounded by the request context (a disconnecting
  client cancels it). `Content-Type: application/x-ndjson` +
  `X-Accel-Buffering: no`, flushed after every write so events reach the
  phone as they're produced.

SOVEREIGNTY holds: every session stays ON THIS MACHINE (`~/.claude`
transcripts); these endpoints only READ them and stream a resumed turn,
nothing syncs to a cloud. This is the local-first contract realized on the
phone, not a hosted chat backend.

SAFETY: the two GET reads are ordinary token-gated data. `/api/chat` is
MUTATING (it spawns claude and spends your subscription quota), so it rides
the same `--allow-dispatch` gate + `>= 32`-char token as `/api/dispatch`
(refused 403 when dispatch is off). Off-thesis free-form shell stays OFF
this surface -- a bearer token must not be a remote shell.

IDEMPOTENCY (the flaky-mobile-link guard, `idemGuard`): a dropped
connection mid-turn makes a phone retry, which without a guard would
re-run the turn and spend a SECOND slice of quota. The client sends a
stable `idempotency_key` per turn attempt (the SAME key on a retry); the
first claims it, a duplicate within `idemTTL` (15m) gets a 409 instead of a
second claude spawn. In-memory by design (the risk is seconds-apart
resends; a server restart is a fine boundary), bounded at `idemMaxKeys`
with opportunistic + oldest-drop eviction. Per-key, never a global block on
the endpoint.

This flow is proven end to end by `TestWebChatLiveTurn`
(`cmd/commandem/web_chat_test.go`): a registered project + a FAKE `claude`
pinned via `COMMANDEM_CLAUDE_BIN` drive a real turn through the handler,
asserting the delta/assistant/result NDJSON round-trip AND the 409 on a
duplicate key -- with NO real quota spent. `COMMANDEM_CLAUDE_BIN`
(`internal/claudebin`) is the deterministic seam that makes this hermetic:
`claudebin.Path()` checks `/opt/homebrew/bin/claude` before `$PATH`, so a
PATH-only fake would be shadowed by the real binary on a dev machine; the
override pins the fake ahead of the search (a stale value falls through, so
it can't silently break chat). It doubles as a way to force a
non-standard / version-pinned `claude` install.

The native iOS app and the mobile-first WEB CLIENT (owner decision
2026-10-14, reversing the 2026-07 PWA de-scope -- see the
richer-remote-dashboard scope bullet) both consume these same endpoints.


