---
title: Native mobile read-only recovery inbox
description: Inspect retained retry and conflict evidence without delivery or repair.
mission_id: m-bf5eb082
---

# Native mobile read-only recovery inbox

## Trigger, evidence and mechanism

The owner requested continued coordinated batches after relaunch. At selection,
bounded task `t-e910ae57` was pending: desktop and CLI inspected retained
retry/conflict evidence, but the authenticated web server had no recovery-inbox
route and the native phone had no reader. The existing Go `InspectRecoveryInbox` is explicitly
non-mutating; the shared Swift `CollaborationRecoveryInboxEnvelope.decode`
enforces byte, schema and evidence checks. Ordinary `CommandemAPI.get<T>` uses
plain JSONDecoder, so simply decoding this envelope through that helper would
skip its admission checks.

Reuse these existing owners rather than inventing a second recovery engine.
This inbox belongs to the selected Mac connection, not an inferred project:
entries have binding/source evidence but no guaranteed project identity.

## Criteria written before implementation or controls

| Criterion | Required verdict |
| --- | --- |
| M1 | Authenticated GET returns the same retained inspection contract; an unauthenticated request fails and a non-GET cannot inspect/mutate. The absent route must first produce the intended RED in an actual server control. |
| M2 | Empty/populated/corrupt/missing and legacy-support GET fixtures retain full original bytes and path metadata. No migration, quarantine, lock, provider request, dispatch or persisted recovery mutation is added. Existing paired-auth corruption can quarantine its devices state, and existing server construction can migrate legacy support before a request: do not claim unconditional whole-server no-write. |
| M3 | The native API calls only the new GET and invokes the shared static decoder. Oversize, unsupported schema, bad state/attempts and duplicate entry IDs fail with content-free UI errors; no plain-decoder acceptance. |
| M4 | Connection/profile/token changes, cancellation and superseding/reset reads cannot publish old evidence. Every load captures the selected Mac context; a failed refresh never certifies stale data as current. |
| M5 | Render one selectable document, not composed row stacks. Bound each section to 40 entries, fields to 512 UTF8 bytes, evidence to 8 pairs, unknown names to 32 and the document to 64 KiB. Disclose truncation and unknown revisions; escape control characters. No inferred account/project/provider health joins. |
| M6 | A navigation entry remains accessible while Review is empty/loading/failed. Explicit Retry loads evidence only; no operation retry, send, approve, conflict repair or dispatch action is exposed. Synthetic demo evidence is labelled. |
| M7 | Known-green/red server/API/model/document controls discriminate, complete Go CLI/e2e and iOS logic tests pass, and appropriate actual UI/snapshot checks prove normal and large-text navigation/rendering before native acceptance. Preserve failed/blocked gates; no installed-phone or whole-suite claim from a logic run. |
| M8 | Land one coherent normal-hook unit and update only the bounded selected615 task. Broad parity, bulk retry, live provider and physical-phone acceptance stay open. No signing/TCC or installed owner-app/phone install/restart, provider calls, quota study or push. A test-product deployment to the owned simulator is part of the scoped UI control, not installed-app acceptance. |

## Exact partition

Go: one route in `cmd/commandem/web.go`, new
`web_collaboration_recovery_inbox.go` and `_test.go`.
Native: a narrow authenticated raw GET seam in `ios/Sources/CommandemAPI.swift`,
new `CommandemAPI+RecoveryInbox.swift`, `MobileRecoveryInboxModel.swift` and
`MobileRecoveryInboxView.swift`; Review navigation in `ApprovalsView.swift`;
logic inclusion/exclusion in `ios/Package.swift`; scoped API/model/document and
UI tests. This ledger and selected615 record only. Desktop `menubar/`, existing
destination API behavior, shared contracts, engine/state/auth semantics and
other lanes' pane Find files remain unchanged.

## Historical source-only preparation

At this stage runtime was NOT RUN. Criteria preceded source authoring. The
preparation included eight server controls, sixteen API/model/document methods
and seven UI methods. The server route remained absent until its intended RED
was observed. Independent complete saved-source review found no concrete
integration blocker; that was not compiler or runtime acceptance.

Mission743 landed as `41073a52`; this workbench advanced to that whole accepted
parent without overlapping the eight incoming paths. The peer's Mission742
Activity/native window owned heavy acceptance. This mobile unit launched no
compiler or test until that actual phase closed.

AccessibilityXXXL was deliberately unqualified: fixed explanatory/error/Retry
headers could compress the document viewport. The authored UI instrument checked
usable height, Retry visibility, bounded scrolling and final-line reachability;
the real output and pixels must decide the verdict. Synthetic demo Review
states do not establish live Review transport or physical-phone behavior.

