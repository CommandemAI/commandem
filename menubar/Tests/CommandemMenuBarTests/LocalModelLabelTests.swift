import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report: "local still says this even with a model selected". The tab
/// read "Local (no model)" and the hover card "Local · · Provider default
/// effort" although a model was configured and a turn had completed.
@MainActor final class LocalModelLabelTests: XCTestCase {
    private func catalog(models: [String]) throws -> ChatProviderModels.LocalCatalog {
        let data = try JSONSerialization.data(withJSONObject: ["server": "http://localhost:11434",
            "state": models.isEmpty ? "no_models" : "ready", "models": models,
            "evidence": models.enumerated().map { i, m in ["model": m, "tier": "small", "tier_source": "inferred", "conformance": "unknown", "use": "chat", "is_default": i == 0] as [String: Any] }])
        return try XCTUnwrap(ChatProviderModels.decodeLocalWire(data))
    }
    private let notLoaded = ChatProviderModels.LocalCatalog(server: nil, state: "unreachable", models: [], evidence: [])

    private func tab(configured: String) -> ChatTabStrip.Item? {
        ChatTabStrip.items(ids: [0], agent: { _ in "local" }, busy: { _ in false },
            modelLabel: { _ in configured }, label: { _, _ in "Local" }, name: { _ in .automatic }).first
    }

    func testConfiguredModelNamesTheTabWhenTheCatalogIsNotLoaded() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(notLoaded)
        let item = try XCTUnwrap(tab(configured: "qwen3:8b"))
        XCTAssertEqual(item.displayTitle, "qwen3:8b")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "local", configured: "qwen3:8b"), "qwen3:8b")
        XCTAssertTrue(item.helpText.contains("selected; not yet confirmed by the local server"), item.helpText)
    }

    func testConfiguredModelConfirmedByTheCatalogHasNoQualifier() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog(models: ["qwen3:8b", "granite3.3:8b"]))
        let item = try XCTUnwrap(tab(configured: "granite3.3:8b"))
        XCTAssertEqual(item.displayTitle, "granite3.3:8b")
        XCTAssertFalse(item.helpText.contains("not yet confirmed"), item.helpText)
    }

    func testConfiguredModelMissingFromALoadedCatalogIsStillShownWithTheQualifier() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(try catalog(models: ["qwen3:8b"]))
        let item = try XCTUnwrap(tab(configured: "llama3.2:3b"))
        XCTAssertEqual(item.displayTitle, "llama3.2:3b")
        XCTAssertTrue(item.helpText.contains("not yet confirmed"), item.helpText)
    }

    func testReportedModelBeatsConfigured() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(notLoaded)
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "local", configured: "qwen3:8b", reported: "granite3.3:8b"), "granite3.3:8b")
    }

    func testNothingConfiguredAndNothingReportedStaysLocalNoModel() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        ChatProviderModels.installLocalCatalogFixture(notLoaded)
        XCTAssertEqual(try XCTUnwrap(tab(configured: "default")).displayTitle, "Local (no model)")
        XCTAssertEqual(try XCTUnwrap(tab(configured: "")).displayTitle, "Local (no model)")
    }

    func testHoverSummaryNeverShowsEmptySegments() {
        for agent in ["Local", "Claude", ""] {
            for model in ["", "  ", "qwen3:8b"] {
                for effort in ["", "Provider default effort"] {
                    let line = ChatTabHoverCard.summaryLine(agentLabel: agent, modelLabel: model, effortLabel: effort)
                    XCTAssertFalse(line.contains("· ·"), "\(line)")
                    XCTAssertFalse(line.hasPrefix("·") || line.hasSuffix("·") || line.hasPrefix(" "), "\(line)")
                }
            }
        }
        XCTAssertEqual(ChatTabHoverCard.summaryLine(agentLabel: "Local", modelLabel: "", effortLabel: "Provider default effort"),
                       "Local · Provider default effort")
    }

    /// Review finding 4: the picker must not say "<model> on <server>" while the
    /// server is unreachable or the model is only configured, not confirmed.
    func testPickerSubtitleIsNilUnlessConfirmedAndServerAvailable() throws {
        let previous = ChatProviderModels.localCatalog; defer { ChatProviderModels.installLocalCatalogFixture(previous) }
        let unreachable = ChatProviderModels.LocalCatalog(server: "http://localhost:11434", state: "unreachable", models: [], evidence: [])
        ChatProviderModels.installLocalCatalogFixture(unreachable)
        let id = LocalModelTabCache.shared.identity(configured: "qwen3:8b")
        XCTAssertEqual(id.model, "qwen3:8b")
        XCTAssertNil(id.pickerSubtitle)
        XCTAssertTrue(try XCTUnwrap(tab(configured: "qwen3:8b")).helpText.contains("unreachable"))
        // Configured but not confirmed by a loaded catalog.
        ChatProviderModels.installLocalCatalogFixture(notLoaded)
        XCTAssertNil(LocalModelTabCache.shared.identity(configured: "qwen3:8b").pickerSubtitle)
        // Confirmed and reachable keeps the subtitle.
        ChatProviderModels.installLocalCatalogFixture(try catalog(models: ["qwen3:8b"]))
        XCTAssertEqual(LocalModelTabCache.shared.identity(configured: "qwen3:8b").pickerSubtitle,
                       "qwen3:8b on http://localhost:11434. No sign-in.")
    }
}
