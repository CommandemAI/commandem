---
mission_id: m-2fc6d03d
---

# Managed Markdown filename relocations

Trigger: advance Mission 610's existing Local Markdown/Obsidian rename and
round-trip preservation contract. The [platform design](design-608-notes-comments-adapter-platform.md)
requires stable frontmatter identities across human renames. Source inspection
found that `LocalMarkdownAdapter.reconcile` rejects a different stable identity
at an indexed filename before scanning whether the original moved elsewhere.
Exchanging two intact managed filenames therefore appears to violate identity,
even when both known identities remain present. Ordinary unused-name renames
already work. This hypothesis must fail a real runtime regression first.

## Acceptance before implementation

- Exchange two existing managed filenames through a temporary filename, then
  run the actual typed pull. Intact known stable identities produce no new
  logical event, tombstone or cursor change; both exact Markdown bytes remain.
- Reopen the operations store and adapter. An external body edit and a later
  reviewed outbound edit follow the original stable identity at its new path,
  preserving the other document and attachment/parent references.
- A known identity may reuse an indexed filename only if every displaced
  identity remains present with supported metadata elsewhere in the same
  binding. An unseen replacement identity, missing original identity,
  malformed header, cross-binding identity or duplicate remote ID refuses.
- Refused pulls preserve exact artifact, sidecar and operations bytes. An
  accepted rename updates the existing private path/identity index without
  copying bodies or reference details; no new persistence schema or inferred
  provider identity is introduced.
- Run focused normal and race controls before requesting serialized full Go,
  build and mandatory commit gates. Record the original RED and any negative
  results, then the observed GREEN without claiming live editor certification.

The proposed mechanism is complete-scan validation: retain the original index
identities, scan intact managed files, then accept a filename displacement only
when both previously known identities remain observed. The existing missing
header, unsupported metadata and duplicate checks remain guards. No body-based
matching, default-filename heuristics or binding retargeting is permitted.

Confidence remains limited to deterministic real-file runtime controls. This
does not add compare-and-swap, simultaneous-editor protection, arbitrary YAML
Properties support, new adapters, attachment copying, Obsidian app/Sync
certification, CLI/catalog/UI behavior, installation or provider/network work.
Mission 610 Task 2 and the broader provider wave remain partial.

## Reproduction and implementation evidence

The initial real-runtime regression failed in both directory and production
Obsidian-vault modes: exchanging two intact files returned
`artifact_identity_changed` before the typed pull could finish. Five controls
already refused overwritten original identity, an unseen replacement ID,
missing managed header, cross-binding metadata and duplicate remote identity.
Those observations convict the eager indexed-filename check, not an external
editor or Obsidian application behavior.

Reconciliation now retains the pre-scan known identities and postpones only
known filename displacements until the complete bounded scan. Every displaced
original must remain present with validated metadata. An unseen replacement
still refuses; unsupported metadata, missing headers, cross-binding identity
and duplicates retain their existing checks. The index is saved only after
the complete reconciliation succeeds, so refusal cannot persist intermediate
path changes or deletion evidence.

The first corrected-code run passed the directory exchange, but the Obsidian
fixture's whole-state equality assertion failed: the normal successful pull
refreshes checkpoint `UpdatedAt` under its real clock. The assertion now checks
the promised exact cursors and logical inbox, outbox and tombstone state rather
than prohibiting the existing freshness update. No production workaround was
added for that test mistake.

Focused normal Local Markdown/Obsidian/owned-JSON controls pass (8.373 seconds).
The positive controls preserve exact exchanged bodies, reopen the real adapter
and operations store without replay, pull an external edit by its stable ID,
and deliver a reviewed edit at its current filename while retaining parent and
attachment references and the other document. A further control makes reviewed
push the first adapter observation after an identity reuses an indexed path;
it does not recreate the old default filename or generate a tombstone. The five
refusal controls also exercise reviewed push, retain every managed file and
index byte, and recover after exact original identities are restored.

Focused rename/integrity/Obsidian/owned-JSON race controls also pass across three
repetitions (27.596 seconds). Full Go/build and mandatory commit gates remain
required before landing.
No user vault, installed binary, provider account or external destination is
changed by these temporary fixtures.
