import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabModelCaptionTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-chat-model-caption-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testRootAndSiblingKeepIdentityAndTheirOwnModel() {
        let ids = [8, 0]
        let models = [0: "opus", 8: "gpt-5.1-codex"]
        let items = ChatTabStrip.items(ids: ids, agent: { $0 == 0 ? "claude" : "codex" },
                                      busy: { _ in false }, modelLabel: { models[$0] },
                                      name: { _ in .automatic })
        XCTAssertEqual(items.map(\.id), ids)
        XCTAssertEqual(items.map(\.modelLabel), ["gpt-5.1-codex", "opus"])
        XCTAssertEqual(items[0].displayTitle, "GPT-5.1 Codex")
        XCTAssertEqual(items[1].displayTitle, "Opus")
        XCTAssertTrue(items[0].helpText.contains("gpt-5.1-codex"))
        XCTAssertTrue(items[1].helpText.contains("opus"))
    }

    func testSelectedModelChangeInvalidatesItemWithoutChangingTabIdentity() {
        var selectedModel = "gpt-5.1-codex"
        func items() -> [ChatTabStrip.Item] {
            ChatTabStrip.items(ids: [0, 4], agent: { _ in "codex" }, busy: { _ in false },
                               modelLabel: { $0 == 4 ? selectedModel : "gpt-5-codex" },
                               name: { _ in .automatic })
        }
        let before = items()
        selectedModel = "gpt-5.2-codex"
        let after = items()
        XCTAssertEqual(before[0], after[0])
        XCTAssertNotEqual(before[1], after[1])
        XCTAssertEqual(before.map(\.id), after.map(\.id))
        XCTAssertEqual(after[1].displayTitle, "GPT-5.2 Codex")
        XCTAssertTrue(after[1].helpText.contains(selectedModel))
    }

    func testModelHasItsOwnBudgetAndFullDetailSurvives() {
        let title = "A project name longer than the tab caption can display"
        let model = "gpt-5.1-codex"
        let item = ChatTabStrip.Item(id: 5, title: title, agent: "codex", busy: true,
                                    modelLabel: model)
        // An explicit custom title owns the short caption. Full title and model
        // evidence remain available in help and accessibility, with the existing
        // formatter controls below retaining their actual-version assertions.
        XCTAssertEqual(item.displayTitle, String(title.prefix(19)) + "…")
        XCTAssertTrue(item.helpText.contains(title))
        XCTAssertTrue(item.helpText.contains(model))
        XCTAssertEqual(item.accessibilityText, item.helpText)
        let longModel = String(repeating: "👩‍💻", count: 30)
        let long = ChatTabStrip.Item(id: 6, title: title, agent: "local", busy: false,
                                    modelLabel: longModel)
        XCTAssertEqual(long.displayTitle, String(title.prefix(19)) + "…")
        XCTAssertTrue(long.helpText.contains(title))
        XCTAssertEqual(long.accessibilityText, long.helpText)
        XCTAssertTrue(long.helpText.contains(longModel))
        let version = "claude-sonnet-5-5"
        let sonnet = ChatTabStrip.Item(id: 7, title: title, agent: "claude", busy: false,
                                      modelLabel: version)
        XCTAssertEqual(sonnet.displayTitle, String(title.prefix(19)) + "…", "An explicit custom title is not replaced by model metadata")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: version), "Claude Sonnet 5.5",
                       "The actual model version survives formatting in its retained detail formatter")
        XCTAssertTrue(sonnet.helpText.contains(title))
        XCTAssertEqual(sonnet.accessibilityText, sonnet.helpText)
        XCTAssertTrue(sonnet.helpText.contains(version), "Raw evidence is not rewritten")
    }

    func testFileTabDoesNotReadOrDisplayModel() {
        var modelReads = 0
        let items = ChatTabStrip.items(ids: [7],
            file: { ChatFileTab(id: $0, project: "Fixture", path: "docs/readme.md") },
            agent: { _ in "codex" }, busy: { _ in true }, modelLabel: { _ in
                modelReads += 1
                return "gpt-5.1-codex"
            })
        XCTAssertEqual(modelReads, 0)
        XCTAssertNil(items[0].modelLabel)
        XCTAssertEqual(items[0].displayTitle, "readme.md")
        XCTAssertEqual(items[0].helpText, "docs/readme.md")
    }

    func testReportedVersionWinsAndConfiguredAliasDoesNotInventVersion() {
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "opus",
                                                 reported: "claude-opus-5-5"),
                       "Opus 5.5")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "opus"), "Opus")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "default", reported: "opus"), "Opus")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "codex", configured: "default"),
                       ChatProviderModels.label("default", agent: "codex"))
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "codex", configured: "gpt-5.1-codex"),
                       "GPT-5.1 " + ChatAgentPrefs.label("codex"))
    }

    func testObservedVersionCannotBeHiddenByUserAlias() {
        var config = AgentModelCatalogConfig()
        var claude = AgentModelCatalogConfig.Provider()
        claude.aliases["claude-opus-5-5"] = "Quick"
        claude.aliases["custom-model-8.2"] = "Friendly"
        var codex = AgentModelCatalogConfig.Provider()
        codex.aliases["gpt-5.1-codex"] = "Worker"
        codex.aliases["default"] = "Pretend model 9.9"
        config.providers = ["claude": claude, "codex": codex]
        defaults.set(AgentModelPreferences.encode(config), forKey: AgentModelPreferences.key)
        XCTAssertEqual(ChatProviderModels.label("claude-opus-5-5", agent: "claude"), "Quick",
                       "The control must prove the hiding alias is active")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "default",
                                                reported: "claude-opus-5-5"), "Opus 5.5")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "codex", configured: "default",
                                                reported: "gpt-5.1-codex"),
                       "GPT-5.1 " + ChatAgentPrefs.label("codex"))
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "default",
                                                reported: "custom-model-8.2"), "custom-model-8.2")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "codex", configured: "default"),
                       ChatProviderModels.label("default", agent: "codex", preferencesRaw: ""))
    }

    func testOnlyObservedVersionShapesAreShortened() {
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "default",
                                                reported: "claude-opus-5-20261022"), "Opus 5")
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "default",
                                                reported: "claude-opus-5-5-20261022"), "Opus 5.5")
        for raw in ["claude-opus-next", "claude-opus-5-5-preview", "gpt-5.1-codex-preview"] {
            XCTAssertEqual(ChatTabStrip.modelCaption(agent: "claude", configured: "default", reported: raw), raw)
        }
        XCTAssertEqual(ChatTabStrip.modelCaption(agent: "codex", configured: "default",
                                                reported: "gpt-5.1-sol"), "gpt-5.1-sol")
    }
    func testLegacyDefaultHelpRemainsExactWithoutModelMetadata() {
        let models: [String?] = [nil, "", " \n"]
        for model in models {
            for effort in ["default", ""] {
                let item = ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false,
                    modelLabel: model, effort: effort)
                XCTAssertEqual(item.helpText, "Claude", "Absent or blank model metadata must keep the legacy help contract")
                XCTAssertEqual(item.accessibilityText, "Claude")
                let working = ChatTabStrip.Item(id: item.id, title: item.title, agent: item.agent, busy: true,
                    modelLabel: model, effort: effort)
                XCTAssertEqual(working.helpText, "Claude\nWorking")
            }
        }
        let modelAware = ChatTabStrip.Item(id: 1, title: "Claude", agent: "claude", busy: true,
            modelLabel: "opus", effort: "default")
        XCTAssertEqual(modelAware.helpText,
            "Claude\nModel: opus\nRequested effort: Provider default. Effective effort is not reported.\nWorking")
    }

    func testExplicitEffortStillHasHelpWithoutModelAndFileHelpStaysPathOnly() {
        let models: [String?] = [nil, "", " \n"]
        for model in models {
            let item = ChatTabStrip.Item(id: 2, title: "Claude", agent: "claude", busy: true,
                modelLabel: model, effort: "high")
            XCTAssertEqual(item.helpText,
                "Claude\nRequested effort: high. Effective effort is not reported.\nWorking")
            XCTAssertEqual(item.accessibilityText, item.helpText)
        }
        let file = ChatTabStrip.Item(id: 3, title: "readme.md", agent: "claude", busy: true,
            filePath: "docs/readme.md", modelLabel: "opus", effort: "high")
        XCTAssertEqual(file.helpText, "docs/readme.md")
        XCTAssertEqual(file.accessibilityText, "readme.md\ndocs/readme.md")
    }

}
