---
status: draft
mission_id: m-23b76060
---

# Reviewed Cursor selected-file CLI apply

## Trigger, evidence, mechanism and scope

The owner requested continued roadmap work. At accepted `bc2e2342`, selected
Cursor preview reports actual targets/losses/conflicts but cannot retain them.
Generic portable apply requires a separately prepared artifact, which the
Cursor preview deliberately never writes. This missing source-specific join
is not a parser, vendor-schema or archive-writer defect.

Reuse the accepted strict Cursor request, exact pure mapper, content-free
preview, privacy admission and create-only archive writer. Add only explicit
`commandem import --apply-cursor REQUEST.json|- --review-digest SHA256
--privacy standard|strict --json`. This command is standalone before both
startup paths. The same request and source-specific digest produced by
`--preview-cursor` are required; unchanged preview bytes/digest remain
backwards-compatible. Mixed import modes, absent/malformed token or missing
explicit privacy refuse before input reads. Ambient Incognito/unknown or
Strict-to-Standard downgrade refuse through existing privacy admission.

Extract shared private read-only Cursor preparation, not another mapper or
wire schema. Compare the outer token in constant time, then admit the core
Plan with its distinct digest. New `ArchiveStore.ApplySelectedFiles` retains
the already admitted mapped Artifact and Selection, refreshing only actual
selected source snapshots before storage admission and again under the
existing importer lock. The exact physical batch digest must match at both
boundaries; the existing Plan rechecks artifact/source bytes and observed
destinations. Copy the explicit file binding list so callers cannot retarget
the wrapper's own declaration after entry. No mapper callback or new queue,
operation format, writer, lock policy, overwrite or recovery policy.

Response `commandem.cursor-import-apply`, version 1, mode `create_only`, outer
review digest, fixed opaque-Markdown/inactive-rule qualification, real
ArchiveApplyReceipt and optional fixed error code. A writer failure preserves
honest partial outcomes, forces complete false and exits nonzero; pre-writer
refusals have empty stdout. No raw text/root/source label in receipts. Original
files remain unchanged, normalized private archives remain inert, and same
used core operation refuses. Fresh genuinely owned state can no-op after a
new preview; foreign/edited payloads or changed selection require refusal or
new review, never overwrite. Standard and Strict retain local artifacts;
Incognito does not. Existing archive setup is still explicitly required.

This does not certify source freshness after admission, globally atomic
multi-file snapshots, same-UID ABA, crash recovery/rollback, output-pipe
delivery, human consent UI, native Cursor resume, actual vendor schemas,
provider execution or a live pilot. Mapped semantic fidelity remains owned
by the accepted pure mapper; the source wrapper does not authenticate caller
claims. No real personal data or provider quota is part of qualification.

## Criteria written before implementation and runs

| ID | Required result | Discriminating control/evidence |
| --- | --- | --- |
| A1 | Explicit standalone token/privacy admission before request read | Counting-reader missing/malformed/mixed/Incognito controls refuse; actual binary startup trees and family operands remain unchanged |
| A2 | Preview backward compatibility and actual mapped writer delivery | Frozen request/core/token calculation unchanged; real synthetic Standard/Strict archive/proof/intent/complete bytes and private modes verified, no source copy or activation |
| A3 | Exact reviewed physical inputs rechecked under lock | Actual held importer lock plus delivered equal-byte/different-inode retarget at before_selected_refresh refuses before intent/payload; omitting locked refresh must make intended refusal RED |
| A4 | Wrong/stale token and foreign destinations never write | Actual binary well-formed wrong token must refuse; omit constant-time compare and calibrated write/tree assertion must turn RED; source/root/mapping/parser/destination drift and foreign exact bytes refuse |
| A5 | Honest idempotency/partial outcomes | Used review refuses; fresh committed preview can no-op; interrupted storage proof stages remain partial and transport stays nonzero. Real binary staging obstruction is not misgraded as after-one-item interruption |
| A6 | No startup/provider/privacy downgrade or source damage | Existing calibrated dotenv and binary tree detectors; omit early execute/main routing and require actual RED before restore; synthetic original/unrelated trees and known-credential refusal preserved |
| A7 | Final shipping and preservation | Complete affected/new-race/full unfiltered CLI/e2e/vet/build and normal hooks/DRYRUN land at exact source pins; all prior/foreign roadmap tasks/comments unchanged |

The standalone grammar supports canonical import-first and known family-flag
prefix ordering. Required string operands consume even `-`, `--` or `import`;
unknown valued prefixes are not guessed. Literal delimiters and unrelated
verbs retain the existing classifier boundaries.

