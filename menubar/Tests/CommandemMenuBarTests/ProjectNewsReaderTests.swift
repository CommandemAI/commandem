import Foundation
import ProjectNewsContract
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProjectNewsReaderTests: XCTestCase {
    func testSuccessfulEmptyIsDifferentFromSourceUnavailable() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        await answer(fixture, first, .news(project: "A", snapshot: "empty", titles: []))
        XCTAssertEqual(fixture.reader.displayed?.rows.count, 0)
        XCTAssertNil(fixture.reader.unavailable)
        fixture.reader.refresh()
        let second = try await call(fixture, number: 2)
        await answer(fixture, second, .unavailable(project: "A"))
        XCTAssertEqual(fixture.reader.displayed?.response.snapshotId, "empty")
        XCTAssertEqual(fixture.reader.unavailable, .unavailable)
    }

    func testDuplicateSourceIDsRemainTwoOrderedSnapshotIndexedRows() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let request = try await call(fixture, number: 1)
        await answer(fixture, request, .news(project: "A", snapshot: "s1", titles: ["first", "second"], duplicateID: true))
        let rows = try XCTUnwrap(fixture.reader.displayed?.rows)
        XCTAssertEqual(rows.map { $0.event.id }, ["same-id", "same-id"])
        XCTAssertEqual(rows.map { $0.event.title }, ["first", "second"])
        XCTAssertEqual(rows.map(\.id), [.init(snapshot: "s1", index: 0), .init(snapshot: "s1", index: 1)])
        XCTAssertEqual(Set(rows.map(\.id)).count, 2)
    }

    func testSemanticBoundaryRejectsWrongProjectCountCoverageAndNullWithoutFallback() async throws {
        let invalid: [[String: Any]] = [
            ["project": "B"], ["count": 9], ["coverage": "all_history"], ["older": "has_more"],
            ["limit": 30], ["git_commit_limit": 11], ["refresh_ms": 0], ["snapshot_id": ""],
            ["events": NSNull()], ["events": [["id": "x", "project": "B", "kind": "run", "ts": "raw", "title": "wrong"]]],
        ]
        for changes in invalid {
            let fixture = NewsReaderFixture()
            addTeardownBlock { await fixture.stop() }
            fixture.reader.activate("A"); fixture.reader.setVisible(true)
            let request = try await call(fixture, number: 1)
            var body = newsTestEnvelope(project: "A", snapshot: "s1", titles: ["one"])
            for (key, value) in changes { body[key] = value }
            await answer(fixture, request, .closed(body: try JSONSerialization.data(withJSONObject: body)))
            XCTAssertNil(fixture.reader.displayed, "A rejected shape must not become an empty success: \(changes.keys)")
            XCTAssertEqual(fixture.reader.unavailable, .incompatibleResponse)
        }
    }

    // RED/GREEN proof (coordinator follow-up, Mission: m-6719091c): before
    // the contract generator gained wire:"default" tolerant decoding,
    // group_count/group_oldest_ts/stale_runs_dropped were REQUIRED fields
    // with no fallback, so ANY response missing them (an older ~/go/bin
    // binary, a not-yet-upgraded fleet node, or the window where the app
    // and CLI are installed separately) decoded as .incompatibleResponse --
    // blanking Project News entirely instead of degrading, violating
    // CLAUDE.md's "Contract resilience" (additive-only; decoders degrade,
    // they don't blank). This test simulates exactly that older producer by
    // stripping all three keys from the envelope, and asserts a healthy,
    // non-empty, defaulted decode -- it is RED against the pre-fix
    // generated ProjectNews.g.swift (confirmed by hand: that decoder calls
    // `try values.decode(...)` unconditionally for these keys, which throws
    // DecodingError.keyNotFound and is caught by ProjectNewsReader's
    // `try?`, producing `.incompatibleResponse` and a nil `displayed`) and
    // GREEN against the fixed one.
    func testOlderProducerMissingGroupAndStaleFieldsDecodesWithDefaults() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let request = try await call(fixture, number: 1)
        var body = newsTestEnvelope(project: "A", snapshot: "pre-upgrade", titles: ["legacy run"])
        body.removeValue(forKey: "stale_runs_dropped")
        if var events = body["events"] as? [[String: Any]] {
            for i in events.indices {
                events[i].removeValue(forKey: "group_count")
                events[i].removeValue(forKey: "group_oldest_ts")
            }
            body["events"] = events
        }
        await answer(fixture, request, .closed(body: try JSONSerialization.data(withJSONObject: body)))
        XCTAssertNil(fixture.reader.unavailable, "an older producer's response must degrade, not blank")
        let displayed = try XCTUnwrap(fixture.reader.displayed, "missing keys must not nil-out the snapshot")
        XCTAssertEqual(displayed.response.staleRunsDropped, 0)
        XCTAssertEqual(displayed.rows.count, 1)
        XCTAssertEqual(displayed.rows.first?.event.title, "legacy run")
        XCTAssertEqual(displayed.rows.first?.event.groupCount, 0)
        XCTAssertEqual(displayed.rows.first?.event.groupOldestTs, "")
    }

    func testProjectGenerationRejectsLateSuccessAndFailureWithoutReleasingDemandEarly() async throws {
        for oldFailure in [false, true] {
            let fixture = NewsReaderFixture()
            addTeardownBlock { await fixture.stop() }
            fixture.reader.activate("A"); fixture.reader.setVisible(true)
            let old = try await call(fixture, number: 1)
            fixture.reader.activate("B")
            XCTAssertNil(fixture.reader.displayed)
            XCTAssertEqual(fixture.script.calls.count, 1, "Old physical work remains owned; B is only pending.")
            await answer(fixture, old, oldFailure ? .unavailable(project: "A") : .news(project: "A", snapshot: "late", titles: ["foreign"]))
            let current = try await call(fixture, number: 2)
            XCTAssertEqual(current.project, "B")
            XCTAssertNil(fixture.reader.displayed)
            XCTAssertNil(fixture.reader.unavailable, "Old failure must not mark B stale.")
            await answer(fixture, current, .news(project: "B", snapshot: "B1", titles: ["mine"]))
            XCTAssertEqual(fixture.reader.displayed?.rows.map { $0.event.title }, ["mine"])
            XCTAssertNil(fixture.reader.unavailable)
        }
    }

    func testSameSnapshotOnlyUpdatesFreshnessWithoutRebuildingDisplayedRows() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        await answer(fixture, first, .news(project: "A", snapshot: "same", titles: ["original"]))
        let frozen = fixture.reader.displayed
        let checked = fixture.reader.checkedAt
        fixture.advanceNow()
        fixture.reader.refresh()
        let second = try await call(fixture, number: 2)
        await answer(fixture, second, .news(project: "A", snapshot: "same", titles: ["same digest is equality token"]))
        XCTAssertEqual(fixture.reader.displayed, frozen)
        XCTAssertNotEqual(fixture.reader.checkedAt, checked)
        XCTAssertNil(fixture.reader.staged)
    }

    func testChangedSnapshotsStageOnlyLatestAndExplicitApplyChangesDisplay() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        await answer(fixture, first, .news(project: "A", snapshot: "one", titles: ["first"]))
        for (number, snapshot) in [(2, "two"), (3, "three")] {
            fixture.reader.refresh()
            let request = try await call(fixture, number: number)
            await answer(fixture, request, .news(project: "A", snapshot: snapshot, titles: [snapshot]))
            XCTAssertEqual(fixture.reader.displayed?.response.snapshotId, "one")
            XCTAssertEqual(fixture.reader.staged?.response.snapshotId, snapshot)
        }
        fixture.reader.applyStaged()
        XCTAssertEqual(fixture.reader.displayed?.response.snapshotId, "three")
        XCTAssertNil(fixture.reader.staged)
        fixture.reader.applyStaged()
        XCTAssertEqual(fixture.reader.displayed?.response.snapshotId, "three")
    }

    func testRefreshFailureRetainsLastGoodAndStagedSnapshot() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        await answer(fixture, first, .news(project: "A", snapshot: "shown", titles: ["shown"]))
        fixture.reader.refresh()
        let second = try await call(fixture, number: 2)
        await answer(fixture, second, .news(project: "A", snapshot: "new", titles: ["pending"]))
        let shown = fixture.reader.displayed, staged = fixture.reader.staged
        fixture.reader.refresh()
        let third = try await call(fixture, number: 3)
        await answer(fixture, third, .unavailable(project: "A"))
        XCTAssertEqual(fixture.reader.displayed, shown)
        XCTAssertEqual(fixture.reader.staged, staged)
        XCTAssertEqual(fixture.reader.unavailable, .unavailable)
    }

    func testHundredRefreshIntentsCoalesceIntoOnePendingInvocation() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        for _ in 0..<100 { fixture.reader.refresh() }
        XCTAssertEqual(fixture.script.calls.count, 1)
        await answer(fixture, first, .news(project: "A", snapshot: "one", titles: []))
        let second = try await call(fixture, number: 2)
        await answer(fixture, second, .news(project: "A", snapshot: "two", titles: []))
        XCTAssertEqual(fixture.script.calls.count, 2)
        XCTAssertNil(fixture.reader.currentTask)
    }

    func testHideCancelsPublicationButShowWaitsForOldCleanupAndRetainsSameProjectRows() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        await answer(fixture, first, .news(project: "A", snapshot: "shown", titles: ["one"]))
        fixture.reader.refresh()
        let old = try await call(fixture, number: 2)
        fixture.reader.setVisible(false)
        XCTAssertEqual(fixture.reader.phase, .waitingCleanup)
        XCTAssertEqual(fixture.reader.displayed?.response.snapshotId, "shown")
        fixture.reader.setVisible(true)
        XCTAssertEqual(fixture.script.calls.count, 2)
        await answer(fixture, old, .news(project: "A", snapshot: "late", titles: ["late"]))
        let fresh = try await call(fixture, number: 3)
        XCTAssertNil(fixture.reader.staged)
        XCTAssertEqual(fixture.reader.displayed?.response.snapshotId, "shown")
        await answer(fixture, fresh, .news(project: "A", snapshot: "fresh", titles: ["fresh"]))
        XCTAssertEqual(fixture.reader.staged?.response.snapshotId, "fresh")
    }

    func testDeactivateClearsExposedProjectAndRowsButKeepsCleanupOwned() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        fixture.reader.deactivate()
        XCTAssertNil(fixture.reader.project)
        XCTAssertNil(fixture.reader.displayed)
        XCTAssertEqual(fixture.reader.phase, .waitingCleanup)
        XCTAssertNotNil(fixture.reader.currentTask)
        await answer(fixture, first, .news(project: "A", snapshot: "late", titles: ["late"]))
        XCTAssertEqual(fixture.reader.phase, .idle)
        XCTAssertNil(fixture.reader.currentTask)
        XCTAssertNil(fixture.reader.displayed)
    }

    func testControlledPollingClampsHintAndHiddenCancelsFuturePoll() async throws {
        for (hint, expected) in [(Int64(1), UInt64(15_000_000_000)), (Int64.max, UInt64(60_000_000_000))] {
            let fixture = NewsReaderFixture()
            addTeardownBlock { await fixture.stop() }
            fixture.reader.activate("A"); fixture.reader.setVisible(true)
            let first = try await call(fixture, number: 1)
            await answer(fixture, first, .news(project: "A", snapshot: "one", titles: [], refresh: hint))
            let poll = expectation(description: "private scheduler received bounded cadence")
            fixture.clock.observeScheduled(poll)
            await fulfillment(of: [poll], timeout: 2)
            XCTAssertEqual(fixture.clock.durations, [expected])
            fixture.clock.fireOne()
            let second = try await call(fixture, number: 2)
            fixture.reader.setVisible(false)
            await answer(fixture, second, .news(project: "A", snapshot: "hidden", titles: []))
            XCTAssertEqual(fixture.script.calls.count, 2)
            XCTAssertEqual(fixture.clock.pendingCount, 0)
        }
    }

    func testBrokenRunnerCannotClaimEarlyClosedLease() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        let first = try await call(fixture, number: 1)
        let open = ProjectNewsTransport.Result(output: Data(), exitCode: nil, failure: .deadline,
            launched: true, childTerminated: false, descriptorsClosed: true)
        await answer(fixture, first, open)
        XCTAssertEqual(fixture.reader.phase, .waitingCleanup)
        XCTAssertNotNil(fixture.reader.currentTask)
        fixture.reader.refresh()
        XCTAssertEqual(fixture.script.calls.count, 1)
        XCTAssertNil(fixture.reader.displayed)
    }

    func testMalformedPartialNonzeroAndCaptureFailureNeverPublishRows() async throws {
        let inputs: [ProjectNewsTransport.Result] = [
            .closed(body: Data("{".utf8)),
            .closed(body: Data("{}".utf8), code: 1),
            .closed(body: Data("{}\n{}".utf8)),
            .closed(body: Data(), failure: .stdoutLimit),
            .closed(body: Data(), failure: .stderrLimit),
            .closed(body: Data(), failure: .deadline),
            .closed(body: Data(), failure: .busy),
        ]
        for input in inputs {
            let fixture = NewsReaderFixture()
            addTeardownBlock { await fixture.stop() }
            fixture.reader.activate("A"); fixture.reader.setVisible(true)
            let request = try await call(fixture, number: 1)
            await answer(fixture, request, input)
            XCTAssertNil(fixture.reader.displayed)
            XCTAssertNotNil(fixture.reader.unavailable)
        }
    }

    func testFixtureTeardownBeforeRunnerRegistrationRejectsFutureContinuation() async {
        let fixture = NewsReaderFixture()
        fixture.reader.activate("A"); fixture.reader.setVisible(true)
        // Do not yield first: the publication Task exists but its fake runner
        // has not necessarily registered. Teardown must still join safely.
        await fixture.stop()
        XCTAssertEqual(fixture.script.pendingCount, 0)
        XCTAssertNil(fixture.reader.currentTask)
        let late = await fixture.script.run("/private/fixture-only", "A", 5)
        XCTAssertEqual(late.failure, .cancelled)
        XCTAssertEqual(fixture.script.pendingCount, 0)
    }

    func testMissingExecutableDoesNotStartInjectedRunner() {
        let script = NewsRunnerScript()
        let reader = ProjectNewsReader(executable: nil, runner: { [script] binary, project, limit in
            await script.run(binary, project, limit)
        })
        reader.activate("A"); reader.setVisible(true)
        XCTAssertNil(reader.refresh())
        XCTAssertTrue(script.calls.isEmpty)
        XCTAssertEqual(reader.unavailable, .unavailable)
        reader.deactivate()
    }

    func testUTF8BaselineHealthyASCII() async throws {
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate("exact-ascii"); fixture.reader.setVisible(true)
        let request = try await call(fixture, number: 1)
        XCTAssertEqual(Array(request.project.utf8), Array("exact-ascii".utf8))
        await answer(fixture, request, .news(project: "exact-ascii", snapshot: "ascii", titles: ["healthy"]))
        XCTAssertEqual(fixture.reader.displayed?.rows.count, 1)
        XCTAssertNil(fixture.reader.unavailable)
    }

    func testUTF8BaselineHealthyExactDecomposed() async throws {
        let project = "Cafe\u{0301}"
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate(project); fixture.reader.setVisible(true)
        let request = try await call(fixture, number: 1)
        XCTAssertEqual(Array(request.project.utf8), Array(project.utf8))
        let result = ProjectNewsTransport.Result.news(project: project, snapshot: "decomposed", titles: ["healthy"])
        let delivered = try JSONDecoder().decode(ProjectNewsResponse.self, from: result.output)
        XCTAssertEqual(Array(delivered.project.utf8), Array(project.utf8))
        await answer(fixture, request, result)
        XCTAssertEqual(fixture.reader.displayed?.rows.count, 1)
        XCTAssertEqual(fixture.reader.displayed.map { Array($0.response.project.utf8) }, Array(project.utf8))
        XCTAssertNil(fixture.reader.unavailable)
    }

    func testUTF8BaselineRejectsWrongByteEquivalentPayload() async throws {
        let requested = "Caf\u{00E9}", wrong = "Cafe\u{0301}"
        XCTAssertEqual(requested, wrong, "Deliver the actual Swift canonical-equivalence condition")
        XCTAssertNotEqual(Array(requested.utf8), Array(wrong.utf8), "The registry byte identities really differ")
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate(requested); fixture.reader.setVisible(true)
        let request = try await call(fixture, number: 1)
        XCTAssertEqual(Array(request.project.utf8), Array(requested.utf8))
        let result = ProjectNewsTransport.Result.news(project: wrong, snapshot: "wrong-byte-project", titles: ["foreign"])
        let delivered = try JSONDecoder().decode(ProjectNewsResponse.self, from: result.output)
        XCTAssertEqual(Array(delivered.project.utf8), Array(wrong.utf8))
        XCTAssertEqual(delivered.events?.map { Array($0.project.utf8) }, [Array(wrong.utf8)])
        await answer(fixture, request, result)
        XCTAssertNil(fixture.reader.displayed, "Do not accept a different registry-byte identity")
        XCTAssertEqual(fixture.reader.unavailable, .incompatibleResponse)
    }

    func testUTF8BaselineRetiresDistinctByteActivation() async throws {
        let first = "Caf\u{00E9}", next = "Cafe\u{0301}"
        XCTAssertEqual(first, next)
        XCTAssertNotEqual(Array(first.utf8), Array(next.utf8))
        let fixture = NewsReaderFixture()
        addTeardownBlock { await fixture.stop() }
        fixture.reader.activate(first); fixture.reader.setVisible(true)
        let delivered = try await call(fixture, number: 1)
        XCTAssertEqual(Array(delivered.project.utf8), Array(first.utf8))
        let oldPublication = try XCTUnwrap(fixture.reader.currentTask)
        fixture.reader.activate(next)
        XCTAssertEqual(fixture.reader.project.map { Array($0.utf8) }, Array(next.utf8))
        XCTAssertTrue(oldPublication.isCancelled, "A distinct-byte project retires prior publication even before physical cleanup")
        XCTAssertEqual(fixture.script.calls.count, 1, "Old work remains held; a replacement must not bypass its lease")
    }

    private func call(_ fixture: NewsReaderFixture, number: Int) async throws -> NewsRunnerScript.Call {
        let delivered = expectation(description: "actual scripted receiving call \(number)")
        fixture.script.observeCount(number, delivered)
        await fulfillment(of: [delivered], timeout: 2)
        return try XCTUnwrap(fixture.script.calls.first { $0.id == number })
    }
    private func answer(_ fixture: NewsReaderFixture, _ call: NewsRunnerScript.Call,
                        _ result: ProjectNewsTransport.Result) async {
        let work = fixture.reader.currentTask
        fixture.script.complete(call.id, result)
        await work?.value
    }
}

