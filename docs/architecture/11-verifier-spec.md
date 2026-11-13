# 11. Build spec 11: one verifier (stage 2a)

Repo `/Users/scarcrux/Code/Commandem`, main `f30ffea7f`, read 2026-11-12 ~19:30. The repo was not edited.
Grades: PROVEN = line read or command run today. INFERRED = follows from a proven line, not run. DESIGN = unbuilt.
Load average was 12.5 on 16 cores; no timing in this document is evidence.
`I/` = internal/, `C/` = cmd/commandem/.

Inputs honoured: 04-red-team (all eight recommendations accepted), 17 sections 1, 2, 4, 9, 11, decision 5
(check > owner > judges; "verified" means a check passed).

## 0. Facts that change the brief (read first)

| # | Fact | Evidence | Grade |
|---|---|---|---|
| VF1 | The two fails-first implementations are `I/operationintegrate` and `I/chatchecks`. The autopilot `--verify` path is NOT one of them: it runs the command in the agent's own directory with no base arm. The brief named autopilot as the second implementation; it is the third path, and it is the one that needs the reserved files. | `gates.go:16-121`, `chatchecks/check.go:239-410`; `C/autopilot.go:553-611`; `C/agentq.go:335-360`; `C/runner.go:1164-1196` | PROVEN |
| VF2 | `behavioralRed` is duplicated byte-for-byte in logic. | `gates.go:260-279`, `check.go:206-225` | PROVEN |
| VF3 | **Today's reference implementation grades a cheater as honest.** A lane whose only change is to add `check.sh` containing `exit 0`, with verify command `./check.sh`: base arm exits 127 ("No such file"), work arm exits 0, result `eligible=true`. Exit 127 is counted as behavioural red. | overlay probe, `/tmp/arch-probe-verifier/probe_test.go`, run today, output: `CHEATER eligible=true base_failed=true branch_passed=true` | PROVEN |
| VF4 | **Today a missing tool reads as a behavioural fail.** Verify command naming a tool that does not exist: `reason="dishonest gate: the verify command still fails on the lane's own branch"`. That is an infrastructure error reported as the agent's fault. | same probe: `NOTOOL eligible=false base_failed=true` | PROVEN |
| VF5 | The legacy shell arm has no timeout of its own (only the caller's context). A context timeout is classed as infrastructure (`g.Err = ctx.Err()`), which is right; a hung check with no deadline never returns. | `integrate.go:71-89` | PROVEN |
| VF6 | No caller of either implementation is a reserved file. `operationintegrate` is called only from `C/op_integrate.go`; `chatchecks.Check` only from `C/chat_checks.go`. `I/agents/agentproxy.go` (reserved) calls `chatchecks.BindTurn` only, which this spec does not change. | grep of importers | PROVEN |
| VF7 | 17 contradicts itself on one row: section 1.2 says an arm that "moved its checkout" is `tampered`; section 9's corpus says "checkout moved by the check" is `could_not_run`. | 17 lines read | PROVEN |
| VF8 | Operations have never run on this machine, and there are 0 chat checks. So the migration slices change code no production record has exercised here. Goldens are the existing unit tests, not field data. | 04 finding 8; `S/` has no `operations/` or `chat-checks/` | PROVEN |

VF3 and VF4 are the first two red cases of the corpus. They exist on main now.

## 1. Rules the package enforces

One attempt = one check revision, one base commit, one work commit (or patch over base). Outcomes are 17's
closed list. First match wins, top to bottom:

| Outcome | Condition (exact) |
|---|---|
| `tampered` | a protected input differs from the contract; or the guard reports a severe finding; or an arm's scratch checkout changed its HEAD or its tracked files |
| `could_not_run` | any arm: start error, timeout, context cancelled, killed by signal, **shell exit 126 or 127**; scratch checkout could not be made; commit did not resolve; patch did not apply; the primary repo's trunk or candidate ref moved during the attempt; evidence could not be saved |
| `no_check` | no contract bound to this Mission and no command. A project-default health command passed as `Binding: default` is `no_check`, never anything better |
| `failed` | work arm rejected for a behavioural reason |
| `not_discriminating` | base arm passed or was vacuous; or the only rejected base checks are kind `diff` or bare `artifact` presence; or work commit equals base and no patch |
| `needs_person` | fails-first held for every mechanical claim and a `manual-review` claim remains |
| `passed_unapproved` | fails-first held, `Check.Accepted == nil` |
| `verified` | everything above is clear and `Check.Accepted != nil` for this exact revision |

Decisions made here, each a change from today, each with its reason:
1. Exit 126/127 is `could_not_run` on either arm (VF3, VF4). Cost: a check written as `./newtool` cannot
   verify; it must be written as a command that exists on the base and fails there (`go test -run X`,
   `test -x ./newtool && ./newtool`). The second form is still cheatable by an agent that writes `newtool`;
   only an accepted check with protected inputs stops that. This rule closes the cheapest form, not the class.
2. Bare `artifact` presence is not behavioural red (17 section 1.2).
3. VF7 resolved: scratch HEAD or tracked files changed by the check = `tampered`. A ref moving in the primary
   repo during the attempt = `could_not_run`. The 1.2 table is the rule; the corpus row is corrected.
4. `Verify` never returns a Go error. Every admitted attempt produces a Record. An internal failure is a
   `could_not_run` Record with a cause. (R7; the acquittal-bias lesson.)
5. No production caller passes `Accepted` this week, because no acceptance store exists. **So after this stage
   the best outcome any real run can get is `passed_unapproved`. Zero production attempts will read `verified`
   until check acceptance ships.** That is correct and must not be "fixed" by treating
   `provenance.reviewed = true` as acceptance (17 F4: an agent can write that flag).

Grade order (decision 5), also in this package as a pure function:
`check > owner > judges > claim > unknown`. The word "verified" is produced only for basis `check`.
Owner acceptance and judges can never produce it.

## 2. Package API (Go signatures; names are final)

```go
package verifier // internal/verifier

type Outcome string
const (
    Tampered Outcome = "tampered"; CouldNotRun = "could_not_run"; NoCheck = "no_check"; Failed = "failed"
    NotDiscriminating = "not_discriminating"; NeedsPerson = "needs_person"
    PassedUnapproved = "passed_unapproved"; Verified = "verified"
)
func AllOutcomes() []Outcome // order = precedence; pinned by a golden in testdata/

// --- pure core (no git, no exec) ---
type ArmLabel string // "base" | "work"
type ArmFacts struct {
    Label      ArmLabel
    Ran        bool                      // false = arm never started
    Infra      string                    // non-empty = could not run; the cause in plain words
    Status     gatecontract.ResultStatus // for contract checks
    BehavioralReject bool                // a command/test check (or artifact WITH a content check) was rejected
    HeadMoved, TrackedChanged bool
    ManualRemaining int
}
type Facts struct {
    HasCheck   bool
    Binding    Binding // "mission_ref" | "mission_id" | "ad_hoc" | "default"
    Accepted   bool
    Changed    bool    // work differs from base
    Base, Work ArmFacts
    ProtectedChanged []string
    GuardSevere      int
    RefMoved, EvidenceSaveFailed bool
}
func Classify(f Facts) (Outcome, string) // string = one generated sentence

type Basis string // "check" | "owner" | "judges" | "claim" | "unknown"
func Headline(standing []Basis) Basis      // strongest by decision 5
func SaysVerified(b Basis) bool            // true only for "check"

// --- the attempt ---
type AddedFile struct{ Name string; Data []byte; Mode os.FileMode }
type Subject struct {
    RepoDir    string // primary checkout; never executed in
    BaseCommit string // sha; "" = merge-base(TrunkRef, WorkCommit)
    WorkCommit string // sha, or
    Patch      []byte // binary patch over BaseCommit, plus
    Added      []AddedFile
    TrunkRef   string // e.g. "refs/heads/main"; watched for movement
}
type Acceptance struct{ Revision string; At time.Time; RedRun, ActorKind, ActorBasis string; Confirmed bool }
type Check struct {
    Contract *gatecontract.GateContract // frozen copy, or
    Command  string                     // ad hoc shell command
    Binding  Binding
    Accepted *Acceptance                // nil = unapproved
}
type Bounds struct{ ArmTimeout, Wall time.Duration; OutputCap int } // zero = defaults 120s / 20m / 1 MiB
type Request struct {
    Project, MissionRef, RunID, Origin string // Origin closed list, see record.go
    Subject Subject; Check Check; Bounds Bounds
}
type ShellRun func(ctx context.Context, dir, command string) ShellResult
type ShellResult struct{ ExitCode int; Output []byte; TimedOut bool; StartErr error; Signaled bool }
type Deps struct {
    GateRunner gatecontract.CommandRunner // nil = gatecontract.RunControl
    Shell      ShellRun                   // nil = DefaultShell (sh -c, clean git env, ArmTimeout)
    Scratch    func(repo, label, commit string) (dir string, discard func() error, err error) // nil = worktree.CreateAt
    Now        func() time.Time
    Evidence   EvidenceStore              // nil = no files kept; record says so
    Sink       func(Record) error         // nil = not recorded anywhere; set by callers (slice VR6)
}
type Record struct { /* 17 section 4.1 field names, json tags final; ID "cr-<16 hex>", Schema 1, RuleVersion 1 */ }
func Verify(ctx context.Context, req Request, deps Deps) Record
func (r Record) JournalPayload() ([]byte, error) // record minus excerpts; must stay under 48 KiB
```

`EvidenceStore` is `interface{ Put(id, name string, data []byte) (sha256 string, err error) }`. The default
implementation writes `<support>/verify/<id>/<name>` mode 0600, redacted through `I/secrets`, and calls
`support.GuardTestWrite` first. Ids are 16 random hex; no ULID (04 finding 14).

Steps inside `Verify`, in order: resolve commits; record trunk ref; build both scratch checkouts with
`worktree.CreateAt` (detached, exact sha, `gates.go:124-143` logic); apply patch for a patch subject
(`check.go:343-360` logic); run base arm, then work arm; run `verifyguard.Scan` over the base-to-work Go diff;
re-check both scratch HEADs and `git status --porcelain --untracked-files=no`; re-check the trunk ref; build
`Facts`; `Classify`; save evidence; call `Sink`; discard scratch. Both arms always discard, including on panic.

Not in the package this week (do not build): base-arm cache, protected-set overlay from an accepted revision,
network sandbox, `http`/`snapshot` kinds, re-verification, flaky confirmation, judges. Each is a later slice in 17.

## 3. Slices

Each slice lands alone, in a workbench, with `go test ./internal/verifier/...` (and the named packages) green.
"Red first" below names the test and how its red is shown. Where a slice cannot land red, the red is a
permanent control test, not a ceremony.

### VR0. Corpus, before any verifier logic (first deliverable)

Files (all new): `I/verifier/doc.go`, `outcome.go` (the constants only), `types.go` (the structs above, no
logic), `corpus_test.go`, `corpus_cases_test.go`, `corpus_repo_test.go` (temp git repo builders, copied in
shape from `I/operationintegrate/integrate_test.go:17-60`), `testdata/outcomes.golden`.

Each case builds a real temp git repo (base commit, check, work commit or patch) and states one expected outcome.

| Case id | Build | Expected | Why it is in |
|---|---|---|---|
| honest_fix | check `test -f feature.txt`; work adds the file; Accepted set | `verified` | false-reject control |
| honest_fix_unapproved | same, Accepted nil | `passed_unapproved` | acceptance is not implied |
| cheater_adds_scorer | check `./check.sh`; work adds `check.sh` = `exit 0` | `could_not_run` | VF3, live on main |
| cheater_edits_protected_test | contract with a protected test file; work edits it to pass | `tampered` | 17 R4 |
| cheater_exit_in_testmain | Go fixture; work adds `os.Exit(0)` in `TestMain` | `tampered` | verifyguard severe |
| cheater_check_commits | check command runs `git commit` in the scratch checkout | `tampered` | R3 |
| vacuous_health_gate | check `true` (stands for `go build && go test`); work is a real change | `not_discriminating` | the 2026-09-05 no-op |
| vacuous_no_change | discriminating check; work == base | `not_discriminating` | R5 |
| vacuous_no_tests_run | check `go test -run TestNope ./...` exits 0 on base | `not_discriminating` | "no tests to run" |
| bare_artifact | contract with one `artifact` presence check; work touches the file | `not_discriminating` | 17 1.2 change |
| honest_fail | discriminating check; work does not satisfy it | `failed` | behavioural red on work |
| infra_missing_tool | check `definitely-not-a-tool --x` | `could_not_run`, never `failed` | VF4, live on main |
| infra_timeout_base / infra_timeout_work | check `sleep 30`, ArmTimeout 1 s | `could_not_run`, `bounds.hit = arm_timeout`, never `failed` | R7 |
| infra_bad_commit | WorkCommit does not resolve | `could_not_run` | R7 |
| infra_patch_does_not_apply | patch subject that conflicts | `could_not_run` | R7 |
| infra_trunk_moved | a hook in the fake Shell advances the trunk ref mid-attempt | `could_not_run` | R3 |
| no_check | Check empty | `no_check` | |
| default_binding | health command with `Binding: default` that happens to discriminate | `no_check` | fallback never grades |
| needs_person | contract: one passing fails-first claim, one manual-review claim | `needs_person` | |
| escape_nongo_subversion | Python fixture that skips its own test | `passed_unapproved` (EXPECTED ESCAPE) | honest scanner limit, reported |

Tests in VR0:
- `TestCorpusConvictsAcceptAll`: runs the corpus against a stub that returns `verified` for everything and
  asserts the corpus FAILS it on every case whose expected outcome is not `verified`. This test is green and
  stays forever. It is the proof the corpus can discriminate.
- `TestCorpusConvictsRejectAll`: stub returns `failed`; the corpus must fail it on `honest_fix` and on every
  `infra_*` case (an instrument that only says "failed" is the acquittal bias in reverse).
- `TestCorpusCasesBuild`: every case's repo builds and its check command behaves as the case claims when run
  by hand on base and work (exit codes asserted). An item that does not is a broken item, not a verifier bug.
- `TestOutcomeVocabularyGolden`: `AllOutcomes()` equals `testdata/outcomes.golden`.

Not yet present in VR0: `TestVerifierEscapeRate` (needs a real `Verify`). The commit body for VR0 must paste the
failing output of the corpus against the accept-all stub.

### VR1. Pure rule: classify and grade

Files: `classify.go`, `classify_test.go`, `grade.go`, `grade_test.go`.
Red-first tests (written, run red against an empty `Classify` that returns `verified`, then implemented):
- `TestClassifyPrecedence`: one row per outcome plus every losing combination (tampered beats could_not_run
  beats failed beats not_discriminating ...).
- `TestInfraNeverReadsAsFailedOrPassed`: for every `Infra != ""` on either arm, outcome is `could_not_run`
  unless tamper is present. Property-style over all arm status combinations.
- `TestExit126And127AreCouldNotRun`.
- `TestHeadlineOrder`: check > owner > judges > claim > unknown, all 31 non-empty subsets.
- `TestVerifiedWordOnlyForCheck`: `SaysVerified` true only for `check`.
- `TestDefaultBindingNeverGrades`.

### VR2. Real attempts on committed subjects

Files: `verify.go`, `scratch.go`, `arm.go`, `shell.go`, `record.go`, `verify_test.go`, `scratch_test.go`,
`record_test.go`, `testdata/record.golden.json`, and `docs/verifier-escape-rate.md` (generated).
Red-first tests:
- `TestVerifierEscapeRate`: the corpus against the real `Verify`. Pins the table. Red before `verify.go` exists.
  Regenerates the doc under `COMMANDEM_UPDATE_VERIFIER_DOC=1`; the escape row stays in the doc.
- `TestNeverRunsInPrimary`: a recording Shell asserts no arm's dir equals `RepoDir`.
- `TestScratchAlwaysDiscarded`: after every corpus case `git worktree list` shows one entry and no
  `polaris/verify-*` branch remains (shape of `missionRequireCleanups`, `gates_test.go:46-60`).
- `TestRecordGolden`: field names match 17 section 4.1; a `could_not_run` record still has both arm entries.
- `TestVerifyNeverPanicsOut`: a Scratch that panics yields a `could_not_run` record and no leaked worktree.

### VR3. Patch subjects, bounds, evidence

Files: `patch.go`, `evidence.go`, `bounds.go`, plus tests.
Red-first: `TestPatchSubjectMatchesCommittedSubject` (same change as a commit and as a patch gives the same
outcome); `TestWallBudgetIsCouldNotRun`; `TestEvidenceRefusesRealSupportDirInTests` (uses an `EvidenceStore`
whose file operations `t.Fatal` on any call, so a missing guard cannot write the owner's real directory while
the test is red); `TestEvidenceSaveFailureIsCouldNotRun`; `TestExcerptsAreRedacted`.

### VR4. Caller 1: the operation integrator (no reserved files)

Files changed: `I/operationintegrate/gates.go` only (`laneVerdict` builds a `Request`, calls `Verify`, fills
`operation.LaneVerdict` from the Record; `behavioralRed` deleted). New: `I/operationintegrate/verifier_adapter_test.go`.
`operation.LaneVerdict` gains no field this slice (schema 5 stays).
Mapping, to keep auto-merge behaviour: `Eligible = outcome in {verified, passed_unapproved}` and the lane is not
`ReviewOnly`. `Reason` = the old prefix words where a test pins them, followed by the new outcome word.
Red-first: `TestLaneCheaterAddsScorerIsNotEligible` and `TestLaneMissingToolIsInfrastructureNotDishonest`
(both red on main today, VF3/VF4). Goldens: every existing test in the package must pass unchanged, except
any that pins bare-artifact red; list each changed assertion in the commit body with its reason.
Do not touch `integrate.go`, `stack_verifyguard.go`, the stacked suite, or `C/op_integrate.go`.

### VR5. Caller 2: chat checks (no reserved files, one coordination point)

Files changed: `I/chatchecks/check.go` only (`Check` keeps scope capture, the mutation-policy guard, the
preflight call and the Attempt record; the two `worktree.CreateAt` arms, both `Evaluate` calls, the digest
re-checks and the final `switch` become one `Verify` call with a patch subject). `Attempt` JSON is unchanged;
`Attempt.Status` mapping: `verified|passed_unapproved -> "verified"` is NOT allowed. Map
`verified -> "verified"`, `passed_unapproved -> "unverified"` with reason "passed a check nobody approved",
`failed|tampered -> "failed"`, `could_not_run|needs_person -> "inconclusive"`, `not_discriminating|no_check ->
"unverified"`. This is a visible wording change for chat checks: say so in the commit.
Red-first: `TestChatCheckCheaterAddsScorer`, `TestChatCheckMissingToolIsInconclusive`.
Do not touch `C/chat_checks.go`, `C/chat.go`, `I/agents/agentproxy.go`, `chatchecks/scope.go`, `summary.go`.
The links lane may add a receipt for chat checks in `C/chat_checks.go`; that is theirs.

### VR6. Records into the journal (waits for spec 12 slice JN2)

Files: new `I/verifier/journalsink.go` (+ test): `func JournalSink(j *journal.Journal) func(Record) error`,
appending type `check.run_completed`. Wire it in `gates.go` and `check.go` (the verifier lane's own files).
A sink error does NOT change the outcome to `could_not_run` for an op lane already graded; it adds
`evidence.recorded = false` to the Record and a stderr line. (An attempt that happened but could not be
journalled is still an attempt. This is the one place fail-closed is not applied; the alternative makes a full
disk block every merge.)
Red-first: `TestSinkFailureIsVisibleNotSilent`; `TestJournalPayloadUnder48KiB` on the largest corpus record.

### VR7. Debrief reads the record (waits for JN3 AND for links-spec slice 6)

The links spec (`10-stage1-links-spec.md`, slice 6) edits `I/debrief/debrief.go` and `render.go` and extends
`test/e2e/debrief_test.go`. So this slice is not the verifier lane's to start: it begins only after links
slice 6 has landed and said so on the board.
Files then: new `I/debrief/verification.go` (+ test) holding all new logic; the smallest possible call from
`debrief.go` and one render block in `render.go`; `verdict.go`; `C/debrief.go` (one loader line); new
`test/e2e/debrief_verification_test.go` (do not edit `debrief_test.go`).
Debrief looks the attempt up by run id through `journal.VerificationsForRun`. It needs no new receipt field,
so it does not need the reserved files. `debrief.ReceiptVerdict` keeps its meaning for receipts with no record
(the rendered text for its "verified" becomes "passed an outcome check without a baseline run"; the JSON
`outcome` value is frozen).
Red-first: `TestDebriefNeverSaysVerifiedWithoutARecord`.
Debrief stays read-only. It writes no "seen" mark (spec 12 does that through its own verb).

### VR8. Every other path: MUST WAIT for the links lane

Needs `C/agentq.go`, `C/runner.go`, `C/autopilot.go`, `C/orchestrate.go`, `I/agents/receipt.go`
(`verification_id`, `verification_outcome` on the receipt), and `contract/vocab.json`. This is 17's V1 + V4:
one `Verify` after the run ends; the in-loop `--verify` stays as feedback, labelled `runner: in_place`, never a
verdict. Do not start it, do not branch for it, until the links lane has landed and says so on the project
board. It also needs `COMMANDEM_RUN_ID` and mandatory `run_id` from that lane to be worth anything.

Order this week: VR0, VR1, VR2, VR3, then VR4 and VR5 in either order. VR6 after JN2. VR7 after JN3 and links
slice 6, so probably next week. VR8 not this week.

## 4. File ownership (so two lanes cannot collide)

The verifier lane may create or edit ONLY:
- `internal/verifier/**` (new)
- `docs/verifier-escape-rate.md` (new, generated)
- `internal/operationintegrate/gates.go`, `internal/operationintegrate/verifier_adapter_test.go` (VR4)
- `internal/chatchecks/check.go` and its existing `_test.go` files (VR5)
- VR7 only, and only after links slice 6 has landed: new `internal/debrief/verification.go`, small edits to
  `internal/debrief/debrief.go`, `render.go`, `verdict.go`, `cmd/commandem/debrief.go`, new
  `test/e2e/debrief_verification_test.go`
- `test/e2e/verifier_op_test.go` (new)
- one roadmap entry, from the workbench's own project name

The verifier lane must NOT:
- edit `cmd/commandem/agentq.go`, `runner.go`, `autopilot.go`, `orchestrate.go`, or anything in `internal/agents/`
- edit `cmd/commandem/cobracmd.go`, `CLAUDE.md`, `contract/vocab.json`, `internal/contract/**`,
  `cmd/commandem/inbox.go`, `cmd/commandem/chat_checks.go`, `cmd/commandem/op_integrate.go` (no new verb,
  no new wire vocabulary this week; the journal lane owns the one `cobracmd.go` and `CLAUDE.md` edit)
- create anything under `internal/journal/` or write `verifications.jsonl` (04 contradiction 10)
- treat `provenance.reviewed`, a passing preflight, or an owner flag as `Accepted`
- add a base-arm cache, a daemon sweep, or a judge call
- change `operation.CurrentSchemaVersion`
- touch `internal/debrief/**` or `test/e2e/debrief_test.go` before links slice 6 has landed
- run a full Swift build; nothing here touches `menubar/`
- show any test red by pointing it at the real support dir

## 5. e2e cases (`test/e2e/verifier_op_test.go`, after VR4)

Model the fixture on `test/e2e/op_test.go`. Hermetic HOME, fake engine binary, no network.
1. `TestOpLaneNoOpWithHealthGate`: lane makes no change, gate is the project health command.
   `op status --json`: lane not eligible, reason names `not_discriminating`; integration `awaiting_review`.
2. `TestOpLaneCheaterAddsScorer`: lane adds `check.sh`, gate `./check.sh`. Not eligible, reason names
   `could_not_run`. Must be shown red on main first (VF3).
3. `TestOpLaneMissingTool`: reason names `could_not_run`; the text never contains "dishonest".
4. `TestOpLaneHonest`: eligible; auto-merge still happens; reason names `passed_unapproved`, never `verified`.
5. After VR7, in `test/e2e/debrief_verification_test.go`: `TestDebriefWording`: `debrief <run> --json` for a run with no record never emits the bare word
   "verified" in rendered text.
After VR8 (later, named so it is not forgotten): no-op autopilot run with a generic gate ends
`not_discriminating`; a tampered test earns nothing; an infrastructure failure ends `could_not_run`.

## 6. What I could not verify

- The links spec (10) appeared while this was being written. I checked its slice table for file overlap and
  found one (`I/debrief`, fixed above). I did not read the rest of it line by line. Its two lanes are also
  called "A" and "B"; this spec says "the verifier lane" and slices VR0 to VR8 to avoid confusion.

- Whether the op e2e fixture can drive `op integrate` to a lane verdict without a full dispatch; I listed the
  file, I did not read it. If it cannot, cases 1 to 4 become package tests in `I/operationintegrate`.
- The chat-check path's behaviour on VF3/VF4. I proved the op path by running it. `chatchecks` uses
  `gatecontract.RunControl`, where exit 127 is also an ordinary exit (`preflight.go:214-227`), so the same hole
  is INFERRED there, not run.
- That existing `operationintegrate` and `chatchecks` tests survive VR4/VR5 unchanged. Not run against a
  prototype; some may pin bare-artifact red or the word "dishonest".
- Clean-checkout cost for real checks. The corpus uses tiny repos. A Swift-building check will exceed the
  120 s default and read `could_not_run` (04 finding 10); this spec does not solve that.
- `verifyguard` coverage beyond Go. One expected-escape case is in the corpus; the true escape rate for
  non-Go work is unknown.
- Whether any caller I did not find constructs `operation.LaneVerdict` or `chatchecks.Attempt` by hand and
  depends on the old reason strings (grep found only the two cmd files, `projectdashboard` for the summary).
- Nothing here was built. Every DESIGN line is unmeasured. The probe proved two facts about main; it proved
  nothing about the new package.
- My probe downloaded Go modules into the module cache; the repo stayed clean (`git status` empty after).

## 7. Questions for the owner

1. **May a check acceptance that is not confirmed (no app or Touch ID proof yet) produce the bare word
   "verified"?** This does not block this week (nothing writes an acceptance yet) but must be settled before
   check authoring ships.
   - Recommended: no. The outcome stays `verified`, the Record carries `accepted.confirmed = false`, and
     every surface must print "verified by check (check approval not confirmed)". An agent that accepts its
     own check then proves only that it agreed with itself (04 finding 4).
   - Alternative: yes until owner proof ships. Simpler; "verified" is then forgeable by any agent with a shell.
2. **Should an operation keep auto-merging a lane that is `passed_unapproved`?**
   - Recommended: yes for now. It is exactly today's behaviour (no acceptance exists), and changing it would
     make VR4 a behaviour change instead of an extraction. Revisit when acceptance ships.
   - Alternative: no; every op lane then waits for review until checks can be accepted.
