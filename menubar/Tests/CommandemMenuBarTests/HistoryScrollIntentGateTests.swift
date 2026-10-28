import Foundation
import XCTest
@testable import CommandemMenuBar

// AUTHOR ONLY, UNCOMPILED/UNRUN. Pure state controls, not native acceptance.
final class HistoryScrollIntentGateTests: XCTestCase {
    typealias Gate = HistoryScrollIntentGate
    private func token(_ interaction: UInt64 = 1) -> HistoryReadingWindow.Token {
        .init(presentation: UUID(uuidString: "00000000-0000-0000-0000-000000000001")!,
              publication: 0, interaction: interaction)
    }
    func testOnlyOneInitialAttemptInAnObservedMotionSeries() {
        var gate = Gate(); let owner = UUID()
        gate.observeMotion(token: token(), owner: owner)
        XCTAssertTrue(gate.claimInitial(.older))
        gate.observeMotion(token: token(2), owner: owner)
        XCTAssertFalse(gate.claimInitial(.newer))
        XCTAssertFalse(gate.claimInitial(.older))
    }
    func testObservedEndIsOneConsumableReceiptEvenWhenDuplicateArrives() throws {
        var gate = Gate(); let owner = UUID()
        gate.observeMotion(token: token(), owner: owner)
        let ended = try XCTUnwrap(gate.observeEnd(token: token(), owner: owner, direction: .older))
        XCTAssertNil(gate.observeEnd(token: token(), owner: owner, direction: .older))
        XCTAssertEqual(gate.pendingEnd?.id, ended.id)
        XCTAssertNil(gate.consumeEnd(id: UUID()))
        XCTAssertEqual(gate.consumeEnd(id: ended.id)?.id, ended.id)
        XCTAssertNil(gate.consumeEnd(id: ended.id))
        XCTAssertNil(gate.observeEnd(token: token(), owner: owner, direction: .older))
    }
    func testFreshMotionCancelsOldEndAndAllowsOnlyItsOwnNewSeries() throws {
        var gate = Gate(); let owner = UUID()
        gate.observeMotion(token: token(), owner: owner)
        let old = try XCTUnwrap(gate.observeEnd(token: token(), owner: owner, direction: .older))
        gate.observeMotion(token: token(2), owner: owner)
        XCTAssertNil(gate.consumeEnd(id: old.id))
        XCTAssertTrue(gate.claimInitial(.older))
        let next = try XCTUnwrap(gate.observeEnd(token: token(2), owner: owner, direction: .older))
        XCTAssertNotEqual(old.id, next.id)
    }
    func testExactTokenOwnerAndRequestedThresholdAreRequired() throws {
        var gate = Gate(); let owner = UUID()
        gate.observeMotion(token: token(), owner: owner)
        let ended = try XCTUnwrap(gate.observeEnd(token: token(), owner: owner, direction: .newer))
        XCTAssertTrue(Gate.mayDeliver(ended, token: token(), owner: owner, nearRequestedThreshold: true))
        XCTAssertFalse(Gate.mayDeliver(ended, token: token(2), owner: owner, nearRequestedThreshold: true))
        XCTAssertFalse(Gate.mayDeliver(ended, token: nil, owner: owner, nearRequestedThreshold: true))
        XCTAssertFalse(Gate.mayDeliver(ended, token: token(), owner: UUID(), nearRequestedThreshold: true))
        XCTAssertFalse(Gate.mayDeliver(ended, token: token(), owner: owner, nearRequestedThreshold: false))
    }
    func testNoMotionOrInvalidationCannotManufactureAnEnd() {
        var gate = Gate(); let owner = UUID()
        XCTAssertNil(gate.observeEnd(token: token(), owner: owner, direction: .older))
        gate.observeMotion(token: token(), owner: owner)
        gate.invalidate()
        XCTAssertNil(gate.observeEnd(token: token(), owner: owner, direction: .older))
        gate.observeMotion(token: token(), owner: owner)
        XCTAssertNil(gate.observeEnd(token: token(2), owner: owner, direction: .older))
        gate.observeMotion(token: token(), owner: owner)
        XCTAssertNil(gate.observeEnd(token: token(), owner: UUID(), direction: .older))
    }
}
