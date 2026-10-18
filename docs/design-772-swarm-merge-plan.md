---
mission_id: m-7aaf3a41
---

# S10a: an evidence-based, pure swarm merge plan

The owner-requested S10 merge workflow is still pending. Cobra names `swarm
merge`, but there is no handler. Existing swarm reports already distinguish
accepted completion from a merely done run. Existing workbench Land can rebase
its source, so applying it directly to a worker would violate the planned
scratch-only preservation rule. This unit adds only the planning prerequisite
(t-9a6133bc), not a merge command or bounded conflict assistant.

## Criteria before source

Frozen criteria: `/private/var/tmp/cm-swarm-merge-plan-author-20261018/CRITERIA.md`,
SHA256 `5a335688e18f8e81a037d8e2ba8454b835304e08259fad404c782f33b9d2d584`.
The initial compilable phase-only, input-order variant is tested first. It must
reject neither by accident of missing APIs nor by a setup failure: unsafe
eligibility/order assertions must actually fail, alongside healthy opposites.
The actual results and their limits are recorded below.

## Contract and mechanism

`internal/swarmmerge.BuildPlan` consumes explicit swarm, run, receipt and branch
observations. It performs no IO, command, store lookup, Git, gate or provider
call. It uses `swarm.BuildReport` for accepted completion. A candidate also needs
an exact matching branch observation, 40/64 hexadecimal head, matching nonblank
verify command with explicit runnable evidence (or, only without report Verify,
a separately observed runnable project check), and a known nonnegative diff.
These are caller-supplied observations, not a certificate of live refs or a
runnable command on this machine. Text alone does not prove gate usability.

Only grade `pass` and genuinely empty grade are eligible. Unknown nonempty
grades are refused as unsupported instead of relabeled ungraded. Pass precedes
ungraded, then ascending diff size, project and worker ID. Duplicate source
branches within one project refuse both workers, even with differing heads.
Duplicate project/worker facts and swarm-global worker IDs are ambiguous. Other
projects with distinct worker IDs may
use the same branch spelling. Future/negative schemas are ineligible with a
finding; legacy zero is eligible only with the same complete evidence. Empty
lists remain JSON arrays. Output consists of scalar copies and new reason
slices; all input, including nested report evidence, remains unchanged.

## Limits

This does not run or authenticate a gate, verify a real Git object, rebase,
check primary cleanliness, land, assist, install, push, or update a swarm.
Future execution needs scratch preservation, exact-head rechecks, one-at-a-time
rebase/gate/ff and explicit partial-success accounting. The existing whole-CLI
startup migration/cleanup limitation is separate. Broad t-017aeaf0 remains open.

## Actual evidence and grade

The compilable phase-only/input-order baseline exited 1 naturally: **38 FAIL
nodes, 12 PASS, zero skips**, including parent nodes. Budget/unaccepted done,
failed/vacuous/unknown grades, missing/mismatched/ambiguous observations,
unsupported schemas, duplicate branches and ordering assertions actually failed.
Seven healthy evidence rows, different-project branch spelling, nil/empty and
missing-outcome/non-done opposites passed. This is a NEW-feature discrimination
control, not a claim that a previously shipped merge planner was defective.

The matching implementation passed the same **50 nodes**. Two additional
matching-only tests cover project ties and distinct-key run/receipt permutations,
persisted nested-outcome conservation, opaque gate text and named JSON arrays;
these extra checks were not observed RED. Final entire planner: **52 PASS normal
and 52 PASS race**, zero FAIL/skip. Entire existing swarm package: **42 PASS normal
and 42 PASS race**, zero FAIL/skip. Scoped vet/build and the numbered design-ID
gate passed. All test children naturally exited and their owned groups were
absent; no timeout/signal was used. Tests use explicit 022, private HOME/support,
a short private TMP and the pinned offline Go toolchain, nice15/jobs2.

Evidence is retained under
`/private/var/tmp/cm-swarm-merge-plan-author-20261018/`: immutable initial variant,
`phase-only-baseline/RESULT.json`, `matching-controls/RESULT.json`, final planner
and swarm normal/race results and scoped gates. Protected old swarm/report/
derive/store/run/receipt/launch source hashes remain exact. All implementation
is in the two new pure-package files; this document is the third approved path.
This evidence qualifies eligibility/order and input conservation only. There is
no full-repository gate claim, real Git/gate observation or effectful merge.

## Review amendments and their actual discriminators

The original criteria omitted the promised declared project-check fallback and
only exercised distinct-key report permutations. Frozen amendments A/B are in
the same evidence directory (SHA256
`8e57e0717262e76a847a6a8cf65a56f4931a08fe48586f4b7b145a00e24431ab`
and `9ccbd9709b8e7ab75a504f1a7844a8a9f23156bd7f4a94366fe89621daecafcb`).
Against the unchanged matching planner, an accepted sentinel worker with an
observed runnable project check was refused; conflicting duplicate live runs
and equal-latest receipt timestamps produced **0 versus 1 eligible** when
permuted. The amendment-A run had **59 PASS / 6 FAIL nodes**, zero skips.
A second current-source control admitted duplicate global worker ID `w1` in
two projects: amendment-B had **59 PASS / 7 FAIL nodes**, retaining those six
failures and adding the identity failure. Both were actual semantic negatives,
not missing-symbol or compilation failures. Original phase-only and 50/52-node
receipts remain distinct and unchanged.

Two earlier healthy permutation/branch-name fixtures had reused `w1` across
projects. Their original PASS did not validate global uniqueness. The corrected
healthy fixtures use distinct worker IDs while preserving same branch spelling
across repositories. This criteria/fixture correction is explicit, not a claim
that the original controls covered it.

The planner now prefers report Verify over the separately typed ProjectCheck;
an unusable explicit gate never falls back. It removes ambiguous run IDs and
equal-latest receipt IDs before report joining, and refuses their affected rows
with named reasons. Any duplicate nonempty run ID or tied greatest timestamp
is conservative ambiguity even for identical payloads; an unrelated duplicate
ID and older receipt ties cannot displace a unique latest result. Missing or
blank identities and repeated global worker IDs are refused, but this pure
planner is not a general malformed-ID parser or an authenticity verifier for
supplied swarm/run links. Existing swarm report/derive semantics are unchanged.

All **66 amended test nodes PASS** after the narrow new-file-only treatment.
Final amended planner normal/race both passed **66 nodes**; existing swarm
normal/race both passed **42 nodes**, all zero FAIL/skip. Scoped vet/build and
the numbered-design ID gate passed; exact children exited naturally with owned
groups absent. These receipts are pinned in `READY_AMENDED.json`; the final
doc-only result update receives its own design-ID recheck. No effectful S10
claim follows.
