import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class MailboxLockObservationTests: XCTestCase {
    private final class Capture: @unchecked Sendable {
        private let lock = NSLock()
        private var storage: [Data] = []
        private var ticks: [UInt64]
        private var boundaries: [Bool] = []
        init(ticks: [UInt64] = []) { self.ticks = ticks }
        func next() -> UInt64 {
            lock.lock(); defer { lock.unlock() }
            return ticks.isEmpty ? 1_000 : ticks.removeFirst()
        }
        func append(_ data: Data) { lock.lock(); storage.append(data); lock.unlock() }
        func boundary(_ value: Bool) { lock.lock(); boundaries.append(value); lock.unlock() }
        var data: [Data] { lock.lock(); defer { lock.unlock() }; return storage }
        var boundaryResults: [Bool] { lock.lock(); defer { lock.unlock() }; return boundaries }
    }
    private let wall = Date(timeIntervalSince1970: 1_700_000_000)
    private let prefix = Data("commandem-mailbox-lock: ".utf8)

    private func recorder(_ capture: Capture, enabled: Bool = true,
                          write: (@Sendable (Data) -> Void)? = nil) -> MailboxLockObservation.Recorder {
        let date = wall
        return .init(runtime: .init(enabled: enabled, pid: 123,
                                   now: { capture.next() }, wallNow: { date },
                                   write: write ?? { capture.append($0) }))
    }
    private func decoded(_ data: Data) throws -> MailboxLockObservation.Record {
        XCTAssertTrue(data.starts(with: prefix))
        XCTAssertEqual(data.last, 0x0a)
        return try JSONDecoder().decode(MailboxLockObservation.Record.self,
                                       from: data.dropFirst(prefix.count))
    }

    func testLiteralOptInAndDisabledRealStoreDoNotEmit() throws {
        for value in ["", "0", "true", "yes", "01"] {
            XCTAssertFalse(MailboxLockObservation.Runtime.enabled(
                environment: ["COMMANDEM_TRACE_MAILBOX_LOCKS": value]))
        }
        XCTAssertFalse(MailboxLockObservation.Runtime.enabled(environment: [:]))
        XCTAssertTrue(MailboxLockObservation.Runtime.enabled(environment: ["COMMANDEM_TRACE_MAILBOX_LOCKS": "1"]))
        let capture = Capture()
        let directory = try directory()
        try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true,
                                           lockObservations: recorder(capture, enabled: false))
        XCTAssertTrue(capture.data.isEmpty)
        try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: recorder(capture))
        XCTAssertEqual(capture.data.count, 1, "positive control must exercise the production store seam")
    }

    func testExactClosedKeysArithmeticAndUTCTimestamps() throws {
        let capture = Capture(ticks: [100, 150])
        let attempt = try XCTUnwrap(recorder(capture).begin(.claimNamed))
        let start = attempt.now()
        let acquired = attempt.acquired()
        attempt.released(waitStarted: start, acquired: acquired, holdEnded: 250,
                         releasedAt: wall, release: .released, lowerBound: false)
        let line = try XCTUnwrap(capture.data.first)
        let record = try decoded(line)
        XCTAssertEqual(record.schema_version, 1)
        XCTAssertEqual(record.producer, "native_app")
        XCTAssertEqual(record.pid, 123)
        XCTAssertEqual(record.store, "named_mailbox")
        XCTAssertEqual(record.operation, .claimNamed)
        XCTAssertEqual(record.wait_ns, 50)
        XCTAssertEqual(record.hold_ns, 100)
        XCTAssertEqual(record.attempts, 1)
        XCTAssertEqual(record.acquire, .acquired)
        XCTAssertEqual(record.release, .released)
        XCTAssertFalse(record.hold_lower_bound)
        XCTAssertTrue(record.observed_at.hasSuffix("Z"))
        XCTAssertEqual(record.acquired_at, record.released_at)
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: line.dropFirst(prefix.count)) as? [String: Any])
        XCTAssertEqual(Set(json.keys), Set(["schema_version", "producer", "pid", "store", "operation",
            "wait_ns", "hold_ns", "attempts", "acquire", "release", "hold_lower_bound",
            "observed_at", "acquired_at", "released_at"]))
    }

    func testUnacquiredAndUnlockFailureDoNotClaimHoldOrRelease() throws {
        let capture = Capture()
        let attempt = try XCTUnwrap(recorder(capture).begin(.pruneHistory))
        attempt.refused(.busy, attempts: 1, waitStarted: 100, waitEnded: 140)
        let busy = try decoded(XCTUnwrap(capture.data.first))
        XCTAssertEqual(busy.wait_ns, 40)
        XCTAssertNil(busy.hold_ns)
        XCTAssertNil(busy.acquired_at)
        XCTAssertNil(busy.released_at)
        XCTAssertEqual(busy.release, .notAcquired)
        attempt.released(waitStarted: 10, acquired: .init(instant: 20, wall: wall),
                         holdEnded: 30, releasedAt: nil, release: .unlockError, lowerBound: true)
        let uncertain = try decoded(XCTUnwrap(capture.data.last))
        XCTAssertEqual(uncertain.hold_ns, 10)
        XCTAssertTrue(uncertain.hold_lower_bound)
        XCTAssertNil(uncertain.released_at)
    }

    func testRecordBudgetIncludesRefusalsAndStopsAt256() throws {
        let capture = Capture()
        let recorder = recorder(capture)
        for _ in 0..<300 { recorder.begin(.pruneHistory)?.refused(.refused, attempts: 0) }
        XCTAssertEqual(capture.data.count, 256)
        for line in capture.data {
            let record = try decoded(line)
            XCTAssertEqual(record.wait_ns, 0)
            XCTAssertEqual(record.attempts, 0)
            XCTAssertNil(record.hold_ns)
        }
    }

    func testRealBusyIsOneAttemptThenReleasedHolderAllowsPositiveControl() throws {
        let directory = try directory()
        let path = directory.appendingPathComponent(".mailbox.lck").path
        let holder = Darwin.open(path, O_RDWR | O_CREAT | O_NOFOLLOW | O_CLOEXEC, 0o600)
        XCTAssertGreaterThanOrEqual(holder, 0)
        guard holder >= 0 else { return }
        defer { Darwin.close(holder) }
        XCTAssertEqual(flock(holder, LOCK_EX | LOCK_NB), 0)
        let capture = Capture()
        let recorder = recorder(capture)
        XCTAssertThrowsError(try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: recorder)) {
            guard case NamedAnnounceStore.Refusal.busy = $0 else { return XCTFail("unchanged busy refusal required") }
        }
        let busy = try decoded(XCTUnwrap(capture.data.first))
        XCTAssertEqual(busy.acquire, .busy)
        XCTAssertEqual(busy.attempts, 1)
        XCTAssertNil(busy.hold_ns)
        XCTAssertEqual(flock(holder, LOCK_UN), 0)
        try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: recorder)
        XCTAssertEqual(try decoded(XCTUnwrap(capture.data.last)).acquire, .acquired)
    }

    func testRealStoreSinkCanAcquireLockAndSeesNoFixtureContent() throws {
        let directory = try directory()
        let path = directory.appendingPathComponent(".mailbox.lck").path
        let capture = Capture()
        let recorder = recorder(capture, write: { data in
            let file = Darwin.open(path, O_RDWR | O_NOFOLLOW | O_CLOEXEC)
            let acquired = file >= 0 && flock(file, LOCK_EX | LOCK_NB) == 0
            if file >= 0 { _ = flock(file, LOCK_UN); Darwin.close(file) }
            capture.boundary(acquired)
            capture.append(data)
        })
        try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: recorder)
        XCTAssertEqual(capture.boundaryResults, [true], "red if publishing moves inside the critical section")
        let text = String(decoding: try XCTUnwrap(capture.data.first), as: UTF8.self)
        XCTAssertFalse(text.contains(directory.path))
        XCTAssertFalse(text.contains(".mailbox.lck"))
        XCTAssertFalse(text.contains("timeout"))
    }

    private func directory() throws -> URL {
        let raw = FileManager.default.temporaryDirectory
            .appendingPathComponent("mailbox-lock-observation-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: raw, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: raw) }
        guard let physical = realpath(raw.path, nil) else { throw NamedAnnounceStore.Refusal.unsafeDirectory }
        defer { free(physical) }
        return URL(fileURLWithPath: String(cString: physical), isDirectory: true)
    }
}


