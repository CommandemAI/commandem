import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

/// All refreshes use injected results. These tests never invoke a CLI,
/// authenticate, fetch a provider catalog, or send a model turn.
@MainActor
final class AntigravityCatalogTests: XCTestCase {
    private func wire(_ models: [String] = ["fixture-agy-a", "fixture-agy-b"],
                      labels: [String: String] = ["fixture-agy-a": "Fixture A", "fixture-agy-b": "Fixture B"],
                      status: String = "available", agent: String = "antigravity",
                      text: String = "fixture-agy-a\tFixture A\nfixture-agy-b\tFixture B") throws -> Data {
        try JSONSerialization.data(withJSONObject: ["agent": agent, "models": models,
            "model_labels": labels, "catalog_status": status, "catalog_text": text])
    }

    private func result(_ data: Data, ok: Bool = true) -> CommandemExec.Result {
        .init(ok: ok, output: String(decoding: data, as: UTF8.self), stderr: "", exitCode: ok ? 0 : 1)
    }

    /// Keep the existing provider-discovery tests aimed at their original leg.
    /// The passive declaration stage gets valid metadata; only actual model
    /// discovery reaches each test's original runner, counters and actions.
    private func declarationThenDiscovery(
        _ discovery: @escaping AntigravityCatalogState.Runner
    ) -> AntigravityCatalogState.Runner {
        { path, arguments in
            if arguments == ["clis", "--catalog", "--json"] {
                return .init(ok: true,
                    output: #"{"schema_version":1,"catalog":[{"id":"antigravity","label":"Antigravity","models":{"static":[],"discover_cmd":["model","--agent","antigravity","--json"],"effort_levels":[]}}]}"#,
                    stderr: "", exitCode: 0)
            }
            XCTAssertEqual(arguments, ["model", "--agent", "antigravity", "--json"],
                           "Existing provider controls must exercise the discovery leg")
            return await discovery(path, arguments)
        }
    }

    func testStructuredCatalogPublishesSelectorsLabelsAndObservableCompletion() throws {
        let state = AntigravityCatalogState()
        var changes = 0
        let subscription = state.objectWillChange.sink { changes += 1 }
        XCTAssertTrue(state.accept(try wire()))
        XCTAssertEqual(state.models, ["fixture-agy-a", "fixture-agy-b"])
        XCTAssertEqual(state.labels["fixture-agy-b"], "Fixture B")
        XCTAssertEqual(state.state, .available)
        XCTAssertTrue(state.catalogText.contains("Fixture A"))
        XCTAssertGreaterThan(changes, 0, "mounted pickers require a published completion, not a static cache update")
        withExtendedLifetime(subscription) {}
    }

    func testCatalogFeedsPickerPreservingDefaultCustomSelectedHiddenAndOrder() throws {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        XCTAssertTrue(ChatProviderModels.acceptAntigravityCatalog(try wire()))
        let raw = #"{"providers":{"antigravity":{"modelOrder":["fixture-agy-b","fixture-agy-a","custom-choice"],"hiddenModels":["fixture-agy-a"],"customModels":["custom-choice"],"aliases":{"fixture-agy-b":"My choice"}}}}"#
        XCTAssertEqual(ChatProviderModels.baseModels(for: "antigravity"), ["default", "fixture-agy-a", "fixture-agy-b"])
        let selected = ChatProviderModels.models(for: "antigravity", selected: "selected-outside-catalog",
                                                 preferencesRaw: raw)
        XCTAssertTrue(selected.contains("default"))
        XCTAssertTrue(selected.contains("custom-choice"))
        XCTAssertTrue(selected.contains("selected-outside-catalog"))
        XCTAssertFalse(selected.contains("fixture-agy-a"))
        XCTAssertLessThan(try XCTUnwrap(selected.firstIndex(of: "fixture-agy-b")),
                          try XCTUnwrap(selected.firstIndex(of: "custom-choice")))
        XCTAssertEqual(ChatProviderModels.label("fixture-agy-b", agent: "antigravity", preferencesRaw: raw,
                                               discoveredLabel: "Fixture B"), "My choice")
        XCTAssertEqual(ChatProviderModels.label("fixture-agy-a", agent: "antigravity", preferencesRaw: "",
                                               discoveredLabel: "Fixture A"), "Fixture A")
    }

