import XCTest
@testable import CommandemMenuBar

final class ProfileMenuLimitRowTests: XCTestCase {
    private func titles(_ lanes: [FleetLanesAtLimit]) -> [ProfileMenuRow] {
        var state = ProfileMenuInput(rows: [], now: Date(timeIntervalSince1970: 1_800_000_000),
                                     timeZone: TimeZone(identifier: "UTC")!)
        state.lanesAtLimitStatus = "available"
        state.lanesAtLimit = lanes
        return ProfileMenuBuilder.rows(state).filter { $0.action == .openLimitedChats }
    }

    func testAbsentWhenNoChatSitsOnALimitedAccount() {
        XCTAssertTrue(titles([]).isEmpty)
        XCTAssertTrue(titles([FleetLanesAtLimit(provider: "codex", account: "work", tabs: 0)]).isEmpty)
    }

    func testOneAndMany() {
        XCTAssertEqual(titles([FleetLanesAtLimit(provider: "codex", account: "work", tabs: 1)]).map(\.title),
                       ["1 chat is on an account at its limit"])
        let many = titles([FleetLanesAtLimit(provider: "codex", account: "work", tabs: 2),
                           FleetLanesAtLimit(provider: "claude", account: "default", tabs: 3)])
        XCTAssertEqual(many.map(\.title), ["5 chats are on an account at its limit"])
        XCTAssertEqual(many.first?.accessibilityLabel, "5 chats are on an account at its limit.")
    }

    func testRowSitsUnderTheAccountRows() throws {
        var state = ProfileMenuInput(rows: [], now: Date(timeIntervalSince1970: 1_800_000_000),
                                     timeZone: TimeZone(identifier: "UTC")!)
        state.lanesAtLimitStatus = "available"
        state.lanesAtLimit = [FleetLanesAtLimit(provider: "codex", account: "work", tabs: 2)]
        let all = ProfileMenuBuilder.rows(state)
        let lastAccount = try XCTUnwrap(all.lastIndex { row in
            row.submenu.contains { item in
                if case .some(.setDefaultAccount(_, _)) = item.action { return true }
                return false
            }
        }, "The menu must contain account-selection rows")
        let limitedChats = try XCTUnwrap(all.firstIndex { $0.action == .openLimitedChats })
        XCTAssertEqual(limitedChats, lastAccount + 1)
    }

    /// Wired to the store: Go's lanes_at_limit reaches the menu input unchanged.
    func testStoreFeedsTheRow() async {
        let json = #"{"schema_version":1,"rows":[],"lanes_at_limit_status":"available","lanes_at_limit_coverage":"available","lanes_at_limit":[{"provider":"codex","account":"work","tabs":2}]}"#
        let store = await AccountUsageStore(fetch: { _, _ in
            CommandemExec.Result(ok: true, output: json, stderr: "", exitCode: 0)
        })
        await store.refresh()
        let suite = "profile-limit-" + UUID().uuidString
        let defaults = ScratchDefaults(suiteName: suite)!
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil; defaults.removePersistentDomain(forName: suite) }
        await MainActor.run {
            let rows = ProfileMenuBuilder.rows(ProfileMenuState.input(ownerName: "", store: store))
            XCTAssertTrue(rows.contains { $0.title == "2 chats are on an account at its limit" })
        }
    }
}
