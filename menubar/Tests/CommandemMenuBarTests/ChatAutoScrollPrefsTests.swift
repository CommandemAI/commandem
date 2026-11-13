import XCTest
@testable import CommandemMenuBar

final class ChatAutoScrollPrefsTests: XCTestCase {
    func testAbsentAndUnknownModesPreserveDefault() throws {
        let name = "commandem.tests.autoscroll.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        defer { defaults.removePersistentDomain(forName: name) }
        XCTAssertEqual(ChatAutoScrollPrefs.mode(in: defaults), .atBottomOnly)
        defaults.set("future-mode", forKey: ChatAutoScrollPrefs.key)
        XCTAssertEqual(ChatAutoScrollPrefs.mode(in: defaults), .atBottomOnly)
        for mode in ChatAutoScrollMode.allCases {
            defaults.set(mode.rawValue, forKey: ChatAutoScrollPrefs.key)
            XCTAssertEqual(ChatAutoScrollPrefs.mode(in: defaults), mode)
        }
    }

    func testActivityPolicyHasBothPositiveAndNegativeControls() {
        XCTAssertTrue(ChatAutoScrollMode.always.followsActivity(wasAtBottom: false))
        XCTAssertTrue(ChatAutoScrollMode.always.followsActivity(wasAtBottom: true))
        XCTAssertFalse(ChatAutoScrollMode.atBottomOnly.followsActivity(wasAtBottom: false))
        XCTAssertTrue(ChatAutoScrollMode.atBottomOnly.followsActivity(wasAtBottom: true))
        XCTAssertFalse(ChatAutoScrollMode.never.followsActivity(wasAtBottom: false))
        XCTAssertFalse(ChatAutoScrollMode.never.followsActivity(wasAtBottom: true))
    }

    func testResetIncludesFollowingPreference() {
        XCTAssertTrue(SettingsWindowView.resettableKeys.contains(ChatAutoScrollPrefs.key))
    }
}
