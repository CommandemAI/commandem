import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatLimitResumeTabMenuTests: XCTestCase {
    private func withDefaults(_ body: (UserDefaults) throws -> Void) throws {
        let name = "commandem-limit-menu-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: name))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: name)
        }
        try body(defaults)
    }

    func testMenuCanOptOutAndReenableExactTabWithoutChangingAnotherTab() throws {
        try withDefaults { _ in
            let chat = CommandemChat()
            chat.registryPreferenceKey = "Fixture\u{1}secondary\u{1}tab-2"
            let other = "Fixture\u{1}tab-2"
            let first = ChatLimitResumeTabMenu.item(chat: chat)
            XCTAssertTrue(first.checked)
            XCTAssertFalse(first.disabled)
            try XCTUnwrap(first.action)()
            XCTAssertFalse(ChatLimitResumePrefs.enabled(for: chat.registryPreferenceKey))
            XCTAssertTrue(ChatLimitResumePrefs.enabled(for: other))
            let second = ChatLimitResumeTabMenu.item(chat: chat)
            XCTAssertFalse(second.checked)
            try XCTUnwrap(second.action)()
            XCTAssertTrue(ChatLimitResumePrefs.enabled(for: chat.registryPreferenceKey))
            XCTAssertNil(chat.limitResumeController, "changing preference never stages or starts a continuation")
        }
    }

    func testGlobalOffAndStaleMenuCannotEnableAnAutomaticTurn() throws {
        try withDefaults { defaults in
            let chat = CommandemChat()
            chat.registryPreferenceKey = "Fixture\u{1}tab-1"
            let stale = ChatLimitResumeTabMenu.item(chat: chat)
            defaults.set(false, forKey: ChatLimitResumePrefs.defaultKey)
            let before = defaults.dictionaryRepresentation()
            try XCTUnwrap(stale.action)()
            XCTAssertEqual(defaults.dictionaryRepresentation() as NSDictionary, before as NSDictionary)
            let current = ChatLimitResumeTabMenu.item(chat: chat)
            XCTAssertTrue(current.disabled)
            XCTAssertFalse(current.checked)
            XCTAssertNil(chat.limitResumeController)
        }
    }

    func testUnboundChatMenuRefusesEvenDirectAction() throws {
        try withDefaults { defaults in
            let chat = CommandemChat()
            let before = defaults.dictionaryRepresentation()
            let item = ChatLimitResumeTabMenu.item(chat: chat)
            XCTAssertTrue(item.disabled)
            try XCTUnwrap(item.action)()
            XCTAssertEqual(defaults.dictionaryRepresentation() as NSDictionary, before as NSDictionary)
        }
    }
}
