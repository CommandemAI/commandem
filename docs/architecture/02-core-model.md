# 02. Target core model (draft; the repo was not edited)

Read at main `f30ffea7f`, 2026-11-12. `I/` = internal/, `C/` = cmd/commandem/, `M/` = menubar/Sources/CommandemMenuBar/.
Grades: PROVEN = line read or command run today; MEASURED = one run, this machine, load 13-15 on 16 cores
(n=1; treat timings as loose upper bounds, not benchmarks); DESIGN = proposal, unbuilt, unmeasured.
`/tmp/architecture/01-current-state.md` did not exist when this was written; nothing here is reconciled with it.

## 0. The observation, tested

Claim under test: task provenance, owner seen/dismissed, the real timeline, signal -> fixing-run link,
done-basis, status history and Crew session receipts are one missing thing (a durable event record).

Verdict: ADOPT, narrowed. The needs fall in three classes and only one is "missing events".

| Class | Needs | Evidence | What fixes it |
|---|---|---|---|
| (a) Derivable today, never joined | per-Mission cost/turn rollup; stage `working` / `needs_review`; Bridge tiers | `I/missionstep` already derives step+trust as a PURE function over runs, receipts, anchors, lanes (missionstep.go:1-23, 172-190). The join exists ad hoc in week.go and plan_active.go (spec 16, CARRIED) | a projection. No new record |
| (b) A fact with no home, not recoverable later | who ticked a task; who set Done and when; owner seen / dismissed / accepted; signal -> run; Crew session lifecycle; reservations; re-verification results; experiment phase approvals as observed acts | `Mission.Status` is a bare string, `MissionTask` has no actor/time (registry.go:253-304, 415); grep finds no `origin_signal` and no run-id env var on main; `session_anchors.jsonl`, `mission_events.jsonl` absent on disk (MEASURED) | an event record |
| (c) Already an event log, private schema | receipts, policy decisions, check transitions, interaction lifecycle, announce receipts, a2a audit | support dir holds 207 entries, 42 `*.jsonl` (MEASURED). `interaction_go.jsonl` = 22,117 lines, `policy_audit.jsonl` = 2,403, `history.jsonl` = 497 | a shared envelope and identity, not a rewrite |

So all seven listed needs are class (b) or lean on it. The honest restatement: the project already HAS event logs
(class c) and already HAS on-read projections (class a). What is missing is ONE record with stable subject ids and
an actor, for the facts that currently have no home.

Three things the observation does NOT cover; an event record alone delivers none of them:
1. **Stricter verification is behaviour.** "Fails on the unchanged repo, passes on the work, run by Commandem in a clean
   checkout" must be executed. Only `I/operationintegrate` does it today (LaneVerdict.BaseFailed/BranchPassed,
   operation.go:227-238), and `operations/` is empty on this machine: it has never run here.
2. **A reserving ledger is behaviour.** `RunBudget.Reserve` returns cap minus spent, holds nothing, and lives in one
   process (runbudget.go:26-31, 66-81). PROVEN.
3. **Sparse links stay sparse.** MEASURED: 5 of 19 live runs carry `mission_ref`; spec 16 measured 4 of 500 archived
   receipts. Recording events about unlinked runs yields an unlinked timeline. The link must be made at dispatch.

## 1. Domain model

