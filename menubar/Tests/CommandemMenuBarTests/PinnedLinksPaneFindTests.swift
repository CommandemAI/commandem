import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class PinnedLinksPaneFindTests: ProjectPaneFindFixture {
    private func documents(in root: NSView) -> [NSTextView] {
        var found: [NSTextView] = [], pending = [root]
        while let view = pending.popLast() {
            if let text = view as? NSTextView, text.accessibilityIdentifier() == "links.find.document" { found.append(text) }
            pending += view.subviews
        }
        return found
    }

    private func fixture(secondary: Bool = false,
                         links: [String] = ["https://alpha.example/docs", "https://beta.example/status", "https://alpha.example/issues"]) throws -> (Window, URL, URL, URL) {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("links-find-fixture-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let binary = dir.appendingPathComponent("fixture-cli"), journal = dir.appendingPathComponent("calls"), payload = dir.appendingPathComponent("payload")
        let q: (String) -> String = { "'" + $0.replacingOccurrences(of: "'", with: "'\\''") + "'" }
        let name = "pane-find-links-fixture-" + UUID().uuidString
        let json = try XCTUnwrap(String(data: JSONSerialization.data(withJSONObject: ["manifest": ["pinned_links": links]]), encoding: .utf8))
        let script = """
        #!/bin/sh
        if [ "$1" = manifest ] && [ "$2" = '\(name)' ]; then
          if [ "$3" = --json ] && [ "$#" = 3 ]; then
            printf 'read\n' >> \(q(journal.path))
            printf '%s\n' \(q(json))
            exit 0
          fi
          if [ "$3" = --write ] && [ "$#" = 3 ]; then
            printf 'write\n' >> \(q(journal.path))
            /bin/cat > \(q(payload.path))
            exit 0
          fi
        fi
        printf 'unexpected\n' >> \(q(journal.path))
        exit 1
        """
        try Data(script.utf8).write(to: binary)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let (window, _) = try mount(tab: .links, secondary: secondary, commandemPath: binary.path, projectName: name)
        let deadline = Date().addingTimeInterval(3)
        while !FileManager.default.fileExists(atPath: journal.path), Date() < deadline { settle(window) }
        settle(window)
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\n", "exact initial project/argv admitted by pinned fixture")
        return (window, dir, journal, payload)
    }

    func testFixtureCloseUnregistersOwnedChatsAndPreservesUnrelatedChat() throws {
        let registry = ChatRegistry.shared
        let unrelatedProject = "links-cleanup-unrelated-" + UUID().uuidString
        let unrelatedKey = ChatRegistry.chatTabKey(paneKey: unrelatedProject, tab: 1)
        let unrelated = registry.chat(project: unrelatedProject, key: unrelatedKey, agent: "codex")
        defer { registry.closeChatTab(namespace: unrelatedKey) }
        let (_, key) = try mount(tab: .files)
        let project = ChatRegistry.projectName(forPaneKey: key)
        let owned = try XCTUnwrap(registry.existingChat(project: project, key: key, agent: "claude"))
        XCTAssertTrue(registry.allChats().contains { $0.chat === owned })
        XCTAssertTrue(registry.existingChat(project: unrelatedProject, key: unrelatedKey, agent: "codex") === unrelated)

        closeOwnedWindowsAndChats()

        XCTAssertFalse(registry.allChats().contains { $0.chat === owned },
                       "closing a fixture must release its exact registry controller, not only stop it")
        XCTAssertTrue(registry.existingChat(project: unrelatedProject, key: unrelatedKey, agent: "codex") === unrelated,
                      "fixture teardown must never reset unrelated registry state")
    }

    func testPrimaryLinksFindFiltersLoadedURLsWithoutRefetchOrWrite() throws {
        try verifyFind(secondary: false)
    }
    func testSecondaryLinksFindFiltersLoadedURLsWithoutRefetchOrWrite() throws {
        try verifyFind(secondary: true)
    }
    private func verifyFind(secondary: Bool) throws {
        let (window, dir, journal, _) = try fixture(secondary: secondary)
        defer { try? FileManager.default.removeItem(at: dir) }
        try click(window)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(window), in: window))
        settle(window)
        let field = try XCTUnwrap(fields(in: window.contentView!).first { $0.placeholderString == "Filter pinned URLs…" })
        let editor = try XCTUnwrap(field.currentEditor() as? NSTextView)
        editor.insertText("ALPHA", replacementRange: NSRange(location: 0, length: 0)); settle(window)
        let document = try XCTUnwrap(documents(in: window.contentView!).first)
        XCTAssertTrue(document.string.contains("https://alpha.example/docs"))
        XCTAssertTrue(document.string.contains("https://alpha.example/issues"))
        XCTAssertFalse(document.string.contains("https://beta.example/status"))
        try capture(window, name: secondary ? "links-find-secondary" : "links-find-primary")
        window.makeFirstResponder(nil)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(window), in: window)); settle(window)
        XCTAssertEqual(field.stringValue, "ALPHA")
        let refocused = try XCTUnwrap(field.currentEditor() as? NSTextView)
        refocused.selectAll(nil); refocused.insertText("absent", replacementRange: refocused.selectedRange()); settle(window)
        XCTAssertTrue(documents(in: window.contentView!).isEmpty, "no-match state must not retain the unfiltered document")
        refocused.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(window)
        XCTAssertFalse(fields(in: window.contentView!).contains { $0.placeholderString == "Filter pinned URLs…" })
        XCTAssertTrue(try XCTUnwrap(documents(in: window.contentView!).first).string.contains("https://beta.example/status"))
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\n")
    }

    func testDocumentRemoveActivatesOriginalURLAfterFiltering() throws {
        let (window, dir, journal, payload) = try fixture()
        defer { try? FileManager.default.removeItem(at: dir) }
        try click(window)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(window), in: window)); settle(window)
        let field = try XCTUnwrap(fields(in: window.contentView!).first { $0.placeholderString == "Filter pinned URLs…" })
        let editor = try XCTUnwrap(field.currentEditor() as? NSTextView)
        editor.insertText("issues", replacementRange: NSRange(location: 0, length: 0)); settle(window)
        let document = try XCTUnwrap(documents(in: window.contentView!).first)
        var remove: (URL, Int)?
        document.textStorage?.enumerateAttribute(.link, in: NSRange(location: 0, length: document.string.utf16.count)) { value, range, _ in
            if let url = value as? URL, url.path.hasPrefix("/remove/") { remove = (url, range.location) }
        }
        let action = try XCTUnwrap(remove)
        XCTAssertEqual(document.delegate?.textView?(document, clickedOnLink: action.0, at: action.1), true)
        let deadline = Date().addingTimeInterval(3)
        while !FileManager.default.fileExists(atPath: payload.path), Date() < deadline { settle(window) }
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: payload)) as? [String: [String]])
        XCTAssertEqual(object["pinned_links"], ["https://alpha.example/docs", "https://beta.example/status"])
        while (try? String(contentsOf: journal, encoding: .utf8)) != "read\nwrite\nread\n", Date() < deadline { settle(window) }
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\nwrite\nread\n")
    }

    func testMountedPagesReachEveryFilteredURLWithoutRefetchOrWrite() throws {
        let values = (0..<70).map { "https://fixture.invalid/matching-\($0)" }
        let (window, dir, journal, _) = try fixture(links: values)
        defer { try? FileManager.default.removeItem(at: dir) }
        try click(window)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(window), in: window)); settle(window)
        let field = try XCTUnwrap(fields(in: window.contentView!).first { $0.placeholderString == "Filter pinned URLs…" })
        let editor = try XCTUnwrap(field.currentEditor() as? NSTextView)
        editor.insertText("MATCHING", replacementRange: NSRange(location: 0, length: 0)); settle(window)
        func displayed() throws -> String { try XCTUnwrap(documents(in: window.contentView!).first).string }
        XCTAssertTrue(try displayed().contains("matching-0  "))
        XCTAssertFalse(try displayed().contains("matching-69"))
        try press("links.find.next", in: window)
        XCTAssertTrue(try displayed().contains("matching-32  "))
        try press("links.find.next", in: window)
        XCTAssertTrue(try displayed().contains("matching-69  "))
        try press("links.find.previous", in: window)
        XCTAssertTrue(try displayed().contains("matching-32  "))
        try press("links.find.previous", in: window)
        XCTAssertTrue(try displayed().contains("matching-0  "))
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\n")
    }

    func testEnterPinsDraftWhileFindQueryRemainsLocal() throws {
        let (window, dir, journal, payload) = try fixture()
        defer { try? FileManager.default.removeItem(at: dir) }
        try click(window)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(window), in: window)); settle(window)
        let query = try XCTUnwrap(fields(in: window.contentView!).first { $0.placeholderString == "Filter pinned URLs…" })
        let editor = try XCTUnwrap(query.currentEditor() as? NSTextView)
        editor.insertText("ALPHA", replacementRange: NSRange(location: 0, length: 0)); settle(window)
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\n")
        let draft = try XCTUnwrap(fields(in: window.contentView!).first { $0.placeholderString == "Add a URL…" })
        draft.selectText(nil); settle(window)
        let draftEditor = try XCTUnwrap(draft.currentEditor() as? NSTextView)
        draftEditor.insertText("https://gamma.example/new", replacementRange: draftEditor.selectedRange())
        draftEditor.doCommand(by: #selector(NSResponder.insertNewline(_:))); settle(window)
        let deadline = Date().addingTimeInterval(3)
        while !FileManager.default.fileExists(atPath: payload.path), Date() < deadline { settle(window) }
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: payload)) as? [String: [String]])
        XCTAssertEqual(object["pinned_links"], ["https://alpha.example/docs", "https://beta.example/status", "https://alpha.example/issues", "https://gamma.example/new"])
        XCTAssertEqual(query.stringValue, "ALPHA")
        XCTAssertEqual(draft.stringValue, "")
    }
}
