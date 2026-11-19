# Design: Squadron view (workbenches with roles on the Bridge)

Draft, 2026-11-18. Design only; no product code changed, no build or test run.
Owner request, verbatim: "thoughts on having workbenches visible with defined
roles? like if we're going to deploy a squadron its workbench group could be
expanded and you could view all of its members with their roles and current
tasks." Owner approved: design now, build after the beta.

Grades: PROVEN = read in the tree at `1a8918857` (path cited); HYPOTHESIS =
unmeasured. Paths: `C/` = `cmd/commandem/`, `I/` = `internal/`,
`ORCH/` = `~/Library/Application Support/commandem/orchestration/`.

## 0. Trigger, evidence, mechanism

**Trigger.** On 2026-11-18 a coordinator chat ran 8 to 10 Claude subagent
lanes plus one Codex lane.

**Evidence (owner report, same night).**
- The owner could see none of the Claude lanes.
- A stuck lane looked the same as one waiting on the build lock.
- Lanes collided: two did the same signing work, and a broad `pkill` from
  one lane killed another lane's run.

**Mechanism (PROVEN unless marked).**
1. *Commandem has no record of a lane it did not launch.* The only group
   record is the swarm record, `<support>/swarms/<id>.json` (`I/swarm/store.go`),
   and every worker in it is a run Commandem launched: `Worker.RunID`, and
   `Status` is derived from member runs (`I/swarm/swarm.go:219-261`). A
   Claude subagent runs inside the coordinator's own process, so it has no
   run, no chat lane (`announce --lanes` lists app chat processes,
   `I/chatlanes/chatlanes.go:38-63`), and often no workbench of its own.
2. *Build-lock waiting is invisible.* `ORCH/heavy.sh` waits for one of two
   `lockf` locks in a `sleep 20` loop with no ticket. Only after it gets a
   lock does it call `commandem slot run --label`, which records a holder
   (`I/buildslot/buildslot.go:117-130`). The slot FIFO tickets
   (`I/buildslot/fifo.go`, `queue/wait-<seq>`) carry a sequence number and
   nothing else, so even a queued `slot run` cannot be tied to a lane.
3. *Nothing compares what lanes are touching.* Workbench state already knows
   each slot's branch, dirty flag and ahead count (`C/workbench.go:145-161`),
   and `workbench take` records a reservation (`C/workbenchtake.go`). Nothing
   intersects those across lanes or across a declared unit of work.

**Proposal.** A Squadron gets a small file any lane can write itself into with
plain Bash calls. Commandem then fills in everything it can observe (git
state, slot holder, receipts, chat lane) and the Bridge shows the group as one
expandable row, with members, roles, current tasks, staleness and overlaps.

## 1. Data model

### 1.1 Where it lives

One file per Squadron: `<support>/squadrons/<id>.json`, with a per-file lock
(`<id>.json.lck`), written only with `store.WriteAtomic` under `store.WithLock`.
This follows the swarm store's per-record pattern (`I/swarm/store.go:17-22`):
a corrupt file is quarantined to `<id>.json.corrupt` and read as empty, and
one Squadron never contends with another.

- `schema_version` starts at 1. A writer refuses to rewrite a file stamped
  newer. Fields are only ever added.
- Bounds on write: 64 members, task one-liner 200 bytes, reason 200 bytes,
  32 claims per member, 200 paths per member, 200 events. Truncated fields
  end with ` [truncated]`, as in `swarm.TruncationMarker`.
- A launched swarm is not copied. A Squadron may hold `swarm_id`, and Bridge
  projects that swarm's workers in as derived members. (Owner decision D1:
  separate store versus extending the swarm record.)
- Mission link is a reference (`mission_ref`), the same key receipts and runs
  use (`I/agents/receipt.go:223`, `I/agents/runs.go:314`). This is links
  first. It does not move storage.

### 1.2 Squadron

| Field | Type | Source |
|---|---|---|
| `schema_version` | int | written |
| `id` | `sq-<8 hex>` | written at `new` |
| `title` | string | reported (`--title`) |
| `project` | registry name of the base project | resolved from the positional pattern |
| `mission_ref` | string, optional | reported (`--mission`); warns when absent, as launches do |
| `swarm_id` | string, optional | reported, or set when `swarm run` creates one |
| `coordinator` | member id | the member who ran `new` |
| `created_at`, `closed_at` | time | written |
| `members` | []Member | see below |
| `events` | []Event (join, leave, status change, claim, conflict warned, stop) | written; heartbeats are not events |

