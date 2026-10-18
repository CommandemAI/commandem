---
mission_id: m-1d558e10
---
# Mission outcome gates for operation integration

## Trigger and evidence

The coordinator asked for Mission-specific operation verification. Before
this unit, opCandidates did not bind Candidate.Verify; integration substituted
the same project check_command that the stacked suite ran. Healthy trunk checks cannot
distinguish unfinished Mission work. Actual current-source Cobra fixtures
showed a missing frozen gate, absent vacuous_gate findings, and a clean no-op
parent marked integrated while its child was dispatched. The pre-treatment source also ran
the base command in the primary checkout. An actual marker control convicted
that write. A separate source-review hypothesis was then tested: a passing stack
suite committed an extra sentinel, and current integration merged that untested
commit into its temporary primary. A later discriminator also showed staged
and unstaged tracked edits could pass the suite without changing HEAD, then
merge a commit whose original bytes were not what the suite observed. These
are fixture observations, not live provider or owner-repository operations.

## Mechanism and change

Reuse the existing .commandem/gates JSON contract and gatecontract path resolver,
validation, revision, readiness and Evaluate implementation. The gate CLI's
validate/resolve actions inspect metadata; they do not execute completion checks
and cannot serve as a shell verify command. No new gate format or CLI is added.

Keep legacy explicit Verify strings. Add an optional frozen GateContract to
Candidate and Lane, and typed BaseGate/BranchGate evidence on LaneVerdict. Plan
selects a unique exact Project@Mission attachment, then the existing matching
Mission-ID convention. It never interprets an unrelated sole/default gate as a
Mission contract. Validate every selected definition; malformed catalog entries,
unsafe symlinks, ambiguous attachments, unsupported schemas or unreviewed/stale
preflight evidence refuse rather than silently becoming repository-health gates.
Planning executes no gate or provider. Freeze authored ID/revision/definition at
review; refresh current attachment, authored revision and preflight readiness
before authorization, every dispatch/resume and integration. Drift needs replan.

Operation schema3 prevents older writers from stripping executable bindings.
Read/display remains tolerant; the current binary refuses future schema
execution before provider, gate or merge effects, not just before a state write.
A downgraded older binary does not gain that new execution guard retroactively;
store write ceilings alone are not execution protection. New gate fields alone
are bounded to 1 MiB per definition/result and 16 MiB combined per operation,
measured as compact JSON after receipt detail bounding. These are not read,
execution-memory, indented disk-byte or whole-operation limits. Reject
oversized authored definitions rather than truncate them. Receipt free-text is
cloned/bounded without changing authored IDs, revisions or evidence references;
this is not an aggregate bound on all legacy operation fields.

Evaluate the frozen contract in two isolated scratch worktrees, pinned to
unchanged trunk and the candidate commit. Only a typed REJECTED baseline is
behavioral RED. PASSED/VACUOUS, infrastructure error, tamper and inconclusive
cannot qualify. The branch must PASS with an actual committed difference.
Preserve expected exit, working directory, timeout, artifacts, diff/manual
checks, claim aggregation and protected inputs. Never execute a lane gate in
the primary checkout. Pin/recheck trunk and stack revisions; the suite cannot replace the tested
stack commit, rebind its checkout, or change tracked source/index before merge.
Merge the exact checked hash. Ordinary untracked build outputs remain allowed;
this stack-suite check does not replace the authored gate's mutation policy.

Repository check_command remains full-suite and fallback health evidence.
Without a Mission gate that fallback is review-only, even if it accidentally
fails trunk and passes the lane. Derive an explicit vacuous_gate finding for
plan/status/show/report; do not cache a second mutable warning store. A clean
no-branch sentinel still needs verification and cannot auto-advance a child.
Missing or unmet evidence remains awaiting_review. Ordinary unbound records
may still be scheduled when their project is not registered, while runtime
dispatch needs a working directory. A missing project with a frozen binding,
an unreadable registry or a malformed registered catalog still refuses.
Existing crash refusal,
quota/study policy, manual preference, no-push and coordinator land authority
remain in force. In-loop brakes/verifyguard follow-up remains separately open.

## Criteria written before treatment

The private CRITERIA.md preceded code and tests; these are the frozen acceptance
requirements, not claims that every case already passed.

1. Real Cobra plan stores the exact reviewed/preflighted Mission gate and its
   revision; plan runs no execution check/provider. Round-trip and independent
   JSON inspection must detect an absent field on current source.
2. Healthy check_command plus Mission check FAIL on trunk/PASS on lane reaches
   actual auto-integration with HEAD/file evidence. No Mission gate yields
   vacuous_gate and awaiting_review, unchanged trunk and no dependent dispatch.
3. A fake provider's sentinel/no-change completion cannot bypass an unmet gate
   or advance its child. Failed/uncertain provider work remains refused.
4. Full structured semantics and nonzero expected exit/workdir are retained;
   all-green baseline is VACUOUS, timeout/start error/tamper/manual is not RED.
   Scratch markers never appear in primary; temporary checkouts are removed.
5. Frozen source/revision/readiness drift and future operation/contract schemas
   refuse before effects. Legacy readable records/explicit Verify remain
   compatible. Ambiguous/default/unrelated/unsafe catalogs do not invent proof.
