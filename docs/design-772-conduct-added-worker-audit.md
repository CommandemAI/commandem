---
mission_id: m-7aaf3a41
---

# Mission 772: conduct added-worker reporting audit

## Trigger and evidence

The owner requested review and safe integration of the committed A6 unit
`6c748a18c891cd75342886d524b6a4a37d6218c1`. The original commit is not
eligible for unchanged integration: its author email is not a GitHub noreply
address, its subject is not a Conventional Commit, and it has no Mission
footer. Preserve the original branch and import only its two source files into
an isolated workbench for a fresh coherent commit after actual validation.

Source review at accepted main `a07171a3fbaf8714ec9e430c48300ca38388b780`
found the original `conductOutcomes` loops only over the initial plan, while
the scheduler appends live-added workers to results after the original slots.
`runAcrossProjects` stamps added results with project, task and registry working
directory. Therefore the completion and cost totals can include work that the
outcome list omits. This is source evidence, not a reproduced runtime verdict.

The candidate expands outcomes to the greater of plan/result lengths, retains
initial-plan project/task authority for original slots, and uses each appended
result's own metadata. Its human branch row uses the appended result's working
directory. Source review found no concrete new runtime, compatibility, privacy,
or fixture blocker. This confidence is limited to the two-file static review.

## Ownership and scope

This bounded audit belongs to existing Mission 772, stable ID `m-7aaf3a41`.
The canonical Swarms design remains `docs/design-swarms-workspace.md`; this
supplement describes only the added-worker conduct unit. Add one pending task
for this unit, preserve every existing Mission/task, and leave broad workspace,
Swift, web/MCP, templates and merge objectives open.

Allowed production change: `cmd/commandem/conduct.go`, exact candidate bytes.
Allowed new test: `cmd/commandem/swarm_added_worker_test.go`, exact candidate
bytes. This design and the selected new pending Mission task are the remaining
owned paths. Do not modify scheduler/core, provider, registrar, Swift or peer
workbench files. No provider/network invocation or owner state is authorized.
The fixture re-enters its own test binary as a fake Claude process, uses private
support/HOME and scratch Git repositories, and writes only synthetic records.

## Preregistered bounded criteria

Criteria are written before source import or any runtime. No runtime is
currently released. Each later phase needs an explicit coordinator resource
release and an immediate holder check; do not automatically retry or scale.
Use the pinned Go toolchain, jobs 2, nice 15, private native HOME, short physical
`/private/var/tmp` TMPDIR, offline module guards and the coordinator driver.
Record exact source hashes, command, logs, receipt, node verdicts and natural
owned process/fixture closure for each invocation.

1. **Baseline discrimination.** Keep the candidate test byte-exact and replace
   only `conduct.go` with byte-exact accepted-main original production. Run
   `TestConductOutcomesIncludeAddedWorkers` plus the two real
   `runAcrossProjects` fixture tests. Qualification requires the outcome test
   to fail because the appended synthetic `added` outcome is absent, with the
   two initial-plus-added results delivered. No compile error, unrelated
   failure, skip, panic or unexecuted case qualifies as this RED. Prediction:
   one failed unit node, four passed fixture nodes, package FAIL, exit 1.
2. **Delivered positive and negative fixture controls.** In both baseline and
   candidate, `TestRunAcrossProjectsPullsAddedWorker/verify_passes` and
   `/verify_rejects` must pass. They must establish the actual added-worker
   fake-process launch, model `opus`, effort `high`, correct private registry
   directory, written verify-gate marker, routing/run stamps, and distinct
   accepted `verified` versus rejected `max-turns` reasons. The original
   worker must have completed with the fake-process sentinel; completion
   count alone is insufficient evidence of treatment delivery.
3. **Stop opposite control.** In both phases,
   `TestRunAcrossProjectsStopPreventsAddedWorker` must pass with the stop
   request recorded, the queued original and new worker still pending, no
   added agent/gate file, and exactly one registered run. This tests refusal
   through the real fixture pipeline rather than a helper-only expectation.
