import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectNewsSessionsTests: XCTestCase {
    func testSameKeySharesOneReaderAndDuplicateReleasePreservesOtherVisibleToken() async throws {
        let fixture = SessionFixture()
        addTeardownBlock { await fixture.stop() }
        let first = try fixture.acquire("A")
        let second = try fixture.acquire("A")
        XCTAssertTrue(first.reader === second.reader)
        XCTAssertNotEqual(first.id, second.id)
        let delivered = try await call(fixture, number: 1)
        await answer(fixture, delivered, reader: first.reader)
        let scheduled = expectation(description: "one shared cadence registered")
        fixture.clock.observe(scheduled)
        await fulfillment(of: [scheduled], timeout: 2)
        XCTAssertEqual(fixture.clock.durations, [15_000_000_000])
        fixture.sessions.release(first)
        fixture.sessions.release(first)
        XCTAssertTrue(second.reader.visible)
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 1)
        fixture.clock.fireOne()
        let next = try await call(fixture, number: 2)
        fixture.sessions.release(second)
        XCTAssertFalse(second.reader.visible)
        XCTAssertEqual(fixture.sessions.retiringSessionCount, 1)
        await answer(fixture, next, reader: second.reader)
        XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
        XCTAssertEqual(fixture.clock.pendingCount, 0)
    }

    func testCanonicallyEqualProjectSpellingsRemainDistinctExactUTF8Keys() async throws {
        let fixture = SessionFixture()
        addTeardownBlock { await fixture.stop() }
        let composed = "Caf\u{00E9}", decomposed = "Cafe\u{0301}"
        XCTAssertEqual(composed, decomposed)
        let first = try fixture.acquire(composed)
        let second = try fixture.acquire(decomposed)
        let repeated = try fixture.acquire(decomposed)
        XCTAssertFalse(first.reader === second.reader)
        XCTAssertTrue(second.reader === repeated.reader)
        _ = try await call(fixture, number: 2)
        XCTAssertEqual(Set(fixture.script.calls.map { Data($0.project.utf8) }),
                       Set([Data(composed.utf8), Data(decomposed.utf8)]))
        XCTAssertEqual(fixture.createdCount, 2)
    }

    func testCanonicallyEqualExecutableSpellingsRemainDistinctExactUTF8Keys() async throws {
        let fixture = SessionFixture()
        addTeardownBlock { await fixture.stop() }
        let composed = "/private/Caf\u{00E9}", decomposed = "/private/Cafe\u{0301}"
        XCTAssertEqual(composed, decomposed)
        let first = try fixture.acquire("A", executable: composed)
        let second = try fixture.acquire("A", executable: decomposed)
        XCTAssertFalse(first.reader === second.reader)
        _ = try await call(fixture, number: 2)
        XCTAssertEqual(Set(fixture.script.calls.map { Data($0.executable.utf8) }),
                       Set([Data(composed.utf8), Data(decomposed.utf8)]))
    }

    func testVisibleTokenBoundRefusesWithoutKeepingDemandAndExplicitRetrySucceeds() async throws {
        let fixture = SessionFixture()
        addTeardownBlock { await fixture.stop() }
        var tokens: [ProjectNewsSessions.Subscription] = []
        for _ in 0..<16 { tokens.append(try fixture.acquire("A")) }
        assertUnavailable(fixture.sessions.acquire(project: "A", executable: fixture.executable), .busy)
        assertUnavailable(fixture.sessions.acquire(project: "B", executable: fixture.executable), .busy)
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 16)
        XCTAssertEqual(fixture.sessions.storedSessionCount, 1)
        XCTAssertEqual(fixture.createdCount, 1)
        _ = try await call(fixture, number: 1)
        fixture.sessions.release(tokens[0])
        let retry = try fixture.acquire("A")
        XCTAssertTrue(retry.reader === tokens[1].reader)
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 16)
        XCTAssertEqual(fixture.script.calls.count, 1)
    }

    func testRetiringEntriesOccupyBoundUntilClosedAndRefusalNeverSchedulesRetry() async throws {
        let fixture = SessionFixture()
        addTeardownBlock { await fixture.stop() }
        let first = try fixture.acquire("A"), second = try fixture.acquire("B")
        _ = try await call(fixture, number: 2)
        assertUnavailable(fixture.sessions.acquire(project: "C", executable: fixture.executable), .busy)
        fixture.sessions.release(first); fixture.sessions.release(second)
        XCTAssertEqual(fixture.sessions.retiringSessionCount, 2)
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 0)
        XCTAssertTrue(first.reader.currentTask?.isCancelled == true)
        assertUnavailable(fixture.sessions.acquire(project: "C", executable: fixture.executable), .busy)
        let old = try XCTUnwrap(fixture.script.calls.first { $0.project == "A" })
        await answer(fixture, old, reader: first.reader)
        XCTAssertEqual(fixture.sessions.storedSessionCount, 1)
        XCTAssertEqual(fixture.script.calls.count, 2, "Refused demand has no background retry")
        let retry = try fixture.acquire("C")
        let delivered = try await call(fixture, number: 3)
        XCTAssertEqual(delivered.project, "C")
        XCTAssertTrue(retry.reader.visible)
    }

    func testReacquiringRetiringKeyReusesReaderAndWaitsForItsActualCleanup() async throws {
        let fixture = SessionFixture()
        addTeardownBlock { await fixture.stop() }
        let first = try fixture.acquire("A")
        let old = try await call(fixture, number: 1)
        fixture.sessions.release(first)
        let again = try fixture.acquire("A")
        XCTAssertTrue(first.reader === again.reader)
        XCTAssertEqual(fixture.script.calls.count, 1)
        XCTAssertEqual(fixture.createdCount, 1)
        fixture.sessions.release(first)
        XCTAssertTrue(again.reader.visible, "Retired token cannot release its replacement")
        await answer(fixture, old, reader: first.reader)
        let fresh = try await call(fixture, number: 2)
        XCTAssertEqual(fresh.project, "A")
        XCTAssertNil(again.reader.displayed, "Cancelled old publication cannot appear after reopening")
        XCTAssertEqual(fixture.sessions.storedSessionCount, 1, "Old cleanup cannot evict live reacquisition")
    }

    func testIdleLastReleaseEvictsAndOldEntryTokenCannotHideNewIncarnation() async throws {
        let fixture = SessionFixture()
        addTeardownBlock { await fixture.stop() }
        let old = try fixture.acquire("A")
        let delivered = try await call(fixture, number: 1)
        await answer(fixture, delivered, reader: old.reader)
        fixture.sessions.release(old)
        XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
        let current = try fixture.acquire("A")
        XCTAssertFalse(old.reader === current.reader)
        fixture.sessions.release(old)
        XCTAssertTrue(current.reader.visible)
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 1)
        _ = try await call(fixture, number: 2)
    }

    func testForeignCoordinatorReleaseCannotChangeOwnership() async throws {
        let fixture = SessionFixture(), other = SessionFixture()
        addTeardownBlock { await fixture.stop(); await other.stop() }
        let owned = try fixture.acquire("A"), foreign = try other.acquire("A")
        fixture.sessions.release(foreign)
        other.sessions.release(owned)
        XCTAssertTrue(owned.reader.visible)
        XCTAssertTrue(foreign.reader.visible)
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 1)
        XCTAssertEqual(other.sessions.visibleSubscriptionCount, 1)
        _ = try await call(fixture, number: 1)
        _ = try await call(other, number: 1)
    }

    func testFinishedTaskWithUnresolvedCleanupStillOccupiesRetiringSlot() async throws {
        let fixture = SessionFixture()
        fixture.expectedUnresolvedEntries = 1
        addTeardownBlock { await fixture.stop() }
        let first = try fixture.acquire("A")
        let delivered = try await call(fixture, number: 1)
        let work = first.reader.currentTask
        fixture.script.complete(delivered.id, .init(output: Data(), exitCode: nil, failure: .deadline,
            launched: true, childTerminated: false, descriptorsClosed: true))
        await work?.value
        fixture.sessions.release(first)
        XCTAssertEqual(first.reader.phase, .waitingCleanup)
        XCTAssertNotNil(first.reader.currentTask)
        XCTAssertEqual(fixture.sessions.retiringSessionCount, 1)
        _ = try fixture.acquire("B")
        assertUnavailable(fixture.sessions.acquire(project: "C", executable: fixture.executable), .busy)
        XCTAssertEqual(fixture.sessions.storedSessionCount, 2)
    }

    func testMissingAndInvalidIdentityRefuseBeforeConstructingAnyReader() async {
        let fixture = SessionFixture()
        assertUnavailable(fixture.sessions.acquire(project: "A", executable: nil), .missingExecutable)
        for (project, executable) in [("", "/private/fixture"), ("A\0B", "/private/fixture"),
                                       ("A", "relative"), ("A", "/private/fi\0xture")] {
            assertUnavailable(fixture.sessions.acquire(project: project, executable: executable), .invalidRequest)
        }
        XCTAssertEqual(fixture.createdCount, 0)
        XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
        XCTAssertEqual(fixture.sessions.visibleSubscriptionCount, 0)
        await fixture.stop()
    }

    func testTeardownBeforeRunnerRegistersJoinsWithoutLeakingDemand() async throws {
        let fixture = SessionFixture()
        _ = try fixture.acquire("A")
        await fixture.stop()
        XCTAssertEqual(fixture.sessions.storedSessionCount, 0)
        XCTAssertEqual(fixture.script.pendingCount, 0)
    }

    private func assertUnavailable(_ acquisition: ProjectNewsSessions.Acquisition,
                                   _ reason: ProjectNewsSessions.Unavailable,
                                   file: StaticString = #filePath, line: UInt = #line) {
        guard case .unavailable(let actual) = acquisition else {
            return XCTFail("Expected safe refusal", file: file, line: line)
        }
        XCTAssertEqual(actual, reason, file: file, line: line)
    }

    private func call(_ fixture: SessionFixture, number: Int) async throws -> SessionRunner.Call {
        let delivered = expectation(description: "session runner delivered call \(number)")
        fixture.script.observe(number, delivered)
        await fulfillment(of: [delivered], timeout: 2)
        return try XCTUnwrap(fixture.script.calls.first { $0.id == number })
    }

    private func answer(_ fixture: SessionFixture, _ call: SessionRunner.Call,
                        reader: ProjectNewsReader) async {
        let work = reader.currentTask
        fixture.script.complete(call.id, .refused(.busy))
        await work?.value
    }
}

