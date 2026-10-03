---
mission_id: m-db5d3c91
---

# Reviewed local Note conflict resolution

Trigger: the release queue requires recovery, not just a read-only Sync Activity
inspector. Evidence: `AuthorityEngine.recordNoteConflict` preserves the full
remote branch and local/base identities but previously had no resolution
operation; the inspector explicitly disclosed that limitation.

## Contract

The existing authority engine owns the operation. No adapter, provider runner,
credential, external mutation, new outbox or competing content store is created.

`sync collaboration --preview-note-resolution FILE --json` accepts schema 1,
the exact conflict id and `keep_local` or `use_remote`. Its review binds the
original conflict, full local revision, current document metadata and current
binding. Both displayed texts are secret-redacted before Unicode-safe bounding
to 16,000 code points; truncation is explicit. Preview uses no-write inspection,
including for corrupt/older operations evidence. Incognito is refused before
state is read or migrated. Strict local resolution does not lift provider
retention or egress restrictions.

`--apply-note-resolution FILE --approve-digest DIGEST` recomputes the review.
Any changed Note, binding, source evidence, audience, target or substituted plan
is refused. Keep local retains the original local revision. Use remote creates
an immutable new local revision parented to the reviewed local revision, using
the remote text/reference/provenance without changing the local target/title or
audience. Both original branches survive in their existing native/conflict
stores. No remote convergence is implied: a later outbound write still needs
its own existing privacy/mapping review.

## Durability

The operations lock encloses the native revision-CAS update; the usual native
lock serializes local writers. All operations-state validation happens before
the native commit. Operations schema 6 protects the new resolution receipt
against older writers. Inbox acknowledgement, merge marker and content-free
receipt are committed together with resolved conflict state.

The only cross-store gap is native persisted / operations marker not yet
persisted. A deterministic result revision bound to the approved review proves
that write on retry. Its parent/body/provenance are checked, and replay completes
the marker without changing the current revision, even if a newer local edit
has since been saved. Competing choices have one winner. Same-review retries
return the terminal receipt; different reviews cannot overwrite it. Changed
binding/document metadata during recovery fails closed, not silently reconciled.

## Desktop

Pending Note conflicts offer Review keep local / Review use remote. The shared
CLI prepares the review; Swift forwards it verbatim with the exact digest after
an explicit Resolve locally action. It checks conflict/choice and receipt
identity before claiming confirmation, retains unconfirmed reviews for recovery,
and refreshes the catalog after a confirmed local resolution. Other capability
conflicts are not falsely offered Note controls. Text is native-document-hosted;
the read-only catalog does not authorize a provider send.

## Verification and limits

Tests cover deterministic no-write previews, corruption without quarantine,
Incognito refusal, Unicode/redaction bounds, both choices, unchanged immutable
history, exact review, stale source/binding/Note refusal, terminal/inbound replay,
competing choices and native-first crash recovery after a later edit. An actual
isolated CLI round trip proves stdin flags and digest handling. Native tests
pin preview-only behavior, wrong conflict/choice refusal, verbatim apply and
unconfirmed-receipt retention. Snapshot 00k exercises the two-branch review.

This does not complete all of 608/609: external-comment desktop destination
selection, relaunch-safe retry restoration, field-level planning conflict
resolution, live private-provider certification and physical mobile proof are
independent remaining gates. No learned Matrix model or provider privacy
guarantee is added. No installed binary is replaced while research runs.