### Identities
| Entity | Id | Minted | Status |
|---|---|---|---|
| Project | `p-<8hex>` | once, written to the manifest and registry entry | NEW. Today identity is Name + WorkingDir (project.go:21-22, CARRIED from REAUDIT); `MissionRef` is `Project@m-id`, so every stored ref breaks on rename unless rename.go rewrites it |
| Mission / Task | `m-<8hex>` / `t-<8hex>` | existing (task_ids.go; deterministic backfill) | KEPT |
| Campaign, Theater | name | manifest | KEPT (names; a rename is an event, not an id change) |
| Check | gate contract `id` + `revision` + per-check `check_hash` | gatecontract | KEPT |
| Run | `<unix>-<12hex>` (runs.go:401-405); remote `<outpost>:<id>` | NewRunID | KEPT. Display may prefix `r-`; storage unchanged |
| Session | provider session id | provider | KEPT, opaque, scoped by (agent, account) |
| Turn | `<run>#<n>` | derived | NEW, cheap. Needed only by the ledger and Crews |
| Receipt | none today (joined by run_id + finished_at) | | ADD `rc-<hash>` additive field |
| CheckRun | `cr-<ulid>` | at execution | NEW |
| Event | `e-<ulid>` + `origin` + `seq` | at append | NEW |
| Signal | `stableSignalID(prefix, parts)` sha256 (observe.go:448) | observe | KEPT |
| Operation, Squadron (swarm id) | existing | | KEPT |
| Crew / Crew session | `crew-<slug>` / `cs-<ulid>` | Save / Start | NEW |
| Experiment / phase | `x-<8hex>` + `sample`/`full` | manifest (`name` stays the human key) | NEW id, additive |
| Outpost, Account/Profile, Persona | name; name; slug + content sha256 | existing | KEPT |
| Ledger / Reservation | `lg-<scope id>` / `rv-<ulid>` | open / reserve | NEW |

Stability rule: an event stores the id AND the name at the time. A rename never rewrites history.

### Relationships
```
Theater 1-* Campaign 1-* Mission 1-* Task            Outpost 1-* Run (origin)
Project 1-* Mission          Mission *-* Mission (depends_on)
Mission 0..1-* Check(contract rev)                    Account 1-* Run      Persona 0..1-* Run / Crew member
Mission 1-* Run *-1 Session        Run 1-* Turn       Run 0..1-1 Receipt
Run *-0..1 Operation(lane) | Squadron(worker) | CrewSession(member) | Experiment(unit, arm)
Signal 0..1-* Run (origin_signal: "this run is fixing that signal")
CheckRun *-1 Check ; CheckRun *-1 subject (Run | Mission | Experiment criterion) ; CheckRun 1-* Evidence(pointer+sha256)
Verdict *-1 subject (Run | Task | Mission | criterion) ; Verdict *-* Evidence ; Verdict.basis in {check, judges, owner, claim}
Ledger 1-* Reservation *-1 Turn ; Ledger scope in {run, squadron, crew session, operation, experiment phase}
Experiment 1-* Criterion(= Check with controls) ; Experiment 1-2 Phase 1-* Approval(scope, cap) ; Phase 1-* Unit(= Run or Turn, arm)
Note *-1 subject ; Event *-1..n subject ids ; Event 0..1-1 cause (Event)
```
Evidence is never copied into the record: it is a pointer (path or ref), a sha256 and a size.
Verdict vs finding: a CheckRun states what was OBSERVED. A Verdict is a decision about a subject, with its basis.

## 2. The event record

### Envelope (content-free, like `I/interactionevents`: no prompts, diffs or output bodies)
```
{"v":1, "id":"e-01J...", "ts":"RFC3339Nano", "origin":{"machine":"mc-...","binary":"v1.1.0-5867-g91b0edc1c"}, "seq":4812,
 "type":"verdict.recorded",
 "subject":{"project":"p-..","project_name":"Commandem","mission":"m-..","task":"t-..","run":"..","check":"..","signal":"..","crew_session":"..","experiment":".."},
 "actor":{"kind":"owner|commandem|agent|unknown","id":"<run id | persona | ''>","basis":"touchid|app_ui|tty|run_env|process_lineage|out_of_band|import"},
 "cause":"e-..", "idem":"<type>:<natural key>", "payload":{...}, "prev":"sha256 of the previous line in this segment"}
```