### 1.3 Member

R = reported by the lane. D = derived by Commandem on read and never stored,
so a stored value cannot go stale. R+D = the lane may report it, but a derived
value wins when one exists, and the row says which one it shows.

| Field | Kind | Derived from (when D) |
|---|---|---|
| `id` | R | `--as`, or the workbench slot name when cwd is a workbench |
| `role` | R | `--role`. Free text, defaulting to a `roles.Role` (`super`, `worker`, `research`, `trivial`, `I/roles/roles.go:18-21`). Display labels like "builder" or "auditor" are allowed. |
| `agent`, `model` | R+D | the chat lane (`announce --lanes` agent), or the run record |
| `account` | R+D | the chat process's `--account` (`chatlanes.Entry.Account`). A subagent inherits the coordinator's account, and the row says so. |
| `workbench_dir` | R+D | `--dir`, or cwd when it is a registered workbench |
| `branch`, `last_commit` (sha, subject, age) | D | `git -C <workbench_dir>`, the same read `workbench ls` does |
| `touched_paths` | D (+R) | `git diff --name-only <trunk>...HEAD` plus dirty files in the workbench. A lane with no workbench may report `--paths`. |
| `claims` | R | `--claim <unit-key>`, for example `signing` or `mission:m-123/task:4` |
| `task` | R | `--task "<one line>"`, updated on every beat that changes it |
| `status` | R+D enum | see 1.4 |
| `pid`, `pid_started` | R+D | the caller's process (`$PPID` chain) for lanes with their own process; empty for in-process subagents |
| `fail_first` | R+D | R: `--fail-first-seen <check>` is a claim. D: a verifier or receipt record on this member's branch showing base red and work green (`I/missiongrade` `Trust`). See 3.4. |
| `usage` | R+D | D: receipts for run members, and chat lane usage for lane members. R: `--tokens` / `--cost` for subagents, labeled "reported". |
| `heartbeat_at` | written | every join or beat |
| `left_at`, `leave_reason` | written | `leave` |

### 1.4 Status enum (goes in `contract/vocab.json` as `squadron_member_statuses`)

