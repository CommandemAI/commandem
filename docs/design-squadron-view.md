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
- `heavy.sh` calls `squadron beat --status waiting_build_slot` before it
  waits, and `--status running` once it holds a lock, when the environment
  names a member. That stopgap closes the build-lock gap before unit 2's
  derivation lands.

### 2.3 Heartbeat staleness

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
| Stop member | members with their own pid: kill that process tree only (the same kill path runs use). In-process subagents: a stop note to the coordinator. Never a pattern kill. | confirm |
| Stop squadron | stop each member as above, then close | confirm; refused in unattended runs |
| Dismiss | hides a stale or stopped member from the row, and records an event | free |

## 4. Collision prevention

1. **Overlap is computed, not reported.** For each pair of live members, the
   row model intersects their `touched_paths` (derived from git where a
   workbench exists, reported otherwise) and their `claims`. It also flags
   any member touching the reserved files (`C/agentq.go`, `runner.go`,
   `autopilot.go`, `orchestrate.go`, `I/agents/*`), because those are one
   lane at a time.
2. **Warn before a claim.** `join` and `beat --claim` check every other live
   member, including stale ones, since a stale lane may still hold work.
   - An exact unit-key match, or a declared path overlapping another member's
     touched paths, prints `commandem: unit "signing" is already claimed by
     claude-1 (running, 2m)`. It exits non-zero and records nothing.
   - `--anyway` records the claim and a `conflict_warned` event, and the row
     shows the overlap (Decision D3).
   This catches the duplicate signing work at its start, not at merge.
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

## 5. Staged build plan (after the beta)

Each unit is one commit series in a workbench slot. Every listed test must be
shown red before it is trusted green.

### Unit 1: record and verbs (Go only)

`I/squadron` (store, bounds, schema refusal, quarantine, a pure `Staleness`
function with an injected clock) plus `C/squadron.go` (thin verb), vocab
entries, and e2e cases.

Tests that can fail:
- A staleness table test: fresh, quiet, stale, and dead. Red against a stub
  that drops stale members.
- An e2e test where a subprocess with no environment variable and a
  different cwd joins, beats and leaves. `ls --json` shows it. A second
  join from another "lane" without beating, after the clock is advanced,
  is still listed as stale with its last task.
- A newer-schema file is refused and left byte-identical. A corrupt file is
  quarantined.
- `stop` is refused under `COMMANDEM_AGENT_RUN=1`, while `beat` is allowed
  there.

### Unit 2: derivation and collisions (Go)

Derive branch, last commit and touched paths from the workbench. Derive the
slot holder, and the queue position through the ticket sidecar (touches
`I/buildslot`). Link receipts and the verifier to members by branch and run.
Compute overlap and the claim warning.

Tests that can fail:
- Two fixture worktrees that edit the same file produce one overlap. A
  control with disjoint files produces none.
- A duplicate `--claim` exits non-zero without `--anyway`.
- Two fake waiters report positions 1 and 2. Killing the first makes the
  second position 1.
- A member whose check did not fail on base grades as "not shown to
  discriminate", never "Verified".

### Unit 3: Bridge section (Swift, plus web and iOS read-only later)

Squadrons section rows (collapsed, expanded, empty, stale, conflict) as one
document. Actions are wired to existing verbs.

Tests that can fail:
- Snapshot cases for the five states. Each must differ from the others.
- A decode test over a frozen `squadron ls --json` fixture.
- `make live-snapshots` for the assembled window.
- `make soak`, if the section streams.

## 6. Owner decisions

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
