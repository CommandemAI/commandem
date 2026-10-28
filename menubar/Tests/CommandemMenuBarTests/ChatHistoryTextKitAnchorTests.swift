import AppKit
import XCTest
@testable import CommandemMenuBar

/// Actual TextKit ranges and owned NSScrollView geometry, no NSApp/window,
/// provider, prefs write, desired SwiftUI-frame observation or owner HID.
@MainActor
final class ChatHistoryTextKitAnchorTests: XCTestCase {
    private func message(_ n: Int) -> CommandemChat.ChatMessage {
        var value = CommandemChat.ChatMessage(role: "assistant",
            text: (0..<5).map { "Synthetic saved row \(n), line \($0)." }.joined(separator: "\n"),
            historical: true)
        value.id = UUID(uuidString: String(format: "00000000-0000-0000-0005-%012d", n + 100))!
        value.sourceID = "synthetic-row-\(n)"; value.recordRevision = "r1"
        return value
    }
    private func measured(_ tv: NSTextView, ranges: [UUID: NSRange], scroll: NSScrollView) -> [TranscriptReaderOracle.Row] {
        ReadingAnchor.docRows(tv: tv, ranges: ranges, document: scroll.documentView!)
    }
    private func install(_ messages: [CommandemChat.ChatMessage], in tv: NSTextView,
                         style: TranscriptDoc.Style) -> [UUID: NSRange] {
        let built = TranscriptDoc.buildWithRanges(messages, style: style, newMarker: nil)
        tv.textStorage!.setAttributedString(built.text)
        let container = tv.textContainer!, manager = tv.layoutManager!
        container.containerSize = NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude)
        manager.ensureLayout(for: container)
        tv.setFrameSize(NSSize(width: 400, height: ceil(manager.usedRect(for: container).height)))
        return built.ranges
    }
    private func waitForCompletion(_ value: () -> Bool, bound: TimeInterval = 2) {
        // A bounded synchronous native lifecycle wait, not a performance claim.
        let end = Date().addingTimeInterval(bound)
        while !value(), Date() < end { RunLoop.main.run(until: Date().addingTimeInterval(0.01)) }
    }

    func testActualTextKitPrependDiscriminatesUnrestoredOffsetAndPreservesCurrentReader() throws {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let storage = NSTextStorage(), manager = NSLayoutManager()
        let container = NSTextContainer(containerSize: NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(manager); manager.addTextContainer(container)
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000), textContainer: container)
        tv.isEditable = false; tv.isSelectable = true; tv.isVerticallyResizable = true
        tv.isHorizontallyResizable = false
        scroll.documentView = tv
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System", showSender: true, showStamp: false,
                                         agentName: "Codex")
        style.foldSteps = false
        var values = (0..<40).map(message)
        var ranges: [UUID: NSRange] = [:]
        let viewport = ChatHistoryViewport(), presentation = UUID()
        var completions: [(HistoryReadingWindow.Token, Bool)] = []
        var callbacks = ChatHistoryViewport.Callbacks()
        callbacks.restored = { token, preserved in completions.append((token, preserved)) }
        viewport.activate(presentation: presentation, browsing: false, isPresented: { true }, callbacks: callbacks)
        viewport.connect(tv, rowsNow: { self.measured(tv, ranges: ranges, scroll: scroll) },
            idsNow: { values.map(\.id) }, selectionIDsNow: { [] })
        defer { viewport.disconnect(tv) }
        let initial = try viewport.willReplace(nextIDs: values.map(\.id), nextPublication: 0)
        ranges = install(values, in: tv, style: style)
        viewport.didReplace(initial, publication: 0)
        let originalRows = measured(tv, ranges: ranges, scroll: scroll)
        let row = try XCTUnwrap(originalRows.first(where: { $0.id == values[8].id }))
        scroll.contentView.scroll(to: NSPoint(x: 0, y: row.minY + 5))
        scroll.reflectScrolledClipView(scroll.contentView)
        let before = try viewport.snapshotForAdoption()
        XCTAssertEqual(before.evidence.anchorID, values[8].id, "INSTRUMENT_INVALID: actual reader admission")
        let clip = scroll.contentView.bounds
        let anchor = try TranscriptReaderOracle.capture(originalRows, origin: clip.minY, height: clip.height)
        XCTAssertTrue(try TranscriptReaderOracle.preserves(anchor, rows: originalRows, origin: clip.minY, height: clip.height))
        viewport.activate(presentation: presentation, browsing: true, isPresented: { true }, callbacks: callbacks)
        let next = (-24..<36).map(message)
        XCTAssertTrue(before.evidence.visibleIDs.isSubset(of: Set(next.map(\.id))))
        XCTAssertTrue(before.evidence.requiredCoverageIDs.isSubset(of: Set(next.map(\.id))))
        try viewport.preparePublication(before, nextIDs: next.map(\.id), nextPublication: 1)
        let mutation = try viewport.willReplace(nextIDs: next.map(\.id), nextPublication: 1)
        values = next; ranges = install(values, in: tv, style: style)
        let shifted = measured(tv, ranges: ranges, scroll: scroll), shiftedClip = scroll.contentView.bounds
        XCTAssertFalse(try TranscriptReaderOracle.preserves(anchor, rows: shifted,
            origin: shiftedClip.minY, height: shiftedClip.height),
            "UNRESTORED_PREPEND must genuinely move the anchor before the actual native restore runs")
        viewport.didReplace(mutation, publication: 1)
        waitForCompletion { !completions.isEmpty }
        let completion = try XCTUnwrap(completions.last, "Actual bounded native restore must complete")
        XCTAssertEqual(completions.count, 1)
        XCTAssertTrue(completion.1, "Actual Oracle, not ReadingAnchor.restore return value, decides preservation")
        XCTAssertEqual(completion.0.presentation, presentation)
        XCTAssertEqual(completion.0.publication, 1)
        let after = scroll.contentView.bounds
        XCTAssertTrue(try TranscriptReaderOracle.preserves(anchor, rows: measured(tv, ranges: ranges, scroll: scroll),
            origin: after.minY, height: after.height, tolerance: 2))
        XCTAssertEqual(Set(ranges.keys), Set(next.map(\.id)))
    }
}