private extension ProjectNewsTransport.Result {
    static func closed(body: Data, code: Int32 = 0, failure: ProjectNewsTransport.Failure? = nil) -> Self {
        .init(output: body, exitCode: code, failure: failure, launched: true, childTerminated: true, descriptorsClosed: true)
    }
    static func news(project: String, snapshot: String, titles: [String], duplicateID: Bool = false, refresh: Int64 = 15_000) -> Self {
        let body = newsTestEnvelope(project: project, snapshot: snapshot, titles: titles, duplicateID: duplicateID, refresh: refresh)
        return .closed(body: try! JSONSerialization.data(withJSONObject: body))
    }
    static func unavailable(project: String) -> Self {
        .closed(body: try! JSONSerialization.data(withJSONObject: ["project": project,
            "checked_at": "2026-10-20T00:00:00Z", "reason_code": "source_unavailable", "error": "Unavailable"]), code: 1)
    }
}

private func newsTestEnvelope(project: String, snapshot: String, titles: [String], duplicateID: Bool = false,
                              refresh: Int64 = 15_000) -> [String: Any] {
    // group_count/group_oldest_ts (per event) and stale_runs_dropped (top
    // level) are REQUIRED fields on the generated contract (Mission:
    // m-6719091c) -- the fixture's own "ungrouped"/"nothing dropped"
    // sentinel, matching what a real, ungrouped server response sends.
    ["project": project, "snapshot_id": snapshot, "observed_from": "2026-10-20T00:00:00.0000001Z",
     "observed_at": "2026-10-20T00:00:01Z", "refresh_ms": refresh,
     "coverage": "recent_retained_snapshot", "older": "not_supported", "limit": 5,
     "git_commit_limit": 10, "count": titles.count, "stale_runs_dropped": 0,
     "events": titles.enumerated().map { index, title -> [String: Any] in
         ["id": duplicateID ? "same-id" : "id-\(index)", "kind": "run", "project": project,
          "ts": "2026-10-20T00:00:00.0000001Z", "title": title,
          "group_count": 0, "group_oldest_ts": ""]
     }]
}

