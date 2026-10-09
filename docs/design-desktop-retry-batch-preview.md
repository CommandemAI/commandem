---
mission_id: m-bf5eb082
---

# Desktop selected retry preview

Trigger: the selected-retry CLI dry-run is landed (9634f17d), while the desktop
inbox exposes only retained evidence. Mechanism: the new read-only selector has
no desktop entry. This slice forwards an explicit bounded inbox selection to
that owner; it never derives retry policy or adds a delivery action.

## Affordance ledger written before implementation

- The inbox keeps its selectable document and existing refresh/close controls.
  An explicit “Preview first N retries” action selects the first at most 20
  entries in that displayed inbox order. This is an explicit prefix, with no
  silent skipping, inferred proof, background preview or checkbox row stack.
- Every selected entry must carry exact operation/binding/revision and uniquely
  named valid preview/review/payload digests. Missing, ambiguous or invalid proof
  produces a visible unavailable state before CLI execution. The inbox can be
  refreshed before selecting again.
- A separate read-only sheet shows selected/inspected/omitted counts, observation
  time, each exact identity and proof, owner disposition/mechanism, attempts and
  effective deadline. “Elapsed” is visibly an observation, not delivery approval.
  It contains one selectable, noneditable TextKit document; there are no apply,
  provider, individual-review or bulk-delivery callbacks in this slice.
- Failed or incompatible reads clear stale results and display fixed content-free
  diagnostics. “Retry preview” repeats only the frozen selection, not a new
  inbox read or an inferred operation. A refresh and new explicit selection is
  required to review changed evidence. Disconnected state makes no command.
- Decode input is capped at 2 MiB. Rendering is independently capped at 20
  entries, 512 UTF-8 bytes per arbitrary field and 64 KiB total, with escaping
  of controls/bidi metadata and explicit bounding disclosure. Count and proof
  checks precede rendering; unknown metadata never becomes a successful review.

## Acceptance criteria and controls

1. The real sheet model forwards only `sync collaboration
   --preview-recovery-retries - --dry-run --json`, with an immutable schema-1
   request copied byte-for-byte from the first 20 selected inbox entries.
   A probe log must witness argv/stdin, prefix/count and repeat behavior.
2. Future/type/malformed schemas, missing/duplicate proof, substituted/reordered
   selection, inconsistent counts, unknown disposition/deadline or incompatible
   mechanism refuse. One substituted-selection control must fail when that
   equality guard is deliberately omitted, then pass on exact restoration.
3. Failures clear prior results; retries repeat the same frozen request. Single
   flight and disconnected controls perform no extra request. Raw CLI content
   canaries cannot appear in decoded values, diagnostics or rendered text.
4. An off-screen window at (-10000,-10000) mounts exactly one selectable,
   noneditable scrolling text document. Large combining metadata and escaped
   controls exercise independent field/count/total render caps.
5. Deterministic result and unavailable snapshots are visually inspected. The
   full normal unfiltered Swift hook, including complete SnapshotTests, must
   pass before immediate workbench land. No live provider/app action is needed.

## Confidence boundary

The CLI owns review/deadline decisions. The sheet does not certify delivery
health, authorize retry, repair conflicts or complete Mission 615 task 3.
The running app is not installed or restarted by this source validation.

## Verification record

Criteria 1–4 passed: seven new focused checks plus six existing inbox checks
passed on the e7006372 integrated tree (13 tests, 7.266s). Probe calls witness
the exact read-only argv and frozen stdin across success, failure, incompatible
response and recovery. Prefix selection is capped at 20 and missing/duplicate
proof refuses without skipping an entry. Single-flight and disconnected cases
produce no extra read. All owner dispositions preserve missing deadline evidence
as unknown. Content canaries never enter diagnostics or the decoded document.

The compiling equality-guard omission made the substituted-proof and reordered
selection assertions fail, exactly two failures in the intended test. Source
was restored byte-for-byte before the green run. This red result qualifies the
instrument; it is not a shipped relaxation of the selection contract.

The off-screen probe mounts one selectable, noneditable scrolling text view
and selects text. Its independent combining-scalar, escaping, entry and total
byte limits pass. Two real raster states exceed the nonblank floor and were
visually inspected at (-10000,-10000). The first raster helper lacked the normal
snapshot window background and settling time; it now matches those harness
conditions. Its unavailable state also exposed a compressed content region
that centered the header/footer vertically. Giving the unavailable region the
remaining height pins both to the sheet edges; corrected pixels show readable
Retry preview / Preview again / Close controls without clipping.

Upstream composer fix e7006372 was integrated before the final controls with
all owned source/test bytes verified after exact-stash restoration. Its source
paths are disjoint from this change. Criterion 5 passed: the normal unfiltered
Swift commit hook completed, including the full SnapshotTests subprocess and
both new required PNG assertions. The actual full-harness inbox entry, result
and unavailable state were also copied and visually inspected while that
subprocess continued through the remaining cases. Secret, roadmap and
workbench gates passed. Workbench commit a11c3cc3 replayed over the disjoint benchmark export unit
14f87986 and landed as 80b94406 with zero divergence.
Go hooks correctly skipped this Swift-only unit; its preceding CLI/core/e2e
gates are recorded in the selected-retry CLI ledger. All five criteria pass
within the stated local source boundary. No live provider, installation or app
restart has been used; the post-commit hook explicitly reported DRYRUN.
