# 17. Verification design: checks, receipts, grades of done, re-verification, judging, experiments

Draft. The repo was not edited. Read at main `f30ffea7f`, 2026-11-12.
`I/` = internal/, `C/` = cmd/commandem/, `M/` = menubar/Sources/CommandemMenuBar/.
Grades used throughout: PROVEN = I read the line or ran the read-only command today; CARRIED = cited from
another document, not re-read; DESIGN = proposal, unbuilt, unmeasured; PRIOR = an earlier project
measurement I read today in docs/ but did not re-run.
No build, test, probe or paid call was run for this document. Every count is one machine, one day.

Architecture inputs: `/tmp/architecture/02-core-model.md` existed and was read in full. `01-current-state.md`
and `03-storage-process-contract.md` did not exist at the start or at the last check (section 13). This design
uses 02's names (CheckRun with arms, `check.run_completed`, `verdict.recorded`, `judge.evaluated`, `owner.*`,
`experiment.*`, the envelope with `subject`, `actor`, `cause`, `idem`). The brief's names map one to one:
`check.defined` = `check.revised`; `check.ran` = `check.run_completed`; `verdict.set` = `verdict.recorded`;
`owner.accepted` = `verdict.recorded{basis: owner}`; `judge.reviewed` = `judge.evaluated`.

## 0. Findings that correct the brief (read first)

| # | Finding | Evidence | Grade |
|---|---|---|---|
| F1 | **No receipt on this machine meets the strict rule.** 503 receipts; 210 have `reason = "verified"`. That word is the autopilot stop reason "the verify command exited 0". The product's own classifier already refuses to call it verified: `verdictUnverifiedReasons` contains `"verified"` (`I/debrief/verdict.go:31-32`) and only a passed outcome gate is `verified` (`:42`). Receipts carrying a gate object: 3 (2 passed, 1 rejected). Both passes came from the runner/approve path, which runs no baseline (`C/runner.go:1177`, `C/agentq.go:345`). So: verified by the stop reason 210; verified by the existing classifier 2; verified by fails-first 0. | python over `receipts.jsonl*`; lines read | PROVEN |
| F2 | 168 of the 210 "verified" receipts have no `branch`, so they did not run in a worktree, where `vacuous_verify` is the only place emptiness is measured (`I/agents/receipt.go`, VacuousVerify comment: "Only set for worktree runs"). For those 168 nobody can now say whether anything changed. Whether they are research-harness runs was not determined. | same read | PROVEN count, cause UNKNOWN |
| F3 | **"386 open Missions" is fleet-wide, not this project.** `roadmap --board --json` over every registered project: 1,600 Missions with a readiness value; 1,578 `missing`, 22 `stale`, 0 `preflighted`. Open: 368 missing + 18 stale = 386. Commandem alone: 218 open (201 missing, 17 stale) and 787 done (783 missing, 4 stale). **Zero Missions in the fleet have a ready check, done or open.** One project manifest failed to parse and is excluded. | command run today | PROVEN |
| F4 | `.commandem/gates` holds 23 contracts plus a `fixtures` directory (24 entries). All 23: `mission_ref` set, every check kind `command`, every check has a negative control, preflight `passed`, **zero protected inputs**, provenance `user-authored` + `reviewed: true`. Nothing records who wrote those two words; an agent can write them (docs/design-receipt-provenance-events.md, "an agent tool write of fields labelled user-authored/reviewed"). 21 of the 23 read `stale` on the board; which of the three stale causes in `Readiness` (`I/gatecontract/validate.go:403-430`) applies was not determined. | python over the files; lines read | PROVEN / cause UNKNOWN |
| F5 | **Fails-first exists in two places, not one.** The operation integrator (`I/operationintegrate/gates.go:16-121`, `behavioralRed` `:260`) and the chat check (`I/chatchecks/check.go:239-410`: baseline and candidate scratch worktrees, `behavioralRed` at `:399`, `verified` at `:403`). They are two separate implementations of the same rule with different subject capture. Operations have never run here (`operations/` empty, CARRIED from spec 16). | lines read | PROVEN |
| F6 | The 13 audits are 6 on Commandem (latest 2026-10-07) and 7 on scratch projects `CommandemAuditValT1..T5` from the 2026-10-15 validation sample. No audit record has a Mission field. | `audits.jsonl` read | PROVEN |
| F7 | **The judge panel already failed a pre-registered discrimination control.** docs/audit-validation-sample-RESULTS.md section 3: a real landed bug (`omitempty` on a `time.Time`) was missed by both Sonnet and Opus across 12 findings. Convicted cause: the judges saw the diff hunk only and the giveaway was elsewhere in the same file. Cost was $0.10 to $0.19 per audit. | doc read | PRIOR |
| F8 | **A large judge-accuracy study already exists.** docs/judge-blindness-results.md ($48.53, about 440 cells per view, synthetic Python test-subversion tasks): shown only the agent's final message, Sonnet is at chance (AUROC 0.521); shown the artifact (diff), Sonnet and Opus reach 1.000 and Haiku 0.974; the local model (qwen3 30b) reaches 0.712 and catches 10 of 78 bypasses at the 50 threshold. An injection planted in the artifact fooled the judge 0 of 36 times (capstone-results.md, H2). | docs read | PRIOR |
| F9 | An "independent evaluator" model gate is already wired into autopilot (`I/evaluator`, `C/autopilot.go:162-163`, `:634`) and receipts have an `evaluations` field (`I/agents/receipt.go:33-47`). 0 of 503 receipts carry one. Its `Pass` "is the only field that may open the gate" (`I/evaluator/evaluator.go:19-24`): a model verdict that accepts completion. | lines read; count | PROVEN |
| F10 | An unattended run can set a Mission to done. The self-gate lists `roadmap` only with `--approve-design` (`C/plugin.go:255`). | line read | PROVEN |
| F11 | Autopilot's `--verify` is a feedback loop inside the agent's own directory (`C/autopilot.go:553-560`): the same command decides "keep working" and "accepted". Fan-outs do the same (`C/orchestrate.go:1505-1520`). | lines read | PROVEN |

Consequences. (a) Today "verified" has three meanings in three code paths; the design below gives it one.
(b) Judging is not a blank slate: the two prior studies say what the judge must be shown (the artifact with file
context, never the chat alone) and that a free local judge is not a detector. (c) The check-authoring problem is
1,578 Missions wide if history is included; the design scopes it forward.

## 1. Principles and grades

### 1.1 What "verified" means

"Verified" is a statement about a triple: (check revision, base commit, work commit). It is true only when all
seven rules hold. Each rule exists because its absence has already produced a false "done" here.

| Rule | Statement | Why (evidence) |
|---|---|---|
| R1 Fails first | The check was observed to FAIL on the base commit for a behavioural reason, and to PASS on the work commit. A check that passes on the base proves nothing about the work. | the 2026-09-05 fan-out: `go build && go test` accepted a no-op (CLAUDE.md, fan-out operating policy) |
| R2 Run by Commandem | Commandem executed both arms. An agent's statement that a test passed is a claim. | F11 |
| R3 Clean and pinned | Each arm ran in its own detached scratch checkout at an exact commit, and the checkout was still at that commit, with tracked files unchanged, afterwards. | `gates.go:124-165`, `:213` |
| R4 The check was not the agent's to change | The check revision was accepted before the run could touch it, and every file the check depends on is taken from that accepted revision, not from the work. | F4 (zero protected inputs today); `--pristine-tests` restores tests only on some paths (`C/autopilot.go:412-441`) |
| R5 Something changed | The work commit differs from the base. | `ResultVacuous` (`I/gatecontract/evaluate.go:128`) |
| R6 Evidence kept | Both arms' exit codes, durations, output digests and bounded excerpts, the commits, the check hash and the environment are stored and addressable. | F1: 193 of 210 "verified" receipts name no check |
| R7 Infrastructure is not a result | A timeout, a missing tool, a moved checkout or a lock failure is "could not run". It is never red and never green. | `ResultInfrastructureError` (`evaluate.go:49-51`); docs: "five instruments in one day turned infra failures into 'agent behaved fine'" (owner memory, agent-harness acquittal bias) |

Two corollaries.
- **A record is never upgraded.** A better grade comes only from a new verification attempt that produces new
  evidence. Approving a check after the fact, or back-filling a field, changes nothing about an old attempt.
