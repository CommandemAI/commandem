---
status: verified
mission_id: m-065a6f45
---

# Exact-operation read-only archive inspection

## Trigger, evidence and mechanism

The owner asked to continue the roadmap after explicit setup landed as
be631cde/8aef7df1. Reviewed generic and Cursor writes already persist bounded
intent, per-target commit proof and historical completion, but provide no
read-only diagnostic for an exact apply operation. A returned installed_pending
outcome is not reconstructable from disk: a target without proof might be a
foreign equal-byte file. Staging nonces are not recorded in intent. Inspection
must report that uncertainty, not invent recovery or importer ownership.

Source inventory at accepted whole5299137c found the existing ArchiveStore,
strict journal decoder, root-bound intent/proof formats and no-follow bounded
reader owners. Existing openLock creates and syncs a file; it cannot be used
by a zero-write diagnostic. Completion receipts are historical, not authority
over present bytes. No new on-disk format, writer, ownership or import token.

## Frozen bounded contract before implementation

`ArchiveStore.InspectOperation(ctx, operationID)` returns
`ArchiveOperationInspection{OperationID, CompletionRecorded, Items}`. Each
`ArchiveOperationInspectionItem` has Index, ArchiveID, Disposition, State and
optional OwnershipOperationID. Declared disposition remains
create/already_present/duplicate. Current State is exactly absent,
unverified_present or owned_matching. OwnershipOperationID is emitted only
for owned_matching and is the actual proof's validated creating operation,
which may differ from the selected operation for no-op/duplicate entries.
All identities are bounded generated opaque hashes; no paths, content,
source/profile names, proof payloads, mtimes or raw errors are output.

Operation selector is the actual apply receipt.operation_id/core Plan digest,
not preview review_digest or setup binding_digest. Their lexical shapes can
match; only exact selected-record lookup separates them. Reject nil/cancelled
context, invalid lowercase64hex operation ID or nil store before I/O. Open
only the existing selected private root via unchanged s.open admission.

New fixed-target OS-split openInspectionLock opens only existing
archiveLockName with O_RDONLY|O_NONBLOCK/no-follow. Require admitted/named/
opened ordinary current-user0600 single-link identity plus directory/root
checks; no creation, truncation, reads of lock contents, writes or Sync.
Missing/unsafe/busy/unsupported lock refuses without any fallback. Acquire
existing filelock.TryLock exclusively and nonblocking; validate held lock and
root before reading and after final observations, still under the lock.

Read exactly selected intent.json and optional complete.json, plus generated
selected targets/proofs and their exact referenced creating intents. No tree
scan, stage enumeration, recovery, replay, mutation or cancellation of writers.
Reuse strict typed decodeStorage/readArchiveIntent: known versions, matching
root and operation, sequential indices, generated destinations, bounded hashes
and dispositions. Reject malformed, future, mismatched or unsafe metadata;
never turn corrupt evidence into a successful empty result.

If completion exists, strictly validate ArchiveApplyReceipt against selected
intent: actual operation, Complete=true, exact item count/order/archive IDs,
and created/already_present/duplicate outcomes matching dispositions. Its
validated presence sets CompletionRecorded only; no current complete flag.
A removed target is absent, not not_attempted. A target without proof or with
changed identity/content is unverified_present. owned_matching requires a
valid proof bound to a root-valid creating intent item, exact destination/
archive ID and hash, plus current target identity and hash matching proof and
selected intent. Wrong actual bytes never inherit a historical receipt grade.