### Event types
| Family | Types | Writer | Primary for |
|---|---|---|---|
| mission | `created`, `status_changed{from,to}`, `task_changed{task,from,to}`, `spec_approved{hash}`, `field_changed{field}`, `observed_change{fields,manifest_sha}` | the roadmap write seam; the out-of-band detector | who and when. NOT the Mission's content |
| run | `staged`, `approved`, `started`, `parked`, `failed_over`, `finished{reason,receipt}`, `killed`, `retried{from}` | the process that commits the phase change | history. Current phase stays in agents.json |
| check | `revised{rev}`, `preflighted`, `run_completed{arms[],commit_base,commit_work,env,runner,evidence[],tamper[]}` | Commandem only | all of it |
| verdict | `recorded{basis,outcome,evidence[],supersedes}` | check: Commandem; judges: Commandem on the judges' behalf; owner: owner verbs; claim: agent verbs | all of it |
| judge | `evaluated{provider,model,prompt_sha,response_sha,outcome,calibration}` | Commandem | pointer to the EvaluationReceipt |
| owner | `seen`, `dismissed{reason}`, `merged{sha}`, `sent_back{note_sha}` | owner verbs only | all of it |
| signal | `raised`, `cleared` (edges only, never per poll), `fix_linked{run}`, `fix_resolved` | observe / enqueue | the link and edge times |
| budget | `opened{cap,unit}`, `reserved`, `settled{usd,known}`, `released`, `refused{why}`, `closed{why}` | the admitting process | all of it |
| crew | `session_started{plan_rev}`, `turn_admitted`, `paused{scope,cause}`, `resumed`, `note_delivered{sha,bytes}`, `ended{by}` | the coordinator | receipt of the session; never its authority |
| experiment | `preregistered{sha}`, `amended{sha,why}`, `phase_approved{phase,scope,cap,quote_sha}`, `phase_started`, `unit_assigned{run,arm,control}`, `deviation`, `phase_ended` | owner verbs / Commandem | observed lifecycle. The declaration stays in the manifest |
| import | `outpost_batch{outpost,through_seq}` | the Mac-side pull | provenance of remote events |

### Who may write, and how honest the actor is
Agents never append to the record. They run `commandem` verbs, and the verb stamps the actor from process context.
- `agent`: `COMMANDEM_AGENT_RUN` plus a NEW `COMMANDEM_RUN_ID` (basis `run_env`), cross-checked against the recorded
  worker pid of that run where possible (basis `process_lineage`). Both are best effort. An agent with a shell can
  strip the env or edit the file: it runs as the same user. CLAUDE.md states this ceiling for the cap broker.
- `owner`: only with a positive basis (`app_ui`, `tty`, `touchid`). ABSENCE OF AN AGENT MARKER IS `unknown`, NEVER `owner`.
  A PTY is forgeable (CLAUDE.md, cap audit 2026-09-11), so `tty` is weak and is recorded as such.
- Consequence for the accountability words: "verified by check" must never rest on attribution. It rests on Commandem
  running the check in a clean checkout at a pinned commit. "Accepted by you" is as strong as its basis and the UI
  should be able to say "(Touch ID)" versus nothing. "Claimed" is the default when no better basis exists.
- `prev` hash chaining detects truncation and casual edits. It does not stop a same-user process that recomputes the
  chain. Do not describe it as tamper-proof.

### Ordering and idempotency
- Storage: `<support>/journal/<machine>/<yyyy-mm>.jsonl`. One writer directory per machine; append under
  `store.Lock` with one `write` and an fsync. `store.AppendLine` alone is not safe for concurrent appenders (its own
  comment, store.go:244-249); `interactionevents` already wraps it in `store.WithLock` (events.go:300-305).
  `WithLock` is best effort when the lock file cannot be opened: for owner, verdict and budget events the append must
  FAIL CLOSED instead.
- Order: total within one machine by `seq`. Across machines by (`ts`, `machine`, `seq`), which is NOT causal. Anything
  whose correctness needs order names its `cause` (a verdict names its check run; a settle names its reservation).
