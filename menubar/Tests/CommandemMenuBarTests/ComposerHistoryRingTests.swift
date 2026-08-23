import XCTest
@testable import CommandemMenuBar

// The composer history ring's cycling contract (phase 166): Up enters at the
// newest and clamps at the oldest; Down steps newer and exits past the newest.
final class ComposerHistoryRingTests: XCTestCase {

    // Up from a fresh composer enters at the most recent turn.
    func testBackEntersAtNewest() {
        XCTAssertEqual(ComposerHistoryRing.back(index: nil, count: 3), .show(2))
    }

    // Up steps to older turns.
    func testBackStepsOlder() {
        XCTAssertEqual(ComposerHistoryRing.back(index: 2, count: 3), .show(1))
        XCTAssertEqual(ComposerHistoryRing.back(index: 1, count: 3), .show(0))
    }

    // Up at the oldest turn stays put (no wrap, no exit).
    func testBackClampsAtOldest() {
        XCTAssertEqual(ComposerHistoryRing.back(index: 0, count: 3), .none)
    }

    // Up with no history is a no-op.
    func testBackEmptyHistory() {
        XCTAssertEqual(ComposerHistoryRing.back(index: nil, count: 0), .none)
    }

    // Down while not cycling is a no-op (the caret moves instead).
    func testForwardNotCycling() {
        XCTAssertEqual(ComposerHistoryRing.forward(index: nil, count: 3), .none)
    }

    // Down steps to newer turns.
    func testForwardStepsNewer() {
        XCTAssertEqual(ComposerHistoryRing.forward(index: 0, count: 3), .show(1))
        XCTAssertEqual(ComposerHistoryRing.forward(index: 1, count: 3), .show(2))
    }

    // Down past the newest exits and restores the draft.
    func testForwardPastNewestExits() {
        XCTAssertEqual(ComposerHistoryRing.forward(index: 2, count: 3), .exitRestore)
    }

    // A full round trip: enter, walk to oldest, walk back out to the draft.
    func testRoundTrip() {
        var idx: Int? = nil
        let count = 2
        // Up, Up -> oldest, Up (clamp)
        if case .show(let i) = ComposerHistoryRing.back(index: idx, count: count) { idx = i }
        XCTAssertEqual(idx, 1)
        if case .show(let i) = ComposerHistoryRing.back(index: idx, count: count) { idx = i }
        XCTAssertEqual(idx, 0)
        XCTAssertEqual(ComposerHistoryRing.back(index: idx, count: count), .none)
        // Down, Down -> exit
        if case .show(let i) = ComposerHistoryRing.forward(index: idx, count: count) { idx = i }
        XCTAssertEqual(idx, 1)
        XCTAssertEqual(ComposerHistoryRing.forward(index: idx, count: count), .exitRestore)
    }
}