4. **Candidate GREEN.** Restore exact candidate `conduct.go` in a `finally`
   path after baseline, verify the original snapshot and candidate/test
   pins, and run the same tests only after a separate release. Qualification
   requires exactly five PASS nodes, package PASS, exit 0, zero FAIL/SKIP,
   original-plan metadata/notes preserved, missing-result fallback preserved,
   added-only results preserved, and the fixture criteria above delivered.
5. **Isolation and honesty.** Preserve the original branch and unsafe commit
   metadata without publishing or landing it. Logs contain synthetic fixture
   information only. A fresh safe-author Conventional Commit with a Mission
   772 footer may be created only after released gates and normal hooks.
   Any unexpected compile/fixture/delivery/privacy failure stops the sequence;
   retain evidence and restore exact candidate bytes without an automatic retry.
6. **Integration.** Bounded RED/GREEN is partial until full affected package,
   meaningful race, vet/build, normal hooks and immediate normal workbench
   land pass against whole accepted current main. Preserve concurrent roadmap
   task completion by stable IDs. WebDAV 610 has priority for the next full
   release; A6 may not acquire that runtime reservation.

The planned selection is
`^Test(ConductOutcomesIncludeAddedWorkers|RunAcrossProjects(PullsAddedWorker|StopPreventsAddedWorker))$`
in `./cmd/commandem`, with count 1 and JSON output. The standalone process helper
is excluded from the parent selection; the fixture explicitly launches that
helper in child test binaries. Those child helpers are not extra parent nodes.

## Claim limits and current verdict ledger

The unit test exercises outcome folding. The fixture exercises the real
`runAcrossProjects` launch/control plumbing with a fake agent. Neither executes
the public `cmdConduct` human-text handler, its JSON response, nor actual
conductor `Integrate` synthesis. Source routing suggests those consumers share
the changed outcome list, but no handler, presentation, synthesis, provider or
live-agent runtime claim follows from helper/core PASS. Broader runtime coverage
would require separately authored, preregistered, released and graded evidence.

| Criterion | Verdict | Evidence / limit |
| --- | --- | --- |
| 1 baseline discrimination | PENDING | Source-predicted missing added outcome; zero invocation |
| 2 delivered positive/negative fixtures | PENDING | Candidate assertions reviewed; zero invocation |
| 3 stop opposite | PENDING | Candidate assertions reviewed; zero invocation |
| 4 candidate GREEN | PENDING | Frozen preparation only; zero invocation |
| 5 isolation / honest integration | PREPARED | Isolated workbench; original branch preserved; no commit or provider call |
| 6 integration | PENDING | No gates/hooks/land released; WebDAV 610 first priority |

No task is complete. Preserve negative, refused and invalid evidence alongside
qualified outcomes. A future claim must cite actual per-criterion logs and
receipts, not the expected result recorded here.


## Public-Cobra extension: criteria prepared before execution

On 2026-10-14 the root selected the previously private, source-reviewed public
handler discriminator as a bounded extension of this still-pending unit. Its
P1-P7 criteria were written in the private preparation packet before any runtime;
this section records them with the proposed tracked test. No compiled RED/GREEN,
normal WIP adoption, hook, final commit or land is yet claimed for this extension.
Original two-file candidate `6c748a18`, original helper tests and the four-path
pre-extension workbench state remain backed up privately and unchanged.

The additional owned file is `cmd/commandem/swarm_conduct_public_test.go`.
Production scope remains `cmd/commandem/conduct.go`; scheduler, registry,
provider implementation, authorization and spend policies are not changed to
satisfy these fixtures. The bench already has the existing `roleVerb`,
`newRootCmd`, `routeRoleProvider` and role-row APIs needed by this fixture.
Source-only Go formatting does not qualify compilation or any test result.

### Source-linked observation route

`cmdConduct` parses/validates the reviewed `--assign` plan, invokes the real
`runAcrossProjects`, calls `conductOutcomes`, then invokes the real
`conductor.Integrate` and emits public text or JSON. The new fixture calls the
actual Cobra handler through existing `roleVerb`; this qualifies that public
handler path, not a separately built CLI binary or any UI/native session.
It replaces only the existing `routeRoleProvider` test seam with a synthetic
provider spy. No actual model/provider endpoint is resolved. Worker dispatch
continues through production `roleWorkerTurn`/`agents.RunTurnWithAccount` and
the exact executable path set by `COMMANDEM_CLAUDE_BIN`, which points to a freshly
created private wrapper re-entering only `TestConductPublicFakeWorkerProcess`.
The parent verifies the wrapper is a regular executable before invocation.
It must additionally capture wrapper/test-binary pins at the released runtime
boundary. The child restores only the parent's private fixture support root,
records its actual argv/prompt/cwd and writes one synthetic deliverable in its
own fixture worktree. It never invokes a real agent/provider.

