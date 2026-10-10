---
mission_id: m-57de6f67
---

# Owner-required desktop gesture completion

## Trigger and observed gap

On2026-10-10 the owner asks where mouse gestures for switching tabs/projects,
closing a tab and undoing close are, whether Settings fully implements them,
and requires action feedback before release plus keyboard/unmatched cancellation.

Source inspection atce6d0157 finds Settings > Input > Gesture binding files.
GestureBindingSettings and its model explicitly manage local files only;
`captureLimitation` says saved bindings do not enable capture or run actions.
The desktop target has no use of GestureDragSequenceRecognizer or a native
gesture action dispatcher. Shared recognition/resolution contracts exist,
but are not a live input feature. ChatTabState.closing removes a tab and
ChatTabStore.closeTab removes its preferences; no closed-tab restoration
path was found. Existing right-click handling in DeferredMenu is menu behavior,
not gesture capture.

The mechanism is missing native capture/feedback/dispatch and restoration,
not a hidden enable switch or a proven recognition defect. Runtime completion
remains pending under Mission661 tasks4/5/8. This unit records requirements;
it does not activate bindings, change the installed app or certify live input.

## Required completion behavior

Retain the shared architecture and origin/native-input protections in
[the base design](design-mouse-gestures.md). The following owner requirement
delta governs the desktop completion:

- Support separate next/previous chat-tab and next/previous project actions,
  Close tab, and Undo close tab. The preview names the action and its actual
  originating pane/target. Project navigation is distinct from cycling the
  project's detail sections. Default strokes and custom bindings must be
  visible and editable in Input settings; a saved file alone is not activation.
- While holding the secondary mouse button, show the current recognized
  action before release, including unavailable or disabled reasons. Updating
  the path updates or clears the candidate. Tracking changes no selection,
  tab topology or provider state. A final valid match executes once on release.
- Escape cancels immediately and clears the action preview. Keep that sequence
  cancelled until its original button release; later movement/release cannot
  resurrect an action or open a menu. Context loss, timeout and malformed or
  overlong input retain the same terminal cancellation/rejection boundary.
- A drawn stroke with no exact available enabled binding cancels without an
  action or context-menu fallback. This supersedes the base design's unmatched
  stroke/menu fallback for this desktop completion. An ordinary right-click
  that never becomes a gesture retains its normal context menu once.
- Close tab shares the accepted existing tab-close request, including busy
  confirmation and protected root/sole-tab fallback. Undo close requires a
  bounded local restoration mechanism preserving the closed chat/file identity
  and draft instead of allocating an unrelated fresh conversation. Undo is
  unavailable when there is no restorable tab. Neither gesture may send a
  prompt, start a run, approve a tool or delete conversation history.
- Settings needs actual binding/action editing, enable/disable/reset, a
  non-dispatching recorder/tester and conflict feedback. Recorded/imported
  entries remain inert until valid explicit activation. Changing context or
  active bindings during capture cancels that capture. Preview feedback remains
  bounded, accessible and independent of transcript rendering.

Tab close/undo are explicitly requested local tab-lifecycle actions. They
extend the base navigation/presenter allowlist only through reviewed existing
close and new restoration handlers; arbitrary commands and other mutations
remain outside the gesture allowlist. This is not an approval of provider work,
account changes, history deletion or automatic prompt sending.

## Criteria before future implementation

| ID | Required proof | Control that must reject |
| --- | --- | --- |
| G1 | Native held-button fixture previews the exact current candidate before release, with no action yet. | Matching prefix followed by an unmatched suffix must clear the preview and perform nothing. |
| G2 | Release dispatches the same pane-aware handlers once for tab/project navigation and close. | Another window/pane or duplicate release must not receive a second action. |
| G3 | Escape cancels during capture and late release remains cancelled. | Movement after Escape cannot resurrect the candidate or open a menu. |
| G4 | Unmatched/disabled/unavailable/overlong strokes perform nothing; ordinary right-click retains its menu. | Unmatched stroke cannot be reinterpreted as an ordinary click; it cannot execute a previously matched prefix. |
| G5 | Close retains confirmation/fallback; undo restores the exact eligible closed tab/draft with a bounded local history. | Empty history, expired/foreign origin and non-restorable entry must not create a fresh substitute or send a prompt. |
| G6 | Real Input settings edits/activates valid bindings and explains unsupported actions; recorder never dispatches. | Duplicate binding, inert import or settings revision change cannot silently activate or retarget an ongoing gesture. |
| G7 | Off-screen native integration and normal full Swift/CLI/e2e gates pass on final implementation bytes. | Shared helper-only tests or configuration snapshots cannot certify desktop runtime capture. |

