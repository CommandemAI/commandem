---
mission_id: m-065a6f45
---

# Mission 751: private create-only archive storage

## Trigger, evidence and mechanism

The accepted portable preview has reviewed plans and generated inert archive
bytes, but its destination states are caller declarations. No external archive
store exists. Generic store helpers overwrite destinations and create public
parents; they do not establish private import ownership.

This unit adds actual read-only observation and explicit create-only apply under
one fail-closed importer lock. It accepts an explicitly supplied, existing,
canonical private storage root outside Git. No support resolver, source-file
discovery, credential resolver or executable is invoked.

## Frozen criteria (before implementation or controls)

- S1: construction and observation write nothing, including on missing roots;
  absolute canonical ordinary roots are required, with current-user ownership,
  0700 directories and no symlink/Git ancestry. Unsupported platforms refuse.
- S2: wrong review/source/mapping/destination/root state refuses before archive
  installation. Apply reconstructs real observations and calls the existing
  Plan.Recheck under a validated 0600 fail-closed lock. Incognito and unknown
  retention modes refuse; Strict permits inert local retention.
- S3: apply publishes exactly reviewed normalized bytes without replacement.
  All owned directories/files are 0700/0600. A calibrated ownership-guard
  omission must fail on actual equal-byte foreign occupancy.
- S4: owned no-ops require validated per-item commit provenance, identity and
  content, not a payload owner string. Foreign, edited, replaced-even-with-equal-
  bytes, symlink, hardlink and unsafe-mode occupants survive unchanged.
- S5: bounded private intent and per-item commits record real outcomes. Injected
  interruption before publication, after publication and before final outcome
  must retain honest partial/pending evidence. A reused operation digest refuses;
  a new reviewed preview can no-op only genuinely committed unchanged items.
- S6: two cooperating writers cannot overwrite or double-claim an artifact;
  lock failure/collision refuses. Ownership intent/proof corruption and future
  schemas fail closed. Reads and writes have independent byte/count bounds.
- S7: receipts/errors expose generated hashes, indices and categorical outcomes,
  not titles, bodies, source paths or raw OS errors. Source snapshots stay
  unchanged; no raw source copies, rule activation, native sessions, registry,
  Memory/search eligibility, model calls or attachment fetches are introduced.

Controls use synthetic temporary directories and exports only. Known-good
materialization, fresh reviewed no-op and Strict retention must pass. Known-bad
state and compiled guard omissions must actually fail; compile/loader errors do
not count as evidence. Run complete package/race, unfiltered CLI/e2e, vet/build,
normal applicable hooks and immediate normal workbench land before acceptance.

### Review counterexamples, specified before running

The initial source review identified two concrete discrimination cases. Legal
whitespace in many individually bounded operation intents must consume the
actual aggregate read budget, not merely the shorter canonical re-encoding.
Seventeen real committed items with 512 KiB intents must refuse read-only
observation as `storage_bytes`. A foreign target inserted at the actual
before-publication boundary must survive a no-replace collision; its receipt
must remain `not_attempted`, not claim importer `installed_pending` ownership.
These controls must produce intended semantic failures before correction.

## Limits

This is a cooperating-current-user filesystem boundary, not protection against
a hostile same-UID process racing every syscall, cloud backup or manual export.
Atomic individual publication does not make the multi-item operation atomic.
Interrupted operations preserve evidence and refuse automatic replay; automatic
recovery and owned destructive rollback remain separate unfinished work. No
CLI/UI import consent, real vendor-export certification, raw-export retention,
native continuation, provider capability or live migration claim is made.
Existing manual backup may include support-state imports; no universal no-egress
claim is made. Original Mission 751 tasks remain open.

Ownership observation validates intent and per-item proof records; it does not
consult the later `complete.json` receipt. This permits already-committed items
to retain honest provenance after a before-completion interruption. File identity
includes device, inode and modification time, plus independently verified content;
this is not an inode-generation or hostile timestamp-forgery certificate.
Runtime controls qualify the current Darwin filesystem only; Linux/other platform
compile checks are not physical filesystem certification.

## Measured effect and confidence

The initial two review controls compiled and failed for the intended reasons:
the padded aggregate metadata was admitted, and the foreign pre-publication
collision was mislabeled `installed_pending`. The correction limits each read
by the remaining actual byte budget, charges original JSON bytes, and distinguishes
known pre-link refusal from post-link uncertainty. Both restored controls pass.

Separately, temporary omission of commit provenance and `Openat`'s `O_NOFOLLOW`
produced exactly two intended failures. The exact guards were restored before
all final tests. No omission source is part of the implementation.

| Criterion | Normal-package verdict | Delivered evidence |
| --- | --- | --- |
| S1 | PASS | Actual zero-write tree comparisons, missing/root/Git/alias/mode refusals |
| S2 | PASS | Fresh byte/mapping/attribution drift; actual root replacement; retention modes |
| S3 | PASS | Exact reviewed payload readback, private modes, two compiled omission REDs |
| S4 | PASS | Foreign equal bytes, changed content, distinct equal-byte inode and same-inode mtime drift |
| S5 | PASS | Before-publish/after-publish/before-complete interruptions, truthful receipts, no replay |
| S6 | PASS | Actual two-store lock contention, lock invalidation, corrupt/future records, exact/one-over and padded aggregate limits |
| S7 | PASS | Original synthetic files unchanged; receipt/error content canaries absent; inert-only API |

Final frozen normal and race packages each passed 335 checks with zero failures
or skips. Normal package times were 21.251s (core) and 0.732s (Cursor); race
times were 442.170s and 33.281s. The unchanged pre-existing exact 8 MiB preview
fixture dominated the race run; no timing is treated as a field-performance
certificate. An earlier intermediate run passed 334 checks before the last
same-inode modification control was added; it is retained but not the final-
source acceptance receipt. Independent code and filesystem review found no
remaining in-scope blocker.

Complete unfiltered CLI: 2938 PASS, zero failures/skips, 45.815s. Complete e2e:
702 PASS, zero failures, six existing skips, 83.418s. The named skips were
`TestRouteDeterministic`, `TestSiteDocsBrowser`,
`TestSiteDocs637LocalStarterSearch`, `TestSiteLaunchBrowser`,
`TestSitePolishBrowser`, and `TestSiteReferenceOfflineBrowser`. Repository vet
and build passed. Eight Go source/test hashes remained exact across these gates
and the whole-base fast-forward from `eaef7ac8` to `9da1964c`; their dependency
owners were unchanged. Owned WIP backup `0d8560b7a967d47521b1641ff1610d390cb89214`
is retained. Later accepted Swift/roadmap-only dependencies do not alter this
package's tested bytes.

Logs and source pins are retained under
`/private/tmp/commandem-751-store-evidence.pLRZQK/`, including both authentic
review counterexample REDs, both omission REDs, and restored final runs. Normal
commit hooks and immediate workbench landing remain the final shipping gates;
installation is explicitly DRYRUN. These local controls do not certify real
vendor-export fidelity or a live migration.

## Next useful boundary, not implemented here

Expose an explicit portable preview mode on the existing import command, with
a bounded read-only adapter for only the selected source files. Ordinary CLI
startup cleans abandoned Incognito state and loads dotenv/preferences; portable
preview must route before those effects, including malformed/blank invocations.
Preserve the native import JSON contract and do not join native History/Memory.
An absent private root must refuse without an actionable digest. Explicit root
provisioning and subsequent new review, CLI apply consent, automatic interrupted-
operation recovery and owned rollback remain separately unfinished work.