    func testOldCLITextRemainsInspectableWithoutGuessingSelectors() throws {
        let state = AntigravityCatalogState()
        XCTAssertTrue(state.accept(try wire()))
        let old = #"{"agent":"antigravity","catalog_text":"fixture-old\tOld display label"}"#
        XCTAssertTrue(state.accept(Data(old.utf8)))
        XCTAssertEqual(state.state, .unrecognized)
        XCTAssertEqual(state.models, [])
        XCTAssertEqual(state.labels, [:])
        XCTAssertTrue(state.catalogText.contains("fixture-old"))
    }

    func testEmptyAndUnrecognizedClearPriorSelectorsWithHonestStates() throws {
        let state = AntigravityCatalogState()
        for status in ["empty", "unrecognized"] {
            XCTAssertTrue(state.accept(try wire()))
            XCTAssertTrue(state.accept(try wire([], labels: [:], status: status, text: "Vendor text retained")))
            XCTAssertEqual(state.state, status == "empty" ? .empty : .unrecognized)
            XCTAssertEqual(state.models, [])
            XCTAssertTrue(state.catalogText.contains("Vendor text retained"))
        }
    }

    func testWrongProviderMalformedStatusUnsafeDuplicateAndForeignLabelFailClosed() throws {
        let state = AntigravityCatalogState()
        let invalid = [
            try wire(agent: "codex"),
            try wire(status: "guessed"),
            try wire([], labels: [:]),
            try wire(["fixture-agy-a"], labels: [:], status: "empty"),
            try wire(["contains space"], labels: [:]),
            try wire(["UPPERCASE"], labels: [:]),
            try wire(["fixture-agy-a", "fixture-agy-a"], labels: [:]),
            try wire(labels: ["foreign-model": "Not listed"]),
            try wire(labels: ["fixture-agy-a": "Hidden\ncontrol"]),
            Data("not JSON".utf8)
        ]
        for data in invalid {
            XCTAssertTrue(state.accept(try wire()))
            XCTAssertFalse(state.accept(data))
            XCTAssertEqual(state.state, .unavailable)
            XCTAssertEqual(state.models, [])
            XCTAssertEqual(state.labels, [:])
        }
    }

    func testInjectedRefreshUsesOnlyExactCatalogCommandAndPublishesCompletion() async throws {
        let state = AntigravityCatalogState()
        let data = try wire()
        var calls = 0
        await state.refresh(commandemPath: "/synthetic/commandem", runner: declarationThenDiscovery { path, arguments in
            calls += 1
            XCTAssertTrue(state.isRefreshing)
            XCTAssertEqual(path, "/synthetic/commandem")
            XCTAssertEqual(arguments, ["model", "--agent", "antigravity", "--json"])
            return self.result(data)
        })
        XCTAssertEqual(calls, 1)
        XCTAssertEqual(state.state, .available)
        XCTAssertFalse(state.isRefreshing)
    }

    func testSingleFlightRejectsSecondRefreshWhileFirstRunnerOwnsObservation() async throws {
        let state = AntigravityCatalogState()
        let data = try wire()
        var calls = 0
        await state.refresh(commandemPath: "/synthetic/commandem", force: true, runner: declarationThenDiscovery { _, _ in
            calls += 1
            await state.refresh(commandemPath: "/synthetic/commandem", force: true, runner: { _, _ in
                calls += 1
                XCTFail("A second catalog process must not start while the first observation is in flight")
                return self.result(data)
            })
            return self.result(data)
        })
        XCTAssertEqual(calls, 1)
        XCTAssertFalse(state.isRefreshing)
    }

    func testExplicitRefreshBypassesCooldownWithoutAutomaticRetry() async throws {
        let state = AntigravityCatalogState()
        let data = try wire()
        var calls = 0
        let runner = declarationThenDiscovery { _, _ in calls += 1; return self.result(data) }
        await state.refresh(commandemPath: "/synthetic/commandem", runner: runner)
        await state.refresh(commandemPath: "/synthetic/commandem", runner: runner)
        XCTAssertEqual(calls, 1)
        await state.refresh(commandemPath: "/synthetic/commandem", force: true, runner: runner)
        XCTAssertEqual(calls, 2)
    }

