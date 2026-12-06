import XCTest
@testable import CommandemMenuBar

/// Beta policy (owner, Dec 5; sandbox probe 2026-12-06 not all PASS):
/// Antigravity Full access is off, Accept edits is the default, and a stored
/// Full falls back to Accept edits instead of failing every turn.
final class AntigravityFullOffTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    override func setUp() {
        super.setUp()
        suite = "agy-full-off-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)
        TestPrefsOverride.active = defaults
    }
    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    func testDefaultIsAcceptEdits() {
        XCTAssertEqual(ChatModePrefs.globalMode(for: "antigravity"), "acceptEdits")
        XCTAssertEqual(ChatModePrefs.mode(for: "proj", agent: "antigravity"), "acceptEdits")
    }

    func testStoredFullFallsBackToAcceptEdits() {
        ChatModePrefs.setGlobalMode("bypassPermissions", for: "antigravity")
        XCTAssertEqual(ChatModePrefs.globalMode(for: "antigravity"), "acceptEdits")
        ChatModePrefs.setMode("bypassPermissions", for: "proj", agent: "antigravity")
        XCTAssertEqual(ChatModePrefs.mode(for: "proj", agent: "antigravity"), "acceptEdits")
    }

    func testOtherModesAndEnginesUnchanged() {
        ChatModePrefs.setMode("plan", for: "proj", agent: "antigravity")
        XCTAssertEqual(ChatModePrefs.mode(for: "proj", agent: "antigravity"), "plan")
        ChatModePrefs.setMode("default", for: "proj2", agent: "antigravity")
        XCTAssertEqual(ChatModePrefs.mode(for: "proj2", agent: "antigravity"), "default")
        ChatModePrefs.setMode("bypassPermissions", for: "proj", agent: "codex")
        XCTAssertEqual(ChatModePrefs.mode(for: "proj", agent: "codex"), "bypassPermissions")
    }

    func testPickerShowsFullUnavailableWithReason() {
        let reason = ChatModePrefs.unavailableReason(for: "bypassPermissions", agent: "antigravity")
        XCTAssertEqual(reason, ChatModePrefs.antigravityFullAccessOffReason)
        XCTAssertNil(ChatModePrefs.unavailableReason(for: "acceptEdits", agent: "antigravity"))
    }
}
