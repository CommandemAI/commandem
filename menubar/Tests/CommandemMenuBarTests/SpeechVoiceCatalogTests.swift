import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class SpeechVoiceCatalogTests: XCTestCase {
    private static let first = SpeechVoiceValue(identifier: "voice-first", name: "First", language: "en-US")
    private static let second = SpeechVoiceValue(identifier: "voice-second", name: "Second", language: "fr-FR")

    /// The compiled dispatch-omission control targets this ordinary assertion.
    func testProviderActuallyRunsOffMainOnlyAfterLiveStart() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.second, Self.first]])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let session = owner.makeSession()
        XCTAssertEqual(owner.state, .notLoaded)
        XCTAssertEqual(session.state, .notLoaded)
        XCTAssertEqual(probe.invocations.count, 0)
        XCTAssertFalse(session.refresh())
        session.stop()
        XCTAssertEqual(probe.invocations.count, 0)

        session.start()
        try await waitUntil { probe.invocations.count == 1 }
        XCTAssertFalse(try XCTUnwrap(probe.invocations.first).isMainThread,
                       "The synchronous catalog provider must actually execute off main.")
        try await waitUntil { session.state == .loaded([Self.first, Self.second]) }
        XCTAssertEqual(probe.returnedCount, 1)
        XCTAssertFalse(owner.isReadPending)
        XCTAssertTrue(session.canRefresh)
        session.stop()
    }

    func testHeldProducerSurvivesStopReopenAndRefusesConcurrentRefresh() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first], [Self.second]], held: [0, 1])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let retired = owner.makeSession()
        retired.start()
        try await waitUntil { probe.invocations.count == 1 }
        XCTAssertTrue(owner.isReadPending)
        XCTAssertEqual(probe.returnedCount, 0)
        XCTAssertEqual(retired.state, .loading(previous: nil))
        retired.stop()
        retired.stop()
        XCTAssertFalse(retired.isLive)
        XCTAssertFalse(retired.refresh())

        let live = owner.makeSession()
        live.start()
        live.start()
        for _ in 0..<8 { XCTAssertFalse(live.refresh()) }
        XCTAssertFalse(live.canRefresh)
        XCTAssertEqual(live.state, .loading(previous: nil))
        XCTAssertEqual(probe.invocations.count, 1)
        probe.release(0)
        try await waitUntil { live.state == .loaded([Self.first]) && !owner.isReadPending }
        XCTAssertEqual(probe.returnedCount, 1)
        XCTAssertEqual(retired.state, .loading(previous: nil), "Retired subscriptions receive no late result.")
        XCTAssertFalse(retired.isLive)

        XCTAssertTrue(live.refresh())
        XCTAssertEqual(live.state, .loading(previous: [Self.first]))
        try await waitUntil { probe.invocations.count == 2 }
        XCTAssertTrue(owner.isReadPending)
        XCTAssertFalse(live.refresh())
        XCTAssertEqual(probe.returnedCount, 1)
        live.stop()
        probe.release(1)
        try await waitUntil { owner.state == .loaded([Self.second]) && !owner.isReadPending }
        XCTAssertEqual(probe.returnedCount, 2)
        XCTAssertEqual(live.state, .loading(previous: [Self.first]))
        let reopened = owner.makeSession()
        reopened.start()
        XCTAssertEqual(reopened.state, .loaded([Self.second]))
        XCTAssertEqual(probe.invocations.count, 2)
        XCTAssertTrue(probe.invocations.allSatisfy { !$0.isMainThread })
        reopened.stop()
    }

    func testStoppedPresentationCannotReleaseHeldLeaseBeforeReopenedRefresh() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first], [Self.second]], held: [0])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let retired = owner.makeSession()
        retired.start()
        try await waitUntil { probe.invocations.count == 1 }
        XCTAssertEqual(probe.returnedCount, 0)

        retired.stop()
        let live = owner.makeSession()
        live.start()
        let accepted = live.refresh()
        XCTAssertFalse(accepted, "Stopping a presentation must not release a held physical read.")

        // Release before joining in both healthy and omitted-detach variants.
        // If the omission queued B, the serial worker can now execute it too.
        probe.releaseAll()
        try await waitUntil {
            probe.returnedCount == probe.invocations.count && !owner.isReadPending
        }
        XCTAssertEqual(probe.invocations.count, 1,
                       "Only actual provider return can retire the original physical ownership.")
        XCTAssertEqual(probe.returnedCount, probe.invocations.count)
        print("AUDIO_LEASE_CONTROL refresh_accepted=\(accepted) calls=\(probe.invocations.count) returned=\(probe.returnedCount)")
        live.stop()
    }

    func testStoppedSessionGetsNoLatePublicationWhileOwnerCachesActualReturn() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]], held: [0])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let retired = owner.makeSession()
        retired.start()
        try await waitUntil { probe.invocations.count == 1 }
        retired.stop()
        XCTAssertTrue(owner.isReadPending)
        probe.release(0)
        try await waitUntil { owner.state == .loaded([Self.first]) && !owner.isReadPending }
        XCTAssertEqual(retired.state, .loading(previous: nil))
        XCTAssertFalse(retired.refresh())
        let fresh = owner.makeSession()
        XCTAssertFalse(fresh.isLive)
        fresh.start()
        XCTAssertEqual(fresh.state, .loaded([Self.first]))
        XCTAssertEqual(probe.invocations.count, 1)
        fresh.stop()
    }

    func testSameSessionRestartSubscribesToHeldLeaseWithoutEnqueueingAnother() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]], held: [0])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let session = owner.makeSession()
        session.start()
        try await waitUntil { probe.invocations.count == 1 }
        session.stop()
        session.start()
        session.start()
        XCTAssertTrue(session.isLive)
        XCTAssertTrue(owner.isReadPending)
        XCTAssertFalse(session.refresh())
        XCTAssertEqual(probe.invocations.count, 1)
        probe.release(0)
        try await waitUntil { session.state == .loaded([Self.first]) }
        XCTAssertEqual(probe.returnedCount, 1)
        session.stop()
    }

    func testRefreshRetainsVerifiedListUntilActualEmptyReturn() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first], []], held: [1])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let session = owner.makeSession()
        session.start()
        try await waitUntil { session.state == .loaded([Self.first]) }
        XCTAssertTrue(session.refresh())
        try await waitUntil { probe.invocations.count == 2 }
        XCTAssertEqual(session.state, .loading(previous: [Self.first]))
        XCTAssertEqual(session.state.lastLoadedValues, [Self.first])
        XCTAssertFalse(session.canRefresh)
        probe.release(1)
        try await waitUntil { session.state == .loaded([]) && !owner.isReadPending }
        XCTAssertNotNil(session.state.lastLoadedValues)
        XCTAssertEqual(session.state.lastLoadedValues, [])
        XCTAssertTrue(session.canRefresh)
        XCTAssertEqual(probe.returnedCount, 2)
        session.stop()
    }

    func testUnverifiedLoadingVerifiedEmptyAndCachedValuesAreDistinct() {
        XCTAssertNil(SpeechVoiceCatalogState.notLoaded.lastLoadedValues)
        XCTAssertNil(SpeechVoiceCatalogState.loading(previous: nil).lastLoadedValues)
        XCTAssertTrue(SpeechVoiceCatalogState.loading(previous: nil).isLoading)
        XCTAssertEqual(SpeechVoiceCatalogState.loaded([]).lastLoadedValues, [])
        XCTAssertFalse(SpeechVoiceCatalogState.loaded([]).isLoading)
        XCTAssertEqual(SpeechVoiceCatalogState.loading(previous: [Self.first]).lastLoadedValues, [Self.first])
        XCTAssertNotEqual(SpeechVoiceCatalogState.notLoaded, .loading(previous: nil))
        XCTAssertNotEqual(SpeechVoiceCatalogState.loaded([]), .loading(previous: nil))
        let rawID = "  voice-e\u{301}\t"
        let value = SpeechVoiceValue(identifier: rawID, name: "Stored", language: "en-US")
        XCTAssertEqual(Data(value.identifier.utf8), Data(rawID.utf8), "The value projection does not rewrite saved identities.")
    }

    func testReadOnlySyntheticFactoryStartStopAndRefreshInvokeNoSpyProducer() async {
        let states: [SpeechVoiceCatalogState] = [
            .notLoaded, .loading(previous: nil), .loaded([]),
            .loaded([Self.first]), .loading(previous: [Self.first])
        ]
        for state in states {
            let probe = SpeechVoiceCatalogProbe(responses: [[Self.second]])
            let invoked = expectation(description: "A synthetic read-only owner must not invoke its provider.")
            invoked.isInverted = true
            let owner = SpeechVoiceCatalog.readOnlySnapshot(state: state, provider: {
                invoked.fulfill()
                return probe.call()
            })
            registerJoinedProbeCleanup(probe, owner: owner)
            let session = owner.makeSession()
            XCTAssertTrue(owner.isReadOnly)
            XCTAssertFalse(owner.isReadPending, "A synthetic loading image is not a physical OS lease.")
            XCTAssertEqual(probe.invocations.count, 0)
            session.start()
            session.start()
            XCTAssertTrue(session.isLive)
            XCTAssertFalse(session.canRefresh)
            for _ in 0..<8 { XCTAssertFalse(session.refresh()) }
            session.stop()
            session.start()
            XCTAssertFalse(session.refresh())
            await fulfillment(of: [invoked], timeout: 0.05)
            XCTAssertEqual(probe.invocations.count, 0)
            XCTAssertEqual(probe.returnedCount, 0)
            XCTAssertEqual(session.state, state)
            XCTAssertEqual(owner.state, state)
            XCTAssertFalse(owner.isReadPending)
            session.stop()
        }
    }

    func testMultipleLiveSessionsShareOnePhysicalLease() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]], held: [0])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let first = owner.makeSession(), second = owner.makeSession()
        first.start()
        second.start()
        try await waitUntil { probe.invocations.count == 1 }
        XCTAssertEqual(first.state, .loading(previous: nil))
        XCTAssertEqual(second.state, .loading(previous: nil))
        XCTAssertFalse(first.refresh())
        XCTAssertFalse(second.refresh())
        probe.release(0)
        try await waitUntil { first.state == .loaded([Self.first]) && second.state == .loaded([Self.first]) }
        XCTAssertEqual(probe.invocations.count, 1)
        XCTAssertEqual(probe.returnedCount, 1)
        first.stop()
        second.stop()
    }

    func testPhysicalProducerRetainsOwnerAfterEveryPresentationIsReleased() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]], held: [0])
        var owner: SpeechVoiceCatalog? = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        weak var physicalOwner = owner
        var session: SpeechVoiceCatalogSession? = owner?.makeSession()
        session?.start()
        try await waitUntil { probe.invocations.count == 1 }
        session?.stop()
        session = nil
        owner = nil
        XCTAssertNotNil(physicalOwner)
        XCTAssertTrue(physicalOwner?.isReadPending == true)
        probe.release(0)
        try await waitUntil { probe.returnedCount == 1 && physicalOwner == nil }
        XCTAssertEqual(probe.invocations.count, 1)
    }

    func testDiscardedSessionsAreNotRetainedDuringHeldPhysicalRead() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]], held: [0])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        var first: SpeechVoiceCatalogSession? = owner.makeSession()
        first?.start()
        try await waitUntil { probe.invocations.count == 1 }
        weak var discarded = first
        first = nil
        XCTAssertNil(discarded, "The owner holds only weak presentation registrations.")
        for _ in 0..<100 {
            var transient: SpeechVoiceCatalogSession? = owner.makeSession()
            transient?.start()
            weak var released = transient
            transient = nil
            XCTAssertNil(released)
        }
        let live = owner.makeSession()
        live.start()
        XCTAssertTrue(owner.isReadPending)
        XCTAssertEqual(probe.invocations.count, 1)
        XCTAssertFalse(live.refresh())
        probe.release(0)
        try await waitUntil { live.state == .loaded([Self.first]) && !owner.isReadPending }
        XCTAssertEqual(probe.returnedCount, 1)
        live.stop()
    }

    func testRepeatedStartsAndStateReadsDoNotRequestAnotherCatalog() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]])
        let owner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: owner)
        let session = owner.makeSession()
        session.start()
        try await waitUntil { session.state == .loaded([Self.first]) }
        for _ in 0..<100 {
            session.start()
            XCTAssertEqual(session.state.lastLoadedValues, [Self.first])
            XCTAssertTrue(session.canRefresh)
        }
        await Task.yield()
        XCTAssertEqual(probe.invocations.count, 1)
        XCTAssertEqual(probe.returnedCount, 1)
        session.stop()
        session.start()
        XCTAssertEqual(session.state, .loaded([Self.first]))
        XCTAssertEqual(probe.invocations.count, 1)
        session.stop()
    }

    func testSnapshotPresentationDefaultDoesNotSelectAnExistingHeldLiveOwner() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]], held: [0])
        let liveOwner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: liveOwner)
        let liveSession = liveOwner.makeSession()
        liveSession.start()
        try await waitUntil { probe.invocations.count == 1 }
        XCTAssertTrue(liveOwner.isReadPending)
        XCTAssertEqual(probe.returnedCount, 0)

        var liveFactoryCalls = 0
        for _ in 0..<3 {
            let snapshotOwner = SpeechVoiceCatalog.defaultForPresentation(snapshotting: true) {
                liveFactoryCalls += 1
                return liveOwner
            }
            XCTAssertFalse(snapshotOwner === liveOwner)
            XCTAssertTrue(snapshotOwner.isReadOnly)
            XCTAssertEqual(snapshotOwner.state, .notLoaded)
            XCTAssertNil(snapshotOwner.state.lastLoadedValues)
            XCTAssertFalse(snapshotOwner.isReadPending)
            let session = snapshotOwner.makeSession()
            session.start()
            session.start()
            XCTAssertFalse(session.canRefresh)
            for _ in 0..<8 { XCTAssertFalse(session.refresh()) }
            session.stop()
            session.start()
            XCTAssertFalse(session.refresh())
            XCTAssertEqual(session.state, .notLoaded)
            XCTAssertNil(session.state.lastLoadedValues)
            XCTAssertFalse(snapshotOwner.isReadPending)
            session.stop()
        }
        XCTAssertEqual(liveFactoryCalls, 0, "Snapshot defaults must not even select the live owner.")
        XCTAssertEqual(probe.invocations.count, 1, "Only the already-started live read exists.")
        XCTAssertEqual(probe.returnedCount, 0)
        XCTAssertTrue(liveOwner.isReadPending, "Snapshot presentation does not cancel an existing read.")
        probe.release(0)
        try await waitUntil { liveOwner.state == .loaded([Self.first]) && !liveOwner.isReadPending }
        XCTAssertEqual(probe.returnedCount, 1)
        liveSession.stop()
    }

    func testNormalPresentationDefaultSelectsLiveOwnerAndRunsProviderOffMainAfterStart() async throws {
        let probe = SpeechVoiceCatalogProbe(responses: [[Self.first]])
        let liveOwner = SpeechVoiceCatalog(provider: { probe.call() })
        registerJoinedProbeCleanup(probe, owner: liveOwner)
        var liveFactoryCalls = 0
        let selected = SpeechVoiceCatalog.defaultForPresentation(snapshotting: false) {
            liveFactoryCalls += 1
            return liveOwner
        }
        XCTAssertTrue(selected === liveOwner)
        XCTAssertEqual(liveFactoryCalls, 1)
        XCTAssertFalse(selected.isReadOnly)
        XCTAssertEqual(selected.state, .notLoaded)
        XCTAssertEqual(probe.invocations.count, 0)
        let session = selected.makeSession()
        XCTAssertFalse(session.refresh())
        XCTAssertEqual(probe.invocations.count, 0)
        session.start()
        try await waitUntil { session.state == .loaded([Self.first]) }
        XCTAssertEqual(probe.invocations.count, 1)
        XCTAssertEqual(probe.returnedCount, 1)
        XCTAssertFalse(try XCTUnwrap(probe.invocations.first).isMainThread)
        XCTAssertFalse(selected.isReadPending)
        XCTAssertTrue(session.canRefresh)
        session.stop()
    }

    // XCTest awaits this cleanup even when the case's waitUntil throws.
    // The wrapper retains neither an owner nor a presentation; lifetime and
    // weak-session assertions therefore keep their original meaning.
    private func registerJoinedProbeCleanup(
        _ probe: SpeechVoiceCatalogProbe,
        owner: SpeechVoiceCatalog?,
        file: StaticString = #filePath,
        line: UInt = #line
    ) {
        let reference = SpeechVoiceWeakOwner(owner)
        addTeardownBlock {
            probe.releaseAll()
            let deadline = ContinuousClock.now.advanced(by: .seconds(5))
            while true {
                let observation = await MainActor.run {
                    let liveOwner = reference.owner
                    return (
                        calls: probe.invocations.count,
                        returned: probe.returnedCount,
                        ownerAlive: liveOwner != nil,
                        pending: liveOwner?.isReadPending == true
                    )
                }
                if observation.returned == observation.calls && !observation.pending {
                    print("AUDIO_PROBE_CLEANUP_JOINED calls=\(observation.calls) returned=\(observation.returned) owner_alive=\(observation.ownerAlive) pending=\(observation.pending)")
                    return
                }
                guard ContinuousClock.now < deadline else {
                    XCTFail("CLEANUP FAILED: released fake provider did not return and settle its physical lease.",
                            file: file, line: line)
                    throw JoinedProbeCleanupFailure.timeout
                }
                try await Task.sleep(nanoseconds: 1_000_000)
            }
        }
    }

    private enum JoinedProbeCleanupFailure: Error { case timeout }

    private func waitUntil(
        file: StaticString = #filePath,
        line: UInt = #line,
        _ condition: @MainActor () -> Bool
    ) async throws {
        let deadline = ContinuousClock.now.advanced(by: .seconds(5))
        while !condition() {
            guard ContinuousClock.now < deadline else {
                XCTFail("The injected catalog did not reach the required observed state.", file: file, line: line)
                throw WaitFailure.timeout
            }
            try await Task.sleep(nanoseconds: 1_000_000)
        }
    }

    private enum WaitFailure: Error { case timeout }
}

/// A test cleanup registration must not provide the owner retention under test.
@MainActor
private final class SpeechVoiceWeakOwner {
    weak var owner: SpeechVoiceCatalog?
    init(_ owner: SpeechVoiceCatalog?) { self.owner = owner }
}

/// Only this test probe's lock-protected storage crosses threads. A real held
/// synchronous producer discriminates physical ownership from presentation life.
private final class SpeechVoiceCatalogProbe: @unchecked Sendable {
    struct Invocation: Sendable { let isMainThread: Bool }

    private let lock = NSLock()
    private let responses: [[SpeechVoiceValue]]
    private let gates: [Int: DispatchSemaphore]
    private var calls: [Invocation] = []
    private var returns = 0
    private var released: Set<Int> = []

    init(responses: [[SpeechVoiceValue]], held: Set<Int> = []) {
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
