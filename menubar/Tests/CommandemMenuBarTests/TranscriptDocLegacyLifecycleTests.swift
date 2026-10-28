import AppKit
import XCTest
@testable import CommandemMenuBar

// AUTHORED ONLY. One synchronous actual lifecycle positive/opposite control.
// No NSWindow or async ownership/deinit path, and no production timer changes.
@MainActor
final class TranscriptDocLegacyLifecycleTests: XCTestCase {
    private struct Fixture {
        let scroll: NSScrollView
        let tv: TranscriptDocView.HistoryMountTextView
        let coordinator: TranscriptDocView.Coordinator
    }

    private func makeFixture() -> Fixture {
        let storage = NSTextStorage()
        let layout = NSLayoutManager()
        let container = NSTextContainer(size: NSSize(width: 420, height: CGFloat.greatestFiniteMagnitude))
        container.widthTracksTextView = true
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        let tv = TranscriptDocView.HistoryMountTextView(
            frame: NSRect(x: 0, y: 0, width: 420, height: 4000), textContainer: container)
        tv.textContainerInset = .zero
        tv.isEditable = false
        tv.isSelectable = true
        tv.isVerticallyResizable = false
        tv.isHorizontallyResizable = false
        let coordinator = TranscriptDocView.Coordinator()
        tv.delegate = coordinator
        var text = "", ranges: [UUID: NSRange] = [:]
        for index in 0..<160 {
            let line = "fixture row \(index): bounded plain text\n"
            let id = UUID(uuidString: String(format: "00000000-0000-0000-0004-%012d", index))!
            ranges[id] = NSRange(location: (text as NSString).length,
                                 length: (line as NSString).length - 1)
            text += line
        }
        storage.setAttributedString(NSAttributedString(string: text,
            attributes: [.font: NSFont.monospacedSystemFont(ofSize: 14, weight: .regular)]))
        coordinator.ranges = ranges
        layout.ensureLayout(for: container)
        tv.setFrameSize(NSSize(width: 420, height: max(2000, layout.usedRect(for: container).maxY + 160)))
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 420, height: 220))
        scroll.hasVerticalScroller = false
        scroll.hasHorizontalScroller = false
        scroll.documentView = tv
        scroll.layoutSubtreeIfNeeded()
        return Fixture(scroll: scroll, tv: tv, coordinator: coordinator)
    }

    private func move(_ scroll: NSScrollView, to y: CGFloat) {
        scroll.contentView.scroll(to: NSPoint(x: 0, y: y))
        scroll.reflectScrolledClipView(scroll.contentView)
    }

    func testLiveAbsentSeamRestoresAndActualDismantleRefusesEveryQueuedPass() throws {
        for dismantle in [false, true] {
            let fixture = makeFixture()
            let scroll = fixture.scroll, tv = fixture.tv, coordinator = fixture.coordinator
            defer {
                if !coordinator.dismantled {
                    TranscriptDocView.dismantleNSView(tv, coordinator: coordinator)
                }
                scroll.documentView = nil
            }
            XCTAssertTrue(tv.enclosingScrollView === scroll, "Treatment requires an actually attached old TV")
            XCTAssertNil(coordinator.historyViewport, "Both arms exercise the actual absent nil/nil seam")
            let initialRows = ReadingAnchor.docRows(tv: tv, ranges: coordinator.ranges, document: tv)
                .sorted { $0.minY < $1.minY }
            XCTAssertEqual(initialRows.count, 160, "Actual TextKit ranges must be measurable")
            let chosen = try XCTUnwrap(initialRows.dropFirst(80).first)
            move(scroll, to: CGFloat(chosen.minY + 3))
            let anchor = try XCTUnwrap(ReadingAnchor.capture(rows: initialRows, scroll: scroll))
            let targetOrigin = scroll.contentView.bounds.minY
            let productionGate = coordinator.legacyDeliveryGate(tv: tv, captured: nil, lease: nil)
            XCTAssertTrue(productionGate(), "Live nil/nil behavior must remain admitted")

            let maxOrigin = max(0, tv.bounds.height - scroll.contentView.bounds.height)
            let displacedTarget = min(targetOrigin + 80, maxOrigin - 20)
            move(scroll, to: displacedTarget)
            XCTAssertGreaterThan(abs(scroll.contentView.bounds.minY - targetOrigin), 20)
            var attempts = 0, rowMeasurements = 0
            let expectedAttempts = FallbackScrollConverge.reassertDelays.count
            XCTAssertGreaterThan(expectedAttempts, 1)
            // Wrapper counts the REAL pipeline attempts and returns the exact
            // production closure's result unchanged; it cannot forge allowance.
            ReadingAnchor.schedule(anchor,
                resolveScroll: { [weak tv] in tv?.enclosingScrollView },
                isDeliverable: {
                    attempts += 1
                    return productionGate()
                },
                rowsNow: { [weak tv, weak coordinator] in
                    rowMeasurements += 1
                    guard let tv, let coordinator, let document = tv.enclosingScrollView?.documentView else { return [] }
                    return ReadingAnchor.docRows(tv: tv, ranges: coordinator.ranges, document: document)
                })
            XCTAssertEqual(attempts, 1, "The actual zero-delay schedule pass must have fired")
            XCTAssertEqual(rowMeasurements, 1, "Immediate treatment must reach actual row measurement")
            XCTAssertTrue(try TranscriptReaderOracle.preserves(anchor,
                rows: ReadingAnchor.docRows(tv: tv, ranges: coordinator.ranges, document: tv),
                origin: scroll.contentView.bounds.minY, height: scroll.contentView.bounds.height),
                "The instrument must prove the actual immediate restore worked")

            // Re-displace after the proven initial restore, BEFORE delayed passes.
            move(scroll, to: displacedTarget)
            let displacedOrigin = scroll.contentView.bounds.minY
            XCTAssertGreaterThan(abs(displacedOrigin - targetOrigin), 20)
            let rowsBeforeDismantle = rowMeasurements
            if dismantle {
                // ACTUAL teardown, not a test-set Boolean. Keep strong fixture
                // references and leave the old view attached throughout waiting.
                TranscriptDocView.dismantleNSView(tv, coordinator: coordinator)
                XCTAssertTrue(coordinator.dismantled)
                XCTAssertTrue(tv.enclosingScrollView === scroll)
                XCTAssertFalse(coordinator.ranges.isEmpty,
                    "Negative must not pass because teardown discarded geometry")
                XCTAssertFalse(productionGate(), "Actual teardown must retire the production delivery closure")
            }

            // Synchronous RunLoop pump: completion is ALL witnessed attempts,
            // never 'some time elapsed'. A finite deadline fails closed.
            let deadline = ProcessInfo.processInfo.systemUptime + 2
            while attempts < expectedAttempts && ProcessInfo.processInfo.systemUptime < deadline {
                _ = RunLoop.current.run(mode: .default, before: Date(timeIntervalSinceNow: 0.02))
            }
            XCTAssertEqual(attempts, expectedAttempts,
                "Every actual reassertDelays pass must be witnessed before grading")
            if dismantle {
                XCTAssertEqual(rowMeasurements, rowsBeforeDismantle,
                    "No rowsNow call may occur after actual dismantle")
                XCTAssertEqual(scroll.contentView.bounds.minY, displacedOrigin, accuracy: 0.01,
                    "Retained coordinator + attached TV cannot deliver any old anchor after teardown")
                XCTAssertTrue(tv.enclosingScrollView === scroll)
                XCTAssertFalse(coordinator.ranges.isEmpty)
            } else {
                XCTAssertEqual(rowMeasurements, expectedAttempts,
                    "Live absent-seam positive must admit every real delayed pass")
                XCTAssertTrue(try TranscriptReaderOracle.preserves(anchor,
                    rows: ReadingAnchor.docRows(tv: tv, ranges: coordinator.ranges, document: tv),
                    origin: scroll.contentView.bounds.minY, height: scroll.contentView.bounds.height),
                    "Live nil/nil must actually preserve the chosen native anchor")
                XCTAssertEqual(scroll.contentView.bounds.minY, targetOrigin, accuracy: 2)
            }
        }
    }
}