A phone unlock/launch is separate from this feature's acceptance and does not
authorize installation or a live provider call. No device action occurred in
this source-only preparation.

## Actual controls and retained negatives

The compiled original authenticated route control exited 1 with the intended
404 before implementation. The minimal GET/inspector handler then passed seven
of eight server methods; the legacy test found a directory rename before its
request census. Source tracing convicts existing construction:
`newWebServer -> newPushManager -> loadSubs -> subsPath -> stateDir -> support.Dir`.
The new handler already uses `InspectionPath` and does not invoke that chain.

The corrected legacy instrument constructs the server under its explicit
legacy-directory override, then clears that override before the real GET. Its
nonempty retained retry/conflict IDs, whole-tree preservation and absent-new-
directory assertions remain unchanged. This isolates request behavior without
pretending the existing startup migration is absent. Both original failures
remain in `/private/tmp/commandem-615-mobile-recovery.REPrWN/` as
`baseline-route.log` and `treatment-server.log`. Restored treatment and native
acceptance remained required after that negative.

The corrected eight server methods now pass, and the complete Mac logic
harness passes 163 tests, including all sixteen new methods. UI acceptance is
next: one serial Debug batch of the seven authored UI methods on the existing
available iOS27 simulator, jobs2/nice15, pinned dependency versions with no
automatic resolution/update, and `collect-test-diagnostics never`. A private
controller bounds the operation to 900 seconds and reports native and external
terminals separately; any failure stops dependent acceptance. The simulator
begins Shutdown and is the only permitted fixture device. This is not a phone
launch, signing or owner-app operation. Actual geometry and screenshot review
must still establish normal/AccessibilityXXXL behavior.

### UI instrument correction, criteria written before the next sample

The first actual seven-case UI batch naturally exited 65 (external 65), with
seven failures at the same label read. The query selected `Any`, while SwiftUI
exposed both the demo Label's Image and StaticText with that identifier. This
convicts an ambiguous test query, not missing demo disclosure or broken layout.
Keep the negative `mobile-ui-1.log` and result bundle; select the unique
StaticText without `firstMatch` or weakening any product assertion.

Independent source review also found that logging the requested UIKit category
does not prove effective large-text delivery: ordinary size could pass all the
named XXXL assertions. Before another UI sample, expose the actual SwiftUI
`dynamicTypeSize` as an accessibility value on the existing disclosure, only
in DEBUG demo mode (no new layout). Ordinary cases must observe `large`; XXXL
cases must observe `accessibility5`. Use one explicit category argument rather
than duplicate defaults. A single intentionally ordinary-category XXXL control
must fail this effective-size assertion; restore the actual XXXL input before
the seven-case treatment. Existing visibility, viewport, scrolling, refresh,
privacy, absence-of-mutation assertions and deadlines remain unchanged.

The inherited Go inspector uses unbounded `os.ReadFile`. The native decoder's
2 MiB admission limit is not a bound on Go store reads, HTTP transport memory
or server response construction. No such resource bound is claimed here.

### Measured layout and viewport correction

The ordinary-category XXXL control failed exactly at effective-size equality:
observed `large`, expected `accessibility5` (native/external65, no signals).
The restored seven-case sample then observed the actual requested categories;
four cases passed and three reached the document's natural scroll endpoint but
failed the old bottom boundary. Native/external65 and all receipts remain.

Root and independent reviewer personally inspected the exported populated and
empty endpoint PNGs from a faithful closed result copy. Both final nonblank
strings are complete above the floating tab capsule. The old oracle conflated
a Review button's expanded hit frame with opaque navigation, and Text's final
newline with a final glyph. That boundary is not evidence of occlusion.
Separately, the XXXL demo, read-only and empty headers are visibly ellipsized:
fixed headers compress because only the document can scroll. This is a real
layout defect.

Before treatment, require a single page ScrollView around the existing header,
control and single selectable document Text. Headers must wrap to intrinsic
vertical size; no font reduction or line limit. At XXXL, controls may be below
the first fold: deliberately scroll each into view with bounded overlapping
captures and retain their labels, effective-category and hittability checks.
The document must fit its actual clipping viewport at the natural endpoint;
do not invent an opaque-tab boundary from button hit frames or add a numeric
tolerance. Actual endpoint pixels must independently show the final glyphs
above navigation. This machine clipping check plus pixel review does not
claim an automated measurement of the floating capsule's opaque shape.
Keep all model/API/Go behavior, source bounds and original product assertions.
Normalize the new demo disclosure's punctuation to the project's no-em-dash
user-string convention without changing its meaning.

## Final verified source outcome

