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

All runtime criteria are currently NOT RUN, not passed. Existing shared-unit
tests and Settings snapshots prove their bounded components only. The new
requirement record is verified by selected-roadmap/source inspection and normal
documentation commit gates. Runtime and installed-input acceptance stay open.
