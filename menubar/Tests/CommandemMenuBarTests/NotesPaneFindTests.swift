import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class NotesPaneFindTests: ProjectPaneFindFixture {
    private func views<T: NSView>(_ type: T.Type, in root: NSView) -> [T] {
        var result: [T] = [], stack = [root]
        while let v = stack.popLast() { if let t = v as? T { result.append(t) }; stack += v.subviews }
        return result
    }
    func testMountedNotesFindNavigatesDocumentWithoutRefetchOrMutation() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("notes-find-process-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: dir) }
        let binary = dir.appendingPathComponent("fixture-cli"), journal = dir.appendingPathComponent("calls")
        let quoted = journal.path.replacingOccurrences(of: "'", with: "'\\''")
        let script = """
        #!/bin/sh
        if [ "$1" = notes ]; then
          if [ "$3" = --json ]; then
            printf 'read\n' >> '\(quoted)'
            printf '{"schema_version":1,"project":"%s","notes":[{"ts":"","text":"Alpha beta alpha"}]}\n' "$2"
            exit 0
          fi
          printf 'mutation\n' >> '\(quoted)'
        fi
        exit 1
        """
        try Data(script.utf8).write(to: binary)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let (w, _) = try mount(tab: .notes, commandemPath: binary.path)
        let deadline = Date().addingTimeInterval(2)
        while !FileManager.default.fileExists(atPath: journal.path), Date() < deadline { settle(w) }
        try click(w)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Find loaded notes…" })
        let editor = try XCTUnwrap(f.currentEditor() as? NSTextView)
        editor.insertText("alpha", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        let doc = try XCTUnwrap(views(NSTextView.self, in: w.contentView!).first {
            $0.accessibilityIdentifier() == "notes.find.document"
        })
        XCTAssertEqual(doc.string, "Alpha beta alpha")
        XCTAssertEqual(doc.selectedRange(), NSRange(location: 0, length: 5))
        try capture(w, name: "notes-find")
        try press("notes.find.next", in: w)
        XCTAssertEqual(doc.selectedRange(), NSRange(location: 11, length: 5))
        try press("notes.find.next", in: w)
        XCTAssertEqual(doc.selectedRange(), NSRange(location: 0, length: 5))
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertFalse(fields(in: w.contentView!).contains { $0.placeholderString == "Find loaded notes…" })
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\n")
    }
}