// External integration fragment. Append this class to the one final test file;
// do not add a fourth compiled production/test file to the root's slice.
final class MailboxLockObservationIntegrationTests: XCTestCase {
    private final class State: @unchecked Sendable {
        private let mutex = NSLock()
        private var instant: UInt64 = 0
        private let origin = Date()
        private var lines: [Data] = []
        private var actions: [String] = []
        private var lockDescriptor: Int32 = -1
        private var acquisitions = 0
        func now() -> UInt64 { mutex.lock(); defer { mutex.unlock() }; return instant }
        func wallNow() -> Date {
            mutex.lock(); defer { mutex.unlock() }
            return origin.addingTimeInterval(Double(instant) / 1_000_000_000)
        }
        func advance(_ nanoseconds: UInt64) { mutex.lock(); instant += nanoseconds; mutex.unlock() }
        func action(_ value: String) { mutex.lock(); actions.append(value); mutex.unlock() }
        func acquiredFD(_ fd: Int32) {
            mutex.lock(); lockDescriptor = fd; acquisitions += 1; mutex.unlock()
        }
        func append(_ data: Data) { mutex.lock(); lines.append(data); mutex.unlock() }
        var data: [Data] { mutex.lock(); defer { mutex.unlock() }; return lines }
        var events: [String] { mutex.lock(); defer { mutex.unlock() }; return actions }
        var descriptor: Int32 { mutex.lock(); defer { mutex.unlock() }; return lockDescriptor }
        var attempts: Int { mutex.lock(); defer { mutex.unlock() }; return acquisitions }
    }
    private enum Fault: CaseIterable, Equatable, Sendable { case none, unlock, close, both }
    private let prefix = Data("commandem-mailbox-lock: ".utf8)
    private let recipient = "codex@11111111-1111-4111-8111-111111111111"