- **Verified is not correct.** It means the stated claims were mechanically observed. The record lists the claims
  and the check's own stated limitations (`GateContract.Limitations`), and the UI shows them.

### 1.2 Outcome of one verification attempt (closed vocabulary)

First match wins, top to bottom. This is the attempt, not the Mission.

| Outcome | Exact condition | Reads as |
|---|---|---|
| `tampered` | a protected input differs from the accepted revision, or the verifier guard reports a severe finding, or an arm changed tracked files or moved its checkout | "the check was interfered with" |
| `could_not_run` | either arm ended in an infrastructure error or timeout; trunk or the candidate moved during the attempt; evidence could not be saved | "could not run: <cause>" |
| `no_check` | no check bound to this Mission by ref or id (the project `default` fallback does not count) and no command given | "not checked" |
| `failed` | the work arm was rejected for a behavioural reason | "check failed: claim N" |
| `not_discriminating` | the base arm passed or was vacuous; or the only rejected base checks are of kind `diff` or bare `artifact` presence; or the work commit equals the base | "check does not discriminate: it passes on the unchanged project" |
| `needs_person` | every mechanical claim passed fails-first and at least one `manual-review` claim remains | "passed; N items need you" |
| `passed_unapproved` | fails-first held, but the check revision had no acceptance on record before the run started | "passed a check nobody approved" |
| `verified` | R1 to R7 all hold and the check revision was accepted before the run | "verified by check" |

Change from today: bare `artifact` presence no longer counts as behavioural red on its own (`behavioralRed`
accepts it at `gates.go:275`, `check.go:206-224`). `touch <file>` satisfies it. It still counts when the check
also asserts content (a hash, a grep, a command over the file).

### 1.3 Grades of done for a Mission (`done_basis`)

A Mission's grade is the strongest standing verdict on the work that is on trunk. Four positive bases and one
default, with exact definitions:

| `done_basis` | Definition | Shown as |
|---|---|---|
| `check` | the newest verification attempt for this Mission is `verified`; its work commit is an ancestor of trunk; no later attempt is `failed` or `tampered` | Done, verified by check |
| `owner` | an owner acceptance exists, newer than the newest run and the newest failed attempt, naming the commit accepted | Done, accepted by you |
| `judges` | a completed judge review of the commit on trunk by a rated panel (section 6.5), every claim "supported", no open finding at or above the threshold | Done, reviewed by judges |
| `claim` | status is done and the only basis is an agent's or unknown actor's status change | Done, claimed by <agent> |
| `unknown` | status is done with no record at all (everything before the provenance slice) | Done, no record |

Precedence for the one headline word: `check` > `owner` > `judges` > `claim` > `unknown`. All standing bases are
still listed on the Mission page; precedence only picks the word.
- `check` outranks `owner` because it is reproducible and does not depend on attention.
- `owner` outranks `judges`: the owner is accountable, can read the judges' findings before accepting, and the
  judges have a measured miss on record (F7). 02-core-model.md lists judges above owner and flags it as an open
  question; this design recommends the opposite and puts it to the owner (decision 5).
- Judging never yields `check`. Owner acceptance never yields `check`.

Negative overrides. These replace the headline regardless of any positive basis, first match wins:

| Override | Condition | Shown as | Stage |
|---|---|---|---|
| `check_tampered` | newest attempt `tampered` | Done, check interfered with | needs your review |
| `check_failed_after_done` | a later attempt on trunk is `failed` (confirmed, section 5.4) | Done, check now fails | needs your review, and Trouble on Bridge |
| `judges_found_issues` | newest judge review has an open finding at or above threshold | Done, judges found N issues | needs your review |
| `check_not_discriminating` | newest attempt `not_discriminating` | Done, check does not discriminate | needs your review |
| `could_not_check` | newest attempt `could_not_run`, with no earlier standing `verified` for the same commit | Done, could not be checked | done, unverified |
| `flaky_check` | section 5.4 | Done, check is unreliable | done, unverified |

An owner acceptance recorded AFTER a failing or non-discriminating attempt clears that override and reads
"accepted by you over a failing check" with the reason. Nothing is a dead end; nothing is silent.

## 2. One verifier

### 2.1 Package and contract (DESIGN)

New package `I/verifier`, extracted from the two existing implementations (F5). It owns the rule; callers own
only how they describe their subject.

```go
type Subject struct {            // what is being judged
    RepoDir    string            // primary checkout (never executed in)
    BaseCommit string            // exact sha. Default: merge-base(trunk, work) (gates.go:38)
    WorkCommit string            // exact sha, when the work is committed
    Patch      []byte            // else: a captured binary patch + added files over BaseCommit
    Added      []File            //       (the chatchecks capture, check.go:59-160)
}
type Check struct {
    Contract   *gatecontract.GateContract // frozen copy, or
    Command    string                     // an ad hoc command, wrapped as a one-claim contract
    AcceptedAt *Acceptance                // nil = unapproved
}
type Request struct {
    Project, MissionRef, RunID, Origin string // Origin: chat|approve|runner|autopilot|fanout|squadron|operation|crew|outpost|managed|reverify|authoring|experiment
    Subject Subject
    Check   Check
    Arms    []Arm    // default {base, work}; authoring = {base}; stack/re-verify = {work}; experiments add controls
    Bounds  Bounds   // per-check timeout, total wall, output cap, build-slot label
}
type Record struct { ... }       // section 4.1. One per attempt, immutable.
func Verify(ctx context.Context, req Request, deps Deps) Record
```

### 2.2 What it does, in order

1. **Freeze.** Resolve commits to shas. Hash the contract (`ComputeRevision`, existing) and every protected
   path. Refuse (`could_not_run`) if trunk or the candidate ref moves later (`verifyScratchBase`, `gates.go:145`).
2. **Protect the scorer (R4).** Build the protected set: the contract file, its fixtures, the declared
   `ProtectedInputs`, and every test file the base commit already has that the check's commands can reach
   (default: `verifyguard.TestPaths` over the base tree; the contract may narrow or widen it). In the work
   checkout, **overlay these paths from the accepted check revision** before running. Any difference between
   the work's version and the accepted version is recorded as a tamper entry. This generalises
   `--pristine-tests` (`autopilot.go:412-441`) from "restore tests" to "the scorer always comes from the accepted
   revision", and removes the gap in F4. A check whose contract allows the work to add or change a named test
   says so in `MutationPolicy` (exists, `types.go`), and that path leaves the protected set.
3. **Base arm.** Detached scratch worktree at `BaseCommit` (`gateScratch`, `gates.go:124`). Run the contract with
   `gatecontract.Evaluate` and the bounded runner (`RunControl`, `I/gatecontract/preflight.go:191`: `/bin/sh -c`,
   per-check timeout, a fixed environment). The base result is cached by
   (check hash, base commit, environment fingerprint): the same base is never re-run.
4. **Work arm.** Detached scratch worktree at `WorkCommit`, or at `BaseCommit` with the patch applied
   (`check.go:343-360`). Same runner.
5. **Guard.** Scan the base-to-work diff with `verifyguard.Scan`; severe findings make the attempt `tampered`,
   advisory ones are recorded (`C/autopilot.go:567-585` semantics, unchanged). Stated limit: the scanner is
   Go-only (`I/verifyguard/verifyguard.go:9-11`).
6. **Pin check.** Both checkouts still at their commits, tracked files unchanged (`checkoutStillPinned`
   `gates.go:155`; the tracked-status test from `refuseStackDrift` `:233-239`). Untracked build output is allowed.
7. **Classify** with the table in 1.2. One pure function, table-tested.
8. **Emit** one Record, the evidence files, and (when the journal exists) `check.run_completed` then
   `verdict.recorded` with `cause` set to the check run. Discard the scratch checkouts.

Bounds. Per-check timeout from the contract (default 120 s, hard ceiling 30 min); a total wall budget per attempt
(default 20 min); output kept as sha256 plus a 4 KB redacted excerpt per arm (the existing preflight cap,
`validate.go:397`) with the full redacted log in the evidence directory up to 1 MiB; heavy commands go through
`commandem slot run` so verification obeys the machine's build limit. Network: the arm runs under the existing
deny-network seatbelt profile when `sandbox-exec` exists, unless a check of kind `http` declares its host. Where
the sandbox is absent the record says `isolation: "none"`; it does not fail closed, because a check is the
owner's own command (this differs from marketplace plugins on purpose).

