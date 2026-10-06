import XCTest
@testable import CommandemMenuBar

/// Compact captions bound the strip without discarding the title or tab identity
/// needed to distinguish conversations and files in hover/accessibility detail.
@MainActor
final class ChatTabCaptionTests: XCTestCase {
    func testScrollTargetCarriesTheNewSelectionWithListChanges() {
        let before = ChatTabStrip.ScrollTarget(ids: [0, 3], selected: 0)
        let added = ChatTabStrip.ScrollTarget(ids: [0, 3, 7], selected: 7)
        let selected = ChatTabStrip.ScrollTarget(ids: [0, 3], selected: 3)
        let closed = ChatTabStrip.ScrollTarget(ids: [0, 7], selected: 7)
        XCTAssertNotEqual(before, added)
        XCTAssertNotEqual(before, selected)
        XCTAssertNotEqual(added, closed)
        XCTAssertEqual(added.selected, 7)
        XCTAssertEqual(closed.selected, 7)
    }

    func testChatCaptionsChangeOnlyAboveTwentyCharacters() {
        let cases = [
            ("abcdefghijklmnopqrs", "abcdefghijklmnopqrs"),
            ("abcdefghijklmnopqrst", "abcdefghijklmnopqrst"),
            ("abcdefghijklmnopqrstu", "abcdefghijklmnopqrs…"),
        ]
        for (title, expected) in cases {
            let item = ChatTabStrip.Item(id: 7, title: title, agent: "codex", busy: false)
            XCTAssertEqual(item.displayTitle, expected)
            XCTAssertLessThanOrEqual(item.displayTitle.count, 20)
            XCTAssertEqual(item.title, title)
            XCTAssertEqual(item.id, 7)
        }
    }

    func testFileCaptionsKeepTheSuffixAboveTwentyCharacters() {
        let cases = [
            ("abcdefghijklmnop.md", "abcdefghijklmnop.md"),
            ("abcdefghijklmnopq.md", "abcdefghijklmnopq.md"),
            ("abcdefghijklmnopqr.md", "abcdefghijkl…opqr.md"),
        ]
        for (title, expected) in cases {
            let path = "docs/" + title
            let item = ChatTabStrip.Item(id: 4, title: title, agent: "", busy: false,
                                        filePath: path)
            XCTAssertEqual(item.displayTitle, expected)
            XCTAssertLessThanOrEqual(item.displayTitle.count, 20)
            XCTAssertEqual(item.title, title)
            XCTAssertEqual(item.filePath, path)
            XCTAssertEqual(item.helpText, path)
            XCTAssertEqual(item.accessibilityText, title + " · " + path)
            XCTAssertEqual(item.id, 4)
        }
    }

    func testCaptionsDoNotSplitEmojiOrCombiningCharacters() {
        for character in ["👨‍👩‍👧‍👦", "e\u{301}"] {
            XCTAssertEqual(character.count, 1)
            let title = String(repeating: character, count: 21)
            let chat = ChatTabStrip.Item(id: 2, title: title, agent: "claude", busy: false)
            XCTAssertEqual(chat.displayTitle, String(repeating: character, count: 19) + "…")
            XCTAssertEqual(chat.displayTitle.count, 20)
            XCTAssertEqual(Array(chat.title.utf8), Array(title.utf8))

            let filename = String(repeating: character, count: 18) + ".md"
            let file = ChatTabStrip.Item(id: 3, title: filename, agent: "", busy: false,
                                        filePath: "notes/" + filename)
            XCTAssertEqual(file.displayTitle, String(repeating: character, count: 12)
                           + "…" + String(repeating: character, count: 4) + ".md")
            XCTAssertEqual(file.displayTitle.count, 20)
            XCTAssertEqual(Array(file.title.utf8), Array(filename.utf8))
        }
    }

    func testDisplayWhitespaceIsNormalizedWithoutChangingTheFullTitle() {
        let title = "  Keep\t  every\n detail  "
        let item = ChatTabStrip.Item(id: 8, title: title, agent: "codex", busy: false)
        XCTAssertEqual(item.displayTitle, "Keep every detail")
        XCTAssertEqual(item.title, title)
        XCTAssertEqual(item.helpText, title + " · Codex")
        XCTAssertEqual(item.accessibilityText, title + " · Codex")
    }

