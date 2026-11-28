import AppKit
import XCTest
@testable import CommandemMenuBar

// m-8879fbac: sidebar Cmd/Shift-click selection and bulk Remove. All logic is
// pure (SidebarMultiSelect), so these tests touch no defaults, no support dir
// and no subprocess.
final class SidebarMultiSelectTests: XCTestCase {
    private let order = ["a", "b", "c", "d", "e"]

    func testModifierKinds() {
        XCTAssertEqual(SidebarMultiSelect.click(flags: []), .plain)
        XCTAssertEqual(SidebarMultiSelect.click(flags: [.command]), .toggle)
        XCTAssertEqual(SidebarMultiSelect.click(flags: [.shift]), .range)
        // Shift wins over Command (Finder: Cmd+Shift extends).
        XCTAssertEqual(SidebarMultiSelect.click(flags: [.command, .shift]), .range)
        // Unrelated modifiers do not count as a selection click.
        XCTAssertEqual(SidebarMultiSelect.click(flags: [.option]), .plain)
    }

    func testToggleSeedsFromNavigationSelection() {
        // Nothing multi-selected yet: the project you are looking at joins.
        XCTAssertEqual(SidebarMultiSelect.toggle([], name: "c", current: "a"), ["a", "c"])
        XCTAssertEqual(SidebarMultiSelect.toggle([], name: "c", current: nil), ["c"])
        // Clicking the current project first does not double-seed.
        XCTAssertEqual(SidebarMultiSelect.toggle([], name: "a", current: "a"), [])
    }

    func testToggleAddsAndRemoves() {
        XCTAssertEqual(SidebarMultiSelect.toggle(["a", "c"], name: "d", current: "a"), ["a", "c", "d"])
        XCTAssertEqual(SidebarMultiSelect.toggle(["a", "c"], name: "c", current: "a"), ["a"])
    }

    func testRangeForwardAndBackwardIsInclusive() {
        XCTAssertEqual(SidebarMultiSelect.range(order: order, anchor: "b", to: "d"), ["b", "c", "d"])
        XCTAssertEqual(SidebarMultiSelect.range(order: order, anchor: "d", to: "b"), ["b", "c", "d"])
        XCTAssertEqual(SidebarMultiSelect.range(order: order, anchor: "c", to: "c"), ["c"])
    }

    func testRangeWithoutUsableAnchorSelectsJustTheClick() {
        XCTAssertEqual(SidebarMultiSelect.range(order: order, anchor: nil, to: "d"), ["d"])
        XCTAssertEqual(SidebarMultiSelect.range(order: order, anchor: "gone", to: "d"), ["d"])
        XCTAssertEqual(SidebarMultiSelect.range(order: order, anchor: "a", to: "gone"), [])
    }

    func testMenuScope() {
        XCTAssertEqual(SidebarMultiSelect.menuScope(row: "a", selection: ["a", "b"]), .selection(2))
        // A row outside the selection keeps its own single-row menu.
        XCTAssertEqual(SidebarMultiSelect.menuScope(row: "z", selection: ["a", "b"]), .single)
        // A selection of one is not a multi-selection.
        XCTAssertEqual(SidebarMultiSelect.menuScope(row: "a", selection: ["a"]), .single)
        XCTAssertEqual(SidebarMultiSelect.menuScope(row: "a", selection: []), .single)
    }

    func testOrderedKeepsSidebarOrderAndDropsUnknown() {
        XCTAssertEqual(SidebarMultiSelect.ordered(["d", "a", "zz"], in: order), ["a", "d"])
    }

    func testRemoveCopy() {
        XCTAssertEqual(SidebarMultiSelect.removeTitle(count: 3), "Remove 3 projects from commandem…")
        XCTAssertEqual(SidebarMultiSelect.removeTitle(count: 1), "Remove 1 project from commandem…")
        let t = SidebarMultiSelect.removeConfirmTitle(names: ["a", "b"])
        XCTAssertEqual(t, "Remove 2 projects from commandem?")
        let body = SidebarMultiSelect.removeConfirmBody(names: ["a", "b"])
        XCTAssertTrue(body.contains("a\nb"))
        XCTAssertFalse(body.contains("\u{2014}"), "no em-dashes in user-facing strings")
        // A long list is capped so the alert stays on screen.
        let many = (0..<40).map { "p\($0)" }
        let capped = SidebarMultiSelect.removeConfirmBody(names: many)
        XCTAssertTrue(capped.contains("and 28 more"))
        XCTAssertFalse(capped.contains("p39"))
    }

    func testBulkRemoveRunsSequentiallyAndNamesFailures() async {
        var seen: [String] = []
        let summary = await BulkRemove.run(names: ["a", "b", "c"]) { name in
            seen.append(name)
            return name == "b" ? "no such project" : nil
        }
        XCTAssertEqual(seen, ["a", "b", "c"])
        XCTAssertEqual(summary.removed, ["a", "c"])
        XCTAssertEqual(summary.failed.map(\.name), ["b"])
        XCTAssertEqual(summary.message, "Removed 2 of 3. Failed: b (no such project)")
    }

    func testBulkRemoveAllSucceed() async {
        let summary = await BulkRemove.run(names: ["a", "b"]) { _ in nil }
        XCTAssertEqual(summary.message, "Removed 2 projects")
        let one = await BulkRemove.run(names: ["a"]) { _ in nil }
        XCTAssertEqual(one.message, "Removed a")
    }

    func testBulkRemoveAllFail() async {
        let summary = await BulkRemove.run(names: ["a", "b"]) { _ in "boom" }
        XCTAssertEqual(summary.message, "Remove failed for 2: a (boom), b (boom)")
    }
}
