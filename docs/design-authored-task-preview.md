---
mission_id: m-8feb9153
---

# Authored Planning Task preview

## Trigger, evidence and mechanism

The owner requested independent product progress while another account owns
research. Mission 617 requires authored tasks to use the common Planning
preview. `ProjectMission` already returns durable Task objects, but the
authored CLI seam previews only the parent Mission. Callers must otherwise
manually construct task sources, losing the exact local read boundary.

## Narrow contract

Add Planning-only `sync planning --preview-task FILE --json`, with stdin `-`.
Schema 1 input names one exact registered project, durable Mission and durable
Task ID, plus the existing binding, capabilities and operation. Resolve the
authored manifest once. Refuse ambiguous or malformed identities; do not select
by title, fuzzy project, row number or invented ID. Validate Task identities in
the manifest before choosing the exact Task belonging to the named Mission.

Reuse the selected `ProjectMission` Task unchanged and call the common
`PreviewProjection`. Optional `expected_source_revision` compares the selected
Task revision. Optional `expected_mission_revision` compares the freshly read
parent Mission revision. They are local read guards, not provider permissions.
The Task revision and common digest do not bind every parent Mission field or
comment; parent revision metadata is not a common approval digest or apply-time
reread guarantee. Task title/state/order/parent identity changes do alter the
selected Task revision.

The response adds `task_source`: selected immutable source, exact parent
identity/revision, and separately named content-free parent omissions. Do not
emit sibling task text or imply parent omissions describe the selected Task.
Leave existing Mission/Campaign response shapes and flags unchanged. Current
desktop import can inspect the common preview while ignoring additive Task
source evidence; unsupported authored omission evidence remains unknown.

Preserve the original issue/checklist fast path. Managed-block Task mapping
must retain the reviewed migrated parent Issue, repository, account/Profile
and ownership. Child-object mappings retain their own reviewed target. No
remote lookup, mutation, credential request, capability refresh, binding save,
roadmap write, operations-store access or automatic worker is introduced.

The new authored Task seam refuses a missing parent remote target for
`managed_block` or `property` representations, including Task creation inside
an existing parent. This does not change generic preview behavior. Independent
object previews retain the common planner's descriptive target semantics; an
absent or caller-supplied target is not saved/live authorization.

## Acceptance written before implementation

- Exact authored Task preview equals the common planner's digest for the same
  unchanged Task and mapping; replay output is byte-stable.
- Managed-block and child-object controls differ as appropriate. Wrong binding
  source/parent/remote owner, missing embedded parent remote targets and
  unavailable mappings refuse before transport. Independent-object previews
  retain parity with the common planner.
- Missing IDs, title/ordinal/fuzzy selectors, duplicates, malformed manifests,
  removed/reparented tasks, and stale Task or parent revisions fail closed.
- Task title/state/order edits invalidate the selected Task revision. Parent
  comments invalidate the optional parent guard without falsely claiming they
  are in the Task/common digest.
- New mode is Planning-only; empty/conflicting inputs refuse with clean JSON
  stdout. Existing Mission/Campaign and generic preview behavior is retained.
- Real isolated CLI fixtures preserve authored manifest and pre-existing
  operations bytes, and a positively validated provider tripwire observes no
  call. No user roadmap migration runs.

Retain original-source RED evidence, then focused source/Cobra and real-binary
e2e GREEN, focused race, vet/native/Linux builds, full Go/e2e and mandatory
commit gates. Keep the installed research CLI unchanged. This closes one
bounded authored-Task preview task only; Mission 617's live write, reconciliation,
private-provider, apply-time reread and legacy-path retirement gates stay open.
