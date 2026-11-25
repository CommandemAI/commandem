import Foundation

/// Live-reader census, so a starved Swift pool can name its likely cause.
enum PipeReaderCensus {
    private static let lock = NSLock()
    nonisolated(unsafe) private static var counts: [String: Int] = [:]
    static func enter(_ kind: String) { lock.withLock { counts[kind, default: 0] += 1 } }
    static func leave(_ kind: String) { lock.withLock { counts[kind, default: 1] -= 1 } }
    static func count(_ kind: String) -> Int { lock.withLock { max(counts[kind] ?? 0, 0) } }

    /// One line naming the cause, written by the render watchdog when the
    /// Swift cooperative pool ("task") does not answer its probe.
    static func poolStarvedLine() -> String {
        "POOL-STARVED task=timed-out chat_readers=\(count("chat")) stream_readers=\(count("stream")) log_readers=\(count("log")) shell_readers=\(count("shell")) cores=\(ProcessInfo.processInfo.activeProcessorCount)"
    }
}

/// A long-lived blocking pipe reader on a thread of its own.
///
/// Why not `Task.detached`: a blocking read(2) parks one thread of the Swift
/// cooperative pool (about one per core) for as long as the pipe is open, and
/// the app holds one per live chat. Once the pool is full, a reader whose read
/// returned cannot resume after its `await`, so it stops draining; the Go
/// proxy's stdout fills and its writer blocks, and the chat shows nothing new
/// until relaunch (owner report 2026-11-25; render_storms.log showed the
/// `task`, utility and background probes timed out for the whole run).
///
/// The reader never touches the pool. It reads 64 KB chunks, splits lines with
/// a cursor off-main, and hands each chunk's lines to main with
/// `DispatchQueue.main.async`, waiting on a semaphore so a slow main still
/// back-pressures the read (a 270 MB replay must not queue unboundedly).
final class PipeReaderThread: @unchecked Sendable {
    typealias MainWork = @MainActor () -> Void

    private let lock = NSLock()
    private var cancelled = false
    private let fd: Int32
    private let kind: String
    private let name: String
    private let seed: Data
    /// Retained for the reader's life so the descriptor cannot close under it.
    private let keepAlive: AnyObject?
    private let willRead: (@Sendable () -> Void)?
    private let didRead: (@Sendable (Int) -> Void)?
    private let firstByte: MainWork?
    private let lines: (@Sendable ([Data]) -> MainWork)
    private let ended: (@Sendable () -> MainWork)

    /// - lines: called on the reader thread with a chunk's lines; returns the
    ///   work to run on the main actor.
    /// - ended: called on the reader thread at EOF, close or error (after the
    ///   loop); returns the final main-actor work.
    init(fd: Int32, kind: String, name: String, seed: Data = Data(), keepAlive: AnyObject? = nil,
         willRead: (@Sendable () -> Void)? = nil,
         didRead: (@Sendable (Int) -> Void)? = nil,
         firstByte: MainWork? = nil,
         lines: @escaping @Sendable ([Data]) -> MainWork,
         ended: @escaping @Sendable () -> MainWork) {
        self.fd = fd; self.kind = kind; self.name = name; self.seed = seed; self.keepAlive = keepAlive
        self.willRead = willRead; self.didRead = didRead;
        self.firstByte = firstByte; self.lines = lines; self.ended = ended
        PipeReaderCensus.enter(kind)
        let thread = Thread { [self] in
            run()
            _ = keepAlive
            PipeReaderCensus.leave(kind)
        }
        thread.name = name
        thread.qualityOfService = .userInitiated
        thread.start()
    }

    func cancel() { lock.withLock { cancelled = true } }
    private var isCancelled: Bool { lock.withLock { cancelled } }

    /// Run on main and wait until it ran: ordering plus back-pressure, with
    /// no pool thread involved on either side.
    private func hop(_ work: @escaping MainWork) {
        let done = DispatchSemaphore(value: 0)
        DispatchQueue.main.async {
            MainActor.assumeIsolated { work() }
            done.signal()
        }
        done.wait()
    }

    private func run() {
        var buffer = seed
        var sawFirstByte = false
        var bytes = [UInt8](repeating: 0, count: 64 * 1024)
        while !isCancelled {
            willRead?()
            // POSIX read, not FileHandle.availableData (raises an Objective-C
            // exception when stop() closes the descriptor mid-read) and not
            // read(upToCount:) (waits for the full count on a pipe). It
            // returns as soon as bytes arrive and reports a concurrent close
            // as EBADF.
            let count = bytes.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress, $0.count) }
            if count < 0 && errno == EINTR { continue }
            if count <= 0 { break }
            didRead?(Int(count))
            if !sawFirstByte {
                sawFirstByte = true
                if let firstByte { hop(firstByte) }
            }
            buffer.append(contentsOf: bytes[0..<count])
            // Cursor split, one compaction per chunk (linear on huge replays).
            var cursor = buffer.startIndex
            var batch: [Data] = []
            while let nl = buffer[cursor...].firstIndex(of: 0x0A) {
                let line = Data(buffer[cursor..<nl])
                cursor = buffer.index(after: nl)
                if !line.isEmpty { batch.append(line) }
            }
            if !batch.isEmpty { hop(lines(batch)) }
            if cursor > buffer.startIndex { buffer = Data(buffer[cursor...]) }
        }
        hop(ended())
    }
}