At the requirements-only commit 2d61b892, all runtime criteria were NOT RUN, not passed. Existing shared-unit
tests and Settings snapshots prove their bounded components only. The new
requirement record is verified by selected-roadmap/source inspection and normal
documentation commit gates. Runtime and installed-input acceptance stay open.

## Desktop implementation preregistration (2026-10-10)

The owner explicitly requests implementation. The native adapter will capture
secondary-button drags from a visible pane-chrome gesture strip. Editors, links,
transcripts, splitters and ordinary controls retain their native mouse ownership.
A local Escape monitor cancels only an already-owned sequence. Native preview
renders outside the SwiftUI transcript graph, with at most 256 points.

Defaults: left/right = previous/next tab; up/down = previous/next project;
down-right = Close tab; up-left = Undo close tab. Exact final strokes alone
dispatch. The Input settings profile activates these six allowlisted actions;
file import/export stays inspection-only. Settings has enable/disable/reset,
explicit stroke editing with conflict refusal, and a non-dispatching recorder.
Undo retains at most 10 local closures per pane for 30 minutes, preserving
original tab IDs, moved namespace, file descriptor and namespace preferences.
Dirty files refuse closure until saved/reverted; composers synchronously flush
before close. Restoring an occupied/foreign namespace refuses instead of
substituting a new conversation. Busy confirmation and root fallback remain.

First compiled native controls must be RED on the missing adapter: real
right-down/drag must preview without dispatch, and real up must dispatch once.
Treatment controls then grade G1-G6 including prefix invalidation, Escape +
late release, disabled/unavailable/overlong, native right-click, two origins,
settings conflict/revision/record-only, and exact undo identity/draft limits.
G7 requires complete normal Swift hook, CLI/e2e and off-screen visual evidence.
No installed-app acceptance, mobile, extra buttons or provider work is claimed.

## Implemented desktop mechanism and current evidence

The native DesktopGesturePadNSView owns right-down/drag/up only in a visible
26-point strip at the bottom of each live ProjectDetailView. Its shared
GestureDragSequenceRecognizer uses canonical window coordinates and the
existing 18-point/10-second desktop hypothesis. A native overlay draws at most
256 points and the current action without invalidating the transcript graph.
Only an exact final stroke matching the last previewed candidate dispatches.
Release-only extra segments cannot execute an unseen action. Escape, context,
binding revision, deactivation, removal and timeout cancel the sequence; the
latch survives through its release. A fresh native down retires a lost-release
sequence. Ordinary undrawn clicks forward to the native responder; drawn
unmatched/disabled/unavailable strokes never open a menu.

The originating pad binds tab navigation/close/undo to ProjectDetailView's
selected pane. Project navigation resolves one window-owned endpoint, then
uses the existing sidebar order without wrap; a second-pane gesture changes
that pinned pane rather than broadcasting to other windows. The endpoint is
resolved once per capture and held weakly, avoiding per-move view-tree scans.
Composers flush before selection/close/project changes. Busy close still uses
the existing confirmation, and protected root/sole tabs use the existing
Roadmap/stay-Chat fallback. Dirty files refuse close until saved or reverted.

ChatTabStore retains memory-only closure records (10 per pane, 32 globally,
30 minutes, at most 512 KiB of namespace preferences per entry). Undo restores
the original ID, position, moved namespace/file descriptor, draft, model,
account selection and session preferences before remounting. It creates no
substitute ID or prompt. Occupied/foreign namespaces, duplicate files or
changed preferences refuse restoration. Identical late teardown writes may
be restored safely; changed writes are never overwritten. Undo expires at
restart. Oversized retention refuses close and preserves the open tab.

Gestures start off, matching the approved opt-in design. Settings > Input >
Mouse gestures controls the live six-action profile:
global/per-action toggles, editable canonical strokes, explicit conflict swap,
reset and a non-dispatching recorder. Apply is the explicit activation step
for a recorded stroke. The older file editor remains inspection-only, visibly
distinguished from this active desktop profile. Undo Close Tab is also in the
menu and on Command+Shift+T through the existing pane focus route.

### Discrimination and verdicts before the mandatory gate

The compiled missing-adapter baseline ran the actual NSView mouse callbacks:
DesktopGestureNativeTests.testHeldNativeDragPreviewsBeforeReleaseAndDispatchesOnce
failed two intended assertions (preview absent and no release dispatch), with
zero unexpected failures. Restoring the adapter made both pass.

