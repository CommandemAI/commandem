---
mission_id: m-f888ab2a
---

# Middle-click gestures over the full pane and sidebar

## Trigger, evidence and mechanism

Owner report, 2026-10-11 (screenshot): the gesture area at the bottom of each
pane always shows "Mouse gestures disabled · Settings > Input" or a hint
string, and the owner asked for that area to become a real per-pane status
bar instead. Follow-up correction: the INTENDED gesture behavior was never
"draw inside a tiny strip" -- it was "draw anywhere on a pane, or on the
sidebar where allowed." Investigation confirmed both halves:

1. `DesktopGesturePadNSView` (menubar/Sources/CommandemMenuBar/
   DesktopGestures.swift) is mounted at exactly one call site
   (`CommandemWindow.swift`, `.safeAreaInset(edge: .bottom)`), a 26pt strip --
   too short to draw a real down-right or up-left stroke in. This matches
   `docs/design-mouse-gestures.md`'s own accepted scope ("The current capture
   surface is the visible pane-chrome strip"), so it is not a bug against the
   shipped design -- the shipped design itself was too narrow.
2. The sidebar has ZERO gesture code (confirmed: no reference to "sidebar" in
   DesktopGestures.swift). Sidebar rows carry a real `.contextMenu { rowMenu(p) }`
   (rename/archive/etc.), so any capture mechanism added there must not
   disturb it.

Mechanism found for a SAFE, immediate fix: nothing in this codebase uses the
middle mouse button (otherMouseDown/Dragged/Up, AppKit buttonNumber 2) for
anything. Grepped clean. That means middle-click-drag gesture capture can be
installed everywhere -- every pane's full content area, and the sidebar --
with NO click-vs-drag replay logic needed at all, because there is no native
behavior to preserve. This is categorically simpler and safer than extending
right-click (see Mission 745, the separate spike for that harder case).

Existing precedent for the exact plumbing shape: `FindShortcutController`
(FindShortcut.swift) already runs an app-wide `NSEvent.addLocalMonitorForEvents`
local monitor (the same class of pattern as `ProjectSwitcherController`) that
reads `PaneMarker`/`PaneMarkerNSView` tags painted onto each pane host
(`.background(PaneMarker(id: ...))`, two call sites in CommandemWindow.swift)
to resolve "which pane did this event belong to." Its OWN `.leftMouseDown`
monitor already observes every click in the app, including clicks on sidebar
rows, and never disturbs the sidebar's native click-to-select because it only
observes (always returns the event unmodified) -- live, proven evidence that
a local monitor coexists safely with the sidebar's `List`. The sidebar itself
carries no `PaneMarker` today; this Mission needs one added so a middle-click
monitor (and future work) can resolve "this event is over the sidebar."

The gesture ENGINE itself (`GestureDragSequenceRecognizer`, `DesktopGestureProfile`,
stroke resolution, `DesktopGestureOverlay`) is UNCHANGED by this Mission -- it
already receives samples via a generic `GestureSample`/`InvocationContext`
shape, not AppKit event objects directly, and the overlay already spans the
FULL window (`DesktopGestureOverlay(frame: content.bounds)` sized to
`window.contentView`), not just the strip -- confirmed by reading the overlay
mount code. Only the EVENT SOURCE and its CAPTURE AREA change; stroke
mappings, the profile, practice mode, and the existing right-click-in-strip
path are untouched.

## Explicit non-goals

- **Right-click capture is NOT expanded in this Mission.** The existing
  26pt-strip, right-click-only `DesktopGesturePadNSView` stays exactly as it
  is today, unchanged, so trackpad-only users (who have no middle button)
  keep their current capability throughout -- nobody's gesture access
  shrinks. Expanding right-click to the full pane/sidebar is Mission 745's
  spike, then a later Mission contingent on its verdict.
- **Not a new gesture vocabulary.** Same six strokes, same actions, same
  Settings > Input profile. This Mission adds a second INPUT PATH to the
  same engine, not new behavior.
