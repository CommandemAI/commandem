import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Privacy guardrail redesign, section 4: "Paste from the system clipboard is
/// owner_composed; the app cannot know what the owner copied and must not
/// pretend to." Nothing pinned it: the provenance tests were enum-level and no
/// test put text into the real composer text view.
///
/// These mount the real ComposerField, read a body from a pasteboard into its
/// NSTextView (the same native insertion Paste performs, from a private
/// pasteboard so the owner's clipboard is never touched), flush through the
/// real coordinator the way a send does, and ask the provenance what a send
/// would declare.
@MainActor
final class ComposerPasteAuthorshipTests: XCTestCase {
    private final class Draft { var value = "" }
    private struct Fixture {
        let window: NSWindow
        let editor: ComposerTextView
        let coordinator: ComposerField.Coordinator
        let draft: Draft
        func close() {
            editor.invalidateFocusPublication()
            window.contentView = nil
            window.orderOut(nil)
            window.close()
        }
    }
    private let key = "paste-authorship-pane"
    private var pasteboards: [NSPasteboard] = []

    override func setUp() async throws {
        try await super.setUp()
        ComposerDraftProvenance.resetForTesting()
    }

    override func tearDown() async throws {
        for board in pasteboards { board.releaseGlobally() }
        pasteboards = []
        ComposerDraftProvenance.resetForTesting()
        try await super.tearDown()
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    /// The pane's own binding, statement for statement (ChatComposerViews,
    /// pinned by testThePaneRoutesTheTextViewThroughTheSameSetter).
    private func mount() throws -> Fixture {
        _ = NSApplication.shared
        let draft = Draft()
        let key = self.key
        let binding = Binding<String>(
            get: { draft.value },
            set: { value in
                ComposerDraftProvenance.typed(key: key, text: value, previous: draft.value)
                draft.value = value
            })
        let field = ComposerField(text: binding, placeholder: "Write a message", isEnabled: true, onSend: {})
        let host = NSHostingView(rootView: field)
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 80)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        host.layoutSubtreeIfNeeded()
        let editor = try XCTUnwrap(descendants(host).compactMap { $0 as? ComposerTextView }.first)
        let coordinator = try XCTUnwrap(editor.delegate as? ComposerField.Coordinator)
        return Fixture(window: window, editor: editor, coordinator: coordinator, draft: draft)
    }

    /// Native paste insertion from a private pasteboard at the caret.
    private func paste(_ body: String, into editor: ComposerTextView) throws {
        let board = NSPasteboard(name: NSPasteboard.Name("commandem-test-paste-" + UUID().uuidString))
        pasteboards.append(board)
        board.clearContents()
        XCTAssertTrue(board.setString(body, forType: .string))
        editor.setSelectedRange(NSRange(location: (editor.string as NSString).length, length: 0))
        XCTAssertTrue(editor.readSelection(from: board, type: .string), "the text view refused the pasted body")
    }

    private let body = "Synthetic note copied from the terminal\nreach dana@example.org about invoice 42\n"

    func testAPastedBodyInAnEmptyComposerIsOwnerComposed() throws {
        let f = try mount()
        defer { f.close() }
        try paste(body, into: f.editor)
        XCTAssertEqual(f.editor.string, body)
        f.coordinator.flush(f.editor)
        XCTAssertEqual(f.draft.value, body, "the pasted body reaches the draft through the text view's binding")
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: f.draft.value), .ownerComposed,
                       "a paste from the clipboard is the owner's own text (design section 4)")
    }

    func testAPasteAfterTypingIsStillOwnerComposed() throws {
        let f = try mount()
        defer { f.close() }
        f.editor.insertText("Please file this: ", replacementRange: f.editor.selectedRange())
        f.coordinator.flush(f.editor)
        try paste(body, into: f.editor)
        f.coordinator.flush(f.editor)
        XCTAssertEqual(f.draft.value, "Please file this: " + body)
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: f.draft.value), .ownerComposed)
    }

    /// Control: the same body is NOT the owner's when the app put it there, and
    /// a paste on top of app-inserted text does not launder it.
    func testAppInsertedTextStaysRelayedEvenWithAPasteOnTop() throws {
        let f = try mount()
        defer { f.close() }
        f.draft.value = body // a teed draft: assigned directly, never through the text view
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: f.draft.value), .ownerRelayed,
                       "text the app inserted is not owner-typed")
        f.editor.string = body // what updateNSView does with an app-side draft
        try paste("and the owner pasted this after it", into: f.editor)
        f.coordinator.flush(f.editor)
        XCTAssertEqual(f.draft.value, body + "and the owner pasted this after it")
        XCTAssertEqual(ComposerDraftProvenance.authorship(key: key, draft: f.draft.value), .ownerRelayed,
                       "a paste on top of inserted text must not turn the whole draft into the owner's")
    }

    /// The fixture's binding is only evidence if the pane uses the same one.
    func testThePaneRoutesTheTextViewThroughTheSameSetter() throws {
        let source = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/ChatComposerViews.swift")
        let text = try String(contentsOf: source, encoding: .utf8)
        let field = try XCTUnwrap(text.range(of: "ComposerField(text: Binding("))
        let window = text[field.lowerBound...].prefix(700)
        XCTAssertTrue(window.contains("ComposerDraftProvenance.typed(key: chatNamespace, text: value, previous: draft)"),
                      "the composer's text-view binding must record what the text view pushed")
        XCTAssertTrue(window.contains("draft = value"))
        XCTAssertEqual(text.components(separatedBy: "ComposerDraftProvenance.typed(").count - 1, 1,
                       "only the text view's binding may mark a draft as owner-typed")
    }
}
