import XCTest
@testable import Commandem

// Mission m-21b895f2: the chat picker must show the real session's agent and
// model and the server's own choices, and say so when it can only offer the
// built-in fallback list.
final class ChatModelPickerRealSessionTests: XCTestCase {
    private let live = [
        ChatProviderOption(id: "codex", label: "Codex",
                           models: ["default", "gpt-5.1-codex-max"],
                           efforts: ["default", "high"], effortsByModel: nil,
                           defaultModel: nil, defaultEffort: nil, isDefault: true),
    ]

    func testCodexSessionResolvesToItsOwnModelNotDefault() {
        let state = ChatPickerResolution.resolve(
            providers: live, providerID: "codex", persistedModel: "gpt-5.1-codex-max", persistedEffort: "high")
        XCTAssertEqual(state.provider.id, "codex")
        XCTAssertEqual(state.model, "gpt-5.1-codex-max")
        XCTAssertEqual(state.effort, "high")
    }

    // A session on an agent the catalog does not list must not borrow
    // Claude's model list (the old `fallbacks[0]` behavior).
    func testUnlistedAgentDoesNotBorrowClaudeCatalog() {
        let state = ChatPickerResolution.resolve(
            providers: live, providerID: "antigravity", persistedModel: "agy-pro", persistedEffort: nil)
        XCTAssertEqual(state.provider.id, "antigravity")
        XCTAssertEqual(state.provider.label, "Antigravity")
        XCTAssertFalse(state.provider.models.contains("sonnet"))
        XCTAssertEqual(state.model, "agy-pro")
    }

    func testAgentOptionsIncludeTheSessionAgentWhenCatalogOmitsIt() {
        let ids = ChatPickerResolution.agentOptions(providers: live, providerID: "gemini").map(\.id)
        XCTAssertEqual(ids, ["codex", "gemini"])
    }

    func testEmptyOrFailedCatalogFallsBackAndSaysSo() {
        let empty = ChatPickerResolution.catalog(from: .success([]))
        XCTAssertTrue(empty.isFallback)
        XCTAssertEqual(empty.providers, ChatProviderOption.fallbacks)
        struct Boom: Error {}
        XCTAssertTrue(ChatPickerResolution.catalog(from: .failure(Boom())).isFallback)
        let ok = ChatPickerResolution.catalog(from: .success(live))
        XCTAssertFalse(ok.isFallback)
        XCTAssertEqual(ok.providers, live)
    }
}
