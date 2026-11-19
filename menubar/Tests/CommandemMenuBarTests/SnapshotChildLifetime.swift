import Darwin
import Dispatch
import Foundation

/// Test-only independent renderer ownership. The Python watchdog detaches
/// before it launches the renderer and monitors this process's pipe, so killing
/// XCTest also terminates/reaps that exact owned renderer, not just its waiter.
enum SnapshotChildLifetime {
    struct Receipt: Decodable {
        let outcome: String
        let renderer_pid: Int32
        let renderer_returncode: Int32?
        let renderer_reaped: Bool
        let guardian_reaped: Bool
        let owned_group_absent: Bool
        let cleanup_status: String
        let timeout_seconds: Double
        let wall_seconds: Double
    }
    struct Result { let watchdogStatus: Int32; let receipt: Receipt }
    enum Failure: Error, CustomStringConvertible {
        case invalidConfiguration, watchdogReceiptMissing
        case watchdogReceivingTimeoutClosureUnknown(pid: Int32, exitedAfterPipeClose: Bool)
        var description: String {
            switch self {
            case .invalidConfiguration: return "SNAPSHOT_CHILD_INSTRUMENT_INVALID: invalid child watchdog configuration"
            case .watchdogReceiptMissing: return "SNAPSHOT_CHILD_INSTRUMENT_INVALID: watchdog receipt missing"
            case .watchdogReceivingTimeoutClosureUnknown(let pid, let exited):
                return "SNAPSHOT_CHILD_CLEANUP_UNKNOWN: watchdog receiving timeout; pid=\(pid) exited_after_lifetime_pipe_close=\(exited); renderer reaping not attested"
            }
        }
    }

    static func run(executable: URL, environment: [String: String],
                    repository: URL, receiptURL: URL, timeout: TimeInterval = 600,
                    watchdogURL: URL? = nil, receivingTimeout: TimeInterval? = nil,
                    cleanupReceivingTimeout: TimeInterval = 10) throws -> Result {
        let receivingBudget = receivingTimeout ?? timeout + 20
        guard (0.05...1800).contains(timeout), receivingBudget > 0, receivingBudget <= timeout + 20,
              cleanupReceivingTimeout > 0, cleanupReceivingTimeout <= 10 else { throw Failure.invalidConfiguration }
        let watchdog = watchdogURL ?? repository.appendingPathComponent("scripts/native-qualification/snapshot-child.py")
        guard FileManager.default.fileExists(atPath: watchdog.path) else { throw Failure.invalidConfiguration }
        let lifetime = Pipe()
        defer { try? lifetime.fileHandleForWriting.close(); try? lifetime.fileHandleForReading.close() }
        guard fcntl(lifetime.fileHandleForWriting.fileDescriptor, F_SETFD, FD_CLOEXEC) != -1,
              fcntl(lifetime.fileHandleForReading.fileDescriptor, F_SETFD, FD_CLOEXEC) != -1 else {
            throw Failure.invalidConfiguration
        }
        let process = Process()
        let finished = DispatchSemaphore(value: 0)
        process.terminationHandler = { _ in finished.signal() }
        process.executableURL = URL(fileURLWithPath: "/usr/bin/python3")
        process.arguments = ["-I", watchdog.path, "--timeout", String(timeout), "--receipt", receiptURL.path,
                             "--", executable.path]
        process.environment = environment
        process.standardInput = lifetime.fileHandleForReading
        process.standardOutput = FileHandle.nullDevice
        // Keep the watchdog's named failure visible in the native test log.
        process.standardError = FileHandle.standardError
        try process.run()
        try lifetime.fileHandleForReading.close()
        if finished.wait(timeout: .now() + receivingBudget) == .timedOut {
            // Retire demand through the owned lifetime pipe. Never send a raw
            // signal to a PID/PGID whose ownership this receiving side lacks.
            try? lifetime.fileHandleForWriting.close()
            let exited = finished.wait(timeout: .now() + cleanupReceivingTimeout) == .success
            throw Failure.watchdogReceivingTimeoutClosureUnknown(pid: process.processIdentifier, exitedAfterPipeClose: exited)
        }
        guard let bytes = try? Data(contentsOf: receiptURL),
              let receipt = try? JSONDecoder().decode(Receipt.self, from: bytes) else {
            throw Failure.watchdogReceiptMissing
        }
        return Result(watchdogStatus: process.terminationStatus, receipt: receipt)
    }
}
