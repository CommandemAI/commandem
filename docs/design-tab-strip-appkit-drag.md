# Design: AppKit-hosted drag for the chat-tab strip (Pathem-style)

Draft, 2026-10-15. Mission m-22f667f4, "Drag-to-customize the project
toolbar and chat tabs (Pathem-style AppKit drag)". Phase 1 only (chat tabs);
phase 2 (ProjectTabBar groups/tabs) is a separate document section and a
separate commit.

## Trigger and evidence

Owner, 2026-10-15, two reports in the same session:

1. A screenshot of a chat-tab drag: the floating drag image is an opaque
   accent-blue capsule reading "Codex" -- not a rendering of the tab being
   dragged. "dragging still causes some weird artifacts.. why isn't it a
   simple dragging system for tabs like in pathem".
2. "why don't we have a better toolbar reorganization system that allows
   dragging" -- `ProjectTabBar`'s only customization is a right-click
   show/hide + one-step-at-a-time group reorder; no drag at all.

Source evidence (`menubar/Sources/CommandemMenuBar/ChatTabStrip.swift`,
pre-change): the strip drags through SwiftUI `.draggable`/`.dropDestination`.
Every pill is independently `.draggable`, so every pill is also its own
nested drop target; the only insertion feedback is a 2.5pt accent capsule on
the one pill currently `isTargeted`, not a bar-wide insertion line. The drag
PREVIEW is a deliberately hand-tuned `ChatTabDragPreview` (a solid
accent-tinted capsule, chosen because the SYSTEM's own auto-generated
preview from a small SwiftUI view read as "almost invisible" per an earlier
owner report) -- which is exactly the "opaque accent-blue capsule, not the
tab" the new screenshot names. The history in this file's own doc comments
records TWO prior transport changes on this exact surface (`onDrag`/`onDrop`
NSItemProvider, replaced by `.draggable`/`.dropDestination` Transferable)
and one modifier-order regression that silently swallowed every live pointer
drag for a release (`.draggable` applied before `.dropDestination` instead of
after). Three structural transport changes on one feature is itself
evidence: the SwiftUI drag API is fighting the feature, not serving it.

## Reference implementation

`~/Code/Pathem/Sources/Pathem/TabbedPaneController.swift`, proven in the
owner's daily use. The pattern ported (not Pathem's types):

- `TabChipView: NSView, NSDraggingSource` -- `mouseDown` selects immediately
  (press, not press+release) and records a press origin; `mouseDragged` past
  a 6pt threshold starts one `NSDraggingSession` whose drag image is the
  chip's OWN cached pixels (`bitmapImageRepForCachingDisplay` +
  `cacheDisplay`), operation always `.move`.
- `TabBarStack: NSStackView` -- the ONE drop target. Chips deliberately do
  NOT register the pasteboard type, so a drop anywhere over a chip still
  resolves to the bar, which computes an insertion index from chip
  midpoints and shows a thin accent insertion line.
- `draggingEnded:` is NOT overridden (an optional `NSDraggingDestination`
  method `NSStackView`/`NSView` does not implement by default; a plain
  override is invisible to the ObjC runtime and strands every later drag).

## Mechanism (why AppKit, precisely)