`conductor.buildIntegratePrompt` carries project, reason, branch and error,
not task. The fixture therefore observes task delivery separately in the
actual worker subprocess argv. `swarmLaunch.finished` records the real branch
on the worker, providing a setup guard that the human branch-output arm was
reached. `runAcrossProjects` fills `results.WorkingDir` with the registered
repository directory; the public branch row must name that repository, not
the temporary worker cwd. Those two directories are observed separately.

### Additional preregistered criteria

| ID | Required observation / refusal or discriminating control |
| --- | --- |
| P1 public output and actual branch arm | JSON and human execute cases show original plus live-added work; exact project/task and accepted/rejected gate outcome are retained. JSON parses as one object with no progress contamination. Both actual published worker branches must be nonempty before an output omission can qualify; human added-branch row names its registered repository. Missing child/branch, compile/setup or handler failure is INVALID. |
| P2 synthesis request and route | With a complex fixed goal and `--assign`, exactly one synthesis route and one actual Query call are observed, `super -> claude/sonnet` with empty account and maxTokens 600. No decompose call occurs. Actual request text must contain both workers' project/reason/branch evidence; success-shaped stub output alone cannot establish delivery. Missing route/query or a trivial-goal bypass is INVALID. |
| P3 actual task and worker route | Distinct original/added task canaries reach the actual private subprocess prompts. Original sonnet/low and added opus/high are observed in actual argv, plus correctly linked registry/run/swarm records. A future root-released temporary private-overlay omission of added task/route propagation must make the corresponding assertion RED before restore. It calibrates the instrument, not a current production defect; no scheduler treatment is authorized or made here. |
| P4 stop opposite | Original fake process records an added pending worker plus stop request in one real store update. Original finishes, but no added subprocess or gate marker appears, no added run is stamped, and public output/synthesis do not invent added execution. |
| P5 no dispatch from plan/refusal | Public `--assign` without execute returns exact dry-run plan; zero worker/gate/provider-route/Query calls and zero runs/swarms. Execute JSON without yes refuses with clean stdout before any dispatch/provider call. |
| P6 qualified public baseline | A private Go overlay selects byte-exact accepted original `conduct.go`, leaving candidate production/index untouched and all fixture bytes unchanged. Qualifying RED requires delivered two-worker task/route/branch witnesses, then omitted added public JSON/text/synthesis evidence. Go overlay-loader, fixture, missing-branch or provider-routing failure is INVALID. Candidate control must use the identical fixtures after a separate release; no baseline or overlay has run yet. |
| P7 final acceptance and honest scope | Adopt whole accepted current main, run complete affected/race/full CLI/E2E, final normal hooks, coordinator acknowledgement and normal land. Keep original pending task until actual completion; no binary e2e, live-provider, public-UI or whole-Mission acceptance is inferred from public-Cobra fixtures. |

The new selection is
`^TestConductPublic(AddedWorkerOutputsAndSynthesis|PlanAndConfirmationNeverDispatch|StopDoesNotInventAddedExecution)$`.
It contains three parent methods with three output/synthesis and two
plan/refusal subcases, plus the standalone stop case. The fake child is
re-entered explicitly by its wrapper and is not a selected extra parent.
The earlier helper-only five-node selection remains separate; no earlier
helper run or private draft is substituted for this public evidence.

Source and criteria are prepared only. Every P1-P7 runtime verdict remains
PENDING; overlays are private plans, no treatment was applied in this phase,
and the original task `t-62c42295` remains pending. Whole current-main adoption
must wait for a normal WIP/rebase slot because required Go vet/tidy hooks are
not bypassed during another lane's compiler window.

### Current-main fixture binding and bounded execution plan, before compilation

