import XCTest
@testable import CommandemMenuBar

final class TranscriptReaderOracleTests: XCTestCase {
    private let a = UUID(uuidString: "00000000-0000-0000-0000-000000000001")!
    private let b = UUID(uuidString: "00000000-0000-0000-0000-000000000002")!

    func testEstimatedDocumentRebasePreservesTheSameReader() throws {
        let anchor = try TranscriptReaderOracle.capture([.init(id: a, minY: 300, maxY: 450)], origin: 321, height: 200)
        // Lazy estimates changed document coordinates, but not this message's
        // actual viewport-relative position. The old numeric oracle fails it.
        XCTAssertTrue(try TranscriptReaderOracle.preserves(anchor,
            rows: [.init(id: a, minY: 2932, maxY: 3082)], origin: 2953, height: 200))
        XCTAssertEqual(anchor.offset, -21)
    }

    func testUnchangedOriginShowingAnotherMessageIsNotPreservation() throws {
        let anchor = try TranscriptReaderOracle.capture([.init(id: a, minY: 300, maxY: 450)], origin: 321, height: 200)
        XCTAssertThrowsError(try TranscriptReaderOracle.preserves(anchor,
            rows: [.init(id: b, minY: 300, maxY: 450)], origin: 321, height: 200))
    }

    func testBottomJumpAndOffscreenAnchorAreRejected() throws {
        let rows: [TranscriptReaderOracle.Row] = [.init(id: a, minY: 300, maxY: 450), .init(id: b, minY: 470, maxY: 600)]
        let anchor = try TranscriptReaderOracle.capture(rows, origin: 321, height: 200)
        XCTAssertFalse(try TranscriptReaderOracle.preserves(anchor, rows: rows, origin: 400, height: 200))
        XCTAssertFalse(try TranscriptReaderOracle.preserves(anchor, rows: rows, origin: 500, height: 200))
    }

    func testMissingDuplicateAndNonFiniteSamplesAreInvalid() {
        XCTAssertThrowsError(try TranscriptReaderOracle.capture([], origin: 0, height: 200))
        XCTAssertThrowsError(try TranscriptReaderOracle.capture([
            .init(id: a, minY: 0, maxY: 100), .init(id: a, minY: 200, maxY: 300)], origin: 0, height: 200))
        XCTAssertThrowsError(try TranscriptReaderOracle.capture([.init(id: a, minY: .nan, maxY: 100)], origin: 0, height: 200))
        XCTAssertThrowsError(try TranscriptReaderOracle.capture([.init(id: a, minY: 10, maxY: 10)], origin: 0, height: 200))
        XCTAssertThrowsError(try TranscriptReaderOracle.capture([], origin: .infinity, height: 200))
    }

    func testLatestRequiresTheActualLastMessageRatherThanEstimatedHeight() throws {
        let rows: [TranscriptReaderOracle.Row] = [.init(id: b, minY: 470, maxY: 600)]
        XCTAssertTrue(try TranscriptReaderOracle.atLatest(b, rows: rows, origin: 400, height: 200))
        XCTAssertFalse(try TranscriptReaderOracle.atLatest(b, rows: rows, origin: 300, height: 200))
        XCTAssertThrowsError(try TranscriptReaderOracle.atLatest(a, rows: rows, origin: 400, height: 200))
    }

    func testToleranceIsExplicitAndDoesNotAcceptArbitraryMovement() throws {
        let anchor = TranscriptReaderOracle.Anchor(id: a, offset: -21)
        XCTAssertTrue(try TranscriptReaderOracle.preserves(anchor, rows: [.init(id: a, minY: 301, maxY: 451)], origin: 321, height: 200))
        XCTAssertFalse(try TranscriptReaderOracle.preserves(anchor, rows: [.init(id: a, minY: 310, maxY: 460)], origin: 321, height: 200))
        XCTAssertThrowsError(try TranscriptReaderOracle.preserves(anchor, rows: [.init(id: a, minY: 300, maxY: 450)], origin: 321, height: 200, tolerance: .nan))
    }
}
