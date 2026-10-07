import Foundation
import XCTest
@testable import Commandem

final class LocalCommentsRecoveryTests: XCTestCase {
}

#if DEBUG
// These controls exercise only the pure gate's delivery arbitration. They do
// not establish URLSession cancellation, XCTest quiescence, or loading pixels.
extension LocalCommentsRecoveryTests {
    func testLoadingWitnessGateHoldsUntilExplicitReleaseAndReleasesOnce() throws {
        let gate = LocalCommentsLoadingWitnessGate()
        let counts = LoadingWitnessGateCounts()
        let ticket = try XCTUnwrap(gate.register(onRelease: { _ in counts.delivered() },
            onInvalidation: { _, resolution in counts.invalidated(resolution) }))
        XCTAssertEqual(gate.pendingTicket, ticket)
        XCTAssertEqual(counts.snapshot(), LoadingWitnessGateSnapshot())

        let effect = try XCTUnwrap(gate.resolve(ticket, as: .release))
        XCTAssertNil(gate.pendingTicket)
        XCTAssertEqual(counts.snapshot(), LoadingWitnessGateSnapshot(),
                       "Resolution must not invoke callbacks under an enclosing caller lock")
        effect.run()
        effect.run()
        XCTAssertNil(gate.resolve(ticket, as: .release))
        XCTAssertNil(gate.resolve(ticket, as: .cancel))
        XCTAssertNil(gate.resolve(ticket, as: .expire))
        XCTAssertEqual(counts.snapshot(), LoadingWitnessGateSnapshot(deliveries: 1))
    }

    func testLoadingWitnessGateCancellationNeverDelivers() throws {
        let gate = LocalCommentsLoadingWitnessGate()
        let counts = LoadingWitnessGateCounts()
        let ticket = try XCTUnwrap(gate.register(onRelease: { _ in counts.delivered() },
            onInvalidation: { _, resolution in counts.invalidated(resolution) }))
        let effect = try XCTUnwrap(gate.resolve(ticket, as: .cancel))
        XCTAssertEqual(counts.snapshot(), LoadingWitnessGateSnapshot())
        effect.run()
        effect.run()
        XCTAssertNil(gate.resolve(ticket, as: .release))
        XCTAssertNil(gate.resolve(ticket, as: .expire))
        XCTAssertNil(gate.pendingTicket)
        XCTAssertEqual(counts.snapshot(), LoadingWitnessGateSnapshot(cancellations: 1))
    }

    func testLoadingWitnessGateExpiryNeverDelivers() throws {
        let gate = LocalCommentsLoadingWitnessGate()
        let counts = LoadingWitnessGateCounts()
        let ticket = try XCTUnwrap(gate.register(onRelease: { _ in counts.delivered() },
            onInvalidation: { _, resolution in counts.invalidated(resolution) }))
        let effect = try XCTUnwrap(gate.resolve(ticket, as: .expire))
        XCTAssertEqual(counts.snapshot(), LoadingWitnessGateSnapshot())
        effect.run()
        effect.run()
        XCTAssertNil(gate.resolve(ticket, as: .release))
        XCTAssertNil(gate.resolve(ticket, as: .cancel))
        XCTAssertNil(gate.pendingTicket)
        XCTAssertEqual(counts.snapshot(), LoadingWitnessGateSnapshot(expirations: 1))
    }

    func testLoadingWitnessGateRejectsSecondPendingRegistration() throws {
        let gate = LocalCommentsLoadingWitnessGate()
        let first = LoadingWitnessGateCounts()
        let second = LoadingWitnessGateCounts()
        let ticket = try XCTUnwrap(gate.register(onRelease: { _ in first.delivered() },
            onInvalidation: { _, resolution in first.invalidated(resolution) }))
        XCTAssertNil(gate.register(onRelease: { _ in second.delivered() },
            onInvalidation: { _, resolution in second.invalidated(resolution) }))
        XCTAssertEqual(gate.pendingTicket, ticket)
        try XCTUnwrap(gate.resolve(ticket, as: .release)).run()
        XCTAssertEqual(first.snapshot(), LoadingWitnessGateSnapshot(deliveries: 1))
        XCTAssertEqual(second.snapshot(), LoadingWitnessGateSnapshot())
    }

