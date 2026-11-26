import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabShortLabelIntegrationTests: XCTestCase {
    func testAutomaticProjectionUsesFriendlyModelNamesWithoutDiscardingDetail() {
        let items = ChatTabStrip.items(ids: [7, 0], agent: { $0 == 7 ? "codex" : "claude" },
            busy: { $0 == 7 }, modelLabel: { $0 == 7 ? "gpt-5.1-codex" : "claude-opus-5-5" },
            effort: { _ in "high" }, label: { _, fallback in fallback }, name: { _ in .automatic })
        XCTAssertEqual(items.map(\.displayTitle), ["GPT-5.1 Codex", "Opus 5.5"])
        XCTAssertEqual(items.map(\.title), ["Chat 1", "Chat 2"])
        XCTAssertEqual(items.map(\.id), [7, 0])
        XCTAssertTrue(items[0].busy)
        XCTAssertTrue(items[0].helpText.contains("gpt-5.1-codex"))
        XCTAssertTrue(items[1].helpText.contains("claude-opus-5-5"))
        XCTAssertTrue(items[1].helpText.contains("Requested effort: high"))
    }

    func testExplicitNamesAndAutomaticDuplicatesStayDistinct() {
        let items = ChatTabStrip.items(ids: [2, 9, 4], agent: { _ in "codex" }, busy: { _ in false },
            modelLabel: { _ in "gpt-5.1-codex" }, label: { _, _ in "Codex" },
            name: { $0 == 2 ? .custom("Release plan") : .automatic })
        XCTAssertEqual(items[0].displayTitle, "Release plan")
        XCTAssertEqual(items[0].title, "Release plan")
        XCTAssertTrue(items[0].accessibilityText.contains("Release plan"))
        XCTAssertEqual(items[1].displayTitle, "GPT-5.1 Codex")
        XCTAssertEqual(items[2].displayTitle, "GPT-5.1 Codex 2")
        XCTAssertEqual(items.map(\.id), [2, 9, 4])
        XCTAssertEqual(items.map(\.modelLabel), Array(repeating: "gpt-5.1-codex", count: 3))
    }

    func testAbsentProvenancePreservesLegacyCustomFactoryTitles() {
        let items = ChatTabStrip.items(ids: [0, 3], agent: { _ in "claude" }, busy: { _ in false },
            modelLabel: { _ in "claude-opus-5-5" }, label: { $0 == 0 ? "Release" : $1 })
        XCTAssertEqual(items.map(\.displayTitle), ["Release", "Chat 2"])
        XCTAssertEqual(items.map(\.title), ["Release", "Chat 2"])
        XCTAssertTrue(items[0].helpText.contains("claude-opus-5-5"))
    }

    func testBlankExplicitNameReturnsToAutomaticWithConsistentDetail() {
        var nameReads = 0
        let items = ChatTabStrip.items(ids: [3], agent: { _ in "codex" }, busy: { _ in false },
            label: { _, _ in "Codex" }, name: { _ in nameReads += 1; return .custom(" \n ") })
        XCTAssertEqual(nameReads, 1)
        XCTAssertEqual(items[0].title, "Codex")
        XCTAssertEqual(items[0].displayTitle, "Codex")
        XCTAssertEqual(items[0].accessibilityText, "Codex")
    }

    func testFileBypassesNameProjectionAndAllChatReaders() {
        var reads = 0
        let items = ChatTabStrip.items(ids: [6],
            file: { ChatFileTab(id: $0, project: "Fixture", path: "notes/readme.md") },
            agent: { _ in reads += 1; return "codex" }, busy: { _ in reads += 1; return true },
            modelLabel: { _ in reads += 1; return "gpt-5.1-codex" },
            effort: { _ in reads += 1; return "high" },
            label: { _, _ in reads += 1; return "custom" },
            name: { _ in reads += 1; return .automatic })
        XCTAssertEqual(reads, 0)
        XCTAssertEqual(items[0].displayTitle, "readme.md")
        XCTAssertEqual(items[0].accessibilityText, "readme.md\nnotes/readme.md")
        XCTAssertNil(items[0].shortTitle)
    }
}
