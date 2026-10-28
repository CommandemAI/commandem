import AppKit
import XCTest
@testable import CommandemMenuBar

/// Native storage-boundary controls, not a hosted SwiftUI Doc update test.
/// Each path executes the production willReplace -> storage -> didReplace
/// ordering with actual TextKit ranges and an explicit installed receipt.
@MainActor
final class ChatHistoryUnavailableNativeFenceTests: XCTestCase {
    private enum StoragePath: CaseIterable { case update, copyRebuild }
    @MainActor
    private final class Fixture {
        let viewport = ChatHistoryViewport()
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 400, height: 300))
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 400, height: 1000))
        let presentation = UUID()
        var presented = true
        var values: [CommandemChat.ChatMessage] = []
        var ranges: [UUID: NSRange] = [:]
        var receipts: [UInt64] = []
        var style = TranscriptDoc.Style(bodySize: 13, designName: "System", showSender: true,
                                         showStamp: false, agentName: "Codex")

        init() throws {
            style.foldSteps = false
            tv.isEditable = false; tv.isSelectable = true
            tv.isVerticallyResizable = true; tv.isHorizontallyResizable = false
            tv.textContainer!.lineFragmentPadding = 0
            scroll.documentView = tv
            scroll.contentView.bounds = NSRect(x: 0, y: 0, width: 400, height: 300)
            activate(presentation, reading: false)
            connect()
            try install(messages("old"), publication: 0, path: .update)
            let rows = measured()
            let row = try XCTUnwrap(rows.first(where: { $0.id == values[8].id }),
                                    "INSTRUMENT_INVALID: initial native row not installed")
            scroll.contentView.scroll(to: NSPoint(x: 0, y: row.minY + 5))
            scroll.reflectScrolledClipView(scroll.contentView)
            let frame = try viewport.snapshotForAdoption()
            XCTAssertEqual(frame.evidence.anchorID, values[8].id,
                           "INSTRUMENT_INVALID: actual initial reading frame")
            XCTAssertEqual(receipts, [0])
        }
        func messages(_ label: String) -> [CommandemChat.ChatMessage] {
            (0..<40).map { n in
                var value = CommandemChat.ChatMessage(role: "assistant",
                    text: (0..<5).map { "Synthetic \(label) saved row \(n), line \($0)." }.joined(separator: "\n"),
                    historical: true)
                value.id = UUID(uuidString: String(format: "00000000-0000-0000-0007-%012d", n + 1))!
                value.sourceID = "fence-row-\(n)"; value.recordRevision = label
                return value
            }
        }
        func activate(_ id: UUID, reading: Bool) {
            viewport.activate(presentation: id, browsing: reading,
                isPresented: { [weak self] in self?.presented == true }, callbacks: .init())
        }
        func connect() {
            viewport.connect(tv, rowsNow: { [unowned self] in self.measured() },
                idsNow: { [unowned self] in self.values.map(\.id) }, selectionIDsNow: { [] })
        }
        func measured() -> [TranscriptReaderOracle.Row] {
            ReadingAnchor.docRows(tv: tv, ranges: ranges, document: scroll.documentView!)
        }
        func prepare(reading: Bool = true) throws {
            activate(presentation, reading: reading)
            let frame = try viewport.snapshotForAdoption()
            try viewport.preparePublication(frame, nextIDs: values.map(\.id), nextPublication: 1)
        }
        func install(_ next: [CommandemChat.ChatMessage], publication: UInt64, path: StoragePath) throws {
            // BOTH actual Doc storage paths execute this refusal point before
            // storage, ranges, key or installed-document receipt mutation.
            let mutation = try viewport.willReplace(nextIDs: next.map(\.id), nextPublication: publication)
            let built = TranscriptDoc.buildWithRanges(next, style: style, newMarker: nil)
            switch path {
            case .update: tv.textStorage!.setAttributedString(built.text)
            case .copyRebuild:
                let copy = NSMutableAttributedString(attributedString: built.text)
                tv.textStorage!.setAttributedString(copy)
            }
            values = next; ranges = built.ranges
            let container = tv.textContainer!, manager = tv.layoutManager!
            container.containerSize = NSSize(width: 400, height: CGFloat.greatestFiniteMagnitude)
            manager.ensureLayout(for: container)
            tv.setFrameSize(NSSize(width: 400, height: ceil(manager.usedRect(for: container).height)))
            viewport.didReplace(mutation, publication: publication)
            receipts.append(publication)
        }
        func close() { viewport.disconnect(tv) }
        func assertRefusesKeepingInstalled(_ next: [CommandemChat.ChatMessage], publication: UInt64,
                                          path: StoragePath, file: StaticString = #filePath, line: UInt = #line) {
            let oldText = tv.string, oldIDs = values.map(\.id), oldRanges = ranges, oldReceipts = receipts
            XCTAssertThrowsError(try install(next, publication: publication, path: path), file: file, line: line) { error in
                XCTAssertEqual(error as? ChatHistoryViewport.Failure, .unavailable, file: file, line: line)
            }
            XCTAssertEqual(tv.string, oldText, file: file, line: line)
            XCTAssertEqual(values.map(\.id), oldIDs, file: file, line: line)
            XCTAssertEqual(ranges, oldRanges, file: file, line: line)
            XCTAssertEqual(receipts, oldReceipts, file: file, line: line)
            XCTAssertTrue(tv.enclosingScrollView === scroll, file: file, line: line)
            XCTAssertTrue(tv.isSelectable, file: file, line: line)
            let selection = NSRange(location: 0, length: min(8, tv.string.utf16.count))
            tv.setSelectedRange(selection)
            XCTAssertEqual(tv.selectedRange(), selection, file: file, line: line)
        }
    }

    func testHealthyPreparedTargetActuallyChangesStorageAndReceipt() throws {
        let f = try Fixture(); defer { f.close() }
        let old = f.tv.string
        try f.prepare()
        try f.install(f.messages("new"), publication: 1, path: .update)
        XCTAssertNotEqual(f.tv.string, old, "INSTRUMENT_INVALID: healthy target did not reach native storage")
        XCTAssertEqual(f.receipts, [0, 1])
        XCTAssertEqual(f.viewport.currentToken?.publication, 1)
    }

    func testUnavailablePendingTargetRefusesBeforeBothStoragePathsEvenAfterReconnect() throws {
        for path in StoragePath.allCases {
            let f = try Fixture(); defer { f.close() }
            try f.prepare()
            f.viewport.blockUnavailableReadingReplacement()
            f.viewport.invalidateNavigation(); f.viewport.deactivate()
            f.viewport.disconnect(f.tv); f.connect()
            XCTAssertNil(f.viewport.currentToken)
            f.assertRefusesKeepingInstalled(f.messages("new"), publication: 1, path: path)
        }
    }

    func testAlreadyInstalledTargetIsNotRolledBackAndFutureCopyRefuses() throws {
        let f = try Fixture(); defer { f.close() }
        try f.prepare()
        try f.install(f.messages("new"), publication: 1, path: .update)
        XCTAssertEqual(f.receipts, [0, 1])
        XCTAssertTrue(f.tv.string.contains("new saved row"))
        f.viewport.blockUnavailableReadingReplacement(); f.viewport.deactivate()
        f.assertRefusesKeepingInstalled(f.messages("later"), publication: 1, path: .copyRebuild)
        XCTAssertTrue(f.tv.string.contains("new saved row"), "Installed target remains readable; no rollback")
    }

    func testNilTokenBeforeAdapterLatchRefusesReadingAndPendingPublications() throws {
        for reading in [true, false] {
            let f = try Fixture(); defer { f.close() }
            if reading { f.activate(f.presentation, reading: true) }
            else { try f.prepare(reading: false) } // pending alone must fence
            f.presented = false // currentToken nil BEFORE any explicit block call
            XCTAssertNil(f.viewport.currentToken)
            f.assertRefusesKeepingInstalled(f.messages("new"), publication: 1, path: .update)
        }
    }

    func testBlockSurvivesSamePresentationButNewPresentationCanInstall() throws {
        let f = try Fixture(); defer { f.close() }
        f.viewport.blockUnavailableReadingReplacement()
        f.viewport.invalidateNavigation(); f.viewport.deactivate()
        f.viewport.disconnect(f.tv); f.connect()
        f.activate(f.presentation, reading: false)
        f.assertRefusesKeepingInstalled(f.messages("new"), publication: 0, path: .update)
        let different = UUID()
        f.activate(different, reading: false)
        try f.install(f.messages("new"), publication: 0, path: .update)
        XCTAssertEqual(f.viewport.currentToken?.presentation, different)
        XCTAssertEqual(f.receipts, [0, 0])
        XCTAssertTrue(f.tv.string.contains("new saved row"))
    }

    func testNeverReadingInactiveRetainsLegacyNilMutation() throws {
        let viewport = ChatHistoryViewport()
        XCTAssertNil(try viewport.willReplace(nextIDs: [], nextPublication: 0))
        viewport.activate(presentation: UUID(), browsing: false, isPresented: { false }, callbacks: .init())
        XCTAssertNil(try viewport.willReplace(nextIDs: [], nextPublication: 0),
                     "A genuinely nonreading missing token retains the ordinary fallback")
    }
}
