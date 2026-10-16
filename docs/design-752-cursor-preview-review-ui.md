---
status: implemented
mission_id: m-23b76060
---

# Bounded desktop Cursor import preview

## Trigger, evidence and mechanism

Mission 752's original desktop task requires an import preview and conflict/
loss review as well as an archive browser. The accepted standalone Go preview
already admits explicitly selected files and returns a content-free proposal;
the desktop has no surface for that contract. This unit joins that existing
read-only owner, rather than duplicating its parser, mapper or archive writer.
The separately implemented archive browser is not evidence of preview or
Apply UI acceptance. Neither this document nor a candidate test is acceptance.

## Frozen boundary and source partition

New `CursorImportReviewModel`, `CursorImportReviewTransport`,
`CursorImportReviewDocument` and `CursorImportReviewSheet` files, two new native
test files, this ledger and one selected 752 task/comment. After the archive
browser source47a798c8 and bounded record03409f80 landed, the root integrated
only a Settings Projects entry, value-only Snapshot64 fixture and required
snapshot filename. These integration bytes are still unverified. Existing
browser, Go, History, native session,
registry and archive writers remain unchanged.

The UI is a structured explicit form: empty source/archive roots and empty
opaque owner/workspace/project labels, a user-selected file list with exact
kind/path values, and an unchecked association-review control. It does not
silently use a current account, project, home or archive. Root selection and
multi-file selection are explicit actions; no folder recursion, vendor profile
or database discovery is performed. Rules are exact `.cursor/rules/...mdc`
files; chats are exact `.md` files. Go owns actual no-follow source reads.
Selector/path identity uses exact UTF-8 bytes, not Swift's canonically
equivalent String equality. Selected-row identity and duplicate detection
retain those bytes. A changed association draft resets acknowledgement; a
separate explicit review action acknowledges that exact current draft.
The bounded selected-file list and result are one inert document, not a stack
of hundreds of composed rows. No automatic command runs when presenting or
editing the sheet. No Apply, Setup, Resume, Continue or activation is present.

One exact command is admitted: `import --preview-cursor - --json`, with the
original typed request encoded once and sent privately on stdin. The request
has exactly the accepted schema-1 fields and `reviewed:true`; the checkbox is
an association declaration, not authenticated human consent or retention
authorization. Preview has no privacy argument/field. Ambient Standard,
Strict or Incognito is never reset; a supplied context may invalidate the
local epoch, but is not a backend write permission. No mode is inferred.

Response format/version/mode and opaque-Markdown/inactive-rule qualification
are exact. Indices follow conversation items then rule items, preserving each
kind's source order, not a naive zip to the mixed file list. Counts, category
totals, hashes, logical destinations, disposition/conflict combinations and
loss aggregates must be internally consistent. Unknown schema-1 categories
refuse with a fixed error and no partial cache; missing values are not filled
with zero. Conflict-free does not mean a real Cursor export or native resume
is qualified. Losses are declarations, not measured fidelity certificates.

The response echoes no request/context digest. Captured immutable request
bytes plus a local generation associate it with current controls, not a
cryptographic proof against a malicious executable's foreign same-sized
response. The outer review token is not an operation ID, core PlanDigest,
archive setup digest or portable Apply authorization.

## P1-P6 criteria written before implementation or controls