@MainActor
private final class SessionFixture {
    let executable = "/private/session-fixture-only"
    let script = SessionRunner()
    let clock = SessionClock()
    private(set) var createdCount = 0
    private var readers: [ProjectNewsReader] = []
    private var tokens: [ProjectNewsSessions.Subscription] = []
    var expectedUnresolvedEntries = 0
    lazy var sessions = ProjectNewsSessions { [unowned self] executable, _ in
        createdCount += 1
        let reader = ProjectNewsReader(executable: executable,
            runner: { [script] executable, project, limit in await script.run(executable, project, limit) },
            sleep: { [clock] duration in try await clock.sleep(duration) })
        readers.append(reader)
        return reader
    }

    func acquire(_ project: String, executable: String? = nil) throws -> ProjectNewsSessions.Subscription {
        guard case .subscribed(let token) = sessions.acquire(project: project, executable: executable ?? self.executable) else {
            throw NSError(domain: "SessionFixtureRefused", code: 1)
        }
        tokens.append(token)
        return token
    }

    func stop() async {
        tokens.forEach { sessions.release($0) }
        tokens.removeAll()
        let work = readers.compactMap(\.currentTask)
        script.completeAll()
        clock.cancelAll()
        for task in work { await task.value }
        XCTAssertEqual(script.pendingCount, 0)
        XCTAssertEqual(clock.pendingCount, 0)
        XCTAssertEqual(sessions.visibleSubscriptionCount, 0)
        XCTAssertEqual(sessions.storedSessionCount, expectedUnresolvedEntries)
        print("news_sessions_receipt calls=\(script.calls.count) pending_calls=\(script.pendingCount) pending_polls=\(clock.pendingCount) joined=\(work.count) unresolved_entries=\(expectedUnresolvedEntries)")
    }
}

