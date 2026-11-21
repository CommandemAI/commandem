import XCTest
@testable import CommandemMenuBar

final class ProfileMenuUpdateAndPostureTests: XCTestCase {
    private func input() -> ProfileMenuInput {
        ProfileMenuInput(rows: [], now: Date(timeIntervalSince1970: 1_800_000_000), timeZone: TimeZone(identifier: "UTC")!)
    }

    func testUpdateRowLabelForZeroOneAndMany() {
        XCTAssertEqual(RelaunchProgress.menuTitle(midTurn: 0), "Update installed. Relaunch")
        XCTAssertEqual(RelaunchProgress.menuTitle(midTurn: 1), "Update installed. Relaunch (1 chat mid-turn)")
        XCTAssertEqual(RelaunchProgress.menuTitle(midTurn: 3), "Update installed. Relaunch (3 chats mid-turn)")
        XCTAssertEqual(RelaunchProgress.menuSpoken(midTurn: 3), "Update installed. Relaunch. 3 chats are mid-turn.")
        XCTAssertEqual(RelaunchProgress.menuSpoken(midTurn: 1), "Update installed. Relaunch. 1 chat is mid-turn.")
        XCTAssertEqual(ProfileMenuState.midTurnCount([true, false, true, true]), 3)
    }

    func testUpdateRowOnlyWhenAnUpdateIsPending() {
        var state = input()
        state.chatsMidTurn = 3
        XCTAssertFalse(ProfileMenuBuilder.rows(state).contains { $0.action == .relaunch },
                       "no update, no row, whatever the chat count")
        state.updatePending = true
        let row = ProfileMenuBuilder.rows(state).first { $0.action == .relaunch }
        XCTAssertEqual(row?.title, "Update installed. Relaunch (3 chats mid-turn)")
        XCTAssertEqual(row?.accessibilityLabel, "Update installed. Relaunch. 3 chats are mid-turn.")
    }

    func testPostureRowsAreValueRowsWithChoicesOneLevelDown() {
        var state = input()
        XCTAssertFalse(ProfileMenuBuilder.rows(state).contains { $0.title.hasPrefix("Privacy:") })
        state.privacy = ProfilePosture(current: "standard", options: [
            .init(id: "standard", label: "Standard"), .init(id: "incognito", label: "Incognito", enabled: false)])
        state.agentMode = ProfilePosture(current: "plan", options: [
            .init(id: "plan", label: "Plan"), .init(id: "default", label: "Ask each")])
        let rows = ProfileMenuBuilder.rows(state)
        let privacy = rows.first { $0.title == "Privacy: Standard" }
        XCTAssertEqual(privacy?.submenu.map(\.title), ["Standard", "Incognito", "", "Privacy Settings…"])
        XCTAssertEqual(privacy?.submenu.map(\.checked), [true, false, false, false])
        XCTAssertEqual(privacy?.submenu[1].enabled, false)
        XCTAssertEqual(privacy?.submenu[1].action, .setPrivacy("incognito"))
        XCTAssertNil(privacy?.action, "a value row opens its submenu; it does not act")
        let mode = rows.first { $0.title == "Agent mode for new chats: Plan" }
        XCTAssertEqual(mode?.submenu.map(\.action), [.setAgentMode("plan"), .setAgentMode("default")])
        let titles = rows.map(\.title)
        XCTAssertLessThan(titles.firstIndex(of: "Agent mode for new chats: Plan")!, titles.firstIndex(of: "Usage…")!)
    }

    func testPostureReadsAndWritesUseTheThrowawaySuite() async {
        let suite = "profile-posture-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: suite) }
        await MainActor.run {
            XCTAssertEqual(ProfileMenuState.agentModePosture().current, "default")
            defaults.set("plan", forKey: ChatModePrefs.defaultKey)
            XCTAssertEqual(ProfileMenuState.agentModePosture().currentLabel, "Plan")
            XCTAssertEqual(ProfileMenuState.privacyPosture().currentLabel, "Standard")
        }
    }
}