| ID | Required pass | Discriminating evidence |
| --- | --- | --- |
| P1 Explicit bounded inputs | Presentation/setters launch nothing; invalid roots/labels/review/kind/path/count/duplicates refuse before launch. Healthy input sends exact fixed argv and immutable schema-1 stdin, at most 512 KiB. Association edits reset acknowledgement. | Injected recording actor and harmless pinned receiving executable verify actual original bytes, including rule-first mixed order and distinct canonically equivalent UTF-8 paths. Malformed/traversing/type-mismatch controls observe zero launches; editing an acknowledged draft requires fresh explicit review. |
| P2 Honest response | Exact opaque/inactive read-only schema; sequential grouped kinds; internally consistent counts, supported losses/conflicts, hashes and bounded logical destinations. Conflict remains visibly blocked, not ready-to-import. | Healthy and conflict controls differ; each malformed member refuses without cache. A compiled omission of one actual admission guard must cause its named bad control to fail, then restored source passes. Calibrate a maximal 256-item synthetic envelope before freezing a proposed 2 MiB stdout cap. |
| P3 Review lifetime | Every selector/list/order/label/review/context edit, close, failure and current caller cancellation clears cached request/token/document. Old completion cannot repopulate or clear newer state. | Actually held completion released after an ABA edit round trip; omit only epoch admission for intended RED. Caller-only cancellation with the same selection separately proves spinner/cache cleanup. All fixture waits are bounded and fail diagnostically. |
| P4 Inert readable UI | Captured declarations are distinct from observed proposals. One readonly selectable document escapes controls/bidi, has no links or attachments, caps output without splitting scalars, and exposes qualification/loss/conflict text by scrolling. | Mounted off-screen own window and initial/scrolled pixels; exactly one NSTextView, real clip-origin/glyph intersection, no extra dispatch, no `.link` attributes. Display clipping is disclosed separately from stored fidelity. |
| P5 Owned zero-write transport | Concurrent private stdin delivery and pipe drain, 512 KiB input/16 KiB discarded stderr/15s deadline, bounded stdout. Timeout/cancel/overflow/nonzero yield no private diagnostics or partial success and reap only the owned child. | Real harmless receiving processes prove argv/stdin, inclusive caps/one-over, non-reading input, nonzero canaries, descriptor refusal, cancellation and timeout. Privately compiled accepted CLI over synthetic files proves actual read-only preview and setup-required refusal with tree fingerprints unchanged; no owner sources or provider calls. |
| P6 Shipping and limits | Restored focused suite, new snapshot, actual mounted pixels, debug build/full normal unfiltered Swift hook, source/roadmap union and immediate normal hooks/land (no DRYRUN) pass at exact hashes. | Retain every negative and fixture/orchestration error separately. Close only the new bounded preview task after acceptance. Broad original task 3, setup/Apply consent UI, real export/pilot, handoff, rollback and Mission remain open. No install/push/provider/owner-import claim. |

Compile, fixture, preflight and orchestration failures are not qualifying REDs.
Transport bound selection must be measured, not inferred from an attractive
small fixture. No test result, source review or missing process proves a gate
passed. Heavy phases serialize behind the current browser full-hook terminal
and peer holders; file-only isolated authoring may proceed in parallel.

## Deferred Apply

A later coherent unit must collect explicit data-retention consent, retain the
same original request bytes/token, admit actual privacy and revalidate fresh
inputs through Go. Apply may return a valid partial receipt with nonzero exit;
the read-only transport's zero-success-only policy must not discard or
reinterpret that future receipt. No auto-retry, setup, repair, rollback,
activation or such write authority is part of this unit.

## Actual outcomes

Native and actual CLI stages NOT RUN. Source-only implementation and controls
are prepared on whole03409f80; shipping acceptance is pending. Private pure
validator DriverQA has run: 32/32 (one healthy synthetic response and 31
expected fixed-category refusals), zero unexpected exceptions, natural0 in
0.029s at frozen private driver3faf2db9. This is instrument discrimination,
not actual Go output, UI transport, source authenticity, streaming caps,
vendor grammar or import acceptance. Criteria/raw outcomes are in
`/private/tmp/commandem-752-browser-evidence.TMfHGZ/driver-qa.g1xf2F/`.

### Initial response, picker and rendering control boundary

Criteria written before the compiled stage: healthy declarations/responses
must first calibrate; the unchanged candidate must refuse an impossible
two-source/one-byte total, a unique archive ID labelled duplicate, the slash
root picker error, and live directional/C1 metadata. Those four methods
predict fifteen intended assertions and no unexpected failures. No source
treatment has yet been applied and that prediction is not a measured RED.