The single page scroller restores intrinsic-height headers without changing
API, model, decoder, recovery operations or font size. Actual `mobile-ui-3`
completed naturally with seven unique PASS, zero FAIL/SKIP, native0 and external
controller0 in 327.595 seconds. All six source pins matched before/after; no
timeout or signal occurred. Ordinary cases observed SwiftUI `large` and the
three XXXL cases observed `accessibility5`. All original labels, no-mutation,
refresh, Review-state navigation, viewport and overlapping-scroll assertions
remain in the passing source.

Final endpoint and header PNGs were exported from a faithful closed result
copy. A pre-copy inventory contains 111 original files / 14,870,871 bytes;
all original members and the original result remained path/type/size/byte exact
after export. Only the copy gained the reader's `database.sqlite3` (638,976
bytes). This is separate from the UI2 copy, whose original pre-copy inventory
was not retained and therefore cannot establish before/after preservation.

The actual ordinary and XXXL screenshots show complete wrapped demo and
read-only disclosures, reachable Retry load, distinct empty/error presentation
and final populated `at` / empty `snapshot.` glyphs above the floating tab
capsule. At XXXL, content below the fold remains ordinary scrollable content,
not truncation. The clip-frame assertion is not an opaque-capsule measurement;
actual pixels provide that bounded endpoint evidence. The seven-case batch
does not include an XXXL incompatible-recovery-error fixture: its XXXL failed
Review fixture opens populated evidence. No such error-state pixel acceptance
is inferred.

| Criterion | Actual verdict and evidence |
| --- | --- |
| M1 | PASS: real absent-route RED; restored authenticated GET, unauthenticated refusal and non-GET controls. |
| M2 | PASS for the new request handler: all retained store-shape, byte/path and legacy request controls pass. Existing auth/construction side effects and unbounded store reads remain disclosed. |
| M3 | PASS: real URLProtocol GET uses bearer/15-second transport and shared static admission; twelve plain-Decodable-positive invalid envelopes are refused, including the byte limit. |
| M4 | PASS: exact-byte context, held response/reset, cancellation, single-flight and late success/failure controls; stale documents clear on refresh. |
| M5 | PASS: renderer controls exercise the 40-entry/512-byte/8-evidence/32-name/64-KiB limits, explicit unknowns and escaped controls. One selectable native document is retained. |
| M6 | PASS: seven actual synthetic UI cases retain explicit read-only labels, Retry load and navigation from empty/loading/failed Review; no mutating recovery action is exposed. |
| M7 | PASS for the scoped local source: complete iOS logic 163PASS, final UI7PASS, complete uncached Go 9,212PASS / 20 named SKIP / 0FAIL, backend race14PASS, vet and build. Initial failed samples remain evidence, not erased results. |
| M8 | PASS: source `8b9999affbf3aef0fa6ed6ae04f72daf9067cffd` landed normally with exit0 after all applicable hooks passed. Only bounded task `t-e910ae57` is complete; broad originals, live pairing/provider and physical-phone acceptance remain open. |

The full Go run includes complete CLI (50.046 seconds) and e2e (81.813 seconds),
135 passing packages plus seven explicit no-test-file packages; the twenty
named test skips are unchanged live/optional gates, not hidden failures. The
backend race run has fourteen terminal PASS including six shape subcases,
zero FAIL/SKIP and natural/external0. The full Go, race, vet and build receipts
bind unchanged backend/module hashes. All verification is local; UI fixtures
are explicitly synthetic and do not prove a live paired Mac or phone install.

Logs, native/controller receipts, retained REDs, faithful result inventories
and actual PNGs are under
`/private/tmp/commandem-615-mobile-recovery.REPrWN/`. Original UI1 ambiguity,
the size-omission RED and UI2 layout/oracle negatives stay graded separately.
No installed-app/phone deployment, restart, signing, permission, provider call
or whole-Mission acceptance follows from this bounded source verification.

Normal commit `1679bb2b` rebased onto the whole incoming `d9d29392` parent and
landed as `8b9999af`. All twelve source/document pins were preserved through
that land; integration changed only the exact bounded task and causal comment
relative to incoming roadmap semantics. Fmt, vet, mod-tidy, secrets, roadmap
and workbench hooks passed. The desktop Swift hook correctly reported no-files
SKIP: actual iOS logic/UI runs above provide native evidence instead.
Post-commit was explicitly DRYRUN (`go_changed=1`, `swift_changed=0`), not an
install. Own verification groups were absent and the sole fixture simulator
was Shutdown at release. The superseded plan-only queued run was verified
never started/no PID before exact cancellation; no runner or signal was used.
This small ledger closeout changes no tested implementation byte.
