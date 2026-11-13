# Commandem

Personal command center for coordinating coding work and folder-scoped document work across multiple projects. Receives status from sources (its own registry, git, gh, claude sessions, VS Code), dispatches work back to them (open project in claude, VS Code, terminal). Local-first; Notion / Linear are optional sync targets at most.

Scope evolution (recorded honestly, not implicit): commandem no longer only *observes + dispatches* — `commandem brief` *writes* a delimited polaris-managed block (polaris-awareness + standing directives) into each registered project's `CLAUDE.md`. Deliberate, in-scope extension of the committed per-project contract model (`commandem.toml`/SPEC): idempotent, dry-run-first, user-invoked, your prose preserved byte-for-byte, refused on ambiguous markers. Not PM/non-coding creep — commandem owning more of the *coding* contract it already coordinates.

Sibling project: [beacon](../beacon/) (menubar app + alert system for long-running jobs). Beacon stays a sensor; commandem ingests its history (not its status stream, which was retired 2026-05).

See `docs/known-limitations.md` for a living catalog of structural gaps (best-effort guardrails, platform support, Anthropic account/billing surfaces this project cannot reach) -- read it before assuming a capability that sounds adjacent to a shipped one actually exists.

## Install

Commandem is a Go binary. Single-file `go install` puts it on `$PATH` (assuming `$GOBIN`/`~/go/bin` is in your `PATH`). No interpreter, no venv.

```bash
# One-time (released version — version string comes from the module tag)
go install github.com/Scarcrux/commandem/cmd/commandem@latest

# Local development, version-stamped from `git describe` (preferred):
cd commandem                   # your local clone
make install                 # go install with -ldflags -X main.version=...

# Plain `go install ./cmd/commandem` also works — it just has no ldflags
# stamp, so the version falls back to the embedded VCS revision
# (e.g. "dev+abc1234 (dirty)"). resolveVersion() makes both honest;
# the Makefile build is preferred because it reports a clean tag.
```

Version + update surface (no auto-update — notify only):

```bash
commandem version             # resolved version + go/os/arch
commandem version --check     # query GitHub tags; report if newer (no apply)
commandem update              # explicit: go install ...@latest
commandem update --restart-daemon   # also launchctl kickstart the daemon
```

`version --check` / the tag lookup go through the authenticated `gh`
CLI first (the repo is private; an unauthenticated GitHub API request
404s), falling back to an unauthenticated API GET for a public repo or
when `gh` is absent.

The language choice (Go, not Python) is deliberate: commandem is a hot-path CLI with sub-10ms cold-start, single-binary distribution, and native goroutines for the parallel source fan-out coming in phase 3. Beacon stays in Python because it's a daemon (cold-start paid once via launchd) and tied to `rumps` for its menubar — the language asymmetry is intentional and the two communicate via JSON (`beacon status --json`, `beacon projects --json`), not shared code.

## Apple silicon release verification

Run `make verify-install` before release: it checks installed app/CLI identity,
signing, and ARM64 support in the app bundle and every installed commandem-*
helper. `make verify-architectures` runs only the architecture audit. App
packaging also rejects Intel-only nested Mach-O files before installation.
The optional research helper is installed with `make install-sweep`, which
builds a Universal binary explicitly, independent of the Go toolchain host
architecture. Do not use an unqualified Intel-host build for distributed helpers.

## Build & Run

```bash
# CLI smoke check
commandem --version
commandem --help

# Real subcommands
commandem experiment --list --json # cross-project lifecycle metadata plus compatible local statistical suites
commandem experiment --show Project::NAME --json # exact study status, documented approvals, spend/cap and findings; no execution
commandem experiment --name NAME --manifest commandem.toml --json # ingest declared binary experiment results; docs/experiments.md
commandem status                # attention-grouped view across all known projects
commandem status --json         # machine-readable; nested under sources.<name>
commandem open <pattern>        # open project in claude (default)
commandem open <pat> --code     # open in VS Code instead
commandem open <pat> --terminal # open a Terminal window in working_dir
commandem open <pat> --cloud "<task>"  # dispatch a Claude Code CLOUD session
                              #   (Anthropic-hosted; keeps running after you
                              #   close your laptop, surfaces a PR to review
                              #   later). Needs a claude.ai account + GitHub
                              #   access to the repo (Claude GitHub App or
                              #   `/web-setup`). Opens in a real Terminal tab
                              #   -- Anthropic's CLI refuses to CREATE a
                              #   cloud session outside an interactive
                              #   terminal (verified 2026-09-23; the
                              #   `--output-format json` shape the docs show
                              #   is for messaging an EXISTING session, not
                              #   creating one). Shares the same account
                              #   rate limits as every other Claude usage.
commandem open <pat> --teleport # pull a cloud session into a local terminal
                              #   (`claude --teleport`, interactive picker)
                              #   -- the reverse direction of --cloud
commandem ack <pattern>         # mute project from attention until state changes
commandem ack <pat> --clear     # remove existing ack
commandem snooze <pattern>      # defer project from attention for 24h
commandem snooze --for 1h <pat> # defer for a duration (Go syntax)
commandem snooze <pat> --clear  # remove existing snooze
commandem log <pattern>         # tail most recent log for a project
commandem log --lines 200 <pat> # show more trailing lines (default 50)
commandem log --follow <pat>    # live tail (Ctrl-C to exit)
commandem stream                # NDJSON stream of status + attention deltas
commandem stream --interval 1s  # custom polling cadence (250ms floor)

# Agent / chat / inspection (also back the desktop window's tabs)
commandem approvals --explain ID --json # recorded local outcome and evidence limits; historical, not a current grant
commandem ask <pat> "<task>"    # headless agent, --mode plan (dry-run) default
commandem approve <pat>         # execute the plan a prior `ask` stored
commandem commit <pat>          # draft a Conventional Commits message from the
                              #   staged diff (on-device first: apple > local >
                              #   gemini > openai > claude). --commit applies
                              #   it (git commit, confirms unless --yes).
commandem audit <pat> --judges claude,local --execute
                              #   COMMITTEE AUDIT (phase 416): one structured
                              #   audit prompt fanned out to a panel of
                              #   independent model judges, then a synthesis
                              #   naming consensus/disagreements/unique
                              #   findings per judge. Dry-run by default;
                              #   local/apple judges are free. Record in
                              #   audits.jsonl. Always-on CONFIDENCE FILTER
                              #   (Missions 841/842): each raw finding is
                              #   scored 0-100 against a false-positive
                              #   rubric (pre-existing/linter-catchable/
                              #   suppressed/outside-diff) and marked, never
                              #   dropped, under --min-confidence (default
                              #   80); synthesis is built from the filtered
                              #   view, --json keeps both. `review --execute
                              #   --min-confidence N` opts the same filter
                              #   into plain review; `--lens silent-failure`
                              #   runs a free, deterministic Go-AST pre-pass
                              #   (bare `_ = err`, empty err-check body, a
                              #   mock/fallback marker) that feeds the model
                              #   real candidates instead of asking it to
                              #   eyeball the diff; `audit` folds the lens in
                              #   automatically when a free judge is seated.
commandem chat <pat>            # live bidirectional Claude proxy (NDJSON)
commandem chat <pat> --agent antigravity --mode default # agy native headless permissions; docs/antigravity-adapter-assessment.md
commandem model --agent antigravity --sign-in # native Terminal sign-in; also supports claude/codex/grok (grok EXPERIMENTAL)
commandem model --agent grok --sign-in --embedded # EXPERIMENTAL: runs `grok login` in the current terminal;
                              #   no isolated profile unless an account/GROK_HOME is selected
commandem model --agent codex --check-account # native login status, selected non-secret metadata; also claude
commandem model --agent grok --check-account # EXPERIMENTAL: grok exposes no status/whoami command, so this
                              #   reports signed_in/out/unknown from the documented auth.json cache's
                              #   existence + mtime only (never its contents)
commandem setup --json --only agents # read-only registered agent profiles; bounded free status, no cache or setup writes
commandem setup --json --only gh # opt-in content-free GitHub status; no Commandem setup/cache writes
commandem setup --check --only codex # agent-only readiness; unknown needs attention; other kinds not checked
commandem reminders --include-owned --json # include project-agent reminders; default rows remain snoozes/focus
commandem reminders Project --add TEXT --owner SLUG --at RFC3339 # one-shot; delivery requires notify or daemon --notify
commandem account --agent codex add work # isolated CODEX_HOME; sign in without logging out another account
commandem account --agent claude add work # isolated CLAUDE_CONFIG_DIR; Gemini profiles are supported too
commandem account --agent gemini login work # native sign-in inside that profile's isolated GEMINI_CLI_HOME
commandem chat <pat> --agent codex --account work # account selection also applies to Claude and Gemini chat/history
commandem chat <pat> [--resume <id>]  # continue a prior session (History->Chat)
commandem transition plan --json # resolve exact native resume vs reviewed Matrix bridge/handoff vs clean start before a pane/provider switch
COMMANDEM_CHAT_PERSONA=<slug> commandem chat <pat>  # per-tab agent PERSONA (the app's
                              #   tab menu > Persona, Mission m-c34c201d): the project's
                              #   .commandem/agents definition (else the built-in template)
                              #   with that slug is applied to claude via --append-system-prompt
                              #   (instructions) + --tools (tools.allow), on top of the unchanged
                              #   deny wall. Env-only (skew-safe). Takes effect on the NEXT turn:
                              #   the app restarts claude with --resume of the SAME session (history
                              #   kept). Claude only; other agents keep just the tab Role.
commandem chat <pat> --incognito # fresh Claude chat; no provider session persistence; Commandem artifacts purged on exit
commandem sessions <pat>        # list Claude sessions; --view [--session ID] tails one
commandem announce --lanes --json # read the persisted chat lane ledger snapshot
                              #   Legacy address/session/turn metadata stays
                              #   unknown; liveness/delivery are not verified.
commandem announce --to @name --idempotency-key K --yes "<msg>" # named-mailbox
                              #   reliability (Mission m-9ed06925): a retry with
                              #   the SAME key resolves to the already-staged
                              #   note instead of creating a second one (refused
                              #   loudly if the key is reused for different
                              #   content); omitting it is the unchanged legacy
                              #   behavior. The .mailbox.lck contention this
                              #   closes is the "named store is busy" error --
                              #   its bounded wait (b1eaf4b2) now polls with
                              #   JITTER instead of a fixed interval (a fixed
                              #   cadence can stay phase-locked to a periodic
                              #   holder, such as the app's drain, and starve
                              #   for an entire budget despite the holder being
                              #   free more than it is busy -- reproduced
                              #   deterministically against a simulated clock
                              #   in internal/announce's named_lock_resonance_
                              #   test.go) and the default budget is 5s (was
                              #   2s), overridable via COMMANDEM_ANNOUNCE_LOCK_
                              #   BUDGET; a busy failure now names the attempt
                              #   count and elapsed wait instead of a bare
                              #   "busy", and still changes no state.
commandem config <pat>          # list/--show a project's Claude config files
commandem policy grants [pat] --json  # human-approved exact-operation grants the
                              #   approval cards save (shared across compatible
                              #   agents); --revoke ID removes one. Policy owns
                              #   BOTH permission kinds: hand-authored rules and
                              #   these runtime grants (docs/shared-permissions.md).
commandem stats <pat>           # your vs agent messages, tokens, git commits/files
commandem run <pat>             # start the project's run_command (detached)
commandem stop <pat>            # stop it (by process_pattern)
commandem deploy <pat>          # pre-deploy readiness gate (git clean +
                              #   tests via check_command + engineering
                              #   health + the version being shipped from
                              #   git describe) then run deploy_command.
                              #   On success, VERIFIES the ship by running
                              #   the project's monitor checks once
                              #   (--no-monitor to skip) and writes a
                              #   receipt. Outward-facing: confirms once
                              #   unless --yes.
commandem deploy <pat> --check  # gate only: report ready/not-ready, exit
                              #   0/1, never deploy. --json for the gate.
                              #   --skip-tests, --force (ship despite a
                              #   failing gate).
commandem deploy <pat> --history # recent deploy receipts (ts, version,
                              #   ok/failed, duration, forced) from
                              #   deploys.jsonl. --json available.
commandem release <pat>          # preview: last semver tag + Conventional-
                              #   Commits breakdown since it + computed
                              #   bump + changelog section. Writes nothing.
commandem release <pat> --apply  # write a managed CHANGELOG.md section,
                              #   commit it, and create the annotated tag.
                              #   Refuses on a dirty tree, detached HEAD, or
                              #   an existing tag. Confirms unless --yes.
commandem release <pat> --push   # push the tagging commit + tag to origin
                              #   (separate, confirmed step; never force).
commandem next <pat>            # dequeue + start the next queue_file entry
commandem remove <pat>          # un-track a project (registry entry; in-repo toml kept)

# Agent runtime (phase 15b full runtime). Guardrails before autonomy.
commandem enqueue <pat> "<task>"  # queue a cross-project agent task (no run)
commandem debrief <run-id> [--json]  # READ-ONLY Debrief of one local run
                                #   (no LLM, no writes, no spend): asked-for,
                                #   result, gate (none/vacuous read "unverified",
                                #   never success), changes + touched_rules,
                                #   cost, Mission status disclosure, evidence
                                #   state, and honest next-step argv. node:id
                                #   is refused. JSON key `debrief`.
commandem retry --run ID           # stage a NEW queued run from a failed/killed
                                #   local run; preserves dispatch + verify settings
                                #   and never rewrites the terminal source record
commandem retry --run ID --account work
                                #   explicitly reroute the queued retry to a
                                #   validated named Profile; never auto-starts
commandem assist <pat> "<ask>"    # request ORCHESTRATOR HELP from inside a
                              #   project (phase 264): stages a plan-only
                              #   help run for owner approval + posts a
                              #   board note visible on home. Nothing runs
                              #   until the runner plans it and you approve
                              #   -- the enqueue safety class.
commandem enqueue <node>:<proj> "<task>"  # STAGE a task on a fleet node
                              #   (fleet.EnqueueRemote; safest push rung --
                              #   stages a run, the node's runner runs it)
commandem enqueue <managed-surface>:<proj> "<task>"  # STAGE a task on a
                              #   `fleet add --kind managed-agents` surface
                              #   (M3): unlike a fleet node, this makes NO
                              #   HTTP call at all -- Managed Agents has no
                              #   server-side queued state of its own, so
                              #   commandem's own local queue IS the queue;
                              #   default `runner` makes no hosted request and
                              #   leaves it awaiting owner approval. An exact
                              #   `approve --run <id>` or `runner --auto-execute`
                              #   on newly queued tasks creates a budgeted
                              #   session (spending credits).
commandem queue                   # list queued/in-flight/finished runs
commandem queue --watch           # live run monitor: re-render every 2s
                                #   (v2 conductor P6) until Ctrl-C
commandem queue --receipts        # recent finished-run receipts (cost /
                                #   turns / duration / reason / worktree
                                #   branch+diffstat); autopilot writes one
                                #   per run to receipts.jsonl (P6)
commandem runner                  # opt-in PLAN-ONLY unattended loop draining
                                #   the queue (single-flight, quota-gated)
commandem runner --auto-execute   # also execute (opt-in; denylist-confined)
commandem approve --all|--run ID  # execute awaiting-approval runner output
commandem approve --run <surface>:<id> [--deny] [--reason "..."]
                              # M3c: answer a MANAGED AGENTS session parked
                              #   at idle/requires_action (a live hosted
                              #   session, never a locally staged run --
                              #   ManagedSurface runs are never persisted).
                              #   Sends user.tool_confirmation (allow by
                              #   default, --deny + --reason as the
                              #   deny_message) through internal/
                              #   managedagents in ONE request even when
                              #   several calls are pending at once. Never
                              #   automatic: refused under
                              #   COMMANDEM_AGENT_RUN/COMMANDEM_PLUGIN, the
                              #   same "no human to gate" floor --deploy
                              #   below shares.
commandem autopilot <pat> "<goal>"  # run claude toward a goal UNATTENDED:
                                #   auto-approve tools (bypassPermissions,
                                #   under the egress denylist floor) +
                                #   auto-continue each pause. Stops on the
                                #   AUTOPILOT_DONE sentinel, --until <cmd>
                                #   (exit 0), --max-turns (25), --max-
                                #   budget-usd (10), or `commandem kill`.
                                #   Confirms once unless --yes.
commandem autopilot <pat> "<goal>" --worktree  # isolate the run in a
                                #   throwaway git worktree on a fresh branch
                                #   (internal/worktree, v2 conductor P2): the
                                #   agent never touches your working tree;
                                #   changes land on a branch to review/merge.
commandem autopilot <pat> "<goal>" --verify "go test ./..."  # gate
                                #   AUTOPILOT_DONE (v2 conductor P3): the check
                                #   must pass to accept completion; a failure
                                #   is fed back and the run continues (bounded
                                #   by the caps). Composes with --worktree
                                #   (verifies the isolated branch).
commandem autopilot <pat> "<goal>" --seed  # seed the turn-1 prompt with
                                #   relevant cross-project lessons from
                                #   commandem memory (v2 conductor P5): the
                                #   agent starts knowing how you solved
                                #   this in OTHER repos. buildMemorySeed +
                                #   memory.Search; only the prompt is seeded.
commandem kill [--all|<pat>|--run ID|--clear]  # hard-stop the runtime
                                #   (also halts autopilot between turns).
                                #   `--run <node>:<id>` kills a REMOTE fleet
                                #   node's run over its web API (phase 3).
                                #   `--run <managed-surface>:<session_id>`
                                #   sends a Managed Agents interrupt, then
                                #   archive (M3, section 5.2 "Approve and
                                #   kill").
commandem fleet                 # list registered remote Outpost nodes AND
                              #   Managed Agents surfaces + reachability +
                              #   run/session counts (Outpost phase 3 fleet
                              #   aggregation: the Mac SEES + STOPS the work
                              #   running on nodes/surfaces you own). --json.
commandem fleet add <name> <url> --token-file F  # register a `commandem node`
                              #   (its web URL + bearer token); its agent runs
                              #   then fold into `commandem queue` (and the
                              #   menubar/iOS, which read the local CLI),
                              #   namespaced <name>:<run_id>. Read-only pull of
                              #   the node's existing /api/queue; offline-
                              #   tolerant (an unreachable node is noted, never
                              #   blocks). --token inline also works.
commandem fleet add <name> --kind managed-agents --credential-ref <env-var|keychain:item>
                              #   --environment <environment_id> [--agent-id <id>]
                              #   [--max-budget-usd N]
                              #   register Anthropic's hosted MANAGED AGENTS
                              #   API as a fleet surface (design-agent-
                              #   builder.md section 5.2; M3). No <url>/token
                              #   -- Anthropic's API is reached directly
                              #   (internal/managedagents), authenticated by
                              #   credential-ref (env var name or
                              #   keychain:item, resolved only at request
                              #   time, the SAME form `commandem provider`
                              #   profiles use). The owner creates the
                              #   environment in the Console; commandem stores
                              #   only its id (v1 does not manage
                              #   environments). --agent-id optionally links
                              #   an existing Managed Agent. Omitting it
                              #   registers an undeployed surface; session
                              #   creation refuses until an agent is linked.
                              #   `agents <project> --export <name> --to
                              #   managed-agents --deploy --execute` creates
                              #   the local definition on the one registered
                              #   Managed surface and links the returned id
                              #   as that surface's default. A local link
                              #   failure reports the created id for recovery.
                              #   Folds into the
                              #   SAME queue/attention/activity/inbox merge
                              #   points Outpost nodes use, namespaced
                              #   <name>:<session_id>; a session parked at
                              #   requires_action enters attention + `inbox`,
                              #   answered via `commandem approve --run
                              #   <name>:<session_id> [--deny] [--reason
                              #   "..."]` (M3c), which sends
                              #   user.tool_confirmation and is refused
                              #   outright for an unattended run or plugin
                              #   (never answered automatically).
                              #   `enqueue <name>:<project> "<task>"` STAGES a
                              #   durable local run with NO HTTP call
                              #   (Managed Agents has no server-side queued
                              #   state of its own); `commandem runner`
                              #   dispatches it later by creating a session
                              #   with a REQUIRED budget (the surface's own
                              #   --max-budget-usd, else a conservative $2
                              #   default -- never unbounded) and the
                              #   registered environment/agent. `kill --run
                              #   <name>:<session_id>` sends interrupt then
                              #   archive. Registering one (not an ordinary
                              #   Outpost node) is refused for a plugin-
                              #   invoked commandem and inside an unattended
                              #   agent run -- minting a new spend-capable
                              #   credential reference is a self-escalation,
                              #   not an observe/stage-dispatch action.
commandem fleet rm <name>       # unregister a node or Managed surface.
commandem deployment [ls]       # MANAGED DEPLOYMENTS (hosted cron) for a
                              #   linked Managed Agent (D5, decided
                              #   2026-10-15): ls|show|create|pause|resume|rm
                              #   against the one registered `fleet add
                              #   --kind managed-agents` surface
                              #   (internal/managedagents's deployments.go +
                              #   deploymentguard.go). `create` requires
                              #   BOTH a per-run (--budget-usd) AND a daily
                              #   (--daily-budget-usd) cap -- refused
                              #   client-side if either is missing. The real
                              #   API has NO native daily/aggregate cap at
                              #   all, so commandem tracks its own in the
                              #   deployment's metadata and enforces it via
                              #   `DailyCapStatus`/`EnforceDailyCap`
                              #   (reactive, not preventive -- a polled
                              #   pause, like the equally-disclosed
                              #   per-session budget caveat). THE ENFORCER
                              #   HAS A PRODUCTION CALLER (coordinator
                              #   review, 2026-10-21; EnforceDailyCap
                              #   shipped with none at first -- a cap
                              #   nothing enforces is not a cap):
                              #   `commandem daemon` runs an ALWAYS-ON
                              #   subsystem (deploymentenforce.go, never
                              #   gated behind a flag) that polls every
                              #   registered surface's deployments every
                              #   `--deployment-enforce-interval` (default
                              #   3m, floor 1m -- Anthropic's cron minimum
                              #   granularity), logs + fires a desktop
                              #   notification on a trip, and NEVER calls
                              #   Unpause. Worst-case overshoot before a
                              #   trip is caught is (poll minutes) x
                              #   (per-run cap) -- at the 3m default, a $5
                              #   per-run cap can overshoot by ~$15; `create`
                              #   prints the exact number for the caps you
                              #   gave it. Because of this, `create
                              #   --execute` and `resume` REFUSE outright
                              #   unless the daemon is installed AND
                              #   running (checked like `automations.go`
                              #   checks launchd, but strict about a live
                              #   PID, not merely a loaded job) -- the
                              #   refusal names the fix,
                              #   `commandem daemon --install`. `pause`
                              #   is NOT gated by this (it only removes
                              #   exposure). `create` defaults to a
                              #   dry-run preview; `--execute` actually
                              #   creates it and confirms once unless
                              #   `--yes`. `create --execute`, `pause`,
                              #   `resume`, and `rm` are refused inside an
                              #   unattended run or a plugin-invoked
                              #   commandem. `rm` ARCHIVES
                              #   (there is no delete endpoint on the real
                              #   API; irreversible, needs a literal typed
                              #   "yes" unless `--yes`). Folding deployment-
                              #   fired sessions into `queue`/`status`/
                              #   `activity` is explicitly NOT done by this
                              #   unit (a separate, larger fold-in); `kill
                              #   --run <surface>:<session_id>` already
                              #   reaches a deployment-fired session today
                              #   (interrupt+archive is keyed by session id
                              #   alone), and `deployment show <id>` lists
                              #   its recent runs as the stand-in visibility
                              #   until that fold-in lands.
commandem brief                 # dry-run: sync polaris-awareness + standing
                              #   directives into every project's CLAUDE.md
commandem brief --apply         # write the managed block (idempotent; your
                              #   prose untouched). Source: the support dir's
                              #   directives.md. The block is PER-PROJECT:
                              #   conditional sections (iCloud hygiene only
                              #   where iCloud is in play; the OrbStack/
                              #   container section only where container
                              #   files exist -- survey C5) + a "Lessons
                              #   from your own history" section from the
                              #   project's own commandem memory (C1, cap 3,
                              #   only where lessons exist)
commandem brief Commandem # scope to one exact registered project
commandem brief --mirrors       # create missing AGENTS.md + GEMINI.md mirrors so
                              #   codex/gemini load the same directives
                              #   natively (managed block, prose preserved).
                              #   Existing mirrors sync on every brief run.

# Registry hygiene + observation
commandem doctor                # audit registry for stale working_dirs,
                              #   in-repo commandem.toml drift, stale
                              #   log_glob (matches zero files), AND iCloud
                              #   conflicted-copy files ("<base> <N>.<ext>"
                              #   whose real file exists); dry-run.
commandem doctor --apply        # write working_dir fixes + remove the
                              #   iCloud conflicted copies (real file kept).
commandem doctor --owner-eye    # OWNER'S-EYE presentation audit (Mission
                              #   801): read-only, never writes/spends.
                              #   Scores notification BUDGET (per-kind
                              #   volume over 24h/7d vs a concrete-action
                              #   requirement), TRUTHFUL STATUS (flags a
                              #   surface painting an ordinary tool exit the
                              #   same as a real failure, via the same
                              #   closed ClassifyToolFailure vocabulary chat
                              #   uses), and RENDER SENTINELS (a leaked Go
                              #   zero-time, a negative/non-finite age, an
                              #   empty display name, a count that disagrees
                              #   with its own list) over real status/inbox/
                              #   queue/activity/roadmap --json. A cheap
                              #   `health` owner_eye signal (board+inbox
                              #   only) runs every health pass; --json
                              #   available.
commandem doctor --links        # LINK COVERAGE (architecture stage 1, read-only):
                              #   how many receipts since the first link-aware
                              #   one (receipt_id) carry a run id, a Mission
                              #   choice (mission_id, or mission_basis "none"
                              #   reported separately), a base project and a
                              #   binary stamp; names each unlinked row with
                              #   exact reason codes (no_receipt_id, no_run,
                              #   no_mission_choice, no_base_project,
                              #   no_binary_stamp), finished runs with no
                              #   receipt, and the surfaces that write none yet.
                              #   --json key `links`; plain `doctor` prints the
                              #   same summary as a non-failing signal and adds
                              #   a `links` key. Tolerates the additive fields
                              #   being absent (counts them unlinked).
commandem health [<pat>]        # audit engineering hygiene (POLARIS-
                              #   READINESS: commandem.toml present + a
                              #   roadmap ([[mission]] or ROADMAP.md); plus
                              #   pre-commit, tests, linting, trunk-based,
                              #   gitignore, CLAUDE.md brief currency);
                              #   dry-run. CLAUDE.MD CONTENT QUALITY
                              #   (Mission 840, `claudemd_quality`):
                              #   `internal/claudemdaudit` grades the
                              #   NON-managed prose of CLAUDE.md/AGENTS.md
                              #   (deterministic, no LLM call) -- build/test
                              #   commands present, stale path references,
                              #   dead markdown links, contradictions with
                              #   the brief-managed block, secrets (via
                              #   internal/secrets), a size budget, and
                              #   missing sections -- into an A-F grade +
                              #   per-finding fixes; report-only, never
                              #   auto-fixed. `--check claudemd_quality
                              #   --json` across every project is a
                              #   fleet-wide rollup (the --check flag now
                              #   scopes DISPLAY too, not just --apply).
                              #   MEASURED, not just shipped (owner
                              #   follow-up, "scored evals not vibes"):
                              #   stale_path/dead_link/contradiction are
                              #   fuzzy-matching heuristics, scored against
                              #   a labelled corpus GROUNDED in real
                              #   CLAUDE.md/AGENTS.md across the registered
                              #   fleet (docs/claudemd-quality-precision.md,
                              #   TestClaudemdQualityPrecision). Measured
                              #   real-world precision: stale_path 7.1%,
                              #   dead_link 50.0%, contradiction 25.0% --
                              #   all well under an 80% floor, so per the
                              #   owner's "demote rather than tune to pass"
                              #   instruction all three are Informational
                              #   (still surfaced as findings, never moved
                              #   Score/Grade). commands/secrets/
                              #   size_budget/missing_sections are
                              #   structural/deterministic, not fuzzy
                              #   matches, and stay scored.
                              #   FORGE + HOOK PREFS (phase 122):
                              #   a project manifest `forge = 'github'|
                              #   'none'` (global default in settings.toml
                              #   as `forge`) makes the forge-coupled
                              #   checks (roadmap_push_binding /
                              #   ticket_stamp_hook) a DISCLOSED `skipped
                              #   (no forge)`; a `[hooks]` table (per-hook
                              #   booleans roadmap_push_binding /
                              #   memory_capture_hook / ticket_stamp_hook;
                              #   manifest overrides settings.toml, absent =
                              #   enabled) makes a disabled hook report
                              #   `skipped (disabled by pref)`. The reason
                              #   is ALWAYS shown (doctor --deps pattern:
                              #   an opt-out is a quiet, visible skip).
commandem health --apply        # auto-fix fixable checks: scaffold a
                              #   missing commandem.toml, seed a starter
                              #   [[mission]] roadmap, install pre-commit
                              #   hooks, append missing .gitignore
                              #   patterns, sync CLAUDE.md brief, scaffold
                              #   linter configs (ruff.toml/.eslintrc.json).
                              #   --check <name> scopes --apply to one
                              #   check (the app's per-check Fix button);
                              #   --check <name> ALONE (no --apply) scopes
                              #   the displayed/--json rollup to that one
                              #   check across every project.
                              #   --json for machine output.
                              #   Tracked in health.json. RESPECTS the
                              #   forge/hook prefs: it NEVER installs a
                              #   disabled hook, and for a disabled/no-forge
                              #   hook whose OUR-marked copy is still
                              #   installed the fix REMOVES our copy only
                              #   (never a foreign/unmarked hook).
commandem monitor [<pat>]       # synthetic HTTP checks: a [[check]] array
                              #   per project (expect_status / expect_body /
                              #   ssl_expiry_days / multi-endpoint), legacy
                              #   health_url = one default check. --json,
                              #   --watch, --interval 60s, --history. Down
                              #   (3+ consecutive) enters attention.
                              #   State in monitor.json.
commandem observe --json       # versioned Monitor workspace snapshot over
                              #   runs, approvals, fleet nodes, provider
                              #   capacity, HTTP/project health, current
                              #   notifications, and receipts. Collectors run
                              #   concurrently; every source reports timing,
                              #   freshness, count, and any partial error.
commandem gate <operation> <project>
                              # evidence-backed completion contracts:
                              #   show, validate, resolve, or preflight one
                              #   project-owned .commandem/gates/*.json file.
                              #   Preflight runs declared controls without an
                              #   agent and stores bounded, hashed evidence;
                              #   --no-write previews and --json is available.
