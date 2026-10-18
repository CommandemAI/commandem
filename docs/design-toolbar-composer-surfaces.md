# Toolbar and composer surface audit

The owner likes the glass toolbar treatment but reported off-center icons and
a mismatch with the default theme, and requested the same treatment for the
input area. Three independent source reviewers examined layout, palette and
composer behavior on 2026-10-18.

The project strip proposes 28 points while its 28-point chips acquire another
3 points of glass inset on each side. Icons already have center-Y constraints
inside their chips. Measure the actual mounted allocation before changing
glyph offsets. Separately, the glass track mixes black/white with the accent,
ignoring the existing theme surfaces; the composer uses the inset palette.
The toolbar hosts also omit the active theme's accent precedence.

## Direction

Keep one glass surface per strip and one rounded rectangle around the entire
composer. Use the existing theme surface vocabulary and native semantic
backgrounds for System Default. The ground is neutral; selection, focus and
Send carry the accent. Preserve the compact underline choice. Give the
composer a fixed 12-point radius as it grows, aligned content edges, a quiet
divider and a visible keyboard-focus outline. Reduce Transparency gets a real
opaque fallback; Increase Contrast gets a stronger boundary.

Preserve the native text editor's 24–120-point sizing, marked text, undo,
draft flush, keyboard submission and recall, menus, press/drag ownership and
the existing isolation boundaries. No extra blur per button, animation while
typing, subprocess in a render path, or new provider behavior.

## Checks written before the baseline

1. Mount the actual project and chat toolbar hosts in a synthetic window.
   Record bar/chip/icon/label frames. A project chip must retain its 28-point
   height, fit both glass insets and share the strip's centerline within
   0.5 point. Underline and the existing chat strip are healthy controls.
2. A neutral track's backing must not change when only the accent changes.
   Check the real effect backing, rather than a second copy of its formula.
3. The native input must have a stable accessible name independent of its
   manually painted placeholder.
4. Inspect two composed default-theme light/dark samples before expanding the
   gallery. Require the actual production controls, not lookalike mockups.
   Capture geometry and view identity alongside pixels. Do not claim mounted
   interactive behavior from a static composer-content snapshot.
5. Then cover authored theme surfaces/accents, underline, narrow widths,
   multiline input, contrast/transparency fallbacks, focus and pressed-chip
   preservation. Run relevant native regressions and the full integration
   suite before landing. Retain failed attempts and explicit coverage limits.

Initial source findings are concrete; their exact on-screen displacement and
native material composition remain to be measured. Installation and an
owner-chosen relaunch are separate from source and synthetic UI validation.

## Baseline and design decisions

The mounted baseline measured a 28-point glass project strip, fitting height
34, and 28-point chips at y=3: the center is 3 points too high and the upper
margin is -3. Underline project controls fit correctly. The real material
backing changed from red to blue when only the accent changed. The native
editor's accessible label was absent. Two natural failing runs and their raw
output are retained in the private orchestration evidence.

The first instrument compared raw symbol frames rather than AppKit alignment
rectangles. Those assertions also failed in the healthy underline control.
The corrected alignment-rectangle check passes without moving any glyph.
Additional chat measurements refuted the proposed healthy chat-center control:
its 24-point chips are also displaced inside a fixed 34-point allocation.

Both strips will therefore use 28-point controls, a 34-point glass track and
a 28-point compact track. The chat control growth from 24 to 28 is an explicit
consistency/click-target improvement. Sizing follows the *rendered* stack's
fitting height, so a style request deferred during a press does not prematurely
shrink the host. The original 24-point baseline source and results remain
preserved; this intentional density change is separate from the measured
allocation fix.

## Qualified candidate

The corrected mounted candidate measures 34-point glass strips with 28-point
controls and equal 3-point margins; compact strips measure 28 points with
zero added inset. The backing no longer changes when only the accent changes.
All three first candidate checks passed. A subsequent 12-test sample passed
actual native focus/blur, rapid coalescing/latest callback, dismantle, authored
palette fallback, opposite native appearances, opaque backing/material hiding
and fixed-radius resizing. Its default light/dark images were independently
viewed by the committee.

The expanded selection passed 41 methods, including existing style deferral,
style reversal and cross-pane tests. Additional fitting-height assertions keep
the rendered geometry unchanged during a press. Four actual-window images
cover default light/dark, a synthetic navy theme at 680 points and compact
mode at 680 points. These were viewed and checked for centered controls,
neutral or authored grounds, visible Send control and unclipped boundaries.
Capture receipts include actual window/content bounds and PNG dimensions;
these can differ from declared host dimensions, so no pixel-equal light/dark
allocation claim is made.

The compositor fixture mounts the real bars and production composer content,
but not the ChatPaneView state owner. Its images qualify initial static
appearance, not interactive pane isolation or live typing. Actual focus is
qualified separately through ComposerField. Opaque/high-contrast behavior is
qualified through the real track and resolver tests, not screenshots of OS
accessibility settings. Two attempted environment-injection fixtures failed
to compile because the SDK properties are read-only; both are retained as
invalid setup attempts. No product workaround or accessibility override was
introduced. Native dependency/debug-symbol and build-engine warnings remain.
The unfiltered native integration gate and installation are separate steps.

## Integration and installation

The unfiltered native suite completed naturally: 3,700 exact methods,
3,648 passed, 52 expected skips, zero failures. Every previously accepted
identity/status remained present; the new manual capture test skipped when
its explicit capture environment was absent. Source pins and process cleanup
passed. A subsequent disjoint Go/docs advance was adopted whole; native
inputs stayed byte-exact and current-source smoke/build checks passed.

Normal integration landed at 55655b77. One standard release installer and
the normal universal CLI installer completed without restarting the running
app. Complete signed package/installed bundle equality, build identity,
persistent signature continuity, every bundle Mach-O and standalone ARM64
architecture, both CLI slice revisions, source stability and the existing
app process lifetime were verified. Embedding/generation helpers match their
release inputs; Touch ID is re-signed by the standard script and qualifies
signature/architecture rather than raw-byte equality. A rollback copy is
retained in private orchestration evidence. Installed UI becomes active on
the owner's chosen relaunch; no already-running chat proxy was restarted.
