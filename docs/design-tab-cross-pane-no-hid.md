---
mission_id: m-22f667f4
---
# Cross-pane tab delivery without HID permission

## Trigger and criteria

The owner reports, "i can't drag tabs from one pane to another" after the
AppKit strip port. The coordinator reports that the test harness has
`CGPreflightPostEventAccess() == false`. This unit does not request permission,
post mouse events or activate an app. The original port and its disclosed
strip-only scope remain in `design-tab-strip-appkit-drag.md`.

The lane wrote private `CRITERIA.md` before controls or treatment:

1. Mount two actual `ChatTabBarView` instances in one offscreen, unordered,
   non-key/non-main window with different production pane keys. Put the source
   pane/id through the real `ChatTabDragPasteboard.item` and a real unique
   `NSPasteboard`. Call `performDragOperation` on the destination. Its exact
   `(sourcePane, id, before)` callback must reach the existing production
   `ProjectDetailView.handleTabMove` seam, preserving namespace and insertion
   order. Exercise both pane directions. A foreign project must deliver the
   transport but refuse the store mutation with its explanatory flash.
2. Wrong-type/malformed payload and missing destination callback must refuse
   without delivery. These opposites calibrate the fixture, not a presumed
   production drop defect.
3. If delivery already passes, test source initiation independently. Call the
   actual chip's `mouseDown` with a constructed, unposted event; apply the
   selection/render update its callback causes. The pressed chip must remain
   attached and identical before the next drag event. An already-selected
   chip is the healthy opposite. Require a semantic RED before a source fix.
4. Identify when a destination strip exists. Do not count a file displayed
   inside Chat as the top-level Files pane. Preserve existing project, file,
   confirmation and composer policies. Record what remains unknown.

## Source mechanisms under test

The destination bar decodes the custom property-list payload and calls its
own `onMove`. `CommandemWindow` binds that to the destination detail's
`handleTabMove`, whose same-project guard and `ChatTabStore.move`/`moveRoot`
own validation and identity. The test obtains that actual private handler
from the already-existing DEBUG fixture seam; it does not reimplement the
store algorithm. The detail value is never mounted, so no chat body,
auto-resume task or provider starts.

Before treatment, a chip's `mouseDown` records its press origin and selects
immediately. Selection participates in the bar's render signature; a changed
signature removes every chip and constructs replacements. An unselected
pressed chip can therefore be detached by its own selection render, while
the replacement has no recorded press origin. The mounted current-source control confirmed this exact detachment: one
unselected-press case failed four assertions, while the selected-chip
opposite and all three drop/refusal cases passed. No source fix preceded
that semantic RED.

Destination presence is narrower than "a second pane is open":

| Destination surface | AppKit chat-tab strip |
| --- | --- |
| Project detail in Chat mode, with registry | Present, including file tabs inside Chat |
| Project detail in Roadmap, Files, Diff, Shell or another top-level mode | Absent |
| Automatic Roadmap companion, direct file/image preview, hidden second pane | Absent |

The retained whole-detail SwiftUI `dropDestination` decodes the old
`CodableRepresentation`; compatibility with the new AppKit property-list
payload is explicitly unsupported by the original port. This unit does not
restore drop-anywhere-in-pane or automatically change a pane's mode.

## Qualification

The unchanged five-control fixture passed after the minimal selection-only
fix. Selection now repaints both newly selected and formerly selected chips
in place and preserves the existing scroll-to-selected behavior. Click still
selects on press. All callbacks refresh before the render equality gate;
structural changes still rebuild. No threshold, pasteboard, destination,
insertion, store, composer, confirmation or project policy changed.

| Criterion | Verdict | Evidence |
| --- | --- | --- |
| Destination delivery | PASS, direct AppKit | Two real bars in one window, real unique pasteboard, destination `draggingEntered`/`performDragOperation`, exact source/id/before callback; production handler moves namespace/order in both directions. This already passed on unchanged main. |
| Refusal controls | PASS | Different project delivers transport but leaves both stores unchanged with the exact explanatory flash. Wrong type, missing/wrong custom id and missing callback refuse without delivery. |
| Source lifetime | RED then GREEN | On base `8ac3fffc`, one unselected-press case fails four identity/window/color assertions; already-selected opposite passes. Exact unchanged five tests then pass with the selection-only source fix. Final fixture hardening also checks the currently displayed former selection retains identity. |
| Destination presence | SOURCE-QUALIFIED | The production mount paths establish the matrix above; the owner's current pane modes were not observed. No absent target is silently treated as a successful drag. |

The first attempt did not execute controls: a fixture implementation of
`namesOfPromisedFilesDropped` omitted the `override` required by NSObject's
deprecated declaration. That compile refusal is retained as INCONCLUSIVE,
not a product RED. After repair the baseline compiled and discriminated.
Final fixture conformance uses `@preconcurrency` for the imported mixed-era
AppKit protocol, and is called only on main. No new fixture compiler warnings remain
in the final build. The affected run also exposed fixture-only layout
warnings. Removing its forced width did not remove them, a retained negative;
the final sizing check respects the bar's required natural-height hugging
instead of forcing 34 points around 24-point chips. All five final controls
passed with no fixture diagnostics after that height change. Layout calibration
does not change production code or the drag/store/identity assertions.

Every reset is preceded by known-XCTest-runner/domain admission, and the
whole persistent test domain is restored (including UUID pane preferences).
The lane runs focused controls in its existing `.build`, with private
HOME/support/temp roots, nice 10/jobs 2, and at most two native build drivers.
The affected run passed 145 tests with zero failures or skips. A separate
five-control check qualifies the final fixture sizing. Normal hook results
are recorded in the private READY receipt. Full Swift integration belongs to the coordinator.

## Limits

Direct destination calls prove payload decoding, callback ownership and
production-handler/store policy. Pressed-view lifetime proves a necessary
source condition across a delivered selection render. Neither proves a full
hardware drag, drag-session tracking, assembled-window hit-testing, real
LaunchServices activation or the exact state of the owner's open panes.
Busy/title/theme or other structural changes still rebuild chips; this unit
does not establish pressed-view survival across those independent changes.
The owner-visible symptom may also involve an absent destination or another
unobserved event-routing condition. The bounded source defect is proven; a
complete explanation of the owner's exact hardware attempt is not.
No HID, TCC grant, visible product app, provider call or spend was used.