- Idempotency: `idem` is a natural key (`run.finished:<run id>`, `owner.seen:<run id>`). Readers drop duplicates, so a
  retry or a crash-and-redo is safe and a reconcile sweep can re-emit a missing terminal event.
- Readers skip torn tail lines; a segment stamped with a newer `v` is read, never rewritten (existing doctrine).

### The manifest stays the source of truth for the roadmap
`commandem.toml` is 4.3 MB with 1,005 Missions, 1,732 tasks and 2,623 comments, and 2,177 of the last 60 days' 3,955
commits touch it (MEASURED). It is hand-edited, agent-edited and merged from workbenches. So:
- The manifest is PRIMARY for what a Mission IS and its status. The record is PRIMARY for who changed it and when.
- The roadmap is BOTH an event source and a projection input, never a projection OUTPUT. Nothing writes the manifest
  from the record.
- Write seam: `registry.WriteMissions` / `WriteRoadmap` (manifest.go:265, 288; called from 8 files). Diff old vs new by
  `m-`/`t-` id and emit events with the caller's actor, then store the post-write manifest sha256.
- Out-of-band edits: on read, if the manifest sha differs from the last one the seam stored, diff against a small
  `roadmap_observed.json` (per Mission: status, task states, title hash) and emit `mission.observed_change` with
  actor `unknown`, basis `out_of_band`, and the commit sha when the change is committed. A hand edit therefore shows as
  "changed outside Commandem", never as "by you".
- Missions done before this ships get NO backfilled events. They read "no record" (the `TrustLegacy` precedent:
  735 of 888 done Missions predated the trailer convention, missionstep.go comment).

### Existing stores
| Store | Becomes |
|---|---|
| `commandem.toml` (`[[mission]]`, `[[experiment]]`, gates under `.commandem/gates/`) | PRIMARY, unchanged, hand-editable |
| `agents.json` (schema 2; flock + reload-under-lock; terminal runs capped at 200 then archived) | PRIMARY for current run state. Emits `run.*` in the same critical section as the phase write |
| `receipts.jsonl` + archives, transcripts, gate result bodies, evidence files, git | REFERENCED by pointer + sha256. Not copied |
| `policy_audit.jsonl`, `history.jsonl`, announce receipts, a2a ledger, `interaction_*.jsonl` | stay as they are. Read by projections. Migrate to the envelope only when touched for another reason |
| `state.json` (ack/snooze), `monitor.json`, `health.json`, `check_state.json` | PRIMARY (current state). Edges may emit `signal.*` |
| needs-you seen state, Mission index, signal links, ledger balances | PROJECTIONS: cache files with a (segment, offset) high-water mark, deletable and rebuildable |

## 3. Projections

**Invariant: policy is computed once, in Go.** A shell renders fields; it never reads a state file, never joins two
payloads to derive a status, and never holds a threshold. Counter-evidence today: `M/MissionDoneEvidence.swift:54-59`
decodes `agents.json`, `runs_archive.jsonl` and `receipts.jsonl` itself (PROVEN); `wipSoftLimit = 5` is a Swift
constant (spec 16, CARRIED); a grep finds 29 Swift source files naming `agents.json`, `receipts.jsonl` or `commandem.toml` (SUGGESTIVE: not each is a read).

