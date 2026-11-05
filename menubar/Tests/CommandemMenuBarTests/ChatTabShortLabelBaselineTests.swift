import XCTest
@testable import CommandemMenuBar

/// Uses only the existing Item/items API. No proposed API is needed to compile
/// the untreated fixture. The first two methods are the semantic RED criteria;
/// the remaining methods calibrate file, detail, identity and Unicode behavior.
@MainActor
final class ChatTabShortLabelBaselineTests: XCTestCase {
    func testCustomTitleWinsOverModelCaption() {
        let item = ChatTabStrip.Item(id: 17, title: "Release plan", agent: "codex", busy: true,
                                    modelLabel: "gpt-5.1-codex", effort: "high")
        XCTAssertEqual(item.displayTitle, "Release plan",
                       "A custom short name must not be replaced by model metadata")
        XCTAssertEqual(item.title, "Release plan")
        XCTAssertTrue(item.helpText.contains("gpt-5.1-codex"))
        XCTAssertTrue(item.helpText.contains("Requested effort: high"))
        XCTAssertTrue(item.helpText.contains("Working"))
        XCTAssertEqual(item.accessibilityText, item.helpText)
        XCTAssertEqual(item.id, 17)
    }

    func testSingleAutomaticTabUsesAgentOnlyAndKeepsFullModelDetail() {
        let items = ChatTabStrip.items(ids: [0], agent: { _ in "claude" }, busy: { _ in false },
                                      modelLabel: { _ in "claude-opus-5-5" },
                                      effort: { _ in "high" }, label: { _, _ in "Claude" })
        XCTAssertEqual(items.count, 1)
        XCTAssertEqual(items[0].displayTitle, "Claude",
                       "A lone automatic tab does not need its model in the strip")
        XCTAssertEqual(items[0].title, "Claude")
        XCTAssertEqual(items[0].modelLabel, "claude-opus-5-5")
        XCTAssertTrue(items[0].helpText.contains("claude-opus-5-5"))
        XCTAssertTrue(items[0].helpText.contains("Requested effort: high"))
        XCTAssertEqual(items[0].id, 0)
    }

    func testFileTabBypassesAgentModelAndEffortReaders() {
        var agentReads = 0
        var modelReads = 0
        var effortReads = 0
        let items = ChatTabStrip.items(ids: [8],
            file: { ChatFileTab(id: $0, project: "Fixture", path: "notes/readme.md") },
            agent: { _ in agentReads += 1; return "codex" },
            busy: { _ in true },
            modelLabel: { _ in modelReads += 1; return "gpt-5.1-codex" },
            effort: { _ in effortReads += 1; return "high" })
        XCTAssertEqual(agentReads, 0)
        XCTAssertEqual(modelReads, 0)
        XCTAssertEqual(effortReads, 0)
        XCTAssertEqual(items[0].displayTitle, "readme.md")
        XCTAssertEqual(items[0].helpText, "notes/readme.md")
        XCTAssertEqual(items[0].accessibilityText, "readme.md\nnotes/readme.md")
        XCTAssertNil(items[0].modelLabel)
        XCTAssertEqual(items[0].agent, "")
        XCTAssertFalse(items[0].busy)
        XCTAssertEqual(items[0].id, 8)
    }

    func testModelAndEffortChangesKeepIdentityAndInvalidateDetail() {
        let a = ChatTabStrip.Item(id: 4, title: "Codex", agent: "codex", busy: false,
                                 modelLabel: "gpt-5.1-codex", effort: "low")
        let b = ChatTabStrip.Item(id: 4, title: "Codex", agent: "codex", busy: false,
                                 modelLabel: "gpt-5.2-codex", effort: "high")
        XCTAssertEqual(a.id, b.id)
        XCTAssertNotEqual(a, b, "Model/detail changes must still invalidate an equatable row")
        XCTAssertNotEqual(a.helpText, b.helpText)
        XCTAssertTrue(a.helpText.contains("gpt-5.1-codex"))
        XCTAssertTrue(b.helpText.contains("gpt-5.2-codex"))
        XCTAssertTrue(b.helpText.contains("Requested effort: high"))
    }

    func testLegacyCustomUnicodeCaptionPreservesGraphemesAndRawTitle() {
        let title = "Docs e\u{301} 👩‍💻"
        let item = ChatTabStrip.Item(id: 9, title: title, agent: "codex", busy: false)
        XCTAssertEqual(Array(item.displayTitle.utf8), Array(title.utf8))
        XCTAssertEqual(Array(item.title.utf8), Array(title.utf8))
        XCTAssertTrue(item.helpText.contains(title))
        XCTAssertEqual(item.id, 9)
    }

    func testNoncontiguousTabOrderAndLegacyFileBudgetRemainExact() {
        let ids = [12, 0, 7]
        let longFile = "abcdefghijklmnopqr.md"
        let items = ChatTabStrip.items(ids: ids,
            file: { $0 == 0 ? ChatFileTab(id: 0, project: "Fixture", path: "notes/" + longFile) : nil },
            agent: { _ in "codex" }, busy: { $0 == 12 }, label: { id, _ in id == 12 ? "First" : "Second" })
        XCTAssertEqual(items.map(\.id), ids)
        XCTAssertEqual(items[1].displayTitle, "abcdefghijkl…opqr.md")
        XCTAssertEqual(items[1].title, longFile)
        XCTAssertEqual(items[1].filePath, "notes/" + longFile)
        XCTAssertTrue(items[0].busy)
        XCTAssertFalse(items[2].busy)
    }
}
