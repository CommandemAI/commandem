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
/// out from under it before a click could land.
///
/// TWO ROUNDS of the fix, both recorded here because round 1 regressed:
///  - ROUND 1 (reserved width): kept the icons permanently in the HStack's
///    layout flow at opacity 0/1. Provably non-reflowing, but on the
///    owner's OWN crowded rows (a board-unread badge + a 2-digit workbench
///    count together -- exactly "Commandem", "Pathem", "Exampleapp" in the
///    report screenshot) the reserved trailing width left no room for the
///    icons to ever actually render, silently breaking the feature where
///    it mattered most. Caught in coordinator review, not shipped.
///  - ROUND 2 (this fix, overlay): `ProjectRow.actionsOverlay` floats the
///    icons in a `.overlay(alignment: .bottomTrailing)` instead of the
///    HStack's layout flow. SwiftUI's layout contract never lets overlay
///    content influence its base view's measured size, so the icons need
///    no width reservation at all and are never squeezed out. Positioned
///    under the SECOND (detail) line specifically so it can never land on
///    the top line's workbench chip / board-unread badge; gated on
///    `!detail.isEmpty` so a detail-less row (real: recencyText/
///    lastActionLine can both return "") never shows the overlay rather
///    than risk showing it over the only line that exists.
///
/// `HoverIntent` (~400ms show-delay, instant hide) is unchanged by either
/// round and is pinned separately below.
///
/// The tag/group declutter half of the report ("tags should also be moved
/// somewhere else ... getting cramped") is pinned by `testRowTooltip*`: the
/// group chip no longer renders inline and instead folds into `rowTooltip`,
/// a mouse-hover `.help()` string that costs zero row width.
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

    // MARK: - actionsOverlay existence (opacity/overlay-gating logic)

    private func fittingWidth(_ v: some View) -> CGFloat {
        NSHostingView(rootView: v).fittingSize.width
    }

    /// `hasActions` false (e.g. the Select-mode `SelectableProjectRow`
    /// path, which never wires onOpen/onAck/onSnooze) must draw nothing,
    /// visible or not.
    func testActionsOverlayRendersNothingWhenRowHasNoActions() {
        let row = ProjectRow(name: "Commandem", detail: "3h ago", dotColor: .blue)
        XCTAssertEqual(fittingWidth(row.actionsOverlay(visible: true)), 0)
        XCTAssertEqual(fittingWidth(row.actionsOverlay(visible: false)), 0)
    }

    /// The safety gate: a row with NO detail text has only one line (the
    /// top line, where the chip/badge live), so the overlay must never
    /// show there even when hasActions && visible are both true -- the
    /// deliberate trade-off documented on `actionsOverlay`.
    func testActionsOverlayRendersNothingWhenDetailIsEmpty() {
        let row = ProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                              onOpen: {}, onAck: {}, onSnooze: {}, showActions: true)
        XCTAssertEqual(fittingWidth(row.actionsOverlay(visible: true)), 0)
    }

    /// The positive case: hasActions + visible + a non-empty detail line
    /// together DO draw the capsule (a regression here would mean the
    /// feature silently never shows at all, the opposite failure mode).
    func testActionsOverlayRendersWhenEligible() {
        let row = ProjectRow(name: "Commandem", detail: "3h ago", dotColor: .blue,
                              onOpen: {}, onAck: {}, onSnooze: {})
        XCTAssertGreaterThan(fittingWidth(row.actionsOverlay(visible: true)), 0)
        XCTAssertEqual(fittingWidth(row.actionsOverlay(visible: false)), 0,
                       "invisible means invisible -- not shown until visible flips true")
    }

    // MARK: - THE regression pin: real rendered pixels, not just the
    // SwiftUI overlay contract.
    //
    // `.overlay()` is documented to never influence its base view's
    // measured size, so round 2's fix is layout-safe BY CONSTRUCTION --
    // but round 1 was *also* provably non-reflowing by its own construction
    // (an always-present, opacity-toggled sibling) and still shipped a real
    // regression the first geometry check didn't think to ask about
    // (visibility under real width pressure). So this test does not trust
    // the contract -- it RASTERIZES the actual row offscreen (NSHostingView
    // + cacheDisplay, the same no-permission-needed path LiveSnapshot.swift
    // falls back to) and compares real pixels between showActions: false
    // and showActions: true.
    //
    // Deliberately NOT an accessibility-tree button search (the first
    // attempt at this test): `ProjectRow.body` applies
    // `.accessibilityElement(children: .combine)` to give VoiceOver ONE
    // coherent row description instead of fragments -- a correct,
    // deliberate accessibility choice this test must not pressure into
    // changing. Combined, the workbench chip is no longer individually
    // exposed as its own `.button`-role AX node, so an AX walk here would
    // either need to weaken real accessibility behavior or report a false
    // negative. Pixels sidestep the question entirely.
    //
    // COLUMN split, not a row split: excluding the right ~40% of the
    // bitmap's COLUMNS (where the bottom-TRAILING overlay paints) works
    // regardless of whether the bitmap's rows are stored top-down or
    // bottom-up, which this test does not need to know. The fixture's name
    // + a wide ("1,060"-scale) board-unread badge + "51" workbench chip are
    // left-packed content (avatar, name, badges, chip, THEN Spacer()),
    // comfortably inside the left 60% of a 264pt row -- confirmed visually
    // by `07e-sidebar-row-hover.png` (`make snapshots`).
    //
    // CAPTURE MECHANISM mirrors `Snapshot.shot()` exactly (real offscreen
    // NSWindow, `List { Section { row } }` -- not a bare HStack-in-a-frame
    // -- an 0.8s settle before `cacheDisplay`), not a simplified version.
    // The first version of this helper hosted `ProjectRow` directly in a
    // plain `.frame()` with no List and a 0.1s settle; it could not detect
    // ANY difference even against the scratch-reverted (genuinely buggy)
    // layout, because outside a List a bare, unconstrained `Text(name)`
    // does not truncate -- it either wraps or silently overflows past the
    // fixed frame, so nothing in the visible region moves regardless of
    // what the sibling HStack does. `Snapshot.swift`'s own "07-sidebar" /
    // "07e-sidebar-row-hover" cases prove a real `List`'s row-sizing
    // behavior is what actually produces the visible truncation
    // (`"Co..."`) the owner's screenshot shows -- so this helper now hosts
    // the SAME way, inside a real (offscreen) window, with the SAME
    // settle duration, so the capture context matches the one the bug (and
    // the fix) actually live in.
    private func captureColumns(_ fraction: ClosedRange<Double>, showActions: Bool) throws -> [UInt8] {
        let size = CGSize(width: 264, height: 60)
        let row = ProjectRow(
            name: "Commandem", detail: "agent run was killed - review the partial diff",
            dotColor: .orange, boardUnread: 1060, workbenchCount: 51,
            onOpen: {}, onAck: {}, onSnooze: {}, onToggleWorkbenches: {},
            hovering: showActions, showActions: showActions)
        let root = List { Section("Attn") { row } }
            .listStyle(.sidebar)
            .frame(width: size.width, height: size.height)
            .background(Color(nsColor: .windowBackgroundColor))
        let hosting = NSHostingView(rootView: AnyView(root))
        hosting.frame = CGRect(origin: .zero, size: size)
        let offscreen = CGRect(x: -10000, y: -10000, width: size.width, height: size.height)
        let window = NSWindow(contentRect: offscreen, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = hosting
        window.initialFirstResponder = nil
        window.setIsVisible(true)
        window.makeFirstResponder(nil)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        // Matches Snapshot.shot()'s own settle duration -- long enough for
        // SwiftUI layout AND .task/.onAppear work (this row's own
        // `.task(id: hovering)`) to finish before the capture reads pixels.
        RunLoop.current.run(until: Date().addingTimeInterval(0.8))
        window.makeFirstResponder(nil)
        hosting.layoutSubtreeIfNeeded()
        let rep = try XCTUnwrap(hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds))
        hosting.cacheDisplay(in: hosting.bounds, to: rep)
        let data = try XCTUnwrap(rep.bitmapData)
        let width = rep.pixelsWide, height = rep.pixelsHigh
        let bpp = max(1, rep.bitsPerPixel / 8), bpr = rep.bytesPerRow
        let lo = Int(Double(width) * fraction.lowerBound)
        let hi = Int(Double(width) * fraction.upperBound)
        var out = [UInt8](); out.reserveCapacity((hi - lo) * bpp * height)
        for y in 0..<height {
            let start = data + y * bpr + lo * bpp
            out.append(contentsOf: UnsafeBufferPointer(start: start, count: (hi - lo) * bpp))
        }
        return out
    }

    /// THE regression pin for the coordinator's point 1: the leading
    /// content's rendered pixels (name, board-unread badge, workbench
    /// chip) must be byte-identical whether the hover overlay is showing
    /// or not -- proof that it never moves, not just that the base view's
    /// reported SIZE is unchanged.
    func testLeadingContentPixelsAreIdenticalWithOverlayShownOrHidden() throws {
        let leading = 0.0...0.60
        let hidden = try captureColumns(leading, showActions: false)
        let visible = try captureColumns(leading, showActions: true)
        XCTAssertEqual(hidden, visible,
                       "pixels in the row's leading 60% (name/badges/workbench chip) must be byte-identical whether the hover overlay is shown or hidden")
    }

    /// Companion check so the test above cannot pass vacuously: the
    /// overlay region's pixels must actually DIFFER between the two
    /// states, on the SAME fixture and SAME capture mechanism. Without
    /// this, an implementation that never draws anything at all would also
    /// satisfy "the leading content never changes".
    func testOverlayRegionPixelsDifferWhenShown() throws {
        let trailing = 0.60...1.0
        let hidden = try captureColumns(trailing, showActions: false)
        let visible = try captureColumns(trailing, showActions: true)
        XCTAssertNotEqual(hidden, visible,
                          "the overlay must actually paint something when visible, or this fixture proves nothing")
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