| Read model | Inputs | Computed | Invalidated by | JSON (additive) |
|---|---|---|---|---|
| Needs-you | agents.json, approvals, inbox sources, `owner.seen/dismissed` | on read; seen marks from a small incremental index | journal offset, agents.json mtime | `inbox --next --json`: + `seen_at`, `dismissed`, `mission` |
| Bridge tiers + fix link | `observe` collectors, `signal.fix_linked`, run phase | on read, stream-pushed | per-source freshness (exists) | per signal `tier`, `fix{state,run_id,at}`; `bridge_schema` |
| Review queue | receipts with a branch, branch state (git probe cached by ref sha), owner verdicts | on read | receipts size, ref sha, journal offset | `review --json`: `items[]{run,mission,verdict,basis,diffstat}` |
| Mission stage + done_basis | manifest, runs, receipts, Mission index | PURE `Stage()`; index incremental | manifest sha, journal offset | `stage`, `stage_reason`, `stage_drift`, `done_basis` on cards |
| Dossier | one Mission: manifest + design + check + index + its events | on read | same | `roadmap <p> --dossier <m> --json`, every section `ok|empty|unknown` |
| Timeline | journal time range + git log (cached by HEAD sha) | on read | HEAD sha, journal offset | `events[]{ts,type,mission?,ref}` + an "unlinked" row |
| Log | existing activity sources + journal | on read | as today | `activity --json` + `mission` |
| Cost rollup | receipts by `mission_ref`, `budget.settled` | Mission index | receipts size | `cost{usd,runs_reported,runs_total}`: always with coverage |
| Crew session | fold of `crew.*` + ledger | on read | journal offset | `crew --show <cs> --json` |
| Experiment ledger | manifest declaration + `experiment.*` + verdicts | on read | manifest sha, journal offset | `experiment --show`: + `observed{}` beside the declared fields |

MEASURED read costs today (installed v1.1.0-5867, n=1, loaded machine): `roadmap Commandem --json` 0.60 s / 4.75 MB;
`roadmap --board --json` 0.72 s / 3.1 MB; `observe --json` 0.68 s; `inbox --json --no-prs` 0.09 s; `queue --json` 0.08 s;
`status --json` 0.10 s; `activity --json` 0.30 s. The roadmap reads are dominated by something in the 4.3 MB manifest
path (HYPOTHESIS: parse; not profiled). A per-Mission join must not add a scan per Mission: hence the index.

Enforcement, each a test that must be seen red first:
1. Golden fixtures: a fixture support dir + journal -> expected projection JSON, in `contract/fixtures`. Go produces;
   Swift, TypeScript and Kotlin decode the same bytes.
2. Closed vocabularies (`stage`, `done_basis`, `tier`, `fix.state`, verdict basis, actor kind) in `contract/vocab.json`,
   asserted on both sides (existing pattern).
3. A repo-wide scanner (the `AgentCopyGuardTests` pattern): any shell source naming a support-dir state file fails,
   with an explicit allowlist that can only shrink.
4. `policy_version` on every projection payload, so a stale CLI is detected rather than silently mis-rendered.

## 4. Verification as a subsystem

One shape serves "is this Mission done" and "did this experiment criterion pass".
- **Check** = an authored claim with expected results and controls. `GateCheck` already carries `NegativeControl` and
  `PositiveControl` (types.go:120-200). An experiment criterion is a Check whose arms are the study's arms.
- **CheckRun** = Commandem executing a Check revision. `arms[]`, each `{label: base|work|control:<name>|unit:<id>,
  commit, expected, observed, exit, duration, evidence[]}`, plus `env` (binary version, toolchain, OS), `runner`
  (`commandem_clean_checkout` | `commandem_in_place` | `agent_reported`), `contract_revision`, `check_hash`, `tamper[]`.
  A Mission check is the two-arm case: `base` must be rejected, `work` must pass.
- **Discrimination rule (one function for both uses):** a CheckRun can support a "passed" verdict only if at least
  one arm was expected to differ and did. All arms agreeing = `vacuous`. Infrastructure error, timeout or a manual
  check = `inconclusive`. Neither may read as failed or passed. This is the existing op rule made general.
- **Verdict derivation:** `basis` strength is check (runner = clean checkout, discriminating, bound to THIS Mission by
  ref or id, never the project `default` fallback) > judges > owner > claim. Whether owner outranks judges is the
  owner's call (open question 4). `done_basis` = the strongest verdict not superseded by a later run, failed re-check or reopen.
