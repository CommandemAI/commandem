---
mission_id: m-bf5eb082
---

# Exact project and saved destination Profile choices

## Trigger and observed mechanism

The accepted desktop Add destination sheet requires a manually typed project
and Profile reference. The app already has a read-only local project catalog
and the collaboration snapshot contains saved Local Markdown Profile
references. Hiding those values behind opaque text fields increases typing
and makes an unintended reference easier to review without noticing it.

The setup contract deliberately treats these strings as logical references.
An AI provider account Profile is not a Local Markdown credential Profile.
This slice must not invent an equivalence, prove sign-in, or bind a provider
account by displaying a familiar name.

## Bounded value seam

`CollaborationDestinationReferenceChoices` receives an optional project-name
array and optional saved Local Markdown Profile-reference array. Root-owned
panel wiring supplies those snapshots from the existing read-only catalog
paths. `nil` means unavailable, while an empty array means the read succeeded
but supplied no choices. The form itself starts no catalog or provider read.

Only exact references are selectable. Duplicate UTF-8 values collapse into
one option. Canonically equivalent strings with different UTF-8 bytes remain
separate and receive byte-disambiguated display labels and stable option
identities. Sorting is deterministic by bytes, not locale. Empty, padded,
control-containing or over-budget references are omitted from convenience
choices without rewriting the caller's current custom reference.

The picker always offers **Custom reference**. Unavailable, empty and removed
references stay editable and visible. Choosing a stale or unknown option
identity cannot overwrite the current reference. Refreshing a catalog does
not assign a default, restore a previous choice, or change draft bytes.

Selecting a valid option changes only the corresponding draft string. The
accepted sheet's existing whole-draft change observer invalidates the review
and recomputes project-effective privacy. Captured preview/apply inputs,
Incognito refusal, exact Go artifact/digest approval and directory handling
remain untouched. Custom mode itself is presentation, not authorization.

## Acceptance written before implementation

- Known project and saved destination Profile options select their original
  bytes; no case, whitespace or Unicode normalization enters the draft.
- Nil versus empty catalogs and invalid omissions have distinct, fixed
  explanations. No catalog state proves access, registration at confirmation,
  provider authentication, or folder permissions.
- Exact duplicates collapse; NFC/NFD references remain separately selectable
  and visually distinguishable with stable IDs across input reordering.
- Existing or custom references survive missing, unavailable and refreshed
  catalogs. Unknown/stale choice IDs preserve the current reference.
- Source wiring retains captured draft/current privacy approval, whole-draft
  invalidation and cancellation. It introduces no provider account calls,
  content exports, implicit defaults or mutable setup model changes.
- Pure Foundation checks, a convicted RED control, independent review and
  the root's actual native/snapshot gate precede source acceptance. Populated,
  unavailable and current-custom form states need pixel inspection.

## Scope and qualified limits

This is an exact-reference convenience, not a Profile registry, adapter
authentication system, or registration guarantee. A project can disappear
after the read; a saved destination Profile is metadata, not proof that it
exists in a separate credential store. The explicit review remains the only
setup authority. Root owns the panel/catalog integration, snapshots and
Mission bookkeeping. No installation, app restart, provider inference,
research activity or deployment belongs to this slice.

## Focused evidence and retained negative

The exact production policy and two test files were copied byte-for-byte
into a dependency-free Foundation package. The finalized harness passed all
13 checks with zero failures and zero skips in 0.024 seconds. Its source
wiring checks read a copied real sheet; they do not typecheck SwiftUI or
prove live Picker events. Root's integrated native and pixel gates remain
required before acceptance.

A canonical-normalization mutant of the same policy, with unchanged tests,
failed the NFC/NFD control with two assertions: the choice count fell from
three to two, and one exact-byte option disappeared. Restoring production
bytes returned the 13-check gate to GREEN. The initial temporary package
manifest was amended during its first compile; Swift correctly reported
that harness race and the command exited 1 even though its checks ran.
Only the finalized same-source rerun is counted as successful evidence.

The source also distinguishes an invalid-only catalog from a successfully
empty catalog. Render labels are capped at 80 characters plus a short
byte-variant marker; that display cap never truncates stored references or
option identity. No timing or UI-performance improvement is inferred from
the Foundation test duration.
