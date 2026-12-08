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
    struct Result {
        let watchdogStatus: Int32
        let receipt: Receipt
        /// The last lines the renderer wrote to stdout or stderr, when the
        /// caller named an output file. Empty otherwise.
        var rendererOutputTail: String = ""
    }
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
                    cleanupReceivingTimeout: TimeInterval = 10, outputURL: URL? = nil) throws -> Result {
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
        var arguments = ["-I", watchdog.path, "--timeout", String(timeout), "--receipt", receiptURL.path]
        if let outputURL { arguments += ["--output", outputURL.path] }
        process.arguments = arguments + ["--", executable.path]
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
        return Result(watchdogStatus: process.terminationStatus, receipt: receipt,
                      rendererOutputTail: outputURL.map { tail(of: $0) } ?? "")
    }

    /// The developer directory a spawned `/usr/bin/python3` shim accepts, for
    /// the XCTest framework at `loadedFramework`. dyld reports the framework at
    /// its resolved path; in the Tart guest that is the Xcode share
    /// ("/Volumes/My Shared Files/xcode/..."), which the shim refuses as an
    /// Xcode installation (guest log 2026-12-08: "unable to find Xcode
    /// installation"). When the selected developer dir (`selectedLink`) is the
    /// same directory, return the selected spelling; otherwise the loaded one.
    static func developerDirectory(loadedFramework: String,
                                   selectedLink: String = "/var/db/xcode_select_link") -> String? {
        guard let marker = loadedFramework.range(of: "/Contents/Developer/") else { return nil }
        let loaded = String(loadedFramework[..<marker.lowerBound]) + "/Contents/Developer"
        guard let selected = try? FileManager.default.destinationOfSymbolicLink(atPath: selectedLink) else { return loaded }
        let same = URL(fileURLWithPath: selected).resolvingSymlinksInPath().path
            == URL(fileURLWithPath: loaded).resolvingSymlinksInPath().path
        return same ? selected : loaded
    }

    /// Up to the last 40 lines (and 8 KB) of the renderer's own output.
    static func tail(of url: URL, lines: Int = 40, bytes: Int = 8192) -> String {
        guard let handle = try? FileHandle(forReadingFrom: url) else { return "" }
        defer { try? handle.close() }
        let size = (try? handle.seekToEnd()) ?? 0
        try? handle.seek(toOffset: size > UInt64(bytes) ? size - UInt64(bytes) : 0)
        let text = String(decoding: (try? handle.readToEnd()) ?? Data(), as: UTF8.self)
        return text.split(separator: "\n", omittingEmptySubsequences: false).suffix(lines).joined(separator: "\n")
    }
}