Accepted e190 support test-guard code neutralizes an inherited unchanged support
override if a test later changes HOME. The first source-only public fake child
reset HOME after startup, which could hide its parent's real private swarm.
Before runtime, only the new fixture now retains its already-private inherited
HOME and verifies exact support-root binding. Each worker records actual PID,
executable, HOME and support; parent verifies same-file identity with its own
test binary and exact private roots before grading task/route/output. Original
fixture bytes are retained privately. Original two-file candidate6c748a18 is
unchanged. No production test guard, scheduler, provider or policy is changed.

Released short selection is the three named public methods above (P1-P6),
plus separate existing added-worker helper methods only if the public setup is
valid. Each invocation has a preregistered 180-second own-process-group ceiling,
Go test internal timeout150s, cached pinned Go, jobs2/parallel1/nice15, explicit
child022, fresh private HOME/temp/GOPATH and offline modules, without inherited
credentials/support overrides. No full cmd/E2E/./... or live synthesis call.
Legacy overlay replaces only accepted conduct.go; identical frozen public
fixture and all other candidate APIs remain. Qualifying RED requires actual
both-worker argv/task/route/privatebinary, gate and nonempty branch witnesses
then exact omission in public outputs and synthesis. Compile/setup/helper/
missing-branch failures are INVALID and stop before candidate interpretation.
Candidate restoration must pass identical assertions; plan/no-yes and stop
controls remain opposite outcomes. Source/index/status/HEAD pins checked before
and after each invocation. Normal WIP hooks/rebase preserve pending work and
are not final full acceptance or land.

### First actual public baseline INVALID; next diagnostic criteria

On2026-10-14 normal own WIP hooks passed after a private launcher PATH correction
selected supported Python for tomllib; the initial failed roadmap hook is retained.
Own WIP5a658a0d rebased conflict-free onto wholee190 as clean6aef3661, preserving
original6c two source files and all foreign roadmap tasks/comments. This is
preservation/adoption, not final acceptance or a normal land.

Actual public baseline `a6p-062f2374` compiled and naturally exited1 at
16:23:41.050997Z. Both plan/no-yes leaves and their parent passed. All three
output/synthesis execute leaves lacked the actual original-worker witness; stop
also lacked it. Exactly5 FAIL /3 PASS /0 SKIP resulted. Those explicit INVALID
delivery guards prevent handler code zero from being mistaken for execution.
No candidate control was run, and no output omission or production mechanism
was convicted. Frozen source/status/index/HEAD remained unchanged and own Go
leader82468 was joined/absent; escaped-child completeness remains unknown.

The handler captured stdout/diagnostics but the first fixture did not export
them before its fatal witness assertion. Source trace shows runAcrossProjects
can return per-worker error outcomes without rerr; cmdConduct then synthesizes
and exits0. Pre-provider worktree/record/turn failures therefore need actual
error evidence, not a theory inferred from code0. Next source-only instrument
exports exact synthetic captured stdout/diag, private support/HOME/binary
selection, actual witness filenames and bounded durable run/swarm fields
(including reason/error and binding IDs) before fatal witness checks. It checks
selected Claude executable equals the private wrapper. It adds no production
launch seam, fake authentication, policy or sandbox bypass.

Before any rerun: unchanged original production and identical newly pinned
fixture must yield an interpretable captured reason or actual fake worker
delivery. Missing diagnostics, private binding or executable selection are
INVALID. New observed worker/spawn/setup errors remain INVALID for P6, never
public-output RED; root must separately select an evidence-convicted fixture
correction. The existing three public methods and180s/150s/jobs2/private022
bounds remain unchanged. No compiler or rerun is authorized by this preparation.

### Measured setup refusal and paired private-root restoration criterion

Diagnostic-only `a6d-820115b9` compiled and naturally ended1 at
2026-10-14T16:31:04.491481Z, 3 PASS /5 FAIL /0 SKIP, source unchanged.
Both captured public outcomes and durable run.Err report the exact private
fake child's `INVALID_CHILD_PRIVATE_SUPPORT_BINDING` before any worker witness.
Thus actual child entry occurred, but setup refused. This remains INVALID
for P6; no semantic RED or candidate run is inferred. Leader30185 joined/
absent; complete descendants are not established. Original INVALID is retained.