@MainActor
private final class NewsReaderFixture {
    let script = NewsRunnerScript()
    let clock = NewsPollClock()
    private var now = Date(timeIntervalSince1970: 1000)
    lazy var reader = ProjectNewsReader(executable: "/private/fixture-only",
        runner: { [script] binary, project, limit in await script.run(binary, project, limit) },
        sleep: { [clock] nanoseconds in try await clock.sleep(nanoseconds) }, now: { [unowned self] in self.now })
    func advanceNow() { now.addTimeInterval(1) }
    func stop() async {
        reader.deactivate()
        let work = reader.currentTask
        script.completeAll()
        clock.cancelAll()
        await work?.value
        XCTAssertEqual(script.pendingCount, 0)
        XCTAssertEqual(clock.pendingCount, 0)
        print("news_controller_receipt calls=\(script.calls.count) pending_calls=\(script.pendingCount) pending_polls=\(clock.pendingCount) tracked_work_joined=true")
    }
}

private final class NewsRunnerScript: @unchecked Sendable {
    struct Call { let id: Int; let executable: String; let project: String; let limit: Int }
    private let lock = NSLock()
    private var observed: [Call] = []
    private var closed = false
    private var pending: [Int: CheckedContinuation<ProjectNewsTransport.Result, Never>] = [:]
    private var watchers: [(Int, XCTestExpectation)] = []
    var calls: [Call] { lock.lock(); defer { lock.unlock() }; return observed }
    var pendingCount: Int { lock.lock(); defer { lock.unlock() }; return pending.count }
    func run(_ executable: String, _ project: String, _ limit: Int) async -> ProjectNewsTransport.Result {
        await withCheckedContinuation { continuation in
            lock.lock()
            guard !closed else { lock.unlock(); continuation.resume(returning: .refused(.cancelled)); return }
            let call = Call(id: observed.count + 1, executable: executable, project: project, limit: limit)
            observed.append(call); pending[call.id] = continuation
            let ready = watchers.filter { observed.count >= $0.0 }; watchers.removeAll { observed.count >= $0.0 }
            lock.unlock()
            ready.forEach { $0.1.fulfill() }
        }
    }
    func observeCount(_ count: Int, _ expectation: XCTestExpectation) {
        lock.lock()
        if observed.count >= count { lock.unlock(); expectation.fulfill() }
        else { watchers.append((count, expectation)); lock.unlock() }
    }
    func complete(_ id: Int, _ result: ProjectNewsTransport.Result) {
        lock.lock(); let continuation = pending.removeValue(forKey: id); lock.unlock()
        continuation?.resume(returning: result)
    }
    func completeAll() {
        lock.lock(); closed = true; let continuations = Array(pending.values); pending = [:]; lock.unlock()
        continuations.forEach { $0.resume(returning: .refused(.cancelled)) }
    }
}