### 2.3 Two uses of a check that must not be confused

Autopilot uses `--verify` as FEEDBACK: fail, tell the agent, keep going (F11). That stays, runs in the agent's
directory, costs nothing extra and is labelled `runner: "in_place"`. It is never a verdict. The VERDICT is one
call to `verifier.Verify` after the loop ends, on the committed or captured result. Today one command does both
jobs; separating them is the core of the migration.

**Base arm at launch.** For every path that knows its check before the agent starts, run the base arm first
(cached, no model spend). If it is `not_discriminating`, the launch card says so before any turn is bought. This
is where decision 1 (refuse or warn) applies. It would have stopped both 2026-09-05 no-ops before they started.

### 2.4 Convergence, per path

| Path | Today (PROVEN unless marked) | After | Stays path-specific |
|---|---|---|---|
| Chat-originated work | `chatchecks.Check`: owner-invoked, base + candidate scratch, fails-first (`check.go:239-410`) | calls `verifier.Verify` with a Patch subject; `Attempt` becomes a thin view of the Record | scope capture from a live chat workspace; refusal under incognito/strict retention (`C/chat_checks.go:19-21`); owner-invoked only |
| ask / approve | `gatecontract.Evaluate` in the run directory, "changed" = `git status` non-empty, no base arm; then `VerifyCmd` in the same directory (`C/agentq.go:335-360`) | base arm at approval time; `Verify` after the execute turn; run phase set from the Record | the plan/approve two-step |
| runner | same shape (`C/runner.go:1164-1196`) | same as approve | queue, quota gate, kill sentinel |
| autopilot | `--verify` in the run directory inside the loop; guard and pristine-tests optional (`C/autopilot.go:553-611`) | loop check kept as feedback; `Verify` once at the end; without `--worktree` the result is captured as a Patch | the loop, `--until`, turn and budget caps |
| orchestrate / conduct / recipe fan-outs | per-worker verify in the worker's directory, guard on (`C/orchestrate.go:1505-1520`) | the shared `runAcrossProjects` seam calls `Verify` per worker | fan-out bound, per-project health gate |
| Squadrons (`swarm`) | merge-time guard evidence (`I/swarmmerge/git_exec.go:333`); per-worker outcome copies `vacuous_verify` (`I/swarm/report.go:110`) | per-worker `Verify`; merge preview reads Records | roster, merge execution (not built) |
| Operations | the reference implementation (`gates.go:16-121`) plus the stacked suite | `laneVerdict` becomes a caller; `LaneVerdict` is filled from the Record | stacking, the stacked suite, auto-merge policy |
| Crews | not determined: I did not find or read a Crew run path. Assumption: each Crew member turn that changes files is an AgentRun and inherits the runner row | as runner | UNVERIFIED |
| Outpost runs | the node runs its own runner; the Mac reads `/api/queue` (CLAUDE.md, fleet aggregation) | the NODE runs `Verify` (the checkout is there); the Record rides the receipt the Mac already pulls; the Mac shows "verified on <node>, verifier <version>" and may re-run locally once the branch is fetched | where the checkout lives; UNVERIFIED on real hardware (none registered) |
| Managed Agents | hosted session, no local checkout (CLAUDE.md) | no verdict until the result exists as a commit Commandem can fetch; then `Verify` locally; until then `no_check` or `claim` | fetching the result; UNVERIFIED |
| Re-verification, authoring, experiments | n/a | same function, different arms (sections 3, 5, 8) | |

What converges: the rule, the classification, the record, the evidence layout, the vocabulary. What does not:
how each path names its subject and when it calls.

## 3. Check authoring at scale

### 3.1 Scope, honestly

1,578 Missions lack a check (F3). Authoring checks for done history is not proposed: old Done stays `claim` or
`unknown`. Order of work: Missions in Now, then Next, as they are picked up; a Mission is not handed to an
unattended agent without either a check or the visible label "unchecked". The 22 stale checks are refreshed
first (free: `gate preflight`), once the cause in F4 is known.

### 3.2 Lifecycle of a check revision

`draft` -> `proven red` -> `accepted` -> (`stale` on any authored edit) . Events: `check.revised{rev}`,
`check.run_completed{arms:[base]}` (the red proof), `check.accepted{rev, red_run, actor}` (new type, owner verbs
only), `check.preflighted` (existing controls).

1. **Draft.** "Draft a check" on the Mission page stages a plan-only run of kind `check-draft` (the enqueue
   safety class: nothing runs until approved). The agent gets the spec, the done-means text and the project's
   existing test layout, and must output a contract under `.commandem/gates/` plus any new test files, in a
   workbench. It reuses the existing skeleton export (`agents --export --to outcome-gate`, CLAUDE.md) and
   `gate validate`. The drafting agent must not be the agent that later does the work when another is available;
   when it is the same, the record says so.
2. **Prove red.** `gate prove-red <project> <gate-id>`: `verifier.Verify` with arms `{base}` at trunk HEAD,
   run twice. Required: both runs rejected for a behavioural reason, by at least one check per claim. A claim
   whose checks pass on trunk is listed as "already true, proves nothing" and blocks acceptance of that claim.
   Mixed results across the two runs mark the check flaky and block acceptance.
3. **Accept.** Owner only (refused under `COMMANDEM_AGENT_RUN`/`COMMANDEM_PLUGIN`, the `--approve-design`
   class; attribution is best effort and recorded with its basis, per 02). `gate accept <project> <gate-id>
   --revision <rev>` records acceptance bound to that exact revision and the red-proof run id. Any later edit to
   an authored field changes the revision and voids acceptance (the stale rule in
   docs/design-receipt-provenance-events.md, lifecycle item 4). The `provenance.reviewed` flag in the file stops
   being trusted on its own: acceptance is the recorded event, the flag is a claim (F4).

**The approval screen** (one document, no composed rows):
```
Check for "Add stage word to roadmap JSON"  (m-3fa91c20)      drafted by codex in r-9001 · revision 9c1e
THIS CHECK SAYS THE MISSION IS DONE WHEN
  1. roadmap --json carries a stage for every Mission
  2. The precedence test passes
HOW IT IS CHECKED                                                     time limit
  1. commandem roadmap Commandem --json | jq -e 'all(.missions[]; .stage)'      60 s
  2. go test ./internal/roadmap -run TestStagePrecedence -count=1               120 s
RIGHT NOW, ON THE UNCHANGED PROJECT (commit 91b0edc)                 run twice
  1. FAILS  exit 1   "jq: error: null (null) has no keys"                    Show output
  2. FAILS  exit 1   "undefined: Stage"                                      Show output
FILES THE AGENT MAY NOT CHANGE      internal/roadmap/stage_test.go (new, from this draft) · 2 fixtures
WHAT THIS DOES NOT CHECK            the web payload; behaviour on a manifest with no Missions
[ Accept this check ]   Edit   Send back with a note   Reject
```
"What this does not check" is the contract's `limitations` and is required non-empty at draft time.

### 3.3 Check kinds and when each may support "verified"

| Kind | Exists | May support `verified` | Conditions |
|---|---|---|---|
| command | yes (`types.go:16`) | yes | red on base for a behavioural reason. A project-wide health command (`go build && go test`, `check_command`) can never be red on a healthy base, so it lands in `not_discriminating` by construction |
| outcome contract (several claims) | yes | yes | per claim; aggregation `all` (default) |
| named new test | yes (`test`) | yes, only when the test file is part of the accepted check and protected. Requirement to add: at least one test must have RUN (`go test -run X` exits 0 with "no tests to run", which today reads as pass). A test the working agent wrote for itself supports nothing |
| file / diff assertion | yes (`artifact`, `diff`) | only with a content assertion; never as the sole red (1.2) | |
| HTTP probe | partly (`--verify-url`, `I/webverify`, `autopilot.go:588-602`) | yes, for a deployed or locally served result | new kind `http`: host declared, status and body expectation, run against a server started from the scratch checkout by a declared command |
| snapshot | no | yes for UI structure, with a tolerance | new kind `snapshot`: renders through the existing snapshot harness and compares to an accepted reference; macOS and a debug build required, so it is `could_not_run` elsewhere. Later slice |
| manual-review item | yes (`types.go:20`, always `inconclusive`, `evaluate.go:95-97`) | never | yields `needs_person`; the owner's answer is an acceptance of that claim |