The named mechanism is cmd/commandem/TestMain: every test executable clears
COMMANDEM_HOME/POLARIS_HOME and replaces HOME, including this fake subprocess.
Retaining the inherited HOME inside the helper was insufficient after TestMain.
Source-only correction in the new fixture saves exact parent private HOME,
support and common test-case root markers. Before restoration the child requires
absolute roots, direct shared parent, containment under private TMPDIR, regular
private directories and no final-path symlinks. Then it restores BOTH private
HOME and support after TestMain, verifies resolved support equals parentprivate
support, and records actual binary/root identities before work. Restoring
support alone would still be neutralized as stale under the test guard; paired
restoration matches its private startup identity. No TestMain or production
privacy/test guard, scheduler, account, sandbox or authorization behavior changes.

Before the next ONE legacy diagnostic/control invocation: same newly frozen
fixture must prove private restored roots and actual same-file binary identity,
original plus added subprocess task/route delivery, gate, nonempty branches
and durable run/swarm IDs before any public output/synthesis assertion counts.
Any next root/binding/spawn/branch error remains INVALID and stops. Prior
invalid fixtures/receipts remain; deadline180s/Go150s/jobs2/nice15/private022
unchanged. Candidate invocation is not authorized by this one-run selection.

The paired-root legacy invocation `a6d-e7ad9246` naturally ended1 at
16:35:22.305701Z with3 PASS/5 FAIL/0 SKIP. Actual fakechild refused the strict
private-directory-mode guard before restoration/work. This is retained as
INVALID, not semantic RED. Source of the setup mismatch is pinned Go1.27.2
testing.go:1636: numbered TempDir leaves use os.Mkdir(dir,0o777), producing0755
under the explicitly recorded022 mask while the common testcase ancestor is
private0700. The next minimal fixture-only correction chmods ONLY its exact
new HOME/support leaves0700 before parent markers/dispatch. The strict child
assertion remains; no mode relaxation, production/testguard change or broad
guard is added. Before the next legacy invocation the new modes and root
bindings must pass existing child witnesses. Only valid both-worker/gate/branch/
synthesis delivery with exact expected omission failures authorizes matching
candidate. Any further setup error remains INVALID and stops; no full suite
or commit/land is part of this bounded selection.

## Actual qualified public-Cobra comparison — bounded, not landed

The initial three INVALID phases remain authoritative negative setup evidence:
`a6p-062f2374` lacked exported child reasons; diagnostic `a6d-820115b9` proved
TestMain's HOME/support reset via the exact child's private-binding refusal;
paired-restoration `a6d-e7ad9246` proved our stricter mode assumption refused
numbered TempDir leaves. Fixture-only paired restoration and exact new
HOME/support chmod0700 address those setup mechanisms. They do not change
production privacy/test guards, provider/account, scheduler or sandbox policies.
The old fixture snapshots, normal WIP roadmap-hook Python failure and private
launcher correction are retained. Original production candidate6c748a18 and
its helper test file remain byte-exact. No new production fix followed our RED.

Actual final receipt `a6p-7de0a9a7` uses identical fixture6062bdc0 for accepted
old-conduct-only overlay and candidate. The old phase naturally ended1 at
2026-10-14T16:38:20.920478Z:4 PASS /4 FAIL /0 SKIP. It delivered both actual
private fake worker subprocesses with distinct task/model/effort argv, verified
same-file executable/private roots, real gate marker and nonempty worker
branches/run/swarm linkage. The real synthesis spy saw exactly one super
Claude/sonnet route, account empty and Query cap600. Only then did the three
public output/synthesis leaves and their parent fail the exact added-worker
omissions. Plan/no-yes and stop opposite controls passed. This is the first
qualified public-Cobra semantic RED; missing-delivery phases were never graded
as that RED.

The unchanged candidate phase naturally ended0 at16:38:49.919360Z: all8 nodes
PASS /0 FAIL /0 SKIP. Public JSON retained both task/outcome records and review,
human branch output named the registered repository, and actual synthesis
request included both workers' branch/reason evidence. All tracked/new source,
fixture, index, status and HEAD stayed unchanged before/after both phases.
Go leaders76367/79499 joined and were absent on the named closure check; scoped
census after was empty. Fake-worker PIDs were validated inside ephemeral
records but were not exported before temporary-directory cleanup, so their
named after-closure identity and escaped-descendant completeness are unknown.
No whole-machine quietness, live provider or real credit spend is inferred.