AppKit's drag-tracking loop polls real hardware mouse-button state. A
synthetic in-process `NSApp.sendEvent` drag was independently measured
(`ChatTabDragLiveProbe`'s doc comment, Mission 760 follow-up) to have ZERO
effect on a real `NSDraggingSession` for exactly this reason; only an HID-tap
`CGEventPost` (indistinguishable from real hardware to that same poll)
drives one. SwiftUI's `.draggable`/`.dropDestination` sit on top of the same
AppKit machinery but add a modifier-order footgun (proven to silently eat
every drag) and an auto-generated-preview-vs-hand-tuned-preview tension that
produced the reported opaque capsule. Driving `NSDraggingSession` directly,
the way Pathem does, removes both failure classes structurally: there is no
modifier order to get wrong, and the drag image is the dragged view's own
pixels by construction, not a substitute view someone has to remember to
keep in sync with the real tab's content.

## Affordance ledger

Everything the pre-change strip did, and where it lives after the port.

| Affordance | Before (SwiftUI) | After (AppKit) |
|---|---|---|
| Click to select | `.onTapGesture { onSelect(item.id) }` on the pill | `ChatTabChipView.mouseDown` calls `bar.selectChip(id)` directly, on PRESS not release (Pathem's behavior; see "Disclosed behavior changes" below) |
| Close button (per tab, gated by `closable(item)`) | SwiftUI `Button` with an xmark `Image`, `.help`/`.accessibilityLabel` | `NSButton` (xmark SF Symbol, borderless, `.imageOnly`), carved out of the chip's own `hitTest` the same way Pathem's `closeButton` is |
| Busy dot / file vs chat icon | `Image(systemName:)` in the pill's leading slot, tinted accent when busy | `NSImageView` with the same SF Symbol name, `.contentTintColor` |
| Title, truncation, 20/12+7-char caption split | `Item.displayTitle` (unchanged, pure) | unchanged -- `displayTitle` is pure data, read by the new chip's `NSTextField`, `.lineBreakMode = .byTruncatingTail`/`.byTruncatingMiddle` |
| Context menu: Move Left / Move Right / Move to Other Pane | SwiftUI `.contextMenu` reading `onMoveLeft`/`onMoveRight`/`onMoveToOtherPane` | `NSMenu` built lazily in `menu(for:)`, same three actions, same availability rule (`ChatTabStrip.moveAction`, UNCHANGED pure function) |
| VoiceOver actions (same three) | `.accessibilityActions { ... }` | `accessibilityCustomActions()` override, same three |
| Keyboard cycling (Cmd+Shift+[/]), Cmd+W close | `CommandemWindow.performGesture`/`gestureAvailable`, calls `selectChatTab`/`requestCloseChatTab` directly -- never touches the strip | unchanged -- no dependency on strip internals |
| Tab 0 permanently first, non-reorderable | `ChatTabStore.reordering` refuses id 0 (store layer); `moveAction` hides Move Left/Right for id 0 (UI layer) | both UNCHANGED -- the AppKit bar calls the exact same `ChatTabStore`/`moveAction` functions |
| Tab 0 draggable to the companion pane | `.draggable` applied unconditionally (incl. id 0) when `paneKey` is set | unchanged -- every chip, including id 0's, is a valid `NSDraggingSource` when drag is enabled; `handleTabMove`'s `sourceID == 0 ? moveRoot : move` dispatch (CommandemWindow, unchanged) still decides what a drop of it means |
| Cross-pane move (drag onto the OTHER pane's strip) | Each pill is a drop destination; `handleTabMove(sourcePane:sourceID:beforeID:)` validates (same project, no dirty file, no pending confirm, flush drafts) then calls `ChatTabStore.move`/`moveRoot` | unchanged logic, new transport: the destination bar's `performDragOperation` decodes `{pane, id}` off the pasteboard and calls the SAME `onMove` closure, which CommandemWindow still binds to `handleTabMove` |
| "Drop anywhere in the pane" (not just the strip) | A window-level `.dropDestination(for: ChatTabDragPayload.self)` on the whole detail pane (Mission 715, an owner-requested fix for "why did I have to drag the tab directly onto the existing tab") | **NOT ported -- see "Affordance deliberately narrowed" below** |
| Insertion-position feedback while dragging | A 2.5pt accent capsule on the ONE targeted pill (`insertionCaret`), nothing shown for an append-at-end drop except the whole-strip highlight | a single accent insertion LINE positioned between chips (or at the trailing edge for append), matching Pathem -- strictly more precise than before |
| Reduce Motion / color-blind-safe accent | `.transition(.opacity)` on the caret; accent via `.tint`/`Color.accentColor` | insertion line visibility toggles with no animation when `Motion.reduced`; accent color resolved the same way `TerminalPane` resolves it for its own AppKit surface (`AccentChoice(rawValue:)?.color`, falling back to `.controlAccentColor`) so the color-blind-safe Okabe-Ito accents reach the chip exactly like every other themed AppKit surface |
| Live-probe geometry witness (`ChatTabClickLiveProbe.register`) | A separate, input-transparent `ChatTabPillFrameProbe` overlay view registered the PILL's frame | the chip view itself IS a real `NSView` now; it registers itself directly (no overlay needed), removing a layer of indirection the probes had to trust was pixel-aligned with the real pill |

### Affordance deliberately narrowed: "drop anywhere in the pane"

Mission 715 added a window-level catch-all drop target over the whole
detail pane (not just the strip) because the OLD pill-sized drop targets
were small and easy to miss. The new AppKit strip does not need that
workaround -- Pathem's own reference has no such catch-all, because its bar
is itself a full-height, easy-to-hit target and chips deliberately do not
register the drag type (so a drop anywhere over a chip still resolves to
the bar). Porting the SAME affordance here means "drop onto the strip"
(anywhere along its height, not pixel-precise on one pill) is sufficient.

The window-level catch-all is also the ONE place a genuine cross-transport
risk would have shown up: it is implemented via SwiftUI's
`.dropDestination(for: ChatTabDragPayload.self)`, which decodes a
`Transferable`-conforming payload, and the new chips write a plain
`NSPasteboardItem` property list instead (see "Wire transport" below) --
whether SwiftUI's `Transferable` machinery can decode a pasteboard item it
did not itself write is untested and not something this port should bet on
silently. Rather than gamble on that compatibility (and risk a SILENTLY
broken drop target, which is a worse outcome than an honestly-removed one --
exactly the "dragging causes weird artifacts" complaint this Mission exists
to fix), this port leaves `CommandemWindow.swift`'s existing window-level
`.dropDestination` modifier BYTE-FOR-BYTE UNCHANGED (required anyway: see
"CommandemWindow type-check ceiling" below) and documents it in place as
vestigial. It will simply never fire in practice now (chips never produce a
`Transferable`-decodable drag), which is a silent no-op, not a crash or a
build break. `ChatTabDragPayload` keeps its `Transferable` conformance
specifically so that dead code keeps compiling.

Follow-up, not done here: if "drop anywhere in the pane" is wanted back,
the clean way is a second, pane-content-scoped AppKit drop target added
INSIDE the `.chat` switch case's own `VStack` (a `.background` on that
inner view, not on `CommandemWindow.body` itself -- see the type-check
note), not a resurrection of the SwiftUI window-level catch-all.

### Disclosed behavior changes (beyond the drag mechanism itself)

- **Select on press, not press+release.** Pathem's chip selects in
  `mouseDown`, before any drag threshold is evaluated -- so a drag that ends
  up moving the tab ALSO selects it first (matching Safari/Chrome/Pathem tab
  feel). The old SwiftUI `.onTapGesture` only fires on a completed tap
  (press+release at roughly the same point), so a drag-away previously did
  NOT select the source tab. This is a minor, deliberate parity improvement,
  not a regression: nothing in `ChatTabStore`'s persisted state depends on
  selection-during-drag, and the existing live probes (`ChatTabDragLiveProbe`)
  assert tab ORDER after a drag, never selection, so this does not change
  their pass/fail outcome.
- **Tear-off to a new window: explicitly OUT of scope.** Pathem's
  `onDroppedOutside` tears a dropped-nowhere tab into its own window.
  Commandem's chat tabs carry a live provider session (namespace, registry
  entry, possibly a streaming turn) that has no "new top-level window"
  concept today -- building that is a real feature, not a drag-mechanism
  port, and the owner's prompt says to skip it unless trivial. A drop that
  lands on no valid target is a no-op (the tab stays where it was), which
  is BYTE-FOR-BYTE the old behavior too: SwiftUI's drag source has no
  "dropped outside" concept at all, so a failed drop there was always
  already a silent revert.

## CommandemWindow type-check ceiling

`CommandemWindow.body` has previously failed to type-check ("unable to
type-check this expression in reasonable time") when a modifier was ADDED to
its own top-level chain (recorded project memory). This port does not touch
that chain at all: the strip's call site inside the `.chat` switch case
(`ChatTabStrip(items:...)`) is REPLACED in place with the same initializer
shape (same parameter labels, same call site), and the vestigial window-level
`.dropDestination`/`.overlay` pair is left completely unedited except for one
added doc comment (a comment costs the type checker nothing). No new
modifier is added to `body`'s own chain.

## Wire transport

`ChatTabDragPayload { pane: String; id: Int }` (unchanged struct, unchanged
field names) is still the identity carried across a drag -- the single
data model every mutation path (`handleTabMove`, `moveTabToOtherPane`,
`ChatTabStore.move`/`moveRoot`/`reorder`) already validates against. Only
the ENCODING changes: the old transport JSON-encoded it via
`CodableRepresentation` under the exported UTType
`com.scarcrux.commandem.chat-tab`; the new transport writes the same two
fields as an `NSPasteboardItem` property list
(`["pane": String, "id": Int]`) under the identical pasteboard type
(`NSPasteboard.PasteboardType(UTType.commandemChatTab.identifier)`), mirroring
Pathem's own `TabDrag.item(side:index:)`. The UTType declaration (Info.plist
`UTExportedTypeDeclarations`) is unchanged -- it was never transport-specific.

## Theming

Resolved the same way `TerminalPane` resolves its own AppKit-surface accent
(the one other precedent for a themed AppKit view in this codebase):
`AccentChoice(rawValue: accentName)?.color` falling back to
`.controlAccentColor`, re-read via `@AppStorage(ThemePrefs.accentKey)` /
`@AppStorage(ThemeStore.generationKey)` observed by the hosting SwiftUI
`ChatTabStrip` view so a theme change triggers `updateNSView`. Reduce Motion
is read live via `Motion.reduced` (no animation when set, matching the
existing project-wide convention); nothing in the new strip animates beyond
the insertion line's visibility toggle.

## Render-performance doctrine compliance

- No `@State`/`@Published` read drives a per-frame invalidation during a
  drag: the whole drag (threshold tracking, pixel snapshot, insertion-index
  math, the insertion line's frame) lives inside plain AppKit view code,
  entirely outside SwiftUI's render graph. This is a STRICT improvement over
  the old `@State private var dropTargetID` design, which re-rendered the
  SwiftUI pill strip on every drag-hover change.
- The strip still rebuilds its chip subviews wholesale on any data change
  (items/selected/paneKey/accent), matching Pathem's own `refreshTabBar()`
  precedent exactly -- acceptable under the render doctrine's short-and-
  shallow exception ("a handful of tabs"), and gated behind an equality
  check against the previous signature so an UNRELATED SwiftUI re-render
  (e.g. an unrelated `ObservingViewState` publish) costs nothing.
- `RenderWatch.tick("ChatTabStrip")` is kept at the same call site and name
  (the view identity is unchanged; only its internals moved to AppKit).
- No `@AppStorage` write happens on any hot path (drag, hover, selection);
  the only `@AppStorage` reads are the existing theme keys, read once per
  SwiftUI re-render the same way `TerminalPane` already does.

## Verification plan

- Pure-function tests: insertion-index-to-`beforeID` math
  (`ChatTabStrip.beforeID(in:forSlot:)`, the new shared helper), payload
  property-list round-trip, tab-0 redirect (already covered by
  `moveAction`'s existing tests, unchanged), self-drop refusal (already
  covered at the `ChatTabStore.reordering` layer, unchanged).
- A RenderStorm-safe boundary probe mirroring the existing pane-row probe
  pattern (`RenderStormGuardTests`'s sibling list), asserting the new chip
  rebuild path does not tick a hot read.
- `make snapshots` (off-screen, `Snapshot.swift`'s existing three
  `ChatTabStrip` cases, `59a`/`59b`/`59c`) -- eyeballed for visual parity.
- `scripts/verify-tab-drag.sh` against the stable-signed harness bundle at
  `~/Library/Application Support/commandem/test-harness/tabdrag/TabDrag.app`
  -- real `CGEventPost(tap: .cghidEventTap)` input, run by the coordinator
  with the owner, not by this agent. **No Accessibility grant is required or
  expected**: `ChatTabDragLiveProbe`'s own header already recorded that
  `CGEventPost` at the HID tap needed none (`AXIsProcessTrusted()` stayed
  false on the machine that proved it) -- only Apple-Events-style automation
  needs that permission, not raw mouse/keyboard event posting. The script
  logs `CGPreflightPostEventAccess()` before the first HID burst so a denial
  (if the machine's posture ever differs) fails LOUDLY and names itself,
  rather than reading as a silent drag bug.

## Phase 2: ProjectTabBar (group drag; tab-membership drag deliberately deferred)

### Trigger and evidence

Owner, same 2026-10-15 session: "why don't we have a better toolbar
reorganization system that allows dragging." Source evidence
(`ProjectTabBar.swift`, pre-change): customization is right-click-only --
show/hide a tab (checkbox buttons in a per-group submenu) and "Move group
left"/"Move group right" (one step at a time, no drag at all). The original
task asked for the full set: drag a group to reorder, drag a tab within a
group or onto another group (a new group-membership pref), and drag a tab
off the bar to hide it.

### What shipped: group-level drag-to-reorder

`ProjectTabBar`'s existing visual and click behavior are UNCHANGED (single-
tab group -> a button that sets `tab` directly; multi-tab group -> a control
that shows a menu of its members, same icon/label/active-highlight logic as
before) -- rebuilt in plain AppKit (`ProjectGroupChipView`, mirroring
`ChatTabChipView`) rather than SwiftUI `Button`/`Menu`, because mixing an
AppKit drag-threshold check (`mouseDown`/`mouseDragged`) around an EMBEDDED
SwiftUI `Button`/`Menu`'s own gesture recognizer reintroduces exactly the
event-ownership fragility Phase 1 removed (the "which gesture recognizer
sees the mouseUp first" class of bug SwiftUI's `.draggable`/`.onTapGesture`
combo had). A bare `NSView` chip owns the WHOLE gesture unambiguously, same
as Phase 1.

One behavioral difference from Phase 1's chat chip, deliberate: a group
chip acts on `mouseUp` WITHOUT a drag, not on `mouseDown` immediately. A
chat tab's selection and a potential drag are not mutually exclusive (the
tab stays "the thing being dragged" either way), but here they ARE
exclusive outcomes of the same press -- "open the group's menu" and "start
reordering this group" cannot both be the right answer to a `mouseDown`
before its gesture resolves, so resolution must wait for `mouseUp`/the 6pt
threshold, ordinary click-vs-drag convention.

The bar (`ProjectGroupChipBarView`) is the ONE drop target, same
`insertionSlot`/indicator-line mechanism as `ChatTabBarView`. A drop writes
`TabLayoutPrefs.orderKey` -- the SAME pref the existing "Move group left/
right" context-menu actions already write -- so drag and the kept menu
actions can never disagree about what "the order" is.

The right-click context menu (Icons only, Icon size, per-group tab
visibility toggles, Move group left/right, Reset) is ported to a plain
`NSMenu` built in `menu(for:)` on the bar, carrying the exact same items and
actions as the old SwiftUI `.contextMenu` -- nothing removed, per the
instruction that the menu stays.

### What did NOT ship this session, and why: tab-level drag + a group-membership pref

The task's fuller ask -- dragging an INDIVIDUAL tab within a group, onto a
DIFFERENT group, or off the bar to hide it -- needs every tab to be an
individually visible, individually draggable element. That is structurally
incompatible with the CURRENT multi-tab-group affordance (collapse into one
button that shows a menu on click): a tab hidden inside an unopened menu has
no on-screen frame to drag from or to. Making it possible needs one of:

1. Flattening every multi-tab group's members into individually-rendered
   chips directly on the live bar (clustered by group via spacing/dividers,
   abandoning the pulldown for drag purposes) -- the most literal reading of
   "drag a tab within a group or onto another group," and reuses this
   phase's exact chip/bar mechanism, but changes the toolbar's resting
   visual width/density (up to ~14 individually-rendered tabs instead of 8
   group controls) on a surface the owner's own `--design-662-tab-click-
   routing.md`/render-performance doctrine already singles out as
   HIGH-TRAFFIC, with (point 2 below) currently ZERO test coverage to catch
   a regression.
2. A separate "customize" popover/sheet showing tabs as draggable chips
   outside the live toolbar -- avoids the resting-width change, but is a new
   UI surface the task did not ask for and this phase did not design or
   budget for.

`ProjectTabBar.swift` (pre-change) has NO existing test file and NO existing
snapshot case at all -- unlike `ChatTabStrip`, there is no established
regression harness to extend, only one to build from zero, on the SAME
session's remaining budget as the group-drag work above. Shipping an
UNDER-TESTED visual rewrite of a surface every pane switch depends on,
without time left to validate it properly, is a worse outcome than shipping
the group-level win cleanly and recording the gap. So: no
`TabLayoutPrefs.groupMembershipKey` pref was added, no tab-level drag was
built, and "drag a tab off the bar to hide it" is UNCHANGED from today (the
existing right-click checkbox toggle). This is a deliberate, disclosed scope
reduction, not a silent gap -- recorded here per the causal-design directive,
and left as a well-scoped follow-up: option 1 above, with its OWN test/
snapshot investment, sized as its own unit of work.

### Verification

- Pure-function tests for the group reorder math (slot-to-group-insertion,
  mirroring Phase 1's `beforeID(in:forSlot:)` pattern) and the right-click
  menu's "Move group left/right" <-> drag consistency (both write the same
  `orderKey` shape).
- A RenderStorm-safety probe (no `@State` read drives a per-frame
  invalidation during a drag -- same requirement as Phase 1, verified the
  same way).
- A NEW snapshot case for `ProjectTabBar` (none existed before this phase).
- No real-cursor `verify-tab-drag.sh`-equivalent script for this surface
  exists yet; the chat-tab script's pattern is the template for one, left
  as a follow-up alongside the tab-level-drag unit above.

## What remains unverified after this agent's work

- The real, assembled-window HID drag (`verify-tab-drag.sh`) -- not run by
  this agent per instruction; the script is built and its assertions are
  updated to match the new strip, but PASS/FAIL against the real window is
  the coordinator's/owner's call to make.
- `ChatTabDragLiveProbe`'s `closeAreaWindowPoint` offset (`bounds.maxX -
  18`) was tuned against the OLD SwiftUI capsule's exact padding. The new
  AppKit chip's close button is positioned with a similar trailing inset,
  but the two layouts are not pixel-identical; this offset may need
  recalibration once a real run against the live window is possible.


## Follow-up: source lifetime across selection (2026-10-15)

The owner's cross-pane drag report prompted the permission-independent
controls in `design-tab-cross-pane-no-hid.md`. Direct AppKit destination
delivery into the actual pane move handler already passed in both directions;
foreign-project refusal still displayed its reason. The unselected-source
control instead went RED: selecting on press changed the render signature,
which rebuilt and detached AppKit's pressed chip before its drag event.
The previously selected chip was the passing opposite. Selection now paints
existing chips in place, retaining their press origin/window, both selection
colors and scroll-to-selected. The exact five controls then passed. This
corrects the original assumption above that selection-on-press had no relevant
tracking consequence; it preserves that affordance without replacing its
pressed source.

Only registry-backed Chat detail has the AppKit destination strip. Other
pane modes, an automatic Roadmap companion and direct file/image previews
do not. The strip-only scope and unsupported old SwiftUI catch-all remain;
this change does not restore drop-anywhere. Full hardware dragging and
assembled-window hit-test routing were not verified without event-posting
permission. Structural metadata/theme changes still rebuild chips. See the
causal follow-up for raw negatives, fixture limits and measured qualification.