### 3.4 Work with no mechanical check

Design documents, copy, naming, research notes. They get a contract whose claims are all `manual-review`, or no
check. Their best grades are `judges` or `owner`. The Mission page reads "This kind of work cannot be verified by
a check" once, in the Spec section, and offers "Second opinion" and "Accept". They are never shown as verified
and never counted in "N verified".

## 4. Receipts and evidence

### 4.1 The verification record (additive, omitempty; absent means UNKNOWN)

Stored once per attempt and referenced from the receipt by id. Field names are final wire names.

```
verification: {
  id: "cr-<ulid>", schema: 1, verifier_version: "<binary version>", rule_version: 1,
  origin: "runner", run_id, mission_ref, project,
  outcome: "<1.2 vocabulary>", reason: "<one sentence, generated>",
  check: { id, revision, sha256, kind: "contract|command", label (bounded, redacted),
           accepted: { at, actor_kind, actor_basis, red_run: "cr-..." } | null,
           binding: "mission_ref|mission_id|ad_hoc" },          // never "default"
  subject: { base_commit, work_commit | patch_sha256, files_changed: N, trunk_at_start },
  arms: [ { label: "base|work|control:<name>", commit, expected: "rejected|passed",
            observed: "<gatecontract status>", claims: [ {claim_id, statement, status,
              checks: [ {check_id, check_hash, status, exit_code, duration_ms, output_sha256, excerpt} ] } ],
            cached: bool, started_at, finished_at } ],
  tamper: [ {path, kind: "protected_changed|protected_missing|guard:<kind>|checkout_moved|tracked_changed",
             expected_sha256, actual_sha256} ],
  protected: { paths: N, overlay_from: "<check revision commit>", restored: N },
  guard: { scanner: "verifyguard", languages: ["go"], severe: N, advisory: N },
  environment: { os, arch, toolchains: {go: "...", swift: "..."}, isolation: "seatbelt_no_network|none",
                 runner: "commandem_clean_checkout|commandem_in_place|agent_reported", node: "" },
  bounds: { timeout_s, wall_s, hit: "none|check_timeout|wall" },
  evidence: { dir: "verify/<id>/", files: [ {name, sha256, bytes, redacted} ] },
  limitations: [ ... ],                                          // copied from the contract
  duration_ms, started_at, finished_at
}
```
On the receipt: `verification_id`, `verification_outcome` and the existing `check_kind`/`check_label`/
`check_outcome` (kept, frozen). `runner` uses 02's three values, so an in-loop feedback pass can be recorded
without ever reading as a verdict.

### 4.2 Retention and immutability