private final class SessionRunner: @unchecked Sendable {
    struct Call { let id: Int; let executable: String; let project: String; let limit: Int }
    private let lock = NSLock()
    private var observed: [Call] = []
    private var pending: [Int: CheckedContinuation<ProjectNewsTransport.Result, Never>] = [:]
    private var watchers: [(Int, XCTestExpectation)] = []
    private var closed = false
    var calls: [Call] { lock.lock(); defer { lock.unlock() }; return observed }
    var pendingCount: Int { lock.lock(); defer { lock.unlock() }; return pending.count }

    func run(_ executable: String, _ project: String, _ limit: Int) async -> ProjectNewsTransport.Result {
        await withCheckedContinuation { continuation in
            lock.lock()
            guard !closed else { lock.unlock(); continuation.resume(returning: .refused(.cancelled)); return }
            let call = Call(id: observed.count + 1, executable: executable, project: project, limit: limit)
            observed.append(call); pending[call.id] = continuation
            let ready = watchers.filter { observed.count >= $0.0 }
            watchers.removeAll { observed.count >= $0.0 }
            lock.unlock()
            ready.forEach { $0.1.fulfill() }
        }
    }

    func observe(_ count: Int, _ expectation: XCTestExpectation) {
        lock.lock()
        if observed.count >= count { lock.unlock(); expectation.fulfill() }
        else { watchers.append((count, expectation)); lock.unlock() }
    }