Source-qualified Go alias semantics require a second positive/contrary pair.
Identical same-kind/hash/destination aliases with first `create` or
`already_present` and later `duplicate` must remain admissible. A later content
disagreement rewrites every alias to `conflict/identity_content`; all-conflict
groups with different hashes must remain admissible and visibly blocked.
Duplicates that are unique, first, different-kind/hash, or mixed with an
earlier or later same-ID conflict must refuse. The actual Go mapper's distinct
Cursor selected paths ordinarily have distinct IDs: these positive aliases
calibrate the core wire contract, not real Cursor duplicate delivery.

The two added methods preserve the original 31 methods and initial four
bodies, bringing the inventory to 33. Each of six contrary alias cases first
delivers an ordinary valid response. Prediction: the two alias methods add
twelve intended assertions, zero unexpected failures, and all three green
alias calibrations pass. If combined with the first four, the six-method
before stage predicts 27 intended assertions. Compile, healthy calibration,
delivery or unexpected failures invalidate that interpretation. Source and
tests will be frozen before any run; no fix follows a mere static prediction.


## Current-source continuation, 2026-10-16

The preserved draft was copied only after archive search normal integration.
Only additive Settings/Snapshot/filename hunks were migrated; current Audio,
gestures, archive search, reader/transport and protected guidance remain.
The six existing negative methods are unchanged before their first compiled
stage;27 failures remain a prediction. Native fixture safety corrections
will precede mounting and are distinct from production treatment.
The private current-CLI positive already yields grouped conversation/rule/rule
output, top-level activation-only loss and nested multiple unknown codes;
setup-required refuses with no source/archive tree change (atime excluded).
Swift decoder admission and actual mounted Preview delivery are NOT RUN.
No real export qualification, Apply/setup/retention consent, provider, pilot
or broad original task acceptance is inferred.


### Actual current-source baseline, before treatment

On whole7a2397b0 the six unchanged named methods compiled through the canonical
wrapper and naturally exited1 in336.529s (build included). Actual execution
was six tests, exactly27 intended assertion failures, zero unexpected, and
all healthy alias calibrations passed. The source was unchanged. This
convicts the predicted minimum-byte, duplicate/alias-group, slash-root picker
and directional/C1 escape gaps in this preserved preview draft. It is not a
regression shipped by main, which has no Cursor preview consumer yet.

The exact baseline eleven paths and waited-child logs are retained privately
before narrow treatment. Existing six method bodies stay unchanged through
restoration. Native safety/mounted-action instrumentation is a separate
fixture change, not evidence that the product guards were fixed.


### Restored calibration and delivered epoch omission

After the narrow treatment, all39 controls naturally exited0 in141.942s
(build included), zero failures/unexpected/skips. This includes the original
33, two new mounted/positive-alias methods and four actual producer controls.
The six before-stage method bodies remain byte-identical. The real Sheet's
five native field callbacks, acknowledgement Press and Preview Press deliver
one exact immutable request; only its synthetic source list is seeded.
The file panels and real external exports remain outside that control.

Actual current Go output passes grouped mixed input and top-level activation-
only/nested multiple-code loss admission through production transport/model.
Missing archive returns actual exit1 with zero retained stdout and a fixed
UI error; the separately captured CLI preflight establishes its exact
archive_setup_required diagnostic. The transport deliberately discards stderr
and this UI test does not claim it observed that category. All private
source/archive metadata/content fingerprints remain unchanged, atime excluded.

The source response-identity positives remain synthetic: no real native
Cursor export or actual owned no-op import is claimed. Private immutable CLI
fixtures require an explicit opt-in; every actual control ran, not skipped.
A Foundation-only preflight found standardizedFileURL rewrites the physical
private/var alias; lexical exact-path admission corrected only the fixture,
retaining physical ancestor/no-symlink/owner/mode/hash guards.

