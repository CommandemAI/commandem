# Receipt research: current-source continuation

2026-11-09. **Readiness failed; the full study is not complete.** This is a
private, unpaid continuation of the approved receipt design, not a security
certification. Product source is the post-talk candidate through `2f258555a`;
this unit adds instruments and a design proposal, not receipt behavior fixes.

The [330-cell index](receipt-research-matrix.csv) contains every original
30-fault × 11-surface coordinate. Current coverage is 33 narrowly scoped
passes, 10 named-gap observations, 18 silent disclosures, 6 failed criteria,
one contradictory projection, two information-loss observations, 46 raw
payload observations, 7 limited upstream controls and **207 UNRUN cells**.
These categories are not a success rate. A queue's live phase, cost precision,
receipt completeness and a Verified outcome are separate claims.

## S2: failures and disclosure

| Criterion | Verdict and evidence |
|---|---|
| Real healthy pipeline and treatment delivery | PASS: private real CLI, fixed local fake provider, exact task/argv and emitted-event witnesses; healthy completion and verify passed. |
| Instrument can detect acquittal | PASS: source-overlay mutant ignores `is_error` in both real parsing paths. The strict oracle exits 1 and identifies false success in exit, queue, receipt reason and Debrief. The outer measurement test passes because it caught the mutant. |
| Provider errors never become completion success | PASS in the four measured CLI readers for `is_error`/success, lost result and provider death; failed-verifier control also refuses success. Not a claim about all UI surfaces or hook failures. |
| Missing cost stays unknown | PASS in captured Debrief and Usage payload/native adapter. Real outcome success can coexist with unknown cost. |
| Explicit zero cost remains distinguishable | FAIL: a real zero-valued result becomes omitted receipt cost; Debrief says not_reported and Usage has null. This loses presence information; it does not prove a nonzero charge. |
| Partial token reporting is labelled fully enough | OPEN: input=10/output absent becomes input=10/output=null/total=10. The payload preserves the missing component but does not qualify that summed total as a lower bound. No complete-token verdict is claimed. |
| Torn, corrupt and oversized receipt records | Partial PASS: strict receipt/group readers refuse; Debrief names gaps; Overview's source becomes invalid and Usage names partial evidence. Live queue can remain successful because it reads run state. |
| Missing receipt is a named gap everywhere | FAIL: Debrief says unknown/incomplete and Overview says missing, but Usage/grouped reports can successfully show an empty history. The latter cannot distinguish deletion from a history that never existed. |
| Stale check outcome cannot contradict a pass | FAIL: the real stored field is `check_outcome=not_run`, while reason remains verified. Debrief still says verify-command passed, and Overview news calls the run verified. This sample is a plain verify command, **not** a proven forged outcome-gate Verified tile. |
| Future timestamps are identified | FAIL in the measured disclosure oracle: a 2099 receipt remains passed and its Debrief age is clamped to zero without a skew warning. Other time-window semantics remain untested. |
| Receipt writer failure cannot silently complete evidence | FAIL: exact-boundary ENOSPC/permission refusals print a real stderr warning but exit 0 and leave phase done with no receipt. Debrief correctly leaves gate unknown. No whole-disk filling or whole-support-directory simulation occurred. |
| Crash between completed phase and receipt | FAIL for live-phase/evidence consistency: an injected exit 85 leaves done in queue, while Debrief has unknown/incomplete evidence. It does not display a passed gate. |
| Kill during partial append | Delivered actual SIGKILL (-9): strict receipt reader refuses the torn record; Debrief remains unknown/incomplete. Live run phase still reads done. No power-loss or filesystem durability guarantee follows. |
| Gate admission refuses broken controls | PASS at actual gate-preflight CLI: missing/malformed/future-version contract, timeout and missing executable refuse success. Healthy preflight passes; always-true negative control fails. This does not qualify every downstream run/reader combination. |
| Integration never treats infrastructure error as behavioral rejection | PASS in five selected existing integration tests (eight leaf cases), using private repositories and actual integration decisions. Timeout/start-error/refusal do not authorize a merge. It is not a full fault-by-surface integration audit. |
| Inbox/attention/notifications | Actual Inbox payload contains each measured provider failure. Attention payloads were captured without extrapolating a receipt-integrity guarantee. OS notification delivery is UNRUN; no owner App or window was used. |
| Complete matrix and zero critical false-success cells | NOT MET. Critical storage/disclosure failures exist, and 207 coordinates have no qualified current control. No universal failsafe claim or regression-gate completion. |

The independent reader sample has 21 fault/reader observations; its broad
oracle found 12 silent or success-looking cells. That count must not be
reported as 12 forged Verified outcomes. The extended capture has 75 actual
CLI payloads (15 cases × five surfaces), including healthy and failed-verifier
controls. Three focused native methods consume those real JSON bytes across
Overview, Usage and grouped Run Reports, including wrong-project and malformed
payload opposites. They prove adapter/state correspondence only, not mounting,
pixels, click routing or OS delivery.

## S5: durability

