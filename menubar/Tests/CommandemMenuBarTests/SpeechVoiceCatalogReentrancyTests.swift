import Combine
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Criteria: docs/design-audio-catalog-render-boundary.md.
/// This exercises the injected model, not Settings.body.
@MainActor
final class SpeechVoiceCatalogReentrancyTests: XCTestCase {
    func testLoadedObserverWithoutNestedRefreshCompletesOnePhysicalRead() async throws {
        try await exerciseLoadedObserver(requestNestedRefresh: false)
    }

    func testSynchronousLoadedObserverPreservesNewHeldRefreshStateForOwnerAndSessions() async throws {
        try await exerciseLoadedObserver(requestNestedRefresh: true)
    }

    private func exerciseLoadedObserver(requestNestedRefresh: Bool) async throws {
        let first = SpeechVoiceValue(identifier: "reentry-first", name: "First", language: "en-US")
        let second = SpeechVoiceValue(identifier: "reentry-second", name: "Second", language: "fr-FR")
        let probe = ReentrantSpeechVoiceProbe(responses: [[first], [second]], held: [0, 1])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        let requester = owner.makeSession()
        let peer = owner.makeSession()
        let witness = ReentrantSpeechVoiceWitness()

        // XCTest awaits this async block even when an earlier wait throws.
        // Capturing this owner strongly is intentional for THIS test, which
        // does not claim to exercise owner deallocation. The separate lifetime
        // tests register cleanup through a weak owner reference instead.
        addTeardownBlock {
            try await Self.releaseAndJoin(
                probe: probe, owner: owner, sessions: [requester, peer], witness: witness
            )
        }

        witness.subscription = owner.$state.sink { next in
            guard next == .loaded([first]) else { return }
            witness.loadedFirstEvents += 1
            guard requestNestedRefresh, !witness.refreshAttempted else { return }
            witness.refreshAttempted = true
            witness.ownerAtCallbackEntry = owner.state
            witness.pendingAtCallbackEntry = owner.isReadPending

            // This MUST remain a direct synchronous call. Deferring it into a
            // Task would miss the hypothesized outer-setter/broadcast overwrite.
            witness.refreshAccepted = requester.refresh()
            witness.ownerAfterNestedRefresh = owner.state
            witness.requesterAfterNestedRefresh = requester.state
            witness.peerAfterNestedRefresh = peer.state
            witness.pendingAfterNestedRefresh = owner.isReadPending
        }

        requester.start()
        peer.start()
        try await Self.waitUntil("INVALID: initial physical call A never entered.") {
            probe.invocations.count >= 1
        }
        XCTAssertEqual(probe.invocations.count, 1)
        XCTAssertEqual(probe.returnedCount, 0)
        XCTAssertTrue(owner.isReadPending)
        XCTAssertEqual(owner.state, .loading(previous: nil))
        XCTAssertEqual(requester.state, .loading(previous: nil))
        XCTAssertEqual(peer.state, .loading(previous: nil))

        probe.release(0)
        try await Self.waitUntil("INVALID: owner subscriber never received loaded(A).") {
            witness.loadedFirstEvents > 0
        }
        XCTAssertEqual(witness.loadedFirstEvents, 1)

        if requestNestedRefresh {
            guard witness.refreshAttempted, witness.refreshAccepted == true else {
                XCTFail("INVALID for overwrite hypothesis: synchronous Refresh was not accepted.")
                throw ProbeFailure.invalidDelivery
            }
            try await Self.waitUntil("INVALID: accepted nested Refresh never entered physical call B.") {
                probe.invocations.count >= 2
            }
            guard probe.invocations.count == 2, probe.returnedCount == 1, owner.isReadPending else {
                XCTFail("INVALID for overwrite hypothesis: B was not the second, still-held physical read.")
                throw ProbeFailure.invalidDelivery
            }
            XCTAssertTrue(probe.invocations.allSatisfy { !$0.isMainThread })
            XCTAssertEqual(witness.pendingAtCallbackEntry, false)
            XCTAssertEqual(witness.pendingAfterNestedRefresh, true)

            let pending = SpeechVoiceCatalogState.loading(previous: [first])
            let diagnostic = "Nested Refresh accepted; owner entry=\(String(describing: witness.ownerAtCallbackEntry)); "
                + "owner inside=\(String(describing: witness.ownerAfterNestedRefresh)); "
                + "requester inside=\(String(describing: witness.requesterAfterNestedRefresh)); "
                + "peer inside=\(String(describing: witness.peerAfterNestedRefresh))."

            // Ordinary assertions: all three observable states must still
            // describe B after A's synchronous publication frame has unwound.
            XCTAssertEqual(owner.state, pending, diagnostic)
            XCTAssertEqual(requester.state, pending, diagnostic)
            XCTAssertEqual(peer.state, pending, diagnostic)
            XCTAssertEqual(owner.state.lastLoadedValues, [first])
            XCTAssertEqual(requester.state.lastLoadedValues, [first])
            XCTAssertEqual(peer.state.lastLoadedValues, [first])
            XCTAssertFalse(requester.canRefresh)
            XCTAssertFalse(peer.canRefresh)
            for _ in 0..<8 {
                XCTAssertFalse(requester.refresh())
                XCTAssertFalse(peer.refresh())
            }
            XCTAssertTrue(owner.isReadPending)
            XCTAssertEqual(probe.invocations.count, 2)
            XCTAssertEqual(probe.returnedCount, 1)

            probe.release(1)
            try await Self.waitUntil("Physical call B did not publish its actual completed result.") {
                owner.state == .loaded([second])
                    && requester.state == .loaded([second])
                    && peer.state == .loaded([second])
                    && !owner.isReadPending
            }
            XCTAssertEqual(probe.invocations.count, 2)
            XCTAssertEqual(probe.returnedCount, 2)
        } else {
            try await Self.waitUntil("Control failed to complete its single physical read.") {
                owner.state == .loaded([first])
                    && requester.state == .loaded([first])
                    && peer.state == .loaded([first])
                    && !owner.isReadPending
            }
            XCTAssertFalse(witness.refreshAttempted)
            XCTAssertNil(witness.refreshAccepted)
            XCTAssertEqual(probe.invocations.count, 1)
            XCTAssertEqual(probe.returnedCount, 1)
            XCTAssertTrue(probe.invocations.allSatisfy { !$0.isMainThread })
        }

        XCTAssertFalse(owner.isReadPending)
        XCTAssertTrue(requester.canRefresh)
        XCTAssertTrue(peer.canRefresh)
        witness.subscription?.cancel()
        witness.subscription = nil
        requester.stop()
        peer.stop()
    }

