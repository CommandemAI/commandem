# Design: mouse gestures + custom taps (Pathem standard)

## Trigger
Owner: "add support for mouse gestures and maybe custom taps too... take
a look at pathem's implementation... and the minimum standard."

## Pathem's implementation (confirmed by inspection, file:line)
In-app only — right-button drag stroke recognition via view overrides
(`rightMouseDown/Dragged/Up`), no event taps, no global monitors, **no
Accessibility/Input Monitoring permission needed**.
- Pure recognizer: `PathemEngine/MouseGesture.swift` — `reduce()` quantizes
  into up to 4 directions after an 18pt move threshold, merging repeats.
- Collection: `MouseGestureTracker.swift`; dispatch via `DragSessionEvent`
  through `BrowserViewController+InputDispatch.swift`.
- Two gesture families: navigation strokes on empty space (back/forward/up/
  new-tab/close-tab/Quick-Look) and item flicks (open/copy/move/trash) —
  **the item-flick map is NOT actually user-editable despite the docs
  claiming it is** (`BrowserViewController.swift:159` never loads it from
  config). Don't repeat that gap.
- Visual feedback: `DragTrailOverlay.swift` — a fading trail,
  `hitTest` returns nil so it never steals clicks, a tip badge names the
  resolved command + its keyboard shortcut.
- Conflict handling: empty/unbound stroke opens the normal context menu;
  left-drag is untouched; disabled commands don't consume a stroke.
- Settings: a command table + a draw-to-record `GestureRecorderView`;
  bindings persist as a diff over defaults (empty string removes a
  default). 6 unit tests cover thresholds, jitter, and the settings
  round-trip.
- No tap-zone/multi-finger/tap-and-hold support in Pathem at all —
  middle-click is the only "custom tap," and it's a bare on/off toggle,
  not a configurable binding.

## Commandem's starting point (confirmed by inspection)
`KeyBindings.swift` (512 lines) already has an editable id-to-command
map persisted in UserDefaults with a settings sheet and tests
(`KeyBindingsTests.swift`) — this is the natural command-dispatch target
for gestures, so a gesture resolves to the SAME `KBCommandAction` ids
keyboard shortcuts already use, not a second action vocabulary.
`ZoomableImageView.swift:136` already overrides `magnify(with:)`.
`DeferredMenu.swift:244` already overrides `rightMouseDown`. No stroke
recognizer, trail overlay, or gesture map exists yet.

## Design (minimum standard, beating Pathem on the one real gap)
1. Pure Swift recognizer (no AppKit import), ported logic from Pathem's
   `reduce()`: 4-direction quantization, configurable move threshold,
   repeat-merge, stroke-length cap. Unit-tested standalone.
2. Right-drag stroke capture scoped to the chat/transcript panes (not
   global — matching Pathem's in-app-only posture, so **no Accessibility
   or Input Monitoring permission is required**). A stroke dispatches to
   a `KBCommandAction` id; an unbound or empty stroke falls through to
   whatever right-click already does there.
3. Gesture map persists as a diff over defaults (same pattern as Pathem),
   and — unlike Pathem's item-flick gap — the loader must actually read
   user overrides on every binding family, with a test asserting that
   specifically (the regression class to guard against).
4. Trail overlay: fading stroke + a tip badge naming the resolved command
   and its keyboard-shortcut equivalent (reuse `KeyBindings`' existing
   display-string helper so the two surfaces never drift apart).
5. Settings pane: command table + draw-to-record, mirroring
   `KeyBindingsView`'s existing structure so it reads as one feature
   family, not two.
6. "Custom taps" (the part Pathem has none of, this is where we beat the
   standard, not just meet it): middle-click (button 2) and back/forward
   mouse buttons (3/4) as bindable actions; trackpad `swipe(with:)` as a
   third optional binding family. All default to a sane built-in (e.g.
   back/forward buttons -> navigation) but are rebindable through the
   same table.

## Scope boundary
Explicitly NOT in scope: any global/system-wide gesture capture (CGEvent
tap, Accessibility permission). If a future mission wants gestures outside
the app's own window, that is a new permission-bearing feature and a
separate, explicit decision — not a silent expansion of this one.

## Tasks
1. `GestureRecognizer` (pure, unit-tested): direction quantization,
   threshold, repeat-merge, cap.
2. `GestureMap` + defaults-diff persistence + loader, WITH a test proving
   every binding family (not just navigation) honors a user override.
3. Right-drag capture in the chat/transcript panes, dispatching to
   existing `KBCommandAction` ids.
4. Trail overlay (non-hit-testing) + tip badge.
5. Settings pane: table + draw-to-record sheet.
6. Middle-click + back/forward-button + trackpad-swipe bindable actions.
7. `make live-snapshots` scripted through a gesture capture + the
   settings pane (window-level interaction, not just static appearance).
