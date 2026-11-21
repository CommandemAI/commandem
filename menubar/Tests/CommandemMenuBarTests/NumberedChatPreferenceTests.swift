import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class NumberedChatPreferenceTests: XCTestCase {
    func testNumberedTabRecoversSavedSelectionsWithoutOverridingExplicitMode() throws {
        let suite = "commandem.numbered-chat-preferences." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        let previousNames = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        TranscriptDoc.knownProjectNames = ["Fixture"]
        defer {
            TestPrefsOverride.active = previous
            TranscriptDoc.knownProjectNames = previousNames
            defaults.removePersistentDomain(forName: suite)
        }

        let tab = ChatRegistry.chatTabKey(paneKey: "Fixture", tab: 13)
        let mode = "commandem.chatMode.\(tab).antigravity"
        let oldMode = "commandem.chatMode.Fixturetab:13.antigravity"
        defaults.set("bypassPermissions", forKey: oldMode)
        defaults.set("plan", forKey: mode)
        XCTAssertEqual(ChatModePrefs.mode(for: tab, agent: "antigravity"), "plan")
        defaults.set("default", forKey: mode)
        XCTAssertEqual(ChatModePrefs.mode(for: tab, agent: "antigravity"), "bypassPermissions")
        XCTAssertEqual(defaults.string(forKey: mode), "bypassPermissions")

        defaults.set("fixture-model", forKey: "commandem.chatModel.codex.Fixturetab:13")
        defaults.set("high", forKey: "commandem.chatEffort.codex.Fixturetab:13")
        defaults.set("fixture-account", forKey: "commandem.agentAccount.codex.project.Fixturetab:13")
        XCTAssertEqual(ChatModelPrefs.model(for: "Fixture", agent: "codex", preferenceKey: tab), "fixture-model")
        XCTAssertEqual(ChatEffortPrefs.effort(for: "Fixture", agent: "codex", preferenceKey: tab), "high")
        XCTAssertEqual(AgentAccountPrefs.account(agent: "codex", for: "Fixture", preferenceKey: tab), "fixture-account")

        ChatModePrefs.setMode("default", for: tab, agent: "antigravity")
        XCTAssertEqual(ChatModePrefs.mode(for: tab, agent: "antigravity"), "default")

        TranscriptDoc.knownProjectNames.insert("Fixturetab:13")
        defaults.set("bypassPermissions", forKey: oldMode)
        XCTAssertEqual(ChatModePrefs.mode(for: tab, agent: "antigravity"), "default")
        ChatModePrefs.setMode("plan", for: tab, agent: "antigravity")
        XCTAssertEqual(ChatModePrefs.mode(for: "Fixturetab:13", agent: "antigravity"), "bypassPermissions")
    }
}