- **Receipts say exactly what was proven:** the verdict payload lists claim ids proven, arms run, commits, and
  limitations. "passed its command (not an outcome check)" stays a distinct, weaker statement (verdict.go:11-17).
- **Re-verification:** a user-started or daemon-polled sweep re-runs a done Mission's check at current trunk and
  appends a CheckRun. A later failure does not edit history: it adds a superseding verdict and the projection reads
  `done_unverified` with reason `check_failed_after_done`. Cost: one clean checkout + check per Mission; with 23
  Mission-bound gates today (spec 16, CARRIED) that is small; at hundreds it needs a build-slot budget. Unmeasured.
- **Tamper detection:** protected inputs hashed before and after (exists), tests restored from base (`TestsRestored`
  exists), contract revision pinned at dispatch and re-checked at verdict, check executed from the pinned commit and
  not from the agent's worktree.
- **Judges:** a judge is an actor producing Evidence, never a verdict by itself. Each judge identity (provider, model,
  prompt sha) carries a `calibration` pointer: a labelled corpus with measured accuracy, the existing gates' pattern
  (attention precision, router accuracy). A judge with no calibration renders "reviewed by judges (accuracy not
  measured)". No corpus exists for judges today as far as I found: UNVERIFIED.

### Experiments on the same record
Shared: Run, Check, CheckRun, Evidence, Verdict, approval and budget events.
Experiment-specific:
1. **Pre-registration immutability.** `experiment.preregistered{sha}` pins the file hash before the first unit. A later
   edit to the file is detected by hash and is either an `amended` event or a `deviation`; it never silently replaces
   the criteria. (`ProtocolHash` over scripts + results exists; it does not cover the prereg text. PROVEN, experiment.go:30.)
2. **Control arms that must discriminate.** The same rule as above: a criterion whose control did not come out
   different is `inconclusive`, as the persona check's C2/C3 wording already does by hand.
3. **Sample before full.** `phase_approved{phase:full}` is refused unless every sample criterion has a recorded
   verdict; a failed or inconclusive criterion needs an explicit owner override, recorded with its scope.
4. **Treatment delivered.** `unit_assigned` carries an evidence pointer (argv log, transcript hash) so "the agent saw
   the input" is a recorded fact per unit, not an inference from output shape.
5. **Spend against a cap.** The phase is a ledger scope; units reserve from it (section 5).
6. **Statistics are projections** over unit result rows (Wilson, McNemar exist in `I/experiment`). Rows stay in data
   files referenced by sha256.
7. **Declared vs observed.** The manifest keeps the documentary fields (`owner_approval`, `spend_usd`, criterion
   `verdict`), which docs/design-experiment-tracker.md deliberately made hand-written with no generated receipt. The
   record adds what Commandem OBSERVED. `experiment --show` prints both, and a disagreement is a finding. Nothing
   rewrites the manifest. Today's four live checks (`/tmp/*/PREREGISTRATION.md` + `RESULTS.md`) are exactly this
   lifecycle done by hand in /tmp, outside any store.
8. **Reproducibility for research use.** Every event carries the binary version; every CheckRun its environment; every
   projection its `policy_version`. A study cites journal segment hashes + projection version. Backfilled or imported
   events are marked and must be excludable.

## 5. Budget and limits

One ledger type, scoped: run, Squadron fan-out, Crew session, Operation, experiment phase. Scopes nest: a turn
reserves from its run and every enclosing scope, or from none.
- `reserve`: under the ledger lock, `grant = min(turn cap, cap - settled - outstanding)`; `grant <= 0` -> `budget.refused`.
  Units: usd, turns, wall seconds, notes. Dollars bind only engines that report cost; others are bound by turns and time,
  and the event says which.
- A reservation records holder pid + process start time. A dead holder's reservation is settled `known:false` by the
  reconcile sweep (the existing stale-run pattern).
