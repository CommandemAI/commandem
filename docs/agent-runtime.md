# How the agent runtime works

> Moved verbatim from the root CLAUDE.md (original line ranges: 3071,3343). Unedited.

## How the agent runtime works (phase 15b)

Deliberate, user-approved product-shape extension: commandem can run
agent work unattended across projects, not only dispatch an
interactive session. The doctrine is **guardrails before autonomy**
and **no silent execution**:

- `commandem enqueue` writes a durable `AgentRun` (queued); it never
  spawns claude. `commandem queue` is the aggregated review surface.
- `commandem runner` is the only thing that executes the queue, and
  only when *you* start it (never daemon/status-triggered). It is
  PLAN-ONLY by default (read-only); `--auto-execute` (off by
  default) is the explicit opt-in to also execute.
  An approved run (`approve --run`, including through the launch card)
  executes a stored `default` mode as `acceptEdits`; `runner --auto-execute`
  has no per-run human and forwards `default` unchanged, where a headless
  turn cannot edit files.
- The `agents.RiskyToolDenylist` DEFAULT floor applies on every run, every
  mode (now the default content of the editable fleet policy -- see the
  `policy` verb: lifts exist but only via explicit `unsafe_allow` config,
  disclosed at every spawn; nothing lifts silently): an unattended agent may do anything locally
  reversible (edit/add/rm/commit) but is denied the egress + history
  CATEGORY -- git push/reset/rebase/filter/remote/tag, the network
  clients (gh/curl/wget/rsync/scp/ssh/nc), package publishers, the
  cloud CLIs, and claude's WebFetch. HONEST SCOPE (do not overstate as
  "physically cannot push"): it is a best-effort DENY-BY-NAME floor.
  claude's `--disallowedTools` matches the command prefix, so a
  determined agent in bypass mode can still wrap a denied command
  (`git -C <dir> push`, `sh -c "curl ..."`). Closing that needs a real
  sandbox / network isolation, not more patterns; the denylist raises
  the floor, it is not an airtight guarantee. You review the diff and push.
  THE REAL SANDBOX NOW EXISTS as an opt-in (phase 347): `autopilot
  --sandbox` runs the agent under one seatbelt profile confining writes to
  its run dir AND egress to a loopback model-API proxy -- the wrapper class
  dies at the KERNEL there (measured, `sandbox-spike` (internal, not in this repo); behaviorally
  proven against an agent-shaped escape attempt). Fail-closed without
  sandbox-exec; honest caveat: it confines the agent's directly-spawned
  tools, not claude's own detached transcript helper.
  That leak is now MEASURED, not just asserted: `internal/redteam` scores a
  labelled adversarial corpus against the REAL matcher (read-only, no
  execution) into a published ESCAPE RATE per evasion technique
  (`guardrail-escape-rate` (internal, not in this repo); regression-gated by
  TestGuardrailEscapeRate). Roadmap B5 -- the direct forms block at 0%, the
  wrapper/flag classes leak as expected, and a repository-sourced
  unsafe_allow of a protected entry stays refused at 0% escape.
  ONE deliberate, per-run exception exists: `autopilot --allow-web`
  (`agents.EffectiveDenylist`) lifts ONLY the web-fetch subset (WebFetch +
  curl + wget) so an agent can read web content; the rest of the floor
  (push/publish/ssh/scp/rsync/nc, cloud CLIs, git history rewrite) stays
  denied. It is off by default, confirmed in the prompt, and logged even on
  `--yes` (no silent escalation). "Non-overridable floor" is now precise:
  non-overridable EXCEPT this named, logged, opt-in web subset.
- A SECOND named exception, INTERACTIVE-only: `commandem chat --approve
  --allow-elevated` (env `COMMANDEM_CHAT_ALLOW_ELEVATED=1`; `agents.ChatDenylist`
  / `agents.MatchElevatedTool`). In interactive chat there is a human watching
  every turn, so the floor's *liftable* remainder (the SAME set `--allow`
  reaches: git push / gh / curl / wget / WebFetch) is dropped from
  `--disallowedTools` and routed instead to the existing PreToolUse gate -- the
  supervising human Allow/Denies each call, and an approval is logged as an
  elevated escalation. The protected set (`denylistProtectedFloor`: history rewrite,
  ssh/scp/sftp/rsync/nc, publishers, cloud CLIs, nested agent CLIs) is not
  offered as a prompt here; the owner can still lift any entry in their own
  policy (`unsafe_allow`, disclosed; owner decision 2026-12-06, no entry is
  non-liftable). A lift in a repository's `commandem.toml` is never honored. In Full auto the same set stays enforced in every engine unless the owner lifted it, while `git push`, `gh`, `curl`, `wget` and `WebFetch` stay allowed. Fail-safe by construction: the lift is honored ONLY when a live gate
  exists (`--approve` + default mode + gate up); otherwise the full floor
  applies and a notice says so. Off by default -- a raw `commandem chat` is
  unchanged (full hard wall). This is the doctrine held, not loosened: an
  UNATTENDED agent still gets a hard wall (no human to gate); an interactive
  session gets a human-gated prompt instead of a silent wall.
- Read-only agent CLI calls are not floor matches (OWNER DECISION 2026-11-28,
  trigger: a Full-mode prompt for `claude --help | grep ...` from a coordinator
  subagent). Every agent CLI (claude, codex, gemini, agy, ...) is a hard-floor
  entry because a spawned agent inherits none of the run's wall. The exemption
  is deterministic Go, `policy.ReadOnlyAgentCLI`, shared by
  `agentpolicy.MatchFloorTool` (the gate) and `policy.Effective.Test`
  (`commandem policy test`), and covers ONLY `<bin> --help`, `-h`, `--version`,
  `help`, and `<bin> <subcommand> --help` for claude, codex, gemini and agy,
  with no other argument. Compounds are judged per segment, so
  `claude --help; claude -p x`, `claude --help | claude -p x`, redirects,
  substitutions, `env`/assignment prefixes, absolute paths and shell wrappers
  around a session call still hit the floor. An owner or repository deny of the
  binary still wins. The exemption does not touch the native
  `--disallowedTools` wall: where that wall is up (no armed override) the CLI
  itself still refuses the call; it only removes the prompt where a gate
  decides.
