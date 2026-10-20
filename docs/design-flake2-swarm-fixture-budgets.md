---
status: complete
mission_id: m-0b530a4f
task_id: t-02a1f9b2
---

# Swarm admission fixture follow-up: private preregistration

Status: focused controls and affected normal/race qualification complete;
coordinator integration pending. The criteria below preceded this follow-up's
code and execution; actual verdicts are appended separately. The fsnotify
prerequisite completed first. No full suite or land was run by this lane.

## Trigger, accepted source and scope

The coordinator reported one-off failures of:

- `TestSwarmAdmissionIdentityExplicitProjectTwo/unattended=true`;
- `TestSwarmAdmissionPlanningDefaultSameDirectory/plan_then_unattended_account`;
- `TestSwarmAdmissionPlanningDefaultSameDirectory/unattended_account_then_plan`.

Subsequent isolated/full passing runs are reports, not a causal explanation.
The relevant accepted sources were inspected at `13a77d24`; these test/helper
files were unchanged through inspected primary `9b38f1aa`. Freeze the actual
adopted source, test, tool, environment and exact selection before execution.

This follow-up concerns test observation/context boundaries. It does not
change production admission, the per-project cap, global cap, same-directory
exception, slot/account labels, oldest-holder choice, process identity,
150 ms grace wait, twelve-wait/thirteen-attempt policy, quota classification,
provider execution, or holder retirement. No inbox/replay, native UI, provider,
installed app, cleanup campaign, broad repetition or full suite is authorized.

## Two separate hypotheses recorded before the baseline

H-I (identity fixture context): `swarmIdentityAcquire` gives synchronous actual
admission a five-second context. At explicit project cap two, refusal of a
third acquisition inspects both held identities on each of thirteen attempts.
The source-derived full-refusal path has twenty-six identity queries and twelve
real 150 ms waits. Sufficient per-query delay can make fixture cancellation win
before the unchanged typed-busy assertions can be evaluated successfully.
This is distinct from a production admission violation.

H-P (planning fixture observer): the selected planning/account pairs give the
whole second turn a three-second start/result select. Their one held identity
is inspected on thirteen attempts, with twelve real 150 ms waits. Correct final
busy refusal can arrive after that observer expires while the first actual
fake child remains held. Their independent eight-second turn contexts are a
separate total ceiling. The already-existing progress-aware observer has not
been wired into these selected planning cases.

Neither hypothesis identifies ambient load as the cause of the reported
failure. Synthetic delay establishes only the tested observation mechanism.
Startup 3 s, released-result 3 s and cancellation-drain 7 s bounds are separate
lifecycle instrument limits; failures there are not either mechanism's RED.

## Fixed delivery instrument and partition

Use private local fixture roots and the existing provider tripwires. Only the
pipe-held `/bin/sh` fixture child may execute. An exact-own-test-PID `ps` wrapper
accepts exactly `-p <own PID> -o lstart=`, delegates that exact request to pinned
`/bin/ps`, and preserves its actual trimmed identity result. Reject foreign PIDs,
wrong argument count/shape, helper failure or changed identity as INVALID.
Calibrate the wrapper against direct `/bin/ps` before arming delay.

Arm only after required first/two holders and their exact ledger identities
have been verified, immediately before the selected second/third acquisition.
Do not delay setup, first-child start, or holder establishment. Record one
content-free begin/end witness per actual armed identity call, including
requested delay and successful pinned sleep/ps completion. Calibrate one real
query with a monotonic outer clock; record aggregate acquisition elapsed time
against delivered query-count × requested-delay plus completed real waits.
Per-query monotonic timestamps are not claimed for the shell wrapper. Missing, partial, contradictory or unselected
injection invalidates the affected sample. Freeze query/wait observations and
disarm before post-verdict holder inspection/release adds identity queries.
No raw PID, path, source text, account identity, credential or provider output
belongs in diagnostics; only fixed case/category, own-PID/argv-match booleans,
counts, durations, completion/cancellation and semantic-result facts.

