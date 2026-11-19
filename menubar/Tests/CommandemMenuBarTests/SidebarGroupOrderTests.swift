import XCTest
@testable import CommandemMenuBar

@MainActor
final class SidebarGroupOrderTests: XCTestCase {
    private let fb = "Ungrouped"

    private func order(_ names: [String], stored: [String]) -> [String] {
        SidebarGroupOrder.ordered(names, name: { $0 }, stored: stored, fallback: fb)
    }

    func testNoStoredOrderIsAlphabeticalWithFallbackLast() {
        XCTAssertEqual(order(["Work", fb, "Games", "alpha"], stored: []),
                       ["alpha", "Games", "Work", fb])
    }

    func testListedNamesComeFirstInStoredOrder() {
        XCTAssertEqual(order(["Games", "Work", "Personal", fb], stored: ["Work", "Games"]),
                       ["Work", "Games", "Personal", fb])
    }

    func testNewGroupGoesAfterListedOnes() {
        XCTAssertEqual(order(["A", "B", "New"], stored: ["B", "A"]), ["B", "A", "New"])
    }

    func testFallbackStaysLastEvenIfStored() {
        XCTAssertEqual(order(["A", fb, "B"], stored: [fb, "B"]), ["B", "A", fb])
    }

    func testVanishedNameIsIgnoredAndDroppedFromNextWrite() {
        XCTAssertEqual(order(["A", "B"], stored: ["Gone", "B"]), ["B", "A"])
        let written = SidebarGroupOrder.moving("A", by: -1, displayed: ["B", "A"], fallback: fb)
        XCTAssertEqual(written, ["A", "B"], "the snapshot holds only existing names")
    }

    func testMovingByStepAndEdges() {
        XCTAssertEqual(SidebarGroupOrder.moving("B", by: -1, displayed: ["A", "B", "C", fb], fallback: fb),
                       ["B", "A", "C"])
        XCTAssertNil(SidebarGroupOrder.moving("A", by: -1, displayed: ["A", "B", fb], fallback: fb))
        XCTAssertNil(SidebarGroupOrder.moving("B", by: 1, displayed: ["A", "B", fb], fallback: fb),
                     "cannot move past the fallback section")
        XCTAssertNil(SidebarGroupOrder.moving(fb, by: -1, displayed: ["A", fb], fallback: fb))
    }

    func testReorderingBeforeTargetAndToEnd() {
        let d = ["A", "B", "C", fb]
        XCTAssertEqual(SidebarGroupOrder.reordering("C", before: "A", displayed: d, fallback: fb), ["C", "A", "B"])
        XCTAssertEqual(SidebarGroupOrder.reordering("A", before: fb, displayed: d, fallback: fb), ["B", "C", "A"])
        XCTAssertEqual(SidebarGroupOrder.reordering("A", before: nil, displayed: d, fallback: fb), ["B", "C", "A"])
        XCTAssertNil(SidebarGroupOrder.reordering("B", before: "B", displayed: d, fallback: fb))
        XCTAssertNil(SidebarGroupOrder.reordering(fb, before: "A", displayed: d, fallback: fb))
    }

    func testMoveWhileSearchHidesAGroupKeepsHiddenGroupInItsSlot() {
        // Full order A B C; search hides B, so only A and C are displayed.
        let existing = ["A", "B", "C"]
        let stored = ["A", "B", "C"]
        let written = SidebarGroupOrder.moving("C", by: -1, displayed: ["A", "C"], fallback: fb,
                                               existing: existing, stored: stored)
        XCTAssertEqual(written, ["C", "B", "A"], "B keeps the middle slot")
        // Clearing the search shows B in its original slot.
        XCTAssertEqual(order(existing, stored: written ?? []), ["C", "B", "A"])
        let dropped = SidebarGroupOrder.reordering("C", before: "A", displayed: ["A", "C"], fallback: fb,
                                                   existing: existing, stored: stored)
        XCTAssertEqual(dropped, ["C", "B", "A"])
    }

    func testHiddenGroupKeepsSlotWithPartialStoredOrderAndFallback() {
        let written = SidebarGroupOrder.moving("D", by: -1, displayed: ["A", "D", fb], fallback: fb,
                                               existing: ["A", "B", "C", "D", fb], stored: ["C"])
        // Full order is C A B D (C stored, rest alphabetical); visible A,D swap.
        XCTAssertEqual(written, ["C", "D", "B", "A"])
    }

    func testPayloadIsModeScoped() {
        let p = SidebarGroupOrder.payload(mode: .tags, name: "x:y")
        XCTAssertEqual(SidebarGroupOrder.name(fromPayload: p, mode: .tags), "x:y")
        XCTAssertNil(SidebarGroupOrder.name(fromPayload: p, mode: .groups))
        XCTAssertNil(SidebarGroupOrder.name(fromPayload: "plain text", mode: .tags))
    }

    func testStoredOrderSurvivesRelaunchAndModesAreIndependent() {
        let name = "commandem.tests.sidebar-group-order.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        defer { defaults.removePersistentDomain(forName: name) }

        let first = WindowPreferences(defaults: defaults, observe: false)
        XCTAssertEqual(first.sidebarGroupOrderRaw, "")
        first.sidebarGroupOrderRaw = SidebarGroupOrder.serialize(["Work", "Games"])

        let relaunched = WindowPreferences(defaults: defaults, observe: false)
        XCTAssertEqual(SidebarGroupOrder.parse(relaunched.sidebarGroupOrderRaw), ["Work", "Games"])
        XCTAssertEqual(relaunched.sidebarTagOrderRaw, "", "tags order is stored separately")
        XCTAssertEqual(defaults.string(forKey: "commandem.sidebarOrder.groups"), "Work\nGames")
    }

    func testRenderingDoesNotWritePreference() {
        let name = "commandem.tests.sidebar-group-order.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: name)!
        defaults.removePersistentDomain(forName: name)
        defer { defaults.removePersistentDomain(forName: name) }
        let prefs = WindowPreferences(defaults: defaults, observe: false)
        _ = order(["A", "B"], stored: SidebarGroupOrder.parse(prefs.sidebarGroupOrderRaw))
        XCTAssertNil(defaults.object(forKey: "commandem.sidebarOrder.groups"))
    }
}