The private runner's combined summary label accidentally retained an
`AND_EXISTING_HELPERS_PASS` suffix when its authorized phase list was shortened.
Raw result/logs remain untouched. `GRADE-AMENDMENT.json` binds their exact hash
and corrects the grade to public-Cobra RED and matching GREEN only: the earlier
helper suite was NOT run in this chain. Exit0 of the outer validator cannot
supply that missing evidence.

| Criterion | Actual bounded verdict and remaining limit |
| --- | --- |
| P1 public output/branch | PASS after qualified RED. Both-worker delivery/nonempty branch checked before omissions; identical candidate JSON/human cases pass. |
| P2 synthesis request/route | PASS after qualified RED. Actual spy route/one Query600/request observed; identical candidate includes both outcomes. No live synthesis endpoint. |
| P3 actual task/route | Positive delivery PASS in both arms. Wrong-task/route propagation mutation calibration NOT RUN; do not call that separate discriminator qualified. |
| P4 stop opposite | PASS in both arms. Added pending worker is not dispatched; output/synthesis do not invent its execution. |
| P5 plan/no-yes refusal | PASS in both arms. No fake worker/gate/provider query/run/swarm creation from plan or refusal. |
| P6 public baseline | QUALIFIED RED and identical matching GREEN. All three earlier setup INVALIDs remain separate. |
| P7 final acceptance | Final validation recorded below; raw full-suite failures remain. Root/coordinator grading and normal land are pending. |

This proves bounded public-Cobra handler behavior using real local Git/fake
worker processes and a synthetic synthesis spy. It does not prove separately
built binary e2e, UI/live models, physical interaction or full Swarms acceptance.
Task`t-62c42295` remains pending. Original candidate/negative receipts retained;
no full suite, final hooks/commit/land, provider, installed-app or push action
occurred in these released controls.

### Old-helper setup conviction and matching criteria before execution

The separately released original-helper prerequisite `a6h-b67658cd` naturally
ended1 at2026-10-14T17:35:52.512890Z: pureFold and publicplan/no-yes4PASS; helper
accepted/rejected+parent/stop4FAIL;0SKIP. Actual private child's unique error
expected-one-live-swarm0records confirms setup lost parent support after TestMain
and the helper's HOME change. This is fixture-setup conviction, not production
output omission RED. Original helper676154e3/6c source remains backed up and
unchanged in that baseline. All sources stayed frozen; leader44262 joined/absent;
worker afterclosure/escaped descendants remain unknown. Initial int3 preflight
ran zero tests, then exact verified focused-overlap grant allowed this run.

Root selected the minimal test-only correction after that actual failure:
parent supplies its exact private HOME marker; old fake helper validates absolute
private pair/direct common parent and containment below private TMPDIR, then
restores BOTH HOME/support after TestMain and requires exact resolved support
before work. Existing task/model/effort/gate/stop assertions remain byte-identical.
No production/TestMain/testguard/scheduler/provider policy changes. Public
fixture6062bdc0 and production candidate remain unchanged.

Before matching compilation, the same four-method selection/deadlines/private022/
jobs2 must observe successful original child store update, accepted+rejected added
argv/model/effort/gate/run-worker linkage, and stop preventing added dispatch;
pureFold and plan/no-yes opposites must still pass. Any new setup failure is
INVALID and stops before full; exitzero alone or nominal fake-helper parent
PASS cannot supply delivery. Matching is PENDING, not run in source preparation.

### Actual separate helper matching closeout

Old-helper baseline `a6h-b67658cd` remains4PASS/4FAIL/0SKIP: actual private
support loss is a fixture failure, not production semantic RED. After only
paired private-root restoration, identical selection `a6m-ca46abab` naturally
ended0 at2026-10-14T18:00:16.457321Z:4 parent methods/8 nodesPASS/0FAIL/0SKIP.
Added accepted/rejected cases assert actual argv model/effort, gate and result
task/run-worker bindings; stop asserts queued/added nonexecution; pureFold and
publicplan/no-yes opposites pass. Production7ecbada4/publicfixture6062bdc0 remain
unchanged; originalhelper676 baseline preserved, correctedhelperab852a71.

