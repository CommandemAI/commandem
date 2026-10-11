import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class LogPaneFindTests: ProjectPaneFindFixture {
    func testLoadedTailFilterFindsEarlierMatchBeforeDisplayCap() {
        let lines = ["CrItIcAl signal"] + Array(repeating: String(repeating: "x", count: 200), count: 1000)
        let doc = LogPaneView.logDocText(lines, query: "critical")
        XCTAssertEqual(doc.text, "CrItIcAl signal")
        XCTAssertEqual(doc.hiddenLines, 0)
    }
    func testNoMatchAndClearingPreserveLoadedOrder() {
        let lines = ["Alpha", "beta", "Alpha twice"]
        XCTAssertEqual(LogPaneView.logDocText(lines, query: "missing").text, "")
        XCTAssertEqual(LogPaneView.logDocText(lines, query: "ALPHA").text, "Alpha\nAlpha twice")
        XCTAssertEqual(LogPaneView.logDocText(lines, query: "").text, lines.joined(separator: "\n"))
        XCTAssertEqual(lines, ["Alpha", "beta", "Alpha twice"])
    }
    func testMountedLogFindFocusesFilterAndEscapeClosesWithoutRefetch() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("log-find-process-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let binary = dir.appendingPathComponent("fixture-cli"), journal = dir.appendingPathComponent("reads")
        let quoted = journal.path.replacingOccurrences(of: "'", with: "'\\''")
        let script = "#!/bin/sh\nif [ \"$1\" = log ]; then\n printf 'log\\n' >> '\(quoted)'\n printf 'INFO ready\\nERROR failed\\n'\n exit 0\nfi\nexit 1\n"
        try Data(script.utf8).write(to: binary)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let (w, _) = try mount(tab: .log, commandemPath: binary.path)
        let deadline = Date().addingTimeInterval(2)
        while !FileManager.default.fileExists(atPath: journal.path), Date() < deadline { settle(w) }
        try click(w)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter loaded log lines…" })
        let editor = try XCTUnwrap(f.currentEditor() as? NSTextView)
        editor.insertText("error", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        XCTAssertEqual(f.stringValue, "error")
        w.makeFirstResponder(w.contentView); settle(w)
        XCTAssertNil(f.currentEditor())
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        XCTAssertNotNil(f.currentEditor())
        XCTAssertEqual(f.stringValue, "error")
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertFalse(fields(in: w.contentView!).contains { $0.placeholderString == "Filter loaded log lines…" })
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "log\n")
    }
}