Wrap the existing grace-wait seam only to call the original real wait, count
completed true returns, and optionally deliver progress afterwards. Never
shorten, replace or add production waits. Every completed true wait must retain
at least 150 ms. A false return caused by context cancellation is not a completed
wait or a progress event. Bound channels and record dropped events explicitly;
any dropped event is INVALID.

## I: identity current-source negative and matched context contrast

Select exactly the explicit-project-two unattended case. Keep both admitted
holders and their account/provider/task/PID/start identities unchanged until
the third acquisition's verdict. The declared per-query delay is 150 ms.

I0 healthy calibration: without delay, current accepted semantics must pass:
two holders admitted under cap 2, third release absent, exact non-global
`ErrBusy`/Limit 2/oldest and active holder identities, exactly one existing
notice, unchanged ledger and no quota reclassification. No provider call.

I1 original-context baseline: retain the actual five-second fixture context and
all semantic assertions. Delivered 150 ms queries plus the real waits make the
full thirteen-attempt path require at least 5.7 s. Require observed deadline
cancellation, no third admission/release, both original holders intact, and
actual completed-query/wait evidence showing the path stopped before thirteen
attempts. The typed-busy assertion must actually fail for that cancellation;
compile/setup/delivery/identity/ledger failures are INVALID, not RED. Record
actual counts rather than inventing twenty-six completed queries for a
cancelled attempt. Under the source-derived two-query-per-attempt path,
queries should equal 2*(completed_true_waits+1), with at most eleven true waits;
a mismatch is an instrument/source-assumption discrepancy requiring review.

I2 matching sufficient-context contrast: only after I1 is graded, use the same
150 ms wrapper, holders, inputs, production function and semantic assertions,
changing only the declared fixture context ceiling from 5 s to 60 s. Require the
exact typed non-global busy/Limit 2 and holder identities, twenty-six completed
armed identity queries, twelve real waits, one notice, no cancellation, no
third release/admission and unchanged two-holder ledger. A 60 s cancellation is
INVALID/inconclusive; do not retry or enlarge the ceiling automatically.
This contrast qualifies a test-budget mechanism, not a five-second production
latency guarantee or arbitrary-load robustness.

## P: planning current-source negative and matched progress contrast

Run both named planning/account orderings. Retain the first held child, both
original eight-second turn contexts, original three-second observer threshold,
account/home/mode metadata and all exact busy/quota/ledger assertions. The
declared second-attempt per-query delay is 120 ms. Full refusal requires at
least 3.36 s across thirteen queries and twelve waits.

P0 healthy calibration: each unchanged undelayed selected case must deliver its
correct typed refusal and intact held first child before release. Existing
healthy admission and immediate-global-refusal controls must discriminate
admitted versus refused outcomes without project grace waits.

P1 original-observer baseline: retain the original total three-second observer.
Instrument its timeout branch only to drain the SAME second attempt for at
most four further seconds WHILE the first remains held and before either
release/cancellation. Preserve the observer failure after that drain. Require
an actual late exact non-global busy/Limit 1/oldest-held-task result, zero second
starts, thirteen completed delayed queries, twelve real waits, no cancellation,
intact first child and unchanged ledger. A missing/wrong final result, first
holder loss, a child-context cancellation or missing delay delivery is INVALID;
a timeout alone cannot be labelled a singleflight violation or qualifying RED.

P2 matching progress observer: only after P1 qualifies, connect the shared
observer to progress emitted after each real completed grace wait. Keep its
three-second NO-PROGRESS threshold, same eight-second turn contexts, exact
same delayed inputs and all admission/identity/ledger/quota assertions. Require
twelve emitted and observed events, thirteen completed delayed queries, exact
final refusal, no second start, no observation stall and no cancellation.
Progress must not fabricate admission/refusal or extend the production retry
policy. Preserve the bounded late drain as failure diagnosis, never as PASS.

