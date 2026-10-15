import AppKit
import XCTest
@testable import CommandemMenuBar

/// Phase 2 of docs/design-tab-strip-appkit-drag.md: group-level drag-to-
/// reorder on the project detail toolbar. These exercise the PURE
/// `TabLayoutPrefs` functions the AppKit bar (ProjectTabBarAppKit.swift)
/// and the kept right-click menu actions both call -- never a
/// reimplementation of the drop-target geometry (which, like Phase 1's
/// `ChatTabDragLiveProbe`, needs real HID input only a live-window run can
/// drive).
@MainActor
final class ProjectTabBarGroupDragTests: XCTestCase {
    private typealias Group = ProjectTabBar.Group
    private typealias Tab = ProjectTabBar.Tab

    private let fixtureGroups: [Group] = [
        Group(title: "Chat", icon: "bubble.left", tabs: [.chat]),
        Group(title: "Code", icon: "chevron.left.forwardslash.chevron.right",
              tabs: [.files, .search, .diff]),
        Group(title: "Terminal", icon: "terminal", tabs: [.shell]),
        Group(title: "Board", icon: "envelope", tabs: [.board]),
    ]

    // MARK: TabLayoutPrefs.visibleGroups

    func testVisibleGroupsAppliesOrderAndHiddenFiltering() {
        let hiddenRaw = Tab.search.rawValue  // hide one member of a multi-tab group
        let orderRaw = ["Board", "Chat", "Code", "Terminal"].joined(separator: "\n")
        let visible = TabLayoutPrefs.visibleGroups(fixtureGroups, hiddenRaw: hiddenRaw, orderRaw: orderRaw)
        XCTAssertEqual(visible.map(\.title), ["Board", "Chat", "Code", "Terminal"])
        XCTAssertEqual(visible.first { $0.title == "Code" }?.tabs, [.files, .diff],
                      "the hidden member is filtered OUT of its group's own tab list")
    }

    func testVisibleGroupsDropsAnEmptiedGroup() {
        let hiddenRaw = Tab.shell.rawValue  // Terminal's ONLY tab
        let visible = TabLayoutPrefs.visibleGroups(fixtureGroups, hiddenRaw: hiddenRaw, orderRaw: "")
        XCTAssertFalse(visible.contains { $0.title == "Terminal" })
        XCTAssertEqual(visible.count, 3)
    }

    func testVisibleGroupsFallsBackToDefaultsWhenEverythingWouldBeHidden() {
        let allTabs = fixtureGroups.flatMap(\.tabs).map(\.rawValue).joined(separator: "\n")
        let visible = TabLayoutPrefs.visibleGroups(fixtureGroups, hiddenRaw: allTabs, orderRaw: "")
        XCTAssertEqual(visible.map(\.title), fixtureGroups.map(\.title),
                      "hiding everything must never produce an empty tab bar")
    }

    // MARK: TabLayoutPrefs.togglingHidden

    func testTogglingHiddenAddsAndRemoves() {
        let afterHide = TabLayoutPrefs.togglingHidden(.diff, in: "")
        XCTAssertEqual(afterHide, Tab.diff.rawValue)
        let afterShow = TabLayoutPrefs.togglingHidden(.diff, in: afterHide)
        XCTAssertEqual(afterShow, "")
    }

    func testTogglingHiddenRefusesToHideTheLastVisibleTab() {
        let allButOne = Tab.allCases.dropFirst().map(\.rawValue).joined(separator: "\n")
        let result = TabLayoutPrefs.togglingHidden(Tab.allCases[0], in: allButOne)
        XCTAssertEqual(result, allButOne, "hiding the one remaining visible tab must be a no-op")
    }

    // MARK: TabLayoutPrefs.movingGroup (the KEPT right-click menu actions)

    func testMovingGroupSeedsFromDefaultOrderOnFirstUse() {
        let result = TabLayoutPrefs.movingGroup("Terminal", by: -1, in: "", groups: fixtureGroups)
        XCTAssertEqual(TabLayoutPrefs.list(result), ["Chat", "Terminal", "Code", "Board"])
    }

    func testMovingGroupRefusesPastEitherBoundary() {
        let order = fixtureGroups.map(\.title).joined(separator: "\n")
        XCTAssertEqual(TabLayoutPrefs.movingGroup("Chat", by: -1, in: order, groups: fixtureGroups), order,
                      "Chat is already first -- nothing to move past")
        XCTAssertEqual(TabLayoutPrefs.movingGroup("Board", by: 1, in: order, groups: fixtureGroups), order,
                      "Board is already last -- nothing to move past")
    }

    // MARK: TabLayoutPrefs.reorderingGroup (the NEW drag path)