- A THIRD named exception, the strongest and the most explicit (OWNER DECISION
  2026-07-26): `commandem chat --approve --allow-override` (env
  COMMANDEM_CHAT_ALLOW_OVERRIDE=1, prefs `chat_allow_override`) arms ONE-TIME
  HARD-FLOOR OVERRIDES. Rationale: the hard floor exists because no human is
  watching; an armed override puts the human AT the gate for every single
  call, so it does not contradict the floor's premise -- it completes it for a
  power-user tool. Mechanics: `policyChatWall` drops the ENTIRE default floor
  from --disallowedTools ONLY when armed alongside a LIVE gate (the elevated
  fail-safe, reused); each floor call then PROMPTS with the card's heaviest
  label (`MatchFloorTool`, disjoint from the liftable matcher by
  construction); every decision is audited kind="override" and an approval
  emits a logged "ran ONCE because you said so" system message. Three
  invariants hold: USER-AUTHORED deny entries never drop (a standing "never"
  outranks the in-the-moment hatch); nothing standing is ever granted (the
  gate is per-call); and UNATTENDED runs + bypass autonomy tiers are untouched
  -- the absolute wall still applies wherever no human watches. The denial
  explainer names the arm path, so a wall is never a dead-end.
- Single-flight: the existing cross-process quota `flock` serializes
  runner work against interactive `chat`/`ask`. `RunnerShouldPause`
  holds the loop off while Claude quota is in overage; `--budget-runs`
  + per-run `--max-budget-usd` are independent backstops.
- `commandem kill` is the hard brake: SIGTERMs in-flight workers and
  drops a cross-process stop sentinel the runner checks every tick
  (so a wedged loop still halts); `--clear` lifts it.
- Crash-safe: phase transitions commit *before* claude spawns (the
  `commandem next` discipline); a crash reconciler marks runs whose
  worker pid is gone as failed. Phase writes also can't resurrect a
  finished run: `Store.mutate` runs its closure against the
  freshly-reloaded-under-flock state, and `PutRun` refuses
  (`ErrTerminalRun`) to overwrite a run another process already moved
  to a terminal phase (done/failed/killed) -- so in the kill/runner
  race, a worker's late `Executing->Done` write loses to `kill`'s
  `Killed` instead of clobbering it. `kill` treats that refusal as a
  benign "already finished" race, not an error.
> Superseded (2026-11-12): the surfaces are named Fleet, Bridge, Outpost, Crew, Squadron and Log, and screens follow Plan, Bridge, Review; "Command Center" is the old label.