Two bounded passes collect exact file-presence/identity/hash observations;
compare them while still holding the lock and discard the entire result on
drift. Each pass has independent8MiB payload and8MiB metadata aggregate
budgets; selected intent/completion <=512KiB, each proof <=8KiB, <=256 items.
Charge actual delivered read bytes including whitespace and seed referenced
intent cache with selected intent. To retain unchanged readArchiveIntent as
the sole semantic validator, each distinct intent is read by that owner and
corroborated once by the vector reader, requiring matching strict typed value
and length. Both deliveries are charged; no hidden double-read budget. Cache
each referenced operation; proofs/completion/payload read once per distinct
path in each pass. No unbounded alias reread or metadata reparsing. This
implementation accounting is frozen before any control run, not a relaxed
budget in response to a failed fixture.
Package-private fixture hooks can observe admission and mutate after_read;
public callers and environment cannot enable them. Return zero object on any
error/cancellation, never partly certified rows.

CLI is `commandem import --inspect-archive ROOT --operation-id HEX64 --json`,
standalone before both startup owners. New response
commandem.archive-operation-inspection/schema1/mode=read_only/inspection.
No stdin/request read, source selection, default/root resolver, accounts,
registry, preferences, dotenv or provider actions. Like accepted read-only
previews, no retention privacy mode is required or resolved: Standard/Strict/
Incognito environments stay untouched and gain no new retained state. Writer
privacy flags/mixed modes refuse before I/O. Unknown/invalid invocation or
malformed selector returns fixed stderr/empty stdout; errors during observation
also return fixed content-free refusal/empty stdout, not partial JSON. All
import-family classifiers consume both new string operands even '-', '--' or
'import'; literal-- and unrelated verbs keep their existing boundaries.

The lock provides coherence among cooperating writers only, not hostile
same-UID atomicity/ABA, post-unlock freshness, cross-file transaction, ACL or
rollback authorization. Reading may affect filesystem access time; zero-write
means no namespace/content/mode/mtime modifications, not an atime guarantee.
No live owner archive/profile is inspected; synthetic temp fixtures only.

## Preregistered controls and verdict requirements

| ID | PASS requirement | Delivered negative/control |
| --- | --- | --- |
| I1 | Pure context/selector admission; exact bounded metadata, no payload/path leak | Admission observer calibrated by healthy read; malformed/root/version/duplicate-key/budget controls refuse and preserve trees. |
| I2 | Existing-only root/lock, cooperative writer exclusion | Actual missing lock remains missing; separate writer descriptor blocks inspection. Omit acquisition and busy assertion must become RED. Held inspector descriptor also blocks an independent writer. |
| I3 | Current proof/intent/target ownership, not completion inference | Healthy committed and earlier-operation no-op/duplicate fixtures pass; changed bytes or equal-byte replaced inode is unverified despite historical complete. Omit actual identity/hash predicate and intended ownership assertion must be RED. |
| I4 | Honest interrupted/foreign uncertainty | Actual after_publish interruption reports unverified_present, absent targets are absent, before_complete proofs remain owned_matching with CompletionRecorded=false; no guessed installed_pending/rollback. |
| I5 | Complete stable snapshot or zero object | Actual payload/intent/proof/completion/root/held-lock retarget after first observations refuses; cancellation discards all rows. Two-pass/root/lock checks do not claim hostile atomicity. |
| I6 | Standalone CLI and real binary zero-startup/no-provider boundary | Calibrated dotenv and protected-tree controls; compiled execute/main omissions must produce expected startup-effects RED. Literal/family operands and mixed write modes do not fall through. |
| I7 | Content-free all-or-error output, actual selector separation | Real apply operation read succeeds; valid-looking review/setup digests with no selected intent refuse; converter cannot emit partial rows on error; Standard/Strict/Incognito fixtures gain no state. |
| I8 | Actual shipping/integration | Frozen source; restored affected/new-scope race/full unfiltered CLI/e2e/vet/build, normal hooks/immediate DRYRUN land, original/foreign roadmap preserved. |

Compile/fixture/preflight errors are not qualifying REDs; retain them separately.
Close only this bounded task after actual tests/normal land. Original recoverable
rollback, migration UI, vendor schemas/pilot, native history/resume and whole
Missions remain open.

## Delivered evidence and bounded treatment

