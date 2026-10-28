import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryNavigationGateTests: XCTestCase {
    func testLatestModeAdmitsCurrentLease() throws {
        let gate = ChatHistoryNavigationGate()
        XCTAssertTrue(gate.permits(try XCTUnwrap(gate.capture())))
    }
    func testEnteringSavedReadingRevokesAlreadyQueuedFollow() throws {
        let gate = ChatHistoryNavigationGate()
        let queued = try XCTUnwrap(gate.capture())
        gate.enterReading()
        XCTAssertNil(gate.capture())
        XCTAssertFalse(gate.permits(queued), "Old count/stream/style follow cannot move a saved-history reader")
    }
    func testExplicitLatestDoesNotResurrectOldQueuedLease() throws {
        let gate = ChatHistoryNavigationGate()
        let beforeReading = try XCTUnwrap(gate.capture())
        gate.enterReading(); gate.latest()
        XCTAssertFalse(gate.permits(beforeReading))
        XCTAssertTrue(gate.permits(try XCTUnwrap(gate.capture())))
    }
    func testLeavingAndReturningCannotDeliverPriorPaneFollow() throws {
        let gate = ChatHistoryNavigationGate()
        let old = try XCTUnwrap(gate.capture())
        gate.deactivate()
        XCTAssertNil(gate.capture())
        XCTAssertFalse(gate.permits(old))
        gate.activateLatest()
        XCTAssertFalse(gate.permits(old))
        XCTAssertTrue(gate.permits(try XCTUnwrap(gate.capture())))
    }
}
