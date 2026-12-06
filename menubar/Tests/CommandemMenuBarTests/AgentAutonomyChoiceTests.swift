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
        // Grok Build and Muse: Full or ask-everything, never guarded bypass.
        for agent in ["grok", "muse"] {
            XCTAssertNil(AgentAutonomyChoice.askRiskyOnly.mapping(for: agent), agent)
            XCTAssertEqual(AgentAutonomyChoice.fullAccess.mapping(for: agent),
                           .init(mode: "bypassPermissions", autonomy: "full"), agent)
        }
    }

    func testCurrentChoiceIsDerivedFromStoredValues() {
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "bypassPermissions", autonomy: "guarded"), .askRiskyOnly)
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "bypassPermissions", autonomy: "full"), .fullAccess)
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "default", autonomy: "standard"), .askForEverything)
        XCTAssertEqual(AgentAutonomyChoice.current(mode: "default", autonomy: "guarded"), .askForEverything)
        XCTAssertNil(AgentAutonomyChoice.current(mode: "acceptEdits", autonomy: "guarded"))
        XCTAssertNil(AgentAutonomyChoice.current(mode: "bypassPermissions", autonomy: "guarded-web"))
    }

    func testUnsetPreferencesAreTheShippedDefaultFullAccess() {
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil }
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "claude", defaults: defaults), .fullAccess)
        XCTAssertTrue(AgentAutonomyChoice.askRiskyOnly.apply(agent: "claude", to: defaults))
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "claude", defaults: defaults), .askRiskyOnly)
    }

    func testApplyWritesExactlyTheMappedKeysOnce() {
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil }
        XCTAssertTrue(AgentAutonomyChoice.fullAccess.apply(agent: "claude", to: defaults))
        XCTAssertEqual(defaults.string(forKey: ChatModePrefs.defaultKey), "bypassPermissions")
        XCTAssertEqual(defaults.string(forKey: ChatAutonomyPrefs.key(for: "claude")), "full")
        XCTAssertEqual(Set(defaults.dictionaryRepresentation().keys.filter { $0.hasPrefix("commandem.") }),
                       [ChatModePrefs.defaultKey, ChatAutonomyPrefs.key(for: "claude")])
        XCTAssertNil(defaults.string(forKey: ChatAutonomyPrefs.key), "the shared tier is never rewritten by a pick")
        // Ask for everything leaves the agent's tier alone.
        XCTAssertTrue(AgentAutonomyChoice.askForEverything.apply(agent: "claude", to: defaults))
        XCTAssertEqual(defaults.string(forKey: ChatModePrefs.defaultKey), "default")
        XCTAssertEqual(defaults.string(forKey: ChatAutonomyPrefs.key(for: "claude")), "full")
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
        XCTAssertEqual(AgentAutonomyChoice.fullAccess.title, ChatModeDisplayLabel.fullAuto.rawValue)
        XCTAssertEqual(AgentAutonomyChoice.allCases.map(\.title),
                       ["Ask only for risky actions", ChatModeDisplayLabel.fullAuto.rawValue, "Ask for everything"])
        for c in AgentAutonomyChoice.allCases {
            XCTAssertFalse((c.title + c.detail).contains("\u{2014}"))
        }
    }

    func testUnsetAutonomyReadsAsFullLikeChatCore() {
        XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), "full")
        defaults.set("guarded", forKey: ChatAutonomyPrefs.key)
        XCTAssertEqual(ChatAutonomyPrefs.effective(defaults), "guarded")
    }

    @MainActor func testExplicitStoredTierWinsOverTheFullDefault() {
        for tier in ["standard", "guarded", "guarded-web"] {
            defaults.set(tier, forKey: ChatAutonomyPrefs.key)
            XCTAssertEqual(ChatAutonomyPrefs.effective(agent: "claude", defaults: defaults), tier)
            XCTAssertEqual(CommandemChat.launchAutonomy(agent: "claude", defaults: defaults), tier)
        }
        defaults.removeObject(forKey: ChatAutonomyPrefs.key)
        defaults.set("guarded", forKey: ChatAutonomyPrefs.key(for: "codex"))
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "codex", defaults: defaults), "guarded")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "claude", defaults: defaults), "full")
    }

    func testSetupPreselectsFullAccessForNewInstalls() {
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "claude", defaults: defaults), .fullAccess)
        XCTAssertEqual(AgentAutonomyChoice.recommended, .fullAccess)
        XCTAssertEqual(AgentAutonomyChoice.allCases.filter { $0.isRecommended }, [.fullAccess])
    }

    /// Sources that may name the shared tier key directly: the helper itself, the TOML mirror, the
    /// preset writer and the Settings reset/picker. Every other read goes through ChatAutonomyPrefs.
    private static let sharedTierKeyAllowed: Set<String> = [
        "AgentAutonomyChoice.swift", "PrefsSync.swift", "WorkModes.swift", "SettingsWindow.swift",
    ]

    func testNoSourceReadsTheSharedTierDirectlyOrDefaultsItToStandard() throws {
        let sources = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar")
        let files = try FileManager.default.contentsOfDirectory(at: sources, includingPropertiesForKeys: nil)
            .filter { $0.pathExtension == "swift" }
        XCTAssertGreaterThan(files.count, 200, "the scan must find the sources")
        let standardDefault = try NSRegularExpression(
            pattern: #"@AppStorage\((ChatAutonomyPrefs\.key|"commandem\.chatAutonomy")\)[^\n=]*=\s*"standard""#)
        var offenders: [String] = []
        for file in files {
            let text = try String(contentsOf: file, encoding: .utf8)
            let name = file.lastPathComponent
            let whole = NSRange(text.startIndex..., in: text)
            if standardDefault.firstMatch(in: text, range: whole) != nil { offenders.append(name + ": defaults the tier to standard") }
            if !Self.sharedTierKeyAllowed.contains(name),
               text.contains(#"forKey: "commandem.chatAutonomy")"#) || text.contains("forKey: ChatAutonomyPrefs.key)") {
                offenders.append(name + ": reads the shared tier instead of ChatAutonomyPrefs.effective(agent:)")
            }
        }
        XCTAssertEqual(offenders.sorted(), [], "unset must read as guarded and a read must honor the per-agent tier")
        // The guard can fail: a synthetic offender is flagged by the same patterns.
        let bad = #"@AppStorage("commandem.chatAutonomy") var tier = "standard""#
        XCTAssertNotNil(standardDefault.firstMatch(in: bad, range: NSRange(bad.startIndex..., in: bad)))
    }

    func testCodexFullAccessDoesNotLiftClaudeOrOtherAgents() {
        XCTAssertTrue(AgentAutonomyChoice.fullAccess.apply(agent: "codex", to: defaults))
        XCTAssertEqual(ChatAutonomyPrefs.effective(agent: "codex", defaults: defaults), "full")
        for other in ["claude", "gemini", "local"] {
            XCTAssertEqual(ChatAutonomyPrefs.effective(agent: other, defaults: defaults), "full", other)
        }
        // The shared tier remains the fallback for an agent with no tier of its own.
        defaults.set("guarded-web", forKey: ChatAutonomyPrefs.key)
        XCTAssertEqual(ChatAutonomyPrefs.effective(agent: "claude", defaults: defaults), "guarded-web")
        XCTAssertEqual(ChatAutonomyPrefs.effective(agent: "codex", defaults: defaults), "full")
    }

    func testCurrentChoiceReadsThePerAgentTier() {
        XCTAssertTrue(AgentAutonomyChoice.fullAccess.apply(agent: "codex", to: defaults))
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "codex", defaults: defaults), .fullAccess)
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "claude", defaults: defaults), .fullAccess)
        XCTAssertTrue(AgentAutonomyChoice.askRiskyOnly.apply(agent: "claude", to: defaults))
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "claude", defaults: defaults), .askRiskyOnly)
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

    /// What the app puts in COMMANDEM_CHAT_AUTONOMY for a launched chat. Go honors that env before its
    /// settings.toml seed (setIfUnset), so the per-agent value must be what is passed, never the shared one.
    @MainActor func testLaunchEnvTierIsThePerAgentEffectiveTier() {
        XCTAssertTrue(AgentAutonomyChoice.fullAccess.apply(agent: "codex", to: defaults))
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "codex", defaults: defaults), "full")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "claude", defaults: defaults), "full")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "gemini", defaults: defaults), "full")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "", defaults: defaults), "full")
        // A mirrored shared tier (settings.toml) applies to agents with no tier of their own, never to Codex.
        defaults.set("standard", forKey: ChatAutonomyPrefs.key)
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "claude", defaults: defaults), "standard")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "codex", defaults: defaults), "full")
        // Agents that never honored a tier still get none.
        XCTAssertNil(CommandemChat.launchAutonomy(agent: "antigravity", defaults: defaults))
        // Grok and Muse honor the tier like Claude: here the mirrored shared "standard".
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "grok", defaults: defaults), "standard")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "muse", defaults: defaults), "standard")
        XCTAssertEqual(CommandemChat.launchAutonomy(agent: "grok", configured: nil), "full")
    }

    func testAntigravityUnsetModeIsFullAccessAndStoredChoiceWins() {
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = nil }
        XCTAssertEqual(AgentAutonomyChoice.storedMode(agent: "antigravity", defaults: defaults), "bypassPermissions")
        XCTAssertEqual(ChatModePrefs.globalMode(for: "antigravity"), "bypassPermissions")
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "antigravity", defaults: defaults), .fullAccess)
        ChatModePrefs.setGlobalMode("default", for: "antigravity")
        XCTAssertEqual(AgentAutonomyChoice.storedMode(agent: "antigravity", defaults: defaults), "default")
        XCTAssertEqual(ChatModePrefs.globalMode(for: "antigravity"), "default")
        XCTAssertEqual(AgentAutonomyChoice.current(agent: "antigravity", defaults: defaults), .askForEverything)
    }
}
