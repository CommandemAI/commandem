---
mission_id: m-f94b0e58
status: draft (post-beta, week of 2026-12-14)
---
# Pane layout: one owner for the window's panes

## Why now

The window's pane layout (sidebar, primary pane, second/companion pane,
maximize, super-panes) is spread across `CommandemWindowView`, and the
window body is at the Swift release type-checker's limit. Every pane
change since August has been a fight with that limit or with the
companion-remount wedge class. This doc proposes taking the layout out of
the window body first, then (behind a flag) replacing the SwiftUI split
with an AppKit one. Nothing ships before the beta.

## Current structure

| Piece | Where | What it does |
|---|---|---|
| Window body | `menubar/Sources/CommandemMenuBar/CommandemWindow.swift` (7506 lines; `CommandemWindowView` at :198, `body` at :3899) | `NavigationSplitView` (:3914) holding sidebar + detail; 11 `@AppStorage` properties in the file; observes `model.pendingWindowCommand` (the one-shot window signal) |
| Pane slot enum | `CommandemWindow.swift:175` | `primary, secondary, companion` |
| Split | `DraggableSplit.swift` | Hand-laid two-pane split under a `GeometryReader`, persisted fraction, `collapsed` keeps the tree identical (no ChatPaneView teardown), `horizontalMinimums` hides the second pane when too narrow |
| Split call site | `CommandemWindow.swift:1877-1926` | `DraggableSplit(axis: paneSplitVertical ...)`, second pane wrapped in `IsolatedHost(key: secondPaneKey(companion), label: "second")` |
| Host isolation | `IsolatedHost.swift:62` | `NSViewRepresentable` that gives each pane its own `NSHostingView`; remounts when its key changes |
| Pane identity keys | `CommandemWindow.swift:2062` (`secondKeyNames`), `:2095` (`secondPaneKey`), `:2153` (`secondKeyComponents`, pure), plus `primaryPaneKey` | Key components (content, companion, fields, chatgen, ...) whose change remounts the host; index-matched to the names array |
| Second-pane content | `CommandemWindow.swift:2186` (`secondPaneContent`) | Explicit `PaneContent` (`ImagePaneView.swift:13`) or the roadmap companion; `companionUsesFullPane` (:2052, default true, env/defaults override) |
| Companion lifecycle | `CommandemWindow.swift:416-458, 632-660, 786-849, 1338-1379, 2281+` | Follow-selection vs pinned, launch-settle gating, `roadmapCompanionHidden`, `lastSecondaryRaw`, `companionExpectedRaw` |
| Maximize | `PaneMaximize.swift` (`PaneSlot`, `PaneLayoutState` pure state machine, `PaneLayoutPersistence` debounced write, `PaneLayoutModel`, `PaneSlotChrome`) | Per-window fold/maximize; the pane view stays at the same tree position |
| Super-panes | `SuperPane.swift` (572) | Working views (Notifications, Settings-like) shown over the panes, not as sheets |
| Admiral panel | `AdmiralPanel.swift`, `AdmiralPanelSize.swift`; `openAdmiralPanel` at `CommandemWindow.swift:2669` | Docked Admiral chat |
| Panes | `CommandemChatPane.swift` (3478), `BridgePane.swift`, `CommandemPanes.swift`, `ControlPane.swift`, `ReviewDiffPane*.swift`, `TerminalPane.swift`, `DesignPane.swift` | Content, mostly one document per scrolled region |
| Prior designs | `docs/design-740-pane-focus-fallback.md`, `design-742-pane-find-generalization.md`, `design-pane-tab-transfer.md`, `design-tab-cross-pane-no-hid.md`, `design-595-iphone-duo-adaptive-layout.md` | Focus, find, tab transfer across panes |

## Problems on record

1. **The type-check limit (blocks every window-level change).**
   The `CommandemWindowView.body` hits the release optimizer's type-check
   limit: one more `.onReceive`/`.onChange` fails `build.sh release` with
   "unable to type-check this expression in reasonable time", while a
   debug `swift build` passes. The workaround today is to route new
   behavior through `model.pendingWindowCommand`.
   Evidence: stored note `reference_commandemwindow_typecheck_ceiling`.
   Effect: pane features get bent to fit the window body instead of
   living where they belong.

2. **Remounting the companion host wedges main (Phase 46, detail:Diff).**
   Each remount of the second-pane host is a recursive
   `NSHostingView.beginTransaction -> ... -> nested StackLayout.placeChildren`
   mount transaction. That is the hard SwiftUI layout-negotiation class
   written up for Apple in `docs/apple-feedback-swiftui-layout-wedge.md`.
   Signature in `render_storms.log`: `pane=detail:Diff views=none`,
   `lastReassign=second[...]`, "hostconstraints swallowed" at thousands
   per second.
   - Avoidable `fields` flips in `secondPaneKey` were fixed.
   - Remounts when the companion follows the selection are legitimate and
     still pay the cost.
   - Confidence: high on the mechanism, partial fix only.