    func testReorderingGroupMatchesMovingGroupForAnAdjacentSwap() {
        let order = fixtureGroups.map(\.title).joined(separator: "\n")
        // Dragging "Terminal" to land immediately before "Code" is the same
        // outcome as "Move group left" from its current position.
        let viaDrag = TabLayoutPrefs.reorderingGroup("Terminal", before: "Code", in: order, groups: fixtureGroups)
        let viaMenu = TabLayoutPrefs.movingGroup("Terminal", by: -1, in: order, groups: fixtureGroups)
        XCTAssertEqual(TabLayoutPrefs.list(viaDrag), TabLayoutPrefs.list(viaMenu),
                      "drag and the kept menu action must never disagree about what 'the order' is")
    }

    func testReorderingGroupToNilAppendsAtTheEnd() {
        let order = fixtureGroups.map(\.title).joined(separator: "\n")
        let result = TabLayoutPrefs.reorderingGroup("Chat", before: nil, in: order, groups: fixtureGroups)
        XCTAssertEqual(TabLayoutPrefs.list(result), ["Code", "Terminal", "Board", "Chat"])
    }

    func testReorderingGroupOntoItselfIsANoOp() {
        let order = fixtureGroups.map(\.title).joined(separator: "\n")
        // Dropping "Code" immediately before itself: remove then reinsert at
        // the same slot lands back where it started.
        let result = TabLayoutPrefs.reorderingGroup("Code", before: "Code", in: order, groups: fixtureGroups)
        XCTAssertEqual(TabLayoutPrefs.list(result), fixtureGroups.map(\.title))
    }

    func testReorderingGroupSeedsFromDefaultOrderOnFirstUse() {
        let result = TabLayoutPrefs.reorderingGroup("Board", before: "Chat", in: "", groups: fixtureGroups)
        XCTAssertEqual(TabLayoutPrefs.list(result), ["Board", "Chat", "Code", "Terminal"])
    }

    func testReorderingGroupIgnoresAnUnknownTitle() {
        let order = fixtureGroups.map(\.title).joined(separator: "\n")
        let result = TabLayoutPrefs.reorderingGroup("Nonexistent", before: "Chat", in: order, groups: fixtureGroups)
        XCTAssertEqual(result, order, "a title that isn't in the order (stale payload, renamed group) is a no-op")
    }

    // MARK: ProjectGroupDragPasteboard round-trip

    func testProjectGroupDragPayloadRoundTripsThroughThePasteboard() {
        let pasteboard = NSPasteboard.withUniqueName()
        defer { pasteboard.releaseGlobally() }
        pasteboard.clearContents()
        pasteboard.writeObjects([ProjectGroupDragPasteboard.item(title: "Insights")])
        let payload = ProjectGroupDragPasteboard.payload(pasteboard)
        XCTAssertEqual(payload, ProjectGroupDragPayload(title: "Insights"))
    }

    func testProjectGroupDragPayloadIsNilForAForeignPasteboard() {
        let pasteboard = NSPasteboard.withUniqueName()
        defer { pasteboard.releaseGlobally() }
        pasteboard.clearContents()
        pasteboard.setString("not a group drag", forType: .string)
        XCTAssertNil(ProjectGroupDragPasteboard.payload(pasteboard))
    }

    // MARK: Render-performance doctrine (docs/design-tab-strip-appkit-drag.md's
    // "no @State drives a per-frame re-render during a drag" claim, pinned
    // the same source-fact way ChatTabClickRoutingTests pins its own
    // regression -- a SwiftUI @State property anywhere in this file would be
    // a live candidate for exactly that re-render, so its total ABSENCE is
    // the thing worth asserting, not a specific drag-state flag's behavior.)

    func testProjectTabBarAppKitDeclaresNoSwiftUIState() throws {
        let path = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ProjectTabBarAppKit.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        XCTAssertFalse(source.contains("@State"),
            "ProjectTabBarAppKit.swift must not declare @State: the whole point of the AppKit port is "
            + "that drag tracking lives in plain view code, outside SwiftUI's render graph, so nothing "
            + "here can re-render per hover/drag-move the way the old dropTargetID @State design did.")
    }

    func testProjectGroupChipViewIsARealDraggingSource() throws {
        let path = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ProjectTabBarAppKit.swift")
        let source = try String(contentsOf: path, encoding: .utf8)
        XCTAssertTrue(source.contains("final class ProjectGroupChipView: NSView, NSDraggingSource"))
        XCTAssertTrue(source.contains("beginDraggingSession"))
        XCTAssertTrue(source.contains("contents: snapshot()"),
            "the group drag image must be the chip's OWN pixels, same discipline as ChatTabChipView.")
    }
}