For P3, removing ONLY the post-await generation comparison naturally exited1
in34.150s including build: one test/one intended assertion failure/zero
unexpected. The actual held request was released after an exact draft ABA
round trip and wrongly republished its old result. The original source bytes
were restored immediately; affected restoration and full integration follow.
Initial and scrolled synthetic PNGs were inspected: fields, acknowledgement,
read-only qualification, counts, inactive rules and per-item conflicts/losses
are readable in one inert document. All mounted focus/closure guards pass.

Focused Go preview checks pass88 CLI and76 e2e/design test nodes, natural0,
zero skips/failures, private homes/support/temp and explicit child umask022.
Whole Windows mainf2e994df was adopted before restored native checks without
stash, preserving all owned nonmanifest bytes, three guidance preimages and
all foreign roadmap semantics. Go sources equal the privately compiled
producer base48e9ce64; its binary SHA256 and tree receipts are retained.

### Affected restoration

After exact epoch-guard restoration the combined preview/browser/search suite
naturally exited0 in49.072s (build included):81 tests, zero failures,
unexpected failures or skips. This reruns all39 new controls plus the42
accepted browser/transport/search controls. Initial/scrolled pixels and actual
native field/acknowledgement/Preview delivery were inspected/qualified before
this run; all focus/closure checks also pass here. Final production and test
pins are frozen for unfiltered integration. Normal hooks/land and task closure
remain pending; no installed-app or real-export/pilot claim follows yet.


### Full unfiltered native integration

The exact frozen production/test pins passed the unfiltered canonical Swift
suite naturally in534.435s, including build:3573 executed,43 explicit inherited
opt-in skips,zero failures/unexpected. All four current-CLI producer controls
ran under their private fixture opt-in; none was skipped. Full-suite source
pins remained unchanged, and the waited child was reaped without timeout.
The working Xcode was selected in this child environment only; no global
Xcode or installed-app change is implied. Normal source hooks/land and the
bounded task closure follow this terminal.


### Normal source land and bounded task closure

Source `390a6160af7295c9d2b610ea9c45f1a4d6e40693` passed normal commit hooks, including focused Swift and Snapshot controls, then normal workbench land exited0. Main and the durable bench were equal at source integration; no DRYRUN, hook bypass, push or restart was used. This record closes only `t-a397142c`; the original Mission752 desktop Apply/setup consent, real Cursor export/pilot, handoff and rollback work remains open.

The old eleven-path Cursor draft remains exact. Nine protected browser/search/transport/guidance paths retain their start hashes. Source and test pins match the full unfiltered suite. Private raw negatives, immutable current-CLI producer, mounted delivery/pixels, epoch omission/restoration and normal receipts are retained in orchestration/codex-752-cursor-preview-20261016. File-panel delivery, OS external-app activation and installed-app UI are not qualified. The default Xcode queued app build previously failed on Metal; passing child-only Xcode tests do not establish installed-app freshness.

| Criterion | Final bounded verdict |
| --- | --- |
| P1 | PASS for mounted fields, declaration acknowledgement, exact Preview argv/stdin and refusal controls. File-panel delivery remains outside coverage. |
| P2 | PASS for actual current-CLI grouped proposals and synthetic adversarial alias/count/loss cases; six before-stage controls yielded27 intended assertions. No real export fidelity claim. |
| P3 | PASS: actual held ABA completion fails when only epoch admission is omitted, then restored source passes. |
| P4 | PASS: actual mounted document, initial/scrolled inspected pixels, inert/escaping/bounds controls. No installed-app interaction. |
| P5 | PASS for owned child transport controls and four private actual-CLI fixtures; source/archive fingerprints unchanged. No Apply/setup/import mutation. |
| P6 | PASS for affected81, full3573/43explicit skips/0FAIL, focused Go, normal source hooks/land and protected pins. Installed-app freshness remains unqualified. |