- `settle{usd, known}`. `known:false` closes the scope: no further reservation ("cost unknown", fails closed, as
  RunBudget does today). A complete stream reporting cost 0 with a typed quota refusal settles at 0 (existing rule).
- "Refused before spend" = `budget.refused` with no reservation and no provider process. "Cost unknown" = a reservation
  with `settled{known:false}`. They are different events and must render differently.
- The record is primary; `ledgers.json` is a checkpoint written in the same lock. Test: replaying events reproduces the
  checkpoint; two concurrent reservers never receive more than the remainder (REAUDIT acceptance test 11).
- Stated overshoot: one in-flight turn per concurrent holder, bounded by the engine's own flag. Not an invoice.
- Crew authority is NOT read from the record (REAUDIT N4: a member can edit files). The coordinator holds it in
  memory; a relaunch ends the session.

## 6. Alternatives

| Criterion | A: per-feature stores + link fields | B: event record + projections | C: relational DB, no log | D: DB + event table |
|---|---|---|---|---|
| Accountability claims | weak: mutable fields, no who/when, history lost on overwrite and at the 200-run cap | strong where an event exists; honest "no record" elsewhere | medium: current state only unless audit tables are added (then it is D) | strong |
| Crash safety | proven per store (atomic write, quarantine) | append + fsync; torn tail skipped; projections rebuildable | strong (WAL) | strong |
| Multi-process writers | proven (flock per file); N locks, cross-store updates not atomic | one append lock per machine; dual write with agents.json is the risk | strong | strong |
| Offline / local-first | yes | yes | yes | yes |
| Hand-editable roadmap | yes | yes (manifest primary, edits detected) | NO unless the manifest becomes an export, which breaks git-merged roadmaps | yes, same as B |
| Sync (iCloud, Outposts) | whole-file sync of agents.json; conflict behaviour unverified | per-machine append files merge by union; Outpost events import as batches | a database file in iCloud is a known corruption hazard; needs a sync protocol | DB local, event files synced: workable |
| Migration cost | lowest per feature, paid again for every feature | low to start (additive), medium over time | highest: every store and reader, plus a driver dependency | high |
| Testability | per-store fixtures; cross-store joins hard | best: fixture log -> golden projection | good with an in-memory DB | good |
| Performance now / 10x | fine / joins become scans (board already 0.72 s) | fine / needs monthly segments + checkpoints past roughly 1M events | best | best |
| Small team later | each feature invents a store (207 support entries today) | one concept to learn; ad hoc queries are weak | familiar; migrations needed | familiar, most moving parts |

Dependency fact for C/D: go.mod has no database driver. A cgo SQLite driver breaks the `go install` single-binary and
cross-compile story; a pure-Go one is a large new dependency. Not evaluated further here.

## 7. Recommendation

**B, in a bounded form: a journal of facts with projections. Not event sourcing.** Current state stays in the stores
that already protect it (manifest, agents.json). The journal is primary only for facts with no other home, and
points at everything else. Keep D open as a later, additive move: an index over the same record.

Reasons: (1) the binding decisions need who/when/basis, which only an append-only record gives; (2) the manifest must
stay hand-editable and git-merged, which rules out C; (3) the project already works this way in pieces (42 logs,
pure derivations, contract fixtures), so B is a consolidation, not a new paradigm; (4) per-machine append files are the
only option here that syncs without a protocol; (5) it is the cheapest start that is not thrown away.

What would change my mind:
- A projection rebuild measured over ~1 s, or the journal passing ~1M events a year -> add D's index.
- The agents.json/journal invariant test catching real drift -> make run state a projection of the journal.
- A team needing ad hoc queries or multi-user writes -> D.
- The owner dropping hand-edited roadmaps -> C becomes viable.
- iCloud losing or reordering appended segments in a real two-machine test -> sync by explicit export/import.

