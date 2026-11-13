import XCTest
@testable import CommandemMenuBar

/// The @ list's role chip must come from the same per-tab Role setting that is
/// exported to the tab's chat process (COMMANDEM_CHAT_ROLE), via the shared
/// directory's provider. A fresh directory (tests, other callers) has none.
final class MentionRoleWiringTests: XCTestCase {
    private var defaults: UserDefaults!
    private let suite = "MentionRoleWiringTests"

    override func setUp() {
        super.setUp()
        defaults = ScratchDefaults(suiteName: suite)
        defaults.removePersistentDomain(forName: suite)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    func testSharedDirectoryReadsTheTabRoleSetting() {
        let ns = "Harbor\u{1}tab:2"
        guard let provider = MentionDirectory.shared.roleProvider else {
            return XCTFail("shared directory must have a role provider")
        }
        XCTAssertNil(provider(ns), "no role set yet")
        ChatTabRolePrefs.setRole("developer", project: "Harbor", preferenceKey: ns)
        XCTAssertEqual(provider(ns), .developer)
        ChatTabRolePrefs.setRole(nil, project: "Harbor", preferenceKey: ns)
        XCTAssertNil(provider(ns), "clearing the role clears the chip")
    }

    func testFreshDirectoryHasNoProvider() {
        XCTAssertNil(MentionDirectory().roleProvider)
    }
}
