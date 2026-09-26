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
    }

    func testWireRoundTripRetainsNonSecretProfileFacts() throws {
        let data = try JSONEncoder().encode(ProviderProfilesEnvelope(profiles: [.fixture]))
        let decoded = try JSONDecoder().decode(ProviderProfilesEnvelope.self, from: data)
        XCTAssertEqual(decoded.profiles, [.fixture])
        let draft = ProviderProfileDraft(decoded.profiles[0])
        XCTAssertEqual(draft.credentialMode, .keychain)
        XCTAssertEqual(draft.credentialName, "team-api")
        XCTAssertTrue(draft.secret.isEmpty)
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
}