## Actual qualification receipt (before shipping hooks)

All source/ownership labels and contents were synthetic, in private temporary
roots. Existing Cursor mapper, request decoder, file reader, generic privacy
and writer remained unchanged. The writer's shared locked refresh was omitted
only for the negative control, then byte-exact restored; its immutable source
is one of the 12 acceptance pins alongside the changed code/tests.

| ID | Verdict | Delivered evidence and limits |
| --- | --- | --- |
| A1 | PASS | Actual counting-reader invalid/mixed/token/privacy cases perform zero request reads. Inherited restrictions use the unchanged privacy helper. Real binary malformed/prefix/family operand cases preserve calibrated trees and emit fixed refusal categories. |
| A2 | PASS | Independent preparation/preview/core/token calculation matches the accepted wire and mapper; old preview tests remain green. Real Standard/Strict file/stdin apply verifies exact inert bytes, private files/directories, proof/intent/complete receipt and original source preservation. No artifact intermediary or activation. |
| A3 | PASS | New selected-file controls prove physical/content/root/mode/path/list changes and defensive declaration copying. The locked control independently measured lock contention and delivered equal bytes/size/mtime at a distinct held inode with a changed binding. Omitting only locked refresh retained the delivery hook and compiled to one intended leaf RED, unsafe storage admission. The shared writer is restored and the refusal passes. |
| A4 | PASS | Actual eligible preview followed by a well-formed unequal token refuses without effects. Disabling only constant-time comparison compiled and made the calibrated actual binary tree assertion RED on archive writes. Exact restore passes. Byte/inode/mapping/root/destination changes invalidate review; exact foreign bytes never become owned. |
| A5 | PASS, bounded | Actual private store interruption controls after publish, after one committed item and before completion preserve genuine partial categories; converter tests retain those categories/nonzero errors. Actual binary staging obstruction proves incomplete pre-publication outcomes, not a physical after-one-item interruption. Used operations refuse; fresh committed previews no-op once, then refuse reuse. Actual output failure does not undo already committed archives. No automatic recovery/rollback claim. |
| A6 | PASS, bounded | Execute-route omission compiles and triggers the calibrated dotenv-loader RED; main-route omission triggers actual binary protected-tree mutation RED. Both branches restored. Prior/new no-effects and known-credential controls pass. Source and unrelated tree checks exclude filesystem atime; callback/purity, vendor retention and universal syscall absence are not inferred. |
| A7 | PASS before shipping hooks | Complete affected 529 PASS; selected-file race 38 PASS; combined Cursor CLI race 283 PASS; full unfiltered CLI 3,333 PASS; e2e 913 PASS with six existing skips and zero failures. Vet/build naturally exit zero at exact pins. Normal hooks and immediate DRYRUN land remain the integration gate. |

Final wall times: affected 51.334 s, selected race 6.321 s, CLI race 43.196 s,
full CLI 95.433 s, full e2e 106.942 s, vet 9.199 s, build 1.783 s. Initial new
source 38, combined Cursor CLI 283 and actual binary 115 checks passed. All
four compiled omission negatives are retained separately with actual source
pins/delivery logs, including parent failure nodes; no fixture or compilation
failure was used as a qualifying RED. Independent source/security reviews
found no concrete blocker. A help-copy inconsistency naming only portable
apply was corrected before the source freeze.

The six unchanged e2e skips are `TestRouteDeterministic`, `TestSiteDocsBrowser`,
`TestSiteDocs637LocalStarterSearch`, `TestSiteLaunchBrowser`,
`TestSitePolishBrowser` and `TestSiteReferenceOfflineBrowser`.
Private raw logs/helper/freezes/actual natural before-and-after receipts:
`/private/tmp/commandem-752-apply-evidence.9fRg7G/`.

Foreign native and a separate case-alias Go phase were observed and preserved.
No root compiler launched while that named Go phase was present; subsequent
bounded checks and final p2/nice15 phases were serial in this lane. This is
not a whole-machine quiet or timing-isolation/causal performance certificate.

Only new bounded task `t-4be38bff` is eligible for closure through normal
hooks and immediate workbench land. Original actual-export/schema/scope/UI/
pilot tasks and the Mission remain open. Setup, authenticated human-consent
UI, post-admission freshness, recovery/rollback and native resume remain
unclaimed. No owner-history scan/import, provider/model spend, app/native/
TCC/signing, install, restart or push occurred. Hook installation is explicitly
DRYRUN; actual checks are not bypassed.
