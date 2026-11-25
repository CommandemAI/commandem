import XCTest
@testable import CommandemMenuBar

/// A Loadout picked during a running turn is staged, never refused and never
/// applied mid-turn (applying restarts the chat and abandons the reply).
final class LoadoutWhileBusyTests: XCTestCase {
    private func loadout(_ id: String, agent: String = "claude", privacy: PrivacyMode = .standard) -> WorkMode {
        var w = WorkMode(id: id, name: "Mode \(id)", agent: agent)
        w.privacyMode = privacy
        return w
    }

    func testMenuItemsAreEnabledWhileBusyAndShowStagedState() {
        let a = loadout("a"), b = loadout("b", agent: "codex")
        let items = ChatPaneView.loadoutMenuItems(
            workModes: [a, b], currentID: "a", pendingID: "b") { _ in }
        XCTAssertTrue(items.allSatisfy { !$0.disabled })
        XCTAssertFalse(items[0].checked)
        XCTAssertTrue(items[1].checked, "the staged Loadout carries the check")
        XCTAssertTrue(items[1].title.hasSuffix("(next message)"))
        XCTAssertFalse(items[0].title.contains("(next message)"))
    }

    func testMenuDetailNamesAgentModelAndMode() {
        let detail = loadout("a", agent: "codex").menuDetail()
        XCTAssertTrue(detail.contains(ChatAgentPrefs.label("codex")), detail)
        XCTAssertEqual(detail.components(separatedBy: " · ").count, 3, detail)
    }

    func testBusyPickStagesAndDoesNotApplyUntilTurnEnds() {
        var s = LoadoutStaging()
        let b = loadout("b", agent: "codex")
        XCTAssertEqual(s.pick(b, currentID: "a", busy: true, key: "k"), .staged)
        XCTAssertEqual(s.pendingID, "b")
        XCTAssertNil(s.settle(busy: true, key: "k"), "no apply while the turn runs")
        XCTAssertEqual(s.pendingID, "b", "still staged")
        XCTAssertEqual(s.settle(busy: false, key: "k"), "b")
        XCTAssertNil(s.pendingID)
        XCTAssertNil(s.settle(busy: false, key: "k"), "applies exactly once")
    }

    func testIdlePickAppliesImmediately() {
        var s = LoadoutStaging()
        XCTAssertEqual(s.pick(loadout("b"), currentID: "a", busy: false, key: "k"), .applyNow)
        XCTAssertNil(s.pendingID)
    }

    func testAgentAndPrivacyChangeStayStagedWhileBusy() {
        // Agent change and a switch to/from ephemeral privacy are the two
        // transitions that restart the chat or end its recovery lifetime; both
        // live only inside the apply step, which a busy pick never reaches.
        var s = LoadoutStaging()
        let priv = loadout("p", agent: "codex", privacy: .incognito)
        XCTAssertEqual(s.pick(priv, currentID: "a", busy: true, key: "k"), .staged)
        for _ in 0..<3 { XCTAssertNil(s.settle(busy: true, key: "k")) }
        XCTAssertEqual(s.settle(busy: false, key: "k"), "p")
    }

    func testStagedLoadoutIsDroppedWhenPaneMovedToAnotherConversation() {
        var s = LoadoutStaging()
        _ = s.pick(loadout("b"), currentID: "a", busy: true, key: "k1")
        XCTAssertNil(s.settle(busy: false, key: "k2"))
        XCTAssertNil(s.pendingID)
    }

    func testRepickingActiveLoadoutCancelsStagedOne() {
        var s = LoadoutStaging()
        _ = s.pick(loadout("b"), currentID: "a", busy: true, key: "k")
        XCTAssertEqual(s.pick(loadout("a"), currentID: "a", busy: true, key: "k"), .unchanged)
        XCTAssertNil(s.pendingID)
    }

    func testGlobalWorkerLoadoutIsRefusedNotStaged() {
        var s = LoadoutStaging()
        var w = loadout("g")
        w.applicationPolicy = .routingOnly
        if !w.supportsPaneApplication {
            XCTAssertEqual(s.pick(w, currentID: "a", busy: true, key: "k"), .refused)
            XCTAssertNil(s.pendingID)
        }
    }
}
