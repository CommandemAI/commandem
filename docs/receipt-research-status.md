# Receipt research: current-source continuation

2026-11-09. **Readiness failed; the full study is not complete.** This is a
private, unpaid continuation of the approved receipt design, not a security
certification. Product source is the post-talk candidate through `2f258555a`;
this unit adds instruments, a per-instance DEBUG isolation seam and a design proposal; it does not repair receipt behavior.

The [330-cell index](receipt-research-matrix.csv) contains every original
30-fault × 11-surface coordinate. Current coverage is 33 narrowly scoped
passes, 11 named-gap observations, 18 silent disclosures, 14 failed criteria,
one contradictory projection, two information-loss observations, 54 raw
payload observations, 20 limited controls and **177 UNRUN cells**.
These categories are not a success rate. A queue's live phase, cost precision,
receipt completeness and a Verified outcome are separate claims.

## S2: failures and disclosure

| Criterion | Verdict and evidence |
|---|---|
| Real healthy pipeline and treatment delivery | PASS: private real CLI, fixed local fake provider, exact task/argv and emitted-event witnesses; healthy completion and verify passed. |
| Instrument can detect acquittal | PASS: source-overlay mutant ignores `is_error` in both real parsing paths. The strict oracle exits 1 and identifies false success in exit, queue, receipt reason and Debrief. The outer measurement test passes because it caught the mutant. |
| Provider errors never become completion success | PASS in the four measured CLI readers for `is_error`/success, lost result and provider death; failed-verifier control also refuses success. Not a claim about all UI surfaces or native-provider hook failures. |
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
| Inbox/attention/notifications | Actual Inbox payload contains each measured provider failure. Attention payloads were captured without extrapolating a receipt-integrity guarantee. Six native refresh/decision tests qualify 21 refreshes and 63 captured-payload replay calls. Four failure payloads become feed/count rows; an explicitly derived review kind produces one intercepted request, while run rows are excluded from this producer. ProgressWatch and OS delivery remain UNRUN; no owner App or window was used. |
| Generated hook and broken-hook disclosure | Three real generated-hook controls qualify first: short read quiet, advisory warning and malformed payload deny. Under two actual fault overlays (missing executable / literal -9 hook crash), declared fake-provider reported-error controls refuse success. Stderr-only and silent-success policies yield 16 false-success observations across four fields. This is a failed bounded disclosure criterion, not proof of native-provider hook behavior. |
| Complete matrix and zero critical false-success cells | NOT MET. Critical storage/disclosure failures exist, and 177 coordinates have no qualified current control. No universal failsafe claim or regression-gate completion. |

The independent reader sample has 21 fault/reader observations; its broad
oracle found 12 silent or success-looking cells. That count must not be
reported as 12 forged Verified outcomes. The extended capture has 75 actual
CLI payloads (15 cases × five surfaces), including healthy and failed-verifier
controls. Three focused native methods consume those real JSON bytes across
Overview, Usage and grouped Run Reports, including wrong-project and malformed
payload opposites. They prove adapter/state correspondence only, not mounting,
pixels, click routing or OS delivery.

## Follow-up controls and limits

- **Receipt lock contention:** 16 actual CLI reads pair the receipt lock with
  an unrelated-lock control. Six readers wait on the held receipt lock and
  finish after release; Overview and live queue do not acquire it. Actual file
  descriptors and nonblocking lock opposition witness treatment. This is not
  an automatic deadline or lock-holder recovery guarantee.
- **Physical scope:** seven owned-root observations run actual gate evaluation
  and commands. A lexical in-root symlink can name outside-sibling content;
  a symlink cwd executes in its resolved location. Literal traversal is
  rejected. Distinct sentinel/hash controls identify delivered roots; there is
  no arbitrary-owner-file access or OS isolation claim.
- **Future agents store:** schema_version=999 is the actual store field. Three
  receipt/run readers plus five surface payloads leave it unchanged. Queue
  warns that reconciliation cannot rewrite newer state; the other reads
  succeed without a version warning. Read tolerance does not prove mutation
  compatibility, receipt-schema support, or future fields surviving rewrite.
- **Progress watcher:** four additional native tests execute its actual private
  tick 12 times over queue replays. Captured done/failed terminal bytes follow
  explicitly derived executing predecessors; one done and two failed requests
  are intercepted once, while startup/repeat/killed opposites stay quiet.
  This qualifies the transition producer, not an observed provider lifecycle,
  background cadence, reference field, rendered badge or OS delivery.
- **Notification retention gap:** malformed stdout with exit zero keeps the
  prior inbox and seen observations. Valid empty JSON with controlled exit
  one is accepted as absence, clearing both. Passing characterization is a
  failed retention property, not a safety pass. The actual corrupt-run-store
  warning payload also yields an empty feed/count. The fixture uses private
  executable replays, memory preferences and a DEBUG directive-poll override;
  it does not exercise authorization, OS delivery, pixels or clicks.

