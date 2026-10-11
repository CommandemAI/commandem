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
  it's documented) and the stale right-click hint, leaving the strip neutral.
  Any later status content belongs to a future, not-yet-written status-bar
  Mission, scoped to real pane content; do not invent per-pane status fields
  here. Mission 743 concerns Trace/Replay evidence, not status-bar content.

## Criteria before treatment

| ID | Required behavior | Failure that rejects the change |
| --- | --- | --- |
| C1 | A new app-wide local monitor (matching FindShortcutController's/ProjectSwitcherController's existing pattern) observes `.otherMouseDown`/`.otherMouseDragged`/`.otherMouseUp`, filters to `event.buttonNumber == 2` (the true middle button; side buttons on some mice also deliver via `.otherMouseDown` with a different number and must pass through untouched), and drives the EXISTING `GestureDragSequenceRecognizer`/stroke-resolution/`DesktopGestureOverlay` unchanged. | A new gesture engine; hard-coding buttonNumber without a named constant/test; capturing a non-middle `.otherMouseDown` (e.g. a mouse's back/forward button) by mistake. |
| C2 | Coverage spans every detail pane's FULL content area (not a strip) AND the sidebar, resolved via `PaneMarker`/`PaneMarkerNSView` -- the sidebar gains its own marker (new; today only the primary/second pane hosts have one). | Coverage limited to the old strip; a pane or the sidebar silently excluded; a marker added that also changes Cmd+F routing behavior (FindShortcutController must stay behaviorally unchanged -- shared marker INFRASTRUCTURE, not shared routing decisions). |
| C3 | Because nothing else claims the middle button, capture is UNCONDITIONAL -- no click vs. drag disambiguation, no native-event replay, needed or attempted. A plain middle-click with no drag is simply absorbed (does nothing), matching the existing pad's own "no-op on a non-drag" behavior for its button. | Any replay/passthrough logic for the middle button (unneeded complexity that invites the same unproven risk Mission 745 exists to isolate). |
| C4 | The existing strip-confined, right-click-only `DesktopGesturePadNSView` path is verified UNCHANGED: same tests pass, same behavior, still works for trackpad users exactly as before this Mission lands. | Any regression to right-click-in-strip gestures, however incidental. |
| C5 | "Mouse gestures disabled · Settings > Input" and the enabled-state hint text are removed from the strip's drawing unconditionally. Leave the strip visually blank/neutral, with no placeholder status content. Any later status content belongs to a future, not-yet-written status-bar Mission, not Mission 743. | Inventing per-pane status fields not specified by a real design doc; leaving a now-inaccurate gesture hint in place. |
| C6 | Settings > Input discloses the middle-click path (even a one-line addition to the existing mouse-gestures section) so it is not a silent, undiscoverable feature. | Shipping a capability with zero in-app disclosure. |
| C7 | New tests follow `DesktopGestureNativeTests`'s established synthetic-NSEvent idiom (`NSEvent.mouseEvent`, off-screen windows at `(-10000, -10000)`), covering: a middle-click-drag over a PANE triggers the mapped action; a middle-click-drag over the SIDEBAR triggers it too (proving the new marker + monitor combination actually works over a real `List`); and a middle-click with no drag does nothing. Each new assertion is seen RED against the unmodified code before the fix, then green. | Testing only the pane case and asserting the sidebar case by reasoning; no RED control. |
| C8 | `swift build` clean; the full `DesktopGesture*Tests` / `FindShortcutTests` / `ChatFindTests` suites stay green; normal full Swift pre-commit hook passes. | A weakened or skipped existing test; `--no-verify`. |
| C9 | Lands normally through a Commandem workbench, roadmap entry marked done, no install/restart/push beyond the repo's own post-commit hook. Check `commandem workbench ls Commandem` and current `git log` for 742/743-adjacent work in `CommandemWindow.swift`/`DesktopGestures.swift`/`FindShortcut.swift` before starting -- multiple lanes have been landing in these files this session. | Editing the primary checkout directly; silent file collision with concurrent work. |

## Results

### Before-control implementation partition (2026-10-11)

The baseline is main `dd9557ea`, in `codex-744-middle-gestures`. The owned
partition is a new middle-event bridge and native tests; additive region and
window-gate mounts in `CommandemWindow.swift`; a shortcut-excluded marker
property in `FindShortcut.swift`; strip **drawing only** in
`DesktopGestures.swift`; Settings disclosure; this design and selected 744
roadmap. The recognizer, profile, resolution, overlay and right-button capture
methods remain byte-identical. Independent inventory identified the following
clarifications before controls or treatment:

- “Unconditional” means an admitted **enabled** middle-button cycle is
  consumed, including an empty click. The default-off profile, unrelated
  windows, sheets, hidden/removed regions and covering super-panes remain
  ineligible. Side buttons are never ours.
- Each region owns a separate, invisible instance of the existing pad engine.
  It never shares the strip's right-button latch. Its empty-click callback is
  an explicit discard, not native replay. Only admitted middle events are
  passed into that unchanged sequence engine.
- The sidebar uses the selected primary project's actions, not the row under
  the pointer. Its capture marker is excluded from shortcut enumeration. The
  companion and standalone previews have their own origin; unavailable actions
  stay unavailable, never fall through to another pane.
- A window-local gate refuses capture under Home, Settings, Notifications,
  Week or the project-switcher overlay. A context/gate change during a held
  sequence cancels it rather than retargeting.
- The original draft's Mission 743 status-content reference was stale:
  at that review, 743 was recorded as saved Gemini evidence. This unit uses
  the expressly permitted neutral strip, and invents no status content. After
  the design author's correction, the non-goal and C5 explicitly name the
  future, unwritten status-bar Mission; the accepted strip implementation is
  unchanged.
- C7's positive action/consumption assertions must go RED without middle
  capture. No-drag and side-button **zero-action** controls should already be
  green on that baseline; claiming those negatives must fail would be invalid.
  An inert new bridge shell supplies compile-time test interfaces only before
  treatment; all prior production event handling remains unchanged.

The native fixture must calibrate installed local-monitor delivery using an
actual `NSEvent` app dispatch path, not direct pad calls. Pane and the unchanged
production sidebar `List` controls require exact event button/window/point,
mounted marker containment, and actual mapped dispatch after release. Separate
handler controls cover consumption, foreign windows, profile/context/gate
changes, side buttons and empty clicks. A narrow fixture accessor may return
the real existing sidebar panel without launching the whole application shell.
All fixture windows are off-screen at `(-10000, -10000)`, with inert command
transport and isolated defaults. No installed app, provider, privacy grant,
signing, phone or recorder action is authorized by these controls.

Additional pre-control ownership checks: sidebar context includes the primary
region's transient instance identity, so replacing it with equal display
strings cannot retarget an in-flight stroke. A blocked→unblocked gate transition
between mouse samples must still cancel immediately; sampling only the final
gate value is insufficient. The project switcher's state transition likewise
cancels, without changing its existing routing.

Acceptance requires the intended absent-capture RED, matching treatment GREEN,
unchanged right-strip and Find/ChatFind suites, `swift build`, actual inspected
Settings/neutral-strip pixels, and the full normal unfiltered Swift hook before
normal workbench land. Peer 742 retains its current heavy slot; source-only
preparation does not acquire it.

### Instrument qualification (before handler treatment)

The first direct `swift test` attempt selected a downloaded Swift 6.1.2
toolchain against the current Xcode SDK and refused while compiling a dependency
manifest. No control ran; that is a setup failure, not a behavioral RED. The
repository's `swiftpm.sh` selects the supported Xcode toolchain.

The first compiled 16-case run produced 63 assertion failures, including one
unexpected Escape queue-identity error. Pane dispatch/consumption, real List
dispatch and stale strip-hint checks failed as expected, but the whole packet
is not certified. An independent reader identified that calibrating only mouse
up could miss a down/drag delivery failure. Before treatment, the instrument
therefore calibrates all three mouse event types, diagnoses exact queue metadata,
and requires a held preview before cancellation verdicts. Escape delivery also
requires its own pre-sequence calibration. Failed logs are preserved; no handler
or existing engine changes have been made at this stage.

The expanded calibration reproduced Escape's exact type/window with a measured
0.68-nanosecond timestamp round-trip difference (`baseline-3.log`), so the
fixture compares exact key code, characters, modifiers and window with a bounded
10-nanosecond timestamp tolerance. This is an instrument correction, not a
product guard relaxation. Before treatment, four further controls require:
transient project-switcher cancellation; refusal for an unregistered window or
attached sheet; complete canceled-cycle cleanup on controller stop; and a fresh
down retiring a lost-release origin without dispatching it. All still use the
unchanged engine and only fixture-owned windows. The final before-control packet
will be graded separately from the first two compiled, imperfect packets.

The final inert baseline (`baseline-4.log`, SHA256
`a0033842a96ec981ef0d03db1e96d261634d886fc311f6701fc13b3202a739b3`)
ran 20 tests: 107 intended assertions failed, zero unexpected failures. All
mouse/key calibration events were delivered once; the actual sidebar List and
pane mounted successfully. Four baseline-green cases covered named-button
calibration, ineligible origins, unchanged Find routing and other-button
passthrough. Missing preview/action/consumption and stale-hint assertions were
seen RED. Cancellation's baseline zero actions are not proof of its guards;
treatment must start from an admitted held preview and verify cancellation plus
fresh-cycle recovery. The complete current tests were pinned as
`2fe6bd46026b40ad70425ddf49dbe1ad546d51fbc458317b2948ca0f3940b4ea`.

The treatment is a local middle-event source only: it freezes the region/window/
gate at down, forwards samples to that region's separate unchanged pad engine,
and consumes admitted cycles through release/cancellation. Exact gate and
project-switcher transitions cancel immediately. Stop or a replacement down
cancels then calls the existing release cleanup, never dispatch/replay. The
existing right-button path changes only its drawing, and Settings documents both
input paths and default-off preference. Matching results are recorded below;
peer 742's whole accepted Links parent was adopted before treatment.

### Scheduling negative retained

The first matching attempt was **invalid orchestration**, not a behavioral
verdict. The launcher continued despite a fresh busy census and falsely posted
an empty one. Only its own Swift process was identified by exact working
directory, command and start time, then interrupted; the external terminal was
130 and zero tests completed. Foreign processes were not signaled. The log
`treatment-1.log` and board correction/closure remain retained. Future launch
must branch on the actual census result before any acquisition, and requires
the peer's explicit current handoff rather than a momentary quiet gap. All
prior instrument negatives and the qualifying inert baseline remain unchanged.

### Matching treatment and acceptance evidence

The final source is based on whole accepted main
`8875ef1d3df3284bcd460956099cb6a8eba11597`, including peer 742's Board and
Links work. Peer 742 explicitly handed over the compiler/native/land slot
after its Diff baseline ended; its unlanded Diff source was not imported.
The corrected launcher checks the actual census result before acquisition.

The matching `treatment-2.log` ran all 20 controls: **20 PASS, zero failures**,
natural external exit 0. Actual local-monitor calibrations delivered each
mouse event and Escape once. Both the full-pane host and the real production
sidebar `List` dispatched their mapped action once after release. Held-preview
controls now distinguish cancellation from never capturing: gate/switcher
transitions, origin replacement, foreign windows, sheet attachment, profile
changes, stop and lost-release recovery all pass. The final monitor closure
returns its captured event outside a Void actor-isolation block; matching
regressions below verify this warning-only wrapper correction too.

| Criterion | Actual verdict before the mandatory commit gate |
| --- | --- |
| C1 | PASS: named middle button, installed monitor and existing-engine action controls; side buttons 3/4 and ordinary left/right events pass through. Independent full source review confirms no recognizer/profile/resolution/overlay changes. |
| C2 | PASS within the mounted fixture: full pane and actual sidebar List dispatch; exact origin and smallest-region ownership; sidebar primary replacement cancels. Host mounts cover primary/companion/preview content and sidebar. Existing Find marker enumeration and companion route are unchanged. |
| C3 | PASS: admitted empty clicks are consumed with zero actions; no native replay; the next valid gesture dispatches once. Default-off/ineligible origins remain untouched. |
| C4 | PASS: existing right-strip native/profile/hosted suites pass in the affected run; engine and right-button methods are byte-identical. Practice drawing remains. |
| C5 | PASS: actual disabled/enabled strip PNGs personally inspected; both neutral, no stale gesture instructions. Accessibility labels are cleared for non-practice strips. No status fields invented. |
| C6 | PASS: actual Settings PNG personally inspected. It names full-pane/sidebar middle-button drawing, retained right-button strip, Escape, unmatched/empty no-op and default-off behavior; existing settings and practice canvas remain visible. |
| C7 | PASS: qualifying inert baseline 20 tests/107 intended failed assertions/zero unexpected, followed by matching 20/zero failures. Earlier setup, queue-instrument and orchestration negatives remain separately graded. |
| C8 | PASS: debug build (external exit 0), all 46 affected gesture/Find/ChatFind tests (external exit 0, zero failures), and the full unfiltered normal Swift pre-commit hook. No skip flags or bypass. |
| C9 | PASS: normal commit and immediate normal workbench land of `b0552f05` (both external exit 0), exact eight-path partition and selected 744 done; whole accepted peer parent retained. Post-commit explicitly DRYRUN: no installed-app, restart or push claim. |

Raw evidence and actual fixture pixels are retained under
`/private/tmp/commandem-744-middle.q3t6il/`: `baseline-4.log`,
`treatment-1.log` (invalid/interrupted), `treatment-2.log`, `affected-1.log`,
`build-1.log`, `middle-neutral-strip-{disabled,enabled}.png` and
`mouse-gesture-settings.png`. The normal commit/land receipt is retained there
as the final acceptance gate: `commit-1.log` records normal secret/roadmap/
workbench/full-unfiltered-Swift PASS and DRYRUN go=0/swift=1; `land-1.log`
records normal land exit 0. Primary and bench were clean/equal immediately
after land. All six tested source/test files remain exact in this doc-only
acceptance follow-up. Go and shared-package-pin hooks naturally skipped because
no corresponding files changed. The successful hook's compact output does
not expose a full-suite test count, so none is invented. The one-second
sample of the owned snapshot subprocess showed progress between rendering
calls; that diagnostic was read-only, and the subprocess then exited naturally.
Known own Swift/XCTest/snapshot PIDs were absent after the gate. Native fixture
evidence proves local event delivery and action routing, not a physical mouse
on the installed app. All earlier failed/invalid attempts remain preserved.