    func complete(_ id: Int, _ result: ProjectNewsTransport.Result) {
        lock.lock(); let continuation = pending.removeValue(forKey: id); lock.unlock()
        continuation?.resume(returning: result)
    }

    func completeAll() {
        lock.lock(); closed = true; let values = Array(pending.values); pending = [:]; lock.unlock()
        values.forEach { $0.resume(returning: .refused(.cancelled)) }
    }
}

private final class SessionClock: @unchecked Sendable {
    private let lock = NSLock()
    private var pending: [(UUID, CheckedContinuation<Void, Error>)] = []
    private var observed: [UInt64] = []
    private var watchers: [XCTestExpectation] = []
    private var cancelled = Set<UUID>()
    private var closed = false
    var durations: [UInt64] { lock.lock(); defer { lock.unlock() }; return observed }
    var pendingCount: Int { lock.lock(); defer { lock.unlock() }; return pending.count }

    func sleep(_ duration: UInt64) async throws {
        let id = UUID()
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
                lock.lock()
                if closed || cancelled.remove(id) != nil {
                    lock.unlock(); continuation.resume(throwing: CancellationError()); return
                }
                observed.append(duration); pending.append((id, continuation))
                let ready = watchers; watchers = []; lock.unlock()
                ready.forEach { $0.fulfill() }
            }
        } onCancel: { self.cancel(id) }
    }

    func observe(_ expectation: XCTestExpectation) {
        lock.lock()
        if !pending.isEmpty { lock.unlock(); expectation.fulfill() }
        else { watchers.append(expectation); lock.unlock() }
    }

    func fireOne() {
        lock.lock(); let next = pending.isEmpty ? nil : pending.removeFirst(); lock.unlock()
        next?.1.resume()
    }

    private func cancel(_ id: UUID) {
        lock.lock()
        if let index = pending.firstIndex(where: { $0.0 == id }) {
            let continuation = pending.remove(at: index).1
            lock.unlock(); continuation.resume(throwing: CancellationError())
        } else { if !closed { cancelled.insert(id) }; lock.unlock() }
    }

    func cancelAll() {
        lock.lock(); closed = true; let values = pending; pending = []; lock.unlock()
        values.forEach { $0.1.resume(throwing: CancellationError()) }
    }
}
