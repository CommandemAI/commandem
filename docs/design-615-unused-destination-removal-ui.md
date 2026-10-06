---
mission_id: m-bf5eb082
---

# Reviewed removal of unused destination configuration

## Trigger, evidence and mechanism

Add destination now saves reviewed configuration, but the desktop inventory
has no safe removal control. A direct binding deletion would ignore retained
reviews, operations, receipts, conflicts and checkpoint activity. The new Go
removal boundary owns those decisions and binds approval to the complete
saved operations-file revision. Swift must render that decision, not invent
an independent definition of unused.

## Captured selection and authority

The root inventory supplies an immutable schema-1 request containing the
unique recorded binding ID and its exact stored contract digest. Older or
malformed catalog evidence cannot authorize a removal preview. The sheet
starts an explicit configuration-only review through
`--preview-binding-removal - --json`. It does not inspect destination files,
query a provider, send Note/Comment content, or change a default.

The shared bounded strict JSON reader captures the original returned plan.
The request must match the selected bytes. Schema, identifiers, strict
booleans, disclosures, denials, semantic plan digest and captured contract
identity are checked before display or confirmation. Missing-binding plans
are valid denied reviews, not empty successes. State proof is echoed, not
reconstructed without the operations file. No unused-state rule is duplicated
in Swift.

An allowed review requires a new explicit acknowledgement. Confirmation
passes only the original plan bytes and approved digest to
`--apply-binding-removal - --approve-digest ... --json`. A successful result
must confirm the same binding and review with `removed: true`. This removes
unused local configuration and its empty checkpoint, not content, files,
provider objects or credentials. Inventory refresh reuses the root's existing
coalesced read.

## Lifecycle and uncertainty

Preview and Apply are single-flight. Canceling or changing generation retires
the displayed approval and every late publication, without claiming rollback
of an already-started subprocess. Unacknowledged, denied or changed-selection
Apply cannot start a command. Apply failure or an incompatible receipt is
unconfirmed: the plan is retired and the operator must refresh/review again.
It is never reported as proof that nothing was removed.

A started Apply whose own Task is canceled also retires its approval and
reports uncertainty. Closing the sheet invalidates the generation instead,
so an obsolete sheet cannot publish either a late success or a late error.
Neither path promises that canceling a local view rolls back its subprocess.

## Acceptance written before implementation

- Authentic Go allowed, used and missing-binding preview vectors decode and
  preserve their original artifact bytes and exact selection correlation.
- Tampered disclosure/digest, changed request/ID/contract digest, unknown or
  duplicate fields, numeric booleans, trailing documents and unsupported
  numeric versions refuse before Apply. Rehashed wrong-identity controls
  distinguish correlation from mere digest consistency.
- Allowed plus explicit acknowledgement can apply once through exact flags;
  denied, stale, unacknowledged and disconnected controls cannot invoke Apply.
- Correct removed receipts succeed; wrong ID/digest/schema, false/numeric
  removed and failed transport remain unconfirmed. Held cancellation and
  single-flight controls prove no stale success publication or overlapping
  command.
- Read-only source wiring guards and actual root-owned review, denied,
  unconfirmed and removed screenshots precede acceptance with the normal
  full Swift/snapshot hook and independent review. No user-owned binding is
  removed by a test or inspection.

## Boundaries

Root owns the inventory and catalog contract-digest projection, panel wiring,
shared-reader visibility, snapshots and Mission records. This slice owns only
new removal model, value UI, focused tests and this linked design. It does
not add editing, recovery of used destinations, mobile/device certification,
installation, restart, provider inference, research or deployment.

The shared reader's limits remain 2 MiB and depth 64, with only numeric schema
version 1 accepted by digest canonicalization. Selection IDs and displayed
configuration references are at most 4,096 UTF-8 bytes; disclosures and denials
are capped at 24 entries each and 16,000 combined bytes. These are format
refusal budgets, not evidence of calibrated ergonomic or device limits.

## Focused evidence and retained negatives

The Go worker's actual `TestBindingRemovalDigestVectors` produced the three
independent schema-1 proofs consumed here: allowed review
`sha256:170213b1ee9d3852eb16cffc07c9ca0d4271e65c7768b73db29cd7e981f2d860`,
retained-receipt denial
`sha256:18c1a8dcb59c40e7e42431d02d2b4c1e31f7abc743977cbeb439d4bf7078edc2`,
and missing-binding denial
`sha256:d467fc605a8f6fc1f8d399aa26cf1fc0fad5d6b12c671e072ac734dcf24ccbb3`.
Their synthetic paths and account references contain no real credentials or
user-owned state. The checkpoint identity is the existing
`capability:collaboration:<binding>` identity, not a new native convention.

An isolated Foundation package compiled byte-identical production model and
tests against the root's shared-reader visibility change. Its transport stub
fatally refuses a default CLI launch, so every operation uses injected output.
The first compile exposed implicit `catch` error shadowing; the second exposed
actor-isolated fixture helpers. Both failed compiles were retained and fixed
without weakening their controls.

The first 19 controls passed. A separate bounded original-source control then
convicted a real draft bug: SHA-256 `8e1761c7ac684be3a9706457fb65bed9290c8953854779ca24dd1e37d2a8850b`
returned on Task cancellation before retiring started-Apply approval. It
failed three assertions in one test (0.062 seconds). The same test bytes passed
after splitting generation rejection from canceled-task uncertainty; all 20
controls then passed with zero failures and zero skips (0.042 seconds).
An earlier attempt at that RED test itself waited for an intentionally held
retry; only its identified temporary XCTest process was stopped. The retry
was bounded before the accepted RED run, and this harness error is not hidden
or counted as the accepted regression result.

A deliberate temporary digest-guard mutant accepted altered disclosures and
a false supplied digest. The unchanged refusal test failed both assertions
(one test, 0.081 seconds), proving it can distinguish a missing digest check.
Restoring byte-identical production source restored all 20 tests to GREEN,
zero failures and zero skips (0.058 seconds). No mutant was placed in a
registered workbench or committed. Focused logs remain in the private
`commandem-615-removal-check` temporary evidence directory.

Actual SwiftUI typechecking, native snapshots, full mandatory hook, commit,
landing and inventory wiring belong to the root's one integrated gate and
remain pending at this handoff. Source wiring checks do not prove real pointer
input or device behavior. No local user destination, provider, installed
binary, experiment or app session was changed by these focused checks.
