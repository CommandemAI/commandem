# 04. Red team of 01/02/03 and design 17 (the repo was not edited)

Repo `/Users/scarcrux/Code/Commandem`, main `f30ffea7f`, read 2026-11-12 ~19:00. Load average 12.9 on 16 cores
during my checks, so my one timing is SOFT. Counts, sizes and code reads are load-proof.
Grades: PROVEN = I read the line or ran the read-only command today. CARRIED = taken from 01/02/03/17 unchecked.
INFERRED = follows from proven facts, not run. Nothing was built or executed beyond read-only commands.
`C/` = cmd/commandem, `I/` = internal, `S/` = the support dir.

## (a) Verdict

The direction is right in three places: policy computed once in Go, one verifier with a closed outcome vocabulary,
and a record of who/when for facts that have no home. It is wrong, or unproven, in the order of work and in three
load-bearing joints.

1. **Drop the `run.*` event family and the agents.json dual write.** 02 breaks its own rule ("journal only for
   facts with no other home"). Receipts are already the terminal run log. Fix receipts (id, run id, Mission) instead.
2. **Decide the roadmap's shape before writing Mission events.** The manifest grew 0.74 MB to 4.33 MB in 60 days,
   753 commits in that window touch nothing else, and 19 worktree copies hold 15 different versions. Every Mission
   event design sits on that file. 02 says "this design does not fix it"; then the design is built on sand.
3. **Put links first, storage last.** The dossier, timeline, Review and grades wait on `mission_ref` at dispatch
   (0.8% of receipts today), not on a journal and not on SQLite. No document puts linking on the critical path
   except 17's slice V2.

Also: the second-strongest grade ("accepted by you") rests on the weakest mechanism in the system; SQLite is
premature; the read-path "conviction" is unmeasured by this project's own standard; and the experiment sections
describe a future tracker while the 307 GB that exists is mostly repository checkouts.

## (b) Contradictions

| # | Topic | Quote A | Quote B | Which is right |
|---|---|---|---|---|
| 1 | Order of work | 03 s7: "Do stages 0-3 before any storage work"; journal is stage 4 | 02 s7: smallest first step is `I/journal` with `owner.seen` | Neither. Links at dispatch come first; a minimal journal is small and should not wait for the stream work; index.db should wait for a measured need |
| 2 | What the dossier waits for | 03 s6: "Building the dossier UI before stage 4 produces a screen with nothing true to show" | 16 S4: Mission page read-only from G2/G4/G7 before S5 provenance; 02 class (a): "a projection. No new record" | 16 and 02. But all three miss that it is empty without links (01: archived run to Mission 0/228) |
| 3 | Judges vs owner | 02 s4: "check ... > judges > owner > claim" | 17 s1.3: "`check` > `owner` > `judges` > `claim` > `unknown`" | 17, on its own evidence (F7: both judges missed a planted real bug). But see finding 5: `owner` needs a real basis first |
| 4 | What counts as done-verified | 16 s2 row 1: "status done AND `done_basis` is `check` or `owner`" | 17 s10.1: "`done_verified`: ... `check` only. Add row 1b `done_accepted`" | 17 |
| 5 | Where `check_failed_after_done` lands | 16 s2 and 02 s4: stage `done_unverified` with that reason | 17 s1.3: override, stage "needs your review, and Trouble on Bridge" | 17 (a broken done Mission is the owner's queue), with the flaky guard |
| 6 | Outcome vocabulary | 02 s4: `vacuous`, `inconclusive` | 17 s1.2: eight outcomes (`not_discriminating`, `could_not_run`, `passed_unapproved`, ...) | 17. 02's two words must be retired, not kept as synonyms in vocab.json |
| 7 | Who writes check events | 02 s2 table: check family writer is "Commandem only" | 17 s3.2: "`check.accepted{rev, red_run, actor}` (new type, owner verbs only)" | 17 needs the type; it belongs in the `owner` family so the writer rule stays true |
| 8 | Where fails-first exists | 02 s0: "Only `I/operationintegrate` does it today" | 17 F5: two implementations | 17. PROVEN: `behavioralRed` at `I/operationintegrate/gates.go:260` and `I/chatchecks/check.go:206` |
| 9 | Mission event store | 16 G3: "`mission_events.jsonl`" | 02/17: the journal | Journal. 16 must be edited before a lane builds G3 from it |
| 10 | Verification records before the journal | 17 s4.2: "`verifications.jsonl` ... written with the 02 envelope shape ... adopted as a journal segment without conversion (assumption A2)" | 02 s2: envelope has `seq`, `prev`, `origin.machine`; path is `journal/<machine>/<yyyy-mm>.jsonl` | Incompatible as written. No machine id exists in the code (grep: none). Adoption means inventing `seq`/`prev` later, i.e. rewriting. Write to the real journal package from day one |
| 11 | Journal and iCloud | 02 s8: "decide deliberately whether the journal joins the iCloud allowlist"; s7 reason 4: per-machine files "sync without a protocol" | 03 s2: "the current month's segment and index.db are never synced" | 03's rule makes sync useless for seen/dismissed (a second Mac learns it up to a month late). And sync-state is not set up on this machine (`S/agents.json` is a regular file, PROVEN). Cut multi-machine from v1 |
| 12 | Authorization from the record | 02 s8: "Authorization from the record. Never. It is evidence, not a grant" | 02 s5: "The record is primary; `ledgers.json` is a checkpoint"; 02 s4: "`phase_approved{phase:full}` is refused unless ..." | The first. A reserve granted from journal balances, and a phase unlocked by a journal event, ARE authorization from the record |
| 13 | Projection storage | 02 s2: projections are "cache files with a (segment, offset) high-water mark" | 03 s2: "one `index.db` ... holding projections" | Pick one. Building four cache-file projections and then replacing them at stage 5 is throwaway work |
| 14 | Failed run waits for the owner | Spec 10 decision 2: "Recommended: 48 hours, stated on screen" | 02 s7 step 1 builds "a failed run waits until opened or dismissed" as if decided | Owner's call, still open in spec 10. Do not let the first journal slice settle it by being built |
| 15 | Crew sessions | 02 s5: "The coordinator holds it in memory; a relaunch ends the session" | Owner decision: Crews with bounded background sessions | Unresolved. Long-lived Go verbs self-exit on every install (binwatch). 378 commits touched `cmd`/`internal` in 14 days = 27 a day (PROVEN). A session that dies on relaunch dies about hourly |
| 16 | Signal identity | 02 s1: Signal "KEPT", `stableSignalID` | 02 s1 rule: "an event stores the id AND the name ... A rename never rewrites history"; 01 s2a: signal ids are "project-name based; not persisted" | `signal.fix_linked` would store an id that changes on rename. Signals need the `p-` id in the hash before any fix link is recorded |
| 17 | Is storage speed a problem | 03 s0: "Storage speed is not the convicted problem. The stores are small" | 01 s10: "NOT true for the manifest (49 MB parsed fleet-wide), `health.json` (7.26 MB rewritten whole)" | 01. The slow store is the roadmap, which neither 02 nor 03 changes |
| 18 | Small counts | 03: 197 internal packages, 65 env-gate sites, "~95" schema constants (01) | 01: 217 packages. Mine: 42 direct `Getenv` sites for the two markers; 115 `SchemaVersion = N` lines in non-test Go | Counts are regex-grade in every document. None changes a conclusion |

## (c) Findings, ranked

### 1. CRITICAL. The agents.json / `run.*` dual write cannot be made correct, and is not needed

Claim (02 s2): agents.json "emits `run.*` in the same critical section as the phase write"; mitigations are "emit
inside the same flock; idempotent re-emit by the reconcile sweep; an invariant test".

Evidence.
- `I/agents/agents.go:436-476` (`mutate`): the closure `fn` runs, then `capTerminalRunsLocked`, then `writeCaps`,
  then `save`. There is no point inside it where "the write committed" is known and the lock is still simple to
  reason about. An event emitted in `fn` precedes a save that can still fail.
- `I/agents/filelock_unix.go:24-38`: on Unix, if the lock file cannot be opened or locked, `fn()` runs UNLOCKED and
  the function returns nil. `mutate` discards even that return (`_ = withFileLock`). The "same flock" is best effort.
- `store.WithLock` (`I/store/store.go:98-111`) is the same: "proceeding UNLOCKED".
- `commandem kill` SIGTERMs workers by design, so a worker dying between two writes is routine, not rare.
- agents.json is in the iCloud allowlist (`I/support/statesync.go:13`); the lock file is local to each machine.

Failure sequences.
- S1 event-then-save. Worker emits `run.finished{done}` inside `fn`; `save` fails (disk full, or the schema ceiling
  refuses the write-back). State says executing. The reconciler later marks it failed and emits
  `run.finished{failed}` with the same `idem` key. 02 says "readers drop duplicates". First wins: the journal says
  done, the store says failed, permanently. The idempotency rule makes the wrong event immortal.
- S2 save-then-event. Worker saves Done, is killed before the append. The sweep re-emits later with the sweep's
  time and the sweep's actor. The Timeline shows the run finishing when the sweep ran.
- S3 kill race. `PutRun` refuses a late `Executing->Done` (`ErrTerminalRun`). If the worker's event was appended
  before the refusal, the journal holds a finish that the store rejected.
- S4 cap. `capTerminalRunsLocked` moves runs out at 200, the archive drops them at 5,000. A sweep comparing journal
  to store cannot tell "evicted" from "drifted".
- S5 older writers. The installed tag `v1.1.0` is 5,867 commits behind main; a stream child keeps old code until
  binwatch fires; workbench test binaries; an Outpost. Each mutates agents.json and emits nothing. Drift is the
  normal state, so the "invariant test" can only hold in `go test`.
- S6 lock order. Emit under the agents flock takes the journal lock second. 02 also wants actor attribution
  "cross-checked against the recorded worker pid of that run", which reads agents.json from a journal writer.
  Two flocks taken in both orders deadlock silently, and `kill` ("must never block") is one of the writers.
- S7 sync. With sync-state on, another Mac replaces agents.json whole. Runs appear and vanish with no local event.

What to change. Remove the `run` family from the journal. Run history is class (c) in 02's own table: receipts are
append-only and never deleted (`receipt.go:266-270`, 01). Give the receipt an id, make `run_id` mandatory, add
`staged_at/approved_at/started_at` fields to the run, and let the Timeline read runs + receipts. If an event per
phase is ever needed, use an outbox INSIDE agents.json (one atomic write, drained later), never two files.
Is the bounded journal a stable resting point? Only without `run.*`. With it, it is a half-migration: 02 itself
lists "make run state a projection of the journal" as the next step once drift appears, and drift is guaranteed.

### 2. CRITICAL. The roadmap file is not tenable, and every Mission event depends on it

Claim (02 s2): "The manifest stays the source of truth ... PRIMARY, unchanged, hand-editable." 02 s8: "4.3 MB and
touched by 55% of commits is its own scaling problem; this design does not fix it."

Evidence (PROVEN today).
- Size on main: 737,794 bytes 60 days ago; 2,768,873 at 30 days; 4,240,909 at 7 days; 4,328,960 now. 5.9x in 60 days.
- 2,177 of 3,955 commits in 60 days touch it; **753 touch nothing else** (19% of all commits are roadmap bookkeeping).
- 19 worktrees of this repo hold a manifest; 15 distinct hashes; Mission counts 941 to 1,006. Three workbenches
  hold 1,006 Missions against the primary's 1,005, so a workbench already knows a Mission the trunk does not.
- `WriteMissions` (`I/registry/manifest.go:265`) rewrites the whole file per edit. One read costs 0.37 s
  (`roadmap Commandem --json`, n=1, loaded). `S/roadmap_locks/` holds 1,062 lock files (01).
- 2,623 `[[mission.comment]]` entries live in it: an append log stored inside a hand-edited, git-merged file.
- 787 of 1,005 Missions are done (17 F3) and are parsed on every read forever.
- No merge driver, no `.gitattributes` rule for it (file read). 36 commit bodies in 60 days mention conflicts; 106 merges.
- The 2026-10-20 incident (`I/workbench/guard.go:3-9`): three lanes wrote the primary's copy from a workbench. The
  guard treats the symptom. The cause is that the roadmap is one per worktree while the owner means one per project.
- The manifest has no schema version (01 s8).

Failure scenarios.
- Provenance is "unknown" on the main path. A lane ticks a task in its workbench through the seam (event A, in the
  shared journal, about the workbench copy). `workbench land` rebases; git writes the trunk's bytes. On the next
  read the primary sees a new sha and emits `mission.observed_change` with actor `unknown` (event B). Either the
  Mission shows two changes, or `idem` drops one and it is unspecified which. 02 s9 lists this as not verified and
  says it "decides how useful task provenance is in practice". With 4 workbenches per provider it is the common case.
- Events about work that never lands. A lane marks a Mission done on a branch that is abandoned. The journal says
  done by agent X; trunk never agrees. The envelope has no worktree, branch or commit in `subject`.
- At the current growth rate the file passes 10 MB in the new year. Every reader, every lane's rebase and
  every `roadmap_observed.json` diff scales with it.

Options, honestly.

| Option | Hand-editable | Git-merged | Conflicts | Parse cost | Migration |
|---|---|---|---|---|---|
| Keep one file | yes | yes | every lane touches one file | grows without bound | none |
| One file + done archive + comments moved out | yes | yes | same class, smaller | about 5x smaller today | small; does not change the conflict class |
| **One file per Mission** (`.commandem/missions/m-<id>.toml`), campaigns and experiments stay in `commandem.toml` | yes | yes | only when two lanes edit the same Mission | read what you need; mtime cache | medium: 6 writer files (PROVEN list below), the managed block, GitHub sync, Swift's direct read, a flag day across 19 worktrees |
| State (status, ticks, comments) in the journal; definition in git | definition only | definition only | none for state | small | large; status stops being hand-editable; needs an export for Outposts |
| Database + export | no | no | none | best | largest; breaks SPEC's "manifest is the contract" |

Recommendation: one file per Mission, comments moved to the journal, an explicit `rank` field replacing array
order, and a `manifest_schema` field shipped FIRST so an older binary refuses instead of clobbering. Then per-file
`git log` gives real change history for free and the out-of-band detector diffs one small file. Whether status
should later leave git entirely is the owner's decision 1.
Callers of the write seam are 6 files, not 02's 8: `C/roadmap.go`, `C/mission_migration.go`,
`C/workspace_export.go`, `C/adopt.go`, `C/roadmapsync.go`, `I/health/health.go`.
Hazard to close before any layout change: `I/health/health.go:1323-1349` seeds a starter roadmap when it finds no
Missions. An old binary running `health --apply` against a migrated repo would write a `[[mission]]` block back.

### 3. HIGH. Links, not storage, are the critical path; nobody sequenced them first

Claim: 03 s6 says the dossier and timeline "need stage 4"; 02 s7 starts with seen/dismissed.

Evidence: receipt to Mission 4/500, archived run to Mission 0/228, receipt to run 166/500, no run id in the child
environment (01 s2). `AppendReceipt` is called from five cmd files only (01). Chat, nudge and Managed Agents write
no receipt (01 s6; I confirmed zero `AppendReceipt` in `C/chat.go` and `C/chat_checks.go`).

Failure scenario: the journal, the index and four read models ship, and the Mission page shows "no runs" for
nearly every Mission, because the join key was never written. 02 s0 point 3 says exactly this and then does not
order the work by it.

What to change: stage 1 is `COMMANDEM_RUN_ID`, a receipt id, mandatory `run_id`, "a Mission or an explicit none"
on every launch surface, a base-project field for workbench runs, and a binary/commit stamp. All of it is additive
fields on existing stores. Report coverage in `doctor` so the number is watched.
Owner context that sharpens this: owner memory says chat is the main function and "chat checks first". Chat is the
path with no run, no receipt and no cap (01 s6). The accountability design covers queued runs best and the main
product surface least.

### 4. HIGH. One forged or confused event can hide a failure, mint a grade, or widen spend

Claim (02 s2): "Agents never append to the record. They run `commandem` verbs"; attribution is "best effort".

Evidence: the journal is a user-writable file; the gates are 42 `Getenv` sites plus `agentSelfGate`
(`C/plugin.go:219`); `IsUnattendedChild` is one env read (`I/agents/agents.go:846`); CLAUDE.md records that the
marker is strippable and that wrapper forms leak past the deny list. An unattended run can already set a Mission
to done: the self-gate lists `roadmap` only with `--approve-design` (`C/plugin.go:255`, PROVEN; 17 F10).

What one event does, per projection:

| Projection | Event | Effect |
|---|---|---|
| Needs-you | `owner.dismissed` / `owner.seen` on a failed run | the failure leaves the owner's list for good. This is WORSE than today's 48-hour window, which at least shows it. 02's first slice creates the hole |
| Review / grades | `verdict.recorded{basis: owner}` | "Done, accepted by you" |
| Grades | `verdict.recorded{basis: check}` naming an invented check run | "verified by check", unless the projection re-reads the check run and its evidence hashes |
| Check authoring | `check.accepted` (17) | an agent accepts its own check; fails-first then proves the agent agreed with itself |
| Bridge | `signal.fix_linked` / `fix_resolved` | a Trouble row reads "fix running" or resolved |
| Budget | `budget.opened{cap}`, `released`, `settled{usd:0}` | more spend; `settled{known:false}` closes a scope (denial) |
| Experiments | `phase_approved{full}` | unlocks the paid phase |
| Outposts | `import.outpost_batch` | arbitrary remote events with arbitrary actors |

The likely actor is not hostile. It is a helpful agent that runs a dismiss or accept verb to "clean up".

What to change.
- Projections never trust an event for a control decision. Resolved = the signal is gone. Verified = the check run
  record exists with matching hashes, and re-check reproduces it. Budget = today's ledger in the run record plus
  an in-memory admit, with the journal as a receipt.
- A dismissal with a weak basis collapses the row ("3 dismissed, not confirmed by you"); it never removes it.
- The `actor.basis` vocabulary is missing `web_device:<id>`, `mcp`, and `plugin`. A paired phone approving through
  `/api/dispatch` has no honest basis value today.

### 5. HIGH. "Accepted by you" outranks judges but has no mechanism behind it

Claim (02 s2): owner "only with a positive basis (`app_ui`, `tty`, `touchid`)". 17 ranks `owner` second.

Evidence: 02 names `app_ui` and gives no mechanism. The app execs the CLI (394 call sites); the CLI can only learn
"the app called me" from something the app passes, and an agent with a shell can pass the same thing. `tty` is
forgeable (CLAUDE.md, cap audit). A Touch ID helper exists (`commandem-touchid`), wired to the cap broker only.

Failure scenario: an agent finishes, runs the accept verb with the app's marker, and the Plan reads "Done,
accepted by you". The owner's own word is the one an agent can counterfeit most cheaply.

On question 6 (is "mutations stay argv because 65 gates read env markers" principled?). No. It is a compatibility
choice dressed as a security constraint. Argv adds no authority check that a socket lacks; the gate is equally
strippable on both. 03 is right that porting gates to peer-pid lineage is real work and right not to do it now.
It is wrong to call the env gates "the single most important constraint": they are the weakness.

The right long-term model, in order of when:
1. Now, cheap: flip the default. Owner-class writes require a positive proof; absence of a marker is `unknown`
   (02 already says this; make it a test on every owner verb).
2. Next: a per-launch secret the app holds in memory and passes on an inherited file descriptor, checked by a small
   broker. Touch ID for the two acts that mint grades: accept work, accept a check. Without either, the UI says
   "accepted (not confirmed)".
3. Then: per-run capability tokens minted at spawn and held in broker memory (the cap broker pattern, which the
   audit found sound), so an agent verb is identified by what it holds, not by what its environment lacks.
4. The actual boundary: the kernel sandbox as the default for unattended runs, denying writes to the support dir.
   Only then is the journal not agent-writable. Codex already runs with workspace-only writes; what a `commandem`
   verb called from inside that sandbox can write to the support dir was not tested.
None of this is in 02, 03 or 17 as a stage.

### 6. HIGH. Project identity: `p-` ids in the manifest do not identify a project

Claim (02 s1): Project gets `p-<8hex>`, "minted once, written to the manifest and registry entry".

Evidence: the manifest is git-tracked, so all 19 worktree copies carry the same id, as will every clone, template
copy and research checkout (`baseline`, `source`, `build-tree` are worktrees with manifests, PROVEN). A workbench is
registered as its own project with a blank command set (CLAUDE.md, workbench section). The registry already has 1
duplicate name and 1 duplicate working_dir; `health.json` has 1,209 entries and agents `State` 681 for 76 projects
(01). `RenameProject` migrates the entry and groups only; its own comment says it does not migrate ack/snooze
(`I/registry/rename.go`, lines 2-7 of the function comment).

Failure scenario: two registry entries share a `p-` id. Every join on project returns both, or the workbench's
runs attach to the base by accident with no rule saying which was intended.

What to change: the id in the manifest names the repository lineage. A registered project is (lineage id, git
common dir). A workbench is an ATTRIBUTE of a project: `kind = workbench`, `base = p-...`, `worktree = name`.
`I/workbench/guard.go` already compares git common dirs, so the mechanism exists. Runs and receipts carry the base
project plus the worktree name. Minting ids does nothing about the 1,133 dead health entries or the 605 dead State
entries; that needs a prune keyed on the registry, which is stage 0 work.
Cost not stated anywhere: 53 `chatWorkbench.*` preference keys, the hidden-workbench logic in `status`, and
provider transcripts keyed by cwd all assume the current shape.

### 7. HIGH. The hash chain, `seq` and "never pruned" produce false alarms and block necessary deletion

Claim (02 s2): `prev` = "sha256 of the previous line in this segment"; total order by `seq`; readers skip torn tails.

Problems.
- Every append must read the tail under the lock to get `seq` and `prev`, then fsync. Go's `Sync` on macOS is a
  full flush. `owner.seen` on opening a list of N rows is N of these unless batched. Unmeasured.
- A torn fragment is preserved by `AppendLine` (`store.go:262-264`). The next writer chains to the fragment or to
  the last valid line; unspecified. Either way a verifier later reports a broken chain after any crash.
- When the lock fails open, two writers take the same `seq` and fork the chain. The check then reports tampering
  where there was a lock failure. 02 says owner/verdict/budget appends must fail closed; the other families do not.
- A same-user process recomputes the chain (02 admits it). So the chain catches crashes and the owner's own `jq`
  edits, and misses the adversary. That is negative value.
- 02 s4 point 8: "A study cites journal segment hashes". The current month's segment changes with every append.
- Append-only and never rewritten collides with two existing promises: `chat --incognito` purges Commandem
  artifacts on exit (`I/agents/chat.go:1812-1819`), and test writes must never reach real state. This project has
  leaked tests into real stores repeatedly (66,914 preference domains; a 107 MB perf log that tests append to,
  01 s1f). A test event in a never-pruned journal is permanent.

What to change: no per-line chain in v1. Seal a segment when its month closes and record the seal hash in the
next segment; studies cite a sealed segment or (segment, byte offset, prefix hash). Add a hard test-origin guard
and a stated rule for incognito (emit nothing with a session subject). Define a supported excision procedure.
Volume is not the problem: the largest existing log is 22k rows; a year at 5k events a day is under 2M rows and
about 1 GB. Concurrency on one machine is fine under `store.Lock` when it fails closed.

### 8. MEDIUM-HIGH. SQLite now is premature, and the fallback rule doubles the query code

Claim (03 s2): add modernc SQLite as a rebuildable index at stage 5; "version mismatch = rebuild"; a binary seeing
a newer index "falls back to file scans".

Is the spike representative? No, and 03 says so: one run, loaded machine, 8 writer processes, no reader/writer
mix, no kill loop, no herd. Fine as a build check, not as evidence.

Problems.
- Need. 19 live runs, 228 archived, 503 receipts, 0 Operations, 0 swarms, 0 chat checks. A Go fold over a few MB of
  JSONL is milliseconds. The one slow input is the manifest, and an index keyed on the manifest sha is invalidated
  every few minutes while agents edit it. The index does not fix the thing that is slow.
- "Falls back to file scans" means every projection has two implementations that must agree, tested forever.
  Better: name the file by schema (`index.v7.db`) so old and new binaries each keep their own, and delete old ones.
- Schema churn. With about 27 Go installs a day and many lanes, the index schema number will move often; each bump
  is a full rebuild for whichever process touches it first, inside an interactive verb.
- `commandem backup` walks the whole support dir and skips only two file names and `*.lock`
  (`C/backup.go:27-30, 73-90`, PROVEN). It would copy a live WAL database mid-write, and today it would also try to
  archive 318 GB.
- Cost: +8.2 MB and 26 modules against a dependency doctrine that has refused an SDK for the product's main vendor.

Recommendation: define `I/projection` behind one interface now, implement it with in-memory folds, and add SQLite
when experiment unit rows exist and a measured query exceeds a stated budget on a quiet machine. That is the one
use 03 itself calls clearly earned.

### 9. MEDIUM-HIGH. The read-path case is not convicted by this project's own standard

Claim (03 s0): "The convicted problem is the read path."

Evidence: every timing in 01, 02 and 03 was taken at load 13 to 16. 01 calls the 97 spawns a minute "an UPPER
BOUND and confounded" by test binaries writing the same log. The measured reads are 0.06 to 0.9 s. No measurement
shows a user-visible cost. 03 itself says that if stage 3 does not cut idle CPU "the cost is SwiftUI invalidation,
not polling". CLAUDE.md's soak section says a rate measured on a busy machine is not evidence.

What is solid without timing: counts that disagree between panes, eight Swift files reading Go stores, four copies
of the label table, and a board that goes empty on one bad manifest. Those justify read models. They do not
justify a stream rewrite or a socket.

The cheapest measurable win is not architectural: one verb, `activity <project> --news-json`, is 52% of the last
42,000 logged spawns (01 s4). Remove or stream that single poll, then measure on a quiet machine.

The stream's failure model, which 03 does not write down:
- Restarts. The stream child exits on every binary replacement, about 27 times a day here. Each reconnect resends
  every model in full. Needs a per-model version so an unchanged model is one line.
- Backpressure. The pipe is 64 KB and the app has documented multi-second main-thread wedges. A blocked child
  stalls its own collectors. Needs latest-wins per model in the child and a size limit per event.
- Large payloads. The board is 3.09 MB and one project's roadmap 4.75 MB. These must never ride the stream. Send
  "changed, version N" and let the pane fetch a page.
- Skew. The app compiles generated types; the CLI changes hourly. `policy_version` detects it; no document says
  what the app does next. Decide: additive-only for streamed models, and a visible "core is newer" line.
- Stage 1's gate ("grep count of queue exec sites = 1") is a code-shape gate, not an effect.

### 10. MEDIUM. One verifier: sound design, three unpriced costs, one hidden bottleneck

Sound, briefly: 17 is the strongest of the four documents. The outcome table, "a record is never upgraded", the
feedback/verdict split, and the corpus written red-first are right. F1 (0 of 503 receipts meet the strict rule) is
the most useful single fact in the set.

Problems.
- Can it be extracted before the journal? Yes for the function. The storage is the throwaway part (contradiction
  10). Land a minimal journal package first; it is small (the `interactionevents` append is the precedent).
- Clean checkout cost. Defaults are a 120 s per-check timeout and a 20 min wall budget (17 s2.2). CLAUDE.md puts the
  full Swift suite at 10 to 20 minutes under load, and this Mac's build limit is 2. Any Mission whose check builds
  Swift is `could_not_run` by default, twice (two arms). The product is half Swift.
- Chat-originated work. The subject is a captured patch over HEAD. Four chat proxies and other lanes share
  checkouts; the patch can contain another lane's uncommitted edits. Owner-invoked only, and refused under
  incognito. So the main surface gets a verdict only when the owner asks.
- Outposts. The node verifies and the Mac displays "verified on <node>". That is a remote claim carried by a
  bearer token, with a verifier version the Mac does not control. No node exists to test (all four documents).
- Managed Agents: 17's answer (no verdict until a commit can be fetched) is honest. Keep it.
- Re-verification at 1,600 Missions is not the risk. There are 23 checks and 0 verified Missions. The risk is the
  reverse: authoring. Zero Missions in the fleet have a ready check (17 F3). Every check needs the owner to read an
  approval screen. 218 open Missions here means the throughput limit of the whole accountability design is owner
  reading time, and nobody measured it. Expect most Missions to stay "unchecked" and design the Plan for that.
- A sweep with a 10 minute budget that reports "checked 14 of 31 due" every time is a standing count that never
  drains. That is the notification-budget problem the owner's-eye audit exists to catch.
- 17 s7's accuracy test calls the API directly from a harness. So the next experiment the owner will run emits no
  `experiment.*` event, because 02 makes Commandem the writer of that family.

### 11. MEDIUM. Experiments: the documents describe a tracker; the disk holds checkouts

Claim (03 s2): per-study `MANIFEST.jsonl`, unit rows in the index, prereg hash, pinned binary. 02 s4: eight rules.

Evidence: in a bounded walk five levels deep I counted 3,220 `.git` directories and 750 `__pycache__` under
`S/research-archive` before stopping (PROVEN as a floor). The 140 GB is mostly agent workspaces. Study roots hold
free-form JSON (`binding.json`, `plan.json`, `query-001-intent.json`). `S/orchestration` (167 GB) mixes scripts,
handoff notes and lane directories. No `ExperimentRef` exists on any Go struct (01). Experiments are run by
scripts and agents, often in `/tmp` (02 s4 point 7).

Do 02 and 03 solve it? No. They specify events for experiments Commandem runs. They do not touch the 307 GB that
exists, give no retention rule, and assume a writer that is not how experiments are run here.
"A hopeless jq pipeline" (03) is overclaimed: the problem is that no uniform row exists, not that SQL is missing.

Minimum that makes an experiment reproducible and queryable, none of which needs the journal or SQLite:
1. `STUDY.toml` in the study root: `x-` id, prereg path and sha256, repo commit, copied binary and its sha256.
2. `units.jsonl`, one fixed-schema row per unit, written by a Go verb the harness calls (`experiment unit
   --append`): unit id, arm, control flag, resolved model id, prompt sha, outcome, cost, known/unknown, run id if
   any, times, evidence pointers with hashes.
3. `experiment seal`: writes the file-hash manifest and records the seal; after it, workspaces are deletable.
4. `experiment units --json` scans every study's `units.jsonl`. At 92 studies this is a plain scan.
5. A retention rule: checkouts are replaced by a diff plus the base commit at seal time.
The prereg sha and the pinned binary (17 V0) are the right first step and are already agreed by 03 and 17.

### 12. MEDIUM. Upgrade, downgrade and restore are unaddressed

- Mixed binaries are permanent here: the installed app, its stream child, the daemon, the web server, 4 chat
  proxies, workbench test binaries, and a release tag 5,867 commits old that `commandem update` would install.
  Any design that needs every writer to emit events is false on day one.
- The journal envelope has `v` per line; 02's ceiling rule speaks of "a segment stamped with a newer `v`". Lines of
  two versions will share a segment. Payloads have no version of their own.
- The design adds version axes without a list: envelope `v`, index schema, `policy_version`, `bridge_schema`,
  verification `schema`, `rule_version`, `verifier_version`, judge view version, manifest schema. On top of 115
  existing constants. Keep one table of them in `contract/` and test it.
- Restore: `backup --restore` replaces files. Restoring an older agents.json under a newer journal, or the
  reverse, is drift by construction. No document says what a restore does to a journal.
- Backup today walks 318 GB (finding 8). Fix before adding more state.

### 13. MEDIUM. Multi-lane development will break the migration in three known places

- `C/agentq.go`, `C/runner.go`, `C/autopilot.go`, `C/orchestrate.go` hold every receipt site (01). Linking, the
  verifier call, `origin_signal`, the budget ledger and the engine seam all edit these four files. Parallel lanes
  there will collide on every land.
- Spec 10's groundwork is "22 modified + 3 untracked files" in one worktree, uncommitted. It touches the same
  files. It rots daily and blocks or conflicts with stage 1.
- A roadmap layout change meets 19 worktree copies. A lane that rebases across it sees a 4.3 MB file deleted on
  one side and modified on the other.
- `cmd/commandem` is one package of 121k lines importing 189 packages. Any lane's compile error in it breaks every
  lane's build after a land, and `go vet`/tests for it are the slowest in the repo.

### 14. LOW-MEDIUM. Smaller items

- 03 s3 offers the web API on a unix socket "no bearer token, peer-cred instead". The web server is bound to
  `0.0.0.0:7375` today (01 s4). Read models add `actions[]` to payloads a phone renders; the per-route scope gate
  must be re-proven for every new model, and no document adds that test.
- Observability of the new core is missing: no `journal verify`, no drift count in `doctor`, no "journal not
  writable" signal, no projection lag figure. For a project whose doctrine is "ship the instrument", that is a gap.
- Fail-closed appends mean a full disk or a bad lock stops owner verbs and turn admission. Say so, and exempt `kill`.
- `e-<ulid>` and `cr-<ulid>`: no ULID exists in the standard library. Hand-roll (30 lines) and say so, or it
  becomes a dependency by accident.
- 03's "sub-10 ms cold start is unmet" (20 ms under load) is SOFT and should not drive anything.
- Five designed stores have zero instances on the owner's machine (01 s9 item 5). The journal must ship with a
  consumer the owner uses weekly, or it becomes the sixth.

## (d) Decisions that are the owner's (recommendation first)

1. **Where Mission state lives.**
   - One file per Mission in git, status stays in the file, comments move to the journal (recommended): keeps
     hand editing and git merging, ends whole-file conflicts and unbounded growth.
   - Keep one file, archive done Missions: smallest change; the conflict class and the 19-copy problem remain.
   - Status and ticks in the journal, definitions in git: ends roadmap-only commits and stale copies; status is
     no longer hand-editable and Outposts need an export.
   - Database with an export: fastest reads; gives up the hand-edited, git-merged roadmap.
2. **What a workbench is.**
   - An attribute of its base project (recommended): lane work attaches to the base project's Missions and runs.
   - A separate project, as today: no migration; every join needs a base lookup and lane work stays detached.
3. **Run history.**
   - Receipts and run fields only, no `run.*` events (recommended): one writer, no drift to police.
   - An outbox inside agents.json: per-phase events with one atomic write; more code in the busiest store.
   - Dual write as 02 proposes: drift is guaranteed by old binaries and kills.
4. **What "accepted by you" requires.**
   - A proof the app or Touch ID supplies, otherwise shown as "accepted (not confirmed)" (recommended).
   - Any owner verb without an agent marker: simplest; an agent can produce it.
   - Touch ID every time: strongest; one prompt per acceptance.
5. **Grade order and the verified word.**
   - check > yours > judges, and "verified" means check only (recommended; 17's evidence).
   - check > judges > yours (02).
   - No ranking, show all.
6. **SQLite.**
   - Not yet; add it when experiment unit rows exist and a measured query misses a stated budget (recommended).
   - Now, as a rebuildable index: ready for cross-study queries; +8 MB, 26 modules, a second query path.
   - Never: all projections stay folds over files.
7. **Crew sessions and restarts.**
   - A session survives a coordinator restart by re-presenting a token the owner's app holds (recommended, later):
     bounded background sessions become real.
   - A restart ends the session (02): simple and safe; here that is about hourly during development.
   - Exempt the coordinator from self-exit on install, like the runner: sessions last; they run old code.
8. **The existing 307 GB of experiment trees.**
   - Seal each study (hash manifest + unit rows where recoverable), then delete workspaces (recommended).
   - Move it to external storage untouched: frees the disk; stays unqueryable.
   - Leave it: every backup and scan keeps paying for it.

Still open from spec 10 and not mine to add: whether a failed run waits 48 hours or until seen (contradiction 14).

## (e) Stage order that survives the objections

Rule for lanes: files under `C/agentq.go`, `runner.go`, `autopilot.go`, `orchestrate.go` and `I/agents` belong to
ONE lane at a time. Everything else below can run in parallel.

| Stage | Lane shape | Work | The owner gets |
|---|---|---|---|
| 0. Stop the bleeding (week 1) | 4 small parallel lanes | board no longer empties on one bad manifest; prune `health.json` and agent State against the registry; `backup` excludes for research trees, caches and (later) the index; remove the `activity --news-json` poll and measure spawns on a quiet machine; commit spec 10's uncommitted groundwork; add `manifest_schema` and guard the health seed | a board that renders; a backup that finishes; a first clean spawn number |
| 1. Links (weeks 1-2) | ONE careful lane | run id in the child environment; receipt id; mandatory `run_id`; Mission-or-explicit-none at every launch; base project + worktree on runs; binary and commit stamp; receipts for chat checks and nudge; coverage line in `doctor` | new runs appear under their Missions; a coverage number that rises |
| 2a. Verification record + verifier (weeks 2-4) | one lane, mostly `I/` | red-first corpus; `I/verifier` from the two implementations; the 1.2 vocabulary; "verified" removed from old receipts' wording | every run says what was and was not checked |
| 2b. Minimal journal (week 2) | one lane, new package | envelope, fail-closed locked append, sealed segments, test and incognito guards, `journal verify`; NO chain, NO `run.*`, NO sync. First families: `owner.*` with weak-basis collapse, check and verdict records | failed runs wait for you (if you choose that); verification records in their final home |
| 2c. One read store in the app (weeks 2-4) | Swift lane | 03's stage 1 for the run list only | the same count on every pane |
| 2d. Honest experiments (week 3) | small lane | prereg sha, pinned binary, `STUDY.toml`, `units.jsonl`, `experiment seal` | the accuracy test in 17 runs on a reproducible footing |
| 3. Roadmap layout (week 5, flag day) | ONE lane, all others landed and idle | one file per Mission; comments to the journal; then `mission.*` provenance with worktree and commit in the subject, and a "landed" event | no more whole-file conflicts; task and Done provenance that survives a land |
| 4. Grades and Plan | Go lane + Swift lane | pure `Stage()`, `done_basis`, overrides; workbench as an attribute; fails-first on every run path; check authoring and the approval screen | every Done carries its basis; "Draft a check" |
| 5. Owner proof | one lane | app-held launch secret; Touch ID for accept and check-accept; "not confirmed" wording | "accepted by you" means you |
| 6. Read models and stream | Go + Swift | `needs_you`, `bridge`, `review`, `plan` as generated types; per-model versions; latest-wins; no payload over a stated size | panes stop polling; a measured idle-CPU change |
| Later, each behind a measurement or a decision | | SQLite index; reads-only socket; Crews; judges grade (after 17's test); sandbox by default for unattended runs; web/iOS conformance; Outpost event import | |

Explicitly NOT in the next four weeks: `index.db`; the unix-socket core; `internal/domain` or any package
reorganisation; multi-machine journal sync; the `run.*`, `budget.*`, `crew.*` and `experiment.*` event families;
re-verification sweeps or a daemon schedule; the judges grade; building Crews.

## (f) What I could not verify

- Any behaviour of the proposed journal, index, verifier or stream. All of it is unbuilt. My failure sequences are
  read from code paths, not reproduced.
- Whether merge conflicts in `commandem.toml` are mostly textual or semantic. "36 commit bodies mention conflicts"
  is a grep, not a conflict count.
- How `workbench land` treats the manifest during rebase beyond "git writes the bytes"; I read `guard.go` only.
- 03's 65 gate sites (I count 42 direct reads; helper calls not counted) and 01's "about 95" schema constants (115
  by my regex, which includes non-state constants).
- The composition of the 307 GB by size. The `.git` count is a floor from a walk I stopped at 25 seconds.
- What a `commandem` verb can write when called from inside Codex's or the seatbelt sandbox.
- iCloud behaviour for anything: sync-state is not enabled on this machine.
- Fsync cost per append, event volume per day, and projection fold time. No numbers exist.
- Whether any process other than those in 01 s4 writes agents.json (for example the app through a CLI child I did
  not trace).
- The web, iOS, Android and Windows clients: I confirmed the directories exist and read none of them.
- Specs 10 and 16 were skimmed by grep for stage rules, stores and decisions, not read line by line.
- A clean timing of anything. My one measurement (`roadmap Commandem --json`, 0.37 s) was at load 12.9, n=1.