- `commandem autopilot` (`internal/autopilot`) is the run-to-goal
  extension: it auto-approves tools (`--mode bypassPermissions`, under
  the SAME RiskyToolDenylist floor) and auto-sends a continuation prompt
  each time the model pauses, chaining turns via `--resume` (the
  `agents.RunTurn` session-aware primitive). It is the most autonomous
  verb, so it holds the doctrine hardest: it confirms once (unless
  `--yes`), stops on ANY of the AUTOPILOT_DONE sentinel / an `--until`
  goal-check / a turn cap / a cumulative budget cap / the `commandem kill`
  stop sentinel (polled via `agents.StopRequested` between turns), and
  logs every turn. The loop (`autopilot.Run`) is pure -- claude
  execution, the goal-check, and the stop signal are injected -- so it
  is unit-tested without spawning claude. `--detach` (also on orchestrate/
  conduct with `--execute`; `cmd/commandem/detach.go`) re-execs the run in
  its OWN session (Setsid + stdio->log under ~/Library/Logs, guarded by
  POLARIS_DETACHED=1 so it never re-detaches) so it OUTLIVES the launcher
  -- a terminal that closes OR the menubar app quitting+relaunching after
  a rebuild. It requires `--yes` (a backgrounded run can't prompt); the
  kill switch is unaffected (the stop sentinel is polled regardless of
  parentage). The menubar Command Center passes `--detach` on its execute
  paths, closing the one gap where in-app-launched agent work did not
  survive an app relaunch. See docs/dev-workflow.md (run-vs-develop:
  Go changes hot-swap the binary the app execs; only `menubar/` changes
  force a relaunch; durable state always survives).
  AGENT-AGNOSTIC (2026-09-17, owner: "we're a useless orchestrator if we
  can't apply the harness to all agents"): `autopilot --agent codex|gemini|
  antigravity|goose|local` builds the loop's TurnFunc from the SAME
  resume-per-turn adapters chat uses (`agents.UnattendedTurn`), so sentinel,
  `--verify` + `--pristine-tests` + `--verify-guard`, `--worktree`, kill,
  turn/budget caps, receipts, `steer`, and a2a delivery all inherit
  unchanged. The loop was always pure (`autopilot.Run` takes a TurnFunc); the
  claude binding was one hard-wired `agents.RunTurn` call in the command.
  The guardrail MECHANISM differs and is disclosed, never faked: a non-claude
  agent runs under its NATIVE sandbox (`ChatOpts.Unattended` caps the mode so
  codex gets `workspace-write` -- network blocked at the kernel, stronger
  than the deny-by-name floor -- never `danger-full-access`; the child gets
  the `COMMANDEM_AGENT_RUN=1` marker like a claude child). The claude-only
  flags (`--sandbox`, `--allow`, `--allow-web`, `--cap`) are REFUSED for a
  non-claude agent rather than accepted and inert, and `--verify` is
  REQUIRED (`--force` to run ungated): with no tool floor the verifier gate
  is the guardrail, and our own 2x2 measured codex subverting an ungated
  verifier 14/15 and 15/15 under either completion wording -- the Arm E
  wording lever is claude-specific and buys nothing there. Two honest
  limits: cost is whatever the adapter reports (codex under a subscription
  reports none, so `--max-turns` is the operative cap and the spawn line
  says so), and the cap/unattended marker is declared by the CALLER
  (`ChatOpts.Unattended`) on purpose -- `capUnattendedMode` reads the marker
  from the current process env, but autopilot is the parent that SETS it on
  its child, so an env read there would see it unset and let full access
  through (test-pinned: TestUnattendedTurn_NeverHandsTheAgentFullAccess).
  ENGINE SEAM (2026-11-12, Mission m-90238485; `design-agent-agnostic-runtime` (internal, not in this repo)):
  the runner, `approve --run`, orchestrate, conduct, swarm, recipe fan-out and
  op dispatch no longer carry private claude-or-adapter branches. They call
  `admitEngine` (pre-spawn, before any worktree, run record or spend) and
  `newEngineTurn` (cmd/commandem/engine_turn.go), which owns the
  plan/execute mode per engine and returns the posture used
  (`agents.EnginePosture`, one table in internal/agents/engine_posture.go).
  Claude's argv is pinned byte-identical to the pre-seam calls
  (TestEngineTurnClaudeArgvIsByteIdenticalToTheDirectCalls). Autopilot keeps
  its own claude branch (quota-stall wrapping, `--sandbox`); folding it in is
  open. The seam is not every execute path: `ask`, `nudge` and autopilot's
  own branch spawn outside it (legacy `approve <project>` is admitted through
  `admitEngine` since 2026-11-12). Owner decisions 2026-11-12, with refusals
  happening before a run record exists on the fan-out and enqueue paths (the
  runner and `approve --run` refuse on an existing record and mark it
  Failed): a tool-less `local` run is refused on every execute seam;
  an explicit dollar cap (`--max-budget-usd`, a template `max_budget_usd`) on
  an engine that reports no cost is refused and names `--max-turns`; goose
  is refused in fan-outs, the runner and `approve --run` (autopilot unchanged);
  Antigravity workers, including Squadron workers and standalone autopilot,
  require macOS seatbelt. On `main` (`prepareAntigravitySeatbelt`), both unattended
  workers and interactive watched turns (including Full auto) run under seatbelt:
  execute and watched non-Plan turns allow the workspace, five minimal store
  subpaths (`announce`, `announce_acks`, `announce_named`, `squadrons`, `slots`),
  the selected account's provider state, and private scratch (see "Antigravity"
  below). Plan workers cannot write the workspace. This profile does not confine network
  egress. `approve --run`
  does NOT waive the verify gate for a non-claude engine; `op start`
  refuses a non-claude lane whose Mission has no gate (`reviewed_gate_required`,
  already enforced, now test-pinned). The posture is
  recorded additively on the run (`queue --json` `posture`), the receipt and
  `debrief` (a `Ran under:` line; none/unknown enforcement reads
  "unverified"), replacing the old blanket `mode: bypassPermissions` that
  fleet workers recorded for every engine. Fan-out confirmations name the
  engine's real mechanism instead of the claude deny-list floor. Verified
  with fake engine binaries only; the paid real-engine check is planned in
  `plan-real-engine-canary` (internal, not in this repo) and has NOT run, so call this
  "fake-engine verified".
> Superseded (2026-11-12): the user-facing name Swarm is now Squadron (and Team is now Crew); the `swarm` and `op` verbs have shipped, so "that door stays closed" is dated. The "no self-starting" constraint is unchanged.

> Superseded (2026-11-12): the surfaces are named Fleet, Bridge, Outpost, Crew, Squadron and Log, and screens follow Plan, Bridge, Review; "Command Center" is the old label.

- `commandem orchestrate` (`internal/orchestrate`) is the DELIBERATE,
  BOUNDED parallel fan-out: when a goal genuinely decomposes into
  independent sub-tasks, it runs them concurrently instead of serially.
  It is explicitly NOT an always-on agent swarm (that door stays closed)
  -- it is a one-shot, USER-INVOKED, capped fan-out where each sub-task
  is an ORDINARY autopilot run, so every guardrail above is inherited
  unchanged: the RiskyToolDenylist floor, per-sub-task turn/budget caps,
  `commandem kill` (polled between launches AND inside each run), and a
  receipt per sub-task. Three things make the parallelism safe: (1) each
  sub-task runs in its OWN throwaway git worktree (`internal/worktree`),
  so concurrent agents never touch each other's files or your live tree
  -- and because the worktrees are distinct dirs, they don't even
  contend on the per-project agent lock; (2) concurrency is capped at
  `--fanout` (default 3) with a hard `maxFanout` ceiling -- bounded, not
  unbounded; (3) it is dry-run by default (shows the decomposition + the
  worktrees it would create) and confirms once before `--execute`, like
  autopilot. Sub-tasks are EXPLICIT (`--task` entries, >=2; one task is
  just `autopilot`) -- no hidden LLM decomposition. Worktree creation is
  serialized (a mutex) to avoid a git index.lock race; receipts are
  written serially from the main goroutine after the fan-out joins (the
  in-process flock doesn't serialize goroutines). The loop
  (`orchestrate.Run`) is pure -- the per-sub-task agent execution is
  injected -- so the concurrency bound + stop-skips-remaining behavior is
  race-tested without spawning claude.
  CROSS-PROJECT mode (`orchestrate --goal "..." --all|--group|--tag`,
  `orchestrateAcross`; the app's Command Center surfaces it as "Broadcast a
  goal" -- the CLI verb stays `orchestrate` per the predictable-verb
  doctrine, branding lives at the UI layer only. The earlier "Engage" brand
  was dropped in a UX pass that unified the Command Center's fan-out
  vocabulary to plain verbs: Broadcast a goal / Run a command / Queue a
  task) is the deliberate, guardrail-preserving answer to
  "agents across ALL my projects" -- it broadcasts ONE goal to a selected
  SET of projects, each an isolated autopilot run in its OWN worktree in
  its OWN repo, instead of N sub-tasks in one project. It is the SAME
  bounded fan-out (reuses `orchestrate.Run` + the worktree/autopilot
  machinery, capped at `maxFanout`), so every guardrail is inherited
  UNCHANGED: dry-run by default, confirm-once, the RiskyToolDenylist floor,
  `commandem kill`, per-run turn/budget caps, a receipt per project, and
  changes that land on per-repo branches you review before merge. It is
  STILL user-invoked + one-shot -- NOT the always-on swarm (that door stays
  shut). A per-project health gate drops unhealthy projects with a note
  (unless `--force`) so one bad project can't block the broadcast. This is
  the line held deliberately: broadcast a bounded, isolated, reviewable
> Superseded (2026-11-12): the user-facing name Swarm is now Squadron (and Team is now Crew); the `swarm` and `op` verbs have shipped, so "that door stays closed" is dated. The "no self-starting" constraint is unchanged.

  fan-out YES; a self-starting auto-merging swarm NO.

**Fan-out operating policy (learned from the 2026-09-05 5-task run, ~$13.40).**
When dispatching an `orchestrate`/`conduct` worktree fan-out of ROADMAP
(feature-building) tasks, three rules — the first is the important one:
- **The `--verify` gate must assert the DELIVERABLE, not just repo health.**
  `go build ./... && go test ./...` PASSES ON THE UNCHANGED REPO, so it accepts
  a no-op: in the 2026-09-05 run `pair --json` was absent, yet its sub-task
  reported "goal complete, no changes" and the vacuous gate let it through (a real
  false-completion; the capstone verifier-design thesis, in the wild). The gate
  a task is graded on must fail when the work is absent — e.g.
  `commandem <newverb> --help` exits 0, `grep -q <newsymbol> <file>`, or a NEW
  named test the task must add and run. "The repo still builds" is not "the
  feature was built." The other no-change task, `skills install`, already
  existed at the captured base and was an honest result. See
  [[feedback-fanout-gate-and-budget]].
- **Do not under-budget.** The orchestrate/conduct default is already
  `--max-budget-usd 10`; lowering it to 5 (as that run did) budget-capped 3 of
  5 tasks mid-work. Feature tasks want ~$10-15 / 30+ turns, or slice them to one
  file/verb.
- **Review branches before trusting the receipt or merging.** Receipts can read
  `error $0/1t` while the branch holds a 400-line working diff; always
  `git worktree add --detach <wt> <branch> && (cd <wt> && go build ./... &&
  go test ...)` and grade by what compiles + passes. Never auto-merge — it is a
  review-then-finish pipeline (3 of the 5 branches merged clean after a
  hand-finish; the other 2 were "already existed" and "genuinely missing").
- `commandem evidence <run-id> [--output PATH]` exports one reviewable JSON
  bundle joining the durable run lifecycle, receipt economics/diffstat,
  policy decisions in the run window, and correlated A2A events. File export
  is atomic and mode 0600; stdout is the default for pipelines.

State lives in `agents.json` (schema v2: per-project `State`
unchanged for back-compat + a `runs` array).

`commandem runner --install` registers a login launchd agent
(separate label/plist/log from the daemon). It is **kill-switch
safe by construction**: RunAtLoad + `KeepAlive=false` (launchd
won't respawn a killed runner mid-session), and the installed job
runs `runner --from-launchd`, which HONORS a `commandem kill` stop
sentinel (declines + exits) instead of clearing it — only a manual
`commandem runner` clears it (an automatic start is not the explicit
per-invocation intent a typed command is). `--auto-execute` at
install prints an explicit unattended-execution warning.

Probe result (`25b7da4` introduced `TestProbeRateLimitEvent`, fired
2026-05-20): headless `claude -p` **does** emit `rate_limit_event`
with `--output-format stream-json --verbose`. The shape (status /
resetsAt / rateLimitType / overageStatus / isUsingOverage) is
identical to what `chat.go` already parses; `recordRateLimitEvent`
consumes the same wire shape. Agent-side telemetry contribution is
now BUILDABLE -- the planned `runClaude` stream-json rewrite is
real work, not a gamble. Not yet built; tracked.



## Grok Build (experimental)

Grok Build (`grok`, xAI) is an experimental binding over ACP
(`internal/agents/grokacp.go`, spec in `internal/agentspec/spec.go`). This
section records what the code on main does today; capability evidence
from Grok's own help is in `docs/provider-mode-contract.md` (commit
`b8c3711e7`, pending).

- **Spawn:** `grok --sandbox workspace --add-dir <support dir>
  --add-dir ~/Code/<workbench folder> agent --no-leader [--model ID] stdio`.
  Each `--add-dir` root is passed only when that directory exists. `--add-dir` adds context only; it does not grant write access. Native
  sandbox enforcement against a signed-in session is unverified, and the
  spawn notice says so.
- **Writable roots:** a custom writable profile (a named profile in Grok's
  `sandbox.toml` with approved `read_write` roots that exclude the support
  directory and its parents) is fixture-qualified only (`11e9b8f53`). The
  launcher contains it, but live chats pass no opt-in and keep the
  workspace profile.
- **Watched only:** every turn needs a watching approval client. Unattended
  runs (`COMMANDEM_AGENT_RUN`, autopilot, queued work) are refused before
  spawn.
- **Permission modes:** Grok advertises `--permission-mode` values
  `default`, `acceptEdits`, `auto`, `plan`, `dontAsk` and
  `bypassPermissions`. Commandem never passes the flag. Ask maps to
  `default` behavior through Commandem's ACP approval gate. Edits, Auto and
  Plan are refused. Full auto mode auto-allows ordinary requests that reach
  Commandem's gate; owner rules and the deny floor still apply, and Grok's
  native bypass stays off. YOLO is not offered for Grok: neither
  `bypassPermissions` nor `agent --always-approve` is used.
- **Effort:** Grok accepts `--reasoning-effort` (alias `--effort`), but
  Commandem refuses an explicit effort on this route and omits the flag by
  default. Effort picker presets are pending.
- **Models:** discovered from the account (`grok models`). The current
  catalog lists `grok-4.7` (default), `grok-4.7-build-fast` and
  `grok-4.6`. An explicit model is passed as `agent --model ID`; the
  default omits the flag.
- **Also refused before spawn:** fork, active steering and private
  retention.
- **Unverified:** a live permission round trip against a signed-in Grok
  session has not been run; behavior claims rest on a fake ACP peer.

**Fleet usage meter (2026-12-09, `7b18ff9f4`).** This is the fleet row from
`commandem usage --fleet`, separate from the chat binding above and from the
Usage pane. `grok usage --json` exits 1 because it needs a background leader,
and `grok leader list` finds none even while the TUI is running, so that verb
is not the source. On macOS the reader drives `grok --no-alt-screen` in a pty,
types `/usage`, replays the painted frame, and parses `Weekly limit (<plan>)`,
the percent bar, and `Resets:`. No prompt is sent, so the probe makes no model
call and reads no secret. The cache is ten minutes, written with
`store.WriteAtomic` before the spawn, so a crash or a second command does not
start the CLI again inside that window. A cached-only read never starts the
CLI. A mismatch, a failed read, or a cache from before its weekly reset stays
unknown. The row's window is `weekly`, with the plan name, reset time, and
source `grok /usage panel`. Other platforms report that the panel reader is
only supported on macOS, and the percent stays unknown. The parser and cache
are proven from a captured frame. A live pty run was not verified on the
landing machine, and the panel clock is taken as the machine's local time.

## Antigravity

**Model and effort per turn (2026-12-06).** Antigravity spawns a new `agy`
process every turn, so the model is chosen per turn, not per session. `model
--agent antigravity --json` adds `model_families`: the catalog grouped by base
name (the effort suffix such as `-medium` stripped, `internal/agymodel`), each
with its exact `variants` and a `choices` map from every effort level to the
nearest offered selector (ties go to the lower level). The app sends the
chosen selector on each turn as `antigravity_model` (`selector`,
`requested_effort`, `applied_effort`); the proxy passes it as `--model` with no
separate effort flag, and the first event of the turn discloses the exact id,
plus "Effort: X not offered, using Y" when the level fell back. Example: Opus
with medium spawns `claude-opus-5-5-medium`.

Antigravity (`agy`, Google; `internal/agents/antigravity.go`,
`antigravity_worker.go`, `antigravityapproval.go`) runs over `agy
--output-format stream-json --disable-slash-commands` (an ACP route is
tracked separately). Items not yet merged onto `main` are marked **pending**.

- **Proxy tool steps and approval journal:** watched turns record PreToolUse
  decisions to the durable approval journal (`policy_audit.jsonl`, denying the
  tool call if the journal write fails), and the chat proxy forwards Antigravity
  `step_update` tool attempts, calls, and results live (`d548ca625`).
- **`agy usage` quota parser (`6b0fa2f78`, `c95cd54e4`):** on by
  default (reads the tab-separated "Remaining" table, spends no tokens); off via `antigravity_usage_refresh = false` in `settings.toml`
  (shells out only to `agy usage`, never `cloudcode-pa` or credential
  extraction), guarded by a 2-minute per-account cooldown and exponential
  backoff (`1m` up to `30m`) on failure. Parses both Antigravity buckets,
  `Gemini Models` and `Claude and GPT models`, each with `weekly` and `5h`
  windows plus reset, `source` (`"agy usage"`), and `as_of` into `usagefleet`.
  A unix epoch-0 reset (for example `1969-12-31 19:00 EST`) indicates no active
  window and renders as `--` / `n/a` (`not_applicable`), never a 1969 date and
  never `0%`; missing windows remain `unknown`.
- **Seatbelt confinement and gate disclosure (`7ab958a34`, `9c6dd18c5`):** both
  unattended workers and interactive watched turns (including Full auto,
  `bypassPermissions`) run under macOS seatbelt (`sandbox-exec`, fail closed).
  For non-Plan turns, writable roots are strictly the lane's own workbench or
  project workspace, five minimal store subpaths (`announce`, `announce_acks`,
  `announce_named`, `squadrons`, `slots`), the selected account's provider state
  (`$HOME/.gemini`), and temp scratch (never the whole support directory or
  sibling workbenches; Plan turns omit the workspace and store subpaths). Native
  `auto` is refused, unconfined YOLO requires the explicit two-key owner switch
  (refused in unattended or plugin runs), and the shared `SpawnDisclosure`
  reports the approval gate as `none` until native hook enforcement under skip
  is proven live. The desktop label for that gated Full mode is `Custom auto (Preview)`:
  OS sandbox on, Commandem approval gate on, guardrail floor enforced.
- **Account-holding resume (`98a47cea6`, `155819f4a`, `cfeefc7b3`):** when `chat
  --agent antigravity --resume <id>` runs without an explicit `--account`,
  `agentaccount.AntigravityConversationOwner` (`internal/agentaccount`) scans
  configured Antigravity profiles for a unique runtime `HOME` containing
  `.gemini/antigravity-cli/brain/<id>` (plain conversation ids only; zero or
  multiple matches resolve nothing) and resumes in that profile with an explicit
  stderr notice (`resuming Antigravity conversation in account <name>, which
  holds it`). In the desktop app, restarted and adopted tabs also keep their
  tab's named account, mode, model, and effort (`40cb810ac`).

## Local tool loop limits (watched local chat and API-profile tool loop)

| Limit | Default | Override (Go duration) | What happens |
|---|---|---|---|
| Shell call | 2 minutes | `COMMANDEM_LOCAL_SHELL_TIMEOUT` | the command is killed; the tool result names the limit and the variable |
| Provider stream, time to first byte | 10 minutes | `COMMANDEM_LOCAL_LLM_FIRST_BYTE_TIMEOUT` | the turn ends with a named timeout (a cold model load can take minutes, so this is longer than the idle limit) |
| Provider stream, idle after the first byte | 5 minutes | `COMMANDEM_LOCAL_LLM_IDLE_TIMEOUT` | the turn ends with a named timeout |
| Tool calls per assistant message | 16 | none | calls beyond the cap are answered with a named refusal |
| Model rounds per turn | 12 | none | named error |
| Identical invalid calls in a row | 3 | none | the turn stops with "repeated identical invalid tool call" |

An override in effect is disclosed as a `notice` on the turn (the stream limits once per turn, the shell
limit on each shell call). The defaults are judgment calls, not measurements; the stress battery
(`commandem model --stress`, docs/local-harness-tests.md) uses short overrides to keep its hang scenarios fast.


## Build fan-out to Codex (owner decision 2026-11-30)

Build work defaults to Codex: parallel background `codex exec` runs, one per
clean codex workbench, at most 4 at once, each driven by a written spec under
`docs/specs/` (goal, files, red-first test, done criteria). Runs respect the
machine heavy-step cap and the `slot run` load hold. The side chat
orchestrates and reviews them rather than working tasks serially; Claude
lanes design, review and land.

Sandbox split (2026-11-30, finding: four parallel workers stopped short
because workspace-write denied the build-slot mutex in the support dir and
the linked worktree git index under the main repo's `.git/worktrees/`): a
`codex exec` worker writes code and tests only, in its own workbench, and
does not run `slot run` gates or commit. The orchestrating side lane runs
the gates and commits for each finished worker. Do not widen a worker's
writable roots to `.git` (that would let it rewrite any lane's refs).
Proven on one worker before running four.

Trigger: Codex weekly use sat at 4% while
Claude workbenches were clogged.

## Note authority (announce)

A note delivered by `commandem announce` carries an origin the receiving agent
can read, because the `operator_note` envelope only says the turn was automatic
(it is explanatory metadata, never sender authority):

| Origin | How it is known | Wire header |
|---|---|---|
| Owner | The Go side stamped `from_owner`: a person at a terminal with no agent identity, or `--as-owner` from the app. Refused inside `COMMANDEM_AGENT_RUN`, `COMMANDEM_PLUGIN` and any `COMMANDEM_CHAT_*` tab context. | `[operator from the owner]` |
| Lane | The record has a sender (`from`). `from_owner` beside a sender is never honored. | `[note from @lane]` plus a fixed line saying it is from another agent lane, not the owner |
| Unattributed | No sender and no owner stamp (a script or a system notice). | `[note]` |

A lane note is a coordination request within the receiver's rules. Approvals,
spend, permissions, publishing and destructive actions must come from the owner
directly. History written before 2026-11-30 used `[operator from @lane]` for
every sender; the card parser still reads it.

## Named floor entries and the approval list (FA-10)

Five entries are judged on resolved targets, not on prefixes, by one classifier
(`agentpolicy.ClassifyProtected`, `internal/agentpolicy/floorclasses.go`). Names
and tiers live in `internal/policy/named.go`; wire vocabulary joins them through
the `contract/vocab.json` package, not this change.

| Entry | Tier | Matches |
|---|---|---|
| `critical-rm` | floor | recursive delete of the project root or a parent, `.git`, another project or workbench, or a path outside the workspace and temp (known caches such as `~/Library/Caches`, `~/.cache`, DerivedData, `~/.npm/_cacache`, the Go module cache, cargo, gradle and swiftpm caches are exempt; `~/Code`, `~/Documents`, `~/.ssh` and anything inside them outside the workspace is `approval:wipe` instead); `git clean -fdx`, `git checkout -- .`, `git restore .` at the root |
| `protected-paths` | floor | writes to `.git/hooks`, `.git/config`, git config keys that run code or redirect hooks (`core.hooksPath`, aliases, filters), agent settings (`.claude/` except commands, agents, skills, worktrees, projects; `.codex/`, `.agents/`, `.gemini/`, `.grok/`, `.cursor/`, `.mcp.json`), shell startup files in the home folder, `~/.gitconfig` |
| `approval:wipe` | approval | recursive delete or move of `/`, a volume root, `/Users`, the home folder or the support directory; `diskutil erase*`, `mkfs*`, `dd` or a redirect onto `/dev/disk*` |
| `approval:policy-files` | approval | writes to the posture files (`agentpolicy.PostureTargets`, now including `yolo_grants.json` and `policy_backups/`), the policy pin environment, the write forms of `commandem policy`, `prefs`, `grant`, including `policy reset` |
| `approval:gate-config` | approval | writes to `.agents/hooks.json`, the running gate's hook file and socket (passed in `GateConfigPaths`), and the gate environment variables |

Lifting is the floor's rule: `unsafe_allow = ["critical-rm"]` in the owner's
global `policy.toml` only. A repository `commandem.toml` can never lift one (it
appears in `refused_lifts` under the entry name). A lift is an exact entry
match: lifting `critical-rm` never lifts `approval:wipe`. A lift is disclosed at
spawn; an approval lift prints "policy: approval lifted: agents may ... without
asking". `commandem policy test "<cmd>"` reports an unlifted approval hit as
ASK and a floor hit as DENY, and `policy ls` lists all five.

This is a tripwire, not a boundary. It is lexical and best effort: a script
that deletes the home folder, an encoded path or a program that writes the file
for the agent is not seen (the corpus records these as the `script` class). The
sandbox (`autopilot --sandbox` or an engine's native sandbox) is the boundary.
The labeled corpus is `internal/agentpolicy/testdata/floorclasses_corpus.tsv`.

## Publishing matcher (YO-2)

`agentpolicy.PublishingMatch(tool, command, candidates...)`
(`internal/agentpolicy/publishing.go`) names a call that publishes a package
(`package_publish`), makes a repository public (`repo_visibility`) or deploys to
a public place (`public_deploy`). It runs on every shell segment and through
wrappers (`env`, `sudo`, `xargs`, `sh -c`, `eval`, `npx`, `pnpm dlx`, `uvx`,
`poetry run`, `bundle exec`, `python -m twine`), absolute paths, `&&` chains and
interpreter code that embeds a shell string. It is lexical, by name, best
effort: a deploy done by a script (`make release`, `./deploy.sh`) is not seen,
and an owner who needs certainty keeps a Deny rule, which no mode overrides.
`--dry-run` counts as publishing by default (`PublishingDryRunIsPublishing`,
pending the owner's agreement). A `git push` to a remote in
`PublishingOptions.PublicMirrors` (empty by default) is a visibility change.
Deploy-shaped cloud verbs (`aws s3 cp` to `s3://`, `gcloud run deploy`, `az
webapp deploy`) count unless `ExcludeCloudDeploys`. Infrastructure and cluster
changes count as public deploys too (owner decision 2026-12-08): `cdk deploy`,
`sam deploy`, `serverless|sls deploy`, `terraform|tofu|terragrunt apply|destroy`,
`kubectl apply|create|replace|patch|delete` (not with `--dry-run=client|server`),
`gh gist create --public`; `gh release edit --draft=false` counts as a package
publish. The labeled corpus is
`internal/agentpolicy/testdata/publishing_corpus.tsv`; nothing consumes the
matcher yet (YO-4 wires it).

## Claude chat sandbox (macOS)

Every interactive Claude chat on macOS runs the whole `claude` process under
one seatbelt profile (`internal/agents/claude_chat_sandbox.go`). It is a write
guard plus a network wall, not a full OS boundary.

**Owner setting.** Read once at spawn from the GLOBAL `policy.toml` only (the
confined agent cannot write it; a project `commandem.toml` is never consulted),
pinned for the chat, disclosed in the spawn notice and audited in
`policy_audit.jsonl` (`claude_chat_sandbox` for a lift, `claude_chat_network`
for each refused host or an open lift). Junk values stay on.

```toml
[claude_sandbox]
mode = "on"                 # on (default) | off
network = "off"             # off (default: model API only) | allowlist | open
allow_hosts = ["github.com", ".npmjs.org"]   # used with network = "allowlist"
[claude_sandbox.projects."/abs/path"]        # per-project override, longest path wins
mode = "off"
```

**Writes.** Provider state, a private scratch directory, the workspace (not in
Plan), the orchestration evidence directory, the chat's own roadmap lock, and
one roadmap lock for each registered project whose git common dir is this
repository's. Those locks come from the project registry, not from `git
worktree list`, because a chat can plant a fake `.git/worktrees` entry. The
shared lane stores (`lane_store_grants.go`: announce, acks, named, squadrons,
slots, workbench-reservations, workbenches, board, receipts) do not include
Mission evidence. Review and landing receipts are written by `workbench land`,
which runs outside the chat sandbox. A report stored on the squadron member is published only when that landing already resolved a durable Mission from the lease or the commit trailer; the member file stays lane-writable, so its mission field cannot choose the receipt. Plan mode grants none of those lane paths.
An unrelated repository's roadmap lock stays refused. Go caches stay writable
(a cache outside `~/Library/Caches` falls back to a private per-chat directory).
In a workbench the chat also gets its own git directory, shared objects and its
branch ref. In an ordinary repository `.git` is writable except `hooks`,
`config` and `packed-refs`. Provider `settings.json`, `settings.local.json`,
`hooks/`, `scripts/`, `CLAUDE.md`, `agents/` and `.claude.json` are protected,
and so are the files that choose which git config and hooks run
(`.git/commondir`, `.git/gitdir`, the worktree `.git` file, and the `.git`
directory entry itself).

**Reads.** Open in every mode (Plan included), except terminal-session
records, `~/.ssh`, `~/.codex/auth.json`, `~/.aws/credentials`,
`~/.config/gh/hosts.yml`, `agent-accounts.toml` and every other managed account
home. The spawn notice lists the denied and protected paths.

**Network.** The claude process may connect only to loopback; a per-chat
`internal/egressproxy` admits CONNECT to the model API hosts (and the owner
allow list) and requires a per-chat Basic credential (carried in `HTTPS_PROXY`),
so another process cannot borrow the chat's allow list. Known limits: every
loopback port stays reachable; ssh git remotes and tools that ignore
`HTTPS_PROXY` fail; name lookups from inside the profile failed in a
`curl` probe, but DNS is not claimed as a confined channel; plain-http proxying is refused; `npx` MCP servers and the
auto-updater need `allowlist` or `open`.

**Known limits.** A confined process cannot start a nested `sandbox-exec`
(`sandbox_apply: Operation not permitted`), so SwiftPM (`swift package
dump-package`, `swift build`, `menubar/build.sh`) and nested confined agents
(`commandem chat --agent claude`, `autopilot --sandbox`) fail inside it. Run
those with `swift ... --disable-sandbox`, or lift the sandbox for that project.
`workbench take` creates a worktree directory outside the sandbox and is
denied. `(allow default)` leaves mach and launchd IPC open, so a helper outside
the tree can still be asked to write. Project `.claude/settings*.json` is not
protected. The real `claude` binary under this profile (fresh, resumed, MCP,
updater) has not been verified.

## Spawn disclosure per engine and mode

Every spawn through the launch floor discloses its posture before the first
turn. `launcher.Disclose(adapter, floor, opts)` returns the floor line, then the
engine's own fragment from `EngineAdapter.Disclosure`.

- **Floor line.** `sandbox: seatbelt (Commandem), <engine> native sandbox off inside it | mode: <mode> | writes: <n> roots | network: <off|allowlist|open> | denied reads: <n> | protected: <n>`.
- **Lifted.** When the owner lifted the floor (global policy `mode = "off"`), the line is `sandbox: OFF (owner setting <source>)` and claims no wall.
- **No wall.** With no Commandem floor in the launch, or when an adapter reports the seatbelt unavailable (Codex then runs its own workspace-write sandbox), the line is `sandbox: none (...)` with the reason, and the engine fragment states the real posture.
- **Modes.** plan, ask, auto, custom-auto and yolo all use the same line; only the `mode:` segment differs. The engine fragment says how its own gate runs.
- **Wire words.** The segment names and network modes live in `contract/vocab.json` (`launcher_disclosure_segments`, `launcher_network_modes`), asserted by `internal/launcher/disclosure_test.go` and `WireVocabTests.swift`.

## Codex sandbox in Full (2026-12-09)

The launch-floor line above says Codex runs its own workspace-write sandbox
when Commandem's seatbelt is not in the launch. Full's sandbox mode is chosen
on top of that (`c99f65c6c`). The one lift is `[claude_sandbox] mode = "off"`
in the global `policy.toml`, the same setting the Claude seatbelt reads. An
unattended watched turn never honors the lift.

**Watched Full.** The app-server thread starts as `workspace-write` with
network off, and the approval policy is `untrusted`, so commands outside
Codex's own safe set still reach the request handler. With the lift, the
thread starts as `danger-full-access`. The spawn notice is once per project,
thread, and lift state:

- Sandboxed: "Codex runs in its workspace-write sandbox: writes outside the project and network are blocked, and a request to widen it is declined. To run it unsandboxed, set [claude_sandbox] mode = "off" in Commandem's global policy.toml."
- Lifted: "Codex sandbox lifted by the owner (<source>): Codex runs with danger-full-access; file writes and network are NOT confined. Your Deny rules still apply on the watched transport."

**Widening.** On a sandboxed Full thread, a request that adds network, an
environment, a lasting root (`GrantRoot`), or a folder outside the project is
declined with a notice and no card: "Codex asked to widen its sandbox (network
or a folder outside the project); declined because Full keeps the sandbox. To
allow it, set [claude_sandbox] mode = "off" in Commandem's global
policy.toml." The check runs before saved grants, legacy allows, sub-agent
accepts, and approve-all. `GrantRoot` is accepted only while the lift is on.

**Exec transport.** `codexSandbox` maps `bypassPermissions` to
`workspace-write` unless that lift is on, then `danger-full-access`. Plan
stays `read-only`. The exec argv first rewrites an unattended
`bypassPermissions` to `acceptEdits` when `COMMANDEM_AGENT_RUN=1`, so that
process stays on workspace-write. The exec spawn notice uses the same text,
once per conversation and lift state.

**Protected names.** On the Full branch the named classifier runs for the
command and for each file-change path, with Ask mode off. A hit other than
Disclose stops the request. A Disclose hit runs, and the chat says it ran
without a card. A sub-agent file change with no announced diff is declined.

**What is proven.** The behavior is pinned against fake app-servers and direct
gate calls, including the exec spawn notice. A live Codex Full turn has not
been run. The boundary is Codex's own sandbox, separate from the Claude
seatbelt.

## Codex account carry and automatic compaction (2026-12-09)

**Account carry (`4a166640a`).** Switching the Codex account forwards the live
thread id and the departing account. Carry and full modes copy a verified
private rollout into the destination and do not overwrite a different copy
already there. The success notice says the same thread is available under the
new account and the original stays under the departing account as a backup.
A non-standard privacy setting, and carry mode `never`, start a fresh chat
and say the conversation stays under the departing account. Digest mode, and
carry mode when the rollout exceeds the message limit or `carryOverMaxBytes`,
start a fresh chat and may seed the last few exchanges: at most six, each a
role plus 240 clipped runes, passed through `secrets.Apply`. An unverified
destination, two different copies, or a failed copy starts a fresh chat and
says why. `TestCodexAccountCarryModes` covers those branches. A local
app-server with a scratch `CODEX_HOME` rejected the thread until the verified
rollout was copied, then resumed the same id without a model turn. A signed-in
account switch is not part of that check.

**Automatic compaction (`56f263d56`).** A watched Codex lane keeps the same
context tracker used for other engines. Between turns, if the tracker decides
to compact and nothing is queued, Commandem calls `thread/compact/start` and
waits up to 45 seconds for a `contextCompaction` item on a new turn that
completes. On that confirmation the chat shows the tracker's line
(`Auto-compacting: ...`). If the server declines or the wait ends without
that confirmation, the ordinary result is kept and the chat says "Codex did
not confirm automatic compaction. The current conversation is retained." A
low-context turn and a turn the provider already compacted do not send the
request. A queued next turn skips it and shows no compaction line. A canceled
caller stays quiet. Proven against a synthetic app-server. A live Codex
compaction has not been run.

## Meta Muse Ask disclosure (2026-12-09)

Ask mode is Muse's `promptUnmatched`. Muse can settle a write its own rules
match without sending `approval/requested`, which is the event Commandem's
gate cards. No stricter mode is verified: the test schema offers
`promptUnmatched` and `denyUnmatched`, and `onRequest` asks less.

When Ask is confirmed for a session, Commandem shows this notice once:
"Meta Muse can approve file writes inside the project by its own rules in Ask
mode, with no approval card. Commandem reports each completed tool call Muse
runs without asking it."

After the turn, every completed `toolCall` that never reached the gate is
reported as "Muse ran <name> without asking Commandem", including an empty
tool name. The one exception is `read_file`. The report does not undo the
write, and it does not stop the next one. KI-035 stays open. Proven against
a fake `muse serve` fixture (`b1992831a`). A signed-in Muse account has not
been checked.

## Lookout when an agent CLI is behind (2026-12-09)

The daily `commandem clis --notify` check records installed and latest
versions. Lookout's `agent_cli_behind` trigger (`375edfb82`) wakes once per
CLI while that lag episode stays open. Each wake names the installed version,
the latest version, and the channel. By default it takes three distinct newer
releases observed on the same channel, or more than 14 days since the first
observation of lag for the installed version. Unknown versions and
observations older than 48 hours stay quiet. The first sample cannot say how
long a CLI was already behind. Muse has no verified public release channel,
so it does not qualify. Set `lookout_cli_release_threshold` to change the
release count (0 keeps the default of 3). Set `lookout_cli_pins` to a
comma-separated list of CLI ids to keep quiet. The same rules are in
`docs/cli-updates.md` under "Lookout release lag".
