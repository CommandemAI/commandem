import XCTest
@testable import CommandemMenuBar

/// The subscription / API credits sign-in choice and the per-profile billing
/// label (AccountBilling.swift, ProviderAccountView, ProfileMenuBuilder).
@MainActor
final class AccountBillingTests: XCTestCase {
    private func ok(_ text: String) -> CommandemExec.Result {
        CommandemExec.Result(ok: true, output: text, stderr: "", exitCode: 0)
    }
    private let fail = CommandemExec.Result(ok: false, output: "", stderr: "not signed in", exitCode: 1)

    override func tearDown() async throws {
        AccountBillingStore.resetForTesting()
    }

    func testConsoleFlagOnlyForClaude() {
        XCTAssertEqual(ProviderAccountView.launchArguments("claude", account: "console", console: true),
                       ["model", "--agent", "claude", "--sign-in", "--embedded", "--account", "console", "--console"])
        XCTAssertEqual(ProviderAccountView.launchArguments("claude", account: "console"),
                       ["model", "--agent", "claude", "--sign-in", "--embedded", "--account", "console"])
        // A provider whose CLI would refuse --console never receives it.
        XCTAssertFalse(ProviderAccountView.launchArguments("codex", account: "work", console: true).contains("--console"))
        XCTAssertTrue(ProviderAccountView.offersConsoleSignIn("claude"))
        XCTAssertFalse(ProviderAccountView.offersConsoleSignIn("codex"))
    }

    func testBillingKindDecode() {
        XCTAssertEqual(AccountBillingKindVocab.from(checkAccountOutput:
            #"{"agent":"claude","logged_in":true,"billing_kind":"api_credits","method":"api_key"}"#), .apiCredits)
        XCTAssertEqual(AccountBillingKindVocab.from(checkAccountOutput:
            #"{"logged_in":true,"billing_kind":"subscription"}"#), .subscription)
        // Signed out, missing, or a value this build does not know: no label.
        XCTAssertNil(AccountBillingKindVocab.from(checkAccountOutput: #"{"logged_in":false,"billing_kind":"api_credits"}"#))
        XCTAssertNil(AccountBillingKindVocab.from(checkAccountOutput: #"{"logged_in":true}"#))
        XCTAssertNil(AccountBillingKindVocab.from(checkAccountOutput: #"{"logged_in":true,"billing_kind":"prepaid_v2"}"#))
        XCTAssertNil(AccountBillingKindVocab.unknown.label)
    }

    func testProfileTitleAndSummaryNameTheMeter() {
        XCTAssertEqual(ProviderAccountView.profileTitle("console", billing: .apiCredits), "console · API credits")
        XCTAssertEqual(ProviderAccountView.profileTitle("max", billing: .subscription), "max · Subscription")
        XCTAssertEqual(ProviderAccountView.profileTitle("work", billing: .unknown), "work")
        XCTAssertEqual(ProviderAccountView.profileTitle("work", billing: nil), "work")
        XCTAssertEqual(ProviderAccountView.accountSummary(
            #"{"agent":"claude","logged_in":true,"billing_kind":"api_credits","method":"api_key","plan":""}"#),
            "Signed in · API credits · api_key")
    }

    func testStoreRefreshChecksEachProfileAndForgetsOnFailure() async {
        var calls: [[String]] = []
        let answers: [String: CommandemExec.Result] = [
            "default": ok(#"{"logged_in":true,"billing_kind":"subscription"}"#),
            "console": ok(#"{"logged_in":true,"billing_kind":"api_credits"}"#),
        ]
        await AccountBillingStore.refresh(provider: "claude", accounts: ["default", "console", "gone"],
                                          commandemPath: "/fixture/commandem") { _, args in
            calls.append(args)
            let account = args.firstIndex(of: "--account").map { args[$0 + 1] } ?? "default"
            return answers[account] ?? self.fail
        }
        XCTAssertEqual(calls.count, 3)
        XCTAssertTrue(calls.allSatisfy { $0.contains("--check-account") })
        XCTAssertEqual(AccountBillingStore.kind(provider: "claude", account: "default"), .subscription)
        XCTAssertEqual(AccountBillingStore.kind(provider: "claude", account: "console"), .apiCredits)
        XCTAssertNil(AccountBillingStore.kind(provider: "claude", account: "gone"))

        // A later failed check (e.g. after logout) clears a stale label.
        AccountBillingStore.record(fail, provider: "claude", account: "console")
        XCTAssertNil(AccountBillingStore.kind(provider: "claude", account: "console"))

        // Providers without billing_kind are never checked.
        calls = []
        await AccountBillingStore.refresh(provider: "gemini", accounts: ["default"],
                                          commandemPath: "/fixture/commandem") { _, args in
            calls.append(args); return self.ok("{}")
        }
        XCTAssertTrue(calls.isEmpty)
    }

    func testProfileMenuRowsCarryTheBillingLabel() {
        var input = ProfileMenuInput()
        input.defaultAccounts = ["claude": "console"]
        input.accounts = ["claude": ["default", "console"]]
        input.billing = [AccountBillingStore.key("claude", "console"): .apiCredits,
                         AccountBillingStore.key("claude", "default"): .subscription]
        let claude = ProfileMenuBuilder.providerRow("claude", input)
        let titles = claude.submenu.map(\.title)
        XCTAssertTrue(titles.contains("console · API credits"), "\(titles)")
        XCTAssertTrue(titles.contains("default · Subscription"), "\(titles)")
        let console = claude.submenu.first { $0.title == "console · API credits" }
        XCTAssertEqual(console?.action, .setDefaultAccount(provider: "claude", account: "console"))
        XCTAssertTrue(console?.accessibilityLabel.contains("billed to api credits") ?? false)

        // Not checked yet: the plain name, nothing guessed.
        input.billing = [:]
        XCTAssertTrue(ProfileMenuBuilder.providerRow("claude", input).submenu.map(\.title).contains("console"))
    }
}
