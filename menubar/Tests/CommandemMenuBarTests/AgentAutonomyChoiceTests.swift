import XCTest
@testable import CommandemMenuBar

final class AgentAutonomyChoiceTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!
    override func setUp() {
        super.setUp()
        suite = "autonomy-choice-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)
    }
    override func tearDown() {
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    func testClaudeMappingsUseExistingPreferenceValues() {
        XCTAssertEqual(AgentAutonomyChoice.askRiskyOnly.mapping(for: "claude"),
                       .init(mode: "bypassPermissions", autonomy: "guarded"))
        XCTAssertEqual(AgentAutonomyChoice.fullAccess.mapping(for: "claude"),
                       .init(mode: "bypassPermissions", autonomy: "full"))
        XCTAssertEqual(AgentAutonomyChoice.askForEverything.mapping(for: "claude"),
                       .init(mode: "default", autonomy: nil))
    }

    func testEveryMappedModeIsOfferedByThatAgent() {
        for agent in ["claude", "codex", "gemini", "local", "antigravity", "grok"] {
            for choice in AgentAutonomyChoice.allCases {
                guard let m = choice.mapping(for: agent) else { continue }
                XCTAssertTrue(ChatModePrefs.modes(for: agent).contains(m.mode), "\(choice) for \(agent)")
            }
        }
    }

    func testAgentsWithoutAnExactEquivalentGetNoMapping() {
        // Antigravity "bypass" is vendor-wide skip-permissions, never a guarded tier.
        XCTAssertNil(AgentAutonomyChoice.askRiskyOnly.mapping(for: "antigravity"))
        XCTAssertNotNil(AgentAutonomyChoice.fullAccess.mapping(for: "antigravity"))
        // Grok Build has one posture.
        XCTAssertNil(AgentAutonomyChoice.askRiskyOnly.mapping(for: "grok"))
        XCTAssertNil(AgentAutonomyChoice.fullAccess.mapping(for: "grok"))
    }

    func testCurrentChoiceIsDerivedFromStoredValues() {
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "bypassPermissions", autonomy: "guarded"), .askRiskyOnly)
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "bypassPermissions", autonomy: "full"), .fullAccess)
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "default", autonomy: "standard"), .askForEverything)
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "default", autonomy: "guarded"), .askForEverything)
        XCTAssertNil(AgentAutonomyChoice.current(mode: "acceptEdits", autonomy: "guarded"))
        XCTAssertNil(AgentAutonomyChoice.current(mode: "bypassPermissions", autonomy: "guarded-web"))
    }

    func testUnsetPreferencesAreTheShippedDefaultAskRiskyOnly() {
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil }
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "claude", defaults: defaults), .askRiskyOnly)
    }

    func testApplyWritesExactlyTheMappedKeysOnce() {
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil }
        XCTAssertTrue(AgentAutonomyChoice.fullAccess.apply(agent: "claude", to: defaults))
        XCTAssertEqual(defaults.string(forKey: ChatModePrefs.defaultKey), "bypassPermissions")
        XCTAssertEqual(defaults.string(forKey: "commandem.chatAutonomy"), "full")
        XCTAssertEqual(Set(defaults.dictionaryRepresentation().keys.filter { $0.hasPrefix("commandem.") }),
                       [ChatModePrefs.defaultKey, "commandem.chatAutonomy"])
        // Ask for everything leaves the shared autonomy tier alone.
        XCTAssertTrue(AgentAutonomyChoice.askForEverything.apply(agent: "claude", to: defaults))
        XCTAssertEqual(defaults.string(forKey: ChatModePrefs.defaultKey), "default")
        XCTAssertEqual(defaults.string(forKey: "commandem.chatAutonomy"), "full")
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "claude", defaults: defaults), .askForEverything)
    }

    func testOtherAgentsWriteTheirOwnModeKey() {
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil }
        XCTAssertTrue(AgentAutonomyChoice.askForEverything.apply(agent: "codex", to: defaults))
        XCTAssertEqual(defaults.string(forKey: ChatModePrefs.defaultKey + ".codex"), "default")
        XCTAssertNil(defaults.string(forKey: ChatModePrefs.defaultKey))
    }

    func testApplyRefusesWhenThereIsNoExactMapping() {
        XCTAssertFalse(AgentAutonomyChoice.askRiskyOnly.apply(agent: "antigravity", to: defaults))
        XCTAssertTrue(defaults.dictionaryRepresentation().keys.filter { $0.hasPrefix("commandem.") }.isEmpty)
    }

    func testCopyHasNoEmDashAndNamesTheThreeChoices() {
        XCTAssertEqual(AgentAutonomyChoice.allCases.map(\.title),
                       ["Ask only for risky actions", "Full access", "Ask for everything"])
        for c in AgentAutonomyChoice.allCases {
            XCTAssertFalse((c.title + c.detail).contains("\u{2014}"))
        }
    }

    func testUnsetAutonomyReadsAsGuardedLikeChatCore() {
        XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), "guarded")
        defaults.set("full", forKey: ChatAutonomyPrefs.key)
        XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), "full")
    }

    func testSettingsPickerDoesNotDefaultAutonomyToStandard() throws {
        let file = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/SettingsWindow.swift")
        let text = try String(contentsOf: file, encoding: .utf8)
        XCTAssertFalse(text.contains(#"@AppStorage("commandem.chatAutonomy") private var chatAutonomy = "standard""#),
                       "Settings must read an unset tier as guarded, as chat core does")
    }

    func testUnavailableChoicesSayWhatTheAgentDoesInstead() {
        for agent in ["claude", "codex", "gemini", "local", "antigravity", "grok"] {
            for choice in AgentAutonomyChoice.allCases {
                let note = choice.unavailableNote(for: agent)
                XCTAssertEqual(note == nil, choice.mapping(for: agent) != nil, "\(choice) for \(agent)")
                if let note { XCTAssertFalse(note.contains("\u{2014}"), note); XCTAssertFalse(note.isEmpty) }
            }
        }
    }
}