3. **The GeometryReader split multiplied a recursive layout (Files hang).**
   Five auto-samples, four labeled `pane=detail:Files`, named
   `GeometryReaderLayout.placeSubviews` at the recursion root. The
   GeometryReader is DraggableSplit's, and the Files tab nests a second
   `HSplitView`, so the two-split chain fanned out an O(file) layout.
   Fixed by capping content (`FilesPaneView.previewDisplayCap`, 48KB),
   not by changing the split (`docs/render-performance.md` ~:107-122).
   The structural risk (split inside split, both negotiating) remains.

4. **The identity key drifted from its names array.**
   `secondPaneKey` built seven components against a six-entry names array,
   so the pane remounted on every project-list change and remount
   attribution was off by one (`docs/render-performance.md` ~:324-333).
   It's now guarded by `key.count == names.count`. The general lesson:
   identity is computed in the window body from scattered state.

5. **Window body invalidation fan-out.**
   `@AppStorage` in the window body subscribes to every defaults write. A
   per-chat read bookmark re-rendered the body about 1.4 times per second
   (367 -> ~184 body evals after coalescing, 2026-08-19). The pane keys
   are recomputed on each of those body evals.

6. **Owner-visible layout defects at narrow widths and pane edges.**
   - The Send label clipped in narrow split panes (roadmap 450).
   - A roadmap note overlapped in a narrow companion (319).
   - A blank 26pt strip sat under every chat pane (`b12a0f15e`,
     2026-12-08).
   - The maximize button covered header controls (`PaneMaximize.swift:190`,
     2026-12-08).
   Each was a one-off fix. No single layout model owns the minimums,
   insets or chrome.

7. **A fixed two-slot model.**
   Only `primary` plus one `secondary/companion`. The tab-transfer and
   cross-pane designs (`design-pane-tab-transfer.md`,
   `design-tab-cross-pane-no-hid.md`) work around that limit. This is
   suggestive, not yet a measured problem.

## Constraints every candidate must meet

- **Scrolled regions stay one document.** One NSTextView or one Text over
  an AttributedString. The layout must not wrap panes in extra flexible
  stacks that re-propose to them.
