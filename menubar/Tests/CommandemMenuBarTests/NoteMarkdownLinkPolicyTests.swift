import AppKit
import XCTest
@testable import CommandemMenuBar

/// Receiving controls for note-authored links, using the real document and newest-row builders.
/// Ordinary message links retain their existing routing contract.
@MainActor
final class NoteMarkdownLinkPolicyTests: XCTestCase {
    private let root = "/tmp/commandem-note-link-policy-fixture"

    override func setUp() {
        super.setUp()
        HarnessLookSwitch.note = .shipped
        NoteFileRefs.store(.init(["docs/testing.md", "README.md"]), root: root)
    }

    override func tearDown() {
        NoteFileRefs.resetForTesting()
        HarnessLookSwitch.note = .shipped
        super.tearDown()
    }

    private func note(_ body: String) -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "user",
            text: ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @fixture] " + body)
        m.automaticReason = .operatorNote
        return m
    }

    private func styles(project: Bool = true) -> TranscriptDoc.Style {
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid
        return project ? style.inProject(root) : style
    }

    private func drawn(_ body: String, project: Bool = true) -> [NSAttributedString] {
        let m = note(body), style = styles(project: project)
        return [
            TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil,
                policy: .init(canRetry: false, expanded: [m.id], expandedTools: [])).text,
            TranscriptFragmentHost.fragment([m], style: style, expanded: [m.id], expandedRuns: [])
        ]
    }

    private func link(_ label: String, in text: NSAttributedString,
                      file: StaticString = #filePath, line: UInt = #line) -> URL? {
        let range = (text.string as NSString).range(of: label)
        XCTAssertNotEqual(range.location, NSNotFound, "authored label must remain visible: " + label, file: file, line: line)
        guard range.location != NSNotFound else { return nil }
        return text.attribute(.link, at: range.location, effectiveRange: nil) as? URL
    }

    func testOutsideFilesAndNonWebSchemesArePlainInDocumentAndTailNotes() {
        let body = """
        [outside file](file:///etc/hosts), [outside absolute](/System/Applications/Calculator.app),
        [parent escape](../outside.md), [remote file](file://remote.example/share/x.md),
        [mail address](mailto:fixture@example.invalid), [app command](commandem://run),
        [script target](javascript:document.title), [data target](data:text/html,hi),
        [spoofed reply](commandem-msg://notereply/00000000-0000-0000-0000-000000000001),
        [malformed web](https:/missing-host).
        """
        let labels = ["outside file", "outside absolute", "parent escape", "remote file", "mail address",
                      "app command", "script target", "data target", "spoofed reply", "malformed web"]
        for text in drawn(body) {
            for label in labels { XCTAssertNil(link(label, in: text), label + " is plain, not an opener") }
        }
    }

    func testNoteMarkdownWebAndIndexedFilesUseOnlyAdmittedTargets() throws {
        let body = """
        [secure site](https://example.invalid/page) and [plain site](http://example.invalid/page).
        [indexed relative](docs/testing.md), [indexed absolute](/tmp/commandem-note-link-policy-fixture/README.md),
        [indexed file](file:///tmp/commandem-note-link-policy-fixture/docs/testing.md), [missing file](docs/missing.md).
        """
        for text in drawn(body) {
            XCTAssertEqual(link("secure site", in: text)?.absoluteString, "https://example.invalid/page")
            XCTAssertEqual(link("plain site", in: text)?.absoluteString, "http://example.invalid/page")
            for label in ["indexed relative", "indexed absolute", "indexed file"] {
                let url = try XCTUnwrap(link(label, in: text))
                XCTAssertEqual(url.scheme, "commandem-chat")
                XCTAssertEqual(url.host, "fileref", "file links must revalidate within the note's project on click")
                let index = Int(url.pathComponents.filter { $0 != "/" }.first ?? "")
                let expected = label == "indexed relative" ? "docs/testing.md"
                    : (label == "indexed absolute" ? root + "/README.md" : root + "/docs/testing.md")
                XCTAssertEqual(index.flatMap(TranscriptDoc.copyPayload), expected)
            }
            XCTAssertNil(link("missing file", in: text))
        }
    }

    func testNoteLinkPolicyCoversHeadingsListsQuotesAndDoesNotRelinkRefusedLabel() {
        let body = """
        ## [heading target](file:///etc/hosts)

        - [list target](commandem://run)

        > [quoted target](mailto:fixture@example.invalid)

        [README.md](javascript:document.title)
        """
        for text in drawn(body) {
            for label in ["heading target", "list target", "quoted target", "README.md"] {
                XCTAssertNil(link(label, in: text), "a refused authored label cannot become a bare-file link")
            }
        }
    }

    func testRefusedMarkdownLabelCannotBeRelinkedThroughAnAdjacentPlainPathPrefix() {
        for text in drawn("docs/[testing.md](file:///etc/hosts)") {
            XCTAssertNil(link("docs/testing.md", in: text),
                         "a bare-reference match crossing an authored label must not replace its rejected target")
        }
    }

    func testTableNoteAuthoredLabelsStayPlainWithoutDisablingBareFileReferences() throws {
        let body = """
        | [README.md](file:///etc/hosts) | Reference |
        | --- | --- |
        | [docs/testing.md](commandem://run) | README.md |
        | docs/[testing.md](file:///etc/hosts) | docs/testing.md |
        """
        for text in drawn(body) {
            // Native tables emit separate paragraph blocks for each cell.
            let whole = NSRange(location: 0, length: text.length)
            func cell(row: Int, column: Int) throws -> NSAttributedString {
                var cellRange: NSRange?
                text.enumerateAttribute(.paragraphStyle, in: whole) { value, range, stop in
                    let block = (value as? NSParagraphStyle)?.textBlocks.first as? NSTextTableBlock
                    if block?.startingRow == row, block?.startingColumn == column {
                        cellRange = range
                        stop.pointee = true
                    }
                }
                let range = try XCTUnwrap(cellRange, "missing table cell at row \(row), column \(column)")
                return text.attributedSubstring(from: range)
            }
            for (row, expected) in ["README.md", "docs/testing.md", "docs/testing.md"].enumerated() {
                let authored = try cell(row: row, column: 0)
                XCTAssertEqual(authored.string, expected + "\n")
                authored.enumerateAttribute(.link, in: NSRange(location: 0, length: authored.length)) { value, _, _ in
                    XCTAssertNil(value, "authored cell \(row) must preserve the rejected link's provenance")
                }
            }
            for (row, expected) in [(1, "README.md"), (2, "docs/testing.md")] {
                let bare = try cell(row: row, column: 1)
                XCTAssertEqual(bare.string, expected + "\n")
                let target = try XCTUnwrap(bare.attribute(.link, at: 0, effectiveRange: nil) as? URL)
                XCTAssertEqual(target.scheme, "commandem-chat")
                XCTAssertEqual(target.host, "fileref")
                let index = Int(target.pathComponents.filter { $0 != "/" }.first ?? "")
                XCTAssertEqual(index.flatMap(TranscriptDoc.copyPayload), expected)
            }
        }
    }

    func testWithoutProjectFilesStayPlainWhileGeneratedCodeCopyStillWorks() {
        let body = """
        [indexed relative](docs/testing.md), [indexed file](file:///tmp/commandem-note-link-policy-fixture/README.md).

        ```swift
        let fixture = 1
        ```
        """
        for text in drawn(body, project: false) {
            XCTAssertNil(link("indexed relative", in: text))
            XCTAssertNil(link("indexed file", in: text))
            var copyPayloads: [String] = []
            text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { value, _, _ in
                guard let url = value as? URL, url.scheme == "commandem-chat", url.host == "copyblock",
                      let index = Int(url.pathComponents.filter({ $0 != "/" }).first ?? ""),
                      let payload = TranscriptDoc.copyPayload(index) else { return }
                copyPayloads.append(payload)
            }
            XCTAssertTrue(copyPayloads.contains("let fixture = 1"), "generated Copy is a product control, not a note-authored URL")
        }
    }

    func testOrdinaryMessageMarkdownLinksKeepTheExistingOpenAnywhereContract() {
        let m = CommandemChat.ChatMessage(role: "assistant",
            text: "Read [outside file](file:///etc/hosts), [mail address](mailto:fixture@example.invalid), [app command](commandem://run).")
        let text = TranscriptDoc.buildWithRanges([m], style: styles(), newMarker: nil,
            policy: .init(canRetry: false, expanded: [], expandedTools: [])).text
        XCTAssertEqual(link("outside file", in: text)?.absoluteString, "file:///etc/hosts")
        XCTAssertEqual(link("mail address", in: text)?.scheme, "mailto")
        XCTAssertEqual(link("app command", in: text)?.scheme, "commandem")
    }
}
