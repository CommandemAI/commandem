---
status: draft
mission_id: m-23b76060
---

# Cursor explicitly selected-file CLI preview

## Trigger, evidence and mechanism

The owner requested continued roadmap work. At accepted `6d4fd16f`, Cursor
inspection and portable mapping are pure byte APIs, while the portable CLI
requires an already prepared artifact file. There is no command connecting
explicitly selected Cursor files to a real destination/conflict preview.
This is a missing join, not evidence of a defective parser or a qualified
native Cursor export grammar. Reuse the accepted mapper, private store
observation and pure preview; do not invent another archive format or reader.

## Bounded contract (criteria written before implementation)

`commandem import --preview-cursor REQUEST.json|- --json` runs before normal
startup, separately from portable preview/apply and native project discovery.
The strict request is `commandem.cursor-import-preview-request`, version 1,
with `source_root`, `archive_root`, `owner_id`, `workspace_id`, `project_id`,
`reviewed` and `sources` (each exact `kind`, `path`). All members required;
duplicate/unknown/case-alias/null/invalid Unicode/trailing JSON refuse.
Opaque reviewed identity is a caller declaration, not authenticated consent.
Each request selects one source project, never discovers a directory.

Only `project_rule` and `chat_markdown` are admitted. At most 256 unique
relative files, 64 KiB/rule, 2 MiB/Markdown and 8 MiB total; lexical and kind
admission precede filesystem reads. One existing no-follow source reader
holds the selected root for the whole batch and rechecks identity/metadata
after the final read. Darwin/Linux only; other platforms fail closed. It
does not provide a globally atomic snapshot or certify same-UID ABA safety.

The command reads a bounded request, selected files and existing private
archive metadata only. It preserves source bytes/metadata; no artifact file,
raw-source copy, registry, project, prefs, dotenv, credentials or provider
is created/resolved. Missing archive root reports setup required, not an
asserted empty destination. Reuse `cursor.BuildArtifact` and actual
`ArchiveStore.Observe`; derive mappings from generated item IDs to the
explicit project. Response has format `commandem.cursor-import-preview`,
version 1, `mode:read_only`, `review_digest`, a fixed qualification boundary
and the accepted content-free preview items/summary. No source body or
absolute root appears in output. The digest binds this request, the physical
selected batch, parser/mapped artifact and core destination preview. It is
not a portable-apply token or permission to write.

The fixed qualification boundary reports opaque Markdown/unknown structured
chat schema and inactive rules. Actual Cursor vendor/version schema, native
resume, UI/pilot/continuation, archive setup and source-specific apply remain
open. Known-credential refusal is inherited, not an exhaustive secret or PII
certificate. Ambient Incognito may inspect read-only, with no mode change.

## Preregistered controls and verdicts

| ID | Required result | Discriminating evidence |
| --- | --- | --- |
| C1 | Strict request admission before any selected read | Valid two-kind request passes; duplicate/missing/unknown/null/alias/Unicode/version/path/kind/review/identity errors refuse with zero object |
| C2 | Actual explicitly selected bounded batch only | Real temp files/symlink/FIFO/traversal/oversize/aggregate/duplicate controls; injected equal-byte retarget after first read must refuse; disabling final recheck must make this control RED |
| C3 | Actual mapper and destination observation delivered | Synthetic MDC/opaque Markdown hashes and deterministic IDs match accepted mapper; real foreign destination conflict changes summary/digest; all rule activation stays inactive |
| C4 | Content-free, stable and drift-bound review | Source text/credential canaries absent; same inputs stable; changed bytes/physical replacement/mapping/destination change digest; malformed source never partial output |
| C5 | Early no-startup standalone dispatch | Actual compiled binary under isolated Standard/Strict/Incognito homes preserves protected trees; known family-string operands and bad mixed flags refuse; calibrated omitted early route produces actual dotenv/state RED before exact restoration |
| C6 | Zero effects/no implicit execution | Original and unrelated tree fingerprints exact; unselected poison file ignored; instruction/URL/command prose remains inert; no provider or resolver path introduced (source audit plus bounded actual binary tree proof, not global syscall certification) |
| C7 | Shipping and preservation | Complete affected packages, focused new-scope race, full unfiltered CLI/e2e, vet/build, normal hooks and immediate DRYRUN land pass at frozen hashes; all prior and foreign roadmap records survive |

