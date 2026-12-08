import AppKit
import XCTest
@testable import CommandemMenuBar

// Mission m-b270daa6, "the Relaunch prompt froze" (hang sample 2026-12-08T02-07-37Z):
// the main thread was flooded by chat output and the relaunch alert never answered.
// The fixes below remove per-message work and stop using an app-modal alert when a
// window can host a sheet.

/// A defaults suite that counts writes, so a test can tell a skipped write from a
/// repeated one. Throwaway: never the real preferences.
private final class CountingDefaults: UserDefaults {
    var writes = 0
    override func set(_ value: Any?, forKey defaultName: String) {
        writes += 1
        super.set(value, forKey: defaultName)
    }
}

@MainActor
final class LiveChatSessionOwnershipPruneTests: XCTestCase {
    private func identity(_ n: Int) -> LiveChatSessionIdentity {
        LiveChatSessionIdentity(provider: "claude", account: "default", session: "session-\(n)")!
    }

    // The dictionary was rebuilt on every reserve; it must be rebuilt only when
    // an owner is gone.
    func testReserveDoesNotRebuildWhileEveryOwnerIsAlive() {
        let ownership = LiveChatSessionOwnership()
        let chats = (0..<40).map { _ in CommandemChat() }
        for (i, chat) in chats.enumerated() {
            XCTAssertNil(ownership.reserve(identity(i), for: chat))
        }
        for (i, chat) in chats.enumerated() { XCTAssertNil(ownership.reserve(identity(i), for: chat)) }
        XCTAssertEqual(ownership.pruneCount, 0, "no owner is gone, so nothing should have been pruned")
        withExtendedLifetime(chats) {}
    }

    func testReservePrunesOnceWhenAnOwnerIsGone() {
        let ownership = LiveChatSessionOwnership()
        let keeper = CommandemChat()
        XCTAssertNil(ownership.reserve(identity(0), for: keeper))
        var gone: CommandemChat? = CommandemChat()
        XCTAssertNil(ownership.reserve(identity(1), for: gone!))
        gone = nil // its weak entry is now dead
        XCTAssertNil(ownership.owner(of: identity(1)))
        XCTAssertNil(ownership.reserve(identity(2), for: keeper))
        XCTAssertEqual(ownership.pruneCount, 1, "a gone owner is pruned exactly once")
        XCTAssertNil(ownership.reserve(identity(3), for: keeper))
        XCTAssertEqual(ownership.pruneCount, 1, "and not again once it is gone")
        XCTAssertTrue(ownership.owner(of: identity(0)) === keeper)
    }

    func testCompetingOwnerAndReleaseKeepTheirMeaning() {
        let ownership = LiveChatSessionOwnership()
        let a = CommandemChat(), b = CommandemChat()
        XCTAssertNil(ownership.reserve(identity(7), for: a))
        XCTAssertTrue(ownership.reserve(identity(7), for: b) === a, "the second chat is told who owns it")
        ownership.release(identity(7), for: b)
        XCTAssertTrue(ownership.owner(of: identity(7)) === a, "a non-owner cannot release")
        ownership.release(identity(7), for: a)
        XCTAssertNil(ownership.owner(of: identity(7)))
    }
}

final class ChatLiveSessionPrefsWriteTests: XCTestCase {
    private var defaults: CountingDefaults!
    private var previous: UserDefaults?
    private let suite = "commandem.test.chatlivesession.\(UUID().uuidString)"

    override func setUp() {
        super.setUp()
        defaults = CountingDefaults(suiteName: suite)!
        previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = previous
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    // Recording the same session id on every streamed message is a preference
    // write per message; only a changed id is a write.
    func testSettingTheSameSessionAgainDoesNotWrite() {
        ChatLiveSessionPrefs.set("s-1", for: "P", agent: "claude", preferenceKey: "tab")
        XCTAssertEqual(defaults.writes, 1)
        for _ in 0..<50 { ChatLiveSessionPrefs.set("s-1", for: "P", agent: "claude", preferenceKey: "tab") }
        XCTAssertEqual(defaults.writes, 1, "an unchanged id must not be rewritten")
        ChatLiveSessionPrefs.set("s-2", for: "P", agent: "claude", preferenceKey: "tab")
        XCTAssertEqual(defaults.writes, 2, "a changed id is written")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: "P", agent: "claude", preferenceKey: "tab"), "s-2")
    }

    func testClearThenSetWritesAgain() {
        ChatLiveSessionPrefs.set("s-1", for: "P", agent: "claude", preferenceKey: "tab")
        ChatLiveSessionPrefs.clear(for: "P", agent: "claude", preferenceKey: "tab")
        ChatLiveSessionPrefs.set("s-1", for: "P", agent: "claude", preferenceKey: "tab")
        XCTAssertEqual(ChatLiveSessionPrefs.id(for: "P", agent: "claude", preferenceKey: "tab"), "s-1")
        XCTAssertGreaterThanOrEqual(defaults.writes, 2)
    }
}

@MainActor
final class RelaunchSheetOwnerTests: XCTestCase {
    private func window() -> NSWindow {
        NSWindow(contentRect: NSRect(x: 0, y: 0, width: 200, height: 100), styleMask: [.titled],
                 backing: .buffered, defer: true)
    }

    // The hang: with no key or main window (the app was not frontmost) the
    // confirm fell back to an app-modal runModal. Any other usable window hosts
    // a sheet instead.
    func testFallsBackToAnotherUsableWindowWhenNoneIsKeyOrMain() {
        let host = window(), alert = window()
        let owner = AppUpdateWatch.relaunchSheetOwner(parent: nil, key: nil, main: nil,
                                                     others: [alert, host], excluding: [alert], isUsable: { _ in true })
        XCTAssertTrue(owner === host, "a usable app window must host the sheet")
    }

    func testPreferenceOrderParentKeyMainOthers() {
        let parent = window(), key = window(), main = window(), other = window()
        XCTAssertTrue(AppUpdateWatch.relaunchSheetOwner(parent: parent, key: key, main: main, others: [other],
                                                       excluding: [], isUsable: { _ in true }) === parent)
        XCTAssertTrue(AppUpdateWatch.relaunchSheetOwner(parent: nil, key: key, main: main, others: [other],
                                                       excluding: [], isUsable: { _ in true }) === key)
        XCTAssertTrue(AppUpdateWatch.relaunchSheetOwner(parent: nil, key: nil, main: main, others: [other],
                                                       excluding: [], isUsable: { _ in true }) === main)
    }

    func testExcludedAndUnusableWindowsNeverHostTheSheet() {
        let alert = window(), hidden = window()
        XCTAssertNil(AppUpdateWatch.relaunchSheetOwner(parent: nil, key: alert, main: nil, others: [alert, hidden],
                                                      excluding: [alert], isUsable: { $0 !== hidden }),
                     "the alert's own window and an unusable one are not hosts; with none left the modal fallback applies")
    }
}