P3 disconnected opposite (final instrument contract before freeze): preserve
the same emitter and twelve real waits, but disconnect ONLY the observer input
by passing nil. Require emitted12, observed0, actual three-second stall, a
bounded same-attempt late drain and the same exact final busy result with
zero second starts/thirteen queries/intact first child. This is an explicitly
expected-stall positive control: it PASSES only when those opposing
observations are delivered. Connected stalls remain failed observation
assertions. Unexpected nonstall, missing result, context cancellation or lost
first holder is INVALID or a failed discriminator, never product acceptance.

## False-positive protection and required non-timing assertions

Progress or a longer fixture context must never make a genuinely admitted
forbidden acquisition pass. Before accepting a treatment, deliver one private
semantic countercontrol for each affected oracle, without editing assertions:
allow the forbidden third actual ledger acquisition under the identity inputs,
and allow the forbidden second actual pipe-held child under the planning inputs
while the first remains held. Require observed extra release/holder or actual
child start, respectively, and the unchanged typed-busy/singleflight/ledger
assertions must fail. A mutant that never executes, fails compilation/setup,
only produces a timeout, or merely prints a synthetic start is INVALID. No real
provider may run. Root must freeze the precise omission and controls before
executing them; no broad policy change is licensed by this preregistration.

Every accepted result retains exact cap/Global/Limit/task/PID/start identity,
oldest/active holder order, unchanged held ledger, notice, provider-quota
separation, account/home/mode delivery, no second/third admission where refused,
and final owned fixture drain. No expectation is weakened to accept either a
context error or an unobserved late result as the requested busy result.

## Verdict, preservation and stopping rules

Grade each criterion separately with raw actual fixture events, source/tool and
environment pins, selectors, counts, error types, context facts, natural child
terminals and owned-resource evidence. Preserve INVALIDs and RAW FAILED
countercontrols. Ordinary temporary receiver files may disappear through normal
cleanup; distinguish retained bytes from executed guards. Owned leader join or
named-PID absence does not establish all-descendant closure.

Unexpected undelayed failures stop dependent work. An unexpected baseline PASS
with fully delivered delay refutes the proposed boundary mechanism and requires
review before treatment. Missing injection, identity drift, assertion unrelated
to the declared mechanism, dropped progress, missing final refusal, wrong busy
cause, holder loss, provider tripwire, cancellation in a required non-cancelled
arm, or unfinished resources is INVALID/STOP. Do not scale, loop retries,
increase limits, infer ambient causality, or run a full suite from this packet.
Root owns any subsequent separately authorized acceptance and roadmap update.


## Root scope and fixture safety budget before authoring controls

Same durable `codex-flake2-swarm-progress` workbench, whole main `9b38f1aa`.
Only identity/planning/shared test helpers, this design and selected Mission
record are owned. Production admission/lock/observer/transport code and all
other agents' paths are excluded. The two hypotheses are not assumed to
explain the coordinator's historical ambient failures.

New delayed-real-ps discriminators may extract existing observation logic
unchanged as setup-only helpers before the baseline; that extraction is not
a treatment or a missing-API RED. Original core asserts remain exact. A timeout
requires a bounded drain of the same attempt while the first holder stays
held, and an explicit failed observation verdict even if the final typed busy
result arrives. Setup/delivery failures are INVALID.

Conditional treatment after qualifying RED may reuse the existing three-second
idle-progress observer for planning and give only the identity fixture context a separately
labelled 60-second safety ceiling. That ceiling covers thirteen attempts each
with less than three seconds between observed progress, plus controlled
startup/verification/drain margin; it is not a production retry/cap change.
Identity's unchanged exact busy/holder/notice/quota checks must remain, and
both calibrated real-ps latency and twelve actual150ms waits must be measured.
No individual grace wait may be removed or shortened. No universal immunity
to arbitrarily starved scheduling is claimed.