    private func recorder(_ state: State, enabled: Bool = true,
                          write: (@Sendable (Data) -> Void)? = nil) -> MailboxLockObservation.Recorder {
        .init(runtime: .init(enabled: enabled, pid: getpid(), now: { state.now() },
                            wallNow: { state.wallNow() }, write: write ?? { state.append($0) }))
    }
    private func syscalls(_ state: State, fault: Fault = .none,
                          wait: UInt64 = 0, unlockCost: UInt64 = 0,
                          closeCost: UInt64 = 0) -> NamedAnnounceStore.LockSystemCalls {
        .init(flockCall: { fd, command in
            if command == (LOCK_EX | LOCK_NB) {
                state.acquiredFD(fd)
                state.action("flock_ex")
                state.advance(wait)
                return flock(fd, command)
            }
            state.action("flock_un")
            state.advance(unlockCost)
            if fault == .unlock || fault == .both { errno = EIO; return -1 }
            return flock(fd, command)
        }, close: { fd in
            state.action("close")
            state.advance(closeCost)
            if fault == .close || fault == .both { errno = EIO; return -1 }
            return Darwin.close(fd)
        })
    }
    private func rows(_ state: State) throws -> [MailboxLockObservation.Record] {
        try state.data.map { line in
            XCTAssertTrue(line.starts(with: prefix))
            XCTAssertEqual(line.last, 0x0a)
            return try JSONDecoder().decode(MailboxLockObservation.Record.self,
                                           from: line.dropFirst(prefix.count))
        }
    }
    private func directory() throws -> URL {
        var template = Array("/private/var/tmp/cm-native-lock-integration-XXXXXX".utf8CString)
        let path = try XCTUnwrap(template.withUnsafeMutableBufferPointer { buffer -> String? in
            guard let base = buffer.baseAddress, mkdtemp(base) != nil else { return nil }
            return String(cString: base)
        })
        let root = URL(fileURLWithPath: path, isDirectory: true)
        addTeardownBlock { try FileManager.default.removeItem(at: root) }
        let directory = root.appendingPathComponent("announce_named", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        guard let resolved = realpath(directory.path, nil) else { throw NamedAnnounceStore.Refusal.unsafeDirectory }
        defer { free(resolved) }
        XCTAssertEqual(String(cString: resolved), directory.path)
        var attributes = stat()
        XCTAssertEqual(lstat(directory.path, &attributes), 0)
        XCTAssertEqual(attributes.st_mode & mode_t(S_IFMT), mode_t(S_IFDIR))
        XCTAssertEqual(attributes.st_mode & mode_t(0o7777), mode_t(0o700))
        XCTAssertEqual(attributes.st_uid, geteuid())
        return directory
    }
    private func record(_ id: String, now: Date, outcome: NamedAnnounceRecord.Outcome = .stored,
                        resolved: Date? = nil, expired: Bool = false) -> NamedAnnounceRecord {
        let created = now.addingTimeInterval(expired ? -8 * 24 * 60 * 60 : -3600)
        return .init(schema_version: 1, id: id, name: "fixture", project: "Fixture",
                     preference_key: "Fixture", message: outcome == .stored ? "synthetic private body sentinel" : nil,
                     from: nil, from_project: nil, options: outcome == .stored ? ["continue"] : nil,
                     created_at: NamedAnnounceRecord.stamp(created),
                     expires_at: NamedAnnounceRecord.stamp(created.addingTimeInterval(7 * 24 * 60 * 60)),
                     outcome: outcome, resolved_at: resolved.map(NamedAnnounceRecord.stamp),
                     recipient_address: outcome == .delivered ? recipient : nil)
    }
    @discardableResult
    private func stage(_ record: NamedAnnounceRecord, in directory: URL) throws -> Data {
        guard record.valid() else { throw NamedAnnounceStore.Refusal.invalidRecord }
        let data = try JSONEncoder().encode(record)
        let file = Darwin.open(directory.appendingPathComponent(record.id + ".json").path,
                               O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard file >= 0 else { throw NamedAnnounceStore.Refusal.io }
        defer { Darwin.close(file) }
        try data.withUnsafeBytes { bytes in
            var offset = 0
            while offset < bytes.count {
                let count = Darwin.write(file, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                if count < 0 && errno == EINTR { continue }
                guard count > 0 else { throw NamedAnnounceStore.Refusal.io }
                offset += count
            }
        }
        return data
    }
    private func saved(_ record: NamedAnnounceRecord, in directory: URL) throws -> NamedAnnounceRecord {
        try JSONDecoder().decode(NamedAnnounceRecord.self,
            from: Data(contentsOf: directory.appendingPathComponent(record.id + ".json")))
    }

    func testAllFourRealStoreOperationsKeepDurableOutcomesAndClosedLabels() throws {
        let directory = try directory(), now = Date(), state = State()
        let live = record("private-live", now: now)
        let expired = record("private-expired", now: now, expired: true)
        try stage(live, in: directory)
        try stage(expired, in: directory)
        for index in 0...NamedAnnounceStore.maxHistory {
            try stage(record("history-\(index)", now: now, outcome: .delivered,
                             resolved: now.addingTimeInterval(-3500 + Double(index))), in: directory)
        }
        let observer = recorder(state)
        try NamedAnnounceStore.pruneHistory(directory: directory, lockObservations: observer)
        let names = try FileManager.default.contentsOfDirectory(atPath: directory.path)
        XCTAssertEqual(names.filter { $0.hasPrefix("history-") }.count, NamedAnnounceStore.maxHistory)
        XCTAssertFalse(names.contains("history-0.json"))
        XCTAssertTrue(names.contains("history-\(NamedAnnounceStore.maxHistory).json"))
        XCTAssertEqual(try saved(live, in: directory), live)
        XCTAssertEqual(try saved(expired, in: directory), expired)
        let uncertain = try NamedAnnounceStore.claim(live, recipient: recipient, now: now,
                                                     directory: directory, lockObservations: observer)
        XCTAssertEqual(try saved(live, in: directory), uncertain)
        XCTAssertEqual(uncertain.outcome, .uncertain)
        XCTAssertNil(uncertain.message)
        XCTAssertNil(uncertain.options)
        XCTAssertEqual(uncertain.recipient_address, recipient)
        try NamedAnnounceStore.finish(uncertain, outcome: .delivered, recipient: recipient,
                                      now: now.addingTimeInterval(1), directory: directory, lockObservations: observer)
        let delivered = try saved(live, in: directory)
        XCTAssertEqual(delivered.outcome, .delivered)
        XCTAssertTrue(delivered.valid())
        XCTAssertNil(delivered.message)
        XCTAssertNil(delivered.options)
        try NamedAnnounceStore.finish(expired, outcome: .expired, now: now,
                                      directory: directory, lockObservations: observer)
        let ended = try saved(expired, in: directory)
        XCTAssertEqual(ended.outcome, .expired)
        XCTAssertTrue(ended.valid())
        XCTAssertNil(ended.message)
        XCTAssertNil(ended.options)
        XCTAssertNil(ended.recipient_address)
        XCTAssertEqual(try NamedAnnounceStore.pending(directory: directory, now: now), [])
        let observations = try rows(state)
        XCTAssertEqual(observations.map(\.operation), [.pruneHistory, .claimNamed, .finishDelivered, .finishExpired])
        for (line, row) in zip(state.data, observations) {
            XCTAssertEqual(row.producer, "native_app")
            XCTAssertEqual(row.pid, getpid())
            XCTAssertEqual(row.store, "named_mailbox")
            XCTAssertEqual(row.attempts, 1)
            XCTAssertEqual(row.acquire, .acquired)
            XCTAssertEqual(row.release, .released)
            XCTAssertNotNil(row.hold_ns)
            XCTAssertFalse(row.hold_lower_bound)
            XCTAssertNotNil(row.acquired_at)
            XCTAssertNotNil(row.released_at)
            XCTAssertTrue(row.observed_at.hasSuffix("Z"))
            let object = try XCTUnwrap(JSONSerialization.jsonObject(with: line.dropFirst(prefix.count)) as? [String: Any])
            XCTAssertEqual(Set(object.keys), Set(["schema_version", "producer", "pid", "store", "operation", "wait_ns", "hold_ns", "attempts", "acquire", "release", "hold_lower_bound", "observed_at", "acquired_at", "released_at"]))
            let text = String(decoding: line, as: UTF8.self)
            for sentinel in [directory.path, live.id, expired.id, live.name, live.project,
                             recipient, "synthetic private body sentinel", "continue"] {
                XCTAssertFalse(text.contains(sentinel), "closed diagnostic leaked a private fixture field")
            }
        }
    }

    // 2026-11-03: `announce --to @name` refused ("named store is busy ... held
    // across ~122-127 attempts over 5.0s") because the drain's history prune
    // held .mailbox.lck for its whole directory scan on every 3s tick, even
    // with nothing to remove. The steady-state tick must not take the lock,
    // and a real prune may hold it only for the deletions.
    func testSteadyStatePruneTakesNoLockAndRemovalHoldsOnlyTheDeletes() throws {
        let directory = try directory(), now = Date()
        let realClock = MailboxLockObservation.Runtime(
            enabled: true, pid: getpid(), now: { DispatchTime.now().uptimeNanoseconds },
            wallNow: { Date() }, write: { _ in })
        let holds = HoldCapture()
        let observer = MailboxLockObservation.Recorder(runtime: .init(
            enabled: true, pid: getpid(), now: realClock.now, wallNow: realClock.wallNow,
            write: { holds.add($0) }))
        for index in 0..<NamedAnnounceStore.maxHistory {
            _ = try stage(record("history-\(index)", now: now, outcome: .delivered,
                                 resolved: now.addingTimeInterval(-3500 + Double(index))), in: directory)
        }
        try NamedAnnounceStore.pruneHistory(directory: directory, lockObservations: observer)
        XCTAssertEqual(holds.count, 0, "PRUNE_STEADY_STATE_MUST_NOT_LOCK: nothing to remove means no lock")
        // Three over the cap: the lock is taken, only for the three deletes.
        for index in NamedAnnounceStore.maxHistory..<(NamedAnnounceStore.maxHistory + 3) {
            _ = try stage(record("history-\(index)", now: now, outcome: .delivered,
                                 resolved: now.addingTimeInterval(-3500 + Double(index))), in: directory)
        }
        try NamedAnnounceStore.pruneHistory(directory: directory, lockObservations: observer)
        XCTAssertEqual(holds.count, 1)
        let hold = try XCTUnwrap(holds.lastHoldNanoseconds)
        print("MAILBOX_PRUNE_HOLD_NS removal_of_3_over_\(NamedAnnounceStore.maxHistory)=\(hold)")
        XCTAssertLessThan(hold, 250_000_000, "the critical section is a few unlinks, not a directory scan")
    }

    private final class HoldCapture: @unchecked Sendable {
        private let mutex = NSLock()
        private var records: [MailboxLockObservation.Record] = []
        var count: Int { mutex.lock(); defer { mutex.unlock() }; return records.count }
        var lastHoldNanoseconds: UInt64? { mutex.lock(); defer { mutex.unlock() }; return records.last?.hold_ns }
        func add(_ line: Data) {
            let prefix = Data("commandem-mailbox-lock: ".utf8)
            guard line.starts(with: prefix),
                  let record = try? JSONDecoder().decode(MailboxLockObservation.Record.self,
                                                        from: line.dropFirst(prefix.count)) else { return }
            mutex.lock(); records.append(record); mutex.unlock()
        }
    }

    func testRealBusyIsOneShotAndReleasedHolderAdmitsSameOperation() throws {
        let directory = try directory(), state = State()
        let path = directory.appendingPathComponent(".mailbox.lck").path
        let holder = Darwin.open(path, O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
        guard holder >= 0 else { throw NamedAnnounceStore.Refusal.io }
        defer { _ = flock(holder, LOCK_UN); Darwin.close(holder) }
        guard flock(holder, LOCK_EX | LOCK_NB) == 0 else { throw NamedAnnounceStore.Refusal.io }
        let observer = recorder(state), calls = syscalls(state)
        XCTAssertThrowsError(try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: observer,
                                                                lockSystemCalls: calls)) {
            guard case NamedAnnounceStore.Refusal.busy = $0 else { return XCTFail("original busy refusal changed") }
        }
        let busy = try XCTUnwrap(rows(state).first)
        XCTAssertEqual(state.attempts, 1)
        XCTAssertEqual(busy.acquire, .busy)
        XCTAssertEqual(busy.release, .notAcquired)
        XCTAssertEqual(busy.attempts, 1)
        XCTAssertNil(busy.hold_ns)
        XCTAssertNil(busy.acquired_at)
        XCTAssertNil(busy.released_at)
        XCTAssertEqual(flock(holder, LOCK_UN), 0)
        try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: observer, lockSystemCalls: calls)
        XCTAssertEqual(state.attempts, 2)
        XCTAssertEqual(try rows(state).map(\.acquire), [.busy, .acquired])
    }

    func testRealStoreCallbackRunsAfterUnlockAndDescriptorClose() throws {
        let directory = try directory(), state = State()
        let path = directory.appendingPathComponent(".mailbox.lck").path
        let observer = recorder(state, write: { data in
            state.action("sink")
            errno = 0
            let descriptorClosed = Darwin.fcntl(state.descriptor, F_GETFD) == -1 && errno == EBADF
            state.action(descriptorClosed ? "descriptor_closed" : "descriptor_still_open")
            let other = Darwin.open(path, O_RDWR | O_NOFOLLOW | O_CLOEXEC)
            let acquired = other >= 0 && flock(other, LOCK_EX | LOCK_NB) == 0
            state.action(acquired ? "other_acquired" : "other_refused")
            if other >= 0 { _ = flock(other, LOCK_UN); Darwin.close(other) }
            state.append(data)
        })
        try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: observer,
                                           lockSystemCalls: syscalls(state))
        XCTAssertEqual(state.events, ["flock_ex", "flock_un", "close", "sink", "descriptor_closed", "other_acquired"])
        XCTAssertEqual(try rows(state).count, 1)
    }

    func testActualHeldReleaseSeparatesDeliveredWaitAndBodyActions() throws {
        for pair in [(wait: UInt64(120_000_000), hold: UInt64(4_000_000)),
                     (wait: UInt64(0), hold: UInt64(120_000_000))] {
            let directory = try directory(), state = State()
            let path = directory.appendingPathComponent(".mailbox.lck").path
            let file = Darwin.open(path, O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
            guard file >= 0 else { throw NamedAnnounceStore.Refusal.io }
            var released = false
            defer { if !released { _ = flock(file, LOCK_UN); Darwin.close(file) } }
            let attempt = try XCTUnwrap(recorder(state).begin(.claimNamed))
            let started = attempt.now()
            state.advance(pair.wait) // delivered acquisition action, not a clock read
            guard flock(file, LOCK_EX | LOCK_NB) == 0 else { throw NamedAnnounceStore.Refusal.io }
            let acquired = attempt.acquired()
            let held = NamedAnnounceStore.HeldMailboxLock(descriptor: file, observation: attempt,
                waitStarted: started, acquired: acquired, systemCalls: syscalls(state))
            state.advance(pair.hold) // delivered critical-section work before release
            held.release()
            released = true
            let result = try XCTUnwrap(rows(state).first)
            XCTAssertEqual(result.wait_ns, pair.wait)
            XCTAssertEqual(result.hold_ns, pair.hold)
            XCTAssertEqual(result.release, .released)
            XCTAssertFalse(result.hold_lower_bound)
            XCTAssertEqual(state.now(), pair.wait + pair.hold, "mere clock reads must never advance the fake clock")
        }
    }

    func testActualHeldReleaseFaultsRespectBeforeUnlockLowerBound() throws {
        for fault in Fault.allCases {
            let directory = try directory(), state = State()
            let file = Darwin.open(directory.appendingPathComponent(".mailbox.lck").path,
                                   O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
            guard file >= 0 else { throw NamedAnnounceStore.Refusal.io }
            var closedByRelease = false
            defer { if !closedByRelease { _ = flock(file, LOCK_UN); Darwin.close(file) } }
            let attempt = try XCTUnwrap(recorder(state).begin(.finishDelivered))
            let started = attempt.now()
            state.advance(5_000_000)
            guard flock(file, LOCK_EX | LOCK_NB) == 0 else { throw NamedAnnounceStore.Refusal.io }
            let acquired = attempt.acquired()
            let held = NamedAnnounceStore.HeldMailboxLock(descriptor: file, observation: attempt,
                waitStarted: started, acquired: acquired,
                systemCalls: syscalls(state, fault: fault, unlockCost: 7_000_000, closeCost: 11_000_000))
            state.advance(10_000_000)
            held.release()
            closedByRelease = fault != .close && fault != .both
            let row = try XCTUnwrap(rows(state).first)
            let expected: MailboxLockObservation.Release
            switch fault {
            case .none: expected = .released
            case .unlock: expected = .unlockError
            case .close: expected = .closeError
            case .both: expected = .unlockAndCloseError
            }
            let unlockFailed = fault == .unlock || fault == .both
            XCTAssertEqual(row.release, expected)
            XCTAssertEqual(row.wait_ns, 5_000_000)
            XCTAssertEqual(row.hold_ns, unlockFailed ? 10_000_000 : 17_000_000)
            XCTAssertEqual(row.hold_lower_bound, unlockFailed)
            XCTAssertEqual(row.released_at == nil, unlockFailed)
            XCTAssertEqual(state.now(), 33_000_000)
            XCTAssertEqual(state.events, ["flock_un", "close"])
            if closedByRelease {
                errno = 0
                XCTAssertEqual(Darwin.fcntl(file, F_GETFD), -1)
                XCTAssertEqual(errno, EBADF)
            } else {
                XCTAssertNotEqual(Darwin.fcntl(file, F_GETFD), -1, "injected close failure must retain owned FD until cleanup")
            }
        }
    }

    func testActualSafetyRefusalAndOpenErrorRemainClosedAndDoNotMutateOutside() throws {
        for symlink in [false, true] {
            let directory = try directory(), state = State()
            let lock = directory.appendingPathComponent(".mailbox.lck")
            let outside = directory.appendingPathComponent("private-outside")
            let bytes = Data("synthetic outside sentinel".utf8)
            try bytes.write(to: outside)
            if symlink {
                XCTAssertEqual(Darwin.symlink(outside.path, lock.path), 0)
            } else {
                let file = Darwin.open(lock.path, O_RDWR | O_CREAT | O_EXCL | O_NOFOLLOW | O_CLOEXEC, 0o600)
                guard file >= 0 else { throw NamedAnnounceStore.Refusal.io }
                XCTAssertEqual(Darwin.fchmod(file, 0o640), 0)
                Darwin.close(file)
            }
            let observer = recorder(state)
            XCTAssertThrowsError(try NamedAnnounceStore.pruneHistory(directory: directory, alwaysLock: true, lockObservations: observer,
                                                                    lockSystemCalls: syscalls(state))) {
                if symlink {
                    guard case NamedAnnounceStore.Refusal.unsafeFile = $0 else { return XCTFail("original open refusal changed") }
                } else {
                    guard case NamedAnnounceStore.Refusal.busy = $0 else { return XCTFail("original metadata refusal changed") }
                }
            }
            let result = try XCTUnwrap(rows(state).first)
            XCTAssertEqual(result.acquire, symlink ? .error : .refused)
            XCTAssertEqual(result.release, .notAcquired)
            XCTAssertEqual(result.attempts, 0)
            XCTAssertNil(result.hold_ns)
            XCTAssertEqual(state.attempts, 0)
            XCTAssertEqual(try Data(contentsOf: outside), bytes)
        }
    }
}
