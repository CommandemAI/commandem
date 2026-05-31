# Polaris roadmap

Living document. Update as items ship or scope shifts.

## Current state

**~v0.6.x — well past the original roadmap.** Polaris is a Go
single-binary CLI plus a Swift shell (menubar **and** a full desktop
window). The numbered phases below 1-16 are essentially all shipped
INCLUDING items that earlier read "DELIBERATELY NOT IMPLEMENTED"
(14c) or "adoption-gated, NOT scheduled" (the agents file family) --
both were built as user-authorized exceptions with their respective
guardrails honored by construction; see those entries for the
record. This section is the honest current picture, the SHIPPED
annotations below are the detail, and the cobra dispatch tree in
`cmd/polaris/cobracmd.go` is the authoritative command list -- this
doc summarizes, it does not enumerate (~33 verbs).

CLI surface (highlights, not exhaustive — see `polaris --help`):
- `status` / `stream` (+ `--listen`) / `ui` — attention-grouped view,
  buckets **needs attention / active / Idle** (display label; the
  internal token is still `quiet`). "active" is presence-inclusive
  (`rules.Focus`: open in VS Code or recent Claude/chat).
- Dispatch: `open` (claude/VS Code/Terminal), `run`/`stop`,
  `ack`/`snooze`, `log`.
- Agents/chat: `ask`→`approve` (dry-run-first headless agent), `chat`
  (live serialized stream-json proxy), `sessions`/`config`/`stats`,
  `agents` (list `.claude/agents/*.md` per project; observation-only).