- **No blocking render path.** No subprocess, XPC or whole-file read in a
  body. No pref write per toggle (keep `PaneLayoutPersistence`'s debounce).
- **The primary ChatPaneView never tears down** on a project switch or when
  the companion shows or hides (DraggableSplit's `collapsed` invariant).
- **Each pane keeps its own hosting view.** IsolatedHost's isolation stays,
  as does the remount attribution (`secondKeyNames`, `LayoutBeaconProbe`).
- **The change must reduce window-body complexity**, never add to it.
- **No UI test that activates the app on the host.** Live snapshots and
  soak run in the Tart VM.

## Candidate designs

### A. Move the layout out of the window body (SwiftUI, same split)

Move everything pane-layout into a new `PaneLayoutHost: View` (own file)
and a `PaneLayoutController` (`@Observable`, per window):

- slot contents and companion lifecycle (follow or pin, hidden, launch
  settling, durable secondary);
- `primaryPaneKey` and `secondPaneKey` as pure functions over a
  `PaneLayoutSnapshot` value;
- maximize (absorbs `PaneLayoutModel`);
- split axis and fraction.

The window body passes one value in and gets back the existing
`pendingWindowCommand` routes. DraggableSplit and IsolatedHost stay as
they are.

- **Type-check:** large win. Removes the layout closures, the companion
  `.onChange` chain and several `@AppStorage` reads from `body`.
- **Render doctrine:** neutral to better. The layout host reads only its
  snapshot, so a defaults write elsewhere stops recomputing pane keys.
- **Wedge class (2, 3):** unchanged. It's still a GeometryReader split, and
  the companion remount still pays the SwiftUI mount cost.
- **Risk:** low to medium. The work is mostly moving code. The trap is
  breaking ChatPaneView's tree position or the key/names lockstep; both
  have guards.

### B. AppKit split (NSSplitView) with one hosting view per slot

Replace DraggableSplit with an `NSViewRepresentable` around an
`NSSplitView` (or `NSSplitViewController`). Each arranged subview is an
IsolatedHost's `NSHostingView`. Collapse, minimums, the persisted
fraction and maximize map to `NSSplitView` collapse and holding
priorities, driven by the same `PaneLayoutState`.

- **Type-check:** same win as A if built on A, and the split body itself
  is no longer SwiftUI.
- **Render doctrine:** better. Each pane's hosting view gets a fixed frame
  from AppKit, so no GeometryReader or StackLayout negotiates across both
  panes. That is exactly the fan-out in problems 2 and 3.
- **Wedge class:** removes the cross-pane negotiation. A remount still
  mounts a SwiftUI subtree, but inside a fixed AppKit frame. This is a
  hypothesis: it needs the same wedge repro (the 0.755s companion-wedge
  probe noted at `CommandemWindow.swift:2030`) run red on DraggableSplit
  and green on NSSplitView before it counts.
- **Risk:** medium.
  - The divider look and drag must match the themes.
  - `PaneSlotChrome` hover and the edge strip must be re-hosted.
  - First-responder and find routing (design 740 and 742 markers) must
    keep working.
  - NSSplitView autosave must not write per drag (use the debounce).

### C. N-slot layout model (a tree of panes)

Generalize to a tree of slots (split nodes over pane leaves). That would
enable 3+ panes, tab transfer as a tree edit and saved layouts (a future
"Crew"-like workspace).

- **Type-check:** fine if built on A.
- **Render doctrine:** risky in SwiftUI (nested GeometryReader splits are
  problem 3 multiplied). Tolerable only on B's AppKit nesting.
- **Risk:** high. It's a new product surface with no owner request on
  record beyond the tab-transfer designs, and it multiplies the hosts
  that can remount.

## Recommendation

Do A now, B behind a flag next, and defer C.

- **A** removes the one limit that blocks all window work, and its risk is
  mostly moving code.
- **B** is the only candidate that targets the mechanism behind the worst
  incidents (2 and 3). It stays a hypothesis until the wedge probe
  discriminates, so it ships behind a defaults flag
  (`commandem.paneSplitAppKit`, default off) with an A/B soak.
- **C** waits until B is proven and the owner asks for more than two panes.

## Migration plan (each unit lands alone)

| # | Unit | Test that must go red first, then green |
|---|---|---|
| 1 | Add a type-check budget guard: build `CommandemWindow.swift` with `-Xfrontend -warn-long-expression-type-checking=<ms>` in the release config and record the body's current time as the baseline | Guard fails when one `.onChange` is added to `body` (the known failure) |
| 2 | Pure `PaneLayoutSnapshot` + move `secondKeyComponents`/`primaryPaneKey` onto it (no view change) | Unit test: key count == names count; red when a component is dropped (re-plant the 2026-08-19 drift) |
| 3 | `PaneLayoutController` owns the companion lifecycle (follow/pin/hidden/settle/durable); window body calls into it | Existing companion and launch-settle tests; new test that a project switch with a pinned companion does not change `secondPaneKey` (red against a planted follow flag) |
| 4 | `PaneLayoutHost` view (own file) wraps DraggableSplit + IsolatedHost; window body shrinks | `make snapshots` cases for split, collapsed and maximized (light/dark, 700/400pt); `make live-snapshots` in the VM; type-check guard shows the budget freed |
| 5 | Fold `PaneLayoutModel` (maximize) into the controller; one debounced persistence | Persistence test: N toggles produce at most 1 write before settle (red against an undebounced writer) |
| 6 | Move layout `@AppStorage` reads out of the window body into the controller (read once, observe its own keys) | `COMMANDEM_TRACE_CHANGES` window-body eval count under the bookmark-write workload drops; `make soak-vm` no regression |
| 7 | Wedge probe as a standing test: the companion-remount repro (0.755s probe) runs off-screen against the current split | Must FAIL (wedge or over budget) on DraggableSplit; this is the control |
| 8 | `AppKitPaneSplit` behind `commandem.paneSplitAppKit` (default off): NSSplitView, holding priorities, collapse, minimums, chrome re-hosted | Probe from unit 7 green with flag on; snapshot parity with flag off; focus/find tests (740/742 markers) pass |
| 9 | A/B soak: flag off vs on, same scripted workload | `make soak-vm` both arms; `render_storms.log` wedge/stall counts and typing latency reported per arm, prereg criteria written first |
| 10 | Flip the default (owner decision), keep DraggableSplit one release, then delete | `make live-snapshots` + soak on the release candidate |

Each unit runs through `commandem slot run`. Swift batches run in the VM
(`make swift-test-batch-vm`), and no test activates the host app.

## Open owner decisions

```options
Do A now, B behind a flag after the beta (recommended)
Do A only; revisit the split later
Go straight to B (AppKit split) after the beta
Defer all pane-layout work
```

```options
Flip the AppKit split on after a clean VM A/B soak (recommended)
Keep the AppKit split opt-in for one release first
```

```options
No more than two panes for now (recommended)
Plan for three or more panes (candidate C) after B
```
