import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Owner report, 2026-10-15 (screenshot "Screenshot 2026-10-15 at
/// 3.26.03 AM.png"): "the sidebar slider menu that appears is neat but now
/// it triggers immediately on mouseover and makes it nearly impossible to
/// click the workbench button. maybe tags should also be moved somewhere
/// else from the expanded view because it's getting cramped."
///
/// MECHANISM. `ProjectRow.body` used to insert the hover quick-actions
/// (Open/Ack/Snooze) as a CONDITIONAL sibling -- `if hovering && hasActions
/// { HStack {...} }` -- after the row's `Spacer()`. Adding that HStack to
/// the tree on the very first mouseover frame shrank the Spacer and
/// reflowed every leading sibling (name, board-unread badge, the "N
/// workbenches" chip) left, so the chip the pointer was approaching moved
/// out from under it before a click could land -- and because there was no
/// intent delay, it happened on every stray pass over the row, not just a
/// deliberate hover.
///
/// Two independent fixes, both pinned here:
///  1. `ProjectRow.actionsArea(visible:)` keeps the quick actions
///     UNCONDITIONALLY in the tree whenever the row has any
///     (`hasActions`); only `.opacity`/`.allowsHitTesting` change with
///     hover, and neither affects layout. So the reserved trailing width
///     -- and therefore the leading content's available width, including
///     the workbench chip's position -- is now a function of `hasActions`
///     alone, never of hover state. `testActionsAreaWidthIsInvariantUnderVisibility`
///     pins exactly that: this test could not even COMPILE against the
///     prior shape (there was no `visible:` parameter, no `showActions`
///     field) -- RED on main by construction, GREEN once the fix lands.
///  2. `HoverIntent` adds a ~400ms show-delay (hide stays instant) so a
///     pointer merely passing over the row never reveals the icons at all.
///
/// The tag/group declutter half of the report (part 2 of the fix) is
/// pinned by `testRowTooltip*`: the group chip no longer renders inline
/// (removed from ProjectRow.body) and instead folds into `rowTooltip`, a
/// mouse-hover `.help()` string that costs zero row width.
@MainActor
final class ProjectRowHoverReflowTests: XCTestCase {

    // MARK: - HoverIntent (pure delay logic, no Task/Timer/view needed)

    func testHoverIntentDelayIsWithinOwnerRequestedRange() {
        // The dispatch instructed "a short intent delay (~350-450ms;
        // cancel on exit)". Pin the threshold stays in that band so a
        // future edit can't silently drift it to something that either
        // still fires too eagerly or feels sluggish.
        XCTAssertGreaterThanOrEqual(HoverIntent.delay, 0.35)
        XCTAssertLessThanOrEqual(HoverIntent.delay, 0.45)
    }

    func testHoverIntentIsPastDelayThreshold() {
        XCTAssertFalse(HoverIntent.isPastDelay(elapsed: 0))
        XCTAssertFalse(HoverIntent.isPastDelay(elapsed: HoverIntent.delay - 0.05))
        XCTAssertTrue(HoverIntent.isPastDelay(elapsed: HoverIntent.delay))
        XCTAssertTrue(HoverIntent.isPastDelay(elapsed: HoverIntent.delay + 1))
    }

    // MARK: - actionsArea layout invariance (the reflow fix itself)

    private func fittingWidth(_ v: some View) -> CGFloat {
        NSHostingView(rootView: v).fittingSize.width
    }

    /// THE regression pin. Renders the SAME row's `actionsArea` once
    /// `visible: true` and once `visible: false`; under the OLD
    /// conditional-insertion shape these would have been two entirely
    /// different subtrees (present vs absent), so their measured widths
    /// would differ by the full action-icon width. Under the fix,
    /// visibility is opacity-only, so the widths must be identical.
    func testActionsAreaWidthIsInvariantUnderVisibility() {
        let row = ProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                              workbenchCount: 3,
                              onOpen: {}, onAck: {}, onSnooze: {})
        let hiddenWidth = fittingWidth(row.actionsArea(visible: false))
        let visibleWidth = fittingWidth(row.actionsArea(visible: true))
        XCTAssertEqual(hiddenWidth, visibleWidth, accuracy: 0.5,
                       "quick-action icons must reserve the SAME width whether or not the pointer is hovering -- this is what stops the row from reflowing")
        XCTAssertGreaterThan(hiddenWidth, 0,
                             "the reserved area must actually have width, or the invariance above is vacuous")
    }

    /// A row with NO quick actions wired (e.g. the Select-mode
    /// `SelectableProjectRow` path, which never passes onOpen/onAck/
    /// onSnooze) must draw nothing at all -- `hasActions` false still
    /// collapses `actionsArea` to an EmptyView, visible or not.
    func testActionsAreaRendersNothingWhenRowHasNoActions() {
        let row = ProjectRow(name: "Commandem", detail: "", dotColor: .blue)
        XCTAssertEqual(fittingWidth(row.actionsArea(visible: true)), 0)
        XCTAssertEqual(fittingWidth(row.actionsArea(visible: false)), 0)
    }

    /// The full row's OWN fitting width (not just the extracted actions
    /// subview) is also invariant to `showActions`, since `showActions`
    /// drives nothing but that same opacity/hit-testing pair. The
    /// workbench chip lives entirely inside the LEADING `VStack`, a
    /// sibling of `actionsArea` that never reads `showActions` at all --
    /// so row-width invariance here implies the chip's own frame is
    /// untouched by hover, not merely that *some* width stayed constant.
    func testFullRowWidthIsInvariantUnderShowActions() {
        func row(showActions: Bool) -> ProjectRow {
            ProjectRow(name: "Commandem", detail: "agent run was killed - review...",
                       dotColor: .orange, boardUnread: 2, workbenchCount: 51,
                       onOpen: {}, onAck: {}, onSnooze: {},
                       onToggleWorkbenches: {}, showActions: showActions)
        }
        let widthHidden = fittingWidth(row(showActions: false))
        let widthVisible = fittingWidth(row(showActions: true))
        XCTAssertEqual(widthHidden, widthVisible, accuracy: 0.5,
                       "the assembled row (name + badges + workbench chip + actions) must not reflow when showActions flips")
    }

    // MARK: - Tag/group declutter (part 2 of the report)

    func testRowTooltipIncludesGroupWhenPresent() {
        let row = ProjectRow(name: "Com", detail: "", dotColor: .blue, group: "aws-fleet")
        XCTAssertTrue(row.rowTooltip.contains("aws-fleet"),
                     "the group must still be discoverable (as a tooltip) after the inline chip is removed")
    }

    func testRowTooltipOmitsGroupWhenAbsent() {
        let row = ProjectRow(name: "Com", detail: "working", dotColor: .blue, group: nil)
        XCTAssertFalse(row.rowTooltip.contains("Group:"))
        XCTAssertTrue(row.rowTooltip.contains("working"))
    }

    func testRowTooltipEmptyWhenNothingToShow() {
        let row = ProjectRow(name: "Com", detail: "", dotColor: .blue, group: "")
        XCTAssertEqual(row.rowTooltip, "")
    }

    // MARK: - Equatable unaffected

    // showActions/hovering are @State, not value data, so they must never
    // enter `==` -- the row-skip optimization (CommandemWindow's render
    // doctrine) depends on this exactly like workbenchCount/Expanded did.
    func testEqualityIgnoresTransientHoverState() {
        let a = ProjectRow(name: "Commandem", detail: "", dotColor: .blue, workbenchCount: 2)
        let b = ProjectRow(name: "Commandem", detail: "", dotColor: .blue, workbenchCount: 2, showActions: true)
        XCTAssertEqual(a, b)
    }
}