    func testLoadingWitnessGateOldTicketCannotResolveNewPendingRead() throws {
        let gate = LocalCommentsLoadingWitnessGate()
        let first = LoadingWitnessGateCounts()
        let second = LoadingWitnessGateCounts()
        let old = try XCTUnwrap(gate.register(onRelease: { _ in first.delivered() },
            onInvalidation: { _, resolution in first.invalidated(resolution) }))
        try XCTUnwrap(gate.resolve(old, as: .release)).run()
        let current = try XCTUnwrap(gate.register(onRelease: { _ in second.delivered() },
            onInvalidation: { _, resolution in second.invalidated(resolution) }))
        XCTAssertNotEqual(old, current)
        for resolution in [LocalCommentsLoadingWitnessGate.Resolution.release, .cancel, .expire] {
            XCTAssertNil(gate.resolve(old, as: resolution))
        }
        XCTAssertEqual(gate.pendingTicket, current)
        XCTAssertEqual(second.snapshot(), LoadingWitnessGateSnapshot())
        try XCTUnwrap(gate.resolve(current, as: .release)).run()
        XCTAssertEqual(first.snapshot(), LoadingWitnessGateSnapshot(deliveries: 1))
        XCTAssertEqual(second.snapshot(), LoadingWitnessGateSnapshot(deliveries: 1))
    }

    func testLoadingWitnessGateCallbacksCanReenterGate() throws {
        let gate = LocalCommentsLoadingWitnessGate()
        let counts = LoadingWitnessGateCounts()
        let ticket = try XCTUnwrap(gate.register(onRelease: { _ in
            counts.delivered()
            let observedEmpty = gate.pendingTicket == nil
            let next = gate.register(onRelease: { _ in counts.delivered() },
                onInvalidation: { _, resolution in counts.invalidated(resolution) })
            counts.reentered(observedEmpty: observedEmpty, ticket: next)
        }, onInvalidation: { _, resolution in counts.invalidated(resolution) }))
        try XCTUnwrap(gate.resolve(ticket, as: .release)).run()
        let snapshot = counts.snapshot()
        XCTAssertTrue(snapshot.reenteredEmptyGate)
        let next = try XCTUnwrap(snapshot.reentryTicket)
        XCTAssertEqual(gate.pendingTicket, next)
        try XCTUnwrap(gate.resolve(next, as: .cancel)).run()
        XCTAssertEqual(counts.snapshot().deliveries, 1)
        XCTAssertEqual(counts.snapshot().cancellations, 1)
        XCTAssertEqual(counts.snapshot().expirations, 0)
    }
}

private struct LoadingWitnessGateSnapshot: Equatable, Sendable {
    var deliveries = 0
    var cancellations = 0
    var expirations = 0
    var unexpectedReleaseInvalidations = 0
    var reenteredEmptyGate = false
    var reentryTicket: LocalCommentsLoadingWitnessGate.Ticket?
}

private final class LoadingWitnessGateCounts: @unchecked Sendable {
    private let lock = NSLock()
    private var state = LoadingWitnessGateSnapshot()

    func delivered() {
        lock.lock(); defer { lock.unlock() }
        state.deliveries += 1
    }

    func invalidated(_ resolution: LocalCommentsLoadingWitnessGate.Resolution) {
        lock.lock(); defer { lock.unlock() }
        switch resolution {
        case .cancel: state.cancellations += 1
        case .expire: state.expirations += 1
        case .release: state.unexpectedReleaseInvalidations += 1
        }
    }

    func reentered(observedEmpty: Bool, ticket: LocalCommentsLoadingWitnessGate.Ticket?) {
        lock.lock(); defer { lock.unlock() }
        state.reenteredEmptyGate = observedEmpty
        state.reentryTicket = ticket
    }

    func snapshot() -> LoadingWitnessGateSnapshot {
        lock.lock(); defer { lock.unlock() }
        return state
    }
}
#endif