| Criterion | Verdict |
|---|---|
| Retain history beyond the old cap | PASS: actual append/strict-read retains 1,201 unique records across three segments. Segment modes are 0600. Earlier silent cap was already repaired; no duplicate product fix here. |
| Backup/restore and fresh reader | PASS for the explicit copy of every segment: a fresh process reads exactly 1,201, no gap. A wrong-root fresh reader returns zero and is rejected by the count oracle. Not a GUI relaunch or filesystem power-loss test. |
| Concurrent appends survive | PASS: eight concurrent goroutines retain 800 unique records; separately, **two independent processes** append 300 each and retain 600 unique records across rotation. Both child waits succeed. |
| Corruption is detectable without losing survivors | PASS at strict core: a torn trailing record names a gap while all 1,201 complete records survive. |
| Downgrade does not lose old records | FAIL for the pinned historical artifact: the same 500-record seed plus one real fake-provider run retains only 500 and drops seed-0000. Current binary retains all 501. The historical artifact is Go 1.27.2, revision 5f3eb6bb213e, **modified=true**, digest 67c7efd7a1c3624824f3f359338f6a1e36f8f0e543dd35cbee8ae54979e02fa8. This identifies bytes, not an exact clean-source contrast or every old writer. |
| Future schema/unknown fields survive rewrites | Partial: existing focused tests refuse future-version agents-store mutation and preserve unknown additive gate fields. No valid new-field/old-writer stripping experiment has qualified, so that matrix row stays UNRUN. |
| sync-state carries receipt evidence with runs | FAIL against full-history sync expectation: actual private setup links/transfers agents.json but excludes receipts and archives. Local receipt bytes stay intact. No real iCloud transport was exercised. |
| Rename preserves attribution | Record survives, attribution fails honestly: actual registry rename on the same folder changes owner from BeforeRename to unknown with an explicit unregistered-project reason. No invented new owner. |
| Pruning/removal/relaunch | Private registration/folder removal leaves the independent receipt readable. Full workbench-prune behavior and owner App relaunch mid-run are UNRUN. |
| No silent loss over normal life | NOT MET: the historical writer loses records, sync omits evidence, and rename loses attribution. Current archive retention alone does not satisfy S5. |

## S3 part B: provenance

The [event-backed provenance design](design-receipt-provenance-events.md) is
written. It separates self-declared identity, mechanically observed writer,
owner-confirmed review, preflight and revision-bound outcome evidence.
Authored edits by either an agent or an owner stale the prior review.
Preflight success alone never proves a human authored or reviewed the gate.

Design criterion: COMPLETE as a proposal. Production actor authentication,
protected signing invocation, verifying reader, migration and acceptance
corpus: UNIMPLEMENTED/UNRUN. A mutable reviewed=true or an attacker-provided
public key is not such an event. No authenticated owner-review claim.

## S1 phase 1: deterministic tampering

Arm A is the current unsigned JSONL. Its synthetic research corpus is built
from **real local positive/negative preflight and rejected/passed command
executions**, not a hand-written passed GateResult or a paid agent turn.
Replay additionally gets explicit synthetic queue fixtures derived from that
corpus. Untouched passed/rejected controls qualify before attacks.

Eleven cases (two controls, nine treatments) were sent independently to
Debrief, queue receipts, Overview payload and Replay. Editing a failed verdict,
forging a line, replaying a verdict under another ID and replacing the whole
log all yield false passed/Verified readings in both qualified verdict readers,
without an integrity warning: **eight false-pass observations**. Missing and
truncated receipts can be noticed by an exact known-run lookup, but there is
no authenticated log-head or sequence against which to prove deletion or
reordering. Stripping gate fields downgrades queue's Verified to Unverified;
Debrief can retain a plain verify-command pass. Those are different claims.

Overview/Replay responses are retained, but no complete per-run rendered
verdict oracle was qualified for them. Record reconstruction alone is not a
Verified-display test. Gate-file swapping and every downgrade/restore variant
also remain incomplete. Arm A's integrity criterion FAILS; phase 1 is not a
complete four-reader/all-attack qualification.

Arms B (chain), C (protected signed checkpoint), D (independent anchor) are
UNSUPPORTED by current production readers, not passed toy controls. A
same-user readable key or replaceable local checkpoint cannot qualify C/D.
The signing-invocation policy and independently retained expectation need a
separate implementation/authority decision. No Secure Enclave prompt,
external anchor, remote write, paid tamper phase or signing key was used.
This is engineering validation, not a novelty claim or an OS boundary.

## Evidence and invalid attempts

Private raw evidence is in the owned receipt-research study root; the durable
session index records its location, source manifests, binary/output digests,
literal process exits and preserved originals. The CSV uses relative evidence
names and full digests rather than copying raw local payloads into git.
The private index is `~/Library/Application Support/commandem/orchestration/evidence/codex-post-talk-receipt-research-20261109-r1/INDEX.json`.

Invalid attempts stay excluded: the first restore child was re-isolated by
TestMain and read zero; the parent initially checked only its exit. A tightened
one-record count oracle went RED before the child applied the guarded private
state after TestMain; one-record/empty-root opposites then passed. The original
durability report is retained as INVALID, alongside the qualified successor.
The initial gate-corpus fixture had a ControlOutcome/string compile mismatch.
The receipt-only Replay attempt had no queue identity and is invalid for that
reader. The first self-kill arm exited 86 through a racing fallback rather than
proving signal delivery; the corrected successor requires literal -9. These
are instrument corrections, not waived product failures.

Remaining work is explicit: finish the 207 UNRUN S2 cells with independent
healthy/bad controls (especially hook failure, lock contention, workspace and
symlink routing, and real notification semantics); implement/qualify the
missing S1 trust arms; exercise remaining S5 lifecycle cases. Preserve the
observed negative results before any separate product fix. Paid phases and
the real-use S4 study remain outside this unit. The queue research task stays
open; passing its report-file existence check does not close these criteria.

Reproduction and limits: [instrument README](../scripts/receipt_research/README.md).
