import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ActivityPaneFindTests: ProjectPaneFindFixture {
    func testVisibleProjectionAndHiddenFieldsHaveOppositeOutcomes() {
        let e = CommandemHistory.Entry(ts: "2026-10-01T12:00:00Z", project: "HiddenProject", event: "check_failed", detail: .init(exitCode: 97531, ok: false))
        XCTAssertEqual(ActivityPaneView.filtered([e], query: "CHECK FAILED", allProjects: false).count, 1)
        XCTAssertEqual(ActivityPaneView.filtered([e], query: "check_failed", allProjects: false).count, 0)
        XCTAssertEqual(ActivityPaneView.filtered([e], query: "97531", allProjects: true).count, 0)
        XCTAssertEqual(ActivityPaneView.filtered([e], query: "HiddenProject", allProjects: false).count, 0)
        XCTAssertEqual(ActivityPaneView.filtered([e], query: "hiddenproject", allProjects: true).count, 1)
        XCTAssertEqual(ActivityPaneView.filtered([e], query: "", allProjects: false).count, 1)
        XCTAssertEqual(ActivityPaneView.filtered([e], query: formatShortTime(e.ts), allProjects: false).count, 1)
    }
    func testDocumentPreservesDayStatusOrderAndBoundsAfterFiltering() {
        let a = CommandemHistory.Entry(ts: "2026-10-01T12:00:00Z", project: "Demo", event: "check_failed", detail: .init(exitCode: 1, ok: true))
        let b = CommandemHistory.Entry(ts: "2026-10-01T13:00:00Z", project: "Demo", event: "finished", detail: nil)
        let doc = ActivityPaneView.document([a, b], allProjects: true)
        let text = String(doc.text.characters)
        XCTAssertTrue(text.contains("✓  Demo  check failed"), "explicit ok overrides an event-name inference")
        XCTAssertTrue(text.contains(formatShortTime(a.ts)))
        XCTAssertTrue(text.contains(groupEntriesByDay([a])[0].label))
        XCTAssertLessThan(text.range(of: "check failed")!.lowerBound, text.range(of: "finished")!.lowerBound)
        let huge = CommandemHistory.Entry(ts: a.ts, project: "Demo", event: String(repeating: "x", count: DisplaySlice.cap + 1), detail: nil)
        let capped = ActivityPaneView.document([a, huge], allProjects: false)
        XCTAssertEqual(capped.hidden, 1)
        XCTAssertLessThan(String(capped.text.characters).count, DisplaySlice.cap)
        let rowOverhead = ("•  " + "\n    " + formatShortTime(a.ts) + "\n\n").count
        let boundary = CommandemHistory.Entry(ts: a.ts, project: "Demo",
            event: String(repeating: "x", count: DisplaySlice.cap - rowOverhead), detail: nil)
        let boundaryDoc = ActivityPaneView.document([boundary], allProjects: false)
        XCTAssertLessThanOrEqual(String(boundaryDoc.text.characters).count, DisplaySlice.cap,
                                 "day headings participate in the document budget")
        XCTAssertEqual(boundaryDoc.hidden, 1)
    }
    private func documentText(_ w: NSWindow) throws -> String? {
        var queue: [Any] = [try XCTUnwrap(w.contentView)], seen = Set<ObjectIdentifier>()
        while !queue.isEmpty {
            guard let object = queue.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let ax = object as? any NSAccessibilityProtocol {
                let probe = (ax.accessibilityValue() as? String ?? ax.accessibilityLabel() ?? ax.accessibilityTitle() ?? "")
                if probe.contains("check failed") || probe.contains("completed") || probe.contains("No activity") || probe.contains("history command failed") {
                    if ax.accessibilityRole() == .staticText { return probe }
                }
                if ax.accessibilityIdentifier() == "activity.find.document" {
                    return ax.accessibilityValue() as? String ?? ax.accessibilityLabel() ?? ax.accessibilityTitle() ?? ""
                }
                queue += ax.accessibilityChildren() ?? []
                queue += ax.accessibilityContents() ?? []
                queue += ax.accessibilityChildrenInNavigationOrder() ?? []
            } else {
                let ax: AnyObject = object
                if ax.accessibilityIdentifier?() == "activity.find.document" {
                    return object.accessibilityAttributeValue(.value) as? String ?? ax.accessibilityLabel?() ?? ax.accessibilityTitle?() ?? ""
                }
                queue += ax.accessibilityChildren?() ?? []
            }
            queue += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let v = object as? NSView { queue += v.subviews }
        }
        return nil
    }
    private func awaitDocument(_ w: NSWindow, matching: (String) -> Bool) throws -> String {
        let deadline = Date().addingTimeInterval(3)
        repeat {
            if let text = try documentText(w), matching(text) { return text }
            settle(w)
        } while Date() < deadline
        let text = try XCTUnwrap(documentText(w), "actual activity document must exist")
        XCTAssertTrue(matching(text), "native label must agree with the displayed filter")
        return text
    }
    func testMountedActivityFilterDoesNotRefetch() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("activity-find-process-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let binary = dir.appendingPathComponent("fixture-cli"), journal = dir.appendingPathComponent("reads")
        let quoted = journal.path.replacingOccurrences(of: "'", with: "'\\''")
        let name = "pane-find-fixture-" + UUID().uuidString
        let script = """
        #!/bin/sh
        if [ "$#" -eq 4 ] && [ "$1" = history ] && [ "$2" = --json ] && [ "$3" = --limit ] && [ "$4" = 200 ]; then
          printf 'history\n' >> '\(quoted)'
          printf '{"ts":"2026-10-01T12:00:00Z","project":"%s","event":"check_failed"}\n{"ts":"2026-10-01T13:00:00Z","project":"%s","event":"completed"}\n' '\(name)' '\(name)'
          exit 0
        fi
        exit 1
        """
        try Data(script.utf8).write(to: binary)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let (w, _) = try mount(tab: .activity, commandemPath: binary.path, projectName: name)
        let deadline = Date().addingTimeInterval(2)
        while !FileManager.default.fileExists(atPath: journal.path), Date() < deadline { settle(w) }
        try click(w)
        _ = try awaitDocument(w) { $0.contains("check failed") && $0.contains("completed") }
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        let f = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter loaded activity…" })
        let editor = try XCTUnwrap(f.currentEditor() as? NSTextView)
        editor.insertText("failed", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        XCTAssertEqual(f.stringValue, "failed")
        _ = try awaitDocument(w) { $0.contains("check failed") && !$0.contains("completed") }
        try capture(w, name: "activity-find")
        w.makeFirstResponder(w.contentView); settle(w)
        XCTAssertNil(f.currentEditor())
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        XCTAssertNotNil(f.currentEditor())
        XCTAssertEqual(f.stringValue, "failed")
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertFalse(fields(in: w.contentView!).contains { $0.placeholderString == "Filter loaded activity…" })
        _ = try awaitDocument(w) { $0.contains("check failed") && $0.contains("completed") }
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "history\n")
    }
}
