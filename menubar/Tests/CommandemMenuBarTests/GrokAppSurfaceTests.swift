import XCTest
@testable import CommandemMenuBar

/// Grok Build as a chat agent in the app: model picker from what the CLI
/// reports (honest "unknown", never invented), named accounts, sign-in wording
/// that claims no more than a credential file, and per-result usage.
@MainActor
final class GrokAppSurfaceTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-grok-surface-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
        ChatProviderModels.resetGrokForTesting()
    }

    override func tearDown() {
        ChatProviderModels.resetGrokForTesting()
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        super.tearDown()
    }

    func testGrokIsAChatAgentWithItsExperimentalLabel() {
        XCTAssertTrue(ChatAgentPrefs.builtIn.contains("grok"))
        XCTAssertTrue(ChatAgentPrefs.all.contains("grok"))
        XCTAssertEqual(ChatAgentPrefs.label("grok"), "Grok Build (experimental)")
        XCTAssertFalse(ChatAgentPrefs.label("grok").contains("\u{2014}"))
    }

    func testModelPickerListsOnlyWhatGrokReported() {
        XCTAssertEqual(ChatProviderModels.baseModels(for: "grok"), ["default"], "nothing is invented before discovery")
        let wire = #"{"agent":"grok","state":"ready","models":["grok-4.7","grok-4.7-mini"],"default":"grok-4.7"}"#
        XCTAssertTrue(ChatProviderModels.acceptGrokCatalog(Data(wire.utf8)))
        XCTAssertEqual(ChatProviderModels.baseModels(for: "grok"), ["default", "grok-4.7", "grok-4.7-mini"])
        XCTAssertNil(ChatProviderModels.grokStatusText(), "a known list needs no caveat")
    }

    func testUnknownStateIsSaidPlainlyAndKeepsOnlyTheDefault() {
        let wire = #"{"agent":"grok","state":"unknown","models":[],"reason":"Grok Build is not installed"}"#
        XCTAssertTrue(ChatProviderModels.acceptGrokCatalog(Data(wire.utf8)))
        XCTAssertEqual(ChatProviderModels.baseModels(for: "grok"), ["default"])
        let status = ChatProviderModels.grokStatusText() ?? ""
        XCTAssertTrue(status.contains("unknown"), status)
        XCTAssertTrue(status.contains("Grok Build is not installed"), status)
        XCTAssertFalse(status.contains("\u{2014}"))
    }

    func testNeverAskedIsDistinctFromUnknown() {
        XCTAssertEqual(ChatProviderModels.grokStatusText(), "Grok's model list has not been read yet.")
        XCTAssertFalse(ChatProviderModels.acceptGrokCatalog(Data(#"{"agent":"codex","state":"ready","models":["x"]}"#.utf8)),
                       "another agent's wire is not Grok's catalog")
    }

    func testPickedModelAndSavedConversationReachTheCLI() {
        let args = CommandemChat.launchArguments(project: "p", mode: "default", resume: "sess-1",
                                                 fork: false, model: "grok-4.7", effort: "default", agent: "grok")
        XCTAssertEqual(args, ["chat", "--agent", "grok", "--mode", "default", "--model", "grok-4.7",
                              "--resume", "sess-1", "--approve", "p"])
        let plain = CommandemChat.launchArguments(project: "p", mode: "default", resume: nil,
                                                  fork: false, model: "default", effort: "default", agent: "grok")
        XCTAssertFalse(plain.contains("--model"), "the provider default passes no model")
        XCTAssertFalse(plain.contains("--resume"))
    }

    func testGrokModeChoicesAreAskOrFullOnly() {
        XCTAssertEqual(ChatModePrefs.modes(for: "grok"), ["default", "bypassPermissions"])
        XCTAssertEqual(ChatModePrefs.effective("bypassPermissions", agent: "grok"), "bypassPermissions")
        XCTAssertEqual(ChatModePrefs.effective("plan", agent: "grok"), "default")
        XCTAssertEqual(ChatModePrefs.effective("acceptEdits", agent: "grok"), "default")
        XCTAssertTrue(ChatAutonomyPrefs.tierAgents.isSuperset(of: ["grok", "muse"]))
    }

    func testNamedGrokAccountsReachTheCLIAndAlwaysIncludeTheNativeDefault() {
        XCTAssertTrue(AgentAccountProfiles.supports("grok"))
        let args = CommandemChat.launchArguments(project: "p", mode: "default", resume: nil, fork: false,
                                                 model: "default", effort: "default", agent: "grok", account: "Work")
        XCTAssertEqual(Array(args.prefix(6)), ["chat", "--agent", "grok", "--mode", "default", "--account"])
        XCTAssertTrue(args.contains("Work"))
        let named = AgentAccountProfiles.Account(name: "Work", managed: true)
        XCTAssertEqual(AgentAccountProfiles.withInheritedDefault("grok", [named]).map(\.name), ["default", "Work"])
        XCTAssertEqual(AgentAccountProfiles.withInheritedDefault("codex", [named]).map(\.name), ["Work"],
                       "other providers already list their own default")
    }

    func testSignInCheckSaysNotVerified() {
        let signedIn = #"{"agent":"grok","logged_in":true,"method":"credential_file","summary":"signed in (not verified)"}"#
        XCTAssertEqual(ProviderAccountView.accountSummary(signedIn), "Signed in (not verified)")
        XCTAssertNil(ProviderAccountView.accountSummary(#"{"agent":"grok","logged_in":false,"summary":"not signed in"}"#))
        XCTAssertTrue(ProviderAccountView.connectionCaption("grok").contains("not verified"))
        XCTAssertEqual(ProviderAccountView.launchArguments("grok", account: "Work"),
                       ["model", "--agent", "grok", "--sign-in", "--embedded", "--account", "Work"])
    }

    func testUsageShowsGrokTokensOnlyWhenReported() {
        let measured = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "grok", claudeUsage: nil, codexQuota: nil, rateLimit: nil,
            promptTokens: 7, outputTokens: 2, tokenUsageReported: true, contextLabel: "x", hasContext: false)
        XCTAssertEqual(measured, "Grok Build (experimental): 7 in \u{00B7} 2 out")
        let silent = ChatHeaderTelemetry.quotaOrTokensHoverText(
            agent: "grok", claudeUsage: nil, codexQuota: nil, rateLimit: nil,
            promptTokens: 0, outputTokens: 0, tokenUsageReported: false, contextLabel: "x", hasContext: false)
        XCTAssertTrue(silent.contains("not reported by the provider yet"), silent)
        XCTAssertFalse(silent.contains("0 in"), silent)
    }
}