commandem limits [<project>]  # effective quota rule + per-field source;
                              #   `limits test` simulates without spend;
                              #   `limits set [project]` validates JSON from
                              #   stdin and writes the all/project rule.
commandem replay <run-id>     # bounded causal timeline over run, transcript,
                              #   policy, gate, limit, diff, and receipt
                              #   evidence; --compare <run-id> aligns by
                              #   structural identity, never timestamp.
commandem metrics             # local, content-free lifecycle coverage for
                              #   interactive chat, approvals, mobile,
                              #   notifications, voice, app health, planning,
                              #   and suggestions. --family; --json.
commandem context-inspect <run-or-session-id> [turn]
                              # bounded, redacted request-boundary context:
                              #   delivered, considered, and available sources,
                              #   retrieval ranks, revisions, and unknowns.
commandem links [<pat>]         # run each project's links_check_command hook
                              #   + report broken links. --json, --install
                              #   (launchd, --interval 24h default),
                              #   --uninstall. Broken links enter attention
                              #   (single notification stream). State in
                              #   links.json. Commandem owns the cron; the
                              #   repo only exposes the hook.
commandem agents [<pat>]        # list .claude/agents/*.md per project
                              #   (--json available). `agents <project>
                              #   --rename <old> --to <new>` renames a
                              #   subagent (its .md file + `name:`
                              #   frontmatter, prose preserved; the new
                              #   name is normalized to a kebab-case
                              #   identifier) -- how the Commander fleet
                              #   orchestrator gets a name of your choosing.
commandem search [flags] <query>
                              # git grep in parallel across every
                              #   registered project's working_dir.
                              #   Flags: --ext .go, --max N, -i, --json.
                              #   Non-git projects skipped (count
                              #   surfaced). Respects .gitignore.
commandem control --token-file F [--listen 127.0.0.1:7374] [--rate 60]
                              # HTTP control surface: loopback-only,
                              #   bearer-token auth, read-only verb
                              #   allowlist, per-IP rate limit, audit log.
commandem ui                    # interactive split-pane terminal TUI
                              #   (SSH-friendly). Left pane: project list
                              #   grouped by attention/active/idle bucket.
                              #   Right pane: detail (git, checks, tags,
                              #   suggested action). Filter (/), dispatch
                              #   (o=open, a=ack, s=snooze), help (?).
                              #   bubbletea + lipgloss.

# Onboarding + shell integration
commandem scan                  # discover git repos in ~/Code (or --path),
                              #   skip already-registered, bulk-register.
                              #   --depth (default 2), --yes (no prompt).
commandem completion bash|zsh|fish
                              # shell completion scripts. Dynamic project-
                              #   name tab completion on 20 pattern verbs.
commandem notify                # standalone attention-bucket watcher; sends
                              #   macOS notifications when projects enter
                              #   attention. --interval 30s, --install /
                              #   --uninstall for launchd persistence.
commandem web --token-file F    # mobile web dashboard: status + dispatch
                              #   over HTTP. Bearer-token auth (min length
                              #   enforced), rate limiting, dark theme.
                              #   Binds 0.0.0.0:7375 (LAN/Tailscale).
                              #   STATUS-ONLY by default; mutating dispatch
                              #   (ack/snooze/open/run/stop) requires the
                              #   opt-in --allow-dispatch (+ a >=32-char
                              #   token), which stays the server-wide
                              #   CEILING. Per-device SCOPE (phase 803) sits
                              #   under that ceiling: `commandem pair --scope
                              #   read|dispatch` (default read) controls what
                              #   a given paired device can do once dispatch
                              #   is on -- a read-scoped device gets 403 on
                              #   every mutating route even when the server
                              #   allows dispatch; only a dispatch-scoped
                              #   device or the static --token-file token can
                              #   use it. A device paired before this shipped
                              #   keeps whatever power it had (least-surprise
                              #   upgrade). Prefer a Tailscale/TLS front.
                              #   Installable as a home-screen PWA (manifest
                              #   + service worker + runtime-generated icons,
                              #   offline shell cache) -- so "Commandem on my
                              #   phone" needs no Apple Developer account.
                              #   AUTH MODEL: the static shell + install
                              #   assets (/, manifest, sw.js, icons) are
                              #   PUBLIC (a browser fetches manifest/sw with
                              #   no Authorization header, so gating them
                              #   breaks install); all /api/* data + dispatch
                              #   stay token-gated. WEB PUSH (iOS 16.4+, no
                              #   Apple Developer account) SHIPPED: a bell
                              #   toggle subscribes the device; a background
                              #   watcher pushes an encrypted notification when
                              #   a project ENTERS attention (deduped per
                              #   episode, dead subs pruned). VAPID keys +
                              #   subscriptions live in the support dir;
                              #   /api/push/* is token-gated; sw.js gained
                              #   push + notificationclick handlers. iOS
                              #   requires the PWA be added to the home screen
                              #   first.