private final class NewsPollClock: @unchecked Sendable {
    private let lock = NSLock()
    private var pending: [(UUID, CheckedContinuation<Void, Error>)] = []
    private var observed: [UInt64] = []
    private var watchers: [XCTestExpectation] = []
    private var cancelled = Set<UUID>()
    var durations: [UInt64] { lock.lock(); defer { lock.unlock() }; return observed }
    var pendingCount: Int { lock.lock(); defer { lock.unlock() }; return pending.count }
    func sleep(_ nanoseconds: UInt64) async throws {
        let id = UUID()
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (continuation: CheckedContinuation<Void, Error>) in
                lock.lock()
                if cancelled.remove(id) != nil { lock.unlock(); continuation.resume(throwing: CancellationError()); return }
                observed.append(nanoseconds); pending.append((id, continuation))
                let ready = watchers; watchers = []; lock.unlock()
                ready.forEach { $0.fulfill() }
            }
        } onCancel: { self.cancel(id) }
    }
    func observeScheduled(_ expectation: XCTestExpectation) {
        lock.lock()
        if !pending.isEmpty { lock.unlock(); expectation.fulfill() }
        else { watchers.append(expectation); lock.unlock() }
    }
    func fireOne() {
        lock.lock(); let value = pending.isEmpty ? nil : pending.removeFirst(); lock.unlock()
        value?.1.resume()
    }
    private func cancel(_ id: UUID) {
        lock.lock()
        if let index = pending.firstIndex(where: { $0.0 == id }) {
            let continuation = pending.remove(at: index).1
            lock.unlock(); continuation.resume(throwing: CancellationError())
        } else { cancelled.insert(id); lock.unlock() }
    }
    func cancelAll() {
        lock.lock(); let values = pending; pending = []; lock.unlock()
        values.forEach { $0.1.resume(throwing: CancellationError()) }
    }
}