Any failed criterion prevents acceptance. No owner data, quota or native
actions are part of this unit.

## Delivered evidence and verdicts

All inputs were synthetic, explicitly selected files in private temporary
directories. Existing Cursor parsing/mapping, archive store and pure preview
implementations were unchanged. The new join and request/reader code plus
tests were frozen at 12 exact SHA-256 pins before final acceptance gates.

| ID | Verdict | Actual evidence and qualification |
| --- | --- | --- |
| C1 | PASS | Pure strict request cases plus actual binary strict/refusal cases admit exact members, reject ambiguous JSON/kinds/paths/review/known credential labels and return zero partial objects. Invocation counting reader proves invalid flags precede request reads. |
| C2 | PASS | Actual root/parent/leaf aliases, FIFO, nonregular/missing files, inclusive limits and aggregate overrun refuse. `after_first` equal-byte/size/mtime inode retarget is caught by the subsequent shared reader; `after_last` specifically discriminates the final outer batch recheck. Its callback logged verified delivery before the assertion. Omitting only that recheck compiled and produced one intended leaf RED (`source_changed` expected, nil obtained); exact restoration passes. |
| C3 | PASS | CLI and actual binary previews independently match accepted mapper/core results and actual destination observation. Exact foreign payload occupancy without importer proof produces a conflict rather than owned no-op. Fixed response boundary discloses opaque Markdown and inactive rules. |
| C4 | PASS | Actual output excludes selected text/filenames/owner/workspace/project canaries and absolute roots. File/stdin/prefix views are stable; byte/project/equal-byte held-inode/foreign occupancy drift changes tokens. Refusals emit only fixed categorical diagnostics with empty stdout. |
| C5 | PASS | Omitting early `execute` routing compiled and produced one intended synthetic dotenv-loader RED. After restoration, omitting early `main` routing produced one intended actual-binary protected-tree mutation RED. Both exact branches were restored. Standard/Strict/Incognito and legacy support controls pass; all known family string operands, including `--`, remain behind standalone refusal. |
| C6 | PASS, bounded | Actual binary tree/fake-child detectors calibrated first; unchanged selected/store/native/startup trees and no added pinned child events observed. Unselected credential/invalid-text/symlink/FIFO poison ignored; instruction/URL prose inert. Source review found no credential/provider/writer join. This is not universal syscall instrumentation; filesystem atime, globally atomic snapshots and same-UID ABA safety are not certified. |
| C7 | PASS before shipping hooks | Complete affected 491 PASS; new selected/request race 81 PASS; new CLI race 88 PASS; full unfiltered CLI 3,138 PASS; full unfiltered e2e 873 PASS, six unchanged named skips, zero failures. Vet/build exit naturally zero. Normal hooks/immediate land remain the shipping gate, not inferred from these results. |

The six existing e2e skips are `TestRouteDeterministic`, `TestSiteDocsBrowser`,
`TestSiteDocs637LocalStarterSearch`, `TestSiteLaunchBrowser`,
`TestSitePolishBrowser` and `TestSiteReferenceOfflineBrowser`.
Final gate wall times: affected 22.807 s, selected race 2.383 s, CLI race
17.226 s, full CLI 45.405 s, e2e 74.714 s, vet 5.486 s, build 1.359 s.
Restored new parent 81, CLI 88 and actual binary 75 checks passed. Each of
the three compiled omission runs and its natural negative is retained
separately, including parent failure nodes; no compile/fixture error is
misgraded as a qualifying RED. Independent CLI/security reviews found no
concrete blocker within this scope.

Raw logs, helper, source freezes and actual before/after gate receipts are
retained privately in `/private/tmp/commandem-752-preview-evidence.vbE5RZ/`.
Foreign native processes were observed and untouched; the Go-only p2/nice15
phases were serial in this lane, not a machine-quiet/timing-isolation claim.

Only bounded task `t-40b1436b` is eligible for closure in the normal landed
unit. Original real-export/schema, full activation mapping, UI and two-chat
pilot tasks remain open. This command creates no portable artifact and has
no Cursor-specific apply path; its source-specific token does not authorize
generic portable apply. No owner-history scan/import, provider/model quota,
app/native/permission/signing, install, restart or push occurred. Installation
hooks are explicitly DRYRUN; gate checks themselves are not bypassed.