6. A passing stacked suite that commits/rebinds scratch must not land untested
   code. A later criteria amendment, before its own control, also requires
   refusal if the suite passes on modified tracked files/index at unchanged
   HEAD. Healthy opposite merges; ordinary untracked build output remains okay.

Tests use private roots, temporary Git repos, injected/fake providers and noreply
fixture authors. No real API call, paid run, owner app/window, native build,
install or push is part of this unit. Loopback tests, if any, are explicitly
identified for coordinator execution. Full repository acceptance belongs to
integration; local focused results are reported below without upgrading failures.

## Local qualification

Initial matching controls passed, and
broader tests then caught the new admission helper wrongly requiring registry
metadata for ordinary unbound scheduling. The narrow repair distinguishes the
existing typed missing-project result from genuine registry failures; frozen
bindings and current-catalog checks remain strict. Opposite controls verify
both scheduling compatibility and refusal before dispatch/metadata effects.

Older success/manual-preference fixtures had used check_command as accidental
Mission proof. They now author real reviewed/preflighted outcome contracts,
keep independent healthy check_command, and retain their execution assertions.
The compiled-CLI fixture traverses real gate preflight and asserts frozen typed
baseline RED/branch GREEN, suite evidence and actual primary HEAD advancement.

One extra legacy fixture initially expected an ID-less Mission to be selected;
opsource had already skipped such Missions before this unit. That instrument
was invalid for its expectation. Its corrected numeric-eligibility fixture has
a durable Mission ID and proves review-only fallback without a new policy.
 Current-source semantic
negatives are retained for four real-Cobra controls, three calibrated integrator
controls, core wire/validation controls, and the separate stack-commit mutation.
The first integrator attempt failed at Git fixture setup because empty GIT_DIR
is not an unset variable; that run is INVALID, not the behavioral RED. The
fixture-only environment correction then reached the intended failures.

Final focused results on base 213a625e (op/gate bytes identical to the original
19042e6f control base):

| Scope | Observed result |
| --- | --- |
| All gatecontract + operation tests, race enabled | 146 passing test nodes, 0 fail/skip |
| All operationintegrate tests, race enabled | 34 passing test nodes, 0 fail/skip |
| All TestOp CLI controls, normal and race runs separately | 89 passing nodes in each, 0 fail/skip |
| Compiled CLI operation + design-ID E2E controls | 4 passing nodes, 0 fail/skip |
| Golden outputs + every verb help | 30 passing nodes, 0 fail/skip; no flag or golden changes required |
| Focused vet and a private CLI build | exit 0 each |

Counts include parent/subtest nodes; they are not a count of independent
experimental samples. The current-source negatives, invalid attempts and
matching receipts are retained in the private
orchestration/codex-op-mission-gates-20261015 qualification packet.

Per-criterion verdicts:

1. PASS: real plan captures the exact authored revision with no provider call;
   core round-trip, cloning, payload limits and schema controls pass.
2. PASS: the actual compiled-CLI path preflights its contract, proves typed
   baseline REJECTED / lane PASSED at the same frozen revision, passes an
   independent healthy suite and advances its temporary primary HEAD. Missing
   gate produces named findings and review-only evidence, without a merge.
3. PASS: the sentinel/no-diff parent remains dispatched for review; its child
   does not run. Crash and manual-preference controls keep their assertions.
4. PASS: structured semantics, nonzero expected exit, working directory,
   artifacts/aggregation, manual/timeout/start/tamper outcomes and scratch
   isolation/cleanup pass. A process-start error cannot count as behavioral RED;
   an authored shell exit remains subject to the existing gate semantics.
5. PASS: source identity/revision/readiness drift and future schemas refuse
   before provider/merge effects. Ordinary unregistered scheduling still works,
   while bound disappearance, registry/catalog errors and runtime dispatch
   remain guarded. Numeric eligibility still resolves to a durable MissionRef.
6. PASS: the suite-commit mutation first went RED before its pin guard. The
   later tracked-source discriminator went RED in both staged and unstaged
   arms before the tracked-diff guard. Both now refuse; a healthy lane and
   ordinary untracked build artifacts still integrate.

Confidence is bounded to real temporary Git/CLI fixtures and injected/fake
providers. No loopback test is deferred by this unit; no real provider, owner
operation/week, native app, install or push was exercised. Full repository and
native acceptance belongs to coordinator integration. The separate in-loop
brakes/verifyguard task remains open; pinning and typed gates do not close it.

## Status addendum (2026-10-18 UTC)

The separately open brakes/verifyguard follow-up named above subsequently
landed as `8ac3fffc4eac846fcf6e6a5c826fbaa23d4f8750`, an ancestor of the
source-only review at `e66f0d7d`; roadmap task `t-25d92e3a` is done. The earlier
open/pending statements preserve this Mission-gate unit's original handoff
boundary, not the current status of that later task. The current scheduler's
between-stage brake checks and stacked-suite `Scan`/`Severe` call are described
in [the later causal record](design-op-brakes-verifyguard.md), with its existing
fixture controls and remaining limits. No historical criteria, results or
counts above are regraded. This documentary review ran no control, runtime or
full-suite test and adds no broader verifier-security or unattended-rollout
claim.
