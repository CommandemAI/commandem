---
mission_id: m-bf5eb082
---

# Local synchronization health is not provider verification

## Trigger, evidence and mechanism

Continuing Mission 615 after the Git/WebDAV reference catalog landed exposed
an evidence-boundary gap. `collaborationSurfaceHealth` initializes a saved
binding to `healthy` and derives attention/degradation from locally stored
outbox, inbox, conflicts and rate-limit records. The optional watcher overlay
also reads saved local records. Neither path contacts a provider, resolves a
credential, checks account access, or verifies an ACL. A newly saved destination
therefore has an unqualified health label despite having no remote evidence.

The defect is missing scope in the read-only projection, not faulty delivery
or an observed unavailable provider. Retain the legacy state vocabulary and
counts; add explicit local-record scope, unknown provider health, and a fixed
explanation. The populated text response must disclose the same boundary.

## Criteria written before controls or treatment

| Criterion | Required result | Broken-design result |
| --- | --- | --- |
| H1 local scope | Every projected health row says `evidence_scope=local_runtime_records`, `provider_health=unknown`, and explains that availability, credentials and ACLs were not checked. | Empty scope or inferred remote health. |
| H2 discrimination | Tests against the current compiled projection and actual CLI fail for absent scope; a healthy empty-ledger opposite and retry/failure/conflict/rate-limit controls keep distinct legacy states. | Compilation-only RED, all cases always healthy, or tests only fabricated output. |
| H3 compatibility | Legacy fields, state/count precedence, timestamps and watcher overlay stay unchanged; older decoders ignore new fields. | Renaming state, changing dispatch, manufacturing a verification timestamp. |
| H4 actual boundary | Real Cobra and compiled CLI inspect a saved temporary binding, report scope in JSON and text, preserve the entire fixture tree and exclude credential references/content. | Provider invocation, state writes, sensitive values or JSON-only delivery. |
| H5 acceptance | Complete CLI/e2e and full Go tests, focused race, vet/build and normal applicable hooks pass before immediate land. | Skipped gate presented as passing or live/provider/Swift acceptance inferred. |

Only synthetic local fixtures are authorized. No live provider, model, app,
installer, signing, permission, native window or research operation is needed.
The pre-treatment failure and later verdicts will be retained here. This unit
does not close original catalog/setup or live release-certification tasks.

## Retained first results and compatibility correction

The compiled core baseline failed all three selected methods (nine local-state
subcases); only the missing scope/explanation assertions failed. The actual
Cobra and compiled CLI each failed their missing JSON/text scope assertions.
The intended existing state and fixture preservation checks still passed.
Core treatment, real CLI treatment and focused race then passed.

The first complete unfiltered Go run returned exit 1: 8,962 test/subtest PASS,
20 named SKIP, and the populated text-count subcase plus its parent FAIL.
The whole CLI package passed (58.521 seconds); the e2e package failed (85.180
seconds). The failure was ours: appending the new disclosure after the count
summary violated the existing exact `HasSuffix` contract. Move the disclosure
before the unchanged summary; keep the existing test and assertion unchanged.
This negative is not classified as an intermittent failure or a provider issue.

The first baseline wrapper also tried assigning zsh's read-only `status`
variable after Go had completed. The saved Go log records the compiled intended
FAIL independently; the wrapper ended 1. Subsequent wrappers use a task-specific
exit variable and retain actual external terminals. No repeated baseline or
source exclusion was used to hide either negative.

The pre-correction full log is retained as
`/private/tmp/commandem-615-health-all.jsonl`, SHA256
`ee34bcf9d967c2d5d8d1db5cbed6d3eee74be24743b7bedb8f5889e59c7c2fc8`.
Its two failing test/subtest events describe one mechanism, not two unrelated
defects. The original source-pin file and all baseline/treatment/race logs
remain retained; the corrected replay will use separate filenames.

## Acceptance boundary

This is an additive CLI/core disclosure, not a Swift UI change or a health
probe. The existing legacy state, counters, ordering and count-summary suffix
remain the compatibility contract. Tests use saved synthetic bindings and
the actual projection, Cobra handler and compiled CLI; they do not contact a
provider or establish authentication, live synchronization, account privacy
or ACL correctness. Older JSON consumers may ignore the added fields.
No installed app, native window or physical device verification is claimed.

## Corrected local acceptance

Before the corrected full run, the workbench fast-forwarded from `fb879b5f` to
`c25758d5`. Those incoming files were Swift/search and its selected roadmap
record, not this unit's Go sources. The exact five Go/test hashes were checked
before and after the run. The pending task was restored by its durable ID
after the fast-forward, with every other manifest value preserved.

| Criterion | Actual verdict and evidence |
| --- | --- |
| H1 | PASS. Actual saved-binding projection, Cobra JSON and compiled CLI JSON expose local-record scope, unknown provider health and the fixed explanation. |
| H2 | PASS. Compiled pre-treatment controls failed missing evidence fields; treatment passes all three core methods/nine distinct local-state subcases plus both actual CLI layers. The watcher overlay remains degraded for its existing unavailable-record control. |
| H3 | PASS. The older decoder, counts, timestamps and legacy states pass. After correcting placement, both empty/populated existing text tests pass with the original final-summary assertion unchanged. |
| H4 | PASS. Cobra and compiled CLI preserve the full temporary fixture tree and exclude credential-reference canaries in JSON/text. |
| H5 | Local gates PASS. Corrected full Go: 8,964 test/subtest PASS, the same 20 named SKIP, zero FAIL; 135 passing packages and seven without tests. Complete CLI 48.639 seconds; complete e2e 74.405 seconds. Focused race, vet/build and all applicable normal pre-commit hooks pass. Swift hook is inapplicable (no Swift files), not native acceptance. Immediate normal commit/land remain the final integration conditions. |

The corrected focused compatibility/health e2e run passed in 4.068 seconds.
The full replay's actual external exit was 0, independently of parsed PASS
events; vet and build also returned actual exit 0. The existing 20 skips were
compared by package/test identity against the first run and are unchanged.
No test, skip, assertion or production state policy was weakened.

Retained private evidence (`/private/tmp/commandem-615-health-` prefix):
`core-before.log`, `cli-before.log`, `e2e-before.log`, `core-after.log`,
`wire-after.log`, `race.log`, `summary-2.log`, `all.jsonl`, `all-2.jsonl`,
`vet.log`, `build.log`, `hooks.log`, and both original/corrected source-pin
files. Corrected full-log SHA256:
`d11c65fd9c26f0affb69d3348786dc9796f32161801e62f0359bb277691329c7`.
The original full-log hash above is retained, not restamped as success.

Only bounded task `t-91a56051` is completed by this unit after integration;
original Mission 615 setup/live-certification tasks and the Mission remain
open. Repository acceptance does not turn the unknown provider-health value
into a remote verification result.
