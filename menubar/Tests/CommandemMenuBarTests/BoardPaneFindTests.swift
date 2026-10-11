import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class BoardPaneFindTests: ProjectPaneFindFixture {
    private func message(_ id: String, from: String = "Worker", to: String = "Demo",
                         kind: String = "note", body: String = "Ready",
                         at: String = "2026-08-27T12:00:00Z", read: Bool = false) -> CommandemBoard.Message {
        .init(id: id, from: from, to: to, kind: kind, body: body, at: at, read: read)
    }
    private func text(_ messages: [CommandemBoard.Message], query: String = "") -> String {
        String(BoardPaneView.boardDocText(messages, me: "Demo", query: query).text.characters)
    }
    private func entry(_ id: String, stage: String = "delivered", summary: String = "Observed",
                       body: String? = nil, reply: String? = nil) -> MessagingHistory.Entry {
        .init(id: id, record_id: id, source: "announce", project: "Demo", from: "Worker", to: "Demo",
              at: "2026-08-27T12:00:00Z", stage: stage, summary: summary,
              store: "announce_receipts/\(id).json", reply_to: reply, link_status: "not_recorded",
              body: body, body_truncated: false, acknowledgement: false)
    }
    private func report(_ entries: [MessagingHistory.Entry], scope: String = "Demo", privacy: String = "standard",
                        bodies: Bool = false) -> MessagingHistory.Report {
        .init(schema_version: 1, scope: scope, entries: entries,
              coverage: [.init(source: "announce", records: entries.count, invalid: 1, duplicates: 2,
                               unavailable: true, truncated: true, retention: "fixture")],
              omitted: 3, privacy: "metadata only; unknown delivery", privacy_mode: privacy,
              bodies_included: bodies, content_notice: "Peer claims are unverified", limits: ["No provider consumption proof"])
    }
    private func historyText(_ report: MessagingHistory.Report, showBodies: Bool = false,
                             query: String = "") -> String {
        String(MessagingHistory.doc(report, showBodies: showBodies, query: query).characters)
    }
    private func documentText(in root: NSView, identifier: String) -> String? {
        var pending: [Any] = [root], seen = Set<ObjectIdentifier>()
        var identified: [String] = [], fallback: [String] = []
        func retain(_ values: [String], id: String?, isStaticText: Bool) {
            if id == identifier { identified += values.filter { !$0.isEmpty } }
            // Default-query baseline lacks only the additive document ID;
            // initial canary publication must still succeed before endpoint RED.
            if isStaticText {
                fallback += values.filter { $0.contains("Alpha signal") || $0.contains("Beta signal") }
            }
        }
        while !pending.isEmpty, seen.count < 1000 {
            guard let object = pending.removeFirst() as? NSObject,
                  seen.insert(ObjectIdentifier(object)).inserted else { continue }
            if let ax = object as? any NSAccessibilityProtocol {
                retain([ax.accessibilityTitle(), ax.accessibilityLabel(), ax.accessibilityValue() as? String,
                        (ax.accessibilityValue() as? NSAttributedString)?.string].compactMap { $0 },
                       id: ax.accessibilityIdentifier(), isStaticText: ax.accessibilityRole() == .staticText)
                pending += ax.accessibilityChildren() ?? []
                pending += ax.accessibilityContents() ?? []
            } else {
                let ax: AnyObject = object
                let value = object.accessibilityAttributeValue(.value)
                retain([ax.accessibilityTitle?(), ax.accessibilityLabel?(), value as? String,
                        (value as? NSAttributedString)?.string].compactMap { $0 },
                       id: ax.accessibilityIdentifier?(), isStaticText: ax.accessibilityRole?() == .staticText)
                pending += ax.accessibilityChildren?() ?? []
            }
            pending += object.accessibilityAttributeValue(.children) as? [Any] ?? []
            if let view = object as? NSView { pending += view.subviews }
        }
        let values = identified.isEmpty ? fallback : identified
        return values.isEmpty ? nil : values.joined(separator: "\n")
    }
    @discardableResult private func awaitDocument(_ w: NSWindow, identifier: String,
        file: StaticString = #filePath, line: UInt = #line,
        matching predicate: (String) -> Bool) -> String {
        let deadline = Date().addingTimeInterval(3)
        var text = documentText(in: w.contentView!, identifier: identifier)
        while text.map(predicate) != true, Date() < deadline {
            settle(w)
            text = documentText(in: w.contentView!, identifier: identifier)
        }
        XCTAssertTrue(text.map(predicate) == true,
                      "actual native document must satisfy bounded publication/projection predicate",
                      file: file, line: line)
        return text ?? ""
    }

    func testMessagesMatchDisplayedHeaderAndFoldedBodyWithoutInventingHiddenHits() throws {
        let target = message("hidden-identifier", from: "", to: "Destination", kind: "handoff", body: "Alpha ready")
        let other = message("other", from: "Elsewhere", to: "Other", body: "Unrelated", at: "not-a-time")
        let shown = text([target])
        let stampRange = try XCTUnwrap(shown.range(of: #"\d{2}-\d{2} \d{2}:\d{2}"#, options: .regularExpression))
        for query in ["YOU", "destination", "HANDOFF", "alpha", String(shown[stampRange])] {
            let filtered = text([target, other], query: query)
            XCTAssertTrue(filtered.contains("Alpha ready"), "visible query \(query) must match")
            XCTAssertFalse(filtered.contains("Unrelated"), "unrelated row must not survive \(query)")
        }
        for query in ["hidden-identifier", "2026-08-27T12", "missing"] {
            XCTAssertEqual(text([target], query: query), "", "unrendered identity/raw timestamp cannot match")
        }
        XCTAssertEqual(text([message("plain", body: "Ready")], query: "note"), "", "default note kind is not displayed")
        let folded = message("fold", body: String(repeating: "x", count: DisplaySlice.rowCap + 100) + "HiddenSuffixCanary")
        XCTAssertFalse(text([folded]).contains("HiddenSuffixCanary"))
        XCTAssertEqual(text([folded], query: "HiddenSuffixCanary"), "", "body beyond the visible fold cannot match")
        XCTAssertTrue(text([folded], query: "chars").contains("chars"), "the visible fold notice is searchable")
    }

    func testMessagesFilterBeforeTotalBudgetAndCountMatchingOmissions() {
        let filler = String(repeating: "z", count: DisplaySlice.rowCap)
        let earlier = message("early", body: "Earlier Needle", read: true)
        let messages = (0..<20).map { message("new-\($0)", body: "Filler " + filler) } + [earlier]
        XCTAssertFalse(text(messages).contains("Earlier Needle"), "control: old row falls outside the ordinary display budget")
        let filtered = BoardPaneView.boardDocText(messages, me: "Demo", query: "NEEDLE")
        XCTAssertEqual(String(filtered.text.characters).components(separatedBy: "\n").last, "Earlier Needle")
        XCTAssertEqual(filtered.hidden, 0, "nonmatching records do not consume the matching budget")
        XCTAssertFalse(filtered.text.runs.contains { $0.foregroundColor == .accentColor }, "read styling is preserved")
        let matching = (0..<20).map { message("match-\($0)", body: "Needle \($0) " + filler) }
        let bounded = BoardPaneView.boardDocText(matching, me: "Demo", query: "needle")
        XCTAssertGreaterThan(bounded.hidden, 0)
        XCTAssertTrue(String(bounded.text.characters).contains("Needle 0"), "newest matching record remains")
        XCTAssertLessThan(String(bounded.text.characters).count, DisplaySlice.cap + DisplaySlice.rowCap)
    }

    func testMessagesClearPreservesOrderAndValuesWhileNoMatchIsEmpty() {
        let messages = [message("new", body: "Newer alpha"), message("old", body: "Older alpha", read: true)]
        let retained = messages
        let defaultText = text(messages)
        XCTAssertEqual(text(messages, query: ""), defaultText)
        XCTAssertEqual(text(messages, query: "unmatched"), "")
        let filtered = text(messages, query: "ALPHA")
        let old = filtered.range(of: "Older alpha"), new = filtered.range(of: "Newer alpha")
        XCTAssertNotNil(old); XCTAssertNotNil(new)
        if let old, let new { XCTAssertLessThan(old.lowerBound, new.lowerBound) }
        XCTAssertEqual(messages, retained)
    }

    func testHistoryBodyQueryRequiresChoiceStandardWireAdmissionAndVisibleFold() {
        let e = entry("record", body: "VisibleBodyCanary " + String(repeating: "x", count: DisplaySlice.rowCap) + "HiddenSuffixCanary")
        let standard = report([e], bodies: true)
        XCTAssertEqual(historyText(standard, query: "VisibleBodyCanary"), "", "Excerpts off must not match bodies")
        XCTAssertTrue(historyText(standard, showBodies: true, query: "visiblebodycanary").contains("VisibleBodyCanary"))
        XCTAssertEqual(historyText(standard, showBodies: true, query: "HiddenSuffixCanary"), "", "folded suffix remains hidden")
        XCTAssertEqual(historyText(report([e], bodies: false), showBodies: true, query: "VisibleBodyCanary"), "")
        for mode in ["strict", "incognito", "unknown"] {
            XCTAssertEqual(historyText(report([e], privacy: mode, bodies: true), showBodies: true,
                                       query: "VisibleBodyCanary"), "", "\(mode) cannot admit body search")
        }
    }

    func testHistoryVisibleMetadataKeepsOriginalRecordAndReplyLinksAndEvidence() throws {
        let child = entry("child", summary: "Distinct Needle", reply: "parent")
        let parent = entry("parent", stage: "finding", summary: "Unrelated parent")
        let original = report([child, parent])
        let retained = original
        let filtered = MessagingHistory.doc(original, query: "NEEDLE")
        let shown = String(filtered.characters)
        XCTAssertTrue(shown.contains("Distinct Needle"))
        XCTAssertFalse(shown.contains("Unrelated parent"))
        XCTAssertTrue(shown.contains("Accepted for delivery"))
        XCTAssertFalse(shown.contains("Explicit ACK recorded"), "query cannot upgrade a delivery observation")
        XCTAssertTrue(filtered.runs.contains { $0.link == MessagingHistory.recordURL("child") })
        XCTAssertTrue(filtered.runs.contains { $0.link == MessagingHistory.recordURL("parent") },
                      "reply reference uses the original report even when its parent row does not match")
        let link = try XCTUnwrap(filtered.runs.compactMap { $0.link }.first { MessagingHistory.selectedID($0) == "child" })
        let selected = original.entries.first { $0.id == MessagingHistory.selectedID(link) }
        XCTAssertEqual(selected, child)
        XCTAssertEqual(MessagingHistory.sourceURL(try XCTUnwrap(selected))?.lastPathComponent, "child.json")
        XCTAssertEqual(original, retained)
        let coverage = MessagingHistory.coverageText(original)
        XCTAssertTrue(coverage.contains("1 invalid")); XCTAssertTrue(coverage.contains("2 duplicate"))
        XCTAssertTrue(coverage.contains("unavailable")); XCTAssertTrue(coverage.contains("bounded window"))
        XCTAssertTrue(coverage.contains("3 older matching records omitted")); XCTAssertTrue(coverage.contains("Legacy ACKs"))
        XCTAssertEqual(historyText(original, query: ""), historyText(original))
        XCTAssertEqual(historyText(original, query: "missing"), "")
    }

    func testHistoryFiltersBeforeRecordAndLayoutBudgetsWithHonestOmission() {
        let newer = (0..<510).map { entry("new-\($0)", summary: "Ordinary newer record") }
        let older = entry("older", summary: "Earlier Needle")
        let loaded = report(newer + [older])
        XCTAssertFalse(historyText(loaded).contains("Earlier Needle"), "control: ordinary capped document omits it")
        let filtered = historyText(loaded, query: "NEEDLE")
        XCTAssertTrue(filtered.contains("Earlier Needle"))
        XCTAssertFalse(filtered.contains("Ordinary newer record"))
        XCTAssertFalse(filtered.contains("omitted by display budget"), "nonmatches do not count as display omissions")
        let many = report((0..<510).map { entry("match-\($0)", summary: "Needle " + String(repeating: "x", count: 400)) })
        let bounded = historyText(many, query: "needle")
        XCTAssertTrue(bounded.contains("matching records omitted by display budget"))
        XCTAssertLessThan(bounded.count, DisplaySlice.cap + 100)
    }

    func testMountedBoardFindPreservesDraftAndOnlyInitialReadAndMarkRead() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("board-find-process-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: dir) }
        let binary = dir.appendingPathComponent("fixture-cli"), journal = dir.appendingPathComponent("calls")
        let quoted = journal.path.replacingOccurrences(of: "'", with: "'\\''")
        let name = "pane-find-fixture-" + UUID().uuidString
        let script = """
        #!/bin/sh
        if [ "$1" = board ] && [ "$2" = '\(name)' ]; then
          if [ "$3" = --json ] && [ "$#" = 3 ]; then
            printf 'read\n' >> '\(quoted)'
            printf '{"scope":"%s","messages":[{"id":"alpha","from":"Worker","to":"%s","body":"Alpha signal","at":"2026-08-27T12:00:00Z"},{"id":"beta","from":"Elsewhere","to":"%s","body":"Beta signal","at":"2026-08-27T12:00:00Z"}]}\n' "$2" "$2" "$2"
            exit 0
          fi
          if [ "$3" = --unread ] && [ "$4" = --mark-read ] && [ "$#" = 4 ]; then
            printf 'mark-read\n' >> '\(quoted)'
            exit 0
          fi
          printf 'unexpected-board\n' >> '\(quoted)'
        elif [ "$1" = tell ]; then
          printf 'mutation\n' >> '\(quoted)'
        else
          printf 'unexpected-request\n' >> '\(quoted)'
        fi
        exit 1
        """
        try Data(script.utf8).write(to: binary)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: binary.path)
        let (w, _) = try mount(tab: .board, commandemPath: binary.path, projectName: name)
        let deadline = Date().addingTimeInterval(3)
        while (try? String(contentsOf: journal, encoding: .utf8)) != "read\nmark-read\n", Date() < deadline { settle(w) }
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\nmark-read\n", "validated initial operations are required")
        awaitDocument(w, identifier: "board.find.messages.document") {
            $0.contains("Alpha signal") && $0.contains("Beta signal")
        }
        let draft = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString?.hasPrefix("Addressed handoff to ") == true })
        w.makeFirstResponder(draft); settle(w)
        let draftEditor = try XCTUnwrap(draft.currentEditor() as? NSTextView)
        draftEditor.insertText("Unsent private draft", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        try click(w)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        let filter = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter loaded board records…" })
        let editor = try XCTUnwrap(filter.currentEditor() as? NSTextView)
        editor.insertText("alpha", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        XCTAssertEqual(filter.stringValue, "alpha")
        XCTAssertEqual(draft.stringValue, "Unsent private draft")
        awaitDocument(w, identifier: "board.find.messages.document") {
            $0.contains("Alpha signal") && !$0.contains("Beta signal")
        }
        w.makeFirstResponder(w.contentView); settle(w)
        XCTAssertNil(filter.currentEditor())
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        XCTAssertEqual(filter.stringValue, "alpha"); XCTAssertNotNil(filter.currentEditor())
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertFalse(fields(in: w.contentView!).contains { $0.placeholderString == "Filter loaded board records…" })
        XCTAssertEqual(draft.stringValue, "Unsent private draft")
        awaitDocument(w, identifier: "board.find.messages.document") {
            $0.contains("Alpha signal") && $0.contains("Beta signal")
        }
        XCTAssertEqual(try String(contentsOf: journal, encoding: .utf8), "read\nmark-read\n")
    }

    func testMountedHistoryMetadataProjectionRefreshesWithoutTransport() throws {
        _ = NSApplication.shared
        let name = "pane-find-history-fixture-" + UUID().uuidString
        let key = ChatRegistry.storageKey(for: name, secondary: false)
        ChatRegistry.shared.viewState(for: name, secondary: false).tab = .board
        let model = CommandemModel(); model.commandemPath = "/usr/bin/false"
        let preview = report([entry("alpha", summary: "Alpha signal"), entry("beta", summary: "Beta signal")], scope: name)
        let view = BoardPaneView(project: name, model: model, previewHistory: preview, findPaneKey: key)
            .background(PaneMarker(id: FindShortcutController.Pane.project(name, secondary: false).markerID))
            .environment(\.accessibilityEnabled, true)
        let w = Window(contentRect: NSRect(x: -10000, y: -10000, width: 900, height: 600),
                       styleMask: [.titled], backing: .buffered, defer: false)
        w.isReleasedWhenClosed = false; w.animationBehavior = .none
        w.contentView = NSHostingView(rootView: view)
        defer {
            w.orderOut(nil); w.contentView = nil; w.close()
            for preference in UserDefaults.standard.dictionaryRepresentation().keys where preference.contains(name) {
                UserDefaults.standard.removeObject(forKey: preference)
            }
        }
        MainWindowRegistry.shared.add(w); w.makeKeyAndOrderFront(nil); settle(w)
        awaitDocument(w, identifier: "board.find.history.document") {
            $0.contains("Alpha signal") && $0.contains("Beta signal")
        }
        try click(w)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        let filter = try XCTUnwrap(fields(in: w.contentView!).first { $0.placeholderString == "Filter loaded board records…" })
        let editor = try XCTUnwrap(filter.currentEditor() as? NSTextView)
        editor.insertText("alpha", replacementRange: NSRange(location: 0, length: 0)); settle(w)
        XCTAssertEqual(filter.stringValue, "alpha")
        awaitDocument(w, identifier: "board.find.history.document") {
            $0.contains("Alpha signal") && !$0.contains("Beta signal")
        }
        w.makeFirstResponder(w.contentView); settle(w)
        XCTAssertNil(FindShortcutController.shared.handle(try commandF(w), in: w)); settle(w)
        XCTAssertEqual(filter.stringValue, "alpha"); XCTAssertNotNil(filter.currentEditor())
        editor.doCommand(by: #selector(NSResponder.cancelOperation(_:))); settle(w)
        XCTAssertFalse(fields(in: w.contentView!).contains { $0.placeholderString == "Filter loaded board records…" })
        awaitDocument(w, identifier: "board.find.history.document") {
            $0.contains("Alpha signal") && $0.contains("Beta signal")
        }
        try capture(w, name: "board-history-find")
        XCTAssertEqual(preview.entries.count, 2)
        XCTAssertFalse(preview.bodies_included == true, "sample is metadata-only; no body admission or physical picker claim")
    }
}