**Smallest first step (delivers alone, not redone):** `I/journal` (envelope, per-machine monthly segments, locked
append, tolerant reader, schema ceiling, `COMMANDEM_RUN_ID` for children) with ONE writer family and ONE projection:
`owner.seen` / `owner.dismissed` on runs, and the needs-you rule "a failed run waits until opened or dismissed".
Spec 10 already says that decision "needs a new dismissed-state store"; this is that store, built as the general one.
Next, same package, no rework: (2) `mission.status_changed` / `task_changed` at the write seam + the out-of-band
detector -> task and Done provenance; (3) `check.run_completed` + `verdict.recorded` -> `done_basis` and the dossier's
Evidence section; (4) `signal.fix_linked`; (5) the reserving ledger; (6) Crew and experiment families.
Red-first tests for step 1: an unattended child cannot write `owner.*`; no marker yields `unknown`, not `owner`; two
processes appending 1,000 events each lose none and interleave none; a torn tail is skipped; a failed run older than
the 48 h window (`rules.KilledAttentionMaxAge`, inbox.go:583-589) still shows until seen.

## 8. Risks, and what this must not become

- **A workflow engine.** Rule: nothing subscribes to the journal to start work. Triggers keep reading state. The
  journal is read by projections and by people.
- **A second source of truth.** Rule: every fact has exactly one primary (table in section 2). The record never writes
  the manifest. A projection file is always deletable.
- **A hosted backend.** Files under the support dir only; Outpost events are pulled over the existing API.
- **Dual-write drift** between agents.json and `run.*`. Mitigation: emit inside the same flock; idempotent re-emit by
  the reconcile sweep; an invariant test. This is the weakest joint in the design.
- **Overclaimed attribution.** `owner` without a strong basis is an assertion. The words on screen must not exceed it.
- **Authorization from the record.** Never. It is evidence, not a grant.
- **Volume.** Edge events only; no per-poll or per-token events; turn events only where a ledger needs them.
- **Privacy.** Content-free payloads; decide deliberately whether the journal joins the iCloud allowlist (today:
  state.json, settings.toml, preferences.json, notes/, history.jsonl, agents.json, policy.toml; statesync.go:13).
- **Retroactive certainty.** No guessed backfill. Old work reads "no record".
- **The manifest itself.** 4.3 MB and touched by 55% of commits is its own scaling problem; this design does not fix it.

## 9. Not verified

- No code was built or run for this design; every DESIGN line is unmeasured. Timings are n=1 on a loaded machine.
- `I/roadmap`, `I/snapshot`, `I/rules`, `I/stream`, `I/activity`, `I/debrief` bodies and `C/observe.go`, `C/inbox.go` were
  sampled by grep, not read in full. `I/execsurface` and `I/operation` types were read; their callers were not.
- How workbench manifests reach the primary one on `land` (whether the seam or a git merge writes the final bytes), so
  how many roadmap changes would arrive as `out_of_band`. This decides how useful task provenance is in practice.
- Whether every `WriteMissions` caller can supply an actor; whether the app writes the manifest only through the CLI.
- iCloud behaviour for concurrently appended files, and the current conflict behaviour of whole-file agents.json sync.
- Whether process-lineage attribution is practical for chat children (they are not queue runs).
- Event volume per day; projection rebuild time; journal size at 10x. The "~1M events" threshold is a guess.
- The cost of re-verifying done Missions, and whether a clean-checkout check is affordable for Swift-heavy checks
  under the build-slot limit.
- Whether any judge accuracy corpus exists; I did not find one and did not search exhaustively.
- Which of the 29 Swift files naming a state file or the manifest actually read it.
- The Crew drafts were read by grep for ledger and receipt content only; REAUDIT was read in full.
- Outpost import: no node is registered on this machine, so remote event pull is unexercised by construction.
- The uncommitted `origin_signal` groundwork (spec 10 finding 1) was not inspected; main has no such symbol.
