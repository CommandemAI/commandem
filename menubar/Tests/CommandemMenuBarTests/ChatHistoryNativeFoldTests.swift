import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Exercises the real representable and its actual attributed-link delegate.
/// The shared fixture carries surrogate text and exact saved-history kinds.
/// Pure TranscriptDoc.build(expandedRuns:) tests cannot prove this UI path.
@MainActor
final class ChatHistoryNativeFoldTests: XCTestCase {
    private struct WireFixture: Decodable {
        let rows: [HistoryPageWire.Row]
        enum CodingKeys: String, CodingKey { case rows = "wire_rows" }
    }

    @MainActor private final class FoldState: ObservableObject {
        @Published var expandedRuns = Set<UUID>()
        @Published var details: SavedToolDetails.Fragment?
        var runCalls: [UUID] = []
        var bodyFoldCalls: [UUID] = []
        func toggleRun(_ id: UUID) {
            runCalls.append(id)
            if !expandedRuns.insert(id).inserted { expandedRuns.remove(id) }
        }
    }

    private struct Root: View {
        let messages: [CommandemChat.ChatMessage]
        @ObservedObject var state: FoldState
        var body: some View {
            ScrollView {
                // Dedicated run state must never toggle body expansion.
                TranscriptDocView(messages: messages, fontSizeName: "100",
                    fontDesignName: "System", newMarker: nil,
                    expanded: [], onToggleFold: { state.bodyFoldCalls.append($0) },
                    expandedRuns: state.expandedRuns, onToggleRun: { id in
                        state.runCalls.append(id)
                        if let rows = TranscriptDoc.savedRunDetailsMessages(id, messages: messages, newMarker: nil) {
                            state.details = SavedToolDetails.Fragment(messages: rows, initialRecordID: id)
                        }
                    },
                    historyUnfoldToolRuns: false)
                    .frame(maxWidth: .infinity)
            }
        }
    }

    private func messages() throws -> [CommandemChat.ChatMessage] {
        let root = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let fixture = try JSONDecoder().decode(WireFixture.self,
            from: Data(contentsOf: root.appendingPathComponent("testdata/chat-history-real-sequence.json")))
        return try ChatHistoryRows.messages(fixture.rows, preserving: [])
    }

    private func descendants(_ view: NSView) -> [NSView] {
        [view] + view.subviews.flatMap(descendants)
    }

    /// Bounded owned AppKit work; no external process polling or sleeps.
    private func pumpUntil(_ condition: () -> Bool) -> Bool {
        let end = Date().addingTimeInterval(3)
        while !condition(), Date() < end {
            RunLoop.main.run(until: min(end, Date().addingTimeInterval(0.01)))
        }
        return condition()
    }

    private func runLink(in text: NSAttributedString, head: UUID) -> (URL, Int)? {
        var found: (URL, Int)?
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { value, range, stop in
            guard let url = value as? URL, let hit = TranscriptDoc.parseLink(url),
                  hit.action == "toolrun", hit.id == head else { return }
            found = (url, range.location)
            stop.pointee = true
        }
        return found
    }

    private func count(_ needle: String, in text: String) -> Int {
        text.components(separatedBy: needle).count - 1
    }

    func testActualReasoningRunLinkDeliversBoundedDetailsWithoutBodyFoldState() throws {
        guard TestPrefsOverride.active == nil, !AutoScrollLiveProbe.enabled else {
            XCTFail("INSTRUMENT_INVALID: native fold control requires private test defaults")
            return
        }
        _ = NSApplication.shared // never activate or make the window key
        let suite = "commandem.history.native-fold." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        defaults.set("block", forKey: ChatAppearancePrefs.longUserStyleKey)
        let source = try messages(), state = FoldState()
        let host = NSHostingView(rootView: AnyView(EmptyView()))
        host.frame = NSRect(x: 0, y: 0, width: 640, height: 360)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
            backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        defer {
            host.rootView = AnyView(EmptyView())
            window.contentView = nil
            window.orderOut(nil)
        }
        host.rootView = AnyView(Root(messages: source, state: state).defaultAppStorage(defaults))
        window.contentView = host
        window.setIsVisible(true)
        host.layoutSubtreeIfNeeded()
        let mounted = pumpUntil {
            self.descendants(host).contains { view in
                guard let text = view as? NSTextView, !text.isEditable else { return false }
                return text.textStorage?.string.contains("7 reasoning steps") == true
            }
        }
        XCTAssertTrue(mounted, "The real history sequence must mount its collapsed reasoning group before link delivery")
        guard mounted else { return }
        let candidates = descendants(host).compactMap { $0 as? NSTextView }.filter {
            !$0.isEditable && $0.textStorage?.string.contains("7 reasoning steps") == true
        }
        XCTAssertEqual(candidates.count, 1, "Exactly one actual settled document owns the run link")
        let text = try XCTUnwrap(candidates.first)
        let coordinator = try XCTUnwrap(text.delegate as? TranscriptDocView.Coordinator)
        XCTAssertEqual(coordinator.historyMessageIDs, source.map(\.id))
        XCTAssertEqual(Set(source.map(\.sourceID)).count, 25)
        let readable = [4, 7, 10, 13, 16, 19]
        let parts = readable.flatMap { index in
            source[index].text.components(separatedBy: "\n").map(ThinkingPresentation.text)
        }
        let initial = try XCTUnwrap(text.textStorage).string
        for part in parts { XCTAssertFalse(initial.contains(part)) }
        let open = try XCTUnwrap(runLink(in: try XCTUnwrap(text.textStorage), head: source[4].id),
            "Use the URL actually emitted by the renderer, not a constructed test URL")
        XCTAssertTrue(coordinator.textView(text, clickedOnLink: open.0, at: open.1))
        XCTAssertTrue(pumpUntil { state.details != nil }, "Actual native run link must deliver a bounded snapshot")
        let details = try XCTUnwrap(state.details)
        XCTAssertEqual(details.allSourceIDs, Array(source[2..<23]).map(\.id))
        XCTAssertTrue(SavedToolDetails.State(fragment: details).visibleRecords.contains { $0.id == source[4].id })
        for index in readable {
            let record = try XCTUnwrap(details.records.first { $0.id == source[index].id })
            let body = record.excerpt ?? record.summary
            for line in source[index].text.components(separatedBy: "\n") {
                XCTAssertEqual(count(ThinkingPresentation.text(line), in: body), 1)
            }
            XCTAssertFalse(body.contains("**"))
        }
        let compact = try XCTUnwrap(text.textStorage).string
        XCTAssertTrue(compact.contains("7 reasoning steps"))
        for part in parts { XCTAssertFalse(compact.contains(part)) }
        XCTAssertEqual(state.runCalls, [source[4].id])
        XCTAssertTrue(state.expandedRuns.isEmpty)
        XCTAssertTrue(state.bodyFoldCalls.isEmpty)
        XCTAssertEqual(coordinator.historyMessageIDs, source.map(\.id))
        // This fixture deliberately records delivery instead of opening a real
        // modal. Offscreen details rendering and paging are separate controls.
        state.details = nil
        XCTAssertEqual(try XCTUnwrap(text.textStorage).string, compact)

    }
}
