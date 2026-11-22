import XCTest
@testable import CommandemMenuBar

/// Owner bug (Addendum 2): switching a tab's account left the previous
/// account's model list in the picker and kept a selected model the new
/// account does not offer. Two accounts, different catalogs, no provider.
@MainActor
final class ChatAccountSwitchCatalogTests: XCTestCase {
    private let defaultJSON = #"""
    {"agent":"antigravity","models":["gemini-3-8-flash-high","gemini-3-8-flash-low","gpt-oss-120b-medium"],
     "model_labels":{"gemini-3-8-flash-high":"Gemini 3.8 Flash (High)","gemini-3-8-flash-low":"Gemini 3.8 Flash (Low)","gpt-oss-120b-medium":"GPT-OSS 120B (Medium)"},
     "catalog_status":"available","catalog_text":"default"}
    """#
    private let staleDefaultJSON = #"""
    {"agent":"antigravity","models":["gemini-2-old-low"],
     "model_labels":{"gemini-2-old-low":"Gemini 2 Old (Low)"},
     "catalog_status":"available","catalog_text":"default"}
    """#
    private let namedJSON = #"""
    {"agent":"antigravity","models":["gemini-4-argon-medium","gemini-3-8-flash-high"],
     "model_labels":{"gemini-4-argon-medium":"Gemini 4 Argon (Medium)","gemini-3-8-flash-high":"Gemini 3.8 Flash (High)"},
     "catalog_status":"available","catalog_text":"example-account"}
    """#

    private var scratchSuite = ""
    private var scratch: UserDefaults?

    override func setUp() {
        super.setUp()
        scratchSuite = "ChatAccountSwitchCatalogTests.\(UUID().uuidString)"
        scratch = ScratchDefaults(suiteName: scratchSuite)
        TestPrefsOverride.active = scratch
        _ = ChatProviderModels.acceptAntigravityCatalog(Data(staleDefaultJSON.utf8), account: "default")
        _ = ChatProviderModels.acceptAntigravityCatalog(Data(namedJSON.utf8), account: "example-account")
    }

    override func tearDown() {
        ChatProviderModels.markAntigravityCatalogUnavailable(account: "default")
        AntigravityCatalogState.shared.forget(account: "example-account")
        TestPrefsOverride.active = nil
        scratch?.removePersistentDomain(forName: scratchSuite)
        super.tearDown()
    }

    private func makeChat(refreshed: @escaping (String) -> Void) -> CommandemChat {
        let chat = CommandemChat()
        chat.accountCatalogRefresher = { [defaultJSON] _, account, _ in
            refreshed(account)
            if account == "default" {
                _ = ChatProviderModels.acceptAntigravityCatalog(Data(defaultJSON.utf8), account: "default")
            }
        }
        chat.modelLadderSource = { agent, _, account in ChatProviderModels.baseModels(for: agent, account: account) }
        return chat
    }

    func testSwitchingToAccountWithoutTheModelRefreshesCatalogAndOffersClosest() async {
        var refreshed: [String] = []
        let chat = makeChat { refreshed.append($0) }
        // Before: the stale default list is what the picker would show.
        XCTAssertEqual(ChatProviderModels.models(for: "antigravity", account: "default"),
                       ["default", "gemini-2-old-low"])

        await chat.reconcileModelAfterAccountSwitch(
            agent: "antigravity", model: "gemini-4-argon-medium", account: "default", commandemPath: nil)

        XCTAssertEqual(refreshed, ["default"], "the new account's catalog is refreshed immediately")
        XCTAssertEqual(ChatProviderModels.models(for: "antigravity", account: "default"),
                       ["default", "gemini-3-8-flash-high", "gemini-3-8-flash-low", "gpt-oss-120b-medium"],
                       "the picker follows the new account's catalog")
        let limit = chat.modelLimit
        XCTAssertEqual(limit?.requested, "gemini-4-argon-medium")
        XCTAssertEqual(limit?.account, "default")
        XCTAssertNil(limit?.availableOnAccount, "the offer is a model on the new account, not a switch back")
        XCTAssertEqual(limit?.closestModel, "gemini-3-8-flash-high")
        XCTAssertEqual(limit?.preflight, true)
        XCTAssertTrue(limit?.bannerTitle(agent: "antigravity").contains("Switch to Gemini 3.8 Flash (High)") == true,
                      limit?.bannerTitle(agent: "antigravity") ?? "no banner")
    }

    func testSwitchingToAccountThatOffersTheModelShowsNoBanner() async {
        var refreshed: [String] = []
        let chat = makeChat { refreshed.append($0) }
        await chat.reconcileModelAfterAccountSwitch(
            agent: "antigravity", model: "gemini-3-8-flash-high", account: "default", commandemPath: nil)
        XCTAssertEqual(refreshed, ["default"])
        XCTAssertNil(chat.modelLimit)
    }

    func testBannerFromThePreviousAccountIsClearedOnSwitch() async {
        let chat = makeChat { _ in }
        chat.offerAccountSwitchForUnavailableModel(
            "gemini-4-argon-medium", availableOn: "example-account", currentAccount: "default", agent: "antigravity")
        XCTAssertNotNil(chat.modelLimit)
        await chat.reconcileModelAfterAccountSwitch(
            agent: "antigravity", model: "gemini-4-argon-medium", account: "example-account", commandemPath: nil)
        XCTAssertNil(chat.modelLimit, "an error from the previous account is not current")
    }
}