Two additional hosted samples were INVALID as product failure evidence:
the first assumed SwiftUI Toggle was an NSButton; the second traversed AX
without enabling the local accessibility environment. The corrected hosted
fixture enables that environment, presses real control accessibility actions
and verifies actual live profile changes. These samples are retained in the
private receipts; neither is counted as a gesture-control RED. Visual review
found the default-stroke document compressed to three lines; fixed vertical
sizing preserves all six, verified in the corrected image.

Frozen focused run: 45 tests, zero failures (11.272 seconds), including:

| Criterion | Verdict and evidence |
| --- | --- |
| G1 | PASS: real held-button native callbacks preview without dispatch; unmatched suffix clears candidate. |
| G2 | PASS within scripted scope: exactly-one release, native origin window/secondary-pane project endpoint, and mounted production ProjectDetail tab cycle/close/undo callbacks. Window callback source inspection confirms existing sidebar selection wiring. |
| G3 | PASS: Escape key path clears preview, later movement/release stays cancelled; foreign-window Escape passes through. |
| G4 | PASS: disabled/unavailable/overlong/unmatched/context/revision/deactivation controls; undrawn native click forwards once; unseen final segment cannot dispatch. |
| G5 | PASS: mounted busy confirmation/root fallback and exact undo draft/ID/file/moved namespace; empty/foreign/expired/changed/oversized and ten-entry bound controls. |
| G6 | PASS: real hosted toggle/reset/record/Apply, conflict refusal/explicit swap, persistence, unknown-action negative and revision cancellation. Record before Apply leaves bindings unchanged. |
| G7 | Full uncached Go suite PASS, including complete CLI (38.970s) and e2e (61.548s), plus vet/build. PENDING mandatory normal full Swift commit gate at this preparation point. Off-screen preview/settings PNGs inspected. |

Physical mouse/trackpad ergonomics and threshold calibration remain unmeasured.
No installed-app, mobile, extra-button, trackpad-swipe, public release or
provider acceptance is claimed. Original broad Mission661 tasks remain open;
this unit completes its explicitly bounded desktop runtime task only after
normal acceptance. The full hook/land receipt is recorded on the scoped board
and in the subsequent accepted-source documentation closeout.

### First mandatory full gate negative and final-source correction

The first normal unfiltered Swift hook did not pass. It reached Matrix host
tests with two failures (one unexpected) and later stalled at the async failed
account-catalog test. Own process sampling showed 80 blocked NSAnimation
workers and the XCTest async waiter, at zero CPU. Only that owned XCTest was
interrupted; the failed hook and sample remain in the private receipts.
No commit, normal land or full-suite acceptance resulted from this attempt.

Only owned off-screen fixture windows now disable window transition animation
and stop their native progress indicators before teardown (one owned indicator
observed and stopped). Production animation defaults are unchanged. This is
resource cleanup supported by the sample; causation of the earlier full-order
starvation is not proven. An independent source check also found two design
mismatches before acceptance: opt-in should start off, and ActionRef IDs must
come from the registered keyboard-command vocabulary. Both are corrected. Six
general local keyboard commands now register the same chatTab/project command
handlers; the native allowlist uses those exact IDs with keyboardCommand family.
The profile carries no arbitrary executable command.

Final-source normal-environment controls (no global SNAPSHOT flag): 69 tests,
zero failures, 28.108 seconds, including the new opt-in/registered-ID control,
the native/settings/store controls and unchanged MatrixSuggestionHostTests and
ProjectSavedViewsTests. Both previously stalled/failing suites pass in this
bounded combined order; full-order acceptance still requires the retried
mandatory normal hook. This supersedes the earlier 45-test source snapshot.

Final registered-ID/opt-in source has complete CLI34.985s and e2e59.220s
PASS. Go source is unchanged from the accepted full uncached suite/vet/build
above. The retried normal unfiltered Swift commit hook is still the required
full-order acceptance boundary, with a 15-minute owned-run timeout to avoid
leaving a stalled gate running indefinitely. A timeout is failure, not a skip.

### Actual normal runtime acceptance

The corrected normal unfiltered Swift commit hook passed in384.703 seconds
with no timeout. Secret, roadmap and workbench gates passed; post-commit
DRYRUN prevented installation/restart. Runtime commita49f0cf7f24cb0667b0bc88032d549a4f880e2ef
landed normally onto clean main with identical runtime/test bytes. G7 is now
PASS for scripted/local runtime acceptance. The actual full-app Mouse gestures
Settings snapshot was visually inspected as well as the held native preview.
The earlier failed/hung normal attempt remains a negative result; the retry
does not establish an isolated cause for that prior resource starvation.
Installed-device, physical calibration and mobile acceptance remain open.
