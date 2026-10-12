---
status: verified
mission_id: m-065a6f45
---

# Exact-item external archive reading

## Cause and scope

The owner requested continued roadmap work after operation inspection landed
as 56ebafdd. Inspection deliberately reports no content. Stored external
records retain origin, parser, representation and declared fidelity, while
native session readers assume an engine/Profile and normalized turns. Recasting
opaque Markdown as native chat would invent semantics. This unit supplies the
missing read boundary, not native History, UI, continuation or rollback.

## Contract frozen before implementation or controls

`ArchiveStore.ReadOperationItem(ctx, operationID, index)` returns
`ArchiveItemRead{OperationID, Index, OwnershipOperationID, Record}`. Record is
an `ExternalArchiveRecord` with exactly the existing stored fields: format,
schema_version, owner, id, origin, parser, kind and exactly one conversation
or rule. It is explicitly private content, not a content-free diagnostic or
safe-to-publish receipt. Preserve source declarations, original IDs, document
versus turns, attachment references, scope, inactive rule status and fidelity;
do not certify declarations, execute text, activate rules or fetch references.

Reject nil/cancelled context, malformed operation, nil store and index outside
0..255 before I/O. Require the index in the strict selected intent. Factor the
existing inspection lock/two-pass owner without relaxing its guards/budgets;
retain payload only for the selected destination in each pass. Exactly matching
observations and final lock/root checks remain required. Read no arbitrary path,
tree, source file, defaults, registry or provider. Existing inspection never
returns or retains payload. Refuse absent/unverified content, even equal bytes
without a proof or historical completion. Prior-operation no-op/duplicate reads
retain the proof's actual creating operation. No read authorizes future mutation.

Strictly decode the stored JSON with the existing duplicate/exact-shape owner.
Require stored format/version/ArchiveOwner, generated ID equal to selected
intent, supported kind and exclusively the matching nested record with matching
ID. Reconstruct a one-entry Artifact and reuse Validate for all existing bounds,
inert scope, role/representation/fidelity and credential-label checks. Malformed,
future, unknown-field or incoherent content refuses as a fixed category, zero
object, never partially decoded content or raw parser errors. The disk journal
and original writer/record types are unchanged. No schema migration or repair.

CLI: `commandem import --read-archive ROOT --operation-id HEX64 --item-index N
--json`. Standalone before both startup boundaries. Exact index is canonical
decimal 0..255, no signs/leading zero/whitespace. Require explicit root and all
selectors; invalid invocation status2 before I/O, observation/refusal status1
with empty stdout and fixed content-free stderr. Success format
`commandem.external-archive-read`, schema1, mode=read_only, item. New operand
classification must preserve every old import mode. No stdin, dotenv, privacy
resolver, credentials, provider or durable writes. Ambient privacy modes are
not changed: explicitly reading existing retained content creates no retained
state. No privacy/writer flag is accepted. Output-writer failure can inherently
leave partial JSON bytes; observation errors must not emit any partial record.

Coherence covers cooperating writers during observation only, not hostile
same-UID/ABA or freshness after unlock. No atime guarantee. All qualification
uses synthetic temporary archives and pinned harmless fakes, never owner data.

## Preregistered criteria

| ID | Pass requirement and falsifier |
| --- | --- |
| R1 | Genuine accepted writes read exact selected conversation/document/rule and declared origin/parser/fidelity, with prior-operation no-op/duplicate attribution and no cross-item content. |
| R2 | Current ownership required. Calibrate healthy read then actual missing proof/equal-byte replacement/changed bytes must refuse. A compiled ownership omission must produce intended RED. |
| R3 | Strict stored schema required. Genuine proof-bound malformed/future/mutually-exclusive/invalid nested records refuse zero output. Omit validation and intended schema assertions must turn RED; rebuilding proof fixtures is not a vendor certificate. |
| R4 | Pure admission, same existing-only lock, bounded two-pass snapshot and exact error-zero contract. Real drift/lock/cancellation controls preserve trees; inspection's content-free contract stays unchanged. |
| R5 | Actual CLI returns selected private content only on success; fixed empty-output errors, selector/token distinction, protected-tree/no-provider and old family operand controls. Compiled main/execute route omission must deliver startup-effect RED, not just wrong JSON. |
| R6 | Final affected/race/full unfiltered CLI/e2e/vet/build, normal hooks and immediate DRYRUN land on frozen source; original and foreign roadmap preserved. No whole-Mission acceptance inferred. |

Compile/fixture/launcher errors are retained separately, never qualifying REDs.
Full run, real export fidelity, UI/handoff, native resume and rollback remain open.

## Delivered instrument and corrections

Three disjoint authors implemented the shared observation factor, strict record
decoder, CLI and fixture tests. Independent cross-reviews of core/retention,
CLI/routing and real-binary tests found no blocking defect. Original archive
writer, private record type, filesystem helpers and disk formats are unchanged.

The first new-scope run is INVALID qualification: its no-op test tried to decode
Plan.Entries.Bytes, which correctly contains no new payload for a no-op or
duplicate. That author fixture correction also landed while the run was active,
so its source-pin check failed. Raw natural1/29.772s, 116 PASS/one fixture FAIL
and exact before/after maps are retained, not a product RED. All authors then
stopped editing; the corrected frozen run naturally passed 117 JSON test entries
with zero failures/skips in 6.810s. Create fixtures independently compare actual
disk bytes with accepted Plan bytes; no-op fixtures use the genuine owned file.

