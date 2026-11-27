import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTargetCaptionTests: XCTestCase {
    func testPlainRequestedTargetUsesReadableActualVersionWithoutSeparator() {
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "claude-opus-5-5", effort: "high"),
                       "Claude Opus 5.5")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "Opus 5.5", effort: "high"),
                       "Claude Opus 5.5")
        XCTAssertFalse(ChatTargetCaption.label(agent: "claude", model: "Opus 5.5").contains("·"))
    }

    func testRecognizedCodexIDNamesProviderOnce() {
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "gpt-5.1-codex", effort: "high"),
                       "Codex GPT-5.1")
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "GPT-5.1 Codex", effort: "high"),
                       "Codex GPT-5.1")
    }

    func testNoVersionIsInventedForAliasAndDateStampIsNotAMinorVersion() {
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "opus"), "Claude Opus")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "claude-sonnet-5-5-20261022"),
                       "Claude Sonnet 5.5")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: nil), "Claude")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "default"), "Claude Default")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "Claude's default"), "Claude Default")
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "Codex's default"), "Codex Default")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "claude-fable-5-1"), "Claude Fable 5.1")
    }

    func testUnknownAliasesAreRetainedRatherThanProviderWordsErased() {
        XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: "my Codex research build"),
                       "Codex my Codex research build")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "claude-private-experimental"),
                       "Claude claude-private-experimental")
        XCTAssertEqual(ChatTargetCaption.label(agent: "local", model: "Qwen3 32B local"),
                       "Local Qwen3 32B local")
    }

    func testSupportedEffortBadgesAreDistinctAndProviderScoped() {
        for (effort, badge) in [("low", "L"), ("medium", "M"), ("high", "H"), ("xhigh", "XH"), ("max", "Max")] {
            XCTAssertEqual(ChatTargetCaption.effortBadge(agent: "claude", effort: effort), badge)
            XCTAssertEqual(ChatTargetCaption.effortBadge(agent: "codex", effort: effort), badge)
        }
        XCTAssertEqual(ChatTargetCaption.effortBadge(agent: "codex", effort: "minimal"), "Min")
        XCTAssertEqual(ChatTargetCaption.effortBadge(agent: "codex", effort: "ultra"), "Ultra")
        XCTAssertEqual(ChatTargetCaption.effortBadge(agent: "antigravity", effort: "high"), "H")
        XCTAssertNil(ChatTargetCaption.effortBadge(agent: "claude", effort: "minimal"))
        XCTAssertNil(ChatTargetCaption.effortBadge(agent: "antigravity", effort: "max"))
    }

    func testDefaultUnknownAndUnsupportedEffortNeverClaimAnEffectiveTier() {
        for effort in ["", "default", "unknown", "HIGH"] {
            XCTAssertNil(ChatTargetCaption.effortBadge(agent: "claude", effort: effort))
        }
        for agent in ["gemini", "local", "api:Example", "custom-acp"] {
            XCTAssertNil(ChatTargetCaption.effortBadge(agent: agent, effort: "high"))
            XCTAssertFalse(ChatTargetCaption.label(agent: agent, model: "selected-model", effort: "high").contains("(H)"))
        }
    }

    func testObservedModelPriorityIsPreservedWhileEffortIsClearlyRequested() {
        let model = ChatTabStrip.modelCaption(agent: "claude", configured: "opus",
                                              reported: "claude-sonnet-5-5")
        let item = ChatTabStrip.Item(id: 7, title: "Claude", agent: "claude", busy: false,
                                    modelLabel: model, effort: "high")
        XCTAssertEqual(item.displayTitle, "Claude")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: model), "Claude Sonnet 5.5")
        XCTAssertTrue(item.helpText.contains(model))
        XCTAssertTrue(item.helpText.contains("Requested effort: high"))
        XCTAssertTrue(item.accessibilityText.contains("Effective effort is not reported"))
    }

    func testEachTabCarriesItsOwnRequestedEffortWithoutChangingIdentity() {
        let ids = [0, 4, 7]
        let effort = [0: "low", 4: "high", 7: "xhigh"]
        let tabs = ChatTabStrip.items(ids: ids, agent: { _ in "claude" }, busy: { _ in false },
                                     modelLabel: { _ in "Opus 5.5" }, effort: { effort[$0] ?? "default" },
                                     label: { _, _ in "Claude" }, name: { _ in .automatic })
        XCTAssertEqual(tabs.map(\.id), ids)
        XCTAssertEqual(tabs.map(\.displayTitle), ["Claude Opus", "Claude Opus 2", "Claude Opus 3"])
        for (index, id) in ids.enumerated() {
            XCTAssertTrue(tabs[index].helpText.contains("Opus 5.5"))
            XCTAssertTrue(tabs[index].helpText.contains("Requested effort: " + effort[id]!))
            XCTAssertEqual(tabs[index].accessibilityText, tabs[index].helpText)
        }
        var changed = tabs[1]
        changed.effort = "medium"
        XCTAssertNotEqual(changed, tabs[1])
        XCTAssertEqual(changed.id, tabs[1].id)
    }

    func testFileTabNeverReadsOrShowsAnEffortBadge() {
        var effortReads = 0
        let tabs = ChatTabStrip.items(ids: [2],
                                     file: { ChatFileTab(id: $0, project: "Fixture", path: "docs/readme.md") },
                                     agent: { _ in "claude" }, busy: { _ in true },
                                     effort: { _ in effortReads += 1; return "high" })
        XCTAssertEqual(effortReads, 0)
        XCTAssertEqual(tabs[0].displayTitle, "readme.md")
        XCTAssertEqual(tabs[0].helpText, "docs/readme.md")
    }

    func testFullCaptionRetainsEvidenceBeforeBoundedNativeAdmission() {
        let model = "custom-model-with-a-long-meaningful-version-123.456"
        let item = ChatTabStrip.Item(id: 3, title: "Private model alias", agent: "local", busy: true,
                                    modelLabel: model)
        XCTAssertEqual(item.displayTitle, "Private model alias", "An explicit custom title owns the caption")
        XCTAssertEqual(ChatTargetCaption.label(agent: "local", model: model), "Local " + model,
                       "The detail formatter retains the full model evidence")
        XCTAssertEqual(item.accessibilityText, item.helpText)
        XCTAssertTrue(item.helpText.contains(model))
        XCTAssertTrue(item.helpText.contains("Private model alias"))
        XCTAssertTrue(item.helpText.contains("Working"))
        XCTAssertFalse(item.helpText.contains("·"))
    }
    func testKnownDefaultLabelsStayExplicitWithoutRepeatingTheProvider() {
        for label in ["default", "Default", "Claude's default", "Claude’s default"] {
            XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: label, effort: "high"),
                           "Claude Default")
        }
        for label in ["Codex's default", "Codex’s default"] {
            XCTAssertEqual(ChatTargetCaption.label(agent: "codex", model: label, effort: "high"),
                           "Codex Default")
        }
        XCTAssertEqual(ChatTargetCaption.label(agent: "api:Example", model: "Profile default"),
                       "Example API Default")
        XCTAssertEqual(ChatTargetCaption.label(agent: "claude", model: "Gemini’s default"),
                       "Claude Gemini’s default", "Only the exact selected provider's known label is normalized")
    }

    func testNoModelMetadataKeepsLegacyCustomCaptionBudget() {
        let title = "A project name longer than the tab caption can display"
        let noModel = ChatTabStrip.Item(id: 0, title: title, agent: "claude", busy: false)
        let emptyModel = ChatTabStrip.Item(id: 1, title: title, agent: "claude", busy: false,
                                         modelLabel: "  ")
        XCTAssertEqual(noModel.displayTitle, String(title.prefix(19)) + "…")
        XCTAssertEqual(emptyModel.displayTitle, noModel.displayTitle)
        XCTAssertEqual(ChatTabStrip.Item(id: 2, title: "Chat 3", agent: "claude", busy: false).displayTitle,
                       "Chat 3")
        let modelAware = ChatTabStrip.Item(id: 3, title: title, agent: "claude", busy: false,
                                         modelLabel: "Default", effort: "high")
        XCTAssertEqual(modelAware.displayTitle, noModel.displayTitle)
        XCTAssertTrue(modelAware.helpText.contains(title))
        XCTAssertTrue(modelAware.helpText.contains("Model: Default"))
        XCTAssertTrue(modelAware.helpText.contains("Requested effort: high"))
        XCTAssertEqual(modelAware.accessibilityText, modelAware.helpText)
    }

}