Three parallel authors used only new private temp-backed files, with root
owning the existing routing and real-binary controls. Two independent reviews
covered the other authors' core/lock, CLI/routing and complete1060-line test
instrument. They found no concrete protocol or ownership blocker, but did
identify a delivered-byte budget edge before qualification.

At exact8MiB consumption, pass.read refused any uncached next path before its
filesystem read, including a physically absent tail that would cost zero bytes.
The frozen expected-healthy component control actually consumed8MiB separately
for payload and metadata, calibrated zero-cost cached reads, then delivered the
absent tail. It failed exactly two intended leaf assertions (three propagated
entries), natural exit1/1.245s, original core ff97bf98. Those files calibrate
the reader, not arbitrary raw files as valid journal schemas.

Only the exhausted-budget guard/probe changed: negative budget still refuses;
zero permits the unchanged bounded filesystem owner with a one-byte limit.
Absence/safe empty file stays at zero; any delivered byte over budget refuses
before observation/cache. UID/mode/link/no-follow, cancellation-before-cache,
metadata formats and successful-result8MiB caps are unchanged. The overflow
probe can occur only on a refusing call; it is not certified read allowance.
New core ad70c129 and the unchanged controls passed, including unsafe/one-byte
tails. The complete new-scope library/CLI/e2e treatment naturally exited0 with
231 PASS entries and no failures/skips at exact16 source/test pins.

Actual lock acquisition omission compiled and failed one intended busy-refusal
assertion after healthy inspection and independent descriptor exclusion were
calibrated. Current-identity/hash predicate omission compiled and failed two
intended ownership leaves (three propagated entries): changed bytes with same
inode/size/mode/mtime, and equal bytes with a distinct retained inode at the
same size/mode/mtime. Historical completion remained present in both. A normal
creating-proof chain is not enough to certify these changed current targets.

Execute-route omission compiled and failed one intended dotenv-startup
assertion. Actual-main omission used genuine accepted CLI preview/apply,
receipt.operation_id and protected-tree/fake-child calibration; it failed one
actual startup-effects leaf (three propagated entries) before parsing output.
All sixteen guarded source/test hashes were restored exactly before shipping.
No invalid/preflight/fixture failure has been substituted for a qualifying RED.

The fresh workbench began on5299137c and adopted WHOLEd4e688f2 before first
qualification, preserving all owned bytes, the new selected pending task and
outside751 raw/semantic records. Owned stash4dce70b9 is retained. Original
ArchiveStore writer/read helper files and all on-disk formats are unchanged.

## Evidence limits

Existing valued-prefix ambiguity outside the standalone grammar is not widened
or certified. E2E target drift also changes timestamps; stronger library
controls isolate hash/inode with preserved size/mode/mtime. Metadata256/257
entry controls are structurally valid mutations of genuine evidence, not a
256-task writer claim. Seven versus eight padded creating intents corroborate
both actual deliveries under the aggregate budget. Unique8MiB payload plus
aliases tests unverified opaque occupancy, not vendor-schema certification.

Inspection error paths emit no partially certified rows; a transport writer
can inherently fail after partial JSON bytes. Host-runtime descriptor/locking
behavior, not Linux/Windows runtime or hostile same-UID/ABA guarantees, is
qualified. Both snapshots measure only the locked observation interval and
authorize no future mutation. Missing targets/proofs and unverified occupancy
do not reconstruct installed_pending, not_attempted, staging ownership or
rollback. No owner archive, source history, provider/model, app, permission,
installation, restart or push action was part of qualification.

Private exact original/final/omission maps, raw logs and natural receipts are
retained at `/private/tmp/commandem-751-inspect-evidence.cs7MeS/`. Broad Missions
and original tasks remain open.

## Actual qualification, 2026-10-12

