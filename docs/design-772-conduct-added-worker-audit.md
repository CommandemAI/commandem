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