All source/index/status/HEAD stayed unchanged during matching; leader1764 joined
and was absent on the named check. Worker named-afterclosure and escaped
descendant completeness remain UNKNOWN. Filtered-peer overlap/preflight zero
controls retained; no foreign terminal or machine quietness inferred. Earlier
PUBLIC8PASS is a SEPARATE chain, with shared plan/refusal cases: never sum these
as16 unique tests or claim a new public8 replay. P3 mutation stillNOTRUN. Full/
race/final normal WIP+whole-main adoption/commit/coordinatorACK/land remain
PENDING after A5. Taskt-62c42295 remains pending; no further execution in closeout.


### Final-base validation and selected controls (2026-10-14)

Clean preservation WIP a8b06169 was adopted onto whole accepted e6b7056d,
including A5 completion, as 9f3827fa. Only two selected-Mission insertion
conflicts needed an additive task/comment union. Raw outside772 and all accepted
A5 records were preserved. Production7ecbada4, helperab852a71 and public
fixture6062bdc0 stayed byte-exact to the qualified controls; no production
correction followed the public RED.

The one declared private022/jobs2/nice15 full chain `sa6-88011baf` naturally
closed on 2026-10-14T19:31:21Z. Inventory, vet and build ended0; affected race
covered six semantic parent methods/13 PASS nodes,0 FAIL/0 SKIP. The complete
CLI ended PASS with4069 PASS/0 FAIL/0 SKIP. Mandatory E2E ended FAILED with
1184 PASS/1 FAIL/6 SKIP. Unfiltered full ./... is RAW FAILED:13283 PASS,
3 FAIL,22 SKIP across166 packages. Retain all skips and negatives; do not rename
that full run GREEN.

Two failure nodes were the previously documented environmental
TestArchiveSetupUnsafeObjectsRemainUnchanged/parent_setgid and its parent.
The additional E2E TestImportCursorPreviewExactSourceBoundsAndUnselectedPoison
recorded its actual apply timing out at10.006s with zero stdout/stderr after
successful detector calibration. Source bytes stayed unchanged. Coordinator
ambient load45-50 on16 cores is contextual owner-reported evidence, not proof
of a particular timeout mechanism.

Coordinator-selected exact-ID controls `a6c-6d02d296` then ran once each:
clean accepted e6 passed at19:34:55Z and ONE unchanged9f candidate rerun passed
at19:35:20Z, each1 PASS/0 FAIL/0 SKIP. Both delivered the owned-write detection
and restoration, exactly one fake-provider event/exit99, then admitted the
selected64KiB rule/2MiB Markdown with unselected poison unchanged. The same
canonical Go/cache/PATH/private Python3.14-only shim/tomllib and explicit022
were used. Fresh HOME/TMP/GOPATH roots and source working directories differed;
clean was a private archive without Git VCS metadata, while candidate used its
actual workbench. This selected test does not assert VCS identity. Do not claim
literal environment equality. These controls support transient fixture-timeout
grading; detailed cause remains unproved and the failed full run remains intact.
No further candidate retry or full replay occurred.

All source/index/status and tool pins stayed unchanged across the full chain
and two controls. All seven direct Go leaders naturally joined and were absent
on the named closure check. Fake-worker named-afterclosure and escaped-descendant
completeness remain UNKNOWN. The three earlier public setup INVALIDs, separate
old-helper support-loss failure and separate PUBLIC8/helper8 chains remain in
the record; they are not16 unique tests or a new public replay.

Bounded public-Cobra outcome/synthesis coverage uses private fake workers and a
route/query spy, not live providers, public Swarm Add/Integrate workflow e2e,
UI or paid synthesis. P3 wrong-task/route propagation mutation remains NOTRUN.
Full CLI/E2E tests prove regression compatibility; they do not supply missing
workflow delivery. Taskt-62c42295 remains pending until accepted normal land;
broad original Mission objectives stay open. Final normal metadata amendment,
root/coordinator grade and landing outcomes must be reported separately.