    func testFileCaptionWhitespaceDoesNotChangeTheFilenameOrPath() {
        let filename = "  caption  test\tfile.md  "
        let path = "notes/" + filename
        let item = ChatTabStrip.Item(id: 2, title: filename, agent: "", busy: false,
                                    filePath: path)
        XCTAssertEqual(item.displayTitle, "caption test file.md")
        XCTAssertEqual(item.displayTitle.count, 20)
        XCTAssertEqual(item.title, filename)
        XCTAssertEqual(item.filePath, path)
        XCTAssertEqual(item.helpText, path)
        XCTAssertEqual(item.accessibilityText, filename + " · " + path)
    }

    func testProviderAndWorkingStatusDoNotConsumeTheCaptionBudget() {
        let title = "abcdefghijklmnopqrstu"
        let cases = [("claude", false, "Claude"), ("codex", true, "Codex · working"),
                     ("api:Example", true, "Example API · working")]
        for (agent, busy, detail) in cases {
            let item = ChatTabStrip.Item(id: 5, title: title, agent: agent, busy: busy)
            XCTAssertEqual(item.displayTitle, "abcdefghijklmnopqrs…")
            XCTAssertEqual(item.helpText, title + " · " + detail)
            XCTAssertEqual(item.accessibilityText, title + " · " + detail)
            XCTAssertEqual(item.agent, agent)
            XCTAssertEqual(item.busy, busy)
            XCTAssertEqual(item.id, 5)
        }
    }

    func testItemsPreserveFullTitlesPathsAndNoncontiguousIds() {
        let ids = [0, 4, 9]
        let filename = "conversation-caption-regression-tests.swift"
        let path = "menubar/Tests/" + filename
        let title = "Preserve the complete conversation title when compacting the tab caption"
        let items = ChatTabStrip.items(ids: ids,
                                       file: { $0 == 4 ? ChatFileTab(id: 4, project: "P", path: path) : nil },
                                       agent: { _ in "codex" }, busy: { _ in true },
                                       label: { id, fallback in id == 9 ? title : fallback })
        XCTAssertEqual(items.map(\.id), ids)
        XCTAssertEqual(items.map(\.title), ["Chat 1", filename, title])
        XCTAssertEqual(items[1].filePath, path)
        XCTAssertEqual(items[1].helpText, path)
        XCTAssertEqual(items[1].agent, "")
        XCTAssertFalse(items[1].busy)
        XCTAssertEqual(items[2].helpText, title + " · Codex · working")
        XCTAssertTrue(items.allSatisfy { $0.displayTitle.count <= 20 })
        XCTAssertEqual(items.map(\.id), ids, "reading captions must not retarget the tabs")
    }

    func testDistinctFullTitlesRemainDistinctWhenCaptionsMatch() {
        let first = ChatTabStrip.Item(id: 3, title: "abcdefghijklmnopqrs first task",
                                     agent: "codex", busy: false)
        let second = ChatTabStrip.Item(id: 3, title: "abcdefghijklmnopqrs second task",
                                      agent: "codex", busy: false)
        XCTAssertEqual(first.displayTitle, second.displayTitle)
        XCTAssertNotEqual(first, second, "full title changes must still invalidate the tab pill")
        XCTAssertNotEqual(first.helpText, second.helpText)
        XCTAssertNotEqual(first.accessibilityText, second.accessibilityText)
    }

    func testConversationLabelKeepsTheFullFirstUserLine() throws {
        let title = "Keep e\u{301} and the full first user line available beyond the compact caption"
        let chat = CommandemChat()
        chat.messages = [.init(role: "assistant", text: "Earlier assistant content"),
                         .init(role: "user", text: "  " + title + "  \nFurther instructions"),
                         .init(role: "user", text: "A later task")]
        let label = try XCTUnwrap(ChatTabStrip.conversationLabel(chat))
        XCTAssertEqual(Array(label.utf8), Array(title.utf8))
        let item = ChatTabStrip.Item(id: 6, title: label, agent: "codex", busy: true)
        XCTAssertEqual(item.title, title)
        XCTAssertEqual(item.displayTitle.count, 20)
        XCTAssertEqual(item.helpText, title + " · Codex · working")
    }

    func testConversationLabelRejectsWhitespaceOnlyMessages() {
        let chat = CommandemChat()
        for text in ["", "   ", "\t", "\n", "\r\n", " \t\n\t "] {
            chat.messages = [.init(role: "user", text: text)]
            XCTAssertNil(ChatTabStrip.conversationLabel(chat), "whitespace is not a conversation title")
        }
    }
}
