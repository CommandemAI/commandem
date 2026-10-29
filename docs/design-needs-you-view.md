# Design: the combined "Needs You" view (Option C)

Roadmap: `m-797b87f6` ("Consolidate Inbox/Notifications/Approvals into one
Needs You view (Option C)"), this workbench's own registered project
(`Commandem-claude-needsyou`).

Owner decision, 2026-10-28. Trigger: the owner reported redundant titlebar
chrome -- *"there seems to be redundancy in some of the menu options..
like there's a pending notifications button and an inbox and a
notification button"* -- and, given three options in the menu-redundancy
audit (`~/Library/Application Support/commandem/orchestration/evidence/
menu-redundancy-20261028/{INVENTORY,PROPOSAL}.md`), chose **Option C**: one
combined view with tabs, replacing the three overlapping titlebar entries
(Inbox `tray.full`, Notifications `bell`, Approvals `hand.raised`).

This is the affordance ledger required before implementation: what each
old surface offered, and exactly where that function lives now. Written
first per the lane brief; implementation changes below are additive to
this record as they land.

## Addendum, 2026-10-28 -> 2026-10-29: the combined view is now titled "Inbox"

**Trigger**: a day after Option C shipped (titling the combined
destination "Needs You"), the owner decided the combined view's
user-facing title should be **"Inbox"** instead -- the term the Home
"Review queue" hero card and several existing descriptions were already
using informally. Because the combined view's own MIDDLE tab was also
called "Inbox" (the keyboard-driven work queue, `NeedsYouTab.inbox`), that
tab is renamed **"Review"** so the two no longer collide -- it is the
work/review queue, and Home already called it the "Review queue".

**Effect**: the live strings a user reads changed as follows. Everything
else in this document (the table below, the trigger history, the tests)
describes the 2026-10-28 Option C landing accurately as of that date and
is left as the historical record rather than rewritten -- where it says
"Needs You" or names the middle tab "Inbox", read it as "what this was
called the day it shipped", not as the current label.

| Surface | 2026-10-28 label | 2026-10-29 label |
|---|---|---|
| The combined super-pane's title (`NeedsYouView`'s header `Text`) | "Needs You" | "Inbox" |
| The combined super-pane's close-button help text | "Close Needs You (Esc)" | "Close Inbox (Esc)" |
| The titlebar icon's tooltip (`.help` on the combined button) | "Needs You: approvals, the review inbox, and notification history..." | "Inbox: approvals, review, and notification history..." |
| The titlebar icon's context menu "Open ..." row | "Open Needs You" | "Open Inbox" |
| The titlebar icon's context menu middle-tab row | "Inbox" | "Review" |
| The ellipsis overflow menu's combined-view row | "Needs You (approvals, inbox, notifications)" | "Inbox (approvals, review, notifications)" |
| `NeedsYouTab.inbox.title` (the middle tab's own label, rendered in `NeedsYouTabBar`) | "Inbox" | "Review" |
| Home's `"inbox"` widget title (`HomeWidgetRegistry`) | "Needs You" | "Inbox" |

**Unchanged by this rename** (deliberately, per the same "don't rename
internal plumbing" discipline the 2026-10-28 ledger already held):
every Swift type/file name (`NeedsYouView`, `NeedsYouTab`, `NeedsYouCount`,
`NeedsYouTabBar`, the file `NeedsYouView.swift`), every
`accessibilityIdentifier` (`commandcenter.toolbar.needsyou`,
`needsyou.tab.approvals`/`.inbox`/`.notifications`), every
`pendingWindowCommand` dispatch string (`"approvals"`/`"inbox"`/
`"notifications"`), the `NeedsYouTab.inbox` enum CASE name, the Go CLI verb
(`commandem inbox`) and its JSON contract, and every `LiveSnapshot`/
`Snapshot` capture-state name (e.g. `27b-needsyou-combined`,
`live-09b-needsyou-approvals`). Only the strings a user actually reads
moved; the overflow menu's "Review inbox" row and the matching palette
command / `KBCommandAction` entry (which already read "Review inbox", not
"Inbox", before this rename) are unchanged for the same reason the
2026-10-28 ledger's own "Follow-ups not done here" section gave: they
remain accurate descriptions of what the shortcut opens to.

## The new surface

- **`NeedsYouView`** (`menubar/Sources/CommandemMenuBar/NeedsYouView.swift`,
  new file): one super-pane with three tabs -- Approvals, Inbox,
  Notifications -- hosted the same way Home/Settings are
  (`CommandemWindow.needsYouSuperPane`, replacing the former
  `notificationCenterSuperPane`).
- **`NeedsYouTab`**: the tab identity + `defaultTab(pendingApprovals:
  reviewTotal:notificationCount:)`, a pure function choosing the tab a
  fresh open lands on -- approvals first (a live pending tool-approval is
  blocking an agent turn right now), else inbox (a non-approval inbox item
  is waiting), else notifications, else approvals as the stable fallback.
- **`NeedsYouCount.badge(pendingApprovals:reviewTotal:)`**: the ONE
  titlebar/overflow-menu badge number, `max(pendingApprovals, reviewTotal
  ?? 0)`. `model.reviewTotal` (Go `review_total`) already folds every
  pending approval in (`cmd/commandem/inbox.go`'s `reviewQueueTotal` calls
  `inboxApprovals()`), so this is already de-duplicated "approvals + inbox
  action items" with no new Go field; taking the max of the two guards
  against the stream snapshot lagging a live `approvals` event by a few
  seconds. `model.notificationCount` (the bell's old count, a strict
  superset with its own dismiss/preference state) is **never** read here,
  per the design brief's explicit constraint that it must not inflate the
  actionable badge.

## Affordance ledger: what moved where

| Old surface | Old location | New location |
|---|---|---|
| Inbox titlebar icon (`tray.full`, un-badged) | `CommandemWindow.titlebarCenterGroup`, part of `CoreStageButtonsBar` (`CoreStageDestination.inbox`) | Removed. `CoreStageDestination` now has 3 cases (plan/monitor/week). Inbox is the Inbox tab of the new combined "Needs You" icon, which sits where the old Notifications bell did -- and now carries a real badge (`NeedsYouCount.badge`), closing the audit's "Inbox has no badge" finding. |
| Notifications bell (`bell`/`bell.fill`, badged `model.notificationCount`) | `CommandemWindow.titlebarCenterGroup` | The combined "Needs You" icon's **position** (same spot in the center group), badged with `NeedsYouCount.badge` instead. Tapping opens `NeedsYouView`'s Notifications tab (`openNeedsYou(.notifications)`); the bell's own context menu actions (Clear Board / Clear All / Notification Settings) are preserved on the new button's context menu. |
| Approvals hand-raise button (`hand.raised`, badged `model.pendingApprovals.count`) | `CommandemWindow.titlebarTrailingButtons` | Removed as a standalone icon. Reachable via the combined icon's Approvals tab; its badge count folds into `NeedsYouCount.badge`. |
| `ApprovalsInboxView` (rich `ApprovalCard`, Allow/Deny/Always, keyboard flow) | standalone `.sheet(isPresented: $showApprovals)` | Unchanged in substance, now embedded (`embedded: true` strips its own header/Done button/fixed frame) as `NeedsYouView`'s Approvals tab content. The standalone type still renders stand-alone too (`embedded: false`, its original behavior) -- kept for `Snapshot.swift`'s existing isolated "27-approvals-diff" case. |
| `InboxView` (keyboard-driven, Equatable-row work queue) | standalone `.sheet(isPresented: $showInbox)` | Unchanged in substance, now embedded as `NeedsYouView`'s Inbox tab content (same `embedded` pattern: own header/Done/frame suppressed, refresh control + full row list kept). Render doctrine note: still row-based, per CLAUDE.md's "the inbox... remains row-based, deliberately not converted" -- nothing here turns it into a document. |
| `NotificationCenterView` (history, dismiss/preference machinery) | standalone super-pane (`notificationCenterSuperPane`) | Unchanged -- no code changes to this view at all. It already had no "Done" button and a flexible frame, so it embeds into `NeedsYouView`'s Notifications tab with zero modification. |
| Ellipsis overflow menu row "Notifications (needs you, approvals, blocked)" | `CommandemWindow.titlebarTrailingButtons`'s `ellipsis.circle` menu | Renamed "Needs You (approvals, inbox, notifications)"; opens the combined view at its default tab. |
| Ellipsis overflow menu row "Tool approvals" (`checkmark.shield`) | same overflow menu | Removed outright -- exact duplicate of the row above once consolidated. |
| Ellipsis overflow menu row "Review inbox" | same overflow menu | Kept, now opens the combined view's Inbox tab (`openNeedsYou(.inbox)`). |
| Palette commands "Notifications (everything that needs you)" / "Tool approvals" / "Review inbox" | `CommandemWindow.paletteCommands` | Kept as three separate palette entries (legitimate keyboard-first alternates, not visible chrome -- CLAUDE.md's CLI/UX doctrine), each now opens the combined view at the matching tab. |
| `Cmd-Shift-B` keyboard shortcut (`KBAction.notificationCenter`) | hidden accelerator `Button` in `CommandemWindow` | Unchanged binding; now calls `openNeedsYou(.notifications)` -- identical behavior to before (opens straight to what is now the Notifications tab). |
| `pendingWindowCommand` strings `"approvals"` / `"inbox"` / `"notifications"` | dispatched from `CommandemApp.swift` (native-notification click-through, app menu "Agents -> Approvals"), `DockMenu.swift`, `HomeCommandCenter.swift` (widget taps), `KeyBindings.swift` (`KBCommandAction.palette` user-assignable shortcuts), `LiveSnapshot.swift` | **Unchanged at every call site** -- these are still the exact strings dispatched. Only `CommandemWindow`'s switch *handling* of the three changed: all three now call `openNeedsYou(tab)` instead of flipping one of three separate booleans. This is why no other file needed to change. |
| Home "Review queue" hero card (`ReviewQueueSummary`, `model.reviewTotal`) | `OverviewDialog.swift`, top of `OverviewView.body` | Kept as-is (still extensively tested by `ReviewQueueCountTests`/its visual-sample harness); its `onOpen` handler now opens the combined view's Inbox tab instead of the old standalone Inbox sheet. |
| Home "Inbox" widget (`InboxWidget`, a DOCUMENT -- `InboxWidgetDocument` -- already rendering approval-kind rows with inline Allow/Deny) | `HomeWidgetRegistry` id `"inbox"`, `HomeCommandCenter.homeSection` case `"inbox"` | Kept, id unchanged (preserves saved layouts), **title renamed "Needs You"** to signal the merge. Its `onOpen` already dispatched `pendingWindowCommand = "inbox"`, unchanged. |
| Home "Approvals" widget (`MissionApprovalRow`, Allow/Deny/Always, keyboard focus) | `HomeWidgetRegistry` id `"approvals"`, `HomeCommandCenter.homeSection` case `"approvals"`, `approvalsSection` | **Removed.** It duplicated the Inbox widget's own approval rows (which already had inline Allow/Deny) and the standalone Approvals titlebar icon, both also removed/merged the same day. A saved layout naming `"approvals"` simply drops out of `HomeLayout.normalized()`'s known-id filter -- no crash, no migration needed. The richer per-row "Always allow" affordance is one tap away via the Needs You icon's Approvals tab (`ApprovalsInboxView`/`ApprovalCard`, unchanged). |
| Home's hidden `Cmd-Shift-A` / `Cmd-Return` / `Cmd-Delete` approval keyboard shortcuts (`approvalShortcuts`, `decideFocused`) | `HomeCommandCenter.swift` | **Unchanged.** These act on live model data (`model.pendingApprovals`), not on the now-removed `approvalsSection` card, so removing the card does not remove the shortcuts. |
| Week's own embedded "needs you" section (`WeekView`, `[CommandemInbox.Item]`) | `WeekView.swift` | **Unchanged** per the task brief ("keep the Week embed"). It reads the same Go inbox data Week already read; no routing change needed since it was never one of the three titlebar entries being consolidated. |
| Native app menu "Agents -> Approvals" | `CommandemApp.swift` | Unchanged dispatch (`run("approvals")`, which still sets `pendingWindowCommand = "approvals"`) -- now lands on the combined view's Approvals tab. Not renamed; out of this task's scope (the task targets removing *redundant* chrome, not auditing the app-menu's own gaps, which the audit separately notes as under-exposed, not over-exposed). |
| Tray (menubar status item) inline per-approval Allow/Deny | `CommandemApp.swift`'s `MenuContent` | Unchanged -- the audit already named this the cleanest surface ("legitimate alternate: a different mode, not visible chrome duplication"), and it isn't a navigation icon into any of the three consolidated destinations. |
| Dock right-click menu's single "Notifications (N)" row | `DockMenu.swift` | Unchanged dispatch string (`pendingWindowCommand = "notifications"`); now opens the combined view's Notifications tab. The audit already named this the cleanest surface in the app. |

## Known tradeoffs (recorded honestly, not smoothed over)

- **Home loses its at-a-glance rich Allow/Deny/Always approval rows.**
  Before this change, up to 6 approvals rendered with full `MissionApprovalRow`
  (Allow/Deny/Always + keyboard focus) directly on Home with no tap
  required. After this change, Home's "Needs You" (formerly "Inbox")
  widget shows approval-kind rows via `InboxWidgetDocument`'s lighter
  Allow/Deny-only document rendering (no "Always", no per-row focus
  ring); the full rich row is one tap away via the Needs You icon's
  Approvals tab. This is the Option A tradeoff from `PROPOSAL.md`,
  deliberately accepted: consolidating Home's three overlapping cards
  into fewer trades a little at-a-glance richness for less duplicated
  chrome.
- **The overflow menu's "Needs You" label replaces the former literal
  "Notifications (needs you, approvals, blocked)" wording** -- a
  one-line rename, not a function change.
- **The native app menu's "Agents -> Approvals" row keeps its old
  label.** Renaming every remaining mention of the three old names across
  the whole app (vs. just removing the redundant *visible chrome*, which
  was the owner's actual complaint) is explicitly out of scope here.

## Render-doctrine compliance

- Nothing in `NeedsYouView` converts a row list into a document: the
  Inbox tab stays `InboxView`'s existing keyboard-driven, Equatable-row
  `LazyVStack`+`ScrollView`, unchanged, per CLAUDE.md's "the inbox... is
  deliberately NOT converted" exception.
- The tab switcher (`NeedsYouTabBar`) is a plain `HStack` of `Button`s --
  no `Picker`, no `Menu` -- matching `CoreStageButtonsBar`'s own pattern
  and avoiding the AppKit-backed-control cost the render doctrine warns
  about for a view hosting frequently-changing state.
- No new `@AppStorage` reads in a hot render path.

## A real bug the live-snapshot harness caught (recorded causally)

- **Trigger**: the first `make live-snapshots` run of this feature
  (2026-10-29) produced `live-09-notification-center.png` and
  `live-09b-needsyou-approvals.png` -- captured by dispatching
  `pendingWindowCommand` `"notifications"` then `"approvals"` while the
  pane stayed continuously open between the two -- as **byte-identical**
  files (sha256 `acbf870a...793a0` for both).
- **Mechanism**: `NeedsYouView` originally seeded its tab selection via a
  one-time `@State var tab` set in a custom `init(initialTab:)`. Because
  `needsYouActive` never toggled back to `false` between the two
  captures, SwiftUI never tore down and recreated `NeedsYouView`, so its
  initializer never ran a second time -- the second `openNeedsYou
  (.approvals)` call updated the OUTER `CommandemWindow.needsYouTab`
  state, but the already-mounted child view's own `@State` had already
  latched onto the first tab and ignored the change.
- **Fix**: `tab` is now an externally-owned `@Binding` (CommandemWindow's
  `needsYouTab`), not a locally-seeded `@State`. A Binding reflects every
  assignment live, whether the pane is freshly opening or already open --
  which is exactly the behavior every existing entry point (palette,
  overflow menu, native-notification click-through, Home widgets) needs:
  tapping "Approvals" while the pane is already showing "Notifications"
  must actually move it.
- **Effect (re-measured)**: a second `make live-snapshots` run confirmed
  `live-09-notification-center.png` and `live-09b-needsyou-approvals.png`
  are no longer identical (see the run's own CAPTURE SUMMARY for the
  fresh hashes/fractions). `NeedsYouViewTests.swift` gained two
  source-pinning regression tests
  (`testTabIsAnExternallyOwnedBindingNotAOneTimeSeed`,
  `testCommandemWindowPassesTheLiveBindingNotAOneTimeInitialTab`) so this
  cannot silently regress back to a one-time seed.
- **Confidence**: PROVEN by the live-snapshot's own byte-diff (not a
  guess) -- this is exactly the "static reasoning is least trustworthy on
  the assembled, layer-hosted, runtime-driven window" lesson CLAUDE.md's
  render-performance doctrine already names, reproduced on a brand-new
  feature within hours of writing it.

## Tests

- `NeedsYouViewTests.swift` (new): `NeedsYouCount.badge` (RED/GREEN: max
  behavior, notificationCount never read), `NeedsYouTab.defaultTab`
  (approvals-first ordering, every fallback branch), and source-pinning
  assertions over `CommandemWindow.swift`/`CoreStageButtons.swift`/
  `HomeWidget.swift` that the removed symbols/rows are actually gone and
  the three stable `pendingWindowCommand` strings route through
  `openNeedsYou`.
- `CoreStageButtonsBarTests.swift` (updated): `CoreStageDestination` now
  has 3 cases, not 4; `.inbox` assertions removed.
- `HomeWidgetLayoutTests.swift` (updated): every hardcoded expectation
  that named `"approvals"` in `HomeWidgetRegistry.all`'s order updated to
  the new 16-widget registry (was 17).
- `Snapshot.swift` (updated): `renderCoreStageButtonsMock`'s chrome mock
  drops the Inbox icon and the standalone Approvals icon, matching the
  shipped five-icon row; a new `27b-needsyou-combined` case renders the
  real `NeedsYouView`.
- A `make live-snapshots` scripted state for the combined view, run once
  under the machine-load gate the lane brief specifies.

## Follow-ups not done here (named, not silently dropped)

- The native app menu's "Agents -> Approvals" row is not renamed.
- `KBCommandAction.palette`'s `"approvals"`/`"inbox"` display titles
  ("Tool approvals"/"Review inbox") are unchanged -- still accurate
  descriptions of what the shortcut opens to, just phrased in the old
  three-destination vocabulary.
- A `TestNoDuplicateNeedsYouDestinations`-style repo-wide scanner (named
  as a good permanent guard in `PROPOSAL.md`) is partially realized by
  `NeedsYouViewTests`'s source-pinning assertions, but is not a fully
  generalized grep-every-menu-file scanner.