## S5: durability

| Criterion | Verdict |
|---|---|
| Retain history beyond the old cap | PASS: actual append/strict-read retains 1,201 unique records across three segments. Segment modes are 0600. Earlier silent cap was already repaired; no duplicate product fix here. |
| Backup/restore and fresh reader | PASS for the explicit copy of every segment: a fresh process reads exactly 1,201, no gap. A wrong-root fresh reader returns zero and is rejected by the count oracle. Not a GUI relaunch or filesystem power-loss test. |
| Concurrent appends survive | PASS: eight concurrent goroutines retain 800 unique records; separately, **two independent processes** append 300 each and retain 600 unique records across rotation. Both child waits succeed. |
| Corruption is detectable without losing survivors | PASS at strict core: a torn trailing record names a gap while all 1,201 complete records survive. |
| Downgrade does not lose old records | FAIL for the pinned historical artifact: the same 500-record seed plus one real fake-provider run retains only 500 and drops seed-0000. Current binary retains all 501. The historical artifact is Go 1.27.2, revision 5f3eb6bb213e, **modified=true**, digest 67c7efd7a1c3624824f3f359338f6a1e36f8f0e543dd35cbee8ae54979e02fa8. This identifies bytes, not an exact clean-source contrast or every old writer. |
| Future schema/unknown fields survive rewrites | FAIL for one exact historical field boundary: an archive of a293ec3d6a2dfeeafd749e0adc589be9d6ba8926 plus one guarded library harness loads and rewrites current schema-2 state, stripping the defined session_recovery field while retaining the run. Current writer preserves it; both current and historical writers refuse schema-999 mutation without changing bytes. The archive and sole added harness are separately hashed. This is distinct from the dirty historical CLI artifact above. |
| sync-state carries receipt evidence with runs | FAIL against full-history sync expectation: actual private setup links/transfers agents.json but excludes receipts and archives. Local receipt bytes stay intact. No real iCloud transport was exercised. |
| Rename preserves attribution | Record survives, attribution fails honestly: actual registry rename on the same folder changes owner from BeforeRename to unknown with an explicit unregistered-project reason. No invented new owner. |
| Pruning/removal/relaunch | Actual private Candidates/Lookup/removeWorkbenchState path removes one eligible clean landed workbench; dirty and unlanded opposites refuse. All three receipt records survive byte-identically, with removed ownership explicitly unknown. This is not the complete prune CLI, lsof admission or age policy. A fresh-process ReconcileStaleRuns sample preserves the live PID/start, fails a naturally exited executing worker with its cause, and requeues a naturally exited quota waiter retaining reset/session; all three shell workers exit naturally through stdin EOF. It does not append completion receipts or prove App/provider relaunch. |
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
Follow-up originals, independent grades and process receipts are separately
indexed under `extension-r2/INDEX.json`; the original index is unchanged.

Invalid attempts stay excluded: the first restore child was re-isolated by
TestMain and read zero; the parent initially checked only its exit. A tightened
one-record count oracle went RED before the child applied the guarded private
state after TestMain; one-record/empty-root opposites then passed. The original
durability report is retained as INVALID, alongside the qualified successor.
The initial gate-corpus fixture had a ControlOutcome/string compile mismatch.
The receipt-only Replay attempt had no queue identity and is invalid for that
reader. The first self-kill arm exited 86 through a racing fallback rather than
proving signal delivery; the corrected successor requires literal -9. These
are instrument corrections, not waived product failures. The hook pilot also
stopped before provider launch when a deep TMPDIR exceeded the Unix socket
bound; a fresh short owned temporary directory with an explicit byte-length
guard then qualified the same three controls. Two preparation-guard attempts
were invalid (unborn fixture HEAD and literal/canonical scratch comparison);
the corrected private fixture passes the unchanged exclusion/refusal controls.
The first fresh-process
recovery admission also refused because the persistent study and TMPDIR were
owned siblings. Its successor admits only the exact owned0700 study fixture,
retains both original and corrected logs, and does not alter reconciliation.
After that run, a Unix build annotation was added to keep Windows compilation
honest; executable and pre-annotation source hashes remain separately recorded.

Remaining work is explicit: finish the 177 UNRUN S2 cells with independent
healthy/bad controls (including hook failure, downstream workspace and
symlink routing, and real notification delivery); implement/qualify the
missing S1 trust arms; exercise remaining S5 lifecycle cases. Preserve the
observed negative results before any separate product fix. Paid phases and
the real-use S4 study remain outside this unit. The queue research task stays
open; passing its report-file existence check does not close these criteria.

Reproduction and limits: [instrument README](../scripts/receipt_research/README.md).