- **Not the per-pane status bar's content.** This Mission only removes the
  dead "Mouse gestures disabled" hint text (middle-click needs no
  discoverability string burned into pane chrome; Settings > Input is where
  it's documented) and the stale right-click hint, replacing both with
  whatever Mission 743's status-bar content design lands (that doc does not
  exist yet -- write it, scoped to real pane content, if/when this work is
  picked up; do not invent per-pane status fields here).

## Criteria before treatment

| ID | Required behavior | Failure that rejects the change |
| --- | --- | --- |
| C1 | A new app-wide local monitor (matching FindShortcutController's/ProjectSwitcherController's existing pattern) observes `.otherMouseDown`/`.otherMouseDragged`/`.otherMouseUp`, filters to `event.buttonNumber == 2` (the true middle button; side buttons on some mice also deliver via `.otherMouseDown` with a different number and must pass through untouched), and drives the EXISTING `GestureDragSequenceRecognizer`/stroke-resolution/`DesktopGestureOverlay` unchanged. | A new gesture engine; hard-coding buttonNumber without a named constant/test; capturing a non-middle `.otherMouseDown` (e.g. a mouse's back/forward button) by mistake. |
| C2 | Coverage spans every detail pane's FULL content area (not a strip) AND the sidebar, resolved via `PaneMarker`/`PaneMarkerNSView` -- the sidebar gains its own marker (new; today only the primary/second pane hosts have one). | Coverage limited to the old strip; a pane or the sidebar silently excluded; a marker added that also changes Cmd+F routing behavior (FindShortcutController must stay behaviorally unchanged -- shared marker INFRASTRUCTURE, not shared routing decisions). |
| C3 | Because nothing else claims the middle button, capture is UNCONDITIONAL -- no click vs. drag disambiguation, no native-event replay, needed or attempted. A plain middle-click with no drag is simply absorbed (does nothing), matching the existing pad's own "no-op on a non-drag" behavior for its button. | Any replay/passthrough logic for the middle button (unneeded complexity that invites the same unproven risk Mission 745 exists to isolate). |
| C4 | The existing strip-confined, right-click-only `DesktopGesturePadNSView` path is verified UNCHANGED: same tests pass, same behavior, still works for trackpad users exactly as before this Mission lands. | Any regression to right-click-in-strip gestures, however incidental. |
| C5 | "Mouse gestures disabled · Settings > Input" and the enabled-state hint text are removed from the strip's drawing. What replaces them (blank, or real status content) is Mission 743's call, not invented here -- if Mission 743 is not yet built, leave the strip visually blank/neutral rather than inventing placeholder status content. | Inventing per-pane status fields not specified by a real design doc; leaving a now-inaccurate gesture hint in place. |
| C6 | Settings > Input discloses the middle-click path (even a one-line addition to the existing mouse-gestures section) so it is not a silent, undiscoverable feature. | Shipping a capability with zero in-app disclosure. |
| C7 | New tests follow `DesktopGestureNativeTests`'s established synthetic-NSEvent idiom (`NSEvent.mouseEvent`, off-screen windows at `(-10000, -10000)`), covering: a middle-click-drag over a PANE triggers the mapped action; a middle-click-drag over the SIDEBAR triggers it too (proving the new marker + monitor combination actually works over a real `List`); and a middle-click with no drag does nothing. Each new assertion is seen RED against the unmodified code before the fix, then green. | Testing only the pane case and asserting the sidebar case by reasoning; no RED control. |
| C8 | `swift build` clean; the full `DesktopGesture*Tests` / `FindShortcutTests` / `ChatFindTests` suites stay green; normal full Swift pre-commit hook passes. | A weakened or skipped existing test; `--no-verify`. |
| C9 | Lands normally through a Commandem workbench, roadmap entry marked done, no install/restart/push beyond the repo's own post-commit hook. Check `commandem workbench ls Commandem` and current `git log` for 742/743-adjacent work in `CommandemWindow.swift`/`DesktopGestures.swift`/`FindShortcut.swift` before starting -- multiple lanes have been landing in these files this session. | Editing the primary checkout directly; silent file collision with concurrent work. |

## Results

(Fill in on completion: which RED controls were observed, final test counts,
commit SHA, what Settings > Input disclosure looks like.)