Actual ownership omission compiled and failed its calibrated equal-byte,
distinct-inode control (one leaf/two propagated entries). Actual portable
semantic validation omission admitted a rebuilt proof-bound Active=true rule
and failed its intended refusal (one leaf/two entries). Strict shape/header
checks stayed present; this separately discriminates semantic validation.
Malformed-record fixtures rebuild selected hashes/physical proof identity and
first assert owned_matching through the real inspector. They are adversarial
disk evidence, not malformed records accepted by the genuine writer.

Execute-route omission failed the actual calibrated dotenv-loader absence
assertion. Main omission initially failed on the earlier healthy read, because
its operation selector reached the old inspector before the startup oracle;
that run is INVALID for R5. The real-write and detector calibration stayed
unchanged, but the no-operation malformed startup control was ordered before
the healthy reader. The corrected compiled omission then failed the actual
protected-tree startup-effect assertion before output parsing. Both original
and corrected logs are retained. No weaker assertion or production change was
used to hide either fixture error. All sixteen final code/test hashes restored.

Source-only roadmap creation initially resolved Commandem to its primary
checkout despite the workbench cwd. Its exact new pending task/comment were
moved with apply_patch into this workbench and only those owned additions
removed from primary; foreign bytes were untouched and primary was clean.
The initial read-only inventory also used the wrong TOML container name; that
KeyError made no edits and is not test evidence. Final workbench adopted the
whole accepted 884d126a dependency from 086ab769 with all sixteen owned code
hashes exact and owned stash fe7e8274 retained. Original tasks stay open.

Private logs, natural receipts, original/corrected/omission/final code maps:
`/private/tmp/commandem-751-read-evidence.qnwnSy/`. Successful CLI output is
private content by explicit request, not sanitized public telemetry. Snapshot
coherence, declarations and host-platform controls do not certify vendor export
fidelity, hostile same-UID/ABA safety, ACLs, arbitrary platform runtime, native
continuation, rollback or freshness after observation. Reading original source
paths, attachments, rules as instructions or provider execution is absent.

## Final qualification, 2026-10-12

Counts are JSON test entries including subtest parents, not only leaf methods.

| Gate | PASS / FAIL / SKIP | Natural seconds |
| --- | --- | --- |
| Corrected new scope (library/CLI/e2e) | 117 / 0 / 0 | 6.810 |
| Complete platformimport packages | 753 / 0 / 0 | 44.059 |
| Read + inspection library/CLI race scope | 231 / 0 / 0 | 32.854 |
| Complete unfiltered cmd/commandem | 3538 / 0 / 0 | 59.823 |
| Complete unfiltered test/e2e | 1032 / 0 / 6 | 98.815 |
| Repository vet | exit0 | 6.078 |
| Repository build | exit0 | 2.889 |

All sixteen final code/test hashes stayed exact across the six shipping gates.
The ordinary e2e skips are TestRouteDeterministic, TestSiteDocsBrowser,
TestSiteDocs637LocalStarterSearch, TestSiteLaunchBrowser, TestSitePolishBrowser
and TestSiteReferenceOfflineBrowser. No new read control skipped. Host-runtime
evidence is not another-platform runtime; unsupported-platform test source is
not claimed executed here. This is not full go test ./... or a vendor pilot.

| Criterion | Verdict and actual evidence |
| --- | --- |
| R1 | PASS: genuine Apply records retain exact document/turn representation, rule inactivity, origin/parser/source/fidelity; prior no-op/duplicate prove actual creating operation; source paths poisoned/renamed without affecting reads. |
| R2 | PASS, discriminates: genuine healthy reads then missing proof, changed content and equal-byte replacement refuse; ownership omission failed its intended distinct-inode assertion. |
| R3 | PASS, discriminates: strict malformed/future/exclusivity/identity/role/scope and active-rule rebuilt evidence refuse; actual inspector first proves ownership. Validation omission admits active rule and fails the same refusal. No writer/vendor malformed-export certificate. |
| R4 | PASS: pure index/context admission, genuine existing-lock refusal, between-pass bytes/inode/cancellation/interruption zero-result controls; complete unchanged inspection controls and targeted race pass, with inspection payload still absent. |
| R5 | PASS, discriminates: exact actual binary private response and all-or-error refusals, selectors/token domains, old family operands, protected-tree/fake-child calibration; execute and corrected main startup omissions fail actual effect assertions before JSON. Initial wrongly ordered main run remains invalid. |
| R6 | Test/build qualification PASS: all final shipping gates naturally0, independent frozen-source/receipt review clear. Normal hooks and immediate DRYRUN land gate acceptance next; actual SHA/roadmap union/resource closure are recorded on the scoped board and private final receipt, not inferred from tests. |

Close only bounded task t-c9f46584. Original recovery/rollback, UI browsing,
native History/resume, consent/defaults and live vendor qualification remain
open. No owner archive read, provider call, app action, install, restart or push.