- Registry/contract: `init`/`add`/`remove`/`migrate`/`projects`,
  `brief` (propagate polaris-awareness + standing directives into
  every project's CLAUDE.md), `sync` (one-way Notion), `account`,
  `version`/`update`, `daemon`/`check`, `doctor` (audit + auto-fix
  stale `working_dir`, in-repo `polaris.toml` drift, AND log_glob
  that matches zero files; dry-run by default).
- Cross-project ops: `search` (parallel `git grep` across every
  registered project's working_dir; `--ext` / `--max` / `-i`
  / `--json`).
- Control: `control` (loopback-only HTTP surface; bearer-token auth;
  read-only verb allowlist; per-IP token-bucket rate limit; audit log
  to `control-audit.jsonl`).

Architecture (`internal/`): `project` (shared type), `rules`
(Bucket/Focus/Suggest/Hash/Tags), `sources/` (**git, gh, claude,
polaris, vscode** — parallel errgroup fan-out; the beacon source was
retired), `registry`,
`actions`, `agents` (chat proxy + lock + quota), `checks`/`longrun`/
`launchd`, `tui`, `sync/notion`, `brief`, `claudebin`, `support`,
`store` (WriteAtomic + AppendLine; centralizes the atomic-write +
JSONL-append patterns across nine call sites), `stream` (NDJSON
protocol/encoder; SchemaVersion + Encoder typed helpers + IsLoopback
+ Diff). State under `~/Library/Application Support/polaris/` via
the single `internal/support` resolver.

Shell (`menubar/`, SwiftPM, macOS 13+): the menubar (`polaris
stream` consumer, attention/active/Idle, native notifications,
per-project dispatch) **and** a desktop window — searchable
sidebar, per-project tabs
(Chat/Log/Activity/History/Diff/Shell/Config/Stats/Actions),
Messages-style chat with appearance prefs, and a SECONDARY
detail pane (right-click any sidebar project → "Open in second
pane") so two projects' tabs render side-by-side for the
"replaces N VS Code windows" surface. Diff tab runs `git diff`
(worktree/staged/both) with conventional coloring + untracked
listing; Shell tab runs one-shot `zsh -i -c <cmd>` in the
project's working_dir with live stdout streaming. Chat fidelity
has since matured: live extended-thinking streamed as a distinct
block (`4ab3ba3`), image attachments delivered as a file path
the agent Reads since claude's stream-json stdin ignores base64
(`20e12be`), block-level markdown — headings/lists/quotes/rules,
not just inline+code (`3417b3a`), MarkdownText block-parse cache
(`a956832`), and historical-clamp + expander (`f4ab0a9`) so
resuming a long conversation paints the freshest 30 first.
All three subprocess readers (Chat/Log/Stream) run their
byte→line accumulator in DETACHED tasks reading
pipe-buffer-sized chunks (`2d73c1d`, `8296c2e`) — the prior
main-actor `for try await line in handle.bytes.lines` was
death-by-a-thousand-hops; the chat-resume win alone was
**18.6s → 0.48s (39×)** measured on a 50MB session under the
POLARIS_CHAT_TIMING=1 probe.

UI polish (`894d5f1`, `5e83f25`): dock badge mirrors the menubar
attention count (visible from anywhere on screen); Chat tab gets
a "•" suffix while claude is generating; Diff tab auto-refreshes
on FSEvents (saving a file in VS Code updates the diff ~400 ms
later); session picker / History pane gain titles (Claude's
own ai-title with a first-user-message snippet fallback) plus a
substring search; Shell tab supports ↑/↓ command history via
an NSEvent-based input field that works on macOS 13; attention
notifications now resolve their reason from snapshot state
("finished (<log>)" / "agent plan ready for review" / "has N
PRs awaiting your review" / "check failing") instead of the
generic "needs attention". Config tab makes polaris.toml
EDITABLE in-window — Save (⌘S) writes the file then re-runs
`polaris add` so the registry picks up the change without the
user dropping to an editor. The Add Project wizard scaffolds +
edits + registers entirely in-sheet (no editor handoff). An
Agents toolbar button opens a cross-project AgentRuns view:
queue grouped by phase (Awaiting / Live / Queued / Recent),
bulk Approve-all / Kill-all / Clear-sentinel, per-row
Approve / Kill, polling every 3 s. Pure renderer; every action
shells a `polaris` verb.

Self-monitoring: polaris is itself a polaris-tracked project
(`scripts/polaris_check.sh`); build-clean + tests-pass are its checks.

Polaris was rewritten Python→Go (`cc4e551`) for sub-10ms cold-start.
Beacon is absorbed: polaris owns its registry + check runner +
history, and the `beacon` project source is **retired** (deleted —
see CLAUDE.md's "Beacon-source retirement (EXECUTED 2026-05)"
section for the full record and the `--json` schema change). What
remains of beacon: the app itself (sensor), and the `polaris
migrate` on-ramp that reads beacon's TOML files directly.

This supersedes phase 11e below: that historical entry (kept as an
append-only record) still describes the beacon source as a
registry-empty fallback. It is no longer — fetchSnapshot is
registry-only. Where a numbered phase and "Current state" disagree,
"Current state" is authoritative.

## Up next (small, high-signal)

Ordered by what gives polaris the biggest jump in usefulness per hour of work.

1. ~~**First dispatchable action: `polaris open <project-pattern>`**~~ — **SHIPPED in d4fa260** (Go). Converts polaris from advisor to commander.

2. ~~**`polaris ack` + `polaris snooze` + tiny state file**~~ — **SHIPPED.** First state persistence. Acked items drop out of attention until their underlying state changes (SHA-256 hash mismatch auto-invalidates); snoozed items defer until a timestamp passes. State at `~/Library/Application Support/polaris/state.json` (atomic tmp+rename). Reactive-CLI behavior with no daemon.

3. ~~**`polaris log <project-pattern>`**~~ — **SHIPPED.** Tails the most recent log file. Path resolved by trying `<working_dir>/<last_completion>` first, then the manifest's `log_glob` (newest match by mtime, `88632fd`) so long-running projects can be tailed before their first completed run trips `completion_marker`, then a depth-bounded WalkDir fallback. When all three miss, the error names what was tried (no stale "beacon" wording) so the user can fix the manifest's glob.

4. ~~**Tag `v0.1.0` on polaris + push tag**~~ — **MOOT (overtaken).** Polaris is at ~v0.6.x; the tag-is-the-version release model shipped (see CLAUDE.md "Releases" — `make install` stamps `git describe`, no version constant). A first stable tag was long since cut and surpassed; this line is kept only as the record of the original milestone.

(`polaris brief` shipped — recorded under "Current state"; it was
briefly mis-filed here as item 5 and collided with "Soon" #5.)

## Soon (medium, requires design choice)

These probably want a small design discussion before code.

5. ~~**Second status source — `git status` per project.**~~ — **SHIPPED.** Extracted sources into `internal/sources/beacon/` + `internal/sources/git/`, plus shared types in `internal/project/`. Git source returns map[working_dir]GitStatus from a parallel goroutine pool. Working_dir list still comes from beacon (registry-of-record decision unchanged).

6. ~~**Third status source — `gh pr list` for open PRs per project.**~~ — **SHIPPED.** `internal/sources/gh` fetches open PRs / review-requests per repo via the authenticated `gh` CLI, concurrent in the same errgroup fan-out as git/claude/vscode. Phase 8 (below) builds directly on it (`p.GH.AwaitingMyReview` drives attention).

7. ~~**Parallel source fan-out + caching.**~~ — **SHIPPED (fan-out + gh cache).** Parallel fan-out via `golang.org/x/sync/errgroup` in cmdStatus. Caching landed *measurement-first* (not premature): profiling 10 repos showed `gh` was ~85% of `polaris status` latency (~1.0s with gh vs ~0.15s without; the per-repo `gh pr list` + `gh auth status` + `gh api user` are all network). `internal/sources/gh` now has a short-TTL disk cache (`gh.Snapshot`, default 90s, `POLARIS_GH_CACHE_TTL` / `POLARIS_GH_NO_CACHE` overrides) whose fast path does ZERO `gh` spawns; the redundant `gh auth status` was folded into the user lookup. Warm status dropped ~1.0-2.0s → ~0.25-0.4s median (sub-second target met on the common path; cold cache-populate ~3s, rare non-gh jitter — not overclaimed as always-sub-second). Registry/source mtime-caching deliberately NOT added: the registry read was measured cheap; gh was the only bottleneck. Extend to another source only if a future measurement shows one.

8. ~~**Attention rules integrate gh/git signals.**~~ — **SHIPPED.** `attentionBucket` now elevates a project to attention when `p.GH.AwaitingMyReview > 0` (review-requested is the strongest "act now" signal). `suggestedAction` prefers the gh-derived recommendation ("review N PRs requesting your review in <project>") over beacon-only suggestions. `attentionHash` folds `AwaitingMyReview` into the hash so acks auto-invalidate when review-request counts change. Rules still live inline in `main.go`; extraction to `internal/rules/` waits until the heuristic grows past ~10 branches.

9. ~~**`polaris stream`**~~ — **SHIPPED.** Long-lived process emitting NDJSON over stdout: `hello` + `snapshot` + `attention_enter`/`attention_leave` deltas per polling interval (default 3s, floor 250ms), plus `error` events for source-level failures. SIGINT/SIGTERM exit cleanly. Foundation for any always-on consumer (menubar, watch loop, future Raycast plugin). Useful standalone for `polaris stream | jq` debugging.

## Later (real product work)

10. **Native macOS menubar shell (Swift).** ~~Scaffolded.~~ `menubar/` is a SwiftPM package (macOS 13+) that builds `Polaris.app` with `LSUIElement=true` (no Dock icon). Currently a star icon + placeholder menu; stream consumption + per-project dispatch land next. Always-there ambient surface that consumes `polaris stream`. The bridge from "CLI command center" to the "replaces N VS Code windows" end state.

   Sub-tasks:
   - ~~**10a.** Spawn `polaris stream` as a subprocess; parse NDJSON line-by-line.~~ — **SHIPPED.** `PolarisStream` runs the subprocess and decodes envelope/snapshot/error events into a `PolarisModel`.
   - ~~**10b.** Render attention/active project lists in the menu, badge count on the icon.~~ — **SHIPPED.** `MenuContent` renders three buckets (attention/active/quiet) with a count badge next to the star-fill icon when attention is non-empty.
   - ~~**10c.** Per-project dispatch (Open / Ack / Snooze) via shelling back to `polaris <verb>`.~~ — **SHIPPED.** Each project row expands into a sub-menu with Open in claude / VS Code / Terminal, plus Ack and Snooze 24h. Fire-and-forget `Process` calls to the located polaris binary.
   - ~~**10d.** Native macOS notification when a project enters attention.~~ — **SHIPPED.** `PolarisStream.notifyAttention` fires via `osascript display notification` on each `attention_enter` event (avoids the `UNUserNotificationCenter` entitlement complexity for an unsigned SwiftPM build).

11. **Absorb beacon into polaris.** Beacon's actual job description (periodic project checks, long-running job monitoring, attention alerts) fits inside polaris's "command center for coding work." The current separation is historical (beacon shipped first), not architectural.

   Sub-tasks (all **SHIPPED** as of v0.4.0):
   - ~~**11a.** Polaris-owned project registry.~~ `internal/registry/` reads TOMLs from `~/Library/Application Support/polaris/projects/`; `polaris projects` lists; `polaris migrate` copies beacon's TOMLs into polaris's registry. Schema mirrors beacon's 1:1.
   - ~~**11b.** Check runner.~~ `internal/checks/` runs check_commands on each project's `check_interval_minutes`. `polaris daemon` is the foreground loop (launchd-managed in prod). `polaris check <pattern>` runs on demand. Results persist to `check_state.json` via atomic writes with saveMu serialization.
   - ~~**11c.** History.~~ `internal/checks/history.go` appends transitions (check_failed, check_recovered, first_check) to `history.jsonl`. `polaris history --n N` tails the recent ones.
   - ~~**11d.** Long-running tracking.~~ `internal/longrun/` ports beacon's process_pattern/log_glob/completion_marker/progress_regex logic to Go. Wired into the polaris source so the same Fetch returns both periodic + long-running state.
   - ~~**11e.** Polaris source primary.~~ `fetchSnapshot` now prefers `polaris.Fetch` over `beacon.Fetch`. Beacon source remains as a fallback only when the polaris registry is empty. Operationally retiring beacon (stopping its launchd daemon, pointing launchd at `polaris daemon`) is a user action, not code. **[SUPERSEDED — see "Current state": the beacon source was later deleted outright; `fetchSnapshot` is registry-only and errors on an empty registry. This line is an append-only historical record, not current behavior.]**

   **Absorption shipped.** Beacon is no longer in the polaris read path. The two-language constellation is now optional; archiving beacon is the user's call.

12. ~~**One-way Notion sync (`polaris sync notion`).**~~ — **SHIPPED.** `internal/sync/notion/` upserts one page per unmuted project (Name/State/Action/WorkingDir/Updated) into a Notion DB. Strictly one-way and contractual: the only Notion read is a by-Name lookup for upsert idempotency — never mapped back into polaris state (SPEC §6). Config via `POLARIS_NOTION_TOKEN`+`POLARIS_NOTION_DB` or `notion.toml`; `--dry-run` previews with no token/API call. stdlib `net/http`, no SDK dep. Decoupled (`notion.Row`, like `tui.Row`). Pure parts (buildProperties, LoadConfig precedence) unit-tested; HTTP is glue, not.

13. ~~**TUI (`polaris ui`).**~~ — **SHIPPED.** `internal/tui/` (bubbletea + lipgloss): in-process consumer (fetch closure calls fetchSnapshot + rules directly, no stream parsing; dispatch shells back to the same binary so tui imports neither cmd/polaris nor internal/actions — no cycle). Keyboard-only (j/k/g/G nav, o/a/s dispatch, r refresh, q quit), adaptive colors that degrade on basic terminals, alt-screen restores scrollback — SSH-safe by construction. Non-TTY stdout degrades to a friendly message, not a crash. `Update` is pure + unit-tested (nav bounds, sort, quit, error). Live refresh on a tick.

14. **Remote support.** Observe + dispatch polaris from a machine that isn't the host (laptop away from desk, phone, remote dev box). The menubar is Mac-local and useless when away from the host; this is the gap.

    Approaches, cheapest to most ambitious:
    - ~~**14a. SSH workflow.**~~ — **SHIPPED** (with 13). `ssh host` then `polaris ui` gives the full interactive command center remotely; `polaris status`/`open`/`ack` work over a plain SSH command too. The TUI was built SSH-friendly from the start (keyboard-only, adaptive color, alt-screen, non-TTY guard) so the "deliverable" is satisfied by 13 itself — no network surface, no new auth, local-first preserved. (For a non-interactive remote consumer, 14b's `--listen` + an `ssh -L` tunnel is the path.)
    - ~~**14b. Networked `polaris stream`.**~~ — **SHIPPED.** `polaris stream --listen host:port` serves the same NDJSON protocol over TCP, one independent stream per connection (shared `streamConn` writer; stdout path unchanged). Loopback bind is the intended model (SSH-tunnel for remote); a non-loopback `--listen` proceeds but prints an explicit network-exposure warning — local-first preserved, no nanny-refusal. `isLoopback` unit-coverable; smoke-verified (client gets hello+snapshot; warning fires on 0.0.0.0). A shared poller for many subscribers is a deferred optimization (consumer count is ~1).
    - ~~**14c. polaris control server.**~~ — **SHIPPED (`5edb5ec`, user-authorized exception to the principled hold).** The original "DELIBERATELY NOT IMPLEMENTED" framing is preserved below as the doctrine that shaped the build; honored by *construction* rather than configuration so the third revisit trigger (security review by a named consumer) is not load-bearing for safety:

        - **Enforced loopback.** Default --listen is 127.0.0.1:7374; non-loopback is REFUSED on start with a diagnostic pointing at the ssh-tunnel pattern. There is no override flag.
        - **Bearer-token auth.** `--token-file` required; every request needs `Authorization: Bearer <token>` matching its contents. Constant-time compare; 401 leaks nothing about whether the verb would have been allowed.
        - **Default-deny verb allowlist.** Only 11 read-only verbs (status, projects, log, sessions, config, stats, usage, account, queue, history, version) are dispatchable. Mutating verbs return 403 even with a valid token. Expanding the list is a code change + security review, not a flag.
        - **Per-IP token-bucket rate limit.** `--rate` (default 60 req/min) refilling continuously.
        - **Audit log.** Every decision (ok / unauthorized / rate_limited / forbidden / not_found) lands one JSONL line in `control-audit.jsonl` via store.AppendLine -- ts, remote, verb, args, exit_code, latency.
        - **Subprocess dispatch.** Each request spawns the same binary (`polaris <verb> <args>`) so every per-verb safety the CLI already has (the agents lock, the cross-process stop sentinel, the quota gate) is inherited, not reimplemented.

       Endpoint surface: `GET /healthz` (unauthenticated; loopback-only by construction), `GET /v1/verbs` (lists allowlisted verbs), `POST /v1/verbs/<name>` (body `{"args":[...]}`).

       The original principled hold (kept as append-only record):

       > An HTTP/gRPC endpoint exposing status *and dispatch verbs* would make polaris an inbound network control surface — the one design that directly contradicts the local-first contract (SPEC §6) and the scope-boundary stance.
       >
       > 1. **No unmet need.** 14a (SSH in, run `polaris ui`/`open`/`ack`) + 14b (`stream --listen` loopback + `ssh -L` tunnel) already deliver remote *observe and control* safely, over transport the user already trusts.
       > 2. **Asymmetric risk.** Outbound, user-owned sinks (phase 12 Notion) are safe by construction — polaris pushes, nothing can drive polaris. An inbound control server is the inverse.
       > 3. **Security burden it would carry:** authN/Z, TLS or enforced loopback, request authentication, audit logging, rate limiting, and a hard guarantee it can never bind public by default.
       >
       > Revisit *only* when there is a real, named consumer that genuinely cannot use SSH, and then only behind a mandatory-loopback bind + explicit opt-in + a security review.

       What changed on this exception: the build honors mandatory-loopback (#1 of the three triggers) and explicit opt-in (#2: `--token-file` is required, the read-only allowlist is hardcoded). The security-review (#3) was substituted by *construction*: the high-risk verbs are absent by allowlist, not behind a flag, so a code change is the only path to expanding the attack surface.

    Local-first constraint (carried from the scope memory): the default posture is "no listening socket." Remote access is achieved by the user tunnelling (SSH), not by polaris exposing itself. 14a is almost certainly enough; 14b/c only if a concrete non-SSH consumer appears.

15. **Launch & control work (net-new — not a finish-what's-there task).** Today polaris *observes* and *dispatches a human/interactive session* into a project; it does not start the project's actual work or run autonomous work. This phase makes polaris able to *act*, not just route. Two independent sub-tracks, gated behind explicit per-invocation intent (no implicit autonomous execution):

    - ~~**15a. Process control.**~~ — **SHIPPED (complete).** `polaris run <project>` starts the manifest `run_command` detached in its own process group; `polaris stop <project>` kills it by `process_pattern`; `polaris next <project>` dequeues the next runnable line from `queue_file` (blank/`#` skipped) and starts it via the same detached mechanism — the dequeue is committed atomically *before* start (a crash loses one item rather than double-running). All three are explicit verbs, never daemon/status-triggered — the safety constraint held. `run`/`next` share `startDetachedRun`; `dequeueQueueLine` is pure + unit-tested.

    - **15b. Agent orchestration — SHIPPED (dry-run-first slice).** `polaris ask <project> "<task>"` runs a headless `claude` agent in `--mode plan` (read-only); the plan is stored; `polaris approve <project>` executes with write permission. `--mode acceptEdits|dontAsk|bypassPermissions` is the explicit approve-in-advance/full-auto opt-in. No new dep (drives the `claude` CLI), `--max-budget-usd` backstop, agent state in `~/Library/Application Support/polaris/agents.json`. **Status surfacing SHIPPED** (`9655d88`): a `planned` agent task elevates the project to the attention bucket, `suggestedAction` points at `polaris approve`, `agentTag` shows it in status/stream, and the ack hash folds agent phase so a new plan auto-re-surfaces. **Risky-op guard SHIPPED** (`agents.RiskyToolDenylist` via `--disallowedTools` on every run, all modes incl. bypassPermissions): an unattended agent may do anything locally reversible (edit/add/rm/commit → reviewable diff) but physically cannot `git push`/`reset`/`rebase`/`filter-repo`/`filter-branch`/`remote`/`tag` — nothing escapes a reviewable local diff; you review the commits and push yourself. Not user-overridable by design — it's the floor that makes `--mode bypassPermissions` tolerable. **Only remaining 15b item:** quota-contention awareness per [[feedback-claude-subscription-quota-not-dollars]] — genuinely premature until agents run unattended in a loop/daemon (the current synchronous foreground model serializes runs naturally), so deferred, not pending. Original note retained:**  `polaris ask <project> "<task>"` spawns a **headless Claude agent** (via the Claude Agent SDK) in the project's working_dir; the agent works autonomously; polaris tracks it as durable state (running / awaiting-approval / done), surfaces it in `status`/`stream` like any other attention item, and `polaris sessions` already shows its transcript. This is the biggest lift in the whole roadmap: needs durable agent state, an approval surface (agent wants to push/merge → polaris asks you), spend tracking, and the Agent SDK dependency. Strong safety constraints — autonomous changes across N repos, real cost, no silent execution.

      **FULL 15b AGENT RUNTIME — SHIPPED (user-approved product-shape change, 2026-05).** Built as 11 small atomic increments (`e1b369c`..`e0784d3`), guardrails before autonomy: schema v2 + `AgentRun` records (inc1-2); `polaris enqueue`/`queue` cross-project task queue, state-only (inc3); runner quota gate `RunnerShouldPause` on the *existing* chat telemetry (inc4); cancellable `ask`/`approve` + crash reconciler (inc5); `polaris kill` + cross-process stop sentinel — the brake lands before the loop (inc6); `polaris runner` opt-in PLAN-ONLY single-flight loop (inc7); `runner --auto-execute` opt-in, off by default, RiskyToolDenylist-confined (inc7b); aggregated `approve --all`/`--run` (inc8); rules/source surfacing of the new phases (inc9); menubar renders + approves runtime runs (inc9b). NO Agent SDK dep (drives `claude` CLI as before); RiskyToolDenylist floor unchanged. Honest deviations, owned in commits: (a) inc4 did NOT do the planned high-blast-radius `runClaude` stream-json rewrite — it gambled an unverified premise (does headless `claude -p` emit `rate_limit_event`?) and risked the working path; the quota gate then used the chat path's existing telemetry. The premise was later confirmed empirically (TestProbeRateLimitEvent, `25b7da4` ran 2026-05-20: YES, headless `claude -p` emits the event with `--output-format stream-json --verbose`), and the agent-side telemetry contribution **SHIPPED** (`f55c780`): runClaude now switched to stream-json and feeds each `rate_limit_event` into `recordRateLimitEvent`, so RunnerShouldPause sees agent activity AND chat activity, not just chat. (b) The deferred quota-contention item is now *addressed* (the gate + `--budget-runs` + per-run `--max-budget-usd`), not merely deferred. (c) **`polaris runner --install` launchd auto-start — SHIPPED (`54c92aa`) as its own user-approved decision** (the deliberate gate was honored: it was deferred, surfaced explicitly, decided, then built). `internal/launchd` was generalized (agentSpec) without regressing the daemon (byte-compatible public API + plist; daemon test green). Kill-switch-safe by construction: the runner agent is RunAtLoad + `KeepAlive=false` (no mid-session respawn of a killed runner) and runs `runner --from-launchd`, which honors a `polaris kill` stop sentinel (declines+exits) instead of clearing it — only a manual `polaris runner` clears it. `--auto-execute` install warns explicitly. (d) Whole-loop-driving-real-`claude` is verified by unit-tested pure cores + build/vet/test green; the live end-to-end (real claude, real GUI) is an explicitly owed user retest, not claimed done.

    Sequencing: 15a first (small, no new deps, immediately useful for the long-running projects). 15b is a deliberate, separately-scoped commitment — it changes polaris from "command center" to "agent runtime," which is a different product. Do not start 15b without an explicit decision; it is *scoped here*, not *queued*.

16. **Desktop window shell + live chat proxy — SHIPPED.** A full window UI (GitHub-Desktop-style), the richer sibling of the menubar — not a replacement for it. Sidebar = searchable project list with status dots, per-row context menu, Add Project, Hide/Show; connection/last-updated bar; action toasts. Per-project detail tabs (⌘1–⌘6): **Chat** (live Claude, markdown/code rendering, Stop/New, session id), **Log** (`polaris log` tail + follow), **History** (per-session transcript via `polaris sessions --session`, click-to-resume into Chat), **Config** (`polaris config`: CLAUDE.md/settings/mcp/toml, read-only), **Stats** (`polaris stats`: your-vs-agent messages, tokens, git commits/files), **Actions** (open/ack/snooze, run/stop, ask→approve, setup/register, hide/remove). Dock icon (a `location.north.fill` navigation mark on an indigo gradient) while open; the menu bar uses the same SF Symbol. New CLI verbs added along the way — `chat`, `config`, `stats`, `remove` — earn their place standalone, not just as UI sugar.

    - **16a. `polaris chat` streaming proxy — Go foundation SHIPPED.** A new long-lived verb that proxies a `claude` stream-json session: reads polaris user-turn lines (`{"text":"..."}`) on stdin, emits `ChatEvent` NDJSON on stdout (`hello`→`session`→`delta`/`message`/`tool`/`result`, `error` on failure), schema-versioned in the hello like `polaris stream`. **Doctrine-preserving by construction:** all chat logic lives in `internal/agents` (`chat.go`) behind the *same* safety floor as `ask`/`approve` — `RiskyToolDenylist` via `--disallowedTools` in every mode, `--max-budget-usd` backstop, and the single-flight quota lock held for the whole session (a live chat draws quota like any agent; it cannot run concurrently with `ask`/`approve`/another chat). No new dependency (drives the `claude` CLI already on PATH). `--resume <session-id>` continues a prior session — the bridge from the History pane into live Chat. Pure parts (`chatArgs`, `claudeUserMessage`, `mapClaudeEvent`) are table-tested; the Swift side never parses claude's wire schema.
    - **16b. Swift window scene — SHIPPED.** A `Window` scene in the existing `menubar/` SwiftPM package (one shell, one transport seam): `NavigationSplitView`, a `PolarisChat` transport mirroring `PolarisStream` (+ stdin writer), `PolarisLog`/`PolarisSessions`/`PolarisConfig`/`PolarisStats` readers, activation-policy flip for the Dock icon. Pure renderer — no claude logic, no safety policy in Swift; every action shells an existing `polaris` verb.

    Sequencing held: 16a (the Go proxy + contract) before 16b (the Swift surface). The window then drove a batch of follow-on verbs/tabs and the app icon (a clean SF Symbol on a gradient, after the hand-drawn attempts didn't meet the bar) — all doctrine-clean (Go owns logic, Swift renders).

## Decisions resolved

These were once blocked on a user call. All three are now decided
**and shipped** — kept as an append-only record (not deleted) so the
reasoning is traceable. "Current state" is authoritative if any of
these still reads as open.

- ~~**Project registry source of truth.**~~ **RESOLVED — polaris-owned.**
  The original leaning (reuse `beacon projects --json`) was *reversed*:
  polaris owns `~/Library/Application Support/polaris/projects/` via
  `internal/registry`, and the beacon project source was retired
  outright (see "Current state" + CLAUDE.md "Beacon-source retirement").
  The decoupling won; the tight-coupling option is dead.
- ~~**`claude` invocation surface.**~~ **RESOLVED — shipped.** `polaris
  open <project>` drives Terminal.app via `osascript` in the project's
  working_dir (`--code`/`--terminal` variants for VS Code / a plain
  terminal). The experiment was done; this is the dispatch behavior.
- ~~**What counts as a "project" beyond beacon's TOMLs?**~~ **RESOLVED
  — moot.** Polaris owns its registry; a project is a TOML in polaris's
  registry dir, added via `polaris add <path>` / `init` / `migrate` —
  no longer tied to beacon's directory at all.

## Watching (external landscape — monitor, don't build yet)

External developments that could change polaris's direction. Not work
items; revisit triggers.

- **VS Code "Agents window"** (`code --agents` / `Chat: Open Agents
  Window`). A dedicated agent-first VS Code window: sessions grouped
  by project across workspaces, chat + diffs + customizations,
  SSH/tunnel remote agents. Investigated 2026-05 (official docs +
  on-disk probe). **Findings:** no public API or extension point, no
  documented session storage, and it explicitly supports only Copilot
  CLI / Copilot Cloud / Claude agent — third-party agents cannot
  appear, so it cannot be *customized* by polaris or even by a polaris
  VS Code extension (not a doctrine call — the capability does not
  exist). The internal `workspaceStorage/<hash>/chatSessions/*.json`
  is undocumented + version-stamped (churns); on this machine it's all
  Copilot, mostly empty/stale, and the Claude-agent sessions are
  *already* covered by polaris's `claude` source (the Anthropic
  extension writes `~/.claude/projects`, not VS Code storage). So
  observing it buys ~nothing today and adopts a reverse-engineering
  posture the project rejects elsewhere. The one supported, in-doctrine
  move (a dispatch action launching `code --agents` for a project) was
  offered and deliberately not taken yet.

  **Why watch it anyway:** with Microsoft/GitHub distribution reach, an
  opt-in `extensions.supportAgentsWindow` setting, and remote agents,
  this could become the *org-standard* surface for agent work. If that
  happens polaris's role shifts — from reimplementing an agent surface
  toward *observing/dispatching into* the standard one, the same
  hub-and-spoke posture it already has with the `claude` CLI.

  **How it compares to polaris today:**

  | Dimension | VS Code Agents window | polaris |
  |---|---|---|
  | Locus | Inside the editor (Microsoft/GitHub ecosystem) | External local-first coordinator that shells/observes tools |
  | Scope | Agent sessions for *one* editor's supported agents | Cross-project command center: attention/active/idle triage across git/gh/claude/beacon/vscode + dispatch |
  | Agent set | Closed: Copilot CLI/Cloud, Claude agent | Drives the `claude` CLI via its documented surface; provider-agnostic in principle |
  | Non-agent status | None (agent-centric) | CI/checks, long-runs, PRs-to-review, focus — the "what needs me across everything" view |
  | Remote | SSH / dev tunnels (built-in) | None (local-first by design) |
  | Extensibility | No third-party API (today) | Sources are additive Go `Fetch(ctx)`; local, no lock-in |
  | Lock-in | Vendor-controlled, closed | None; bespoke/personal |

  **Revisit trigger (Agents window UI):** VS Code ships a documented
  Agents-window API or extension point, OR it becomes an org standard
  you actually use. Then re-evaluate a polaris **observer/dispatcher**
  integration (never a reimplementation, never internal-format
  reverse-engineering). Until a documented surface exists, this stays
  here, not in a phase.

- **The agent-customization FILE family (5 pillars) — the actual
  standardization route.** Distinct from the Agents-window UI above
  (a closed dead-end). VS Code's "Agent Customizations" surface, and
  Claude Code's equivalents, are five documented committed-file
  contracts: **Agents** (`.agent.md` / `.claude/agents` personas +
  tools + model), **Instructions** (always-on guidance, workspace/
  user), **Hooks** (event-triggered automation), **MCP Servers**
  (`.mcp.json` external tools), **Skills** (reusable knowledge/
  workflow files). Every pillar is a `.claude/`-or-`.github/`
  committed file — *exactly* polaris's `polaris.toml`/`brief` model
  (file generation/observation; no API, no reverse-engineering, no
  editor-embedding, no lock-in). This, not the Agents window, is the
  org-standardization play — and polaris already spans most of it:

  | Pillar | polaris today |
  |---|---|
  | Instructions | **Implements it** — `polaris brief` propagates standing directives into every project's `CLAUDE.md` (SHIPPED). |
  | Hooks | **Authors one** — the PreToolUse interactive-approval gate (`chatperm.go`, the documented hook contract). |
  | MCP | **Observes** — `polaris config` surfaces `.mcp.json`; SPEC treats it as project-scoped config. Read-only. |
  | Agents | **Observation SHIPPED** (`5dab94d`) — `polaris agents` lists `.claude/agents/*.md` per project; shared-core sample at `examples/agents/reviewer.md` (consumable by Claude Code AND VS Code's superset). Linchpin validation below. Propagation deferred (adoption gate). |
  | Skills | **Gap** — untouched; same committed-file shape as the rest. |

  **Agents linchpin — VALIDATED (2026-05, Claude side empirically):**
  `claude agents` listed both a shared-core `.claude/agents/*.md` and
  one carrying VS Code's superset keys (`handoffs`/`target`/
  `mcp-servers`/`hooks`/`argument-hint`/`user-invocable`) — Claude
  Code IGNORES unknown frontmatter, so ONE shared-core file
  (`name`+`description` required; `tools`/`model` optional + Markdown
  body) is consumable by both. Caveats kept honest: VS Code's
  tolerance of Claude-only keys is doc-level only (can't drive Copilot
  headlessly) → contract is AUTHOR-TO-SHARED-CORE; non-core key
  spellings diverge (`mcpServers` vs `mcp-servers`). `claude agents`
  is a documented non-interactive listing surface (clean future
  observe path); Claude Code documents MANAGED (org-admin) subagents
  in `.claude/agents/` of the managed-settings dir — a vendor-
  supported org-standardization mechanism.

  **Prospective phase (adoption-gated, NOT scheduled):** polaris
  becomes the cross-tool standardizer of this file family —
  `brief`-style propagation/observation of a baseline set, one
  versioned source of truth like `polaris.toml` (Agents +
  Instructions in reach; Hooks it already authors; MCP it already
  reads; Skills last). **Build trigger:** (c) Agents cross-tool
  compat — DONE (validated above). Remaining: (a) you or an org
  actually adopt these customizations, AND (b) the formats stabilize
  (still ships Preview-flagged bits like `chat.useCustomAgentHooks`).

  **Observation half SHIPPED (`5dab94d`, user-authorized despite
  adoption gate not having fired):**

  - `polaris agents` -- walks every registered project's
    `<working_dir>/.claude/agents/*.md`, parses the shared-core
    frontmatter (name, description, model), renders a per-project
    listing OR `--json`. `<pattern>` narrows to one project via
    the same matchProject resolver `polaris open`/`ack` use. VS
    Code superset keys (handoffs / target / mcp-servers / hooks
    / argument-hint / user-invocable) are accepted but not
    surfaced -- per the doctrine, the contract is
    author-to-shared-core.
  - `examples/agents/reviewer.md` -- the documented shared-core
    sample the prior version of this section noted was "drafted
    but not committed". Frontmatter + Markdown body; consumable
    by Claude Code AND VS Code's superset.

  **Propagation half DEFERRED (adoption gate stands):** the
  `brief`-style write path into user repos is exactly the
  high-blast-radius "polaris owning more of the *coding*
  contract" the rest of CLAUDE.md tracks. Building it before
  authorship exists in some tracked repo would invent ambiguous
  markers no caller asked for. Skills pillar follows the same
  observation-after-adoption posture; same shape, same wait.

## Tied to beacon

Cross-project work that touches both repos. Absorption (item 11) has landed, so these are now closeout rather than ongoing.

- ~~**Tag `v0.3.0` on beacon**~~ — **DONE.** Tagged + pushed (CLI subcommands + admin fixes + shared commit conventions since v0.2.1).
- ~~**Delete `master-backup-pre-scrub`**~~ — **DONE.** Was local-only (never pushed), deleted (`e87f815`, reflog-recoverable). The Claude-trailer scrub is long-confirmed.
- **Beacon admin_check cleanup** — **deliberately skipped.** `rebalance_agent`/`verify_agent` are fingnn-project launchd agents, not beacon's concern; and beacon's admin_check.py is moot now that polaris runs its own check scheduler (phase 11b). Reorganizing a retired component's checks is not worth it. If the fingnn agents' failures matter, that's a fingnn-repo task.

## Future (post-v1.0)

- **Screen time integration.** Correlate macOS per-app usage (VS Code, Terminal) with project focus. Requires DeviceActivity framework (System Extension). Simpler alternative: use the existing VS Code focus data + focus.json sessions as a proxy. Build when the existing time tracking proves insufficient.

- **Team dashboard.** Shared web view where multiple team members push their polaris state to a central server. Shows "who's working on what, what's blocked, who has PRs waiting." Requires a server component (breaks local-first model). Build as a separate service that consumes `polaris status --json` from each team member via the existing webhook receiver or a scheduled push.

## Anti-goals (don't drift here)

Scope-creep guards that should reject feature ideas pulling polaris off course:

- No general PM / task tracking (no kanban, no calendar, no email).
- No bidirectional Notion sync (one-way out only, if at all).
- No non-coding work coordination.
- Beacon's *project-source* role is absorbed (phase 11 shipped; the beacon project source is retired). The remaining boundary: polaris is not beacon the long-running-job *sensor/alerter* — beacon the app stays that, and polaris still ingests beacon's history as one status input (see CLAUDE.md "Scope boundary"). Do not rebuild beacon's sensor inside polaris.

When in doubt, reread `CLAUDE.md` "Scope boundary" section.
