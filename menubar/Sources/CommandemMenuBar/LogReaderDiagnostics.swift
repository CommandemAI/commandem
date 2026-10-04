import Foundation

// Optional process-memory instrumentation only. No log text, project, path,
// PID, argv or raw error enters this record. It adds no actor hops or publishing.
struct LogReaderProgress: Sendable, Equatable {
    var generation: UInt64 = 0
    var stage = "idle"
    var chunks: UInt64 = 0
    var bytes: UInt64 = 0
    var parsedLines: UInt64 = 0
    var deliveredLines: UInt64 = 0
    var elapsedMilliseconds: Int64 = 0
    var stopped = false
}

final class LogReaderDiagnostics: @unchecked Sendable {
    enum Stage: String { case idle, spawning, reading, parsing, delivery, ended, spawnFailed }

    private let lock = NSLock()
    private var progress: LogReaderProgress
    private let started = DispatchTime.now().uptimeNanoseconds
    private var ended: UInt64?

    init(generation: UInt64) {
        progress = LogReaderProgress(generation: generation)
    }

    func stage(_ stage: Stage) {
        lock.lock()
        defer { lock.unlock() }
        progress.stage = stage.rawValue
        if stage == .ended || stage == .spawnFailed {
            ended = DispatchTime.now().uptimeNanoseconds
        }
    }

    func chunk(bytes: Int) {
        lock.lock()
        defer { lock.unlock() }
        progress.chunks &+= 1
        progress.bytes &+= UInt64(max(0, bytes))
        progress.stage = Stage.parsing.rawValue
    }

    func parsed() {
        lock.lock()
        defer { lock.unlock() }
        progress.parsedLines &+= 1
        progress.stage = Stage.delivery.rawValue
    }

    func delivered() {
        lock.lock()
        defer { lock.unlock() }
        progress.deliveredLines &+= 1
        progress.stage = Stage.parsing.rawValue
    }

    func stop() {
        lock.lock()
        defer { lock.unlock() }
        progress.stopped = true
    }

    func snapshot() -> LogReaderProgress {
        lock.lock()
        defer { lock.unlock() }
        var result = progress
        result.elapsedMilliseconds = Int64(((ended ?? DispatchTime.now().uptimeNanoseconds) - started) / 1_000_000)
        return result
    }
}
