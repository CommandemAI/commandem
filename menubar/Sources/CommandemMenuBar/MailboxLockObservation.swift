import Darwin
import Dispatch
import Foundation

// Mission m-9ed06925: observation only. Closed values cannot accept mailbox
// contents or paths. Never encode a raw Error/errno or provider identity.
enum MailboxLockObservation {
    enum Operation: String, Codable, Sendable {
        case pruneHistory = "prune_history"
        case claimNamed = "claim_named"
        case finishExpired = "finish_expired"
        case finishDelivered = "finish_delivered"
    }
    enum Acquire: String, Codable, Sendable { case acquired, busy, error, refused }
    enum Release: String, Codable, Sendable {
        case released
        case notAcquired = "not_acquired"
        case unlockError = "unlock_error"
        case closeError = "close_error"
        case unlockAndCloseError = "unlock_and_close_error"
    }
    struct Record: Codable, Equatable, Sendable {
        let schema_version: Int
        let producer: String
        let pid: Int32
        let store: String
        let operation: Operation
        let wait_ns: UInt64
        let hold_ns: UInt64?
        let attempts: Int
        let acquire: Acquire
        let release: Release
        let hold_lower_bound: Bool
        let observed_at: String
        let acquired_at: String?
        let released_at: String?
    }
    struct Runtime: Sendable {
        let enabled: Bool
        let pid: Int32
        let now: @Sendable () -> UInt64
        let wallNow: @Sendable () -> Date
        let write: @Sendable (Data) -> Void

        static func enabled(environment: [String: String]) -> Bool {
            environment["COMMANDEM_TRACE_MAILBOX_LOCKS"] == "1"
        }
        static let process = Runtime(
            enabled: enabled(environment: ProcessInfo.processInfo.environment)
                || ProcessInfo.processInfo.commandemStoredSwitch("TRACE_MAILBOX_LOCKS") == "1",
            pid: getpid(), now: { DispatchTime.now().uptimeNanoseconds }, wallNow: { Date() },
            write: { data in
                // One best-effort write; never repeat or log an error.
                // Normal app init already ignores SIGPIPE before the watcher
                // starts. Other caller contexts are not granted that guarantee.
                data.withUnsafeBytes { bytes in
                    _ = Darwin.write(STDERR_FILENO, bytes.baseAddress, bytes.count)
                }
            })
    }
    final class Recorder: @unchecked Sendable {
        static let process = Recorder(runtime: .process)
        static let limit = 256
        fileprivate let runtime: Runtime
        private let budget = NSLock()
        private var attemptedRecords = 0

        init(runtime: Runtime) { self.runtime = runtime }

        func begin(_ operation: Operation) -> Attempt? {
            guard runtime.enabled else { return nil }
            return Attempt(recorder: self, operation: operation)
        }
        fileprivate func publish(_ record: Record) {
            budget.lock()
            let admitted = attemptedRecords < Self.limit
            if admitted { attemptedRecords += 1 }
            budget.unlock()
            guard admitted, let encoded = try? JSONEncoder().encode(record) else { return }
            var line = Data("commandem-mailbox-lock: ".utf8)
            line.append(encoded)
            line.append(0x0a)
            runtime.write(line)
        }
    }
    struct Acquisition {
        let instant: UInt64
        let wall: Date
    }
    struct Attempt {
        fileprivate let recorder: Recorder
        let operation: Operation
        func now() -> UInt64 { recorder.runtime.now() }
        func acquired() -> Acquisition { Acquisition(instant: now(), wall: recorder.runtime.wallNow()) }
        func wallNow() -> Date { recorder.runtime.wallNow() }
        private func elapsed(_ end: UInt64, since start: UInt64) -> UInt64 {
            end >= start ? end - start : 0
        }
        private func stamp(_ value: Date) -> String {
            let formatter = ISO8601DateFormatter()
            formatter.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
            formatter.timeZone = TimeZone(secondsFromGMT: 0)
            return formatter.string(from: value)
        }
        // Call only after close has been attempted on the descriptor. Safety
        // prechecks have zero attempts/wait; native busy is never timed_out.
        func refused(_ result: Acquire, attempts: Int,
                     waitStarted: UInt64? = nil, waitEnded: UInt64? = nil) {
            let wait = waitStarted.flatMap { start in waitEnded.map { elapsed($0, since: start) } } ?? 0
            recorder.publish(Record(schema_version: 1, producer: "native_app", pid: recorder.runtime.pid,
                store: "named_mailbox", operation: operation, wait_ns: wait, hold_ns: nil,
                attempts: attempts, acquire: result, release: .notAcquired, hold_lower_bound: false,
                observed_at: stamp(wallNow()), acquired_at: nil, released_at: nil))
        }
        // Both clocks are captured at the OS boundary; encoding/publication
        // follows unlock AND close. A failed unlock stops its lower bound
        // immediately BEFORE that syscall, never claims a released_at.
        func released(waitStarted: UInt64, acquired: Acquisition, holdEnded: UInt64,
                      releasedAt: Date?, release: Release, lowerBound: Bool) {
            recorder.publish(Record(schema_version: 1, producer: "native_app", pid: recorder.runtime.pid,
                store: "named_mailbox", operation: operation,
                wait_ns: elapsed(acquired.instant, since: waitStarted),
                hold_ns: elapsed(holdEnded, since: acquired.instant), attempts: 1,
                acquire: .acquired, release: release, hold_lower_bound: lowerBound,
                observed_at: stamp(wallNow()), acquired_at: stamp(acquired.wall),
                released_at: releasedAt.map(stamp)))
        }
    }
}
