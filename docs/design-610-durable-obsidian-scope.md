---
mission_id: m-2fc6d03d
---

# Durable Obsidian file scope

Trigger: the original Obsidian file adapter validated a vault during immediate
preview/apply, but saved only the managed directory. Saved delivery and relaunch
retry reconstructed an ordinary directory adapter. The observed
mechanism is loss of the selected vault's authorization semantics across
persistence, not damage by an editor. Reproduce before changing production.

## Acceptance before implementation

- An operation originally reviewed for an existing vault retains that mode
  after reopening the operations store. Removing its real `.obsidian`
  directory refuses relaunch delivery before destination or operation changes.
  Restoring it permits the same reviewed operation and idempotency key.
- Existing directory bindings and their reviewed plans retain their current
  representation, behavior and replay identity.
- Standalone setup accepts exactly one explicit directory or vault selection.
  Vault preparation creates no namespace or state, reads no settings/content,
  and binds the canonical vault's dedicated `Commandem` container. Applying
  configuration persists no content operation; exact replay preserves bytes.
- Wrong scope, changed/missing vault evidence, symlinked vault/config/managed
  namespace, incompatible provider/evidence/mapping, digest substitution and
  occupied binding identities refuse rather than become ordinary directories.
- Saved Comment delivery and retry construct the adapter from the complete
  durable contract. Positive delivery preserves exact Unicode Markdown,
  attachment references and stable IDs; restoration permits exact recovery.
- The compatibility instrument must discriminate: the original directory
  reconstruction after the vault selection must fail the missing-config
  control, while an ordinary directory remains valid without `.obsidian`.
- A distinct provider/evidence identity is required unless an existing guard
  proves older writers refuse the new semantics. Merely adding fields ignored
  by older JSON readers is unacceptable. Existing old local provider, saved
  delivery and retry guards must refuse the new provider, and the old watcher
  selector must omit it rather than silently operate as directory mode.
- Focused normal/race controls precede the root-owned serialized full Go/e2e,
  vet/build and mandatory commit/land gates. Record every observed negative
  result and the exact source claim; do not infer an installed update.

## Selected boundary and limits

Use a distinct `obsidian_vault_files` provider and `obsidian-vault-files/v1`
mapping/capability evidence. It shares the Markdown transport, but its explicit
canonical container must resolve to the existing vault's `Commandem`
namespace. A reusable validated constructor reconstructs and rechecks this
scope. Existing `local_markdown` bindings do not gain inferred vault semantics.

This is persisted configuration plus explicitly reviewed delivery/retry. No
watcher source or dependency changes belong to this unit. The nested-watch
lifecycle HOLD stays untouched; Task 2 remains open. Native UI, catalog claims,
Note ancestry/import, simultaneous-editor protection, arbitrary Properties/YAML,
attachment copying, live Obsidian/Sync certification, installation/restart,
provider requests and research/study work remain outside this unit.

The vault identity is an explicit provider plus canonical path and validated
real directories, not an inode identity or protection against same-user
filesystem races. Preexisting `local_markdown` bindings do not contain enough
information to distinguish former vault selections from ordinary directories;
they are not inferred or migrated. Existing legacy vault approval plans need a
fresh review for the new provider. Configured vault capability evidence refuses
automatic watching; manual file Pull remains available through the shared
runtime. This does not enable native Note import/ancestry.

## Evidence

The first regression build had a test typo: `OutboundReview` has no
`CapabilityRevision` field. The corrected fixture reads exact saved binding
evidence. On original production, the corrected control failed at the intended
criterion: a reopened retry delivered after `.obsidian` was removed (0.149s).

After implementation, the first selected run exposed one product test using
the legacy constructor to reopen the new configured provider. That test now
constructs from the saved binding and retains every rename/body assertion;
legacy constructor/conformance fixtures are unchanged. Selected core checks
then passed (9.843s). Additional configured controls pass, including thirteen
unchanged reusable conformance checks and a visibly open live-provider check.
Their hostile Pull observations remain synthetic, separate from actual file
round trips. One new projection assertion initially referenced nonexistent
flat fields rather than `SurfaceBindingRecord.Binding`; corrected without a
production change. Further selected setup/delivery/factory controls passed
(7.509s). Final selected core race checks passed (13.610s), including directory
compatibility, legacy vault fixtures, strict setup, saved delivery/retry, direct
factory/provider refusals and configured conformance. The final selected normal
rerun passed (6.104s). After integrating the landed common-contract seam, root
focused race checks passed for both core and CLI. The private actual source CLI
also passed preview, unapproved-apply refusal, approved configuration-only apply
and content-free JSON inspection, preserving all vault bytes, modes and mtimes.
The first CLI fixture confused `/var` with its canonical `/private/var` path;
only that expected-path assertion changed.

Root full uncached Go/e2e passed 7,874 test events with 20 named skips and no
failures; vet and build passed. The skipped live-provider, browser and optional
tool checks are not certification. Full raw JSON SHA-256 is
`399ab3df19d9971ea61c4fccaca3950971a1e97aea49a288682c96de90406c09`.
The original regression RED survives in the agent tool transcript, not an
independently re-read raw file. Mandatory normal commit/land gates still govern
source acceptance, and installation remains suppressed.

| Criterion | Verdict and evidence |
| --- | --- |
| Durable vault refusal and restoration | PASS: original real-retry RED; configured immediate/saved retry now preserves store/files on refusal and recovers the same operation. |
| Existing directory compatibility | PASS: existing setup, product write, saved Comment and retry controls remain green; directory representation is unchanged. |
| Configuration only, explicit selection | PASS: read-only namespace/store controls and byte-stable setup replay; fourteen selection/evidence cases refuse. |
| Complete durable scope validation | PASS: strict incompatible mapping/provider/credential/JSON controls and missing/symlink/moved/canonical-root controls refuse without writes. |
| Saved delivery portability and recovery | PASS: exact Unicode/mixed-ending body, stable identity and attachment references; offline recovery retains payload/idempotency identity. |
| Discriminating compatibility boundary | PASS for source/default-adapter evidence: legacy Describe/Push reject the new provider before writes; original retry RED proves a lost scope can be detected. No installed older binary was run. |
| Full source integration | PASS: full Go/e2e, vet/build and focused race; mandatory normal commit/land gates govern final acceptance. |