Criteria are frozen here before control-authoring/current runs; baseline and
matching artifacts/logs will be private under
`/private/var/tmp/cm-swarm-fixture-bounds-20261015`. No provider, native, install,
land, full-suite or ambient-load-causation claim is authorized.

Planning launch contexts remain the existing eight seconds: no change is justified without a separately delivered cancellation. The 60-second conditional identity ceiling does not alter production behavior or any busy/holder/notice/quota assertion.

The frozen semantic countercontrols use private test-source overlays, leaving
all assertion code unchanged: increase the new identity fixture's configured
project cap from two to three (only in that new method), or configure cap two
only in the new planning fixture that still expects singleflight. These are
intentional configuration omissions relative to the fixture contract, not
production defects. Require an actual third release/three exact ledger holders
or actual second request and completed fake-child output/mode/home while the
first pipe remains held, before accepting their semantic RED. Original holder
loss or a setup/delivery failure cannot convict the semantic oracle. Existing
collective same-PID/directory release limits still apply after frozen verdicts.


## Actual current-source baseline, before conditional treatment

The frozen healthy selection passed all five test nodes (three leaves), exit 0.
The delayed phase ended exit 1 with four failed nodes (three intended leaves
and the planning parent) and one passed disconnected leaf. Both leaders were
joined, stderr was empty, and frozen sources remained unchanged.

I1 QUALIFIED: 18 completed delayed real-ps queries and eight real grace waits
preceded the five-second fixture deadline (5.116614 s). The third release was
absent, the original two holder tuples remained exact, and provider checks
passed before the unchanged typed-busy assertion failed on context deadline
exceeded. The partial relation 18 = 2*(8+1) holds.

P1 QUALIFIED in both connected orderings: the original total observer stalled,
but the same attempt delivered exact late non-global busy/Limit 1 after 13
queries and 12 real waits (4.832462 s and 5.012806 s). The first child stayed
held, no second child started and no context cancellation occurred. P3 PASS:
the nil-input opposite stalled with emitted12/observed0 and exact late busy
(4.470131 s), as preregistered. No instrument-invalid output occurred.

Raw stdout SHA-256: healthy a790ac711e023abaa701de1d26e7effa320528e513fe6f4b80e320bce92a1ba1;
delayed 889c4d26846a2f015919409ad6b0447be835d6f527f18081b942888155430a58.
Receipts are under the private packet's baseline directory. Inherited fixture
logs contain synthetic labels and temporary paths; only the new verdict
diagnostics are content-free. These controls establish fixture mechanisms,
not a cause for the historical ambient-load failures.

Conditional treatment now changes only the identity fixture safety context to
60 seconds and connects planning to the existing progress-aware observer.
The original eight-second planning contexts, production retry policy, all
real waits and exact semantic assertions remain unchanged. Matching and
semantic countercontrols are pending, so no completion claim follows yet.


## Matching, semantic discrimination and focused acceptance

I0/I1/I2 PASS as graded criteria: the undelayed controls remained healthy,
original five-second context failed its unchanged busy oracle, and changing
only that fixture context to 60 seconds delivered exact noncancelled busy with
26 queries, 12 real waits/emitted/observed events, no third release, unchanged
original holder tuples and exact Busy/Active timestamps (7.016372 s). This is a
context budget, not a hard execution deadline: inherited synchronous process
identity commands and lock work are not context-bound. The Go test and outer
launcher have separate deadlines.

P0/P1/P2/P3 PASS as graded criteria: connected planning orderings now observe
all 12 completed real waits, receive exact busy/Limit 1 without stalling
(5.379342 s and 4.191135 s), and never start a second child. The nil-input arm
still stalls with emitted12/observed0 and receives exact late busy (4.158007 s).
Original eight-second contexts and three-second no-progress limit are intact.
Matching healthy and delayed phases each passed all five selected nodes,
exit 0, no skips. Delayed raw SHA-256:
042ec612bf7eadaed31340e5b942910e8a74b4bcf5aafe14a37f68697df1b678.