    private static func releaseAndJoin(
        probe: ReentrantSpeechVoiceProbe,
        owner: SpeechVoiceCatalog,
        sessions: [SpeechVoiceCatalogSession],
        witness: ReentrantSpeechVoiceWitness
    ) async throws {
        witness.subscription?.cancel()
        witness.subscription = nil
        for session in sessions { session.stop() }
        probe.releaseAll()
        try await waitUntil("CLEANUP FAILED: released fake provider did not return and settle its physical lease.") {
            probe.returnedCount == probe.invocations.count && !owner.isReadPending
        }
    }

    private static func waitUntil(
        _ failure: String,
        file: StaticString = #filePath,
        line: UInt = #line,
        _ condition: @MainActor () -> Bool
    ) async throws {
        let deadline = ContinuousClock.now.advanced(by: .seconds(5))
        while !condition() {
            guard ContinuousClock.now < deadline else {
                XCTFail(failure, file: file, line: line)
                throw ProbeFailure.timeout
            }
            try await Task.sleep(nanoseconds: 1_000_000)
        }
    }

    private enum ProbeFailure: Error { case timeout, invalidDelivery }
}

@MainActor
private final class ReentrantSpeechVoiceWitness {
    var subscription: AnyCancellable?
    var loadedFirstEvents = 0
    var refreshAttempted = false
    var refreshAccepted: Bool?
    var ownerAtCallbackEntry: SpeechVoiceCatalogState?
    var ownerAfterNestedRefresh: SpeechVoiceCatalogState?
    var requesterAfterNestedRefresh: SpeechVoiceCatalogState?
    var peerAfterNestedRefresh: SpeechVoiceCatalogState?
    var pendingAtCallbackEntry: Bool?
    var pendingAfterNestedRefresh: Bool?
}

/// A separate injected probe keeps these publication controls independent
/// of the model lifetime and subscription tests.
private final class ReentrantSpeechVoiceProbe: @unchecked Sendable {
    struct Invocation: Sendable { let isMainThread: Bool }
    private let lock = NSLock()
    private let responses: [[SpeechVoiceValue]]
    private let gates: [Int: DispatchSemaphore]
    private var calls: [Invocation] = []
    private var returns = 0
    private var released: Set<Int> = []

    init(responses: [[SpeechVoiceValue]], held: Set<Int>) {
        self.responses = responses
        gates = Dictionary(uniqueKeysWithValues: held.map { ($0, DispatchSemaphore(value: 0)) })
    }

    var invocations: [Invocation] {
        lock.lock()
        defer { lock.unlock() }
        return calls
    }

    var returnedCount: Int {
        lock.lock()
        defer { lock.unlock() }
        return returns
    }

    func call() -> [SpeechVoiceValue] {
        lock.lock()
        let index = calls.count
        calls.append(Invocation(isMainThread: Thread.isMainThread))
        let values = responses.indices.contains(index) ? responses[index] : []
        let gate = gates[index]
        lock.unlock()
        gate?.wait()
        lock.lock()
        returns += 1
        lock.unlock()
        return values
    }

    func release(_ index: Int) {
        lock.lock()
        let firstRelease = released.insert(index).inserted
        let gate = gates[index]
        lock.unlock()
        if firstRelease { gate?.signal() }
    }

    func releaseAll() {
        for index in gates.keys { release(index) }
    }
}
