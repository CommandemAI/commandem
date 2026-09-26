import XCTest
@testable import CommandemMenuBar

final class ProviderProfileSettingsTests: XCTestCase {
    func testDraftNeverPlacesSecretInCLIArguments() {
        var draft = ProviderProfileDraft()
        draft.name = "team-api"
        draft.baseURL = "https://api.example.invalid/v1"
        draft.defaultModel = "reasoning-large"
        draft.credentialMode = .keychain
        draft.credentialName = "team-api"
        draft.secret = "fixture-secret-value"
        draft.headersText = "X-Project=demo\nX-Region=test"
        let args = draft.cliArguments()
        XCTAssertTrue(args.contains("keychain:team-api"))
        XCTAssertFalse(args.contains { $0.contains("fixture-secret-value") })
        XCTAssertEqual(args.filter { $0 == "--header" }.count, 2)
		XCTAssertTrue(args.contains("--streaming=true"))
		XCTAssertTrue(args.contains("--tools=false"))
    }

    func testWireRoundTripRetainsNonSecretProfileFacts() throws {
        let data = try JSONEncoder().encode(ProviderProfilesEnvelope(profiles: [.fixture]))
        let decoded = try JSONDecoder().decode(ProviderProfilesEnvelope.self, from: data)
        XCTAssertEqual(decoded.profiles, [.fixture])
        let draft = ProviderProfileDraft(decoded.profiles[0])
        XCTAssertEqual(draft.credentialMode, .keychain)
        XCTAssertEqual(draft.credentialName, "team-api")
        XCTAssertTrue(draft.secret.isEmpty)
		XCTAssertTrue(draft.streaming)
		XCTAssertFalse(draft.tools)
    }

    func testSwiftAndGoUseSameKeychainService() throws {
        XCTAssertEqual(ProviderProfileKeychain.service, "com.commandem.provider")
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent()
        let go = try String(contentsOf: root.appendingPathComponent("internal/provider/keychain_darwin.go"),
                            encoding: .utf8)
        XCTAssertTrue(go.contains("com.commandem.provider"))
    }

    @MainActor func testProfilesBecomeFirstClassAgentAndModelChoices() {
        let raw = AgentModelPreferences.syncingAPIProfiles([.fixture], raw: "")
        XCTAssertEqual(AgentModelPreferences.apiAgentIDs(raw: raw), ["api:team-api"])
        let profile = AgentModelPreferences.apiProfile(agent: "api:team-api", raw: raw)
        XCTAssertEqual(profile?.models, ["reasoning-large", "fast-small"])
        XCTAssertEqual(profile?.defaultModel, "reasoning-large")
        XCTAssertEqual(ChatAgentPrefs.label("api:team-api"), "team-api API")
        XCTAssertEqual(ChatProviderModels.models(for: "api:team-api", preferencesRaw: raw),
                       ["default", "reasoning-large", "fast-small"])
        XCTAssertNil(CommandemChat.resumeID(agent: "api:team-api", pick: .auto,
                                             project: "Commandem"))
        XCTAssertEqual(ChatPaneView.providerSafeSessionLabel(agent: "api:team-api",
                                                              pick: .auto,
                                                              effectiveResume: nil),
                       "Pane conversation")
        let args = CommandemChat.launchArguments(project: "Commandem", mode: "default",
                                                  resume: nil, fork: false, model: "fast-small",
                                                  effort: "default", agent: "api:team-api")
        XCTAssertTrue(args.contains("api:team-api"))
        XCTAssertTrue(args.contains("fast-small"))
    }
}