Both private semantic countercontrols are intentionally RAW FAILED, each
exit 1. Identity's only configuration change (cap2 to cap3 in the new test)
delivered three completed queries, no waits, three validated holders and a
real third release before the unchanged busy assertion failed. Planning's
only configuration change (cap2 in the new test) delivered a real second
request, two holder tuples, and verified second fake-child mode/home/session/
marker output while the first remained physically pipe-held; the singleflight
assertion then failed. No instrument-invalid errors or cleanup failures
occurred. Private overlay mappings and replacement bytes were hashed before
and after execution; repository assertions and production files were unchanged.
Identity raw a737c5fd2f23d63af6b2c35d1b4c73808b439d4a24879300d2e75b5160a9842f;
planning raw 464bb65ede0c942f08a999b7ab20e69da02a0730a07a51379b54d153c08e7cd5.

The complete focused `^TestSwarmAdmission` family passed normally (68.179 s)
and with race detection (78.830 s): each 61 distinct nodes, 12 top-level
methods, 49 subcase nodes, zero failures/skips and one passed package. This
includes original admitted/global/account cases and the accepted sibling-
release regression, not just the three formerly failing leaves. Raw SHA-256:
normal 053f301143589ad69911b410e23434ff575f1dfd850e3a3c8935b72f6d60c16b;
race bd764b125692ee57cc53f0da0d7774b4a0d7056ad9f5fcd0e8c0943f7178c04c.

All test leaders were naturally joined and source/tool/raw pins remained
exact during each phase. Full descendant closure is not established. Same-PID/
directory ledger releases remain collective; pre-verdict snapshots establish
the held tuples, and pipe observations establish physical child lifetime.
Qualification is on Darwin with pinned local ps/sleep and synthetic fake
children only. No paid provider, native UI, install, production latency,
universal flake immunity or causal explanation of ambient failures is claimed.
The raw baseline failures and semantic failures are retained, not relabelled
as passing test runs. Normal hooks and coordinator integration remain pending.

The focused stable-design-Mission-ID E2E gate also passed (one named test,
exit 0, 32.982 s; raw e033f0790594aee48a9c8701d8725e2fda26c5e0b19349e78fbadd93425ce7fa).
Final changes after the normal/race freeze are comments, evidence and the
selected roadmap record only; test assertions/logic remain exact.


## Accepted integration reconciliation (2026-10-20)

The pending-integration statements above are preserved historical state.
Task `t-02a1f9b2` was accepted and integrated: commit
`6ea40ad278186438ba498dda1720ce3e7f04ca99` entered integrate7 through merge
`e88b30c3bd7850aad4032d85483975eda2aa576f` and accepted main
`865335c8393ed236c064201850bd56c208c83ccf`. All are current-main ancestors.
The identity, planning and real-process-identity helper files, and their
pre-reconciliation design text, still match the accepted commit's bytes.

Retained `cm-swarm-fixture-bounds-20261015/READY.json` and its commit receipt
bind the current-source delayed REDs, matched controls and semantic omission
countercontrols above. The normal coherent commit completed naturally in
24.938 seconds. The complete focused admission family passed 61 identities
normally and the same 61 under race, with no failures or skips; the stable
Mission-ID E2E gate passed one named test. The author did not run a full suite;
coordinator integration is established by Git ancestry, not converted into an
author full-suite claim.

Closing this missing integration record requires no new source treatment or
rerun. The synthetic Darwin mechanism, ordinary held-child evidence, real
150 ms waits, twelve retries, exact typed refusals and provider tripwires are
preserved. The 60-second identity fixture context remains distinct from a hard
wall-clock deadline for synchronous process/lock work. Historical raw REDs,
unknown ambient cause, collective same-PID release limits and unestablished
escaped-descendant closure remain disclosed. No live provider, native app,
installation or arbitrary-load guarantee is claimed.
