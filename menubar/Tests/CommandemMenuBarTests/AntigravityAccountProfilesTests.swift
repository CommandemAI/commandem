import XCTest
@testable import CommandemMenuBar

/// Named Antigravity account profiles: the same add/list/select/remove surface
/// as Claude, Codex and Gemini, driven by a fake CLI (never a real provider,
/// never a credential read).
@MainActor
final class AntigravityAccountProfilesTests: XCTestCase {
    private func shim(log: URL, in root: URL) throws -> String {
        let path = root.appendingPathComponent("commandem")
        try """
        #!/bin/sh
        printf '%s\\n' "$*" >> "\(log.path)"
        printf '%s\\n' '{"accounts":[{"name":"default","managed":false},{"name":"work-agy","managed":true}]}'
        """.write(to: path, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: path.path)
        return path.path
    }

    func testAntigravityIsASupportedAccountProvider() {
        XCTAssertTrue(AgentAccountProfiles.supports("antigravity"))
        XCTAssertTrue(AgentAccountProfiles.supportedProviders.contains("antigravity"))
        XCTAssertTrue(AgentAccountPrefs.supports("antigravity"))
        XCTAssertEqual(AgentAccountPrefs.sessionPreferenceKey("p", agent: "antigravity", account: "work-agy"),
                       "p#antigravity-account:work-agy")
    }

    func testAddRoutesToTheCLIVerbWithoutSigningIn() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let log = root.appendingPathComponent("calls.log")
        let path = try shim(log: log, in: root)
        let error = await AgentAccountProfiles.add("work-agy", provider: "antigravity", commandemPath: path)
        XCTAssertNil(error)
        let calls = try String(contentsOf: log, encoding: .utf8)
        XCTAssertTrue(calls.contains("account --agent antigravity --json add work-agy"), calls)
        XCTAssertFalse(calls.contains("login"), "adding a profile must never start a sign-in")
        XCTAssertFalse(calls.contains("--sign-in"), calls)
        XCTAssertEqual(AgentAccountProfiles.accounts(for: "antigravity").map(\.name), ["default", "work-agy"])
    }

    func testNamedAccountRoutesSignInAndCheckThroughTheModelVerb() {
        XCTAssertEqual(ProviderAccountView.launchArguments("antigravity", account: "work-agy"),
                       ["model", "--agent", "antigravity", "--sign-in", "--embedded", "--account", "work-agy"])
        XCTAssertEqual(ProviderAccountView.checkArguments("antigravity", account: "work-agy"),
                       ["model", "--agent", "antigravity", "--json", "--account", "work-agy"])
    }

    func testChatSpawnCarriesTheNamedAntigravityAccount() {
        let args = CommandemChat.launchArguments(
            project: "Commandem", mode: "default", resume: "", fork: false, model: "",
            effort: "", agent: "antigravity", account: "work-agy")
        let i = args.firstIndex(of: "--account")
        XCTAssertNotNil(i)
        if let i { XCTAssertEqual(args[i + 1], "work-agy") }
    }

    func testCaveatIsShownForAntigravityOnlyAndHasNoEmDash() throws {
        let text = try XCTUnwrap(ProviderAccountView.addCaveat("antigravity"))
        // The caveat follows the Accounts vocabulary used by the picker.
        XCTAssertEqual(text, "Sign-in separation between Antigravity accounts is unverified.")
        XCTAssertFalse(text.contains("\u{2014}"))
        for other in ["claude", "codex", "gemini"] { XCTAssertNil(ProviderAccountView.addCaveat(other)) }
    }

    func testProviderSpecificBranchesDegradeForAntigravity() {
        XCTAssertEqual(AgentAccountProfiles.productFamilies(for: "antigravity"), [])
        XCTAssertFalse(AgentAccountProfiles.permitsAttestation(provider: "antigravity", productFamily: ""))
        XCTAssertFalse(ProviderAccountView.tracksPrivacy("antigravity"))
        XCTAssertTrue(ProviderAccountView.tracksPrivacy("claude"))
    }

    func testProfileMenuListsNamedAntigravityProfilesAsSwitchable() throws {
        var input = ProfileMenuInput(now: Date())
        input.accounts["antigravity"] = ["default", "work-agy"]
        input.defaultAccounts["antigravity"] = "default"
        let row = ProfileMenuBuilder.providerRow("antigravity", input)
        XCTAssertTrue(row.enabled)
        let pick = row.submenu.first { $0.title == "work-agy" }
        XCTAssertEqual(pick?.action, .setDefaultAccount(provider: "antigravity", account: "work-agy"))
        XCTAssertTrue(row.submenu.contains { $0.action == .accountSignIn(provider: "antigravity") })
    }
}