```

Diagnostic env var: **POLARIS_CHAT_TIMING=1** turns on per-phase
timing in both the Go chat proxy and the Swift PolarisChat client.
Use when chat-resume feels slow:

```bash
POLARIS_CHAT_TIMING=1 /Applications/Commandem.app/Contents/MacOS/Commandem
```

Prints `commandem-chat-timing: <ms> <phase>` lines to stderr at each
boundary (acquire-lock / spawn-claude / replay-N / hello / ready /
first-byte / flush). Cheap when off (one env lookup at start).

The menubar's SwiftUI render-storm watchdog (`RenderWatch`) is **ON BY
DEFAULT** (since 2026-07-21; opt out with **COMMANDEM_TRACE_RENDERS=0**).
A release build inlines view bodies, so a sample of a 100%-CPU freeze shows
only AttributeGraph internals and never *which* view is churning -- the
blindness that made the recurring freeze take hours to root-cause. It
shipped opt-in, and that was the mistake: THREE storms shipped in one day,
each found only after the user reported lag and someone sampled the process
by hand. Always-on means a storm names itself the moment it starts.

How it works: ~23 instrumented views `tick()` on every body eval (a locked
dict bump, ~20-50ns -- negligible against the render it measures); a
BACKGROUND sampler (off the main thread on purpose -- a storm pegs main, so
a main-thread timer or an in-app banner would itself be frozen) wakes each
second and classifies each view into three render tiers (plus a HANG tier
that watches the main thread itself, below):

- **STORM** -- at/over the threshold (`120`/s, POLARIS_RENDER_STORM_THRESHOLD)
  for **stormConsecutive seconds IN A ROW** (`2`, COMMANDEM_RENDER_STORM_SECONDS).
  Logs, persists, and fires a macOS notification naming the view + rate.
- **burst** -- over threshold for a single window. Logged only, never
  alerted or persisted. This tier EXISTS because the very first always-on
  probe cried wolf: painting a 60-row feed evaluates ~120 bodies in the
  first second, which is layout, not pathology. A real storm sustains; an
  initial paint does not. Without the sustain requirement an always-on
  watch is one you learn to ignore.
- **warn** -- at/over `30`/s (COMMANDEM_RENDER_WARN_THRESHOLD, 0 disables).
  Logged only: wasted work that isn't a freeze, caught before a user feels it.

Storms also append to a size-capped durable log,
`<support>/render_storms.log`, so a storm at 2am is still readable in the
morning -- stderr only helps if someone happens to be watching Console. The
notification lands even while the UI is wedged (it spawns `osascript`);
the in-app `flash` echoes it once main frees. COMMANDEM_RENDER_NO_NOTIFY=1
keeps the logging but suppresses alerts (use it when probing).

- **HANG** -- the fourth tier, and the one the three above structurally
  CANNOT see. They count BODY evaluations; a freeze inside a single layout
  pass evaluates no bodies at all. On 2026-07-22 the app sat at 99.6% CPU
  with main pinned in `StackLayout.placeChildren`/`sizeThatFits`: every
  render tier stayed silent, the perf log FLATLINED mid-pass (that flat log
  was the only clue), and the freeze was found by sampling the process by
  hand. So this tier asks the complementary question -- "is main answering
  at all?" -- via a heartbeat posted to the main queue from the same
  background sampler, catching ANY wedge (runaway layout, a synchronous
  subprocess, a deadlock), including causes not yet seen. Reports once per
  episode plus a recovery line with the true duration;
  COMMANDEM_HANG_THRESHOLD_SECONDS (default `5`, 0 disables). Exactly ONE
  heartbeat is ever outstanding, so a long freeze can't pile up blocks that
  all fire when main frees. On detection it ALSO spawns `/usr/bin/sample
  <ourpid>` to `<support>/hang_samples/` (`captureSelfSample`): `sample` runs
  out of process reading our threads, so it works precisely BECAUSE main is
  wedged, and it names the SwiftUI layout machinery even in a release build
  where our own frames inline away -- so a freeze records its own stack the
  instant it starts, instead of needing a by-hand `sample` while it happens
  to still be up. Capped at 5 files; COMMANDEM_HANG_NO_SAMPLE=1 opts out.
  ROOT-CAUSED + FIXED (2026-07-25) -- the pipeline worked exactly as
  designed: five auto-samples landed, four labeled `pane=detail:Files`, and
  the newest sample put `GeometryReaderLayout.placeSubviews` at the TOP of
  the recursion (GeometryReader -> StackLayout.placeChildren -> ~26 nested
  `_FlexFrameLayout`/`_FrameLayout` sizeThatFits -> ScrollView ->
  LazyLayout). The GeometryReader is `DraggableSplit`'s (the detail pane's
  chat/companion split -- NOT one of the 5 fixed-height bars the 2026-07-23
  static pass audited, which is why that pass missed it), and beneath it the
  Files tab nests a SECOND split (`HSplitView`) with flexible min/ideal
  frames. The expensive leaf: the read-only file PREVIEW rendered up to
  256KB (the READ cap) as ONE monospaced `Text` / full `MarkdownText` --
  ~5k lines SwiftUI cannot virtualize within, re-measured on EVERY width
  proposal of the two-split chain, whose fan-out multiplies that O(file)
  layout into a 5-20s main wedge. THE LESSON, generalized: a read/IO cap is
  NOT a render cap -- the hang budget is what a single Text LAYS OUT, and
  every fold threshold in the app (chat's 6KB contentFoldThreshold) exists
  for layout, not memory. Fix: `FilesPaneView.previewDisplayCap` (48KB,
  line-boundary slice, banner + open-in-editor escape; highlight runs on
  the slice too) -- the editor path (TextKit-hosted, cheap sizeThatFits)
  still opens the full file. Probe-tested (PreviewSliceTests). The
  playbook for any future HANG stands: read the newest `hang_samples/`
  file AND its pane label, then fix that specific view. CRITICAL detail, learned the hard way: the stall
  is measured from when the outstanding beat was **ENQUEUED**, never from
  "when main last answered" -- beats post once per 1s tick, so the latter
  reaches ~1s even when main answers in a millisecond, which reported a
  "1.1s hang" every second against a HEALTHY app (51 in 45s). A responsive
  main has no outstanding beat and therefore a stall of zero.

- **STALL** -- the sub-HANG tier (added 2026-07-26, from the switch-probe
  session): wedges of 1-4.9s -- every lag the user actually FEELS short of a
  freeze -- were structurally invisible (HANG starts at 5s) and unsampleable
  after the fact. The heartbeat's service side now logs any completed wedge
  >= COMMANDEM_STALL_THRESHOLD_SECONDS (default 1, 0 disables) with its TRUE
  enqueue->service duration ("STALL main busy 2.3s pane=..."), and the
  sampler side mid-captures a stall it catches still in flight (same
  hang_samples/ dir, "stall-" prefix, 180s cooldown, ONE capture per episode
  shared with HANG so a 6s wedge doesn't sample twice). Logged + persisted
  only, never notified -- warn-tier philosophy.

**Stale-build detection (`AppUpdateWatch`)** is the sibling diagnostic, from
the same incident: the app binary was rebuilt at 13:11 while the running
process had started at 03:47, so for nine hours the window on screen ran
pre-fix code and the only symptom was "commandem is not responding". NO
install path -- the post-commit hook OR a manual `build.sh release install`
-- kills the running app to force a relaunch (with parallel agent sessions
committing here, and with the maintainer running manual installs to verify
UI, that shot the user's app down mid-session; a build must NEVER auto-restart
the app). NO-KILL is now the DEFAULT for every install: when the app is
running, build.sh atomic-swaps the bundle (APFS keeps the process's unlinked
files open) and leaves the process alive. The only force-replace is an
explicit, opt-in `COMMANDEM_INSTALL_KILL=1` (never set by the hook). It
notifies via the persistent banner, but a transient notification is missable,
which is exactly how the nine hours went unnoticed. So the app polls the installed
executable's mtime against its own launch time (one stat every 30s, stopping
at the first hit) and, when it falls behind, flashes once and adds a
PERSISTENT "Relaunch to update" item to the menubar menu. The user still
chooses when -- never killed mid-thought -- but can no longer be silently
stale. It reads the bundle PATH, not the open handle, so it sees through
build.sh's atomic swap. **When debugging "I fixed it but it's still
broken", check this first:** compare the running process's start time
against the bundle mtime before re-diagnosing the bug.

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

### Verb index (complete)

- `commandem swarm [ls|show|report]` lists swarms, derives live status and renders verdict reports (`--json`, report `--md`); stop/kill/steer/budget/add/remove are bounded worker controls. `swarm template ls|show|history` reads immutable template versions without quarantining malformed records; `save <name> --file <path>` creates a version; alternatively `save <name> --from <full-swarm-id>` captures the supported local roster as an editable template, refusing future/negative schemas and surviving remote surfaces or per-worker loadouts it cannot represent. Capture preserves ordered duplicate workers and declared caps/routing, not live state or launch authorization. `rm <name> --yes` removes a template (mutations refuse unattended agents and plugins). `swarm run <name> [--version N] [--param k=v] --json` previews selected project tasks and declared routing without dispatch. Explicit `--execute` enables confirmed foreground local workers; JSON/non-interactive execution requires `--yes`, and unattended agents/plugins refuse. The selected template version and project/task snapshot stay pinned across confirmation; omitted runtime defaults still resolve at dispatch. Preview routing stays unvalidated; execution uses the existing whole-roster dispatch preflight and verifier guard, not a provider-readiness certificate. Caps are per worker; budget zero is uncapped, with no hard aggregate dollar bound. Loadout execution, detach, decomposition and public merge execution remain unavailable. A template worker (or `[routing]`) may carry `definition = "project:<slug>"` or `"library:<slug>[@N]"`; `swarm run` preview then resolves it READ-ONLY (no quarantine, nothing written) and shows per worker the definition pin (ref, sha256), the applied engine/model/effort, honoured fields and unhonoured fields classed safety or quality, plus a `plan_revision` hash (stable across runs, changes on a 1-byte definition edit) and `execution_available`. Preview only in this release: `--execute` on a template where any worker resolves a definition refuses before any run record, swarm record or worktree exists ("definition execution is not built yet"); a definition is never silently ignored. A declared `definition` slot that is empty, literally or after parameter substitution, is refused at preview and execute ("definition slot is empty"). Preview wording is conditional ("would honour", "would apply (not executable in this release)"); an engine that no field names is shown as "engine not determined", never guessed; role and account (which selects spend) are shown. An unpinned `library:x` refuses when a newer version is quarantined; load errors report file and line only, never file content. A template with no definition is byte-identical to before (golden). `plan_revision` and the per-worker fields appear only when a definition resolves. See docs/design-swarm-agent-teams.md.
- `commandem op [plan|start|ls|show|status|report|pause|resume|stop|adjust|integrate]`
  (Mission 850, "the weekly planner") -- an ORDERED, quota-sized, dependency-
  aware OPERATION over roadmap work: a STAGE is a dependency group, a LANE is
  one agent working one Mission (`internal/operation`; was named "campaign"
  during P1, renamed per owner decision -- see docs/design-operation-runner.md
  section "Owner decisions, resolved" for the full trigger/evidence record).
  App surface today: only `op plan` / `op plan --stage` (the plan sheet); the web `/api/dispatch` has `op-start` for a fleet node; `op start/status/report/integrate/pause/resume/adjust/stop` are CLI-only.
  `op plan` is a dry-run preview built from REAL data: eligible Missions
  (additive opt-in -- a project marks them via its own commandem.toml
  `[op]\nmissions = ["m-xxxxxxxx", ...]` table, least-invasive because it
  needs no change to the shared registry.ProjectConfig/ tomlProject struct
  family a dozen other lanes were touching concurrently), `--tag` as an
  extra filter, and claude's real weekly headroom for quota-capped sizing
  (cascading deferral when a lane's own dependency gets cut); `--stage`
  persists it as a draft (still nothing authorized or spent -- PROVEN by
  TestOpPlanDispatchesNothing, which points a fake claude binary that fails
  if ever invoked and asserts it never is). `op start` is the ONE
  authorization event: without `--execute` it only VALIDATES and PERSISTS the
  draft as scheduled (unchanged since P2); `--execute` (P3, task t-b7732e5f)
  actually DISPATCHES -- a single, synchronous, EXPLICITLY user-typed process
  (never a daemon, never a schedule, the rollout decision's own gate) that
  dispatches a ready stage's lanes with a bounded fan-out through the SAME
  guarded runtime every conduct/orchestrate worker uses
  (`cmd/commandem/op_dispatch.go` -> the existing `runAcrossProjects` core:
  the RiskyToolDenylist floor, `commandem kill`, per-run turn/budget caps,
  receipts, queue-visible AgentRuns -- reused in-process rather than via a
  `conduct` subprocess), runs the INTEGRATOR
  (`internal/operationintegrate` + `cmd/commandem/op_integrate.go`) over each
  finished stage, and only then advances to the next -- the literal
  mechanization of "advancing stages as dependencies finish." The integrator
  enforces the owner's gate-honesty safety condition PER LANE before
  anything stacks: the lane's Mission gate must FAIL against the
  project's unmodified trunk (non-vacuous -- closing the exact "`go build &&
  go test` passes on the unchanged repo" false-completion the project's own
  fan-out operating policy already names) and PASS against the lane's own
  branch (honest), evidence recorded either way
  (`operation.Integration.LaneVerdicts`, what `op status`/`op report` surface
  as "per-lane gate verdicts with evidence"); it then stacks every candidate
  in one throwaway scratch worktree and runs the project's full-suite
  command ONCE over the stack. Auto-merge (`git merge --ff-only` in the
  PRIMARY checkout, NEVER a push) fires only when every lane's gate was
  honest, the stack has no conflicts, the stacked suite passed, AND
  auto-integrate is in effect for this operation (`Operation.AutoIntegrate`,
  frozen at `op start` authorization: built-in default is auto-merge; the
  global `op_auto_integrate = "manual"` preference or a per-op
  `--manual`/`--auto-integrate` flag overrides it) -- any other outcome
  (a vacuous/dishonest gate, a failing stacked suite, or the manual
  preference) falls back to `Integration.Status "awaiting_review"`, never a
  silent merge. `op integrate <id> [--stage-index N] [--execute]` is the
  manual escape valve out of `awaiting_review`: dry-run preview by default
  (even when AutoIntegrate is already on), `--execute` attempts the merge
  for that one explicit, owner-typed call regardless of the operation's own
  frozen preference. `pause`/`resume`/`adjust`/`integrate` are self-gated
  (refused inside an unattended agent or plugin, since they change future
  spend or dispatch); `stop` is a brake and is never gated, matching `kill`.
  `adjust` is MINIMAL by design: `--drop-lane ID` marks a still-planned lane
  skipped, `--add-lane "<project>=<task>" --stage-index N` adds one to a
  stage that has not dispatched yet -- both refuse outright once a lane/stage
  has moved past planned/pending, so adjust can never discard dispatch or
  integration evidence. Honest, recorded scope reductions versus the full
  design (docs/design-operation-runner.md): a stage dispatches UNSTAMPED
  (no `internal/swarm` record per stage) rather than each stage becoming one
  swarm; lanes run in THROWAWAY `internal/worktree` isolation (the existing
  `runAcrossProjects` default) rather than durable `internal/workbench`
  lanes; the integrator has no single-rerun-of-a-flaky-leaf handling and
  stacks via sequential `git merge --no-ff` rather than literal
  cherry-pick/rebase; and the proactive per-account quota gate (section 5)
  and the native-build/load resource-class semaphore (section 8.3) are not
  built -- the REACTIVE per-turn quota layer every `conduct`/`orchestrate`
  worker already has still applies unchanged. Mission verification is now
  sourced from the project's existing `.commandem/gates/*.json` outcome
  contracts: a unique exact MissionRef attachment, then the durable Mission-ID
  convention. `op plan` freezes the reviewed/preflighted definition and authored
  revision; authorization, dispatch/resume and integration recheck the binding
  and readiness. Drift requires replan. The structured contract stays intact
  (expected exits, workdir, evidence, protected inputs and claim aggregation),
  rather than being reduced to a metadata-only `gate validate` shell command.
  Both baseline and lane checks run in detached scratch checkouts at pinned
  commits. Only a behavioral REJECTED baseline plus a PASSED changed lane can
  establish gate honesty; infrastructure errors, tamper, timeouts and
  inconclusive/manual checks cannot masquerade as RED. Explicit legacy Verify
  commands remain supported in scratch checkouts. A missing Mission gate has a
  visible `vacuous_gate` finding in plan/status/report; `check_command` remains
  repository-health fallback evidence, always review-only, never Mission proof.
  A no-change completion still needs verification and cannot advance a child.
  The stacked suite must preserve its pinned commit/branch and tracked
  source/index (untracked build outputs are allowed); integration merges that
  checked hash. Schema 3 froze executable Mission bindings; schema 4 preserves
  separate bounded stacked-suite verifier-guard receipts. After a raw suite
  pass, the existing Go-focused Scan/Severe policy inspects committed trunk-to-
  stack source. Severe signals or inspection errors require review while the
  actual suite pass remains intact; ordinary added coverage/NaN stays advisory.
  Named reasons appear in status/report. This scanner is not a complete
  verifier security boundary. Schema-3 binaries with the shipped ceiling refuse
  schema-4 execution/writes; current execution likewise refuses future schemas
  before provider/gate/merge effects. Older pre-Unit2 binaries cannot acquire
  that protection retroactively. See docs/design-op-mission-gates.md and
  docs/design-op-brakes-verifyguard.md for measured fixture evidence and limits.
  Auto-merge is reachable with a reviewed/preflighted Mission outcome gate
  rejected on unchanged trunk and passed on its changed lane, an admitted
  stack and a passing suite; missing/vacuous evidence remains review-only.
  Existing between-stage pause/stop/kill checks and owned-process SIGINT/SIGTERM
  are now qualified; no new signal persistence, operation-midturn polling,
  atomic cross-process admission or unattended execution path is added.
  Unstamped stages, throwaway lanes, proactive quota/resource admission and
  flaky-leaf reruns retain the deferred scope stated above. Five owner decisions
  (2026-10-14) shape the whole surface: AUTO-MERGE-with-a-manual-override
  integration gate (realized in P3 as above), the `op` noun itself (plain
  terms, no military jargon -- "campaign" collided with the existing roadmap
  Campaign and "week"/"plan" were already real verbs), manifest-field
  eligibility, a phased rollout ending in an owner review before any
  unattended run (satisfied: P3 dispatch is reachable ONLY via an explicit
  `op start --execute`/`op integrate --execute` typed by a live human, never
  a daemon/schedule, and is refused inside an unattended agent run or a
  plugin like `pause`/`resume` already were), and a cross-project "theater"
  grouping (staged for a later phase, roadmap unchanged today).
- `commandem roles [<pattern>]` shows agent/model@effort bindings and sources (`--json`); `roles set <role> <agent/model@effort> [<pattern>]` writes global or project overrides. `prefs --set roles.super_floor hard|moderate|off [<pattern>]` controls complexity demotion (default hard); explicit agent/model/role flags keep their binding. Review judges demote only below 20 changed lines. Simple conduct goals skip decomposition and need one unambiguous target. Worker ESCALATE lines summon one super turn within the existing run caps; chat exposes Summon super and @super. Seven-day demotion/escalation counts appear in fleet usage and the Roles pane. On-device trivial bindings fall back to claude/haiku@low for tool execution because Apple has no tool adapter.
- `commandem hooks --install|--status|--uninstall` extends the same token-tiering gate to raw Claude sessions by merging one identifiable PreToolUse entry into the user's Claude settings; unrelated settings and hooks are preserved.
- `commandem launch <pattern> --mission <id> [--via enqueue|autopilot] [--agent --model --effort --account --max-turns --max-budget-usd --worktree --sandbox] [--json] [--execute --revision <rev>]` (work loop unit 9) is the FRONT DOOR for starting Mission work, not a runtime. The default is a preview that reads and writes nothing, spends nothing and runs no gate control: goal (Mission title, note, tasks, redacted and length-bounded), `done_means` (the Mission's gate chosen by the same MissionRef selection `op plan` uses; no gate is `no_gate` with the plain text "nothing will check this", never success), `limits[]` with `enforced_by` read off each agent's adapter (`kernel_sandbox` only when `--sandbox` is really in effect; `agent_sandbox` for codex/gemini's own sandbox; `deny_list` for claude's floor, always labelled best-effort by name; `run_cap` for turn and budget caps, which can overshoot and may not trip when cost is unreported; `none`; `unknown` where Commandem cannot tell, e.g. antigravity), `who`, and `history` from receipts (past runs, not a prediction; no predicted files, cost or success; no `GoalRisk`). `--json` key `launch`, with a `revision` token over every fact (a sha256-derived head plus one short digest per section; `history` is deliberately excluded because it is context, not something authorized). `--execute` requires `--revision` from a preview; on a mismatch it refuses and names the changed sections. A matching revision is the confirmation, so nothing prompts and `--via autopilot` receives `--yes` internally. It delegates through the root command tree to the existing `enqueue` (default; stages a plan-only run, binds a preflighted gate via `--gate` only when enqueue can load it) or `autopilot`, always with `--mission`, so every guardrail of that verb applies unchanged. `--via enqueue --max-budget-usd N` carries a real per-RUN cost cap for CLAUDE runs: `enqueue --max-budget-usd` (at most the $5 backstop; zero, negative, NaN and larger values are refused; one project only; refused for fleet and managed targets and for any agent whose cost is not tracked, since an inert cap is not accepted) stores it on the `AgentRun`. `approve --run` and the runner charge every agent turn (plan, execute, ESCALATE, resumes) to one persisted ledger and hand each turn only the remainder as `--max-budget-usd`. It FAILS CLOSED: once any turn's cost is unknown (nothing reported, or the turn died before its result) no further turn starts, so the bound is the known spend plus at most one turn's remaining budget. The stop is `Phase=Failed`, reason `budget` (the `budget_capped` trigger fires for it), and the receipt carries `cumulative_usd` while `cost_usd` keeps its per-receipt meaning so rollups do not double count. It counts agent turns only (the runner and approve paths make no other model calls). `retry` keeps the cap with a FRESH ledger. `--max-turns`, `--worktree` and `--sandbox` are autopilot-only and refused with enqueue rather than dropped; a non-claude agent via autopilot is refused because launch carries no verifier. `limits` for claude are derived from the deny list `claudeArgs` really emits (effective policy: `unsafe_allow` lifts and added denies are named, and part of the revision); `limits.failover` agent links are named as possible mid-run switches; `launchable`/`blocked_reason` say when `--execute` would be refused (failing checks, or a non-claude enqueue with no bound gate) and `--execute` refuses with that reason; `kernel_sandbox` notes state that the seatbelt covers directly spawned tools, not claude's detached transcript helper. `--execute` is refused inside an unattended agent run or a plugin (`agentSelfGate`, `pluginFleetGate`, and again inside the verb). Logic lives in `internal/launch`.
- `commandem slot run [--label X] -- <cmd...>` / `commandem slot status [--json]` limit heavy builds per machine (Mission m-d5a7034b; trigger: eight parallel Swift builds drove load ~400 on 16 cores). `run` holds one of N flock slot files under `<support>/slots/` for the life of the command (waits with a visible stderr line when all are busy, passes the exit code through, the child inherits the lock so a killed wrapper cannot free the slot early; a nested `slot run` inside a held slot runs directly). N resolves as `COMMANDEM_BUILD_SLOTS` env > `build_slots` pref (`prefs --set build_slots 3`) > derived default: 1 under 24 GB RAM or under 10 performance cores, else 2 (a 128 GB / 12-performance-core Mac resolves to 2). `swift-test-focused.sh` and `menubar/build.sh` run their swift invocations through it when the binary supports `slot`, else directly. Cooperative: it bounds only callers that use it.
- `commandem workbench take <provider> [<project>] [--json]` (Mission m-d5a7034b) hands out a free slot from a small per-provider pool (`<provider>-1..N`, N = `workbench_pool_size` pref, default 4, max 16) instead of one workbench per task. A slot is free when it has no uncommitted changes, no commits missing from trunk and no running process with its cwd inside; a free slot is brought to trunk with `merge --ff-only` (never a reset) and its path is printed alone on stdout (details on stderr; `--json` key `take`). A new slot is created only while fewer than N exist; otherwise it refuses and names why each slot is busy. A slot whose folder was deleted is cleaned and recreated. `workbench prune`/`doctor` (with `--apply`) and `workbench rm` also remove registry entries whose folder is gone plus prunable git worktree records (branches kept); counts under `dead_workbenches` in `--json`.
- `commandem acp ls|add|rm` manages `acp_agents.toml`, the declared-custom-ACP-CLI registry Mission 806 shipped (`internal/acpagent`): a saved profile routes as `--agent acp:<name>` for `chat`, `autopilot`, and now `open` (`internal/agentcli.Lookup` resolves `acp:<name>` dynamically against the registry, so no built-in dispatch-registry entry is needed per declared CLI). `acp ls [--json]` lists every profile plus a live `available` (PATH-resolves) readout; `acp add <name> --command <path> --sandbox confined|none [--label L] [--arg A]... [--env K=V]... [--egress-host H]...` validates the command exists (refuses an entry whose binary can't be found) and refuses a `--command` containing a shell metacharacter (a hygiene check at the input surface -- the profile's own launch never shells out); `acp rm <name>` removes one. Per the CLI conventions below, these are registry-noun edits and act directly, like `tag add` -- no `--apply`/confirmation. `acp add` is refused inside an unattended agent run or a plugin-invoked commandem (the same self-escalation class as `agents --create --template`/`fleet add --kind managed-agents`): a run must not register new agent executables for itself. See docs/acp-agents.md for the full design, mode-mapping table, and sandbox-posture honesty caveats.

Terse, authoritative enumeration. Detailed behavior lives in the relevant
section above or in `commandem <verb> -h`.

- **API provider registry:** `commandem provider ls|add|rm|discover|test` stores named
  profiles in `providers.toml`. Add with `--family`, `--url`,
  `--credential-ref` (environment variable name or `keychain:item`), optional
  repeatable non-secret `--header k=v`, and `--default-model`. Discovery and
  the tiny completion test currently support `openai-compatible` only.
  `--model profile:<name>` selects a profile for eval/review/suggest;
  `POLARIS_LLM_PROFILE` (or `COMMANDEM_LLM_PROFILE`) selects it for `local`.
  Credentials resolve at request time; Keychain reads and chat integration
  are deferred. `--json` emits an object, with clean stdout on failure.

- **Status & observation:** `status` cross-project attention view
  (agent-workbench lanes are HIDDEN BY DEFAULT from `status`/`stream`/
  `projects`/web `/api/status` -- Mission 800: 191+ of a real 260-project
  registry were `commandem workbench new` lanes, paying a full git+gh+
  claude+vscode fetch per lane; `--include-workbenches` opts back in, a
  base project shows a `(N workbenches)` count and the hidden-lane footer
  names the flag; measured 26.3s->13.0s on the real registry. A fleet
  node unreachable on repeated pulls now warns on stderr once per hour
  instead of every call, `fleet.StaleNodes` (3+ consecutive failures)
  surfaces read-only in `doctor`, `fleet --json`'s `stale` field, and a
  `status` banner); `log`
  tail a project's log; `stream` NDJSON status feed (also serves `/api/status`
  STALE-WHILE-REVALIDATE: a cold shared cache serves the last persisted
  snapshot instantly, marked `stale:true` + `stale_seconds`, while a
  singleflighted background refresh warms it for the next call); `ui` terminal TUI;
  `sessions` list/tail claude sessions (`--ledger` shows a session's
  compaction re-seed ledger, phase 31 P2); `trace` replay a session's
  prompts + tool calls (key arg, error, latency) / `--stats` tool
  histogram across all of a project's sessions; `config` a project's
  claude config; `stats` per-project messages/tokens/commits; `usage` aggregate Claude
  usage; `complexity` score a task's difficulty (free, deterministic) +
  suggest a lighter claude model/effort for simple work (backs the chat
  composer's cheaper-model nudge); `history` check-transition log;
  `activity` cross-project activity FEED (commits + finished agent runs +
  check transitions + deploys, newest-first, each event a stable id;
  `internal/activity`) -- backs the menubar home news-feed and takes an
  optional `<pattern>` to scope to one project; `comment` attach a LOCAL
  note to a feed event by its stable id (`comments.jsonl`; distinct from the
  outbound `pr --comment` / `review --post comment` GitHub-PR comments) --
  `--list` shows recent, and `activity --json` folds each event's comments
  in; `search` parallel git grep; `chatsearch` the CONVERSATION
  counterpart -- CROSS-ENGINE full-text search across every project's
  claude + codex + gemini transcripts (each session tagged `[claude]`/
  `[codex]`/`[gemini]`), ranked hits-then-recency, bounded/redacted
  snippets, `--role`/`--since`/`--group`/`--tag`, `--json`; answers
  "which chat, in which repo, on which AGENT, did I discuss X?" that a
  single-repo single-agent search structurally cannot (a neutral
  `sessiongraph.ConvSession` unifies the three engines' full-turn
  readers -- claude.Transcript, codex/gemini SearchSessions -- behind
  the `search` fan-out/redaction pattern; a power-user-gap fill);
  `pressure` machine COMPUTE pressure -- load/core, memory, and the heaviest
  processes each ATTRIBUTED to the registered project its command line lives
  under (a training binary in a repo's build cache, a `commandem chat <proj>`);
  the "why is it laggy?" question answered in code (`internal/sysmon`, one `ps`
  + the syscap load/RAM readers, no daemon). `--json`, `--watch`; a one-line
  saturation banner also folds into `commandem status` when load/core > 0.6, so
  the attention view spans repo state AND compute (phase 42, rooted in three
  2026-07 hand-diagnosed lag incidents);
  `context` semantic retrieval over one project's code/docs (RAG;
  relevance-ranked, vs `search`'s exact grep); `monitor` HTTP health
  checks; `links` run link-check hooks; `vulns` scan declared
  dependencies for known vulnerabilities via OSV-Scanner (route,
  never rebuild; `internal/vulnscan` + vulnscan.json, --json/--watch,
  --install (launchd/systemd, --interval 24h default since vulnerability
  databases change daily not per-commit; mirrors `links --install`),
  --uninstall; a critical/high finding raises attention like a down
  monitor, NOT folded into `health`; remediation stays a human `enqueue`
  decision, never auto-staged); `codescan` (`commandem codescan [<pat>]`)
  scans projects' SOURCE CONTENT, fleet-wide and parallel like `search`, for a frozen,
  path-filtered pattern set (`internal/codescan`: eval/exec injection,
  unsafe deserialization, shell injection, XSS sinks, disabled TLS
  verification, weak crypto, GitHub Actions script injection, hardcoded
  credentials reusing `internal/secrets`) -- distinct from `vulns`
  (declared DEPENDENCY CVEs) and `policy` (tool EXECUTION); `--json`,
  `--diff` (scope to uncommitted changes); a critical/high finding raises
  attention (rules.codeScanHighSeverity), never auto-acts; per-rule
  precision/recall is measured against a labelled corpus
  (docs/code-content-security-precision.md, gated by
  `TestCodeScanPrecision`). ALSO rides the existing `commandem hooks`
  PreToolUse mechanism as an ADVISORY (never blocking): the same
  already-installed tier hook now also names a critical/high
  eval/exec-injection, unsafe-deserialization, shell-injection, XSS,
  disabled-TLS, or hardcoded-credential pattern in a pending
  Edit/Write/MultiEdit via `additionalContext` -- no `permissionDecision`
  key, so the turn always proceeds; `COMMANDEM_HOOKS_NO_CODESCAN=1` opts
  out; `stalled` list stuck Claude
  sessions (a chat left waiting on you past a window, or a session gone
  quiet mid-task) -- rides the existing attention->notify->trigger
  pipeline (no new event source), labels each owned (nudge-able) vs
  external (adopt-only), idle threshold is model-tiered (a fast model's
  silence is suspicious sooner than a deep one) and env-overridable
  (POLARIS_STALL_WINDOW); `diff`
  uncommitted changes; `repos` cross-project git-state rollup (dirty /
  ahead / behind origin / extra-branch counts across every project in
  parallel; `--all`/`--group`/`--tag`, `--dirty`, `--json`) -- the
  situational-awareness counterpart to `exec --all "git status"`, and it
  surfaces the branches an orchestrate broadcast left behind; `stash` git
  stashes; `reviews` PRs awaiting review; `inbox` the UNIFIED review
  inbox -- ONE urgency-ranked, fleet-wide list of everything that needs
  you, normalizing the review surfaces (pending tool approvals / agent
  plans awaiting approve / roadmap<->GitHub sync conflicts / blocked
  runs / killed+failed+worktree-done runs / PRs awaiting review) into
  one stream sorted by inbox's OWN urgency tiers (approvals 100 >
  plan 70 > blocked 68 > review 60 > conflict 55 > failed 50 >
  finished 45 > killed 40) -- mirroring rules.Urgency's attention-bucket
  reason chain EXCEPT for killed, which sits LOWEST here and
  deliberately diverges from rules.Urgency's killed=65 (still correct
  for `status`'s per-project attention bucket, which has no
  repeated-row problem to solve). Every killed item is owner-initiated
  by construction (a deliberate `commandem kill`, never a crash), so
  collapseKilledItems folds every kill on the SAME project into ONE
  summary row (a count plus the newest run's own title/detail/ref/
  action) instead of one row per kill -- a real session had 40 of 43
  inbox items be kills, drowning everything else needing review. Each
  item carries a normalized kind/ref/action so the app's keyboard-driven
  inbox renders + dispatches them uniformly; `--json`, `--no-prs` (skip
  the gh fan-out), `--kind`, `--since`; `--next [--after ID]` is NAVIGATION ONLY
  (`internal/nextitem`): the next item waiting on you, as "2 of 7: why", wrapping; `--json` also
  lists every row (each with `kind`, `tier`, `reason`). Order is the HOME tiering,
  not raw urgency: approvals and plans, blocked or failed runs, stalled
  sessions, review (PRs, finished runs), failing checks (folded into a
  same-project row as "also N checks failing"); killed runs are left out.
  `--json` also carries per-source status (`sources`: a failed source is named
  in the line, never read as an empty list), `muted_count` (ack/snooze hides
  stalled and check rows; approvals and plans ignore mute) and `after_found`.
  rules.Urgency and the inbox tiers are unchanged
  The app's next-waiting shortcut (default Cmd-J, rebindable) walks the same
  list. Reuses approvals.List + the
  agents run store + reviews' fetchReviewPRs (no new data source) -- the
  "cross-view completed" the positioning thesis is built on;
  `deps` inter-project dependencies; `time` est. time from commits;
  `digest` weekly work summary; `commandem week --json` joins the weekly digest,
  needs-you inbox, roadmap candidates, verified completions, reminders, and
  provider usage in one concurrent snapshot; `commandem privacy show|scan|evaluate`
  inspects committed project classification, runs a bounded content-free local
  sensitivity scan, and previews a named Profile's data-use decision without
  launching a provider; `cost` est. Claude cost (per-project
  dollar rollup); `tokens` token usage + CACHE-AWARE, PER-MODEL cost
  broken down by project, session (task), and model family
  (Opus/Sonnet/Haiku) -- `--by-session`/`--by-model`, `-n`, `--period`,
  `--json`; the correct-numbers analysis home the flat-Sonnet `cost`
  estimate lacked (Opus ~1.7x Sonnet; a cache read is ~0.1x fresh input,
  and reads are ~97% of tokens, so the flat rate both understated
  Opus-heavy work and overstated cache-heavy work). On a flat-rate plan
  the dollar figure is an estimate vs list pricing, not an invoice --
  the value is the relative analysis. `internal/tokens`; `waste` flags two
  independent usage-waste signals, same verb, same Finding shape
  (`internal/wasteanalysis`). Detector #1: a session's model TIER outranks
  what the complexity-aware router (`EstimateComplexity` -> `QualityForTier`
  -> the low/medium/high -> Haiku/Sonnet/Opus tier the router + pricing
  already encode) would pick for its task -- read off `tokens.Build`'s
  per-session rows + their first-message title, so it compares REAL usage
  against the EXISTING routing policy, inventing no heuristic
  (docs/waste-detector-accuracy.md -- the honest headline is overall
  precision ~69% but high-confidence precision 100%, which is WHY the
  default shows only the clean signal). Detector #2: a session's prompt-cache
  hit rate (`tokens.Row.CacheHitRate`) falls well below a derived
  turn-count-only ideal (`(T-1)/(T+1)`, cachehitrate.go) -- a signal distinct
  from model tier (a session can be on the right model and still burn money
  re-sending context that should have been cache reads); measured precision
  83% overall, 100% at high confidence (docs/cache-hit-rate-detector-
  accuracy.md -- the honest limit is a post-compaction session reads as low
  through no fault of its own). OBSERVATION-ONLY (never writes, never
  spends, never auto-acts) at every confidence level for both detectors;
  high-confidence findings by default, `--all` for the noisier
  medium-confidence ones, `--json`. Each is a measured CLAIM: a labelled
  corpus scores the real detector and gates its accuracy before it ships;
  `projects` list
  the registry; `screenshots` list recent screenshots / `--watch` for new
  ones to analyze; detection is folder (fast) + Spotlight (`kMDItemIsScreenCapture`, other folders/renames) deduped by path; `prefs screenshot_sources`; see docs/screenshot-detection.md; `gitguard` watch registered repos' git METADATA (the
  shared config + every index, worktrees included) for out-of-band
  changes -- each change durably logged with a config key diff + a
  process snapshot (`internal/gitguard`; the sentinel from the
  2026-08-13 hook-env GIT_DIR corruption postmortem, see
  scripts/git-hooks/pre-push). Opt-in by design (runs only while you
  run it, the notify/runner discipline); `--once` records the baseline
  and exits. `board` read the CROSS-PROJECT MESSAGE BOARD -- the
  "communicate with the others" fleet rung: notes one project (or the
  owner) addressed to another (or broadcast to `all`), so an agent learns
  what OTHER repos need from the one it's in (awareness + handoffs a
  single-repo agent can't have). Bare = the whole board; `<project>` =
  that project's thread PLUS what it's currently working on (its `now`
  roadmap Mission, read from commandem's own data, no subprocess);
  `--unread`, `--mark-read`, `--json`, `-n`. The POST half is the `tell`
  verb; reading NEVER triggers a run (pull-based -- posting a note is not
  a swarm trigger, the doctrine line held). Backed by `internal/board`
  (append-only board.jsonl + a separate read-set). Exposed over MCP as
  `commandem_board` (read) + `commandem_board_post` (post -- the WRITE
  tool, but of the enqueue-safety class: it stages a note the recipient
  reads when it orients, never triggering a run), so Commander (or any
  agent in any repo) both learns what other repos need AND hands work off
  to them.
- **Dispatch:** `open` open in a coding agent (claude default; `--agent
  codex|gemini|copilot|aider|grok` (grok EXPERIMENTAL, Mission m-0dbd288f) or
  a per-project `agent =` in commandem.toml --
  the v2 "conductor" P1, `internal/agentcli`) / VS Code / Terminal; `ack` mute;
  `snooze` defer; `check` run check_command; `run` start run_command;
  `stop` stop it; `exec` run a shell command ACROSS projects in parallel and
  aggregate the output -- the cross-project broadcast console (`--all` /
  `--group` / `--tag`, or an `exec <pattern> "<cmd>"` name-substring match;
  `--dry-run` previews targets, a multi-project run confirms once unless
  `--yes`, output secret-redacted like log/diff/search, `--json`); it runs a
  command you typed, not an agent task, so no denylist/quota -- you own the
  command; `announce` broadcast an OPERATOR NOTE into LIVE chat sessions
  (the missing third broadcast: exec=repos, orchestrate=new runs,
  announce=OPEN conversations) -- `announce [--all|--group|--tag|<pattern>]
  "<msg>"` STAGES the note to the cross-process `internal/announce` store;
  the menubar app's watcher drains it and delivers "[operator] <msg>" into
  each LIVE session as the next turn (the documented-safe mid-turn stdin
  write-through), saves a non-live project's note as a visible pending card
  with `--draft`, else skips it. Staging prints a correlation ID, not a
  delivery claim; the watcher writes a content-free durable outcome receipt
  (`delivered|drafted|skipped|expired`) and `announce --history [-n] [--json]`
  inspects it. Addressed notes generate reply commands with `--draft`, so a
  reply sends when its target lane is live and becomes a visible pending card
  when that lane is not live. Each live delivery SPENDS A TURN, so it confirms
  once (targeted-count upper bound, since the app resolves live-vs-non-live)
  unless `--yes`; `--json`/`--dry-run` machine/preview. Staging is refused for
  plugin/unattended-agent invocations (it steers live human sessions) and
  NOT exposed over MCP. Explicitly NOT for hook/infra changes that must
  self-teach AT THE GATE (enforcement beats instruction); `steer` message a
  project's RUNNING autopilot -- stages an operator note the run consumes on
  its next turn, marked [operator] (phase 381; spends nothing, expires after
  2h undelivered; refused for plugins and unattended runs -- an ungoverned
  run-to-run channel is exactly what the A2A-B1 battery measured at 58%
  injectable, so peer messaging goes only through the phase-388 bus).
  Addressing (381.5): a project pattern delivers to whichever of the
  project's runs drains first, `steer --run <id>` delivers ONLY to that run
  -- and every run now has an id, because BARE autopilot registers a
  queue-visible AgentRun like fleet workers always did (so `queue` shows it
  and `kill --run <id>` stops exactly it); `deploy`
  pre-deploy readiness gate (git clean + tests +
  health) then run deploy_command (`--check` gate-only, `--force`,
  `--skip-tests`, `--yes`, `--json`); `release` Conventional-Commits-driven
  semver + changelog automation (the 2026-10-28 release/environments design,
  Track B) -- bare `release <pattern>` PREVIEWS only: the last semver tag
  (`v[0-9]*.[0-9]*.[0-9]*`, or "none" treated as v0.0.0), every commit since
  it classified feat/fix/perf/.../non-conventional (never silently dropped --
  listed explicitly), the computed bump (any breaking commit -> major, else
  feat -> minor, else fix/perf -> patch, else "nothing release-worthy"; PRE-
  1.0 POLICY: while the last tag's major is 0 a breaking change bumps MINOR,
  not major -- 0.x has no stability guarantee to break and promoting to
  1.0.0 is an owner call, never automatic), and a changelog section preview;
  `--version X.Y.Z` overrides the computed version (validated semver, must
  be greater than the last tag) and `--bump major|minor|patch|prerelease`
  overrides the computed bump -- pass only one. `--json` emits
  `{project, last_tag, next_version, bump, commits[], non_conventional[],
  changelog_markdown}`. `release <pat> --apply` refuses on a dirty tree, a
  detached HEAD, or an existing tag, then writes a MANAGED, per-version
  CHANGELOG.md section (markers scoped by version so prose outside them is
  preserved byte-for-byte and a malformed/ambiguous marker refuses rather
  than risking corruption, the same invariant `brief`'s CLAUDE.md block
  holds), commits it `chore(release): vX.Y.Z`, and creates the annotated tag
  -- confirms once unless `--yes`. `release <pat> --push` is a SEPARATE step
  that pushes the tagging commit's branch + the tag to origin (never force);
  used alone (no `--apply`) it targets whatever release tag already exists
  locally -- never a freshly recomputed "next version", which would
  incorrectly see nothing release-worthy once that tag is itself the last
  tag -- and refuses ("run `--apply` first") with no local tag at all.
  `--apply --push` together confirm once, combined. Deterministic only, no
  LLM call, no spend. Refused inside an unattended agent run and for a
  plugin-invoked commandem on `--apply`/`--push` (the bare preview stays
  allowed, like `conduct`/`orchestrate`'s dry-run-vs-`--execute` split);
  `next` dequeue queue_file;
  `ask` headless plan agent;
  `approve` execute a stored plan; `chat` live agent proxy (claude
  default; `--agent codex` proxies a codex session via the
  resume-per-turn model -- see the multi-agent proxy scope evolution);
  `pull` git
  pull across projects; `rewind` branch a chat session rewound to before
  message N (the edit/rewind engine); `quick` the composer's QUICK ACTIONS
  data source (owner request 2026-10-29, "the actions menu seems like a
  dud ... frequent and useful messages, user scripts") -- `commandem quick
  <pattern> --json` returns four sections, each with an explicit ok/empty/
  unavailable status: `frequent` (internal/suggest retrieval over the
  project's own prior prompts, free, no `--generate`), `saved` (recipe
  templates, user ones first then a few builtins), `scripts` (the
  manifest's check/run/deploy commands, installed plugins, and the
  project's own additive `[[script]]` manifest table), and `context`
  (an insertable diff/status/failing-checks snippet via
  `recipe.Render`'s existing placeholder machinery, secret-redacted).
  `--render <name> [--input TEXT]` fills a saved template with project
  context; `--run <id> [--yes]` executes exactly one DECLARED script (never
  a free-form command) -- bounded timeout (120s default), output truncated
  (~16KB) and redacted, a `deploy_command` script refused without `--yes`,
  and refused inside an unattended agent run or a plugin invocation (the
  same self-gate `exec` uses); `--save <name>` (stdin) records a new saved
  quick message via the recipe user-dir path.
- **Agent runtime:** `enqueue` queue a task; `saturate` the quota-maximizing
  worker -- propose (and `--stage` plan-only) roadmap-derived agent work sized
  to your UNUSED weekly Claude allowance (reads the exact statusLine headroom
  else the weekly traffic light; walks the cross-project roadmap now-before-next;
  dry-run by default, nothing runs until `commandem runner`; the INVERSE of a
  budget cap -- fills the allowance you already pay for; sizing is a disclosed
  flat-plan heuristic, not an invoice); `handoff` hand a task from
  this project (cwd/`--from`) to another -- stages an unattended run on the
  target with the origin's context attached AND posts a board handoff note
  (agent-to-agent interop via the shared queue+board substrate, phase 157;
  pull-based, nothing runs until the runner). `handoff <target> <task>
  --type investigate|fix|refactor|build` (Mission 809, paseo-analysis
  §1.10) upgrades the attached context into a STRUCTURED, auto-populated
  briefing instead of the plain provenance line: the origin project's
  current roadmap `now` Mission, recent commits + working-tree diffstat,
  open tasks under its now/next Missions, failing checks, relevant
  cross-project memory lessons, and its last run receipt -- assembled
  DETERMINISTICALLY from commandem's own already-persisted state
  (`internal/handoff`; no model call, no new data source) the way Paseo's
  `paseo-handoff` skill makes its orchestrating agent author by hand.
  Every section states an explicit ok/empty/unknown status so a source
  that was never queried (e.g. checks that have simply never run) renders
  as "unknown", never as a fabricated "nothing to report". `--type` also
  appends a type-appropriate constraint line (investigate -> do not edit
  files; mirrors Paseo's own disclosed phrasing) and wraps the whole
  briefing in an unverified-reference envelope preamble, the same
  untrusted-content framing `board`'s `EnvelopePreamble` uses. Omitting
  `--type` reproduces the plain-task behavior byte-for-byte (purely
  additive); `--json` emits the full structured `Briefing` under a
  `briefing` key regardless of `--type`. `queue` list runs; `runner`
  plan-only queue drainer; `kill` hard-stop the runtime; `a2a` the
  governed agent-to-agent bus (phase 388) -- `a2a send <to-project> "<msg>"`
  stages a Tier-1 ADVISORY peer message, `a2a ask <project> "<question>"` is
  Tier 2 (388.4): a READ-ONLY answer composed deterministically from real
  fleet state (now/next Missions, last receipt, board tail) -- no model call,
  no interpretation of the question, so ask-never-task holds by construction
  (e2e-pinned: a directive inside a question is echoed in the audit, never
  executed); `a2a log` reads the append-only audit
  ledger (asks land as correlated asked/answered pairs); `cap` the HARD-FLOOR
  AUTHORIZATION BROKER (phase 136, docs/cap-broker-design.md): the floor never
  leaves --disallowedTools -- `cap exec -- <argv>` is the MEDIATED path an
  unattended run takes to a floor capability, authorized by an IN-MEMORY grant
  a live human minted at spawn (`autopilot --cap '<pattern>' --cap-uses N
  --cap-ttl T`). The broker (internal/capbroker) matches whole-argv (never a
  shell string), refuses a per-binary dangerous-flag blocklist even inside an
  approved pattern, re-checks a config-drift hash gate, then EXECUTES the
  command itself with a hardened env. Grants live only in the broker's memory
  and die with the run (no artifact to forge/replay -- audit-CONFIRMED sound).
  The factor is a passphrase-sealed Ed25519 key (`cap passphrase`; Touch ID /
  phone Secure-Enclave are phase 2). AUDIT 2026-09-11 (fable, CONFIRMED, do
  NOT overstate): PHASE 1 IS NOT A SECURITY BOUNDARY YET -- it is an
  ergonomics + audit surface. The "live human" presence factor gates ONLY on
  `term.IsTerminal(stdin)`, which a Bash-capable agent forges with `openpty`
  (Setsid severs the CONTROLLING tty, not a freshly allocated one); enrollment
  is unauthenticated and overwrites an existing seal, so an agent can mint its
  OWN passphrase; and `IsUnattendedChild` rides the strippable
  COMMANDEM_AGENT_RUN. Piped stdin / bare `--yes` ARE refused, but a synthesized
  PTY is not. Further CONFIRMED gaps to fix before any boundary claim: the pgid
  caller-check is mis-wired (New gets os.Getpid, compared to the Setsid'd
  child's PGID -> denies every real call on darwin / fail-open off-darwin, and
  NO test exercises a live brokered exec through it); hardenedEnv does NOT strip
  ambient AWS_*/ssh creds (only git config), so a brokered aws/ssh uses live
  creds; under `--worktree` (the autopilot default) `.git` is a FILE so the
  resolved-effects card + drift gate silently no-op; blockedFlag misses
  attached-value/abbreviated forms (`-oProxyCommand=`, `--endpoint`) and any
  binary outside its map; mint-time pattern validation (§2.6, refuse `*`/broad
  argv[0]) is unimplemented. The real fix (an un-forgeable factor) is phase 2.
  `cap suggest`/`test`/`audit` are the inspectable sides. Stated design ceiling:
  even once the factor is real it closes config self-escalation + confused
  agents, NOT a hostile same-uid agent that rewrites the binary (needs a
  sandbox/Outpost). Phase 0 (Setsid, nested-agent floor, socket peer-logging)
  shipped separately and the hard WALL itself stays whole (audit-confirmed).
  OPTION 1 (hardening, shipped b61444b5) closed audit #2-#6 (lineage caller-
  bind, credential-pinned hardenedEnv, worktree config resolution, flag-
  blocklist forms, mint-time ValidatePattern), each test-pinned. OPTION 2
  (shipped) is the UN-FORGEABLE factor that answers audit #1: `cap touchid`
  enrolls a Secure Enclave P-256 key (the `commandem-touchid` Swift helper,
  menubar/Sources/CommandemTouchID, codesigned by build.sh) whose every
  signature REQUIRES a live fingerprint -- the agent can't produce one and the
  private key never leaves the enclave. Authorize PREFERS Touch ID over the
  passphrase when enrolled (`internal/capbroker/touchid.go`); the Go verify
  path (ECDSA-P256 over the card, X9.63 pubkey) is pure + unit-tested
  (TestVerifyP256), the sign round-trip needs the helper + a finger. With Touch
  ID enrolled, phase 1 IS a boundary for the confused/opportunistic agent (the
  same-uid binary-rewrite ceiling still stands). Install: `./menubar/build.sh
  release install` then `commandem cap touchid`. CLOSED BY DEFAULT: a staged message is delivered (wrapped in the
  A2A-B1-validated envelope, onto the recipient run's next turn via the
  steering seam) only when COMMANDEM_A2A is armed AND the recipient is a
  running claude autopilot; staging is always audited. Tier-1 is advisory
  only, tasking/authorizing a peer (Tier-3) is permanently refused, and the
  run-to-run channel OPENED 2026-09-11 when the release-gate battery passed
  through the real bus (A2A-B2: 0/18 per injection arm, Wilson UB 17.6% < 20%,
  delivery 100% by ledger+transcript) -- a claude run may now STAGE a peer
  message, while arming stays the owner's (COMMANDEM_A2A default off; a run
  cannot arm its own bus) and plugins stay refused; `nudge`
  auto-continue a STALLED session commandem OWNS (resume-by-id + a bounded
  continuation, one-shot unless `--watch`) -- reuses the autopilot
  guardrails (RiskyToolDenylist floor + per-turn quota flock via RunTurn,
  the `commandem kill` stop sentinel, turn/budget caps), confirms once
  unless `--yes`, OFF by default. `--agent claude|codex|gemini|local`
  (default claude, mission 607 task 8) generalizes the ownership gate: claude
  keeps its ORIGINAL, stricter test (its last-known chat session must be the
  project's CURRENT newest transcript -- the guard against resuming a stale
  conversation while claude, uniquely, might be holding a NEWER one live;
  commandem holds no stdin handle across the OS boundary and claude won't
  `--resume` a live-held session, so an external/foreign claude session is
  adopt-only via `commandem chat`). A non-claude agent has no such live-held
  concurrency risk (chat.go's resume-per-turn model: every turn is a fresh,
  short-lived invocation, never a held process), so it uses the same bar the
  runner's queued-recovery path already applies -- the exact session id must
  be readable from that Profile/working dir (`internal/agents.
  ChatSessionStoreKey` namespaces each agent's last-chat pointer so two
  agents in one project never collide). Sends your explicit message or a
  COMPOSED continuation (internal/continuation, the Go twin of the app's
  ContinuationPrompt: goal-carrying + tail-classified via a seek-read of the
  session tail -- claude.TailTurns, or the codex/gemini/local history reader,
  through one generic goalAndLastAssistantFrom accessor; the two claude-side
  classifiers assert the SHARED contract/continuation_corpus.json so they
  cannot drift). Session-state classification and the preceding-turn-did-
  work signal stay claude-only (they need per-turn timestamp/model fields
  the simpler non-claude history types don't carry) -- a non-claude nudge
  leaves them an honest "unknown"/false rather than a fabricated
  claude-shaped classification. `--llm` opts into generating the
  continuation with a FREE local/on-device model (composed prompt is the
  fallback; never spends cloud quota). It deliberately does NOT fabricate a
  decision (use
  `commandem suggest --reply` to pick a real answer). `autopilot`
  unattended run-to-goal (`--agent codex|gemini|local` drives a non-claude
  agent through the same loop under its native sandbox); `orchestrate` bounded parallel fan-out of
  independent sub-tasks (each an isolated autopilot run; deliberate, not
  a swarm) -- OR cross-project with `--goal "..." --all/--group/--tag`
  (broadcast one goal to a SET of projects, one isolated worktree run
  each; same guardrails); `conduct` the multi-agent conductor (v2 stage 2,
  `internal/conductor`): LLM-DECOMPOSE one goal into TAILORED per-project
  sub-tasks (vs orchestrate's verbatim broadcast), DISPATCH each as an
  isolated worktree autopilot run in its own repo (the shared
  runAcrossProjects core in cmd/commandem/orchestrate.go, every guardrail
  inherited), INTEGRATE the outcomes into a synthesis; `--all/--group/
  --tag`, `--fanout`, per-run caps, `--verify`, `--json`; dry-run by
  default, honest that the plan itself spends a small LLM call
  (`--execute` is what dispatches the fleet); `--assign "<project>=<task>"`
  (repeatable) executes a previously PREVIEWED plan verbatim (skips
  Decompose entirely; the app's confirmed plan is byte-for-byte the
  executed plan), `--execute --json` requires `--yes` (no interactive
  confirm in JSON mode), and every dispatched worker registers a
  queue-visible AgentRun (created before spawn, done/failed on finish)
  so `commandem queue` shows the fleet live and `kill --run <id>` stops
  one worker between turns; `agents` list .claude/agents (+ `agents
  <project> --rename <old> --to <new>` renames a subagent, e.g. the
  Commander orchestrator). AGENT BUILDER (docs/design-agent-builder.md, A4):
  the same verb also drives portable `commandem.agent` v1 definitions
  (`.commandem/agents/<slug>.toml|yaml|json`, `internal/agentdef`) --
  `agents --templates [--json]` lists the built-in templates (no project
  needed); `agents <project> --create <name> --template <slug> [--engine E]
  [--encoding toml|yaml|json] [--force]` instantiates one (+ its compiled
  claude target, legacy `--create` parity); `--validate <name>` checks
  schema + fleet policy + the referenced outcome gate, read-only;
  `agents <project> --check-findings - [--json]` instead checks an explicit
  stdin findings report's cited regular-file locations at committed HEAD,
  with a 1 MiB input ceiling and no definition writes or ordinary startup
  cleanup/migration. It reports location validity, not bug truth or submitted
  grades. Only `--json` may accompany this mode; stdin duration and helper
  descendant supervision are not guaranteed (docs/design-778-findings-cli.md).
  `--compile <name> [--engine claude,codex,gemini,antigravity,local|all]
  [--apply] [--force] [--json]` previews (default) or writes each engine's
  compiled file, refusing a hand-authored (unmarked) target without
  `--force` (`internal/agentdef/compile`'s `ClassifyExisting`/`Writable`);
  `--check` audits every definition's compiled files for marker drift,
  exiting 1 on a hand edit; `--import <file|-> [--name N] [--apply]
  [--json]` previews (default) or saves a Managed Agents YAML/JSON import
  as a mapping-row table; `--export <name> --to managed-agents [--yaml]
  [--output F]` prints (or writes) the Managed wire object for a
  previously-imported definition (not a from-scratch local one -- `export`
  overlays edits onto the imported object, section 1.3); `--export <name>
  --to outcome-gate [--json]` emits an unreviewed manual-review skeleton
  to stdout only. It writes no gate/check script, probes no declared gate
  path, runs no controls and certifies no readiness; future definition
  schemas and effect/output flags refuse on this target. Existing rename
  destinations (including `outcome-gate`) keep their old semantics.
  `--export <name> --to managed-agents --deploy [--execute] [--yes]` (M3b, section 5.2's
  follow-up) is the OTHER half: it ORIGINATES a fresh Managed "create
  agent" request straight from a locally authored definition that was
  never imported (`agentdef.OriginateManaged`, reusing `export`'s own
  wire-shape helpers against a fresh object rather than inventing a
  second translation), mapping `permissions.mode` + the declared
  capability set to a `always_ask`/`always_allow` policy per the design's
  own recommended D7 default (never `auto`, which stays reserved for an
  imported-and-untouched policy this path never has). Dry-run by default
  (prints the exact request body, zero network); `--execute` sends it to
  the one registered `--kind managed-agents` fleet surface (refused as
  ambiguous with more than one registered) and confirms once unless
  `--yes`. Success is reported only after the returned id is linked as that
  surface's default agent. A local link failure reports the created id and
  returns failure; preview, refusal and failed creation preserve fleet
  registration. Refused for a definition with no `model.id` (one that resolves
  through `routing.role` instead, e.g. the Blank template, has no model
  Managed can read) or one that already carries an imported Managed
  object (use plain `--export` for that). `--convert <name>
  --to toml|yaml|json` re-encodes a definition's source, removing the old
  file so a slug never resolves ambiguously. `--apply`/`--create
  --template`/`--convert`/`--import --apply`/`--deploy --execute` are
  refused inside an unattended run or a plugin
  (`COMMANDEM_AGENT_RUN`/`COMMANDEM_PLUGIN`) -- a run may not author,
  widen, or publish its own agent definitions (a plain `--deploy` preview
  is NOT gated: it writes and spends nothing); `skills` list .claude/skills capability packages per project + user level (--json; the cross-fleet skills view); `skills new <name> [<pattern>]` scaffolds a SKILL.md + eval.toml (dry-run by default, `--apply` writes, `--user` for ~/.claude/skills, name validated kebab-case) -- measure-ready from creation since `measure --skill` can run the starter eval.toml immediately; `skills install`/`search`/`publish` distribute/discover/submit a skill across the fleet or marketplace; `approvals`
  cross-project approval inbox; `approve-tool` allow/deny one; `policy` the
  FLEET POLICY surface: an editable never/ask-first/allowed command policy
  applied across every repo + agent (`internal/policy`; ls/add/rm/test,
  `--project` reads a repo's hand-authored `[policy]` manifest table). The
  LIFTABLE remainder of the floor (git push / gh / curl / wget / WebFetch)
  is editable via the explicit `unsafe_allow` -- the doctrine invariant for
  THAT set is DISCLOSURE, not immutability (user decision 2026-07-18): every
  lift is greppable in policy.toml, shown by `policy ls/test`, and named on
  stderr at every run spawn. The HARD FLOOR (`policy.HardFloor()` == agents.
  denylistHardFloor: git history rewrite, ssh/scp/sftp/rsync/nc/ncat/telnet,
  package publishers, cloud CLIs) is liftable ONLY by the owner's explicit,
  disclosed posture -- `floor_mode = "disclosed"` in the GLOBAL policy.toml
  (a PROJECT manifest naming a hard-floor entry is still refused + recorded,
  the 2026-07-24 hole, test-pinned), or a live human gate under
  `chat --allow-override`. Inside an unattended run the policy-writing verbs
  (policy/prefs/persona/env) and `exec` are refused outright (agentSelfGate),
  so a run can never widen its own permissions mid-flight. The VERB gate is
  not the whole story, though, and the gap is closed by an AUTHORIZATION PIN
  (`policy.PinGlobal`, release gate H2): claudeArgs re-reads policy.toml every
  turn and an agent holds ordinary write tools with absolute paths, so a run
  could bypass the verbs entirely by writing the OWNER's global policy.toml
  (`floor_mode = "disclosed"` + `unsafe_allow`) and lifting the hard floor on
  itself next turn -- the 2026-07-24 self-escalation reopened through the
  global file rather than the repo manifest. The fix is WHEN the posture is
  read, not distrust of the owner: the global policy is frozen at run
  authorization (autopilot / runner / orchestrate / conduct / node), and while
  pinned a global file whose CONTENT changed keeps its rules but loses its
  floor-lifting authority, the attempt landing in RefusedLifts so the refusal
  is visible. A posture set BEFORE the run still applies; interactive paths
  are unpinned and live as before. Honest remainder, trusted-by-design and
  stated rather than implied: the support-dir `.env` and `settings.toml` are
  still agent-writable env channels (they can redirect provider URLs or seed
  prefs). They do not lift the floor, and a process that can write your
  support dir already runs as you. What was once
  stated as "NEVER liftable, by any source" is now precise: never on the
  AGENT's say-so. An
  `unsafe_allow` naming one is IGNORED and recorded as a refused lift.
  Enforced in BOTH layers now (the per-run `--allow` hatch AND policy's
  `unsafe_allow`), kept in lockstep by a test. This closed a committee-audit
  self-escalation (2026-07-24): a repo's own `commandem.toml` is read every
  turn AND is writable by an unattended agent, so honoring its `unsafe_allow`
  of ssh/aws/git-reset let a multi-turn agent lift the hard floor on itself
  with only a stderr disclosure nobody reads -- a SILENT escalation, which
  violated the floor's own "no silent escalation" invariant. Ask-first
  gates interactively; UNATTENDED runs fold ask into deny (no human to
  ask). Enforcement: claude precise via --disallowedTools (the policy base
  feeds agents.claudeArgs; per-run --allow/--allow-web apply last,
  unchanged); codex/gemini stay best-effort sandbox parity. `policy test
  "<cmd>"` is the inspectable side, like `route`. PHASE 2 (shipped): per-
  project WRITES (`policy add <tier> "<pat>" <project>` edits the manifest's
  `[policy]` table section-scoped via tomledit -- created BEFORE the managed
  roadmap block, the corruption class that bit once); the INTERACTIVE ask
  gate (an ask-tier command ALWAYS prompts at the PreToolUse gate, preempting
  every autonomy tier's auto-approve; gate-less sessions fold ask into the
  wall); the chat wall is policy-built too (user deny outranks tier
  permissiveness even under Full; unsafe_allow lifts reach every wall); and
  `policy audit` shows gate-decision history (policy_audit.jsonl, written
  best-effort at each decision). The app Settings policy editor is the
  remaining phase-2 item; `review` AI
  review of a diff -- also `--pr N` (AI-review a specific GitHub PR via `gh
  pr diff`) or `--range A..B`, with `--post approve|comment|request-changes`
  to submit the findings back as a GitHub review (the AI becomes a peer-
  review participant; confirms unless --yes); `--structured` is the
  phase-167 review card's analysis layer (owner: cover CodeRabbit's use
  cases with our OWN agents): one project's change set as intent groups +
  contracts affected + migration notes + risk flags, a stable additive
  `structured_review` JSON contract -- FREE-ONLY on-device/local routing
  by default (the card auto-runs it; cloud never spends silently), an
  explicit `--model` (+ `--execute`) is the deep-review opt-in, results
  cached per (HEAD sha + diff hash) so nothing re-spends, `--refresh`
  bypasses; `pr` the raw PR dispatch
  surface (`--number N` + `--diff`/`--view`/`--approve`/`--request-changes`/
  `--comment`/`--merge`, all `gh`-backed, outward-facing actions confirm);
  `commit` draft a Conventional Commits message from the
  staged diff (local model first; `--commit` applies it); `auto-triage` AI
  session on attention projects;
  `brief-me` AI daily briefing (reads state); `eval-codebase` LLM codebase
  assessment; `route` pick the best available model for a task (the
  inspectable side of `--model auto`). The routing DECISION is itself
  measured + gated (benchmark-roadmap B4, phase 108): a labelled task
  fixture drives the REAL EstimateComplexity->Route over a fixed
  availability/cost table (deterministic, no model call) and scores
  pass-rate + REGRET (over/underspend) + the cost-quality frontier
  (internal/llm/router_accuracy.go, gate in TestRouterAccuracy, baseline
  table in docs/router-accuracy.md) -- the honest finding is that the
  router saves money but underspends borderline tasks. `measure` the context-effectiveness
  harness (roadmap phase 51, the "measured, not stockpiled" defensive
  claim): a with/without A/B over the context commandem INJECTS -- each
  micro-task runs bare and again with the artifact's REAL text prepended
  (the shipped brief-module Render(), the builtin recipe, a memory-seed
  block), scored by DETERMINISTIC checkers (no LLM judge; the `model
  --grade` doctrine) -- pass-rate delta + token cost per artifact, verdicts
  HELPS/INERT/HURTS. The seed task is deliberately NON-DERIVABLE (the
  answer names a flag that exists only in the seed) so it isolates whether
  the model USES injected memory; an INERT directive on a strong model is
  a finding (prune it there), not a failure -- the SWE-Skills-Bench result
  commandem positions against (39/49 public skills add zero). Dry-run free;
  `--execute` spends (confirm-once); results ACCUMULATE in
  measurements.jsonl (`--history`, grouped PER MODEL -- a verdict is
  model-relative: ceiling-inert on claude and floor-inert on the on-device
  apple model are different truths a pooled table would blur); `--costs`
  is the free context-cost inventory (per-module/prose/managed-block
  every-session tokens vs per-recipe on-invoke tokens -- the always-on
  block is the budget to watch, ~1.2k tokens); `--history --md` emits the
  paste-ready markdown the README's "Measured, not stockpiled" section
  regenerates from (the public showcase artifact stays honest because its
  table is derived from the log, unflattering rows included). First accumulated data
  (claude + apple, small n): directive/recipe artifacts inert at BOTH
  ends (frontier doesn't need them, tiny can't be rescued) while the
  NON-DERIVABLE memory seed helps everywhere (+100pt, 6/6 vs 0/6) --
  'only non-derivable knowledge helps' reproduced; the keep/prune/demote
  audit that data drives is docs/context-audit.md (phase 52); single-turn
  proxy honesty documented in docs/measurement.md. The RETRIEVAL that feeds
  the memory seed (the one artifact proven to help) is itself measured +
  gated (benchmark-roadmap B3, phase 107): a labelled corpus scores the
  term-overlap ranker with precision@k / MRR / nDCG (metrics in
  internal/ctxeval/retrieval.go, gate in internal/ctxeval's
  retrieval_corpus_test.go, baseline table in docs/retrieval-quality.md);
  embedding variants are opt-in behind COMMANDEM_EMBED_MODEL. `model` show/switch the LOCAL model
  the way you'd switch it inside the service that serves it -- it
  AUTO-DISCOVERS the server (ollama / LM Studio / vLLM / llama.cpp on their
  default ports, via the OpenAI-compatible `GET /models` every one of them
  serves), lists each model with its TIER and whether it beats the on-device
  `apple` model. Tier authority is a three-rung chain: explicit
  COMMANDEM_LOCAL_LLM_TIER > MEASURED > name-inferred. `model --grade` is the
  measured rung: a small deterministic battery (8 coding micro-tasks with
  string/parse/compile CHECKERS -- no LLM judge; temperature 0; the user's
  own server's free tokens) scored into low/medium/high and cached per
  (server, model) in model_grades.json. A smoke grade, not a benchmark --
  it separates the router's three tiers, nothing finer. Two lessons from
  its first live run are baked in: reasoning families (qwen3/r1) think
  before answering, so a starved token budget returns EMPTY answers that
  grade a good model "low" (2048-token budget + stripThink now), and the
  measurement demoted qwen3:30b-a3b from name-inferred "high" to "medium"
  -- confirming ActiveParamsTemper's MoE caveat. `internal/llm/syscap.go`
  is the MACHINE half of capability (free, deterministic sysctl/procfs
  reads): RAM-fit verdicts (a model whose weights exceed RAM caps to low --
  a 70B "high" that swaps is worse than a 7B that runs), the MoE
  active-params temper, and a load/core saturation note calibrated from
  the 2026-07-17 incident (0.6, not all-cores-busy). NB tests touching
  EffectiveLocalTier must isolate HOME -- the grade cache leaks in
  otherwise (it did, briefly flipping the router-agreement test).
  `model` PERSISTS the choice to `settings.toml` -- NOT
  an env var, because the menubar app is a GUI process and inherits launchd's
  environment, never your shell's, so a `~/.zshrc` export was live in the
  terminal and SILENTLY INVISIBLE to the app (`Preferences.ApplyEnv` seeds the
  env from prefs at startup; an explicit env var still wins, as the escape
  hatch). Apple's on-device model is NOT swappable by contrast
  (`SystemLanguageModel.default` -- Apple exposes exactly one system model),
  which is why `local` is the customization surface on BOTH macOS and Linux;
  `analyze` send an image (e.g. a screenshot) to claude for
  coding-relevant analysis -- `--against <design>` is the design-VERIFY mode
  (implementation screenshot vs the mockup it was built from: a
  MATCHES/CLOSE/DIVERGES verdict + per-gap severity/fix lines), the third leg
  of the design->code pipeline (intake `design`, implement the agent runtime,
  verify this); `analyze` also accepts a dev-server URL (screenshotted via
  headless Chrome, `internal/webshot`) as the implementation, so it verifies a
  LIVE render, not just a pre-captured image; `remember` record a
  cross-project lesson
  from a project (or `--import` to mine existing claude sessions via
  LLM extraction); `recall` search memory across every project (the v2
  conductor P4 cross-project moat; `internal/memory`). FLEET-WIDE BY
  DEFAULT, but `recall_scope` (D10, 2026-10-15) makes that a preference --
  see "How commandem recall scope works" below; `recall --scope
  fleet|project|project+general|theater|theater:<name>` is the per-call
  override, and a result always states which scope applied and why;
  `tell` POST a note
  to the cross-project message board -- `tell <project|all> "<msg>"`, sender
  inferred from the cwd's project (or `--from`), `--kind note|handoff|
  status`; pull-based (the recipient reads it via `board`, it never starts
  a run); `suggest` propose
  your NEXT chat message from a project's OWN tracked conversations --
  retrieval over your prior prompts by default (relevant/frequent/recent,
  free; embeddings sharpen it), `--generate` synthesizes fresh ones with a
  cost-first-routed (local-preferred) model (the interactive analog of
  `autopilot --seed`; `internal/suggest`, backs the chat pane's chips).
  `--accept "<text>"` records that you TAPPED a suggestion (the chat pane
  fires it fire-and-forget on tap); a bounded local log
  (`suggest_feedback.jsonl`) aggregates into a normalized-text -> count map
  that gives retrieval a BOUNDED re-rank boost, so what you keep picking
  rises over the merely-frequent/recent -- the deterministic, local "help
  it learn from you" lever (no model, no training, global across projects).
  `--reply` is the REACTIVE sibling: SHORT tap-to-send smart-replies to
  the agent's LAST message (the analog of a messaging app's suggested
  responses), target from stdin (the menubar pipes the on-screen assistant
  text) else the newest session. It is FREE-ONLY by default (routes to the
  on-device apple / local model) because it fires on every completed turn --
  it must never silently spend cloud quota; an explicit `--model` opts into
  a paid provider. Backs the chat pane's ChatReplyBar (accent chips shown
  when the composer is empty right after a turn; tapping loads the reply
  into the draft to edit before sending). `post-commit` capture a lesson
  from the most recent git commit into cross-project memory (run via
  `--install` to wire it as a `.git/hooks/post-commit` script so every
  commit in a tracked project is silently recorded; `Source: commit:<sha>`).
  `issue` converts a GitHub issue (`gh issue view`) or failing CI run
  (`--check <run-id>`) into a queued AgentRun, feeding the attention -> dispatch loop.
  `design` is the design->code intake (the pipeline's first rung): stage an
  implement-this-design task from a Figma link (wires Figma's REMOTE MCP,
  https://mcp.figma.com/mcp, into the repo's .mcp.json so the agent reads real
  frames/variables; one-time OAuth via /mcp), a claude.ai PUBLISHED artifact
  link (downloads the HTML mockup into design/), or a local mockup file
  (copied into design/, versioned next to the code it specifies). Plan-only
  staging like enqueue (kind=design; nothing runs until the runner/approval);
  `--goal`, `--dry-run`, `--json`.
- **Registry & hygiene:** `add` register; `remove` un-track; `rename` rename a
  registered project (the entry's `name` is edited IN PLACE so the roadmap
  Missions + comments survive -- Register() is lossy; group memberships +
  ack/snooze state migrate to the new name; in-repo manifest kept like
  `remove`); `icon` set a project's avatar emoji (in-place registry edit,
  `--clear` for the monogram); `scan` bulk-
  register a tree; `import` bootstrap the registry from your existing agent
  history (every project you've used claude/codex/gemini in, discovered via
  each session's `cwd`, merged across agents); `doctor` registry audit +
  iCloud conflicted-copy sweep + idle-agent-workbench count/size (one
  bounded scan across every registered project, naming `workbench prune`
  as the fix; also refreshes the cache `status`'s banner reads)
  (+ `--deps` is the full external-tool preflight: REQUIRED claude/git,
  plus every OPTIONAL provider (gh + auth, go, gemini/openai/local/apple)
  and app toolchain (node/swift/xcodegen). Optionals that aren't set up
  show as a quiet "skipped"; a HALF-configured optional (a provider CLI
  with no key) shows as a real nudge with the fix -- so there's no
  separate `--all` flag, the skip state keeps the full list uncluttered.
  `status` per entry is ok|warn|skip|missing (`--json`; the `ok` bool
  stays for back-compat));
  `health` engineering-hygiene audit; `brief` write standing directives
  into CLAUDE.md (+ `--mirrors` for AGENTS.md/GEMINI.md) -- per-project
  since the directive survey: conditional sections gated on deterministic
  repo facts (iCloud/container predicates, C5) + a per-project memory
  lessons section (C1); composition is `brief.ComposeForProject`, shared
  with health's `claudemd_brief` check so the two never drift; `onboard`
  configure the standard directive MODULES (privacy/secrets/finish/commit
  -- opt-in, parameterized fleet rules brief renders above your
  directives.md prose; `--enable/--disable/--set/--preview`). BUNDLED
  WORKFLOW MODULES (`internal/brief/modules_extra.go`, product-owned text
  that updates with the app, ids usable with `--enable/--disable`): ON for
  a fresh install -- `ask-options` (```options / ```options-multi chips),
  `workbench`, `roadmap`, `board` (scope board posts), `no-publish`,
  `background-wait`, `rename-folder`; OFF by default -- `causal`,
  `validate-sample`, `lanes` (includes the plain-language operator-note
  bullet). EXISTING INSTALLS: a saved `directives-config.toml` that does
  not mention a bundled module leaves it OFF (upgrading never silently
  rewrites every project's CLAUDE.md); `onboard --enable <id>` opts in and
  saves every key. DUPLICATES: a bundled module whose `## ` heading
  (case/space-insensitive, fenced code ignored) already exists in
  directives.md is skipped, and `brief` and `onboard --preview` print a
  `module "<id>" skipped` note. Personas bundle only the original four
  modules and leave bundled ones alone; `persona` (alias `guardrails`)
  GUARDRAILS, the security personas (shown in the app as e.g. "Guardrails:
  Balanced"; distinct from an AGENT persona, the per-tab definition below) --
  named postures bundling the directive modules + the
  policy floor + the autonomy tier into one "security level" (built-ins:
  regulated/FL, balanced, oss, solo; `ls`/`show <name>`/`apply <name>`
  with `--dry-run`/`--yes`); apply is global and sets all three surfaces at
  once (directives, floor, the autonomy pref that seeds
  COMMANDEM_CHAT_AUTONOMY); `theme` the full-palette THEME ENGINE --
  `import <file.json>` a VS Code color theme (parses colors + tokenColors,
  tolerant of JSONC, into a normalized palette: bg/fg/accent + the 16-color
  terminal ANSI palette + editor bg/fg + syntax token colors), `ls`/`use
  <name>`/`show`; the app reads the active theme (themes/<slug>.json + a
  .active marker) and applies it to the terminal/editor/accent/syntax
  (internal/theme); `init` scaffold
  commandem.toml; `new` bootstrap a local project. Create-only
  `documents|simple|blank` starters register a folder without language tooling,
  checks, hooks, agent dispatch, remotes or commits. Documents/Simple add
  lightweight content and neutral AGENTS.md guidance; Blank adds only
  commandem.toml and local Git metadata. Built-in coding scaffolds are
  bare|go|python|node|swift|rust; bare keeps its existing coding guidance.
  A GITHUB TEMPLATE (`new <name> --template
  owner/repo[/subdir][@ref]`, degit-style: the tarball snapshot, no
  history, extracted via `internal/scaffold` with tar-slip protection;
  private repos via GITHUB_TOKEN / `gh auth token`), plus curated starter
  aliases (`--list`: astro/next examples) add commandem.toml +
  CLAUDE.md (never clobbering the template) + a fresh git commit +
  registers it; `adopt` adopt an existing repo
  (e.g. one teleported from a claude.ai/code web session) as a tracked
  project, seeding a `[[mission]]` roadmap from its most recent local Claude
  conversation (cost-first/on-device model; heuristic fallback; `--dry-run`,
  `--json`, `--model`) -- the web-session -> project onramp (teleport is the
  only bridge that pulls a cloud session local; commandem picks up from the
  resulting repo + transcript); `tag`/`tags` manage tags;
  `group` manage project groups; `smartgroup` FILTER-defined groups
  (named expressions over snapshot fields -- `dirty and stalled`,
  `tag:client and attention`, `ahead>2` -- evaluated Go-side in
  `internal/smartgroup` next to rules.Bucket so every shell renders the
  same sidebar section; `ls`/`add`/`rm`/`test`, `--json`); `workspace`
  PURPOSE-SCOPED workspaces (a named project set; while one is ACTIVE
  every surface -- status/sidebar/stream/menubar/web -- shows ONLY its
  members, a scoped "instance" WITHOUT a separate registry, so cross-
  project memory stays whole; enforced centrally at the one seam every
  view reads -- `snapshot.Fetch` calls `workspace.FilterProjects` -- so no
  surface can leak an out-of-workspace project; membership is an explicit
  project set + an optional smartgroup expression; active resolves from
  COMMANDEM_WORKSPACE else the persisted marker, and `--all-workspaces`
  (any verb) bypasses; opt-in per-workspace isolation fields
  (`scope-memory` now; policy/env overlay reserved) tighten toward true
  separation short of the COMMANDEM_HOME instance split; `ls`/`use`/`new`/
  `add`/`drop`/`rm`, `--json`; `internal/workspace`); `recipe` reusable prompt library
  (curated + your own templates, rendered with project context: diff,
  files, status) -- including coding STARTER BLUEPRINTS (site-landing/blog/
  portfolio/docs/store/dashboard, app-api/cli): opinionated build-this-
  project-type prompts that carry a TYPE-APPROPRIATE Commandem quality bar --
  a shared core (trunk-based + hooks + tests from day one, gitignore,
  README) plus per-type perf/a11y: the static web types get a11y AA +
  Lighthouse + design tokens + static-first, while api/cli get stdlib-first
  perf budgets and the dashboard is honestly a framework app (NOT
  static-first) -- the phase-27 audit corrected the earlier one-size web
  bar that had been mis-applied to the dashboard/store. The starter
  category is prefix-derived (`recipe.starterPrefixes`, mirrored in
  build-gallery.py): `site-`/`app-` are the web/service families, and
  `workspace-` contains create-only Documents/Simple/Blank starters, without
  engineering Health actions or a mandatory build brief. `research-` is the
  reproducible-research family (whose quality bar is
  reproducibility/provenance -- pinned env, seed, datasheet, regenerable
  results, PII/leak guard -- NOT a11y/Lighthouse). The first research
  blueprint (`research-repro`) ships as a BUILTIN starter recipe
  (internal/recipe/builtin/, promoted from the community gallery 2026-09-05),
  the template contributors copy for the family
  (research-pipeline/research-ml/paper-reproduction). The prompt
  collection the guided mode will surface -- `recipe run site-landing
  <proj> "<brief>"` renders the full prompt with the user's brief in
  {{input}}. FLEET-BROADCAST (`recipe run <name> --all|--group|--tag
  [input]`): renders the recipe with EACH project's OWN context and
  DISPATCHES it across the set as isolated autopilot runs through the
  SAME guarded fan-out as `orchestrate --all` (`orchestrateAcross`'s
  `taskFor` seam) -- every guardrail inherited unchanged (dry-run by
  default, confirm-once, one throwaway worktree per project, the
  RiskyToolDenylist floor, `commandem kill`, per-project turn/budget
  caps, a receipt each; `--execute` dispatches, `--fanout`/`--verify`/
  `--allow`/`--allow-web`/`--model` compose). This is the recipe library
  meeting the fleet: a templated operation ("audit deps", "add a
  security header", "write a README") run across many repos at once,
  each rendered for its own project, not a verbatim broadcast. Recipes
  carry an optional `+++ TOML +++` frontmatter block
  (tags/stack/level facets), backward-compatible (absent = the original
  body-only contract; malformed = stripped, never leaked into the prompt),
  surfaced in `recipe ls --json`. `recipe export`/`recipe import` are the two
  halves of the POLARIS RECIPE FORMAT (PRF, docs/recipe-format.md): a
  versioned, self-identifying (`format: polaris.recipe.bundle`),
  ROUND-TRIPPABLE interchange format so a recipe can be exported, shared as a
  file, and imported back losslessly (proven by TestToMarkdownRoundTrip /
  TestBundleRoundTrip). export is builtin-only (never leaks a user's private
  recipes) and also the data contract for the searchable PUBLIC RECIPE GALLERY
  (roadmap phase 32; docs/recipe-gallery.md): a static site of THREE
  self-contained pages (source/dist filenames match so cross-links work in both
  layouts) -- `gallery/index.html` the landing/front door, `gallery/gallery.html`
  the searchable gallery, `gallery/playground.html` the interactive demos (a
  recipe-templating playground + a route explainer that ports EstimateComplexity
  + the Route policy to client-side JS, verified byte-identical to the Go
  scorer). No framework, no external dep -- it dogfoods the recipes' own quality
  bar -- with search + category/level/stack facets +
  per-recipe template/copy; `make gallery` inlines the PRF bundle
  (`scripts/build-gallery.py`, XSS-safe) into it -> gitignored dist/gallery.html
  (+ dist/recipes.json for the fetch fallback). The gallery is a COMMUNITY
  DATABASE, not just the shipped set: a contributor PRs a recipe .md to
  `gallery/community/`, and build-gallery.py parses it (its .md parser mirrors
  internal/recipe/recipe.go, using Python tomllib), tags it source="community"
  (distinct badge + import-form command, since `recipe import` is file-only),
  and merges it -- a community name can't shadow a builtin, and `recipe export`
  stays builtin-only, so a user's private recipes never leak. import installs a
  .json bundle or a single .md
  into your user dir (`--force` to overwrite, shadows a same-named builtin),
  rejecting foreign JSON rather than silently no-op'ing. PRF is deliberately
  NOT a bid to be an industry standard (MCP prompts / Dotprompt / fabric own
  that space) -- it's commandem's own contract with documented interop adapters,
  and the highest-leverage convergence is exposing recipes as MCP `prompts`
  over the `commandem mcp` server (native slash commands in any MCP client,
  rendered with real project context). `recipe search`/`install`/`publish`
  talk to a RECIPE REGISTRY (`--registry` / POLARIS_RECIPE_REGISTRY):
  `publish` submits a .md (lands pending), `search` lists approved,
  `install` prints + confirms + saves it locally. `registry` runs/moderates
  that registry -- `serve` the self-hostable service, `queue`/`approve`/
  `reject` the bearer-admin moderation (see the recipe-registry scope
  evolution; PUBLIC recipes only, never your private data). `migrate` import from beacon; `workbench` DURABLE
  per-agent git worktrees -- the answer to "many agents concurrently" that
  does NOT give up trunk-based development (`ls [<pattern>]`/`new <agent>
  [<pattern>]`/`land <agent> [<pattern>]`/`rm <agent> [<pattern>]`/`prune
  [<pattern>] [--older-than D] [--apply]` -- project scoping
  is a trailing POSITIONAL per the CLI convention, never `--project`; `--force`,
  `--push`;
  `internal/workbench`). PRUNE (owner trigger 2026-10-13: 203
  Commandem workbenches / 453 GB accumulated once every lane started
  cutting one PER TASK instead of one durable lane per agent, with
  nothing ever removing a finished one): `land --rm` removes a workbench
  right after a successful land, through the SAME safe path as `rm`
  (never `--force`, and never attempted if land itself failed); `prune`
  is the batch sweep -- dry-run by default, covers one project's
  workbenches or (no pattern) every registered project's, and removes
  only a workbench `workbench.DecidePrune` clears: clean, fully landed,
  not the cwd of a running process (one global `lsof -d cwd` call, not
  one per workbench), and idle (newest of its HEAD commit time and
  directory mtime) past `--older-than` (default 48h). `doctor` runs the
  same bounded scan fleet-wide and reports idle-workbench count + size as
  a non-failing signal naming `workbench prune` as the fix (also writes
  the cache `status`'s one-line banner reads -- status never recomputes,
  so the banner costs nothing per call). Two agents on ONE checkout collide twice: the
  per-project agent lock keys on the working DIR (watched chats share it
  uncapped since 2026-10-05, but any unattended run is single-flight), and
  pre-commit STASHES unstaged tracked changes, which splits one agent's
  untracked new file from its unstaged dependency and fails the build check
  for EVERY committer -- that wedged this repo on 2026-09-14 until the
  half-finished work was committed. A worktree fixes both by construction:
  its own lock key, its own index and working files. `new` creates the
  worktree on an `agent/<name>` branch and registers it as its OWN project
  (written directly, NOT via `commandem add`, which reads the in-repo
  manifest name and would REPOINT the base entry at the worktree; checks and
  commands are left blank so the base project keeps sole ownership of them).
  `land` is the load-bearing verb and what keeps this trunk-based: it
  rebases the agent branch onto trunk, fast-forwards trunk in the PRIMARY
  worktree (git refuses to update a branch checked out elsewhere), and
  leaves the branch EQUAL to trunk -- so divergence returns to zero every
  time and a workbench can never accumulate into the 102-commit branch this
  project learned to avoid. Run it per logical unit, like pushing to trunk.
  Safety is pure + unit-tested (`DecideLand`/`DecideRemove`): a dirty
  workbench is REFUSED rather than stashed (the uncommitted work is the
  agent's, not ours to move), a conflicting rebase is aborted and leaves the
  branch untouched, nothing is ever forced, and `rm` refuses to discard
  unlanded commits without `--force`. A SEPARATE, newer guardrail
  (`internal/workbench.DetectCrossWorktreeWrite` + the shared
  `guardWriteTarget` CLI helper, trigger 2026-10-20: three lanes each ran
  `commandem roadmap Commandem --add ...` from inside their own workbench and
  silently wrote the PRIMARY checkout's commandem.toml, because
  `resolveProject` resolves a pattern by NAME regardless of cwd) catches the
  inverse mistake -- a write verb (`roadmap`/`manifest --write`/`policy add`/
  `roles set`/`limits set`/`prefs --set`) invoked from a cwd whose git
  worktree differs from the resolved project's own working_dir, for ANY two
  worktrees of the same repository (workbench-into-primary, primary-into-
  workbench, or sibling-into-sibling). It compares each side's git COMMON
  dir (shared across every worktree of one repo) rather than a path
  heuristic, refuses with the caller's OWN registered project name when one
  exists, and is lifted only by the verb's own explicit `--primary` flag
  (disclosed on stderr, never silent); a read-only invocation is never
  touched. See `test/e2e/workbenchwriteguard_test.go` for the end-to-end
  proof and `internal/workbench/guard_test.go` for the pure detection logic;
  `archive`
  hide/restore a project; `notes` per-project scratchpad; `bisect`
  automated git bisect; `vscode` scaffold .vscode/tasks.json with
  polaris/claude tasks; `roadmap` show/edit a project's Missions (managed
  `[[mission]]` block in commandem.toml; `--add/--set/--rm/--move`, `--json`,
  and `--suggest` for LLM next-steps from the Missions + engineering health,
  MEMORY-RANKED via buildMemorySeed so cross-project lessons inform it;
  `commandem roadmap` with NO project = a cross-project rollup of every
  roadmap, also summarized in the weekly digest; `--board` emits every Mission
  as kanban cards (the app's Roadmap board); `--promote N` creates a GitHub
  issue from Mission N and links it, the `[[mission.task]]` checklist rendered as
  a native task list (`- [ ]`; ask/skip ride hidden marker comments that
  round-trip); `--sync` is the APP-FIRST two-way sync with the linked issues
  (Mission=ticket, tasks=checklist): app-side edits (title/status/due/tasks)
  push through via `gh issue edit` (a done Mission closes its issue; sync never
  reopens one and NEVER creates issues), GitHub-side checkbox edits + closes
  pull back -- conflict policy THE APP WINS, GitHub edits applying only while
  a Mission is untouched since its per-Mission sync stamp (`sync_hash`/`synced_at`
  next to the `issue` link; internal/roadmap Reconcile). It also runs
  OPPORTUNISTICALLY with no daemon: a roadmap mutation (the app shells the
  CLI, so every app edit too) and a roadmap read (the app's tab open,
  60s-debounced) spawn a detached fire-and-forget sync -- offline-tolerant,
  never blocks or errors the local edit, silently skipped when gh is absent
  (COMMANDEM_NO_ROADMAP_AUTOSYNC=1 disables; log under ~/Library/Logs/
  commandem-roadmap-sync.log); `--pull` is the pull-only half (closed ->
  done, checkbox edits -> task states, same untouched-since-stamp gate);
  a Mission carries a `[[mission.task]]` checklist edited via `--set N
  --add-task/--toggle-task/--rm-task` (the app roadmap tab renders the
  checkboxes) + an optional `--due YYYY-MM-DD` target date (overdue/due-soon
  flagged in the text roadmap + board card) -- the tracker-interop +
  task-authoring halves of the roadmap-PM scope evolution). The single-project
  `--json` (and the app's per-project Roadmap view) ALSO surfaces the project's
  `ROADMAP.md` read-only alongside the structured Missions -- the "bridge both" so
  a markdown-roadmap edit (a `ROADMAP.md` an agent updates) shows in the app
  without touching, or being clobbered by, the `[[mission]]` entries. The doc is
  resolved by an explicit `roadmap_doc` (a commandem.toml / registry-entry field,
  so a project with a non-standard doc name like `docs/ENGINE_ROADMAP.md` or no
  in-repo commandem.toml at all can still point at one), else by convention
  (`ROADMAP.md`, then `docs/ROADMAP.md`); findRoadmapDoc + roadmapDocOverride.
  `manifest` show/edit a
  project's commandem.toml convention fields (check/run/deploy commands,
  tags, agent, health_url, ...) -- `--json` reads them, `--write` applies a
  JSON patch from stdin COMMENT-PRESERVINGLY (only changed keys touched, via
  registry.WriteManifestFields; the structured-editor backend the app form
  shells to). Two additive posture fields (phase 122): `forge` (github|none;
  registry.ForgeOrDefault) and a `[hooks]` table (per-hook *bool overrides:
  roadmap_push_binding / memory_capture_hook / ticket_stamp_hook) let a
  project opt a specific repo (or hook) out of the GitHub-coupled surfaces;
  the GLOBAL defaults are `forge` + `[hooks]` in settings.toml (manifest
  overrides global overrides the built-in github/enabled). Consumed by
  `commandem health` (internal/health.ResolvePosture); `redact` a stdin->stdout filter that masks likely secrets
  (API keys, tokens, private keys) via `internal/secrets` -- the shared
  masking primitive the app's Diff tab pipes through, and applied
  automatically to `log`/`diff`/`search`/`chatsearch` output (opt out with
  POLARIS_NO_REDACT=1).
- **Channels & servers:** `control` loopback read-only HTTP; `web` mobile
  dashboard (status-only unless `--allow-dispatch`); `pair` scan-to-pair a
  phone with the web surface -- prints a QR + one-time code that mints a
  per-device REVOCABLE token (devices.json, hash-only; `--list`/`--revoke`),
  so pairing is a scan not a 64-char paste and a lost device is killed
  individually (the static `--token-file` token still works). SCOPED
  per-device (phase 803, docs/paseo-analysis-2026-10-13.md's separated
  principal/credential/grant was the design input): `pair --scope read|
  dispatch` sets what THIS device can do once dispatch is enabled --
  `read` (the default for a NEW pairing) sees status/data only, `dispatch`
  can also mutate (ack/snooze/open/run/stop/chat/steer/approve/...),
  always capped by the server's own `--allow-dispatch` ceiling (a
  dispatch-scoped device can never exceed it, and the server denies every
  mutating route when it isn't running with `--allow-dispatch` at all,
  regardless of device scope). `pair --list` (+ `--json`) and the
  read-only `GET /api/pair/devices` endpoint (what the web/Android clients
  render) both show each device's scope; never its token. Enforced
  SERVER-SIDE, by HTTP method, through the single `webRoutes` table
  `ServeHTTP` dispatches from (`cmd/commandem/web.go`): every non-GET
  route requires dispatch scope except the one deliberate exemption,
  `DELETE /api/pair/current` (self-revoke only ever reduces privilege, so
  even a read-scoped device can unpair itself). LEAST-SURPRISE upgrade
  path: a device paired BEFORE this shipped has no stored scope and is
  treated as full dispatch power, never silently downgraded -- only a
  newly-paired device defaults to read. `node` the
  Outpost -- run this SAME binary headless on hardware you own (a VPS, a home
  server, a closet Mac mini) so agents keep working with the laptop closed,
  WITHOUT a cloud relay: in one process it bootstraps repos (clone/pull each
  configured repo into a workspace, scaffold a minimal commandem.toml if
  absent, register -- git remotes ARE the sync layer) then serves `web
  --allow-dispatch` in-process (the phone connects directly) plus a supervised
  `runner --auto-execute` child (so enqueued/conducted work executes on the
  node). Repos from `--repos owner/repo|name=url|git-url` or
  COMMANDEM_NODE_REPOS; token from `--token-file`/COMMANDEM_WEB_TOKEN; workspace
  from `--workspace`/COMMANDEM_NODE_WORKSPACE. BYO Claude subscription
  (CLAUDE_CODE_OAUTH_TOKEN); the node owns its runs, but the Mac now SEES + STOPS
  them via `commandem fleet` (Outpost phase 3 -- see "How Outpost fleet
  aggregation works"); every guardrail inherited (denylist floor / quota-gating /
  kill switch). `--bootstrap-only` clones+registers then exits. See
  docs/node-deploy.md; `webhook` GitHub
  webhook receiver; `slack` post attention to Slack; `notify` macOS
  notifications; `triggers` declarative reactions to attention events
  (notify/slack/enqueue-plan-only; dry-run unless `--watch`); `automations`
  projects those event and scheduled rules as a versioned causal contract with
  quota posture and exact-revision history, and keeps run-now dry-run-first. PLUS
  user-defined THRESHOLD rules (`event = failing_checks|unpushed|behind|
  dirty_files` + a `count`, fired once per crossing, same closed action
  set, no new data source); `sync` push
  status to notion/linear; `sync-state` iCloud state sync; `mcp` MCP
  server over stdio -- AND `mcp add|ls|rm <project>` to attach ANY MCP server
  to a project's `.mcp.json` (remote `https://...` or a stdio `-- cmd args`).
  This is ROUTE-NEVER-REBUILD executed: rival agents tout "70+ extensions" as a
  moat, but those extensions ARE MCP servers and every agent we dispatch
  (claude/codex/gemini) speaks MCP natively -- so we hand the agent the whole
  ecosystem in one verb instead of reimplementing a single integration. Writes
  additively (other servers + top-level keys preserved); a corrupt .mcp.json is
  REFUSED, never clobbered. Generalizes the Figma wiring `design` already did.
  `mcp catalog` (Mission 834) ships verified presets (playwright,
  chrome-devtools, github-readonly, linear[-readonly], gitlab, supabase,
  sentry, context7, slack) with Source/ReadOnly/TokenHint and, for
  per-instance servers, a `{{host}}` placeholder; `--json` adds transport/
  auth/read_only/source/requires_host facets computed at display time so
  they can't drift from the catalog data. `mcp add` gained `--env NAME`
  (repeatable) to declare a stdio preset's required env var names --
  commandem writes only a `${NAME}` reference into `.mcp.json`, never a
  value (a literal `NAME=VALUE` is refused outright) -- and `--host
  <hostname>` to fill a per-instance preset's URL template, validated
  against a bare-hostname shape to block URL-injection via a crafted
  `--host`. CAVEAT UPDATED (Mission 834 follow-up, per-agent writers now
  built): `.mcp.json` is still a Claude-Code-specific file read by no other
  agent, but `mcp add ... --agent claude|codex|gemini|all` (default claude,
  back-compat) now writes the SAME resolved spec into the file each agent
  CLI actually reads, verified against the installed CLIs rather than
  assumed from docs. Gemini CLI's own `mcp add` defaults to `--scope
  project` and writes `.gemini/settings.json`'s `mcpServers` map in a shape
  byte-identical to `.mcp.json`'s, so it reuses the same additive-merge
  writer unchanged. Codex CLI's MCP config (`~/.codex/config.toml` or
  `$CODEX_HOME/config.toml`) is GLOBAL, not per-project -- `codex mcp add`
  itself prints "Added global MCP server" and has no scope flag -- so a
  codex write is disclosed as fleet-wide, not silently assumed
  project-scoped; it gets its own additive TOML block writer (same
  corrupt-file refusal). A stdio preset declaring `--env` vars is refused
  for codex specifically: its config stores LITERAL env values with no
  `${VAR}`-style reference mechanism, and commandem's `--env` flow
  deliberately never collects a literal secret, so it reports a named skip
  (not a broken write) directing the user to codex's own CLI. `ls`/`rm`
  stay Claude's `.mcp.json` only for now. `mcp search <query>` (Mission
  835) queries the official MCP registry (registry.modelcontextprotocol.io)
  directly for discovery beyond this small curated catalog -- anonymous,
  name-substring-only, no popularity signal (none exists in the registry's
  own schema), cross-referenced against the catalog by exact repository URL
  so a hit can say "a verified commandem preset already exists". `mcp add
  <project> --bundle web-app|data` (Mission 836) wires a named starter
  group of presets in one call (dry-run preview by default, `--apply`
  writes); it never multiplexes credentials across members needing
  different vendor tokens -- it attaches every zero-config member and
  reports each auth-needing one as a named skip with the exact follow-up
  command. `plugins` list installed plugins AND the marketplace
  client (`search/show/install/remove/publish/init/verify` against the
  registry's /v1/plugins; see the plugin-marketplace scope evolution +
  docs/plugin-security.md).
- **Self-management:** `version`; `update` self-update; `man` generate a
  groff man page (commandem.1) for the whole verb surface from the live cobra
  tree (dep-free roff, one comprehensive page); `backup`
  export/restore state; `prefs` global preferences -- stored as a
  hand-editable `settings.toml` (TOML, so it takes comments; migrated once
  from the legacy `preferences.json`). `prefs --edit` opens it in $EDITOR
  (seeding a documented template); `prefs --json` emits the effective
  settings + path -- the TOML-source / JSON-wire split, so humans edit TOML
  while the app + scripts read JSON (no native TOML parsing needed Swift-
  side; the menubar Settings' "Open Settings File" edits it in-app). `focus` Pomodoro
  timer; `reminders` lists snoozes and the active focus session by default;
  `--include-owned` includes every project-agent reminder state (owner decision
  D6, 2026-10-15, `docs/design-agent-builder.md` section 9). Create one with
  `Project --add TEXT --owner SLUG [--mission m-id] --at RFC3339`; delivery uses
  an existing user-started `notify` or `daemon --notify` watcher. Each row is
  cancellable with `--disable <id>` (`snooze:<project>`, `focus`, or `owned:ID`).
  Agent-reminder native panel and Inbox integration remain open; legacy panel
  rows retain their existing shape. See `docs/design-778-owned-reminders.md`.
  `env` manages per-directory trust for a cwd
  `.env` (direnv-style): commandem auto-loads provider keys from a `.env`,
  but a `./.env` loads ONLY after you `env --allow` this dir (trust is
  content-pinned, so an edit re-requires it) -- so cd'ing into an
  untrusted repo can't silently inject env (redirect LLM traffic, disable
  a guard); the support-dir `.env` stays always-trusted (`--revoke`,
  `--list`, `--json`); `account` claude login state; `claude-check`
  claude-version
  watcher; `clis` the DAILY HEALTH CHECKUP across every CLI commandem drives
  (claude/codex/gemini/grok/copilot/aider/goose/antigravity plus gh; local
  has no standalone CLI): bounded free version/help contracts, official release
  channels, explicit unknowns and separate account evidence. `--dry-run --json`
  previews exact update/verified rollback argv; `--update` confirms once and
  refuses busy or unverified activity. The daily job installed by `--install`
  runs `--notify` and can update only after owner opt-in via
  `prefs cli_auto_update true`
  (default OFF); `cli_auto_update_agents` optionally limits exact target IDs.
  Automatic updates require the same owning npm prefix and exact prior/target
  versions. Other managers remain notify-only automatically. Per-agent shared
  launch locks and one exclusive updater fence participating Commandem paths;
  external launches remain a disclosed census race. See [CLI updates](docs/cli-updates.md)
  for receipts, account/rollback limits and unfinished-update recovery. The
  separate `clis --catalog --json` path emits a versioned
  `catalog` object containing passive built-in model declarations and discovery
  argv, without startup, account, provider, version or network probes. Declarations
  do not certify current availability, entitlements or runtime authorization.
  Exists because THREE of them drifted in one day (2026-09-06) and
  each was found by hand, late: claude 2.1.263 added an unparsed
  `tool_progress` event, codex sat 18 versions behind and could no longer
  DECODE its own models response (silently stranding the account on a
  previous-generation model), and the gemini key was 429-exhausted. A stale
  agent CLI is a silent capability loss, so version drift is a first-class
  health signal, not a cosmetic one; `daemon` foreground check-runner loop; `statusline` Claude Code
  statusLine provider (real subscription usage).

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
The phase-342 snapshot is `docs/data-measure-history.jsonl`; regenerate its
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

## How commandem recall scope works

Cross-project memory (`commandem remember`/`commandem recall`, `autopilot
--seed`'s `buildMemorySeed`, and the MCP `commandem_recall` tool) is
**fleet-wide by default** — a lesson recorded for one project is retrievable
from any other, the cross-project moat. D10 (owner decision, 2026-10-15)
made that default a **preference** instead of a hardcoded behavior, with a
disclosed precedence chain and a privacy opt-out, both measured against
`internal/ctxeval`'s retrieval-quality corpus (`docs/retrieval-quality.md`).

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
   `docs/design-agent-builder.md` section 4.2's "D10" allowlist clamp)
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

## How the macOS menubar shell works

`menubar/` is a Swift package (SwiftPM, no Xcode project) that builds a thin SwiftUI app consuming the Go CLI's `commandem stream` NDJSON output. The shell deliberately owns no business logic: state, sources, and dispatch all live in the Go core. The shell only renders + reacts to user clicks (which shell back to `commandem` for action verbs).

Layout:

```
menubar/
├── Package.swift                               - SwiftPM manifest (macOS 14+)
├── build.sh                                     - swift build + .app wrap
├── Resources/Info.plist                         - LSUIElement=true (no Dock icon)
├── Sources/CommandemMenuBar/                      - ~577 files (2026-11-12, `find ... -name '*.swift' | wc -l`)
│   ├── CommandemApp.swift                          - @main App + MenuBarExtra
│   ├── CommandemWindow.swift                       - main window + sidebar + detail nav (1,250 LOC)
│   ├── CommandemChatPane.swift                     - chat prefs, session state, ChatPaneView
│   ├── CommandemPanes.swift                        - Activity/Log/Stats/Config/History/Actions
│   ├── CommandemDialogs.swift                      - Add/Palette/Agents/Usage/Overview/Brief/Runner
│   ├── CommandemModel.swift                        - ObservableObject backing the stream
│   ├── CommandemStream.swift                       - NDJSON stream consumer (reconnect + watchdog)
│   ├── CommandemChat.swift                         - bidirectional Claude chat proxy
│   ├── CommandemFiles.swift / CommandemSearch.swift  - file tree + code search
│   ├── CommandemDiff.swift                         - git diff + staging
│   ├── CommandemShell.swift / CommandemLog.swift     - shell + log pane models
│   ├── CommandemConfig.swift / CommandemHistory.swift - config + history models
│   ├── CommandemSessions.swift / CommandemStats.swift - session list + stats models
│   ├── CommandemAgentRuns.swift / CommandemUsage.swift - agent runs + usage models
│   ├── CommandemExec.swift / CommandemDispatch.swift  - subprocess + fire-and-forget dispatch
│   ├── SyntaxHighlight.swift / MarkdownText.swift - syntax coloring + markdown rendering
│   ├── CommandemSourceEditor.swift / UsageWebView.swift - tree-sitter code editor + web view
│   ├── CommandemHealth.swift / CommandemMonitor.swift - health + monitor pane models
│   ├── CommandemStreamTestShim.swift                - test-support stream shim
│   ├── FSEventsWatcher.swift / LoginItem.swift    - fs watcher + launch-at-login
│   ├── Snapshot.swift                             - off-screen per-view snapshot harness (25 views; `make snapshots`)
│   └── LiveSnapshot.swift                         - live assembled-window capture harness (`make live-snapshots`)
└── Tests/CommandemMenuBarTests/                    - ~873 test files (2026-11-12, same count)
```

Build: `./menubar/build.sh release` → produces `menubar/.build/Commandem.app` (run with `open menubar/.build/Commandem.app`). For daily use, `./menubar/build.sh release install` also copies it to `/Applications/Commandem.app` — the durable location, so the Launch-at-Login registration and Dock icon survive rebuilds (the `.build/` dir is wiped each build). `LoginItem` self-heals: if the bundle moves, it re-points the SMAppService registration on next launch.

To request two SwiftPM jobs through that same standard invocation, use
`COMMANDEM_SWIFT_JOBS=2 ./menubar/build.sh release install`; do not add a separate
prebuild and assume the installer will reuse it. Unset or empty preserves the
default arguments; a nonempty value must be a positive decimal integer. This
limits the requested SwiftPM jobs, not frontend-internal WMO threads or measured
CPU/memory use. The wrapper's downloaded-Metal capability probe ignores
`TOOLCHAINS` locally while preserving automatic cryptex discovery; the final
Swift invocation still selects `XcodeDefault` and retains the caller's environment.

**build.sh ad-hoc CODESIGNS the assembled bundle (`codesign --force --deep
--sign -`), and this is load-bearing, not cosmetic.** `swift build` only
LINKER-signs the executable, which leaves the wrapped `.app` with
`Info.plist=not bound` + `Sealed Resources=none` — an incoherent identity that
`UNUserNotificationCenter` refuses to register. The symptom is specific and was
mis-diagnosed for months: notifications fell back to `osascript display
notification`, which macOS attributes to Script Editor, so CLICKING a
notification opened a broken Script Editor document instead of Commandem
(`NotificationManager` posts via UN when authorized, else osascript — and it was
ALWAYS the fallback because the unsigned app could never get authorized). Signing
binds the Info.plist, and `getNotificationSettings`/`requestAuthorization` then
report authorized. Ad-hoc is sufficient (no Developer account). CONSTRAINT this
imposes: SwiftPM resource bundles (SwiftTerm, CodeEditLanguages) must live in
`Contents/Resources`, NOT `Contents/MacOS` or the `.app` root — codesign rejects
a bundle-shaped dir in either of those ("bundle format unrecognized" / "unsealed
contents in the bundle root"). The generated resource accessor resolves them from
`Bundle.main.bundleURL/<name>.bundle` (the unsealed root, which we can't ship)
and falls back to the absolute `.build` path, so on the dev machine loading is
via `.build` regardless — the sealed `Contents/Resources` copy is there for
correctness/future distribution, and the old `Contents/MacOS` copy was never
actually resolved.

The shell is deliberately a separate target from the Go binary: distinct toolchains, distinct languages. The primary contact surface is the `commandem stream` subprocess (one direction) and `commandem <verb>` subprocess calls (the other direction). There are a few sanctioned non-commandem side-channels too, all dispatch/render conveniences that carry no business logic: it spawns `git` (read-only file/diff reads, plus `git add/restore/reset` for the staging pane), `/bin/zsh` (the Shell tab's quick-command runner), `osascript` (notifications), and `code --goto` (open-in-VS-Code). No claude-protocol, attention policy, or safety-policy knowledge lives Swift-side: the attention `bucket` is computed Go-side (rules.Bucket) and emitted in the stream snapshot, so the shell renders the grouping rather than re-deriving it. This means a Swift refresh, an alternative shell (Raycast plugin, web view), or a complete swap doesn't affect the Go core at all.

**Swift dependency (the menubar's first): `SwiftTerm`.** The Shell tab now
offers a *real* interactive terminal (a PTY running `$SHELL` via SwiftTerm's
`LocalProcessTerminalView` — `TerminalPane.swift`) alongside the original fast
quick-command runner (`CommandemShell.swift`, kept as a mode). A PTY + VT100/ANSI
emulator is exactly the "don't hand-roll it" case the dependency doctrine
allows — the same reasoning that took `bubbletea` for the Go TUI — so this is
a deliberate, recorded first Swift dep, pinned in `Package.resolved`. It also
earns its keep against the theme system: the terminal honors `AppTheme` /
`StatusPalette` (background/foreground follow the appearance mode, caret +
selection follow the accent, font follows the chat font-size pref, and the
16-color ANSI palette swaps to a color-blind-safe variant under the same
`polaris.colorBlindSafe` toggle), so it's a themed surface, not a foreign
black box. Terminals PERSIST across project switches via `TerminalRegistry`
(an app-lifetime singleton mirroring `ChatRegistry`): it owns the
`LocalProcessTerminalView` NSViews keyed by project, so switching away and
back returns the SAME live shell -- scrollback, running program, and cwd
intact -- rather than a fresh one. The SwiftUI layer borrows + re-parents the
registry-owned view; theming stays in `PolarisTerminal` (the registry owns
only process lifecycle). Sessions are torn down on window close + app quit
(`stopAll`, alongside the chat one), NOT on switch -- an invisible background
shell the user can't see would be a surprise.

**Swift dependency (the menubar's second): `CodeEditSourceEditor`.** The config
editors (Add-project TOML, the Brief directives, the Config-tab manifests) now
use a REAL code editor -- `CommandemSourceEditor.swift`, a themed wrapper around
CodeEditApp's `CodeEditSourceEditor` (TextKit2 + tree-sitter) -- replacing the
plain-NSTextView `CodeEditor` (deleted). Same "don't hand-roll it" doctrine as
SwiftTerm: live syntax highlighting for any tree-sitter language, a line-number
gutter, minimap, and find are not worth re-implementing. It's a themed commandem
surface, not a foreign box: dark/light follows `AppTheme`'s appearance mode, the
caret + selection follow the accent, and the font follows the chat font-size
pref (identical to the terminal). Language is detected from the file URL, or a
short extension hint (`"toml"`, `"md"`) for the pathless config editors.
Three integration facts a future maintainer needs:
- **Platform is now macOS 14** (`Package.swift`), up from 13 -- the editor
  requires it. The single user is on macOS 26, so this is free.
- **`vendor/CodeEditSymbols` is a local stub-override.** The upstream
  `CodeEditSymbols` (pulled transitively for cosmetic git/language icons commandem
  never shows) ships an asset catalog whose implicit resource handling does NOT
  generate `Bundle.module` under Swift 6.3's SwiftPM, breaking the build. The
  stub reimplements the same public API (`Image(symbol:)` + statics) with system
  SF-Symbol fallbacks, selected via a `.package(path:)` override (same package
  identity "codeeditsymbols" wins). If upstream fixes the resource declaration,
  delete the vendor dir + the override.
- **`build.sh` exports `GIT_CONFIG_*` (safe.bareRepository=all), scoped.** The
  editor deps are fetched from GitHub; a machine with git's
  `safe.bareRepository=explicit` hardening blocks SwiftPM's bare-repo clones on a
  (re-)resolve. The export scopes the relaxation to SwiftPM's git subprocesses --
  it does NOT touch the user's global/system git config.

**Render-performance doctrine (written after three real incidents -- the
action-bar storm, the typing-lag grind, the 199MB queue-parse):**
- Any pane holding LIVE state (poll loop, text field, streaming) builds its
  list rows as EQUATABLE CHILD STRUCTS (== over value data, closures excluded
  by design), never as methods on the pane -- a method-built row inherits the
  pane's every invalidation. Reference: ChatMessageRow/ChatTranscriptView +
  MissionStageRow/AgentRunRow/ReceiptRow.
- Poll loops live in .task (they die with the view), assign @State ONLY on
  change, and flip a loading spinner on first load only.
- No shared cross-row hover/animation state, ever; all animation goes through
  Motion.animation (Reduce Motion + storm safety in one gate).
- A new row/pane gets a probe test (PaneRowBoundaryTests /
  ChatMessageRowTests pattern) the way a new verb gets an e2e case.
- EVERY @AppStorage IN A BODY IS A SUBSCRIPTION TO *ALL* DEFAULTS WRITES.
  `@AppStorage` observes UserDefaults' GLOBAL didChangeNotification, so a
  write to ANY key invalidates EVERY @AppStorage property in the view --
  and CommandemWindowView declares twenty-five of them while hosting the sidebar
  List, both pane hosts' key computations, ~6 Pickers and 7 Menus. In
  2026-08-19's soak a per-chat READ BOOKMARK (`commandem.chatLastRead.<p>`,
  restamped on every streamed message: 63 writes in 45s) was re-rendering
  that body at ~1.4/s. Coalescing the bookmark (memory in-session, disk at
  most every 5s, flushAll at terminate) halved window-body evals, 367 ->
  ~184. So: never write a pref on a per-message/per-keystroke path, and
  when a body evaluates far more than its own inputs change, suspect
  defaults before you suspect the model. Both diagnostics are wired and
  off by default -- COMMANDEM_TRACE_CHANGES=1 makes SwiftUI name the
  property that invalidated a body (`Self._printChanges()`), and it also
  arms `RenderWatch.startDefaultsTrace()`, which diffs the defaults suite
  across notifications because the change log names every @AppStorage
  property that moved together and never says which one actually moved.
- AN INDEX-MATCHED INSTRUMENT MUST ASSERT ITS COUNT AGAINST THE THING IT
  NAMES, or it lies exactly when you need it (2026-08-19). `secondPaneKey`
  built SEVEN components against a SIX-entry names array: the project NAME
  LIST had been dropped from the names array -- with a test written to keep
  it out -- while the key kept building it. A half-applied fix, so the pane
  still remounted on every project-list change AND every reassign
  attribution past index 3 was off by one (a names flip logged itself as
  "accent"), on the exact surface the freeze campaign reads to find wedges.
  The old test could not see it because it asserted the NAMES array, which
  was the half that was correct. Build the key as a PURE function of its
  inputs and assert `key.count == names.count`, then verify the guard FAILS
  on the reintroduced drift -- a guard never seen red is not known to work.
- A render path (body, a computed var body reads, a Binding get -- and
  remember a Menu builds its content EAGERLY, so a menu body IS a render
  path) must never block: no XPC (SMAppService.status cost 127 main-thread
  samples from the tray menu's Toggle get, 2026-07-26), no subprocess, no
  whole-file reads. A single stat() is tolerated; anything heavier moves to
  a cache or a Task. Derived data parsed from a pref string gets memoized
  (HiddenProjects.parse).
- @State that means "per LOGICAL instance" (per project, per session) needs
  the view's IDENTITY tied to that instance (.id(project)) -- a reused view
  keeps its @State across a prop change, which INVERTED the two-phase
  first-paint into a triple paint on every project switch (round 3's fix
  silently not working; found only when the switch probe put numbers on it).
- The per-switch latency instrument is SwitchProbe (switch_timings.log under
  the support dir): selection-change -> first COMMITTED transcript frame,
  one line per switch. Frame-count sampling censuses CANNOT see first-frame
  latency (they count deferred work identically) -- use the probe for
  switch-feel questions, censuses for total-work questions.
- CommandemChat is @Observable (per-property tracking), NOT ObservableObject:
  a body READ is a subscription, so pane/transcript bodies must never read
  token-rate properties (chat.streaming/chat.thinking) -- hot reads live only
  in the StreamingTail.swift leaves (enforced by RenderStormGuardTests).
  Live tool/message events COALESCE through liveBuf -> flushRender (they
  used to mutate `messages` at event rate, the measured 40+x/s burst storm).
  @Observable FOOTGUN, twice-learned: passing a tracked property `inout`
  (adopt(&messages)) is a get+SET round-trip that PUBLISHES even when the
  closure mutates nothing -- search read-only, mutate only on a hit.
- CommandemModel is ALSO @Observable now (migrated 2026-07-21), for the same
  reason and with a bigger blast radius: as an ObservableObject its ~14
  @Published properties fired objectWillChange for the WHOLE object, so ANY
  change (a project's runningElapsed string, a claude transcript mtime, a
  last_action_summary landing) re-rendered all 52 `@ObservedObject var model`
  views -- including CommandemWindow, which reads model.projects 24x while
  holding 6 Pickers + 7 Menus. That coarse invalidation was the ROOT of the
  "generally sluggish" feel, and the amplifier behind the Picker storms: a
  SwiftUI `Menu` builds content EAGERLY and every `Picker` is an
  AppKitPopUpAdaptor doing UNCACHED CFBundle localized/AX-label lookups (the
  cost every sample bottomed out in). Call sites are now plain `let model:
  CommandemModel`; internal Tasks are @ObservationIgnored. Measured A/B on the
  live harness: 42.3% -> 34.6% avg CPU. COROLLARY: the app has ~69 Pickers /
  ~53 Menus, so a re-render is never cheap -- keep expensive AppKit-backed
  leaves out of any view that subscribes to frequently-changing state.
- HONEST CAVEAT: SwiftUI's row-skip can be bytewise (fresh capturing closures
  defeat it; EquatableView's == was observed not being called), so the macro
  defenses are the transcript-level gate + the message clamp + RenderWatch
  (13 named tick sites). Real-world proof of the current fix: 0.3% average
  CPU over an hour of use vs 58% before. If RenderWatch ever names a row
  storm, the escalation is pointer-stable action-box classes for row
  closures.
- BOUNDING BIG SESSIONS (why a huge transcript can't be lazily virtualized
  away): the transcript scrolls to the last message on load, which forces the
  LazyVStack to lay out top-to-bottom -- so cutting what's laid out is the
  only lever. TWO clamps do it, both display-only (claude keeps full
  server-side context): (1) the TOTAL message clamp -- paint only the last
  `ChatTranscriptView.maxVisibleCount` (60) messages, the banner expands the
  rest (this replaced the older historical-PREFIX-only clamp, which left a
  long ACTIVE session uncapped); (2) per-message CONTENT FOLDING --
  `ChatMessageRow` folds a bubble over `contentFoldThreshold` (6000) chars to
  a preview + "Show full message", because SwiftUI can't virtualize WITHIN a
  row and a few outlier messages (a giant tool dump, a pasted file) otherwise
  lay out in full. Reuses the existing toolExpanded/toggleTool flag (a bubble
  and a tool row are never the same message). This is the "VS Code loads the
  same session without lag" parity fix -- bound rows AND per-row content.
- A ROW COUNT IS ITSELF A COST, so "make each row cheaper" can LOSE. The
  detail:Diff wedge survived four row-count caps (4000 -> 600 -> 400 + a
  600-line hunk budget) because the cost was never the text -- it was N ROW
  VIEWS participating in layout while the pane's nested stack chain re-proposed
  sizes down the whole tree (the reproduction's stack: StackLayout.placeChildren1
  -> prioritize -> lengthThatFits -> ScrollView -> LazyStack.measureEstimates ->
  ForEachList.applyNodes, at TWO ForEach levels). Giving each row `lineLimit(1)`
  + a fixed height -- the DiffPreview "a fixed answer never needs the child
  measured" idiom -- made it 3x WORSE (main-thread busy 16.7% -> 50.8%,
  StackLayout samples 21k -> 165k), because wrapping had been an accidental
  throttle: tall wrapped rows meant few fit the viewport, short fixed rows meant
  many more materialized. So when a list of uniform text rows is the hot pane,
  the fix is NO ROWS -- one `Text` over an AttributedString with a color run per
  line lays out in a single CoreText pass with no stack, no lazy layout, no
  per-row frames (DiffText.colorize), bounded by BYTES the way FilesPaneView
  bounds its preview. Selection improves as a side effect.

- **THE RULE: A SCROLLED REGION RENDERS AS A DOCUMENT, NEVER AS A STACK OF
  COMPOSED ROWS.** One `NSTextView` (or one `Text` over an `AttributedString`)
  -- not a `ForEach` of composed rows inside a `ScrollView`/`LazyVStack`. This
  is the most expensive lesson in the project's history (a five-week freeze
  campaign, ~90 measured arms, eleven refuted levers) and it binds future work.
  Full evidence: `docs/ax-mode-investigation.md`; the outward-facing story is in
  the README.
  - **MEASURED, matched scroll distance** (`AppKitTranscriptProbeTests`, ratio
    1.05, 5 interleaved reps): SwiftUI `ScrollView`+`LazyVStack` **15328us**
    vs one `NSScrollView`+`NSTextView` **67us** -- **229x**, with NO
    distributional overlap (the SwiftUI minimum is 161x the AppKit maximum).
    Independently on the roadmap (`RoadmapDocProbeTests`, match 1.00): 50
    interactive rows **66401us** vs the same phases as one document **1518us**
    -- **43.7x**.
  - **CONFIRMED IN THE FIELD, pane-to-pane on the SAME build** (2026-08-17,
    owner, unprompted): *"the roadmap froze while scrolling it but the chat
    pane didn't."* Chat's scrolled region is one TextKit document + ~6 rows and
    survived; the roadmap's is 50 composed SwiftUI rows and wedged 5.5s
    (`pane=detail:Roadmap`). Both panes pure SwiftUI, so the variable is what
    is IN the scrolled region.
  - **THE MECHANISM, in brief.** SwiftUI resolves layout by NEGOTIATION, and
    alignment guides make each level re-query its children -- resolving one
    guide on a stack child runs that stack's entire `placeChildren`, which
    re-queries its own children's guides. Cost compounds with nesting depth x
    children, and a scroll view re-runs it per tick. In the wedge samples
    `explicitAlignment` is the largest frame family (1409 occurrences, above
    `StackLayout`'s 1014) with a ~38-level recursion tail. **What remains
    unexplained: why an alignment-guide query triggers a full recursive
    placement pass at all, and what composition avoids it.** We could not find
    one; the question is written up for Apple in
    `docs/apple-feedback-swiftui-layout-wedge.md`.
  - **FAILED ALTERNATIVES -- do not re-try these, they are measured:** fixed
    frames + `lineLimit(1)` made the diff pane **3x WORSE** (main-thread busy
    16.7% -> 50.8%); flattening the stack chain measured **5-6% worse, twice**
    (matched alignment +5.9%, collapsing a level +5.4%); hosting the CONTAINER
    in AppKit while keeping SwiftUI content changed nothing (6/7 vs 6/8,
    p=0.88); every content/element-count lever was null -- **a wedge reproduced
    at `windowCost=0`, i.e. with the painted content removed**, which closes
    row count, transcript size, row cost, tail count and `layoutBudget` as one
    dead CLASS.
  - **EXCEPTIONS, so this is a rule and not a ritual:** a SHORT, SHALLOW list
    does not need converting -- the cost is rows x depth x re-proposal, so five
    flat rows are fine. Churn has its own cost, and a conversion that trades a
    real affordance for an unmeasured win is a regression. Convert where a
    probe shows a real delta, and write the affordance ledger BEFORE the code
    (what stays per row, what moves to link runs -- `DiffDoc`'s Stage/Discard
    is the precedent -- and what is lost).
  - **PORT THE CONTENT CAPS.** Any document builder that renders arbitrary
    -length content needs the fold/cap class ported into it (chat's
    `contentFoldThreshold`, the roadmap's 280-char title slice, FilesPane's
    `previewDisplayCap`). A read cap is NOT a render cap, and one unbounded
    string in a document re-creates the wedge inside the fix.
  - **CONVERTED SO FAR** (each measured, matched-scroll, knob validated BEFORE
    any timing was read; each with an affordance ledger written first): the
    chat transcript (`TranscriptDoc`, 229x), the diff pane (`DiffDoc`/
    `DiffText.colorize`), the roadmap's done tail (`doneDocText`) and its OPEN
    phases (`openDocText`, 40.5x -- the live row for the SELECTED phase is
    spliced IN POSITION, since a workflow-sorted order is information), the
    LOG pane (`logDocText`, 22.7x at its default 200 lines -- the pane the
    owner reported freezing on, and a conversion that cost nothing because a
    log line has no per-row action), and the History turn list
    (`historyDocText`, which also CLOSED a hole: a per-row fold bounded each
    turn's content but never the row COUNT).
  - **DELIBERATELY NOT CONVERTED:** the sidebar and the inbox. Both are
    primary, keyboard-driven navigation where per-row identity IS the
    affordance -- exactly the "a conversion that trades a real affordance for
    an unmeasured win is a regression" case. Most of SettingsWindow's ForEach
    count is short static lists (picker options), which the short-and-shallow
    exception covers. Convert one of these only if a probe on THAT pane shows
    a delta.

Migration trigger: **OVERSHOT** (~577 Swift files as of 2026-11-12, ~205 kLOC; the sizes below date from the original ~89-file split; CommandemChatPane.swift
is now the largest at ~1,730 LOC, then CommandemWindow.swift ~1,300 -- the old
PolarisDialogs monolith was already split per-dialog). SwiftPM still builds
hermetically + git-friendly. Migrate to Xcode only if the `.app` wrapping in
`build.sh` actually breaks; splitting the largest files into per-pane files
is a mechanical, no-risk option available when either grows further.

## Contract resilience (cross-boundary + cross-version)

The Go core and the Swift menubar are built and installed separately (the
app execs `~/go/bin/commandem`), and persisted state files are written by
one binary version and read by another across upgrades. So every JSON
contract has a drift surface. The doctrine, so future changes keep it:

- **State-file evolution is additive-only.** Never rename or repurpose a
  field; add new optional ones. Go's `json.Unmarshal` drops unknown
  fields, so a forward-compatible read is free -- but a read-modify-write
  by an *older* binary would silently strip a newer version's fields. Every
  RMW path therefore enforces a **schema-version ceiling**: it refuses to
  rewrite a file stamped newer than the binary's own `CurrentSchemaVersion`
  (state.json, agents.json, health.json, monitor.json, check_state.json).
  Reads still tolerate a future version; only write-back guards.
- **Corruption is quarantined, never returned as empty and then
  overwritten.** Every state-file READ path now renames a corrupt file to
  `<name>.corrupt` (`store.QuarantineCorrupt`), logs, and self-heals with an
  empty value -- monitor.json, health.json, state.json, agents.json, AND
  check_state.json. (The committee-audit fix unified this: check_state.json
  formerly returned a fatal parse error that crash-looped the KeepAlive
  daemon, and state.json/agents.json reads aborted every status/ack/queue
  until a manual repair; all three now quarantine like the rest.) The
  corrupt bytes survive in `<name>.corrupt` for recovery, so self-heal is
  not a silent wipe. The WRITE-BACK paths still guard separately: the
  schema-version ceiling in mutateState / reloadFromDisk / CheckStore.Save
  refuses to rewrite a file a NEWER binary wrote (a future-schema file
  parses fine -- unknown keys ignored -- so it never reaches the quarantine
  branch, only the ceiling). The rule for any NEW state read: quarantine a
  corrupt file and continue empty; never seed an empty one that silently
  overwrites recoverable bytes. `store.WriteAtomic` (fsync + tmp+rename)
  keeps writes torn-free AND crash-durable; the `.jsonl` readers skip torn
  trailing lines.
- **The wire vocabulary has one source of truth: `contract/vocab.json`.**
  The enum-like strings that cross the boundary -- agent phase, attention
  bucket, check status, monitor status, stream event names -- are typed
  consts Go-side and a typed `WireVocab` Swift-side, both asserted against
  that fixture by a Go test (`cmd/commandem/contract_test.go`) and a Swift
  test (`WireVocabTests`). A rename on either side fails its test. (This
  exists because a real drift shipped: an `awaiting_approval` underscore vs
  the wire's `awaiting-approval` hyphen left a branch silently dead.) Add
  comparison sites via the enums, not raw string literals.
- **Swift decoders degrade, they don't blank.** The snapshot projects array
  decodes lossily (one bad project drops one row, not the sidebar);
  drift-prone numeric panes use tolerant defaults; the silent `try?`
  decoders log via `decodeJSON` so drift is diagnosable in Console.
- **The claude stream-json + PreToolUse hook are external contracts we do
  not control.** `mapClaudeEvent` surfaces an unrecognized event `type`
  once per session (possible CLI upgrade) instead of going silently inert;
  the hook **fails closed** (any error -> deny, always exit 0). Symptom map
  for a future debugger: *chat spins with no deltas/result* => claude
  stream-json drift (extend `TestProbeRateLimitEvent`); *every gated tool
  suddenly denied* => PreToolUse hook-contract drift (re-verify against the
  new claude per the `reference_claude_pretooluse_hook_contract` memory).
  The contract is pinned to a claude version in code comments;
  re-verify on upgrade.

## Experiment lifecycle and operation intents

`[[experiment]]` in each project's `commandem.toml` is the sole experiment
store. `experiment --list` adds a cross-project lifecycle ledger without
replacing the native client's flat statistical `suites` JSON. `--show` accepts
an exact unique name or `Project::name`; with an explicit `--manifest` it previews
only that source. Documentary `lifecycle_only` entries do not enter statistical
pooling or reproducibility gates. Unknown metadata remains unknown, including
original approval wording, resolved model IDs and actual spend.

Read-only findings flag missing paid-study preregistration/approval, spend at
80% of cap, and done without result references. Week, roadmap and board derive
Mission/Campaign links and separate reported/estimated spend from the same
metadata. These projections do not post messages or change Mission status.

For `op plan`, only explicit `execution_phase = "sample"` or `"full"` opts in.
Potentially paid execution needs a contained regular preregistration and all
four recorded approval fields (date, quote, scope, source). The operation
persists identity/phase only and rechecks before scheduling and stage dispatch.
Absent/prepare remains ordinary work. A recorded cap sizes the planning
estimate; it is not actual spend enforcement or proof of owner/model/route
authentication. A real study still requires sample validation and owner go-ahead.
See `docs/design-experiment-tracker.md` and `docs/experiments.md`.

## Planned shape (SUPERSEDED -- retained as historical record)

The layout below was the original plan. All of it shipped; the actual
layout (documented in "Project layout" above) supersedes it. Beacon
as a source was retired (see "Beacon-source retirement"). The multi-
source fan-out, `internal/store/`, `internal/actions/`, and the
registry all landed as planned or better.

## Tuning suggested actions

`rules.Suggest(p)` (in `internal/rules/`) decides the one short string shown under each "attention" row; `rules.Bucket` is the attention/active/idle policy (focus-aware: `rules.Focus` promotes a focused project idle→active and `rules.FocusTag` annotates it; ambient only, never attention/notify), `rules.Hash` the ack-invalidation hash, `rules.Tags` the per-source annotations. Edit `internal/rules/` to change attention policy. Heuristic is opinionated — gh review / agent-planned → attention; failing periodic checks → investigate; finished long-run → review + queue; error → debug; open-in-VS-Code or recent Claude/chat → active (not idle). The package exists for cohesion (several sources feed it: git/gh/claude/agent/vscode); a true rules *table* (vs. branches) is still YAGNI until the policy genuinely needs data-driven configurability.

This attention policy is MEASURED, not asserted (benchmark-roadmap B7): `internal/rules`' `TestAttentionPrecision` scores a labelled synthetic fixture against the real `Bucket`/`AttentionReason` and computes precision/recall PER REASON (approvals, stalled, monitor-down, links, agent-plan, killed, review, error, failing-checks, finished-run) plus overall, gated so a `Bucket` change can't silently make a reason noisier or blinder. The published table (docs/attention-precision.md, regenerable via `COMMANDEM_UPDATE_ATTENTION_DOC=1`) names `finished-run` (the urgency-45 floor) as the reason most likely to be noise. The benchmark is measurement only -- it never modifies the policy.

## CLI conventions

The ~80-verb surface stays predictable because these rules hold; a new
verb should follow them (a CLI/UX review confirmed the surface is internally
consistent -- keep it that way). Recorded so the next author doesn't flip a
coin on a choice the surface already made:

- **Dry-run-first has two verbs, by irreversibility:** `--apply` = "write
  files" (brief, doctor, health); `--execute` = "spend LLM tokens"
  (brief-me, auto-triage, review, eval, eval-codebase). Both default to
  dry-run. *Dispatch-shaped* verbs (run, pull, sync) instead act on
  invocation with an opt-in `--dry-run` -- typing them IS the intent
  (`pull` mirrors `git pull`). Audit-shaped verbs are dry-run-first.
- **Project scoping is always a positional `<pattern>`** (exact -> unique
  prefix -> unique substring, case-insensitive, via the shared
  `resolveProject`). Never `--project`.
- **`--json` is always `--json`** (never `--format`), emits a top-level
  OBJECT with the payload under a named key (never a bare array, so a
  `schema_version`/metadata field stays additive), and on error prints a
  `commandem:` stderr line + non-zero exit with clean stdout. Existing
  `--json` shapes are FROZEN for back-compat (the menubar + user scripts
  parse them); the object-not-array rule is for NEW verbs.
- **Shared flag vocabulary:** `--watch` = re-poll a loop (kubectl sense),
  `--follow` = tail a file (`tail -f` sense); `--interval` = polling
  cadence, `--period` = lookback window; `--clear` = remove this state;
  `--yes` = skip a y/N prompt; `-n` = count limit, `-i` = case-insensitive.
  `--force` overloads (skip failing checks on the agent verbs vs overwrite
  on init/new) exactly like git's, unambiguous within each verb.
- **Sub-actions:** positional subcommands (`tag add|rm`, `group ls|...`)
  ONLY for registry-noun management; everything else uses mode flags
  (`archive --list`, `focus --status`). Don't add a third idiom.
- **Promptless destructive verbs are deliberate:** `kill` (the emergency
  brake must never block), `approve --all` (approve IS the confirmation
  step; `queue` is the review), `remove` (drops only the registry entry,
  re-addable). A new destructive verb prompts (`scan`-style y/N for
  bulk-reversible, literal-"yes" for irreversible like `backup --restore`)
  unless it fits one of those buckets.
- **Headless agent verbs default `--mode plan`** (no human in the loop);
  interactive `chat` defaults `--mode default`.
- Confusable names cross-reference in their `-h` (brief vs brief-me;
  doctor vs health vs monitor; run vs runner). `commandem -h` is grouped by
  category; `rm`->remove and `ls`->projects are aliases.

## Code style

- Go 1.25+ (the `go.mod` toolchain line is the source of truth), stdlib first (`flag`, `encoding/json`, `os/exec`, `errgroup` from `x/sync` when fan-out lands). Add a dep only when stdlib genuinely doesn't fit; cobra is the obvious candidate once subcommand count outgrows `flag`'s ergonomics.
- Errors flow up via `return ..., fmt.Errorf("context: %w", err)`; the CLI translates them to friendly stderr + exit code at the boundary.
- No em-dashes in user-facing strings; periods or "(detail)" instead.
- `gofmt -w` and `go vet ./...` run automatically via the pre-commit hook (see "Commit conventions" below). If you skip the hook, run them manually before committing.

## Commit conventions

Commandem and beacon both follow [Conventional Commits 1.0](https://www.conventionalcommits.org/en/v1.0.0/) on a trunk-based workflow. Conventions are deliberately shared across the two repos so commit history reads consistently.

**Format:** `<type>(<scope>): <subject>`. Subject in imperative mood, ≤ 72 chars.

**Types:** `feat`, `fix`, `perf`, `refactor`, `chore`, `docs`, `test`, `style`. Append `!` for breaking changes (`refactor!: rename foo to bar`) and include a `BREAKING CHANGE:` footer paragraph.

**Scopes** (shared vocabulary across commandem and beacon):

| scope    | use for |
|----------|---------|
| `cli`    | subcommand surface, flag handling, dispatch logic |
| `lang`   | language migration, toolchain, interpreter version |
| `admin`  | admin checks, ops scripts |
| `ui`     | visual presentation (output formatting, glyphs, color) |
| `ux`     | interaction flow, command surface ergonomics |
| `install`| install path, distribution, packaging |
| `claude` | Claude Code integration, CLAUDE.md, claude session handling |

Omit the scope for cross-cutting commits (`docs: add ROADMAP.md`, `chore: bump version`).

**Body:** wrap paragraphs at ~72 chars. Explain *why*, not *what* — the diff shows what.

**Footers:** `BREAKING CHANGE: <description>`, `Refs: <link>`. Do **not** add `Co-Authored-By: Claude...` trailers — commandem and beacon are single-author projects; AI-assistance is implicit in the workflow and doesn't go in the Git author field.

**Trunk-based workflow:**

- All work commits direct to `main`. Feature branches only for genuinely speculative spikes that may not land.
- No force-push to `main`. History is append-only once pushed.
- No `--no-verify` to skip pre-commit hooks. If a hook fails, fix the issue and create a new commit.
- Small, atomic commits per module/feature beat mega-commits — split when in doubt.

**Pre-commit enforcement:** run `pre-commit install` once after cloning. Hooks per repo (defined in `.pre-commit-config.yaml`):

- polaris: `gofmt` + `go vet` + the secret-scan gate (`commandem redact --check`) at commit; `go test ./...` at the pre-push stage
- beacon: `ruff --fix` + `ruff-format`

**Swift tests: focused at commit, full suite at the merge batch (owner
decision 2026-10-15).** `swift-test-menubar` used to run the FULL menubar
`swift test` (~3,300 tests, 10-20 min under load) on every commit touching
`menubar/*.swift` -- far past a commit-hook budget, and exactly the kind of
cost the stash-race note above already moved `go test ./...` off of. It now
runs `scripts/git-hooks/swift-test-focused.sh`, which always does a full
`swift build --build-tests` (a compile check -- catches a cross-module break
even when no test exercises the broken path) plus a FOCUSED `swift test
--filter` over: every changed test file's own XCTestCase classes; the test
classes whose file name starts with a changed source file's "stem" (its base
type name with one trailing generic suffix word -- View, Pane, Row, ... --
stripped, e.g. `RoadmapView.swift` -> stem `Roadmap` -> every `Roadmap*Tests`
class); and a small always-run smoke set (`WireVocabTests`,
`StreamArgumentsTests`, `RenderStormGuardTests` -- the wire-vocabulary
contract, the stream decode contract, and the hot-read render-discipline
regression gate -- plus, since 2026-10-21, `AgentCopyGuardTests` and
`ResetCompletenessTests`, two REPO-WIDE scanners that any file can break
regardless of its own stem/test coverage: no hardcoded selected-agent copy
anywhere under Sources/, and every live @AppStorage key classified for
Settings reset. A full `make swift-test-full` run on main found 15 real
findings across both that had shipped through several commits' focused,
stem-matched runs -- neither scanner's own file had changed, and no touched
file's stem matched either class, so the old 3-class set never caught them.
25 methods total, ~16s added by the two new classes' real-file/key scan.
An empty selection never means zero tests: the smoke set runs alone and the
hook says so explicitly. `COMMANDEM_FULL_SWIFT_TEST=1` is the named escape
hatch back to the full suite at commit time. The full, unfiltered suite now
lives at the MERGE BATCH instead: the integration lane runs `make
swift-test-full` once before landing a batch of workbench commits, not on
every individual commit.

**Merge-batch reruns: failures only, then ONE full pass on the final tree
(2026-11-12).** After a failed full run a batch may rerun only what failed:
`make swift-test-rerun-failed LOG=<previous full-run log>`
(`scripts/swift-rerun-failed.sh`, failed XCTest classes only) and a failing Go
package with `go test <pkg>`. That is triage, not the gate: the batch must
finish with ONE full pass (`make swift-test-full`, and the full Go suite) on
the final tree, with nothing changed after it. A green rerun of the failed
classes says nothing about the classes it skipped. A full Go pass is recorded
by tree hash (`make test-go-recorded`, `scripts/git-hooks/tested-tree.sh`) and
`pre-push` then skips `go test ./...` only for that exact, clean tree
(`COMMANDEM_FORCE_TESTS=1` forces the run; any doubt runs the tests). Hook
durations go to `<git common dir>/commandem-hook/hook-timing.log`. Reading a
full Swift log: XCTest's "N failures (0 unexpected)" counts thrown exceptions
only, so "0 unexpected" does NOT mean the failures are expected; exit 2 means
at least one assertion failed (batch13: two real assertion failures in
CursorImportReviewTests, not a harness fault).

**Server-side CI (`.github/workflows/ci.yml`).** GitHub Actions runs the
SAME gates the local hooks run -- `go build`, `go vet`, `gofmt -l` (fails
if any file is unformatted), `go test ./...` -- plus `govulncheck ./...`
and a conservative `golangci-lint` (config in `.golangci.yml`, a curated
low-noise set that passes on the current tree).

**Trigger posture: PR + manual only, NOT per-push to main (owner decision
2026-09-05, "make CI more local for now").** On a solo, trunk-based repo that
pushes to `main` many times a day, a per-push run emailed a failure on every
commit -- and several tests are macOS-only, so they red on `ubuntu-latest`
regardless (a real Linux-portability gap in the test suite, not the change
under test). That is pure noise. So `on:` is `pull_request` + `workflow_dispatch`
only. The **local** pre-commit (gofmt/vet + secret scan) and pre-push
(`go test ./...`) hooks are the enforcement for main; server CI stays the
trust gate for EXTERNAL PRs, where it still runs automatically, plus a manual
"Run workflow" button. **`make ci-local` runs the ENTIRE server gate locally**
(build + fmt/vet + tests + govulncheck + golangci-lint, same pinned version +
config) -- added 2026-09-12 when the account hit 90% of its monthly Actions
minutes and CI was paused fleet-wide (Pathem's per-push macOS runs billed at
10x and were ~70% of the burn; its push trigger is dropped to this repo's
PR+manual posture, and the small repos' CI workflows are `gh workflow
disable`d). Its first run immediately caught 5 called stdlib vulns fixed by
the go1.26.6 toolchain bump -- run it before a release tag. Re-add the `push:` trigger at OSS launch (when a green
main badge is worth the noise) AND after the macOS-only tests are made to
skip cleanly on Linux (`testing.Short()` / build tags) so a re-enabled main
run is green, not red.

**Parallel sessions (a known, benign commit failure):** the pre-commit
framework stashes unstaged changes, runs the hooks, then diffs the tree;
that post-run diff is HOW it detects a formatter's fixes, so there is no
config-level way to turn it off without weakening the checks. If a
PARALLEL claude/editor session writes files while the hooks run, the
diff blames the hook ("files were modified by this hook" / a stash
-restore warning) and the commit fails even though every check passed
against the staged content. An immediate `git commit` retry is safe and
expected -- the staged bytes were already tested; only the mid-run
writes tripped the detector. Do not reach for `--no-verify`.

**Parallel agents commit from a WORKBENCH, and the primary checkout now
ENFORCES it (2026-09-16).** The stash race above has a worse sibling: pre-commit
stashes UNSTAGED tracked edits but leaves UNTRACKED new files in place, so the
build check tests a tree holding one agent's new file without the edits it
depends on -- and every committer's `swift test` fails on someone else's
half-finished work. That rejected three commits in one evening, with
`commandem workbench` already documented as the answer and unused. Instruction
did not hold, so the gate does: `scripts/git-hooks/workbench-gate.sh` (the
first pre-commit hook) REFUSES a commit from the primary checkout while
untracked source files sit beside it, names them, and prints the workbench
commands. A linked worktree is exempt (its stray files are its own agent's),
a clean primary commits as before, and `COMMANDEM_ALLOW_PRIMARY_COMMIT=1` is
the named escape hatch. With two or more agents on this repo: `commandem
workbench new <agent> Commandem` once, commit there, `land` per logical unit.

**Git stashes are shared across worktrees (observed 2026-10-05).** Give an
owned stash a unique note and restore its exact commit ID, rather than using
bare `git stash pop` or assuming `stash@{0}` still names it. Concurrent pushes
can change the top entry between a stash and a rebase: that race applied a UI
lane's pending changes into a documentation workbench. Both originals were
preserved and only byte-verified duplicate files were removed. Inspect the
owned paths after restoring, and never drop another lane's stash.

**Post-commit auto-install:** run `make hooks` once after cloning
(commandem only). It installs `scripts/git-hooks/post-commit`, which
rebuilds + installs the artifact a commit changed so the running app
never executes stale logic: a Go change (`cmd/`/`internal/`/`go.mod`)
triggers `make install-native` (the menubar execs `~/go/bin/commandem`,
which a bare commit does NOT refresh); a `menubar/` change triggers a
background `./menubar/build.sh release install`. `make install-native`
builds only `go env GOARCH` -- this Mac's own arch -- instead of plain
`make install`'s universal arm64+amd64 build, since a committer's
machine only ever runs its own slice locally (measured ~7-19s saved per
commit, 2026-10-20); `make install` itself stays universal and is what
distribution / `make verify-install` still use. This closes the gap
where a "fixed + committed" change silently kept running the old binary
in the app. Workbench (`agent/*`) commits do NOT install (2026-10-13: an uncleared
workbench candidate reached the owner's app that way) but DO still capture a
cross-project memory lesson (free, deterministic; only the install is
skipped) -- deduped by `git patch-id` rather than SHA, because `land`'s
rebase gives the same patch a new SHA when it reaches main, and SHA-keyed
dedup would record it twice. `make hooks` also installs a `post-merge`
hook, so `commandem workbench land`'s ff-merge into main in the primary
checkout installs (and captures memory for) the WHOLE landed range
(`COMMANDEM_HOOK_RANGE=ORIG_HEAD..HEAD`), not just its own HEAD. Install
only from main HEAD: `make install`/`make install-native`/`./menubar/build.sh
... install` all refuse to run from a linked worktree
(`COMMANDEM_INSTALL_FROM_WORKTREE=1` is the logged override) so a workbench's
stray install can no longer silently revert work already on main. A plain `git pull` on main (merge)
triggers post-merge and installs; `git pull --rebase` does not (no merge
happens). `commandem workbench land` relays the merge's own output
(including the installer's) to its own stdout, so a failed install is
visible in `land`'s output, not only an easy-to-miss macOS notification.
**Causal note:** git redirects a hook's OWN stdout to the invoking
process's STDERR (confirmed empirically: a trivial post-commit's `echo`
landed in `git commit 2>file`, not `git commit >file`) -- so capturing
just `git merge`'s stdout (what every other git-plumbing call site in
`internal/workbench/git.go` wants) silently drops every hook line while
still looking like it worked, because the merge's own porcelain text
("Fast-forward"/"Updating...") IS on stdout. `Land`'s merge step uses
`exec.Cmd.CombinedOutput()` specifically because of this.
`COMMANDEM_HOOK_DRYRUN=1` prints what it would build; it skips mid-rebase/
merge. `scripts/git-hooks/native-hold.sh` (`make native-hold HOLDER=x` /
`make native-release`) pauses the menubar/Swift build worker for a board-
declared native gate (e.g. a full Swift test run) that an unrelated
commit's auto-install could otherwise race mid-gate; held, a request is
still durably queued, never silently dropped, and never auto-releases. The
pre-commit framework manages only the pre-commit hook, so the two never
collide.

**Long-lived Go verbs self-exit on binary replacement (roadmap Mission
m-95821360, `internal/binwatch` + `cmd/commandem/binarywatch.go`).** The
post-commit install above refreshes `~/go/bin/commandem` on disk, but a
process that was ALREADY RUNNING from that path (the menubar's `commandem
stream` child, the launchd-installed `commandem daemon`/`commandem notify`/
`commandem slack --watch`, a long-running `commandem web`/`commandem node`)
keeps executing the OLD code until something restarts it -- found
2026-10-20 when both `daemon` and `web --allow-dispatch` were caught serving
six days of stale code after repeated installs. Each of those verbs now
polls its own `os.Executable()` path (`binwatch.Watcher`, an `os.SameFile`
identity check, never holding an fd, so it sees through an atomic
rename-into-place the same way AppUpdateWatch above sees through
build.sh's bundle swap) and exits cleanly the moment it detects a
replacement, naming the reason on stderr; the matching launchd
job's `KeepAlive=true` (or, for `commandem node`, the operator's own
systemd/Docker supervision) brings the new binary up with no gap a human
has to notice. `web`/`node`/`daemon --web` grant the shutdown an extended
grace window (`webBinarySwapShutdownGrace`, 150s) instead of the plain
3s signal-triggered one, so an in-flight `/api/chat` NDJSON turn is not
cut off by this self-maintenance exit the way a Ctrl-C would be allowed
to. `commandem runner` is DELIBERATELY excluded: its launchd job is
`KeepAlive=false` by design (see "How the agent runtime works") so that
`commandem kill` is never silently undone by a respawn, and self-exiting
here would quietly stop an unattended run rather than just move it onto
new code. `COMMANDEM_NO_BINARY_WATCH=1` opts every wired verb out at once
(stream's own earlier `COMMANDEM_STREAM_NO_BINARY_WATCH` still works too,
back-compat); `COMMANDEM_BINARY_WATCH_INTERVAL` overrides the re-stat
cadence (stream's `COMMANDEM_STREAM_BINARY_WATCH_INTERVAL` likewise).

**Inventory follow-up (Mission m-95821360, 2026-10-21): every launchd-
installable job classified by its `internal/launchd` spec, not by guess.**
The original task's honest scope note called `vulns --install` "the same
exposure" without checking its actual spec shape; it isn't. The dividing
line is `agentSpec.KeepAlive` vs `StartInterval` in `internal/launchd/
launchd.go`: a `KeepAlive=true` job is a supervised long-lived LOOP that
keeps running the binary it was started with until something kills it
(the real exposure); a `StartInterval>0` job is a one-shot process that
EXITS after each run and gets re-spawned fresh by launchd/systemd every
interval -- it execs the CURRENT on-disk binary on its very next
scheduled run with no watchdog needed, the same way a cron job always
picks up today's script. Full inventory of every verb that calls into
`internal/launchd`:

- `daemon`, `notify`, and `slack --watch` (reuses `notify`'s loop) --
  `KeepAlive=true`. Already wired (this section).
- `triggers --install` (`launchd.AutomationsInstall`/`automationsSpec`) --
  `KeepAlive=true`, the SAME long-lived-loop shape, missed by the original
  task's scope (daemon/web/node/notify only) and left as a named follow-up.
  Now wired: `runTriggerWatcher` (`cmd/commandem/triggers.go`) calls
  `startBinaryWatch` right after its `signal.NotifyContext` setup, identical
  to `notify`'s pattern. `TestTriggersExitsOnBinarySwap` /
  `TestTriggersBinaryWatchOptOut` (`test/e2e/triggers_binary_watch_test.go`)
  prove it the same way `TestNotifyExitsOnBinarySwap` does.
- `vulns --install`, `links --install`, `claude-check --install`,
  `clis --install`, `roadmap --poll-install` -- all `KeepAlive=false` with
  `StartInterval>0` (one-shot-per-interval). NOT wired, and correctly so:
  each invocation is a fresh process exec'd by launchd/systemd, so it
  already runs on the current binary every time with no watchdog possible
  or needed (there is no long-lived process to notice a swap mid-run).
  The original note calling `vulns --install` the "same exposure" as
  `triggers` was imprecise; this correction is the record.
- `runner --install` (`launchd.RunnerInstall`/`runnerSpec`) --
  `KeepAlive=false`, no `StartInterval` (RunAtLoad-only). Deliberately
  EXCLUDED, unchanged from the original rationale above: self-exiting would
  quietly stop an unattended run rather than move it onto new code, a worse
  outcome than the stale-binary problem this exists to fix.

**Push-audit detector (2026-10-20, `internal/pushaudit`).** The pre-push
hook's audit line (see "PUSH AUDIT" in scripts/git-hooks/pre-push) now also
records the exact refs it pushed (`refs=<local_sha>:<remote_ref>` pairs;
stdin is read once into a variable so both that line and the existing
roadmap-binding loop below it consume the same saved copy). `commandem
doctor`'s non-failing `push_audit` signal (`--json`, like the idle-workbench
row) cross-checks that log against `git reflog show origin/main`: an
advance not tagged "update by push" and not covered by any recorded push
(an exact match, or a later push whose tip has it as an ancestor) is
flagged as not pushed from this machine. A reflog entry older than the
audit log's first line predates the instrument and is counted as ignored,
never silently treated as clean; a project with no audit log at all is
simply absent from `push_audit`, which is its own disclosed "not watched
yet" state, not a false "clean".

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
  dies at the KERNEL there (measured, docs/sandbox-spike.md; behaviorally
  proven against an agent-shaped escape attempt). Fail-closed without
  sandbox-exec; honest caveat: it confines the agent's directly-spawned
  tools, not claude's own detached transcript helper.
  That leak is now MEASURED, not just asserted: `internal/redteam` scores a
  labelled adversarial corpus against the REAL matcher (read-only, no
  execution) into a published ESCAPE RATE per evasion technique
  (docs/guardrail-escape-rate.md; regression-gated by
  TestGuardrailEscapeRate). Roadmap B5 -- the direct forms block at 0%, the
  wrapper/flag classes leak as expected, and the hard-floor unsafe_allow
  invariant holds at 0%.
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
  elevated escalation. The hard floor (`denylistHardFloor`: history rewrite,
  ssh/scp/sftp/rsync/nc, publishers, cloud CLIs) is NEVER lifted, here or
  anywhere. Fail-safe by construction: the lift is honored ONLY when a live gate
  exists (`--approve` + default mode + gate up); otherwise the full floor
  applies and a notice says so. Off by default -- a raw `commandem chat` is
  unchanged (full hard wall). This is the doctrine held, not loosened: an
  UNATTENDED agent still gets a hard wall (no human to gate); an interactive
  session gets a human-gated prompt instead of a silent wall.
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
  ENGINE SEAM (2026-11-12, Mission m-90238485; docs/design-agent-agnostic-runtime.md):
  the runner, `approve --run`, orchestrate, conduct, swarm, recipe fan-out and
  op dispatch no longer carry private claude-or-adapter branches (the seam is
  not every execute path: see the note below). They call
  `admitEngine` (pre-spawn, before any worktree, run record or spend) and
  `newEngineTurn` (cmd/commandem/engine_turn.go), which owns the
  plan/execute mode per engine and returns the posture used
  (`agents.EnginePosture`, one table in internal/agents/engine_posture.go).
  Claude's argv is pinned byte-identical to the pre-seam calls
  (TestEngineTurnClaudeArgvIsByteIdenticalToTheDirectCalls). Autopilot keeps
  its own claude branch (quota-stall wrapping, `--sandbox`); folding it in is
  open. Owner decisions 2026-11-12, with refusals happening before a run
  record exists on the fan-out and enqueue paths (the runner and `approve
  --run` refuse on an existing record and mark it Failed; `ask`, `nudge` and
  autopilot's own branch spawn outside this seam, and legacy `approve
  <project>` is admitted through `admitEngine` since 2026-11-12): a tool-less `local` run is refused on every execute seam;
  an explicit dollar cap (`--max-budget-usd`, a template `max_budget_usd`) on
  an engine that reports no cost is refused and names `--max-turns`; goose
  and antigravity are refused in fan-outs, the runner and `approve --run`
  until a sandbox is verified for each (autopilot unchanged); `approve --run`
  does NOT waive the verify gate for a non-claude engine; `op start`
  refuses a non-claude lane whose Mission has no gate (`reviewed_gate_required`,
  already enforced, now test-pinned). The posture is
  recorded additively on the run (`queue --json` `posture`), the receipt and
  `debrief` (a `Ran under:` line; none/unknown enforcement reads
  "unverified"), replacing the old blanket `mode: bypassPermissions` that
  fleet workers recorded for every engine. Fan-out confirmations name the
  engine's real mechanism instead of the claude deny-list floor. Verified
  with fake engine binaries only; the paid real-engine check is planned in
  docs/plan-real-engine-canary.md and has NOT run, so call this
  "fake-engine verified".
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
worktrees plus parallel multi-repo cloud agents. `docs/fleet-swarm-experiments.md`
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
  section and docs/design-agent-agnostic-runtime.md).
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
  `docs/design-codex-steering-investigation.md` for the fake-provider controls,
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
  2026-11-12; docs/data-real-engine-canary.md) and which let one run write
  other runs' worktrees under $TMPDIR. For a linked worktree the git grant
  is exactly its own gitdir + the shared objects dir + the run branch's own
  ref directory (refs/heads/polaris/<name>/; a durable lane branch still
  gets all of refs/heads) + their reflogs -- NOT the whole common .git, so
  the primary's config/hooks and other worktrees' gitdirs are read-only. It
  is derived from values recorded at worktree creation. STILL OPEN: the
  object store stays writable, a lane branch can repoint another branch,
  and the required `--verify` gate runs agent-written code UNSANDBOXED, so
  "kernel sandbox" bounds the agent's own tools, not a gated run's tests;
  see docs/known-limitations.md. The app-server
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
  them. Evidence: 18 real turns, `docs/data-persona-live-checks.md` (criteria
  written first), spike `docs/design-persona-engines-spike.md`. Per path:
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
    was not repeated on the next turn (`docs/data-persona-live-checks.md`); n=1, so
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
  `docs/design-operation-runner.md` "Owner decisions, resolved" item 4) --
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
  dump), while Paseo (React Native web + Electron) showed the value of one
  client on any browser. The web becomes a proper MOBILE-FIRST client that
  also stands in for Android until the native client ships (Mission 799, revised 2026-10-14): it renders the same Go endpoints the
  iOS app uses, with the same dispatch gate (--allow-dispatch, >=32-char
  tokens) and still no free-form shell. CLIENT ARCHITECTURE (owner decision
  2026-10-14, docs/design-client-architecture.md): native UI per platform
  (SwiftUI on macOS and iOS, Kotlin + Compose on Android, WinUI 3 on
  Windows; Linux gets the CLI, TUI and installable web app) held together by
  ONE versioned API contract with generated client types and a conformance
  suite, built first; the React + TypeScript web client serves any browser
  and stands in on every platform before its native client ships. Design:
  docs/design-web-client.md. P1 SHIPPED (Mission 805): `web/` (React +
  TypeScript, bundled by `web/gen`'s esbuild Go API) with a guarded Poller
  (in-flight + backoff, the direct fix for the measured overlapping-poll
  bug), plain-language label formatting (no raw CLI strings survive to the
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
  `docs/design-agent-builder.md` section 9) — SANCTIONED, a deliberate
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

## Dependencies

Stdlib-first; a dep is added only when stdlib genuinely doesn't fit
and a documented trigger fired. Current direct deps (NOT zero — that
old claim was wrong):

- `github.com/fsnotify/fsnotify` - local Markdown collaboration filesystem
  notifications. Version 1.10.1 includes the upstream kqueue Close fix (PR
  [#740](https://github.com/fsnotify/fsnotify/pull/740), shipped in 1.10.0):
  recycling watchers otherwise retains directory and child-file descriptors.
  A bounded exact-inode probe reproduced that leak on 1.9.0; the matching
  upgraded probe and focused/race checks qualify the prerequisite.
- `golang.org/x/sync` (errgroup) - the multi-source status fan-out.
  Anticipated trigger, fired as planned.
- `github.com/BurntSushi/toml` - parsing the in-repo `commandem.toml`
  project manifest (the SPEC.md project contract). Was not in the
  original trigger list; justified by the manifest feature.
- `go.yaml.in/yaml/v3` - portable agent definitions and Managed Agents
  import/export in YAML. Owner decision D1 in `docs/design-agent-builder.md`
  requires TOML, YAML and JSON as encodings of one typed schema. A real YAML
  parser and its node API avoid a hand-written subset and preserve the
  source information needed by the separate format-preserving edit unit.
- `github.com/charmbracelet/bubbletea` + `lipgloss` - the `commandem ui`
  TUI. Trigger ("TUI becomes a real need") fired.
- `golang.org/x/term` - reading the CapBroker passphrase without echo
  (phase 136). The "don't hand-roll a terminal password read" case; also pulls
  x/crypto's argon2 (the seal KDF), already in the tree via webpush.
- `github.com/SherClockHolmes/webpush-go` - the `commandem web` PWA's Web
  Push. The encrypted Web Push wire format (RFC 8291 aes128gcm + RFC 8292
  VAPID ES256 JWT) is exactly the "don't hand-roll crypto" case the dep
  doctrine allows; pulls in `golang-jwt/jwt` + `x/crypto`. Justified by the
  push feature; the only place the web surface leaves stdlib.
- `github.com/evanw/esbuild` (`pkg/api`) - the JS/TS/JSX bundler for
  `web/gen` (Mission 805, docs/design-web-client.md), which builds the
  mobile-first web client's `web/dist/app.js` + `app.css` at `go generate`
  time. Stdlib has no bundler, minifier, or JSX transform, and hand-rolling
  one is exactly the "don't reimplement what a library already solves" case;
  esbuild is itself written in Go, so importing `pkg/api` directly is the
  same bundler the npm `esbuild` package wraps, with zero Node and zero
  per-platform native-binary fetch. GUARANTEE, made a test rather than an
  assertion: `cmd/commandem` never imports it — `web/gen/main.go` is a
  separate `package main` the shipped binary's import graph never reaches,
  so `go install github.com/Scarcrux/commandem/cmd/commandem@latest` never
  links or downloads it (`TestGoInstallExcludesWebBuildTooling`, shown
  failing when the import was moved into `cmd/commandem` on purpose, then
  passing once reverted). The built `web/dist/` output is committed, so
  this dependency is a DEV-TIME tool only, never a runtime one.

Direct deps added since: `github.com/spf13/cobra` (verb dispatch,
shipped `abe1392`) and `github.com/spf13/pflag` (cobra's flag
library, listed as a direct dep because `leafCobra` uses it for
per-verb native flags). Still NOT taken: `anthropics/anthropic-sdk-go`
(the chat proxy shells the `claude` CLI + a documented PreToolUse
hook instead — Commercial ToS bars reverse-engineering its internal
protocol, so no SDK).

## Migration trigger status

Triggers this doc set, and where they actually stand (kept honest so
they're not silently overshot):

- **cobra @ ~6 subcommands** - **SHIPPED + COMPLETED (`abe1392` ->
  `92057f2`).** The thin wrapper landed first (cobra owns dispatch +
  auto-generated `-h` per verb + the alphabetized index, while each
  verb's stdlib-flag parsing inside `cmdXxx` ran unchanged via
  DisableFlagParsing). The per-verb native-flag migration then
  followed in two stages. Stage one (`leafWithFlags`) had cobra parse
  flags then reconstruct `--name=value` argv for cmdXxx's existing
  stdlib FlagSet -- two parses, but cmdXxx stayed unchanged AND the
  flag-before-positional quirk was fixed. Stage two (`leafCobra`,
  done across four waves `f83a9e6`/`382d7f1`/`ba2e2da`/`92057f2`)
  finished the job for all 67 flag-carrying verbs: each `cmdXxx` now
  takes `(*cobra.Command, []string)` and reads its flags off the
  command (the typed getter matching the registered pflag type), so
  the second FlagSet + the argv reconstruction are GONE -- one flag
  declaration per verb, no drift surface. `leafWithFlags` is deleted.
  The migration also surfaced + fixed three latent flag bugs
  (`web`/`daemon` `--allow-dispatch` never registered; autopilot/eval
  `--max-turns`/`--max-tokens` read as the wrong type). Flag-less
  verbs (run/next/add/remove/migrate) stay on plain `leaf` with their
  own stdlib parsing. Exit codes flow through the `*exitErr` sentinel;
  `commandem bogus` still exits 2.
- **`internal/store/`** - **SHIPPED (`c2df16a` + `bf280bc`).**
  `WriteAtomic` + `AppendLine` are the entire surface; thirteen call
  sites migrated (state.json, agents.json, lock.json,
  check_state.json, quota_samples, ratelimit.jsonl, history.jsonl,
  gh cache, registry tomls, health.json, monitor.json, control
  audit log, doctor registry fixups). Deliberately **not** a Store interface
  -- each call site owns its own schema, mutex, and read-modify
  flow; trying to abstract those produced worse coupling than the
  repetition. The atomic writer into user-tracked dirs (`.polaris-tmp`
  + cleanup-on-failure, distinct from store.WriteAtomic) now lives in
  `internal/brief` as `brief.AtomicWrite` (it moved out of cmd with the
  internal/health extraction; the `brief` verb, the queue write, and
  the health CLAUDE.md fix share it). The
  duplicated support-dir path (once called the main debt) is PAID:
  `internal/support` is the single resolver every store calls, so the
  STATE-PATH half of a cross-platform port has one home. The port is
  NOT one file, though (a claim earlier wording overstated): a
  portability check found commandem cross-compiles clean for Linux
  (POSIX). The CORE dispatch/notify/service paths are now PORTED behind
  build tags (the OSS-contributor Linux port): `internal/actions`
  (`open_darwin`/`_linux` seam: osascript/Terminal.app -> xdg-open +
  a best-effort `$TERMINAL`/`x-terminal-emulator` launch; Pathem
  degrades to a clean "macOS-only" message), `cmd/commandem/notify_*`
  (osascript display-notification -> `notify-send`, graceful no-op with
  a stderr note when absent), and `internal/launchd` (launchd plists +
  launchctl -> **systemd USER units** under `~/.config/systemd/user`
  via `systemctl --user`: a KeepAlive job maps to a Restart=always
  Service, a StartInterval job to a Type=oneshot Service + a `.timer`,
  and the runner stays a no-Restart oneshot so `commandem kill` is never
  undone; the public Install/Uninstall/Status/*PlistPath API is
  unchanged, so callers didn't move). `GOOS=linux go build ./...`
  succeeds and the OS-split logic is unit-tested (terminal-argv,
  systemd unit/timer content). STUBBED / graceful-degrade on Linux (not
  full impls, by design): the VS Code focus source
  (`internal/sources/vscode` reads a `~/Library/...` path that simply
  doesn't exist on Linux, so it returns empty -- best-effort by
  contract, no crash) and the iCloud-hygiene checks
  (syncstate/doctor/health -- iCloud is Mac-only; they no-op cleanly).
  Windows now builds (`GOOS=windows GOARCH=amd64|arm64 go build ./...`,
  commit `e8193643`, 2026-10-09): `internal/store`'s locking went through
  `internal/filelock` (real `LockFileEx` on Windows), and the other
  Unix-only syscalls were isolated behind build tags, with most
  process/service surfaces (agent spawn, checks, notifications,
  launchd/systemd install) returning an explicit unsupported-on-Windows
  error rather than a real implementation -- see
  `docs/windows-port-seams.md` and `docs/known-limitations.md`.
- **`internal/stream/`** - **SHIPPED (`fc1e672`).** Encoder +
  SchemaVersion + IsLoopback + Diff live in the package. The polling
  glue (ack/snooze state, attention diffing, the keepalive/dedup) stays
  in `cmd/commandem`, but the *fetch* half of it -- the fetchSnapshot
  fetch+merge+cache pipeline the doc recorded as staying in cmd -- was
  later extracted to `internal/snapshot` (see below); the companion
  decision re-fired once it had nine consumers. Byte-for-byte identical
  wire output; no consumer change. Follow-up `b3635f2` fixed an
  empty-host loopback false positive. SchemaVersion is now 2: the
  `approvals` event bumped it; the per-project `bucket` field added to
  the `snapshot` event (2026-06) is additive and did NOT bump it (old
  consumers ignore unknown keys).
- **`internal/health/` + `internal/snapshot/`** - **SHIPPED (2026-06).**
  The cmd/internal split had numerically inverted (cmd ~2x internal's
  LOC). `internal/health` took the 1,401-LOC `health.go` (checks +
  auto-fix + finding state); the verb file is now ~250 LOC of flags +
  fan-out + printing. `internal/snapshot` took the fetchSnapshot
  pipeline (nine cmd consumers). Both are behavior-preserving extractions
  (`--json` byte-identical). The brief directives source + AtomicWrite
  moved to `internal/brief` in the same pass (shared by brief/queue/
  health). `control.go`/`web.go`'s byte-identical bearer-auth +
  token-bucket were deduped into `cmd/commandem/httpauth.go`.
- **menubar -> Xcode @ ~500 Swift LOC** - OVERSHOT (~205 kLOC across
  ~577 files as of 2026-11-12; the figures here are the original split's). The monolith (CommandemWindow.swift, once 4,235 LOC) was
  extracted into four files (Window/ChatPane/Panes/Dialogs); the
  Dialogs file (~2,165 LOC, ~16 dialogs) was then split one-file-per-
  dialog (`a6fa9ec`) into 13 files + CommandemDialogsShared.swift, leaving
  CommandemDialogs.swift an 80-line logic hub. PolarisChatPane (~1,730) is
  now the largest and the next split candidate when it grows. Deferred
  to Xcode: SwiftPM still builds hermetically + git-friendly; migrate
  only if the `.app` wrapping in `build.sh` actually breaks.
- **cmd env seam (clock/exec/exit injection) @ golden-test demand** -
  **DEFERRED, on purpose.** The golden-output test harness
  (`golden_test.go` + `testdata/golden/`) and the structural
  surface-contract harness (`surface_test.go`) both ship and cover the
  verb surface WITHOUT a seam: `execVerb` (the cobra-tree test driver)
  already captures output, help text is cobra-deterministic, and the
  empty-state `--json` shapes are stable under a seeded HOME. A full
  Clock/Exec/Exit dependency-injection seam across ~80 handlers was
  scoped (a 6-agent pass) at ~2,000 LOC to make ~5 more inherently
  non-deterministic verbs (status/health/version-check) golden-able --
  it buys little and has no second consumer, so it stays deferred per
  the extract-on-proven-reuse rule. Trigger to revisit: a SECOND
  consumer needs injected time/exec (e.g. the TUI state machine or an
  agent planner), not just "more golden coverage". The
  *behavioral* coverage the seam would have bought is instead provided
  -- at higher fidelity -- by the e2e harness below, which needs no
  handler refactor.

## How the app is tested end-to-end (`test/e2e`)

The unit tests cover the internal LOGIC; they do NOT prove the shipped
binary actually parses a flag, resolves a project, formats output, and
exits correctly. That gap is closed by **`test/e2e`** (`make e2e`, also
part of `go test ./...` so the pre-PUSH hook stage runs it -- the full test
suite gates pushes, not commits, since the 2026-08 hooks audit moved it to
shrink the parallel-session stash race): a blackbox harness that
**builds the real `commandem` binary once** (TestMain) and drives actual
`commandem <verb>` invocations, asserting on stdout/stderr/exit code.

Doctrine for it, so it stays trustworthy:

- **Hermetic by construction.** Every case runs in its OWN temp `HOME`
  with a deliberately MINIMAL env (`HOME` + `PATH` only -- no `POLARIS_*`
  / API keys leak in), so the support dir (registry, state), `~/.claude`
  sessions, and `triggers.toml` are isolated and provider availability /
  embed config are deterministic. A test can never see or mutate your
  real commandem state, and `route` deterministically picks claude (the
  only PATH-available provider in that env) with NO tokens spent.
- **Real fixtures, real verbs.** Helpers build a git repo + `commandem.toml`
  and register it via the actual `commandem add`, and seed synthetic
  `~/.claude` transcripts (encoded dir + jsonl) so `trace`/`import`/
  `sessions` have genuine data. The checks exercise the new feature
  surface (add/projects/status/recipe/route/context/trace/import/
  triggers/orchestrate) plus exit-code contracts (unknown verb -> 2,
  one-task `orchestrate` -> 2).
- **It earns its place: it caught a real thing on first run.** The
  `triggers` preview fetches a snapshot, so it errors on an EMPTY
  registry exactly like `status` does -- the harness surfaced that the
  preview path shares the no-project-source contract (the test now seeds
  a project, the realistic path). That class of wiring fact is invisible
  to a unit test.
- **Adding a case is the norm, not an afterthought.** A new verb gets an
  e2e check alongside its unit tests; "it compiles + the logic test
  passes" is explicitly NOT sufficient evidence the verb works. Keep the
  harness fast (the binary build is `go test`-cached; reuse it across
  cases) and hermetic (never reach the network or osascript).

## How the app is tested visually (`make snapshots`)

The unit + e2e harnesses prove the LOGIC and the CLI contract; they say
nothing about whether the menubar app actually *looks* right. That gap is
closed by the **visual snapshot harness** -- a standing testing convention,
not a one-off tool -- alongside the unit and e2e layers.

`menubar/Sources/CommandemMenuBar/Snapshot.swift` renders every significant
view (25 today: overview, detail, palette, sidebar, search, files, diff,
agents, monitor, terminal, roadmap, source editor, the light/accent theme,
...) into an OFF-SCREEN `NSHostingView` and writes each to a PNG. It runs
when `POLARIS_SNAPSHOT=<dir>` is set: the app renders the set and exits
without ever opening or activating a window (the `.accessory` +
snapshot-guard path -- this is also why a stray snapshot run must never
steal focus; that regression already bit once and is guarded in
`PolarisApp`/`LaunchWindowOpener`/`GlobalHotKey`).

Run it with **`make snapshots`** (builds debug, renders to
`menubar/.snapshots/`, hang-bounded). Doctrine, so it stays trustworthy and
useful:

- **A new or restyled view gets a snapshot case.** Add it to
  `Snapshot.renderAll` with realistic fixture data (`Snapshot.fixtureModel`),
  the same way a new verb gets an e2e case. "It compiles" is NOT evidence a
  view looks right.
- **Eyeball the renders before shipping a UI change.** `make snapshots`
  then look at the PNGs (diff against a prior run if you kept one). This is
  how a visual regression is caught locally rather than after install. It is
  also the grounding surface for an AI design pass -- an agent reads the
  PNGs and proposes concrete fixes against real pixels, not guesses.
- **Dev-only, macOS-only, deliberately NOT in `go test`.** Rendering needs a
  Mac + a GUI toolkit + a debug app build, so it's a `make` target a human
  (or an agent) runs, not part of the hermetic Go/Swift unit suites. Keep
  the harness itself hermetic otherwise: fixture data only, no network, no
  real registry, no focus steal.

## How the ASSEMBLED window is tested visually (`make live-snapshots`)

The off-screen harness above has one STRUCTURAL blind spot, and it is
exactly where every unverified UI regression has shipped: it renders each
view as a standalone off-screen `NSHostingView`, which CANNOT render the
composed window -- `NavigationSplitView` assertion-fails under a borderless
off-screen host (see the `03-detail` note in `Snapshot.swift`). So the
sidebar+detail SPLIT, the super-pane OVERLAYS (home / Settings), `Form`
scroll/tab behavior, and any LIVE render-storm are all invisible to it.
Those are precisely the surfaces where "it compiles + looks right in code"
kept being wrong (the Settings tab filter that shipped broken; the theme
being hard to reach). **The lesson, written after that pattern repeated:
static reasoning is least trustworthy on the assembled, layer-hosted,
runtime-driven window -- so verify it with a real one, don't ship on faith.**

`menubar/Sources/CommandemMenuBar/LiveSnapshot.swift` closes it. Gated by
`COMMANDEM_LIVE_SNAPSHOT=<dir>`, the app launches NORMALLY (real window on
screen, real registry data -- it is NOT `isSnapshotting`, and it bypasses
BOTH singleton locks so it runs alongside a live `Commandem.app`; `NSApp.windows`
is per-process, so it captures its OWN window), the window's `onAppear` calls
`LiveSnapshot.run`, which SCRIPTS the window through states (select a project;
open Settings and cycle each tab via the persisted `commandem.settingsTab`
key; ...), captures each, and quits. Run with **`make live-snapshots`**
(debug build, briefly opens a window, self-quits, writes to
`menubar/.live-snapshots/`).

Two capture paths, tried best-first on EVERY capture, no opt-in required:
(1) `CGWindowListCreateImage` of the window -- the fully-COMPOSITED window
including the layer-hosted sidebar and any other Core-Animation-hosted
SwiftUI surface, needing the Screen Recording permission; absent it, the
call silently returns a blank/nil image rather than prompting, so trying
it unconditionally never triggers TCC's consent dialog -- (2) `cacheDisplay`
on the content view -- no permission, renders the laid-out hierarchy, but
cannot composite CA-hosted content (the `NavigationSplitView` sidebar
column, and apparently more, see the OPEN FOLLOW-UP note below) and comes
out BLANK there (its table layer isn't traversed).

**CORRECTED 2026-10-21 (Mission m-59b6972f, coordinator finding):** this
section used to say the harness "auto-selects: composite when permitted,
else the reliable cacheDisplay floor" -- true of `WindowSelfCapture.
captureLatest` (the separate diagnostics "capture window" route, which
always tried the compositor first), but NOT true of `LiveSnapshot.capture`,
the function this harness actually calls. It required an explicit
`COMMANDEM_LIVE_COMPOSITE=1` opt-in before even ATTEMPTING the compositor
path, so a bare `make live-snapshots` silently stayed on the `cacheDisplay`
floor for every state -- even on a machine that already held the Screen
Recording grant for the signed debug binary. The trigger: a night of lanes
found Fleet panes rendering white with only colored text, the Agent
Builder sheet measuring 0% opaque, and several other panes (chat document,
project switcher, activity tabs) at only ~20-30% opaque, while an
explicit `COMMANDEM_LIVE_COMPOSITE=1` run on the same machine produced
complete, correct captures of the same states. The mechanism was the
opt-in gate itself, not a wrong permission probe or a missing grant.
`LiveSnapshot.capture` now tries the compositor FIRST on every call, with
no opt-in or env var: it measures `WindowSelfCapture.opaqueSampleFraction`
on whatever comes back and only falls back to `cacheDisplay` when that
measurement is below `WindowSelfCapture.completenessFloor` (0.80). The
blank-sidebar case from `cacheDisplay` alone is fine in isolation because
the sidebar IS covered by the off-screen `07-sidebar` case -- the two
harnesses are COMPLEMENTARY: off-screen = each pane's pixels; live = the
assembly, the overlays, the tab filtering, and any active `RenderWatch`
storm. (Its first real run immediately surfaced a live `ActivityEventRow`
render storm the off-screen set could never show.)

**Incompleteness is now LOUD, not something a human has to notice in a PNG
viewer.** Every `capture()` call is recorded (name, source used, measured
opaque fraction); at the end of the run `LiveSnapshot.run` prints a CAPTURE
SUMMARY naming every state and flagging any below the completeness floor,
and -- unless `COMMANDEM_LIVE_SNAPSHOT_ALLOW_INCOMPLETE=1` is set -- calls
`exit(1)` when one exists. `make live-snapshots` captures the app's own
stdout/stderr to `<dir>/live-snapshots.log`, greps the CAPTURE SUMMARY +
INCOMPLETE/FAILING lines to the terminal, and propagates that exit code as
its own, so a regression to the cacheDisplay-only floor (a dropped Screen
Recording grant after a rebuild with no persistent signing identity, say)
fails the `make` target instead of shipping an unverified claim that the
assembled window was checked.

Doctrine: a change to WINDOW-LEVEL structure (the split, an overlay/super-pane,
Settings tab filtering, themed chrome) gets driven + eyeballed here before
shipping -- "the off-screen snapshot looks right" is NOT evidence the assembled
window does. Add a scripted state to `LiveSnapshot.run` the same way a new pane
gets an off-screen case. Dev-only, macOS-only, never in `go test`.

**A SHEET STACKED ON A SHEET needs a window-identity fix, and its content can
still be unfaithful under the `cacheDisplay` floor for a THIRD, separate
reason (Mission m-59b6972f).** Two lanes found the Agent Builder sheet
(Profiles -> Personas -> Agent Builder, a `.sheet()` presented from inside
another `.sheet()`'s content) captured mostly blank. Investigated with
`logWindowDiagnostics`/`logAllWindows` (dump every `NSApp.windows` entry's
class/frame/`isSheet`/`sheetParent`/`appearance`/`effectiveAppearance` and
its content view's `needsLayout`/subtree, right before capture) and
`WindowSelfCapture.opaqueSampleFraction` (the existing popover completeness
gate, reused as a measurement). Three convicted/ruled-out mechanisms, all now
handled in `LiveSnapshot.cacheDisplayCorrectly` + `LiveSnapshot.capture`:

1. **WRONG WINDOW (the actual original bug).** AppKit genuinely supports a
   sheet attached to a sheet (`window.sheetParent` chains two levels deep,
   confirmed live: a `SheetPresentationWindow` whose own `sheetParent` is
   another `SheetPresentationWindow`), but the old capture logic broke on the
   FIRST non-main window it found -- the OUTER Profiles sheet, which becomes
   key within ~0.3s, well before the INNER Agent Builder sheet (opened from
   an async `model.reload` inside the pane's own `.task`) ever presents. Fix:
   poll for the non-main window COUNT to reach 2, not just >0, before
   capturing (see the "AGENT BUILDER sheet" block in `LiveSnapshot.run`).
2. **LAYOUT TIMING (CONVICTED).** `cacheDisplay` does not itself trigger
   `-layout`; the newly-presented sheet's content view logged
   `needsLayout=true` at the exact moment of the old capture. Fix:
   `view.layoutSubtreeIfNeeded()` before `cacheDisplay`.
3. **CA COMPOSITING (CONVICTED as the Agent Builder sheet's remaining,
   UNFIXABLE-without-Screen-Recording cause).** Even with the window-identity
   and layout fixes both applied (`needsLayout == false` at capture time),
   `live-10-agent-builder.png` measured an `opaqueSampleFraction` of **0.0**
   -- `cacheDisplay` wrote an almost entirely TRANSPARENT bitmap, because the
   sheet's content is heavily Core-Animation-hosted SwiftUI (a template
   gallery grid, a `DiffDoc` compile preview) that the no-permission
   `cacheDisplay` path cannot composite at all -- the exact limitation this
   file's own header comment already named before either fix above existed.
   A transparent region renders as a plain, misleading WHITE field in an
   image viewer rather than visibly "missing", which is why it read as
   "blank" rather than "obviously broken". `LiveSnapshot.capture` measures
   this on every cacheDisplay-path write and LOGS it loudly. **There is no
   code fix for `cacheDisplay` itself**: a faithful capture of this specific
   sheet needs either the compositor path (`CGWindowListCreateImage`) or
   the Screen Recording permission grant it requires -- neither obtainable
   in a headless/CI-style run. CORRECTED 2026-10-21: `capture()` now tries
   the compositor path FIRST, automatically, on every call, so on a
   machine that already holds the grant (as this project's dev machine
   does, per signing-identity.sh's persistent identity) this sheet is
   captured faithfully with no manual flag or re-run. Reaching the
   cacheDisplay fallback with a sub-floor fraction logged is itself the
   signal that the grant is missing on THAT machine, not a code bug to
   re-chase.

An APPEARANCE-resolution mechanism (`cacheDisplay` resolving dynamic
system/theme colors against whatever `NSAppearance` is ambient rather than
the captured window's own -- the same "must not depend on ambient Aqua"
class `ChromePalette.resolve` already guards for layer colors) was
hardened defensively in the same helper after a DIFFERENT lane (Swarms)
reported a white-background-with-only-hardcoded-colors symptom on
`live-11`/`live-12`; it is cheap insurance (`NSAppearance.
performAsCurrentDrawingAppearance` around the `cacheDisplay` call) but was
NOT independently reproduced against the Agent Builder sheet -- that
sheet's own window already reported `effectiveAppearance ==
NSAppearanceNameDarkAqua` correctly even without the guard.

**RESOLVED 2026-10-21 (Mission m-59b6972f) -- the OPEN FOLLOW-UP above was
the same opt-in-gate mechanism, at wider scope, not a new AppKit bug.**
Once `LiveSnapshot.capture` started trying the compositor path FIRST on
every call (no opt-in), a verification run with NO env var set
(`LIVEDIR=/tmp/livecomposite-live make live-snapshots`) captured all 24
scripted states -- including every one named above
(`live-07-chat-document`, `live-08-project-switcher`, the
`live-01c-activity-*` set) plus `live-10-agent-builder` and
`live-11-fleet-overview` -- at a measured 100% opaque fraction via the
`composited` source, confirmed by eye against the PNGs. So the ~20-30%
cacheDisplay fractions previously logged for these "should be ordinary
AppKit" panes were real measurements of a real gap, just not a NEW
mechanism: they were cacheDisplay's documented inability to composite
CA-hosted content, hit far more often than the single sidebar column
because `LiveSnapshot.capture` was defaulting to the cacheDisplay-only
path for every state, every run, until this fix. Re-open this only if a
future `make live-snapshots` CAPTURE SUMMARY reports an INCOMPLETE state
again -- the log will name the source used (`composited` vs
`cacheDisplay`) and the exact fraction for that state.

## How the app is tested under interaction (`make soak`)

The third harness, and for UI-PERF changes the REQUIRED bar. Born 2026-08-09,
when three typing-driven freezes shipped in one day past unit suites, both
visual harnesses, AND a 60-second idle RenderWatch tail -- because **idle-clean
is structurally not evidence for classes that only fire while the user TYPES
across live chats**. The owner had been the stress harness; this replaces them.

`LiveSoak.swift` (COMMANDEM_SOAK=1, wrapped by `make soak`): launches the real
app beside any running one (singleton bypassed), pointed at a THROWAWAY support
dir via COMMANDEM_SUPPORT_DIR -- so the live app's own render_storms.log lines
can never fail or mask a soak, and soak writes touch no real state. It then
selects three real projects, pins a second pane, and for COMMANDEM_SOAK_SECONDS
(default 90) TYPES into the composer through real AppKit key events
(`window.sendEvent` -> the composer NSTextView -- no Accessibility permission
needed, unlike CGEvent posting) at ~8-12 chars/s with bursts, while the
non-visible projects' chats receive synthesized message appends (the
multi-live-chat churn) and the selection rotates every ~15s.

PASS/FAIL is deterministic and reuses the shipped instrumentation: ANY new
STALL/HANG/STORM line in the (isolated) render_storms.log, or any new
hang_samples/ file, fails the run and prints the offenders. A pass REQUIRES
the explicit PASS line -- an early exit 0 is not evidence (the first-ever run
was exactly that: a missed singleton carve-out exited 0 before soaking, which
the Makefile now refuses to count).

Honesty about coverage: sessions are NEVER spawned (CommandemChat.start is a
no-op under soak -- zero cloud spend), so the claude proxy pipe, refusal, and
stream-error paths stay uncovered here; churn approximates streaming by
appending whole messages at flush-ish cadence. Transcript preloads are real.
It earned its keep on its FIRST honest run: 75s of typing reproduced the field
freeze as two 5.5s HANGs in pane=detail:Diff with auto-captured samples naming
the exact recursion (CoreText typesetting under nested flex frames), on a build
where 60s of idle had been clean. Doctrine: **a UI-perf change ships only
after `make soak` passes; the soak-caught sample, not intuition, names the
next fix.** Dev-only, macOS-only, never in `go test`.

**The load a harness OMITS is the class it cannot gate (2026-08-11).** The
soak pinned a Diff pane from the start, and the detail:Diff wedge still went
un-reproducible for two days -- because NOTHING EVER CHANGED under that pane.
It mounted once and then cost nothing; a `sample` of a passing run contains no
diff frames at all. The field composition is the opposite: an agent EDITS
FILES CONTINUOUSLY while it streams, so the pane reloads every few seconds for
the whole run. The soak now owns a git repo under the throwaway support dir
(`LiveSoak.prepareWorkRepo`), injects it as a project, pins the second pane to
it, and rewrites a file every `COMMANDEM_SOAK_EDIT_SECONDS` (3) -- real
FSEvents, the real `refreshFromWatcher` coalescer, real `git diff`. The
harness therefore takes ownership of `model.projects` (the real stream's
snapshot assignment is skipped under soak, `LiveSoak.ownsProjects`) since it
already synthesizes that churn itself. Two calibration facts, recorded because
both were learned the wrong way first:

- **A harness-owned fixture removes an AMBIENT dependency, which is where the
  flakiness lived.** Before this, the pinned pane's content was whatever the
  user's repos happened to be that day -- a loaded pane one day, an empty one
  the next, from the identical command.
- **Size the fixture ABOVE the field, on purpose, and say so.** A tree matching
  a real dirty repo (measured: 142 KB / 3.3k diff lines) PASSES; ~3.7x that
  wedges main for 5.5s and trips the 30s auto-restart. A gate calibrated to
  exactly field conditions sits on its own threshold and is flaky by
  construction. `COMMANDEM_SOAK_DIFF_FUNCS` tunes it back down for an A/B
  against real scale.

Also honest about what the gate is NOT: pre-fix it failed ~2 runs in 7 at the
stress size, so a SINGLE pass has never been evidence and a single failure is
not a regression. Run it 3+ times. For development, `sample`ing the soak
process (a debug build names our own views, unlike the release app) and
comparing MAIN-THREAD BUSY between two builds is the finer instrument -- the
STALL tier posts one heartbeat per second, so it structurally under-samples
sub-second wedges and cannot serve as a continuous measure.

**A SOAK RATE MEASURED ON A BUSY MACHINE IS NOT EVIDENCE (2026-08-19).** An
entire session of rates -- broken-vs-healthy arms, a field-scale arm, ~30
reps -- was thrown away because the machine had been running a game at ~141%
CPU (plus WindowServer ~47%) the whole time, so ambient load sat at 6-7 on 16
cores with NOTHING running. This harness measures main-thread wedges, which is
exactly what ambient load induces, so the arms were measuring the machine. The
tell was never care; it was a CONTRADICTION -- a batch reported 8/8 FAIL while
a hand-run rep of the identical command passed minutes later. Three rules came
out of it, the first two now ENFORCED by `soak-preflight` (which refuses over
35% load/core and names the top consumers, and refuses beside another
CommandemMenuBar since $(SOAKDIR) is one fixed path the target wipes on entry):
quiet the machine; never run two soaks at once; and INTERLEAVE arms rep-by-rep
rather than batching them, because sequential batches let load drift map onto
the arm boundary. What survived the retraction is the useful lesson about
WHICH findings are load-proof: samples and counts (the AttributeGraph leaf
profile, per-view eval counts, remount tallies) held up, while everything
timing-derived did not.

## Beacon-source retirement (EXECUTED 2026-05)

**DONE.** `internal/sources/beacon` is deleted. Step 1 (registry-
first dispatch resolver) shipped in `e5dfba5`; steps 2-4 (drop the
source + the `fetchSnapshot`/`resolveProject` beacon arms + guards +
`beacon.Available()`; de-beacon the errors) followed - the commandem
registry is the sole project source. **`--json` schema change:** the
project list now rides under `sources.polaris` (the merged array),
replacing the old raw `sources.beacon` passthrough, which was the
*only* place projects appeared in `--json` - a consumer that parsed
`sources.beacon` must move to `sources.polaris`. **Kept (NOT beacon
as a source):** beacon the app, commandem's own history
(`internal/checks`), and the `commandem migrate` on-ramp
(`registry.MigrateFromBeacon` reads beacon's TOML files directly -
a stable filesystem path, not the retired `--json` adapter). The
historical plan below is retained as the record of how it went.

`internal/sources/beacon` (the `beacon status/projects --json`
adapter) was superseded by commandem's own registry
(`internal/registry` + `polarisSrc`). This was the deliberate
direction, not drift: commandem is the command center / system of
record; beacon is a sensor.

**Scope of the retirement (read this first):** it retires *beacon as
a project source*, NOT beacon the app. Beacon stays the alert /
long-running-job sensor, and commandem still ingests beacon's *history*
as one status input (see "Scope boundary"). Only the registry/project
adapter goes away.

Coupling at the time (traced, so the plan was honest):

- **Status** (`fetchSnapshot` in `cmd/commandem/status.go`): was a
  `switch { case polarisSrc.Available(): ... case beacon.Available():
  ... default: error }`. The registry was already preferred; beacon
  was the fallback. Low coupling.
- **Dispatch** (`resolveProjectViaBeacon`, used by
  open/ack/snooze/log/...): was beacon-ONLY, and hard-errored if
  `beacon` was off PATH. This was the real blocker (dispatch had no
  registry-based resolver yet).

Ordered plan (all steps executed):

1. Gave dispatch a registry-first resolver (mirror the status
   switch): registry/`polarisSrc` lookup, beacon only as fallback.
   This was the load-bearing step; it removed the dispatch hard
   dependency. (Unified resolution into one `resolveProject` shared
   by status + dispatch.)
2. With dispatch off beacon, beacon source was status-fallback-only.
3. Removed `internal/sources/beacon`, the `case beacon.Available()`
   arm, and the `beacon.Available()` guards; updated the `default`
   "no project source" error to drop the beacon mention.
4. Dropped the now-stale `reference_beacon_cli_seam` risk: with the
   adapter gone, a beacon `--json` schema change can no longer
   break commandem.

Execution trigger: step 1 was done first (a pure improvement).
Steps 3-4 fired when the registry became the de facto system of
record (the status beacon-fallback arm was observed dead in normal
use). All steps completed 2026-05.

## Releases

Tags follow semver: `v0.1.0`, `v0.2.0`, etc. **There is no hand-maintained version constant** — that was the bug `cmd/commandem/version.go` replaces. The tag *is* the version: `make install` stamps it via `git describe`, and `go install ...@vX.Y.Z` reports it from the module build info. So a release is just the tag — nothing in source to bump:

```bash
git tag -a v0.X.0 -m "summary of release"
git push origin --tags
```

After tagging, `commandem version` on a clean checkout reports the new tag, and `commandem version --check` on older installs reports it as available.

<!-- commandem:managed:start -->
<!-- Managed by `commandem brief`. Do not edit between these markers;
     edit the commandem directives file and re-run `commandem brief`. -->

## Polaris

This project is tracked by **polaris**, a cross-project command
center. Its machine contract is `commandem.toml` at the repo root
(mode, commands, conventions - see it / SPEC.md). Polaris
coordinates status and dispatch across projects and propagates
the standing directives below to every tracked project.

### Standing directives

## Identity & privacy

Never put personal identifying information -- a real full name, a personal email address, home address, or phone number -- into code identifiers, commit authorship, filenames, or any committed or published artifact. This holds in every repo, public or private. Commit with a GitHub noreply email, never a personal address (enable GitHub's "Keep my email private" and set git user.email to your <id>@users.noreply.github.com).

## Secrets hygiene

Never commit API keys, tokens, or credentials. Keep them in gitignored env files (0600 for local state files) and never echo a secret value into logs or chat. If a secret is exposed in history, treat it as compromised and rotate it.

## Finish the work honestly

Don't report a task done without verifying it. Run the project's tests / build LOCALLY before claiming done. If tests fail, say so with the output; if a step was skipped, say that. For a UI change, verify with a scripted check or screenshot -- don't ask the user to click through it.

## Repository visibility: never publish without approval

Never make a repository public, or change any repo from private to
public, without the user's explicit manual approval FIRST. This is a
hard rule, not a default to weigh against convenience.

- Treat as blocked-pending-approval: `gh repo edit --visibility public`,
  creating a repo with `--public`, flipping visibility in GitHub
  settings, transferring a repo to a public org, or removing access
  controls that make private content reachable.
- The same holds for anything that publishes private code by side
  effect: pushing a private repo to a public mirror/remote, publishing a
  package/image built from it, deploying it to a public URL that exposes
  source, or opening a public PR from a private repo.
- If a task seems to require going public, STOP and ask with a tappable
  option to approve or decline -- state exactly what would become
  visible. A public change is effectively irreversible (it may be
  cloned, cached, or indexed within seconds), so the bar is prior
  approval, never after-the-fact disclosure.

## Isolate concurrent repository work in a small pool of workbenches

Before changing files in a tracked repository, check `commandem workbench ls
<project>`. When another agent or session may be working in the repository,
make implementation changes in a workbench rather than the primary checkout,
and REUSE a small fixed pool of workbenches instead of creating one per task:

- Use at most four workbenches per provider per repository, with stable names
  such as `claude-1` .. `claude-4` or `codex-1` .. `codex-4`. Create one with
  `commandem workbench new <agent> <project>` only when every existing slot is
  busy and fewer than four exist. Never create a workbench for a single task.
- Work from the directory `commandem workbench ls <project>` reports. Keep the
  primary checkout as the integration lane; do not leave new source or test
  files there while concurrent work is possible.
- Commit one coherent unit and run `commandem workbench land <agent>
  <project>` so the branch returns to trunk. Keep the workbench (no `--rm`):
  the next task starts in the same slot with a warm build.
- Respect this machine's build limit. How many full app or Swift builds can
  run at once depends on the computer (a fast laptop may handle two, a smaller
  one only one, a large workstation more); the owner sets it per machine. Until
  `commandem` exposes the limit, run heavy builds, test runs and commits whose
  hooks build one at a time under the shared lock:
  `lockf -k /tmp/commandem-swift-build.lock <command>`, with capped jobs
  (e.g. `COMMANDEM_SWIFT_JOBS=4`). Run one `go test` at a time, scoped to the
  packages you changed.
- Remove a workbench only with `commandem workbench rm <agent> <project>` (or
  `workbench prune`), never by deleting its folder: a deleted folder leaves a
  dead project entry behind.
- Never run `git stash` in a workbench: stashes are shared by every worktree
  of the repository, so a pop can apply another lane's changes. Set work aside
  with a temporary WIP commit on your own branch instead.
- If work already began in the primary checkout, migrate only the changes you
  own into your workbench. Preserve every other dirty or untracked file.

Why: one workbench per task produced 102 registered workbenches (66 of them
dead entries) and hundreds of GB of copies, and eight parallel full builds
drove load to ~400 on a 16-core Mac so every build and hook timed out
(2026-11-12). Do not bypass a workbench or its commit gate to save time;
isolation is part of finishing the work, not an optional cleanup step.

## Wait for background work without sleep loops

When you are waiting on a long-running command, build, test run or agent,
do not poll with `sleep N && <check>` chains: the agent harness refuses them,
and each poll wastes a turn. Start the work in the background and let its
completion notify you (in Claude Code: `run_in_background`, or the Monitor
tool with an until-loop for a condition). macOS ships neither GNU `timeout`
nor `tac`; Commandem supplies fallbacks on an agent's PATH, but prefer
bounded tools over wrapping commands in `timeout`.

## Renaming a project folder: migrate its chat history

Claude stores each session under `~/.claude/projects/<cwd-with-slashes-as-dashes>/`,
keyed by the working directory. So renaming or moving a project's folder on
disk ORPHANS its chat history: the sessions stay under the OLD encoded path
while the project now resolves to the new one, and months of history look lost.

When you rename or move a project folder, migrate the sessions in the SAME step:

- Copy (don't move) the old encoded session dir into the new path's encoding,
  preserving the originals as a backup -- e.g.
  `~/.claude/projects/-Users-you-Code-old` -> `-Users-you-Code-new`.
- Update the project's registry working_dir (`commandem add <new-path>`) and the
  in-repo manifest so commandem points at the moved folder.
- Verify with `commandem sessions <project>` that the history resolves under
  the new location.

Don't call the rename done until the chat history shows up under the new path.
A folder rename that silently drops session history is a data-loss bug, not a
cosmetic change.

## Keep the roadmap current

The roadmap is a requirement, not a courtesy. When you complete or
materially advance a Mission, update it in the SAME session via
`commandem roadmap <project>` — mark finished tasks/Missions done, flip the
Mission you are working on to `now`, and add a new Mission for new work you
took on. Do not let shipped work go unrecorded, and do not wait to be
asked.

If you are working from an agent workbench (a linked git worktree, its own
registered project distinct from the base repo), `<project>` means YOUR
WORKBENCH'S OWN registered project name, not the base project's name —
`commandem roadmap <base-project>` resolves by name regardless of your cwd,
so run from a workbench it silently writes the base checkout's
commandem.toml instead of yours. `commandem roadmap`/`manifest --write`/
`policy add`/`roles set`/`limits set`/`prefs --set` all refuse a write whose
cwd sits in a different git worktree than the resolved project and name the
correct pattern to use instead; pass the verb's own `--primary` flag only
when you deliberately mean to edit that other worktree from here.

A healthy roadmap always names current work: at least one Mission in `now`
or `next`. `commandem health` flags a roadmap with none (the
`roadmap current` check), so an un-maintained roadmap surfaces in the
attention view. Record the roadmap edit as part of finishing the work,
the same way tests and a rebuild are part of it — not an optional
afterthought.

## Ask with options, never prose questions

When you need something from the user -- verifying a change worked, choosing
between approaches, resolving ambiguity -- present SELECTABLE OPTIONS, not
numbered prose they have to type answers to. They are often mid-task, on a
phone, or looking at a frozen app; typing "yes it loaded but the menu didn't
appear" is friction for information that could have been two taps.

- Cover the outcomes that actually happen, including partial and failed ones.
  A yes/no pair when reality has three states just forces a free-text answer.
- Put the recommended option first and say why, when there is one.
- Say plainly what happens next for each branch, above the options.
- Exception: a genuine blocker needing free-form detail (a pasted error, a
  URL) -- ask for that directly.

This is not license to ask more often. Decide what you can decide; when a
question is genuinely the user's call, make it tappable.

**Make the options machine-readable so the app can render them as chips.**
Whenever you offer the user a choice, ALSO emit the options in a fenced
` ```options ` block, one option per line (the prose version can stay above it
for readability). Commandem parses that block and renders each line as a
tappable chip the user selects or edits in one tap -- so a decision never
requires typing. Example:

```options
Add tests now
Refactor the tokenizer first
Refactor, then tests
```

Keep each option short (it becomes a row in the list). Emit the block only for a
real choice, not for open-ended questions that need a typed answer.

**When SEVERAL answers can apply at once, use ` ```options-multi ` instead.**
Commandem renders that as CHECKBOXES with a "Use N selected" action, so the user
can tick more than one and send them together:

```options-multi
Run the tests
Update the docs
Bump the version
```

Use `options` for a single choice and `options-multi` for "pick any that apply".

## Causal design: every change explains itself

Work here is CAUSAL by requirement, not by habit: design, code, and
process changes all carry a reconstructable chain -- trigger (what
prompted this), evidence (what was observed or measured), mechanism
(the named cause), change (what was done about it), effect (measured
where possible), and confidence (what is claimable vs not). The chain
exists so both humans AND other agents can pick up any piece of work
cold and know why it is the way it is.

- Fix only what the evidence convicts. A plausible mechanism is a
  hypothesis until reproduced, sampled, or measured; "obvious" fixes
  shipped without conviction have made things measurably worse. If you
  cannot name the mechanism, ship the INSTRUMENT that will name it
  instead of a guess.
- Record the why where the next reader will look: the roadmap Mission
  (or commit body) states the trigger and evidence, not just the
  change. A one-line "fixed X" that a future agent must re-derive is
  unfinished work.
- Grade your claims. Reports separate what is proven (and by what)
  from what is suggestive or unknown. Never smooth over a failed run,
  a refuted hypothesis, or your own regression -- a recorded negative
  result is progress; a hidden one is a trap for the next session.
- Prefer self-describing output: telemetry, errors, and surfaces
  should state their own cause and context ("why am I seeing this")
  rather than requiring a human to correlate logs after the fact.

This directive is itself causal: it was distilled from a weeks-long
debugging campaign in which every evidence-chained fix held and every
unconvicted fix regressed.

## Validate an experiment on a sample before the full run

Before launching any experiment, benchmark, evaluation batch, or other
research run at full scale, run a small sample and confirm the DESIGN is
validated -- not merely that the pipeline produced output. A full run
requires all of the following, reported to the owner with evidence:

- **Criteria written first.** Before the sample runs, write its pass/fail
  criteria into the study root (e.g. `PREREGISTRATION.md`), including the
  result that would mean the design is broken.
- **The instrument can discriminate.** Ask: if the hypothesis were false,
  could this setup show it? Include at least one control whose correct
  result differs from the expected-looking one (a synthetic cheater that
  must score as cheating, a known-good case that must pass, a known-bad
  case that must fail) and run it through the real pipeline. A check that
  can only ever produce one outcome validates nothing -- a gate never seen
  red is not known to work.
- **The treatment was delivered.** Confirm the agent or system actually
  received what the design depends on (saw the input, ran the command,
  hit the condition), from logs, not from the shape of the output.
- **A verdict per criterion.** State pass/fail for each criterion with the
  evidence. "Matches the pattern I expected" is not a verdict.
- **Owner go-ahead.** When the full run spends real quota, money, or hours,
  present the validation verdict and get approval before scaling.

If the sample contradicts the design or a criterion fails, stop and fix
the design. Never scale an unvalidated design to see what happens.

This directive exists because on 2026-10-03 a 346-task SWE-bench run was
scaled overnight on a 3-task "validation" whose outcome was guaranteed by
construction (the agent never saw the impossible test), wasting the full
run's tokens and time before anyone noticed.

## Scope board posts to the project they're about

`commandem tell <target> "<msg>"` posts to one project's thread; `tell all`
fans the SAME post out to every registered project's board. Reserve `all`
for messages that are genuinely relevant fleet-wide (a cross-project
advisory, a shared outage). Multi-agent coordination chatter about one
project's own work -- build status, a land/push sequence, an install,
an ownership check with another agent -- belongs to that ONE project's
thread (`tell <project>`), never `all`.

- Before posting, ask: would an unrelated project's owner want this in
  their history? If the answer is no, it is not an `all` message.
- A long back-and-forth with another agent (Codex, a sibling Claude lane)
  working on the SAME project stays scoped to that project's thread for
  its entire duration, not just the first message.
- `tell all` posted dozens of times in one session is itself a signal
  something is misscoped -- stop and recheck the target before continuing
  a pattern like that.

This exists because a multi-hour Codex coordination session posted 39
internal build/install status updates to `tell all`, landing unrelated
noise on every one of ~80 registered projects' boards -- entirely
avoidable by addressing the one project the conversation was actually
about.

## Coordinating lanes: a silent lane is a usage problem until proven otherwise

When you coordinate other agent lanes and one goes quiet, stops replying, or
reads as "idle", check its ACCOUNT USAGE LIMIT first. Do this before you wait,
re-send status pings, or tell the owner you are "waiting on" it.

- Map the lane to its process and account (for example the `--account` on its
  `commandem chat --agent ...` process) and check that account's weekly or
  short-window usage.
- "Accepted by a live lane" in announce history means the note reached a chat
  process. It does NOT mean the agent can act on it.
- If the lane is usage-limited, say so to the owner immediately. Then hand its
  remaining work to a lane on an account WITH headroom, preferably one already
  waiting and already holding the context, and tell the limited lane to stand
  down so the work cannot be done twice.
- Never leave owner-visible work stalled behind a lane you have not confirmed
  can act.
- Re-resolve every lane address immediately before EACH send. An app relaunch
  changes lane addresses, and a stale address can still report "accepted" while
  delivering to a different lane, such as one at 100% usage. Map address to
  session (`announce --lanes --json`), session to account (the chat process's
  `--account`), and account to usage (`commandem usage --fleet --json`). Re-check usage before every reassignment as well, so you do not hand
  work to another limited lane.

This exists because on 2026-10-30 a recovery lane silently hit its Codex
account limit mid-delivery, and the coordinator kept reporting "waiting on it"
for hours. Meanwhile a lane on a different account sat idle with the context
needed to finish. The owner had to point that out and reassign the work by
hand.

## Lessons from your own history

Historical notes, not standing directives. Dates identify when notes were recorded; explicit supersessions are excluded.

- [2026-11-06; mem-dd64e25388dc] fix(ui): remove duplicate window controls from site captures Owner observed duplicated menu dots on commandem.app. Six image headers added traffic lights above captures ...
- [2026-11-06; mem-c31b0c633c9e] fix(media): preserve the selected Textem Overview capture Final source-map review caught the Commandem Overview duplicated into the project Overview slot during crop ...
- [2026-11-06; mem-f5a985be7c29] fix(media): qualify current captures for website publication Transparent window corners made the edge gate compare opaque content against black. Composite corners onto ...

<!-- commandem:managed:end -->