    func testNewerExplicitConnectionCheckCannotBeOverwrittenByOlderRefresh() async throws {
        let state = AntigravityCatalogState()
        let older = try wire(["older-model"], labels: ["older-model": "Older"])
        let newer = try wire(["newer-model"], labels: ["newer-model": "Newer"])
        var calls = 0
        await state.refresh(commandemPath: "/synthetic/commandem", runner: declarationThenDiscovery { _, _ in
            calls += 1
            XCTAssertTrue(state.accept(newer))
            return self.result(older)
        })
        XCTAssertEqual(calls, 1, "Newer observation must arrive during actual discovery")
        XCTAssertEqual(state.models, ["newer-model"])
        XCTAssertEqual(state.state, .available)
        XCTAssertFalse(state.isRefreshing)
    }

    func testOlderExplicitCheckCannotOverwriteNewerRefreshOrItsNotice() async throws {
        let state = AntigravityCatalogState()
        let older = try wire(["older-model"], labels: ["older-model": "Older"])
        let newer = try wire(["newer-model"], labels: ["newer-model": "Newer"])
        let oldTicket = state.beginObservation() // explicit check A starts first
        var calls = 0
        await state.refresh(commandemPath: "/synthetic/commandem", force: true,
                            runner: declarationThenDiscovery { _, _ in
                                calls += 1
                                return self.result(newer)
                            })
        XCTAssertEqual(calls, 1, "Newer refresh must complete actual discovery")
        XCTAssertFalse(state.isCurrent(oldTicket))
        XCTAssertFalse(state.accept(older, ticket: oldTicket))
        XCTAssertFalse(state.markUnavailable(ticket: oldTicket))
        XCTAssertEqual(state.models, ["newer-model"])
        XCTAssertEqual(state.state, .available)
    }

    func testLatestStartedExplicitCheckOwnsSuccessAndFailurePublication() throws {
        let state = AntigravityCatalogState()
        let older = state.beginObservation()
        let newer = state.beginObservation()
        XCTAssertFalse(state.isCurrent(older))
        XCTAssertTrue(state.isCurrent(newer))
        XCTAssertFalse(state.accept(try wire(), ticket: older))
        XCTAssertTrue(state.accept(try wire(), ticket: newer))
        XCTAssertFalse(state.markUnavailable(ticket: older))
        XCTAssertEqual(state.state, .available)
        XCTAssertTrue(state.markUnavailable(ticket: newer))
        XCTAssertEqual(state.state, .unavailable)
        XCTAssertEqual(state.models, [])
    }

    func testFailedRefreshRetiresDiscoveredListButDoesNotLoseConfiguredSelection() async throws {
        defer { ChatProviderModels.markAntigravityCatalogUnavailable() }
        XCTAssertTrue(ChatProviderModels.acceptAntigravityCatalog(try wire()))
        var calls = 0
        await ChatProviderModels.refreshAntigravity(commandemPath: "/synthetic/commandem", force: true,
            runner: declarationThenDiscovery { _, _ in
                calls += 1
                return .init(ok: false, output: "", stderr: "synthetic diagnostic not shown", exitCode: 1)
            })
        XCTAssertEqual(calls, 1, "Failure must be delivered by model discovery, not metadata admission")
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.state, .unavailable)
        XCTAssertEqual(ChatProviderModels.antigravityCatalog.models, [])
        let values = ChatProviderModels.models(for: "antigravity", selected: "configured-selection", preferencesRaw: "")
        XCTAssertEqual(Set(values), Set(["default", "configured-selection"]))
    }

    func testMissingCLIStartsNoRunnerAndDoesNotCertifySignIn() async {
        let state = AntigravityCatalogState()
        var calls = 0
        await state.refresh(commandemPath: nil, runner: { _, _ in
            calls += 1
            return .init(ok: true, output: "{}", stderr: "", exitCode: 0)
        })
        XCTAssertEqual(calls, 0)
        XCTAssertEqual(state.state, .unavailable)
        XCTAssertFalse(state.statusText.contains("Signed in"))
    }
}