| Criterion | Verdict | Delivered evidence |
| --- | --- | --- |
| I1 | PASS | Context/selector admission observer calibrated by genuine committed reads; exact and over per-file/count/payload/actual-metadata budgets, strict duplicate/missing/future/mismatched fields and unchanged safe/unsafe trees. Exact-byte absent-tail defect was delivered RED then narrowly corrected, without budget or filesystem-guard relaxation. |
| I2 | PASS, discriminates | Missing existing lock remains absent; unsafe mode/type/alias/hardlink locks refuse without writes. Independently held writer descriptor blocks inspection; actual inspector-held descriptor blocks another writer. Acquisition omission produced one intended RED. |
| I3 | PASS, discriminates | Current target hash/physical identity and strict proof-to-creating-intent chain required; genuine prior-operation no-op/duplicates retain creating-operation identity. Isolated changed-hash and equal-byte replacement controls fail when actual comparisons are omitted. Completion remains historical. |
| I4 | PASS | Genuine writer before_publish/after_publish/after_one/before_complete interruptions inspected: missing target absent, unproved installed bytes unverified_present, proof-qualified incomplete operation owned_matching without completion. No reconstruction of returned-only outcomes or stage ownership. |
| I5 | PASS | Actual after_read payload/intent/proof/completion/root/held-lock byte/inode/presence changes plus context/hook interruption refuse with zero object and preserved post-treatment tree. Both vectors and final held-lock/root checks remain present. |
| I6 | PASS, both boundaries discriminate | Compiled execute credential-loader and actual-main protected-tree omissions failed their intended assertions. Exact restored canonical/legacy/equal/prefix binary checks, operation-only malformed selection and new/old string operands refuse before startup or retain zero effects. |
| I7 | PASS | Actual apply operation succeeds while real distinct review/setup tokens refuse exact-record lookup. Poisoned original exports/request do not affect archive-only reads. Converter drops all observation-error rows; successful and refusing calls preserve stdin/tree. No ambient Standard/Strict/Incognito state resolution or retention. |
| I8 | Test/build qualification PASS | All six shipping gates naturally exited0 on frozen sixteen code/test hashes, as below. Normal commit/hooks and immediate DRYRUN land are required next; actual resulting SHA/parent union/closure goes on the scoped roadmap/board and final resource receipt, not inferred from test output. |

JSON test entries include subtest parents, not only leaves:

| Gate | PASS / FAIL / SKIP | Natural wall seconds |
| --- | --- | --- |
| Complete new-scope library/CLI/e2e treatment | 231 / 0 / 0 | 30.659 |
| Complete `internal/platformimport/...` | 709 / 0 / 0 | 42.105 |
| New library/CLI scope race | 185 / 0 / 0 | 45.364 |
| Complete `cmd/commandem` | 3467 / 0 / 0 | 66.892 |
| Complete `test/e2e` | 1026 / 0 / 6 | 148.672 |
| `go vet ./...` | exit0 | 5.819 |
| `go build ./...` | exit0 | 1.319 |

Six ordinary e2e skips: TestRouteDeterministic, TestSiteDocsBrowser,
TestSiteDocs637LocalStarterSearch, TestSiteLaunchBrowser, TestSitePolishBrowser
and TestSiteReferenceOfflineBrowser. No new inspection control was skipped.
This is not full `go test ./...`, another-platform runtime or a live archive,
vendor export/pilot, data UI, recovery/rollback or cryptographic-owner certificate.
Only bounded task `t-ccd569cd` may close after actual normal integration;
original tasks and Mission751 remain open. Installation is explicitly DRYRUN;
no push or app restart is part of this unit.

Normal source hooks and source-pin verification first passed at unlanded
11d06345. The outer launcher split the final commit-message `-m` onto its own
shell command, exited127, and correctly did not reach land; the Mission trailer
was absent. That original commit is preserved at the owned backup ref. Correct
only the message and this causal ledger via normal own-commit amend, using a
private literal message file with actual `Mission: 751` trailer. No source/test
byte changed or qualification replay is required; landed history is untouched.