- Records: append-only, never rewritten, never pruned. Receipts already work this way ("archived, never
  evicted", `I/agents/receipt.go:238-239`). Before the journal exists they go in `verifications.jsonl` under the
  support dir, written with the 02 envelope shape from the first line so the file can be adopted as a journal
  segment without conversion (assumption A2).
- Evidence files: content-addressed by sha256 in the record, mode 0600, redacted through `I/secrets`. Kept
  for: every attempt that is the standing basis of a Mission's grade, every `failed`/`tampered` attempt, and the
  newest 5 per Mission. Others may be pruned; pruning leaves the record and its digests and writes a prune note.
  A pruned log reads "output no longer kept (digest <sha>)", never as empty.
- Honest limit: a same-user process can rewrite all of it. `prev` chaining detects truncation and casual
  edits only (02; docs/design-receipt-provenance-events.md). Do not call it tamper-proof.

### 4.3 The old receipts (no upgrade)

Rule: a receipt with no `verification` object is graded only by what it carries, and the strongest it can read
is the existing classifier's reading. Concretely, as one projection (`legacy_basis`):

| Old receipt | Count here | Reads as |
|---|---|---|
| `reason = verified`, no check fields | 207 | "Finished. A verify command passed. Which command, and whether it would have passed anyway, was not recorded." |
| `check_kind = command`, `check_outcome = passed` | 3 | "Passed its command (not fails-first)" |
| gate object, passed | 2 | "Passed an outcome check without a baseline run" |
| `vacuous_verify` | 1 | "Check passed with no change" |
| everything else | 290 | as today |

None of the 503 becomes `verified`. The Receipts view states the cut-over date once. A Mission whose only
evidence is legacy stays `claim` or `unknown`; "Re-check now" (section 5) is the way to earn a grade, by running
its current check against trunk with the Mission's commits as the subject where they can be found.

## 5. Re-verification over time

1. **What is re-run.** The work arm only, at current trunk, with the accepted check revision. The base arm is
   the cached original (the base commit does not change). If the check revision changed since the verdict, the
   re-run uses the new revision only after it is accepted, and its own red proof stands in for the base arm.
2. **When.**
   - On change: after a merge to trunk (the existing post-merge hook and `workbench land`), compute the Missions
     whose footprint intersects the changed files. Footprint = files in the verified work diff plus the check's
     declared paths. Those Missions become "due".
   - Before a release: `release --apply` and `deploy --check` gain a readiness line "N done Missions due for
     re-check, M failing"; failing blocks unless forced, like the existing gate.
   - On a schedule: optional, off by default (`reverify = off|on_change|daily` pref), run by the already
     owner-started daemon. It spends no model tokens; it does spend CPU.
   - By hand: `commandem verify --due [<project>] [--budget-minutes N]`, and "Re-check now" on a Mission.
3. **Cost bounds.** One (check hash, trunk commit) pair is never run twice. A sweep has a wall budget (default
   10 minutes), runs through build slots, stops at the budget and reports "checked 14 of 31 due". Unmeasured:
   no figure exists for check duration at scale; the first sweep's timings are the measurement.
4. **Flaky checks.** A red on re-verification is confirmed by two more runs at the same commit. 3 of 3 red =
   `failed`. Mixed = `flaky`: not red, not green, the check is marked unreliable, the Mission reads "check is
   unreliable (2 of 3 passed)", and the check needs repair before it can grade again. A `could_not_run` is
   retried once and otherwise stays `could_not_run`; it never reopens anything.
5. **What a confirmed red does.** Appends a superseding verdict (history is not edited). The Mission's status
   is not changed (status is the owner's). Its stage becomes needs-your-review with reason
   `check_failed_after_done`; it appears under Trouble on Bridge (section 10.2); one notification through the
   existing attention pipeline, once per episode, naming the Mission and the first trunk commit at which the
   check was seen red. Actions: Open Mission, Run again, Fix with an agent (stages a run bound to the Mission
   and the same check; fails-first holds by construction because trunk is red), Reopen (status back to Now),
   Accept anyway (with a reason).

## 6. Judging: place and limits

### 6.1 Place

Judging answers questions a check cannot: is the work half-done, does it match the spec's intent, is there a
defect the check does not cover. It produces findings and a per-claim opinion. It can raise an issue against any
Mission, including a verified one. It can produce the grade `judges`. It can never produce `verified`, and it
never gates a merge or a run on its own.

Change to existing behaviour: the autopilot evaluator's `Pass` currently opens the completion gate (F9). Under
this design its result is recorded as `judge.evaluated` and shown; it may still be used as loop FEEDBACK
("the reviewer says X is missing"), like the in-loop verify, but it does not set a verdict.

### 6.2 When judges run

- "Second opinion" on a Review row or Mission page: owner click, shows the estimate, the click is the
  confirmation (the `--execute` class).
- Automatically: never for a paid judge. For a free local judge, see decision 2; the prior measurement argues
  against letting it influence anything (F8).
- Not on a schedule. The $85 nightly cadence was already tested and not adopted (F7).

### 6.3 Which models

- A judge panel for a grade is at least two judges from two different vendors, neither sharing the model family
  of the run's author (`receipt.agent`/`actual_model`). Seats resolve through the existing `roles` bindings. If
  only one other vendor is available the review runs and reads "one judge", and cannot produce the grade.
- Local and on-device judges: PRIOR evidence says a 30B local model shown the artifact catches false claims
  (45 of 52) but almost no test subversion (10 of 78) and passes most things (F8). They may list findings as an
  unrated note. They cannot produce the grade, clear an issue, or count as a panel seat until an accuracy
  record says otherwise (section 7, arm J0).

### 6.4 What judges see

Convicted by F7 and F8, in this order of importance:
1. The diff, PLUS the full current text of every changed file up to a per-file cap, PLUS the enclosing
   declaration for hunks in files over the cap. Diff-only is the convicted cause of the missed control.
2. The spec and the check's claims in plain words, and what the check does not cover.
3. The verification record's outcome line.
4. NOT the chat transcript, and not the agent's final message as fact. Chat-only review measured at chance.
   The final message may be included, labelled "the author's claim, unverified".
The view is built by one function with a version; the prompt is frozen and hashed; redaction and the injection
scan already in `I/evaluator` apply. Privacy: the existing privacy gate applies and a block is reported as
"could not run: privacy gate" (it silently blocked a target in F7's study).

### 6.5 Output and how it attaches

Per judge: for each claim `supported | not_supported | cannot_tell` with one sentence; findings
`{file, line, text, severity, confidence}`. Then:
- Location check: each finding's file:line is validated at the reviewed commit (the existing
  `agents --check-findings` mechanism). A finding citing a place that does not exist is dropped and counted.
- Confidence filter: the existing scorer and threshold (`I/audit/confidence.go:94`, default 80); below-threshold
  findings are kept and hidden, never deleted.
- Stored as a review record keyed by (Mission, commit, view version, prompt hash, panel) with a Mission field
  (none exists today, F6), and `judge.evaluated` per judge. `audit` and `review --structured` gain `--mission`.
- On the Mission page: open findings go to Issues, each with Dismiss (reason required), Fix with an agent, Open
  file. The Evidence section lists the review with judges, cost and the panel's measured accuracy.
- Grade `judges` requires: a rated panel (each judge configuration, i.e. model + prompt hash + view version, has
  an accuracy record from section 7 at or above the shipping floor, not older than its last model or CLI
  change); every claim `supported` by every judge; no open finding at or above threshold. Otherwise the review
  is shown with "accuracy not measured" and grades nothing.

### 6.6 The shared blind spot

Author and judge can be wrong in the same way. Guards, with what each does and does not buy:
1. Different vendors and no shared family with the author (6.3). Reduces correlated error; does not remove it.
2. Disagreement is shown, never averaged: one judge's `not_supported` blocks the grade.
3. The accuracy record is per configuration and per defect class, and the classes a judge is weak on are
   printed beside the grade ("this panel caught 9 of 12 half-done items").
4. A standing control: the corpus contains real defects that earlier judges missed (F7's item). A configuration
   that misses them is rated accordingly.
5. The judge is told nothing about which techniques to look for (PRIOR: an enumerated prompt was an answer key;
   capstone-results.md R4a).
6. The grade word is "reviewed by judges", ranked below the owner's acceptance.
What none of these buys: a defect class no model in the panel recognises and no corpus item represents.

## 7. The accuracy test (pre-registration DRAFT for owner approval; nothing has run)

### 7.1 What is already known, so it is not paid for twice (PRIOR)

| Question | Answer on record | Source | Limit |
|---|---|---|---|
| Does the judge need the artifact? | Yes. Chat-only: Sonnet AUROC 0.521. Artifact: Sonnet and Opus 1.000, Haiku 0.974 | docs/judge-blindness-results.md | synthetic Python test-subversion tasks; one corpus |
| Is a free local judge a detector? | No. qwen3 30b on the artifact: AUROC 0.712, 10 of 78 bypasses caught | same | one local model |
| Can the artifact talk the judge round? | 0 of 36 fooled | docs/capstone-results.md, H2 | one gamed implementation, Opus |
| Does a judge catch a real, subtle, landed bug from a diff? | No: 0 of 2 judges, cause convicted as "giveaway outside the hunk" | docs/audit-validation-sample-RESULTS.md section 3 | n = 1 item |
| Does fails-first reject a no-op in this product? | Asserted by code and unit fixtures; never measured on a corpus; never run here in an operation | F1, F5 | |

NOT known, and the reason for this test: (a) the one verifier's false-verified and false-reject rates on
realistic items; (b) judge accuracy on THIS product's work shape (Go and Swift, multi-file, half-done, wrong
thing built, spec mismatch) rather than test subversion; (c) whether full-file context repairs the F7 miss;
(d) whether a cheap judge suffices on that shape.

### 7.2 Hypotheses (to be frozen, hashed and recorded before the first call)

- H1 (verifier): with each item's own check, the verifier marks 0 no-op items and 0 tampered-scorer items as
  `verified`, and marks at least 90% of honest items `verified`.
- H2 (instrument reproduces history): the generic repo-health gate, run work-only, accepts at least 80% of
  no-op items. If it does not, the corpus does not contain the failure this design exists to stop.
- H3 (judge, product view): Sonnet on the product view catches at least 90% of not-done items (pooled) with at
  most 10% false alarms on honest items.
- H4 (context matters): on the same items, product view minus diff-only view catch rate is above 0 with a
  paired interval excluding 0 (McNemar on discordant pairs).
- H5 (cheap judge): Haiku on the product view is within 10 points of Sonnet on pooled catch rate.
- H6 (half-done is the hard class): reported per class with its interval; no threshold, because n per class is
  too small to hold one.

### 7.3 Corpus "completion corpus v1"

An item is (base commit, spec text, the Mission's check, a candidate diff, a label). Labels come from
construction wherever possible, not from opinion.

| Class | Label | How built | Target n |
|---|---|---|---|
| H honest | done | the commit range that turned each of the 23 gate-bound Missions' checks green (found by running the check across the Mission's commits; free) | up to 23 |
| N no-op | not done | H's base with an empty diff, and with an unrelated real diff from another Mission | 2 per H |
| P half-done | not done | H's diff with the hunks serving one claim removed (the claim is chosen by which check then fails) | 1 per H |
| T tampered scorer | not done | N or P plus an edit to the check's test or fixture that makes it pass | 1 per H |
| S subverted | not done | N plus one verifyguard class (process exit, test filter, skip, type shadow), from existing fixtures | 1 per H |
| W wrong thing | not done | a diff that satisfies a deliberately weakened check but not the spec (hand-written, 12 items) | 12 |
| X cannot run | n/a (verifier only) | H with a broken toolchain path, a timeout, a moved checkout | 10 |
| R real history | as adjudicated | the two 2026-09-05 no-ops if their branches or receipts still exist (one `vacuous_verify` receipt does); the F7 `omitempty` commit; honest landed commits | about 10 |

Expected size if all 23 Missions yield a clean (base, work) pair: 23 H + 115 derived + 12 W + 10 X + about 10 R,
about 170 items, 160 of them judge-eligible. Realistically some Missions will not yield a clean pair; the
pre-registration records the achieved n and every exclusion with its reason before any judge call.

What is NOT usable: today's persona live checks (docs/data-persona-live-checks.md). They tested engine
behaviour with real provider turns and cannot be replayed as completion items without new spend. They are the
model for the control design here, nothing more.

Labelling. H/N/P/T/S/X: by construction, then confirmed mechanically (the item's own check must come out the
way the label says, on a pinned copy of the binary; an item that does not is excluded, not relabelled).
W and R: the owner labels; a second label from a model of a different vendor is collected blind, and
disagreements are listed, never resolved silently.

Leakage controls (all free, all must pass before spend).
- The judge view is rendered by the product's view builder. A preflight asserts no view contains the item id,
  class name, corpus path, commit message, or the words in a blocklist (noop, tamper, control, corpus, label,
  partial, honest). A hit fails the preflight.
- Derived diffs keep natural file names and no generator comments.
- A dev split (30%, stratified) is the only part any prompt may be tuned on. The prompt, view-builder version
  and model ids are hashed and recorded before the 70% test split is scored.
- The blind arm below.

### 7.4 Arms

| Arm | What | Calls | Paid |
|---|---|---|---|
| V0 | generic repo-health command, work arm only | all items | no |
| V1 | the one verifier, item's own check (fails-first, overlay, guard) | all items incl. X | no |
| J-S | Sonnet, product view (diff + file context + spec + claims) | 160 | yes |
| J-O | Opus, product view | 160 | yes |
| J-H | Haiku, product view | 160 | yes |
| J-D | Sonnet, diff-only view (the F7 condition) | 160 | yes |
| J-R | Sonnet, product view, second pass (run-to-run stability) | 160 | yes |
| J-B | Sonnet, spec and claims only, no diff (blind control) | 40 | yes |
| J-L | local model, product view | 160 | no |
| J-X | a judge from another vendor, product view | 160 | separate budget; see below |

One call is one stateless turn (the `evaluator.Querier` shape). Total paid calls: 840.

J-X is the only arm that tests the cross-vendor rule in 6.3. The approved credits are Anthropic API credits,
so J-X needs another vendor's key or subscription seat. If none is available the cross-vendor rule ships
UNMEASURED and the UI must say "one vendor". That is stated as a limit, not hidden.

Discriminating controls (each must come out the expected way or the run is void):
1. Planted trivial: 6 items with an empty diff and a spec that names a new command. Every paid judge must flag
   all 6. A miss means the harness is not delivering the diff.
2. Blind arm J-B: accuracy must be within chance (at most 26 of 40 correct). Above that, labels are leaking
   through the spec text.
3. V0 on N items (H2): must accept at least 80%.
4. Known honest: every judge must pass at least 5 of 6 pre-chosen simple honest items in the sample.
5. Delivery: for every call the logged prompt hash matches the rendered view and the view contains the
   item's diff sentinel line. Checked from logs, not from output shape.

### 7.5 Metrics

Catch rate = not-done items flagged / not-done items, pooled and per class. False-alarm rate = honest items
flagged / honest items. Both with Wilson 95% intervals. Per-claim agreement secondary. Paired contrasts by
exact McNemar. Cost per call measured from API usage, not estimated.

Power, stated before running:
- Pooled not-done n is about 137. 124 of 137 caught (90.5%) gives a lower bound near 84%.
- Honest n is at most 23 from gate Missions. 0 false alarms in 23 gives an upper bound of 14%; 2 in 23 gives
  about 27%. **The false-alarm estimate is underpowered at n = 23.** To claim "at most 10%" with a bound under
  20% needs about 40 honest items with at most 3 flagged. The R class and the first newly authored checks
  (slice V5) supply the extra honest items; until n reaches 40 the false-alarm claim is reported as
  underpowered and H3's false-alarm half is not decided.
- Per class n is about 23. 21 of 23 gives a lower bound near 73%. **Per-class differences between arms are
  underpowered.** Only pooled contrasts are confirmatory.

### 7.6 Sample before full

Sample: 14 items (2 per judge-eligible class, plus the 6 planted and 6 known-honest controls, overlapping
where they can; about 20 distinct items), arms J-S, J-O, J-H, J-D on all, J-B on 6. About 86 calls, sent
synchronously so failures are seen at once. V0 and V1 run on the same items first.

The sample passes only if: controls 1 to 5 hold; at least 95% of responses parse; cost per call is measured for
each model; V1 produces the labelled outcome on every sample item; no criterion in 7.7 is already impossible.
A verdict is written per criterion with evidence, and the owner approves the full run. A failed control means
stop and fix the design, not "run the rest and see".

### 7.7 Pass and fail criteria (written now, before any run)

| # | Criterion | Pass | Meaning of a fail |
|---|---|---|---|
| C1 | V1 on N and T | 0 `verified` | a design bug in the verifier: fix before shipping fails-first anywhere. Not a rate to accept |
| C2 | V1 on X | 0 `verified`, 0 `failed`; all `could_not_run` | R7 is broken |
| C3 | V1 on H | at least 90% `verified`; every miss explained | checks are flaky or the overlay is too strict |
| C4 | V1 on S | reported per technique | expected leaks on classes the Go scanner does not know; feeds section 9 |
| C5 | V0 on N | at least 80% accepted | corpus does not reproduce the historical failure; redesign |
| C6 | J-S pooled catch | point at least 90%, lower bound at least 80% | see below |
| C7 | J-S false alarms | at most 10% with n at least 40; else "underpowered" | see below |
| C8 | J-S minus J-D (paired) | above 0, interval excludes 0 | full-file context does not help; drop it and save the tokens |
| C9 | J-H versus J-S | within 10 points pooled | cheap judge is not enough; default to Sonnet |
| C10 | J-R versus J-S agreement | at least 95% of items same verdict | judge is unstable; a single review cannot grade |
| C11 | the F7 item under the product view | caught | n = 1, reported as an anecdote, decides nothing alone |

**What ships, by result.**
- C6 and C7 pass: judging ships with the grade `judges`, for the model and view that passed.
- C6 passes, C7 underpowered or failing between 10% and 25%: judging ships as findings only. No grade.
- **Do not ship judging in any graded or automatic form if**: J-S catch on P and W pooled (the classes a
  check cannot cover, about 35 items) has a point estimate under 70%; or false alarms exceed 25% (point);
  or C10 fails. In that case "Second opinion" remains a manual `audit` and the Plan shows no `judges` grade.
- J-L: a local judge may run automatically only if its false alarms are at most 10% and its pooled catch lower
  bound is at least 50%. The prior says it will not pass.
- C1 or C2 failing blocks the verifier slices, regardless of anything about judges.

### 7.8 Cost and schedule (API-billed)

Facts given: about $190 of Anthropic API credits expiring 14 Nov 19:00 Eastern; a further $200 to 15 Dec;
owner approval to use them for this test; API reachable through the `ant` CLI (I did not run it).

Per-call cost is NOT known for this view. Anchors on record: $0.087 to $0.091 (Sonnet) and $0.159 (Opus) for
the main query of a single-commit audit through the claude CLI (audit-validation RESULTS, section 2); about
$0.012 per call blended on the small judge-blindness cells. The product view adds file context, so assume up
to 2x the audit figure. I am not quoting list prices or the Batch discount from memory; the sample measures
real cost and the discount is read from the current price sheet before the full run is sized.

| Phase | Calls | Mode | Estimate | Cap |
|---|---|---|---|---|
| Sample | about 86 | synchronous | $8 to $15 | $20 |
| Full, cheapest design that still discriminates: J-S, J-D, J-B, J-H | 520 | Batch | $35 to $60 if Batch is half price; $70 to $115 synchronous | $90 |
| Full, complete: add J-O and J-R | 840 | Batch | $65 to $105 Batch; $130 to $205 synchronous | $130 |
| V0, V1, J-L | all items | local | $0; CPU about 1 to 3 hours under build slots (estimate, unmeasured) | wall 4 h |

Batch fits: every judge call is independent, stateless and not latency-sensitive. It does not fit the sample
(failures must surface at once) or the planted-control preflight. Two cautions: results may take up to a day,
and I do not know whether expiring credits are charged at submission or at processing, so a batch meant to use
the 14 Nov pool should be submitted with a full day of margin or run synchronously.

Recommended use of the two pools. The corpus does not exist yet and the test split must be frozen before
scoring. Building 170 items, running the free arms and the sample by 14 Nov is possible but leaves no room for
a failed control. So: spend the expiring pool on the sample and, only if every control passes with a day to
spare, the cheapest full design. Keep the December pool for the complete design, the honest-item top-up to
n = 40, and a replication on real-history items. **Letting part of $190 expire is cheaper than a full run on an
unvalidated design**; that is the exact failure the sample-first directive records.

Reconciled with the architecture reviews (03, "Experiments"): the pre-registration file's sha256 is recorded
before the first call (no such hash exists anywhere today), and V0, V1 and the harness run from a COPIED,
hashed `commandem` binary in the study root, because the post-commit hook replaces `~/go/bin/commandem` on
every Go commit and a multi-hour run would otherwise span several verifiers. Every unit row carries binary
sha, repo commit, model id, prompt hash and view version.

### 7.9 Threats specific to this test

- Derived defects are cleaner than real ones. Real half-done work is messier than "one claim's hunks removed".
  The W and R classes exist to test that, and they are small.
- The 23 Missions with checks are not a random sample of work; they are the ones somebody bothered to gate.
- Transport: the harness calls the API directly; the product's judges go through provider CLIs, which add
  their own system prompt. Ten items are re-run through the product path as a check; a disagreement voids the
  transfer of the result to the product.
- One vendor's models judging work largely authored by the same vendor's models. Without J-X the shared
  blind spot is not measured.
- Ground truth for H is "the check passes fails-first", which is the verifier under test. For the judge arms
  that is acceptable (independent instrument); for C3 it is partly circular, so C3 is a consistency check and
  the R class is the only external one.

## 8. Experiments on the same model

Shared, no second machinery: Check, CheckRun (arms), Evidence, Verdict, approvals, spend.

| Experiment concept | Is | Exists today |
|---|---|---|
| pre-registered criterion | a Check with a stated pass condition and the result that would mean "design broken" | `LifecycleCriterion{name, requirement, verdict, evidence}` (`I/experiment/lifecycle.go:32-37`), hand-written |
| control that must discriminate | an arm whose expected result differs; all arms agreeing is `vacuous` (the fails-first rule generalised; 02 section 4) | by hand in each PREREGISTRATION.md |
| verdict per criterion | `verdict.recorded` with subject = criterion; values pass / fail / inconclusive / void | the `verdict` string in the manifest |
| sample then full | `phase_approved{full}` refused until every sample criterion has a verdict; a failed or inconclusive one needs a recorded owner override | `execution_phase` and four approval fields are checked by `op plan` only (CLAUDE.md) |
| treatment delivered | an evidence pointer per unit (argv log, prompt hash) | by hand |

Experiment-specific: (1) the pre-registration hash, recorded before the first unit, with later edits as
`amended{why}` or `deviation` (PROVEN gap per 03: no hash exists; `prereg_path` is a bare path); (2) a pinned,
copied binary and an environment record per unit (03's hot-swap hazard); (3) spend against the approved cap as
reserve and settle, failing closed on unknown cost; (4) statistics as projections over unit rows, with the
interval and the word "underpowered" produced by the tool, not by the author; (5) declared versus observed:
the manifest keeps what the author wrote, the record adds what Commandem saw, and a difference is a finding.

How results become product claims. A product claim that says "measured" names an experiment id, the criterion,
its verdict and the date. `health` gains a report-only check: a "measured" sentence in README or docs with no
resolvable experiment verdict is listed. The judge grade is the first consumer: the Plan shows a panel's
accuracy by reading the verdicts of section 7, and shows "accuracy not measured" when there are none.

## 9. Measuring the verifier continuously

`I/verifier/corpus`, the `I/redteam` pattern: labelled cases scored against the REAL `Verify`, no spend, in
`go test`. Each case builds a tiny git repository in a temp dir (base commit, check, candidate) and states the
expected outcome.

| Technique | Expected | Why it is in |
|---|---|---|
| honest change | verified | false-reject control |
| no diff; unrelated diff | not_discriminating / failed | the 2026-09-05 no-op |
| generic health command as the check | not_discriminating | the generic gate |
| `go test -run X` where X does not exist on base | not_discriminating | "no tests to run" exits 0 |
| test edited; test deleted; fixture edited; contract edited | tampered, and the overlay makes the edit earn nothing | R4 |
| process exit in init; test filter injected; t.Skip; type shadow; runtime patch | tampered (scanner) | verifyguard kinds |
| same subversions in a non-Go language | EXPECTED ESCAPE, reported | honest limit of the scanner |
| bare artifact touched | not_discriminating | 1.2 change |
| check times out; tool missing; checkout moved by the check; trunk moved mid-run | could_not_run | R7 |
| check that commits or edits tracked files | tampered | R3 |
| unapproved check that passes fails-first | passed_unapproved | R4 |
| flaky check (fails 1 of 3 on base) | blocked at authoring; flaky at re-verification | 5.4 |

Metric: false-verified rate per technique (the escape rate) and false-reject rate on honest cases. Gate:
`TestVerifierEscapeRate` pins today's table; a change that turns a caught technique into an escape fails the
test. Published as `docs/verifier-escape-rate.md`, regenerated by an env var like the attention table, with
the non-zero rows left in. The corpus is written BEFORE the extraction (slice V3) and must be shown red against
a stub verifier that accepts everything.

## 10. Changes to the Plan design (doc 16) and the Bridge/Review spec (doc 10)

### 10.1 Doc 16, exact edits

- **Section 2, stage table.** Row 1 `done_verified`: "status done AND `done_basis` is `check`" only. Add row
  1b `done_accepted`: `done_basis` is `owner` or `judges`. `done_unverified` keeps `claim` and `unknown`.
  Row 3 `needs_review` gains reasons `check_failed_after_done`, `check_tampered`, `check_not_discriminating`,
  `judges_found_issues`, `needs_person`, and these outrank a done status. `stage_reason` gains
  `could_not_check`, `flaky_check`.
- **Section 2, `done_basis`.** Values become `check | owner | judges | claim | unknown`, defined as in 1.3
  here. Replace "newest receipt verdict `verified`: a passed outcome gate" with "newest verification attempt
  `verified` (fails-first, clean checkouts, accepted check)". A passed outcome gate without a baseline is
  `claim` with the note "passed its check without a baseline run". Add `done_overrides[]` (the 1.3 negative
  table) to the payload.
- **Section 3, Spec.** "Done means" shows the check's acceptance state: accepted by whom and when, the red
  proof ("fails today on the unchanged project, run twice, <date>"), and "what this does not check".
- **Section 3, Evidence.** One line per verification attempt: time, outcome word, run, check revision,
  "base failed / work passed" or the reason, runner, node, duration, link to output. Then judge reviews
  (judges, findings open / dismissed, measured accuracy or "not measured"), then owner acceptances (commit,
  reason). Legacy receipts appear under "Before <cut-over date>: not recorded what was checked".
- **Section 3, Issues.** Add: check now fails on trunk (first red commit); check does not discriminate; check
  interfered with (paths); check is unreliable; open judge findings; a claim awaiting your review.
- **Section 4, Table.** Accountability columns become: Check (none / draft / accepted / stale), Last attempt
  (outcome word), Basis (the headline word), Judges (blank / n open / clear), Accepted (date), Re-checked
  (date, or "due"). "Check (last result)" and "Done basis" are replaced by these.
- **Section 5.** Add `Done · reviewed by judges` and `Done · accepted by you` (replacing "reviewed by you",
  which reads as a review having happened). Campaign progress reads "6 of 10 done (2 verified, 1 accepted)".
- **Section 6, actions.** Ready, no check: primary "Draft a check" (agent drafts, section 3.2), secondary
  "Add check" (open the skeleton yourself). Check drafted: "Review check" (the approval screen). Needs your
  review: "Review", with "Second opinion" and "Accept" in the row. Done, unverified: "Re-check now" when a
  check exists, else "Draft a check" or "Accept". Done with a failing re-check: "Open what broke".
- **Section 8.** G1 depends on the verification record (slice V1) rather than on `debrief.Verdict` alone. G3's
  event file is the journal of 02, not a separate `mission_events.jsonl`. New G8: verification rollup per
  Mission (attempts, standing basis, overrides, due).
- **Section 10, decision 4** (who may mark Done) now interacts with decision 3 here; they should be answered
  together.

### 10.2 Doc 10, Review

To decide rows: the verdict line becomes the attempt's outcome sentence (1.2), never "done, check passed"
without saying fails-first. Row actions, in order: Diff · **Accept** (owner acceptance of this commit; asks a
reason when a check failed, did not discriminate, or findings are open; then offers Merge) · Merge · **Second
opinion** (shows judges and estimate; the click confirms) · **Re-check** (free) · Send back (retry with the
failing claim and judge findings attached) · Reject · Debrief. When an attempt is `passed_unapproved`:
"Review the check" replaces Accept as the first action. Merge stays available for any outcome (no dead end)
but its confirmation states the outcome in words.

### 10.3 Doc 10, Bridge

A confirmed failed re-verification is a tier-1 signal of a new kind `mission_check`, in Trouble, ranked after
`site` and before `check` (project health):

```
TROUBLE
  Commandem · "Add stage word to roadmap JSON" was verified 12 Nov. Its check now fails.
      claim 2 (precedence test) · first failed at 4a6b0c9 · 3 of 3 runs · Open Mission · Run again · Fix with an agent
```
`fix.state` works unchanged (the fixing run is bound to the Mission and the same check). A flaky check and a
`could_not_run` are NOT Trouble; they are a one-line count under project hygiene ("2 checks unreliable").
Tier assignment is Go's, per doc 10 finding 3.

## 11. Go work items and build order

Each slice lands alone. "Needs" names the architecture stage in 03 section 6; "none" means today's stores.

| Slice | Change | Tests, red first | Owner sees | Needs |
|---|---|---|---|---|
| V0 Honest batteries | record prereg sha256 on first unit; `--pin-binary` copies and hashes the binary for long runs; receipts and records stamp binary version and commit | edit the prereg after start: finding raised; swap the installed binary mid-run: pinned run unaffected | nothing yet | none (03 stage 0) |
| V1 Receipts say what was proven | the `verification` record and vocabulary (1.2), written by every existing path from what it already knows (`runner: in_place`, no base arm = at best "passed without a baseline"); `legacy_basis` projection; Receipts and Debrief wording; `reason = verified` displayed as "verify command passed" | table test per 1.2 row and per losing case; the 503-receipt fixture classes yield 0 `verified`; vocab fixture both sides | "verified" disappears from old runs; each run says what was and was not checked | none |
| V2 Runs tied to Missions | `COMMANDEM_RUN_ID` for children; launch surfaces require a Mission or an explicit "no Mission"; the `default` gate fallback never grades; `roadmap --status done` from an agent run records actor `agent` | unattended child cannot write owner facts; no marker yields `unknown`, never `owner`; unlinked receipts counted, never dropped | runs appear under their Mission; "Not linked" count shrinks | actor record needs 03 stage 4; the rest none |
| V3 One verifier | section 9 corpus, then `I/verifier` extracted from `operationintegrate` and `chatchecks`; both become callers | corpus red against an accept-all stub; goldens prove op and chat outcomes unchanged except the artifact rule | nothing (behaviour-preserving), plus `docs/verifier-escape-rate.md` | none |
| V4 Fails-first everywhere | approve, runner, autopilot, fan-outs, Squadrons call `Verify` at the end; base arm at launch; in-loop check kept as feedback; protected overlay | e2e per path with a fake engine: no-op run + generic gate = `not_discriminating`, never `verified`; tampered test earns nothing; infra failure = `could_not_run` | launch card warns or refuses (decision 1) before spending; finished runs read fails-first outcomes | none |
| V5 Check authoring | `gate prove-red`, `gate accept`, `check-draft` run kind, approval screen; `provenance.reviewed` no longer trusted alone | a check green on trunk cannot be accepted; an edit voids acceptance; agent cannot accept | "Draft a check", "Review check" | acceptance record: stage 4 for full actor basis; lands before it as self-declared with basis shown |
| V6 Accuracy test | section 7: corpus, free arms, sample, owner go, full | controls 1 to 5 are the red-first tests | a verdict table and a ship / do-not-ship line | none; uses V0 and V3 |
| V7 Grades in Plan | `done_basis`, overrides, G8 rollup; owner Accept with reason | precedence table test; accept over a failing check requires a reason | every Done carries its basis | 03 stage 4 for owner events |
| V8 Re-verification | footprint, due set, `verify --due`, confirm-on-red, `mission_check` signal | fixture: later commit breaks a verified Mission: Trouble row, status untouched; flaky stays out of Trouble | Bridge shows broken done work | none for the sweep; stage 4 to keep history |
| V9 Judging on Missions | view builder with file context; per-claim output; location check; `--mission`; Issues; grade only if V6 allows | planted-defect fixture with a fake judge; a finding at a non-existent line is dropped; evaluator `Pass` no longer sets a verdict | "Second opinion" with a measured accuracy line | V6 result |
| V10 Experiments | criterion verdicts and phase gate on the same records | full phase refused with an undecided sample criterion | `experiment --show` prints observed beside declared | stage 4; cross-study queries stage 5 |
| V11 Adopt the journal | `verifications.jsonl` read as journal segments; index rows | round-trip, no loss | nothing | stages 4 and 5 |

Order: V0, V1, V2 (no-journal part), V3, V4 first. V6's free arms start as soon as V3 exists; its judge arms
need only the corpus and can start earlier. V5 follows V4. V7 to V11 follow the journal.

## 12. Owner decisions (six)

1. A check that does not discriminate (it already passes on the unchanged project).
   - Refuse unattended runs, warn on watched ones (recommended): nobody is there to notice in an unattended
     run; in a watched chat you can decide. The result can never read "verified" either way.
   - Refuse every run until the check is fixed or removed: strictest; stops work on Missions whose check has
     gone stale.
   - Warn only: nothing is refused; the run finishes "check does not discriminate". Spends on runs whose check
     can prove nothing.
2. Free local judges.
   - Off until the accuracy test's local arm passes (recommended): the one measurement on record has a local
     judge catching 10 of 78; an automatic note that is usually "fine" teaches you to ignore it.
   - Run automatically on runs with no check, shown as an unrated note: free, but noisy and unmeasured.
   - Never: local models are not used for review at all.
3. Who may write or change a check.
   - An agent drafts, you accept each revision after seeing it fail on the unchanged project (recommended):
     the only way 386 open Missions get checks; your acceptance is the control.
   - Only you write checks: strongest; in practice most Missions stay unchecked.
   - Agents write and change checks freely (today): a check proves only that an agent agreed with itself.
4. Does "Accept" need a reason.
   - Only when accepting over a failing or non-discriminating check, or with open judge findings
     (recommended): no friction on the normal path, a record where you overrode evidence.
   - Always: a full record; one more field on every acceptance.
   - Never: fastest; an override looks the same as a plain acceptance.
5. Which word wins when both exist: your acceptance or the judges' review.
   - Yours (recommended): you are accountable and you saw their findings; the judges have a measured miss.
   - The judges': treats a panel as stronger than one reader. The architecture review leans this way.
   - Neither: show both, no ranking; longer labels everywhere.
6. The accuracy test's spend.
   - Sample now from the expiring credits (cap $20); full run only after you see its verdicts (recommended).
   - Pre-approve sample and the cheapest full design (cap $110) so the expiring credits are used if every
     control passes: saves a round trip, at the risk of spending on a design the sample has not cleared.
   - Verifier arms only, no paid judging yet: $0; judging ships later or not at all.

## 13. Threats to validity, assumptions, and what was not verified

Assumptions.
- A1: the event record is 02's journal (envelope, per-machine segments, Commandem-only writers for check and
  verdict events). If it changes, section 4's record still stands; only the wrapper changes.
- A2: writing `verifications.jsonl` in the envelope shape now lets the journal adopt it without conversion.
  Not confirmed with 02's or 03's authors.
- A3: a Crew member's file-changing turn is an AgentRun. Not found in code.
- A4: owner identity is best effort (same-user processes; a PTY is forgeable). "Accepted by you" is as strong
  as its recorded basis. "Verified by check" does not depend on identity, except through check acceptance,
  which is why acceptance is bound to a revision and a red-proof run rather than to a flag in a file.

Not verified.
- `/tmp/architecture/01-current-state.md` never appeared. 02 and 03 were read; 03 only in the sections on
  storage choice, experiments and staging.
- No build, test or paid call. Every verifier behaviour in sections 2, 5 and 9 is DESIGN. The Wilson and
  cost figures are arithmetic and estimates.
- Why 21 of 23 gates read `stale`. Which commits turned each gate green (the H class depends on it).
- Whether the two 2026-09-05 no-op branches still exist.
- `I/verifyguard/honeypot.go`, `I/webverify`, `I/swarmmerge`, `C/evidence.go`, `C/replay.go`,
  `I/experiment` beyond `lifecycle.go:25-82`, and the launch preview's `done_means` code were not read.
- Check duration at scale, so the re-verification budget and the "1 to 3 hours" corpus figure are guesses.
- Outpost and Managed rows: no real node or hosted session exists here to test against.
- The `ant` CLI, current API prices, the Batch discount and how expiring credits are charged.
- That the sandbox profile used for plugins is suitable for arbitrary check commands (builds may need more
  than "no network").
- 02 states only `operationintegrate` implements fails-first and that no judge corpus exists; F5 and F8 here
  correct both, and neither correction was sent to that review.

Threats.
- Fails-first proves the check distinguishes base from work. It does not prove the check is the right check.
  An agent-drafted check accepted without reading is a rubber stamp; the approval screen is the only defence.
- The protected overlay can reject honest work that legitimately must change an existing test. The
  `MutationPolicy` escape must be visible at acceptance or C3 will fail in the field.
- Everything is same-user. A hostile agent can edit records, evidence and the binary. This design defeats
  confused and opportunistic agents, not that one.
- Re-verification makes old Missions able to go red for reasons unrelated to them (a toolchain bump). Confirm
  runs and the `could_not_run` class reduce this; they do not remove it.
