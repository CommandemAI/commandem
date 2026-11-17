import Foundation

/// Observation only. No payload, stderr text, executable, path, provider or
/// project identity enters this record; no per-line Observable writes occur.
struct StreamAttemptProgress: Sendable, Equatable {
    let requesterID: String
    let attemptID: String
    var stdoutBytes: Int64 = 0
    var discardedStdoutBytes: Int64 = 0
    var stderrBytes: Int64 = 0
    var parsedLines: Int64 = 0
    var processedLines: Int64 = 0
    var decodedSnapshots: Int64 = 0
    var elapsedMS: Int64 = 0
    var lastByteAgeMS: Int64?
    var lastProcessedAgeMS: Int64?
    var stdoutEOF = false
    var stderrEOF = false
    var stdoutReaderReturned = false
    var stderrReaderReturned = false
    var readTaskAwaitFinished = false
    var processID: Int32?
    var processExited = false
    var exitCode: Int32?
    var signalled = false
    var stopRequested = false
    var watchdogTermRequested = false
    var runOnceFinished = false
    var requesterReturned = false
}

final class StreamAttemptDiagnostics: @unchecked Sendable {
    typealias Sink = @Sendable (String) -> Void
    enum Event: String, Hashable, Sendable {
        case attemptStarted, binaryMissing, spawnFailed, spawned, processExited
        case stopRequested, watchdogTermRequested, stdoutEOF, stderrEOF
        case stdoutReaderReturned, stderrReaderReturned, readTaskAwaitFinished
        case runOnceFinished, reconnectScheduled, requesterReturned
        case termRequested, termRefused, termSignalFailed, killRequested, killRefused, killSignalFailed
        case readerFailed, readerDeadline, exitDeadline, watchdogDeferred, stdoutBufferDiscarded
    }
    enum Reason: String, Sendable {
        case none, binaryUnavailable, launchFailed, explicitStop, silence
        case exited, signalled, spoke, noOutput
        case ownershipUnavailable, signalFailed, readFailed, exitPending, mainBackpressure
        case leaderExitedReaderPending, readerRetirement, unterminatedLine
    }
    private static let queue = DispatchQueue(label: "commandem.stream-diagnostics", qos: .utility)
    private let lock = NSLock()
    private let started = DispatchTime.now().uptimeNanoseconds
    private var lastByte: UInt64?
    private var lastProcessed: UInt64?
    private var events: Set<Event> = []
    private var progress: StreamAttemptProgress
    private let sink: Sink

    init(requesterID: UUID, sink: @escaping Sink) {
        self.sink = sink
        progress = StreamAttemptProgress(requesterID: requesterID.uuidString.lowercased(),
                                         attemptID: UUID().uuidString.lowercased())
    }

    private func adding(_ count: Int, to current: Int64) -> Int64 {
        let increment = Int64(max(0, count))
        return current > Int64.max - increment ? Int64.max : current + increment
    }

    func stdoutChunk(_ bytes: Int) {
        lock.lock(); defer { lock.unlock() }
        progress.stdoutBytes = adding(bytes, to: progress.stdoutBytes)
        lastByte = DispatchTime.now().uptimeNanoseconds
    }
    func discardedStdout(_ bytes: Int) {
        lock.lock(); defer { lock.unlock() }
        progress.discardedStdoutBytes = adding(bytes, to: progress.discardedStdoutBytes)
    }
    func stderrChunk(_ bytes: Int) {
        lock.lock(); defer { lock.unlock() }
        progress.stderrBytes = adding(bytes, to: progress.stderrBytes)
    }
    func parsedLine() {
        lock.lock(); defer { lock.unlock() }
        progress.parsedLines = adding(1, to: progress.parsedLines)
    }
    func processedLine() {
        lock.lock(); defer { lock.unlock() }
        progress.processedLines = adding(1, to: progress.processedLines)
        lastProcessed = DispatchTime.now().uptimeNanoseconds
    }
    func decodedSnapshot() {
        lock.lock(); defer { lock.unlock() }
        progress.decodedSnapshots = adding(1, to: progress.decodedSnapshots)
    }

    private func sampledLocked() -> StreamAttemptProgress {
        let now = DispatchTime.now().uptimeNanoseconds
        var value = progress
        value.elapsedMS = Int64((now - started) / 1_000_000)
        value.lastByteAgeMS = lastByte.map { Int64((now - $0) / 1_000_000) }
        value.lastProcessedAgeMS = lastProcessed.map { Int64((now - $0) / 1_000_000) }
        return value
    }

    func snapshot() -> StreamAttemptProgress {
        lock.lock(); defer { lock.unlock() }; return sampledLocked()
    }

    func record(_ event: Event, reason: Reason = .none, code: Int32? = nil, retryMS: Int64? = nil, processID: Int32? = nil) {
        lock.lock()
        guard events.count < 32, events.insert(event).inserted else { lock.unlock(); return }
        switch event {
        case .stdoutEOF: progress.stdoutEOF = true
        case .stderrEOF: progress.stderrEOF = true
        case .stdoutReaderReturned: progress.stdoutReaderReturned = true
        case .stderrReaderReturned: progress.stderrReaderReturned = true
        case .readTaskAwaitFinished: progress.readTaskAwaitFinished = true
        case .spawned:
            if let processID, processID > 0, progress.processID == nil { progress.processID = processID }
        case .processExited:
            progress.processExited = true; progress.exitCode = code
            progress.signalled = reason == .signalled
        case .stopRequested: progress.stopRequested = true
        case .watchdogTermRequested: progress.watchdogTermRequested = true
        case .runOnceFinished: progress.runOnceFinished = true
        case .requesterReturned: progress.requesterReturned = true
        default: break
        }
        let sequence = events.count
        let sample = sampledLocked()
        lock.unlock()
        let line = "STREAM-ATTEMPT requester=\(sample.requesterID) attempt=\(sample.attemptID) pid=\(sample.processID.map(String.init) ?? "unknown") seq=\(sequence) event=\(event.rawValue) reason=\(reason.rawValue) code=\(code.map(String.init) ?? "unknown") retry_ms=\(retryMS.map(String.init) ?? "unknown") elapsed_ms=\(sample.elapsedMS) stdout_bytes=\(sample.stdoutBytes) discarded_stdout_bytes=\(sample.discardedStdoutBytes) stderr_bytes=\(sample.stderrBytes) parsed_lines=\(sample.parsedLines) processed_lines=\(sample.processedLines) snapshots=\(sample.decodedSnapshots) byte_age_ms=\(sample.lastByteAgeMS.map(String.init) ?? "unknown") processed_age_ms=\(sample.lastProcessedAgeMS.map(String.init) ?? "unknown")"
        guard line.utf8.count <= 1024 else { return }
        Self.queue.async { [sink] in sink(line) }
    }
}