| Value | Meaning | How it is known |
|---|---|---|
| `running` | working on `task` | reported, or derived from a live run or busy chat lane |
| `waiting_build_slot` | queued for a build slot; carries `position` and `of` | derived: slot queue ticket or `heavy.sh` waiter matched by label or cwd (unit 2). Reported until then. |
| `waiting_owner` | needs the owner | derived from the inbox (approval or plan item on the member's run or lane), or reported |
| `blocked` | carries `reason` | reported (`--blocked "<reason>"`) |
| `done` | claims it is finished | reported. Shown with its grade (3.4), never as plain "done". |
| `stopped` | left without finishing, or was stopped | `leave --stopped`, `squadron stop`, or a dead pid |

Staleness is not a status. It is an overlay computed on read (section 2.3),
so a dead lane keeps its last reported status and task.

## 2. Registration

### 2.1 Verbs

All of them work from a Claude subagent that has only Bash, because they need
no environment variable, no chat lane and no cwd. A subagent's Bash cwd resets
between calls, so identity is the `--squadron` and `--as` pair, not the cwd.

```
commandem squadron new   <project> --title T [--mission M] [--swarm ID] [--as coordinator] [--json]
commandem squadron join  <project> --squadron ID --as NAME --role R --task "..."
                         [--agent A --model M --dir PATH --claim KEY... --paths GLOB...] [--json]
commandem squadron beat  <project> --squadron ID --as NAME [--task "..."] [--status S]
                         [--blocked "reason"] [--fail-first-seen CHECK] [--claim KEY...] [--json]
commandem squadron leave <project> --squadron ID --as NAME [--done | --stopped "reason"] [--json]
commandem squadron ls    [<project>] [--all] [--json]          # {"squadrons":[...]}
commandem squadron show  <project> ID [--json]                 # {"squadron":{...}}
commandem squadron stop  <project> ID [--member NAME] [--dry-run]
commandem squadron close <project> ID
```

- **Project scope.** A positional `<pattern>`, resolved exact, then unique
  prefix, then unique substring. Never `--project`. A workbench resolves to
  its base project (Decision 2: a workbench is an attribute of its base).
- **Environment shortcut.** `COMMANDEM_SQUADRON` and `COMMANDEM_SQUADRON_MEMBER`
  fill `--squadron` and `--as` when set. The coordinator puts them in a lane's
  launch line. They are never required.
- **JSON.** `--json` emits a named key (`squadron`, `squadrons`, `member`).
  Errors go to stderr as `commandem: ...`, exit non-zero, with clean stdout.
- **Idempotent.** A repeated `join` with the same `--as` updates the member.
  `beat` on an unknown member fails with an error that names `join`.
- **Unattended runs.** `new`, `join`, `beat`, `leave`, `ls` and `show` only
  report. They are allowed inside `COMMANDEM_AGENT_RUN` and `COMMANDEM_PLUGIN`,
  because lanes must be able to call them. `stop` changes dispatch, so it is
  refused there. `close` is coordinator bookkeeping and is allowed. Sending a
  note goes through `announce` and keeps that verb's rules.
- **Cheap beats.** A `beat` that changes no field and arrives within 60
  seconds of the last write is a no-op, so the file is not rewritten ten
  times a minute. HYPOTHESIS: flock contention at ten lanes is negligible.
  Unit 1 measures it.
- **New verb, so new e2e cases** (CLAUDE.md): one per action, plus the
  stale-lane case.

### 2.2 Wiring into lanes (process, not product)

- `ORCH/lane-preamble.md` gains three lines: join on start, beat when the task
  or status changes (and at least every 5 minutes while running), leave on
  finish.
- Registration is automatic (owner decision 6). When
  `COMMANDEM_SQUADRON` is set, `workbench take` joins the taker as a member
  named after the slot, and `heavy.sh` (or `slot run`) joins or beats with
  `--status waiting_build_slot` before it waits and `--status running` once
  it holds a lock. Lanes may add role and task by hand with `beat`.

### 2.3 Heartbeat staleness

The 10-minute threshold below is the default of a Settings preference,
`squadron_stale_minutes` (owner decision 4). The 30-minute ceiling scales
with it at three times the threshold.

Computed on read from `heartbeat_at` and derived liveness. Derived liveness
means any of: the member's pid is alive with the same start time, a process
has its cwd inside `workbench_dir` (the test `workbench take` already uses),
the member holds a build slot, or its chat lane is busy.

| Age of last beat | Liveness seen | Shown as |
|---|---|---|
| under 10 min | any | fresh |
| 10 to 30 min | yes | "quiet 14m, process alive" (gray) |
| over 10 min | no | **stale**: "silent 22m, last: <task>" (amber) |
| over 30 min | yes | **stale** (amber), "process alive but silent 41m" |
| pid recorded and dead | n/a | `stopped` (derived): "process ended 3m ago, did not leave" |

A member is **never dropped** for being stale or dead. It stays on the row
with its last task, last commit and touched paths until it leaves, the
coordinator closes the Squadron, or the owner dismisses it. This matches the
decision that failed runs stay visible until opened or dismissed. If the
coordinator itself goes stale, the Squadron header says "coordinator silent
since <t>".

A closed Squadron leaves the Bridge and appears under Review as finished work.
Its file is kept. Pruning old files waits until a measured need (no TTL now).

## 3. Bridge layout

This fills section 5, Squadrons, of Bridge spec 10
(`docs/design-review/10-bridge-review-build-spec.md` 2.2). It keeps that
section's fixed position, its 8-row cap with "N more", and the 120-character
task cap. Go computes the row model (`squadron ls --json` already carries
staleness, overlap and grade). Swift only lays it out, as one document per
Bridge rules, with no subprocess on the render path.

### 3.1 Collapsed (one row per Squadron)

```
SQUADRONS UNDER WAY
> Beta signing + notarize   Commandem  m-4a1c   coordinator: claude (main chat)
  9 members: 5 running, 2 waiting build slot, 1 blocked, 1 stale   ! 1 overlap   3 claimed done, 1 verified
> Website refresh           scarcrux-site  (no Mission)   coordinator: codex-1
  3 members: 3 running
```

### 3.2 Expanded

```
v Beta signing + notarize   Commandem  m-4a1c   coordinator: claude (main chat)   started 21:04
  ROLE       MEMBER      AGENT/MODEL      STATUS                 TASK                                   LAST COMMIT
  builder    claude-1    claude/sonnet    running        2m      Sparkle feed signing step               a1b2c3 4m
  builder    claude-2    claude/sonnet    waiting slot 2 of 3    Notarize the .pkg                       none
  builder    sub-sign    claude/sonnet*   running        1m      Sign helper binaries          ! overlap none (no workbench)
  auditor    sub-audit   claude/opus*     blocked        6m      needs notary profile name from owner    -
  builder    codex-1     codex/gpt-5      done (claimed) 8m      Entitlements plist cleanup              d4e5f6 9m
             fail-first: claimed, not seen      grade: Check passed, not shown to discriminate
  builder    claude-3    claude/sonnet    done           12m     Hardened runtime flags                  0a9b8c 15m
             grade: Verified by check (failed on base 1a88, passed on work 0a9b, check go test ./internal/sign)
  research   sub-docs    claude/haiku*    STALE silent 24m       last: reading Sparkle docs              -
  * runs inside the coordinator's process; account is the coordinator's; usage is not split per member
  [Open chat] [Send note] [Open workbench] [Stop member]  (on the selected row)   [Stop squadron]
```

### 3.3 Edge states

```
Empty (no Squadron live): the section is absent, as spec 10 says ("Absent when 0").
In project scope with none: one line, "No squadron is running."

Stale member (row amber, never removed):
  research   sub-docs    claude/haiku*    STALE silent 24m       last: reading Sparkle docs
             no process seen; [Dismiss] [Send note to coordinator]

Dead member (pid gone, did not leave):
  builder    claude-4    claude/sonnet    stopped (process ended 3m ago, did not leave)
             last: Rebuild app bundle   branch agent/claude-4 has 2 commits not on trunk   [Open workbench]

Conflict (two members on the same files or unit):
  ! OVERLAP  claude-1 and sub-sign both touch:
             menubar/build.sh, scripts/sign.sh          (derived from git; sub-sign reported)
             both claim unit "signing"                  (claimed at join, warned 21:12)
             [Open both] [Send note to coordinator]
```

### 3.4 Claimed versus verified

- `done` always shows its grade beside it, taken from `missiongrade.Trust`
  (Decision 5). Possible labels: "Verified by check", "Check passed, not shown
  to discriminate", "done (claimed)" when no check is linked, or
  "accepted (not confirmed)".
- Fail-first has two separate marks. "Fail-first: claimed" comes from
  `--fail-first-seen`. "Fail-first: seen" comes from the verifier's base-arm
  record. Only "seen" can make a member Verified. A claim alone never does.
- Usage that a lane reports says "reported". Derived usage has no qualifier.
  Subagent rows show "share of coordinator" rather than a number.

### 3.5 Actions

| Action | Does | Gate |
|---|---|---|
| Open chat | the member's chat tab, or the coordinator's tab for an in-process subagent | free |
| Send note | `announce` to the lane's address. For in-process subagents, the note goes to the coordinator addressed "for <member>". The address is re-resolved at send time. | free |
| Open workbench | Finder or terminal at `workbench_dir` | free |
| Stop member | members with their own pid: kill that process tree only (the same kill path runs use). In-process subagents: a stop note to the coordinator naming only that lane (owner decision 5). Never a pattern kill. | none |
| Stop squadron | stop each member as above, then close | one confirmation with "Always stop without asking" (saved preference, never re-asked); refused in unattended runs |
| Dismiss | hides a stale or stopped member from the row, and records an event | free |

## 4. Collision prevention

1. **Overlap is computed, not reported.** For each pair of live members, the
   row model intersects their `touched_paths` (derived from git where a
   workbench exists, reported otherwise) and their `claims`. It also flags
   any member touching the reserved files (`C/agentq.go`, `runner.go`,
   `autopilot.go`, `orchestrate.go`, `I/agents/*`), because those are one
   lane at a time.
2. **Warn before a claim (owner decision 3: warn and proceed).** `join` and
   `beat --claim` check every other live member, including stale ones, since
   a stale lane may still hold work.
   - An exact unit-key match, or a declared path overlapping another member's
     touched paths, prints a warning on stderr: `commandem: warning: unit
     "signing" is already claimed by claude-1 (running, 2m)`.
   - The claim is still recorded and the exit code is 0. A
     `conflict_warned` event is written, and the Bridge flags the overlap.
   - Where the warning reaches a person (in the app, or a chat lane rendering
     an options block), it offers "Proceed", "Proceed, always for this
     squadron" and "Hand to <other member>". The "always" answer is saved as
     a preference (`squadron.claim_overlap = proceed`) and never asked
     again.
   The duplicate signing work is surfaced at its start, not at merge.
3. **Stopping is scoped.** The Stop action only ever targets a recorded pid
   tree. The preamble tells lanes to use `squadron stop --member` or their own
   pid, never `pkill <pattern>`. Commandem cannot stop a lane's own shell
   from running `pkill`. The view makes the right path easy and shows the
   dead victim as "stopped, process ended". It does not claim to prevent the
   kill.
4. **Build-lock honesty.** Unit 2 adds an additive sidecar to each FIFO ticket
   (`wait-<seq>.json`: pid, label, cwd). `heavy.sh` takes a ticket before it
   spins on `lockf`, so "waiting slot 2 of 3" is derived, not guessed. The
   ticket's own lock-on-death reaping stays as it is.

## 5. Integration across Commandem

Owner requirement, 2026-11-18: "make sure these squadrons are fully
integrated into planning and other current views and features."

### 5.0 Rules every surface follows

- **One derivation.** Every surface reads `I/squadron.View(id)`, the single Go
  function behind `squadron show --json`. It merges the file with the derived
  fields from 1.3 and computes staleness, overlap and each member's grade. No
  surface computes those itself. Shells render only.
- **Wire vocabulary in `contract/vocab.json`:** `squadron_member_statuses`,
  `squadron_staleness` (`fresh`, `quiet`, `stale`, `dead`) and
  `squadron_events` (`created`, `joined`, `task_changed`, `status_changed`,
  `stale`, `claim_overlap`, `stopped`, `left_done`, `left_stopped`,
  `closed`). Go and Swift tests assert both sides, and the web and iOS
  decoders compare through these enums.
- **Links, not copies.** A squadron holds `mission_ref`, `swarm_id`, member
  `run_id`, member `task_ref` (Mission task) and member `chat_address` /
  `session_id`. Receipts gain an additive `squadron_ref` and `member` (stage 1
  links pattern). No other record copies squadron state.
- **Additive JSON only.** Every existing `--json` shape gains new keys and
  changes none.
- **One way to stop.** Every surface that offers Stop calls `squadron stop`.
  Every surface that offers a note calls `announce`.

### 5.1 Surface by surface

| Surface | What appears, and where | Data source |
|---|---|---|
| **Plan / Mission page** | A "Squadrons" block on the Mission page, under Work. It shows each squadron working this Mission (live first, then closed) with its members, role, status, task and grade per member: "Verified by check", "Check passed, not shown to discriminate", "done (claimed)". Each Mission task row shows the member doing it ("claude-2, running 4m"), linked to that member's row. A "Launch squadron" action on the Mission opens the launch sheet prefilled with the Mission's open tasks as members' tasks, which calls `squadron new --mission` and the existing dispatch (`swarm run` / `orchestrate`) with `COMMANDEM_SQUADRON` set. The Plan board card gets a squadron chip ("Squadron: 5 of 9 running"). | `plan --json` gains `squadrons[]` (ids plus summary per Mission) from `I/squadron` filtered by `mission_ref`. The task-to-member link comes from member `task_ref`, set by `--task-ref` on join/beat or by the launch sheet. Grades come from `missiongrade.Trust` via receipts with `squadron_ref`. |
| **Bridge** | The Squadrons section (section 3). To avoid duplication, a run that belongs to a squadron member (`run_id` matches) is shown only under its squadron, and the Running section shows one line, "4 runs in squadrons", that expands the section. Waiting-on-you items keep their place in Waiting (section 1) with a "Squadron: <title>" tag, because Waiting always wins. Trouble is unchanged. | `observe --json` / `queue --json` (existing) joined to `squadron ls --json` by `run_id`. The join is done in Go (`BridgePlan` input gains `squadrons`, and a run's `squadron_ref` is computed there). Swift does not match ids. |
| **Review / Debrief** | Review groups finished work by squadron: one folded group per closed squadron, then members, then each member's receipts and evidence (check arms, branch, commits). The group header carries the closing summary. Debrief of a member's run names its squadron and role. `squadron close` writes the summary: members, done/verified/claimed counts, stopped and stale-at-close members (named, never hidden), overlaps that occurred, and spend. | `queue --receipts --json` grouped by `squadron_ref` (additive receipt field). The summary is the derived `squadron show --json` at close, frozen into the file's additive `closing_summary` so it survives receipt rollover (the swarm Outcome precedent). |
| **Log (activity feed)** | One row per squadron event: joined, task changed, went stale, claim overlap, stopped, left done, closed. Heartbeats never appear. Rows are grouped per squadron under the existing activity grouping. Task changes inside 5 minutes collapse to the last one. | A new activity source `KindSquadron = "squadron"` (`I/activity`) reads each squadron's `events[]`. Staleness is computed, so `stale` is emitted by the derivation the first time it is observed and recorded once in `events` by the next reader holding the file lock. |
| **Inbox / Needs-you, notifications** | Only real problems enter: a member stale or dead without leaving, a member `blocked`, a member `waiting_owner`, and a claim overlap the owner has not answered "always" for. Never joins, task changes, beats or done. Notification text says why ("sub-docs silent 24m, last: reading Sparkle docs"). Each kind offers an "always" answer (for example "Never notify for stale research members"), saved and never re-asked. | `inbox --next --json` gains item kind `squadron` with `reason` from `squadron_member_statuses` and staleness. The single Needs-you count stays the one computed by `NeedsYouSummary` (`NeedsYouSingleSourceTests` must stay green). The menubar, Bridge, iOS and web all read it, and none counts squadrons separately. Notifications go through `I/notifications` only for these inbox kinds. |
| **Sidebar and project rows** | A small squadron glyph with a member count on the project row while a squadron is open ("3", amber when any member is stale or blocked). The tooltip shows the title and status mix. Clicking opens the Bridge expanded on it. | `status --json` per project gains `squadron` (`{id, title, members, running, stale, blocked}`) from `I/squadron`. It is read through the existing status stream, so no new poll. |
| **Chat** | A member that is a chat tab links both ways: the member row has "Open chat", and the chat tab header shows "Squadron: <title>, role builder", which opens the member row. The coordinator chat shows a compact squadron strip above the composer listing members and statuses (inside the existing streaming leaf, not re-rendering the transcript). In-process subagents appear in the strip marked "inside this chat". | `chat_address` and `session_id` on the member, set at join from `announce --lanes` when the joining pid's owner is a chat process. Coordinator equals `squadron.coordinator`'s chat session. The chat side reads `squadron ls --json --session <id>`. |
| **Workbench pool (`workbench ls`)** | New columns: squadron and member ("Beta signing / claude-2 builder"). A reserved slot names who holds it. | `workbench ls --json` gains `squadron` and `member` per slot, matched by `workbench_dir`. |
| **Build slots** | `slot status` shows the holder's squadron/member, and each waiter with its position ("2 of 3, claude-2 in Beta signing"). | The ticket sidecar from section 4, item 4. `slot status --json` gains `waiters[]` (additive). The member's `waiting_build_slot(position, of)` is derived from the same data. |
| **Usage and accounts** | A "By squadron" breakdown: spend per squadron and per member. Derived spend is shown plainly. Reported subagent spend is marked "reported", and an unsplit in-process share reads "share of coordinator". Same-account warning: when two or more live members' lanes run on one account, the squadron row and the Usage view say "3 members share account <alias> (at 82% of its weekly window)". This is a warning, not a block. | Receipts with `squadron_ref` for run members. `usage --fleet --json` (per account) joined to member `account`. The warning threshold reuses the existing quota tiers (85% enters Trouble, per spec 10). |
| **CLI and machine surfaces** | `status` lists open squadrons in the attention view only when one has a real problem (same rule as Inbox). `brief` adds one standing-directive paragraph telling lanes to join, beat and leave, and that registration is automatic in a workbench or the build wrapper. The stdio MCP gains read-only `commandem_squadrons` (list and show, bounded, sanitized, with no action argument, modeled on `C/mcpswarms.go`). The remote MCP endpoint gains the same read-only family, filtered to the token's project scope. iOS and web get a read-only Squadrons view from the same JSON plus Stop and Note, which call the server verbs. | `I/squadron.View`. Remote MCP: `C/mcp_remote.go` tool set constant gains `commandem_squadrons`, and the token's project set filters rows. iOS and web decode via vocab enums. |
| **Roadmap** | A Mission in `commandem.toml` / the Mission file can list `squadrons = ["sq-..."]` (additive). `roadmap --json` shows it. Closing a squadron offers "Mark N verified tasks done". Only tasks whose member grade is `verified` (check red on base, green on work) are offered. Claimed or unproven tasks are listed as "not marked: claimed only". An "always mark verified tasks on close" answer is saved as a preference. | `squadron close` reads member `task_ref` plus `missiongrade.Trust`, then writes through the existing roadmap writer (with its workbench-scope refusal). Nothing is marked done without verified evidence, and no option overrides that. |

### 5.2 Existing features that must change

| Feature | Change | Why |
|---|---|---|
| `workbench take` (`C/workbenchtake.go`) | Auto-join when `COMMANDEM_SQUADRON` is set, and print the member name | owner decision 6 |
| `I/buildslot` FIFO tickets and `slot status` | Additive `wait-<seq>.json` sidecar (pid, label, cwd, squadron, member). `slot status --json` adds `waiters[]`. | wait position is not observable today |
| `ORCH/heavy.sh` | Take a slot ticket before spinning on `lockf`, and beat waiting/running | build-lock waits are invisible today |
| Receipts (`I/agents/receipt.go`) | Additive `squadron_ref` and `member`, stamped when a run starts with `COMMANDEM_SQUADRON` set | Review grouping, usage per member, grades |
| `plan --json`, `status --json`, `workbench ls --json`, `inbox --next --json`, `roadmap --json` | Additive keys as in 5.1 | integration |
| `I/activity` | New source kind `squadron` | Log |
| `NeedsYouSummary` (Swift) and the Go inbox | New item kind `squadron`, still one count | one Needs-you count |
| Bridge spec 10 section 5 | Source changes from `fleet --json active_swarms` to `squadron ls --json` (launched swarms appear through `swarm_id`). Running rows that belong to a squadron fold into it. | no duplicate rows |
| Swarm launch (`swarm run`, `orchestrate`, `conduct`) | Create a squadron linked by `swarm_id` and pass `COMMANDEM_SQUADRON` to workers | launched and self-registered groups look the same |
| `C/mcpswarms.go` sibling, `C/mcp_remote.go` tool set | Add read-only `commandem_squadrons` | machine surfaces |
| `brief` directive set | One paragraph on squadron registration | lanes everywhere learn it |
| Settings | `squadron_stale_minutes`, plus remembered answers (`squadron.claim_overlap`, `squadron.stop_confirm`, `squadron.mark_verified_on_close`, per-kind notification mutes) | owner decisions 3 to 5 and the "always" rule |
| `ORCH/lane-preamble.md` (process) | Use `squadron stop --member` or your own pid, never `pkill <pattern>` | the 2026-11-18 cross-lane kill |

## 6. Staged build plan (after the beta)

Each unit is one commit series in a workbench slot. Every listed test must be
shown red before it is trusted green. New verbs get e2e cases, new views get
snapshot cases, and window-level changes run `make live-snapshots`.

**U1. Record and verbs (Go).** `I/squadron` (store, bounds, schema refusal,
quarantine, pure `Staleness` with injected clock and the preference
threshold, `View`), `C/squadron.go`, and vocab entries on the Go side.
- A staleness table test (fresh, quiet, stale, dead; threshold 5 and 10).
  Red against a stub that drops stale members.
- An e2e test where a subprocess with no environment and another cwd joins,
  beats and leaves. A second member never beats, the clock is advanced, and
  it is still listed as stale with its last task.
- A newer-schema file is refused and left byte-identical. A corrupt file is
  quarantined.
- `stop` is refused under `COMMANDEM_AGENT_RUN=1`, while `beat` is allowed.
- A duplicate claim exits 0, writes `claim_overlap`, and warns on stderr.
  Red against a build that refuses the claim.

**U2. Derivation and registration hooks (Go plus `heavy.sh`).** Workbench git
fields, overlap, the ticket sidecar and `slot status --json waiters[]`,
receipt `squadron_ref`, the `workbench take` auto-join, and the `heavy.sh`
ticket-first change.
- Two fixture worktrees on the same file produce one overlap. A disjoint
  control produces none.
- Two fake waiters report positions 1 and 2. Killing the first promotes the
  second.
- `workbench take` with `COMMANDEM_SQUADRON` set adds a member. Without it,
  the squadron file is untouched.
- A member whose check did not fail on base grades "not shown to
  discriminate", never verified.

**U3. Bridge (Go plan input plus Swift).** The Squadrons section, the fold
of member runs out of Running, and Stop with its remembered confirmation.
- `BridgePlan` test: a run with `squadron_ref` appears once, under its
  squadron, never also in Running. Red on the current planner.
- Snapshot cases for collapsed, expanded, empty, stale and conflict. Each
  must differ from the others.
- A Swift vocab test over `squadron_*`.
- `make live-snapshots`.

**U4. Needs-you, Log and notifications (Go plus Swift).**
- An inbox test: a stale or blocked member yields one `squadron` item, and a
  task change or done yields none.
- `NeedsYouSingleSourceTests` stays green with squadron items, and a
  deliberately duplicated count turns it red.
- An activity test where 3 task changes in 5 minutes collapse to 1 row.

**U5. Plan, Roadmap and Review (Go plus Swift).**
- `plan --json` lists the squadron under its Mission. A task row resolves to
  its member.
- `squadron close` marks only verified tasks done. A fixture with one
  claimed-only task leaves it open (red against a close that marks all).
- Review groups receipts by `squadron_ref`, and the closing summary names
  stale-at-close members.
- Snapshot cases for the Mission Squadrons block and the Review group.

**U6. Chat, sidebar, workbench and usage views (Go plus Swift).**
- A chat-member join records `chat_address`. The tab header links back.
- The project row glyph appears only while a squadron is open (snapshot).
- A same-account warning test: two members on one account warn, two
  accounts do not.
- `workbench ls --json` carries the member.
- `make soak` for the coordinator strip, because it sits next to the
  composer.

**U7. Machine and remote surfaces.**
- An MCP `commandem_squadrons` test: there is no action argument, and the
  output is bounded and sanitized.
- Remote MCP: a token scoped to project A never sees project B's squadron
  (red with the filter removed).
- The `brief` paragraph is present in the generated block.
- iOS and web decode and vocab tests, plus their snapshot cases.

## 7. Owner decisions (options as first offered)

1. **D1 Store.** A separate `squadrons/` file linked to a swarm by id
   (recommended: lane-registered members leave the swarm record and its
   derive and merge consumers untouched), or extend the swarm record and
   move it to schema 2.
2. **D2 Verb name.** A new `squadron` verb (recommended), or `swarm`
   subverbs (`swarm join|beat|leave`).
3. **D3 Claim conflict.** Refuse unless `--anyway` (recommended: cheap, and
   still lets a lane proceed), or warn only.
4. **D4 Stale threshold.** 10 minutes silent (recommended), 5, or 20.
5. **D5 Stopping an in-process subagent.** Send a stop note to the
   coordinator (recommended: the only honest option), or kill the
   coordinator.
6. **D6 Auto-join.** `workbench take` and `heavy.sh` register a member on
   their own when `COMMANDEM_SQUADRON` is set (recommended), or require an
   explicit join.

## Owner decisions (2026-11-18)

1. Storage: a separate store, one small file per squadron.
2. Verb: a new `commandem squadron` command (join, beat, leave, ls, show, stop, close).
3. Duplicate claims: warn and let the lane proceed (the answer can be remembered); the Bridge flags the overlap.
4. Staleness: 10 minutes of silence by default, a preference in Settings; a stale member is never dropped.
5. Stop: per member, a lane inside the coordinator's chat gets a stop note (only that lane stops); process-owned lanes stop directly. Plus a separate "Stop squadron" action that stops every member, with one confirmation that can be skipped in future.
6. Registration: automatic when a lane takes a workbench or uses the build-slot wrapper; lanes may add role and task by hand.

Standing owner rules that apply: every prompt offers an "always" choice saved as a preference; an answered question is never asked again; no restriction beyond the user's own rules.

## Owner decisions on integration (2026-11-18)

1. Launching a squadron on a Mission fills members' tasks from the Mission's open tasks.
2. The remote MCP endpoint gets a read-only squadrons view, scoped to each token's projects.
3. The coordinator chat shows a squadron strip above the composer (needs a typing-under-load check before it ships).

## Additions after reviewing a shipped competitor (2026-11-18)

Paseo (0.16.x) ships a coordinator chat that launches one sub-agent per issue, each with its own agent, model, worktree and optionally another host, a "N subagents" chip in the chat, and a sidebar grouped into Working / Ready to review / Done. To stay at least that broad (our own look, not a copy):

1. Launch from chat, not only from a Mission: a coordinator chat can create a squadron from a natural request ("fix the issues labeled ready, one worktree each"); members still link to Missions when one exists.
2. Routing preferences by kind of work: the launcher applies the owner's role and model tiering automatically (strongest model for hard bugs and design, a builder model for UI, the smallest for docs and mechanical work), shown per member and overridable per member.
3. A members chip in the coordinator chat, part of the squadron strip, opening the member list.
4. Members on other machines: the member row shows its Outpost when it does not run on this Mac.
5. Sidebar grouping by squadron state (working, ready to review, done) alongside projects.
