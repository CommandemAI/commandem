import Darwin
import Foundation

/// One immutable launch binding. Reader descriptors are exclusively owned by
/// their drain task, and every drain runs off main. A stop is not an exit.
final class StreamAttemptTransport: @unchecked Sendable {
    private final class Descriptor: @unchecked Sendable {
        private let lock = NSLock()
        private var descriptor: Int32?
        init(_ handle: FileHandle) throws {
            let fd = fcntl(handle.fileDescriptor, F_DUPFD_CLOEXEC, 0)
            guard fd >= 0 else { throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno)) }
            let flags = fcntl(fd, F_GETFL)
            guard flags >= 0, fcntl(fd, F_SETFL, flags | O_NONBLOCK) == 0 else {
                let code = errno; Darwin.close(fd)
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(code))
            }
            descriptor = fd
        }
        func take() -> Int32? { lock.lock(); defer { lock.unlock() }; let fd = descriptor; descriptor = nil; return fd }
        func closeUnstarted() { if let fd = take() { Darwin.close(fd) } }
        deinit { closeUnstarted() }
    }
    private let lock = NSLock()
    private let stdout: Descriptor
    private let stderr: Descriptor
    private let diagnostics: StreamAttemptDiagnostics
    private let ownerPID = getpid()
    private let ownerUID = geteuid()
    private var bound = false
    private var child: RelaunchProcessCensus.SignalIdentity?
    private var exited = false
    private var stopping = false
    private var abandonReads = false
    private var deliveringLine = false
    private var readerRetirementScheduled = false
    private var stdoutFinished = false
    private var stderrFinished = false
    private var exitWaiters: [UUID: CheckedContinuation<Bool, Never>] = [:]

    init(stdout: FileHandle, stderr: FileHandle, diagnostics: StreamAttemptDiagnostics) throws {
        self.stdout = try Descriptor(stdout)
        self.stderr = try Descriptor(stderr)
        self.diagnostics = diagnostics
    }
    func bind(pid: Int32) {
        lock.lock()
        guard !bound else { lock.unlock(); return }
        bound = true
        guard !exited else { lock.unlock(); return }
        lock.unlock()
        let identity = RelaunchProcessCensus.signalIdentity(pid)
        lock.lock(); defer { lock.unlock() }
        guard !exited, let identity, identity.process.ppid == ownerPID,
              identity.matches(identity, expectedUID: ownerUID) else { return }
        child = identity
    }
    var isStopping: Bool { lock.lock(); defer { lock.unlock() }; return stopping }
    var isDeliveringLine: Bool { lock.lock(); defer { lock.unlock() }; return deliveringLine }
    private func beginLineDelivery() { lock.lock(); deliveringLine = true; lock.unlock() }
    private func endLineDelivery() { lock.lock(); deliveringLine = false; lock.unlock() }
    func withLineDelivery(_ body: () async -> Bool) async -> Bool {
        beginLineDelivery()
        defer { endLineDelivery() }
        return await body()
    }
    private var hasExited: Bool { lock.lock(); defer { lock.unlock() }; return exited }
    var readsAbandoned: Bool { lock.lock(); defer { lock.unlock() }; return abandonReads }
    func observeExit() {
        lock.lock(); exited = true; let waiters = Array(exitWaiters.values); exitWaiters.removeAll(); lock.unlock()
        waiters.forEach { $0.resume(returning: true) }
        retireReadersAfterGrace()
    }
    /// Reader retirement and a signal request do not prove child exit.
    /// Bound the callback wait so an unresolved original cannot hold reconnect forever.
    @discardableResult
    func waitForExit(timeout: TimeInterval = 3) async -> Bool {
        await withCheckedContinuation { continuation in
            let id = UUID()
            lock.lock()
            if exited { lock.unlock(); continuation.resume(returning: true); return }
            exitWaiters[id] = continuation
            lock.unlock()
            DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + max(0, timeout)) { [self] in
                lock.lock()
                guard let waiting = exitWaiters.removeValue(forKey: id) else { lock.unlock(); return }
                let observed = exited
                lock.unlock()
                if !observed { diagnostics.record(.exitDeadline, reason: .exitPending) }
                waiting.resume(returning: observed)
            }
        }
    }
    func closeUnstarted() { stdout.closeUnstarted(); stderr.closeUnstarted() }

    /// Signal only the positively identified original child. A failed or
    /// refused signal is persisted and leaves actual exit unresolved.
    private func signalChild(_ number: Int32, requested: StreamAttemptDiagnostics.Event,
                             refused: StreamAttemptDiagnostics.Event, failed: StreamAttemptDiagnostics.Event) {
        lock.lock(); let original = child; let alreadyExited = exited; lock.unlock()
        guard !alreadyExited else { return }
        guard let original, original.process.ppid == ownerPID,
              let current = RelaunchProcessCensus.signalIdentity(original.process.pid),
              current.process.ppid == ownerPID,
              original.matches(current, expectedUID: ownerUID) else {
            diagnostics.record(refused, reason: .ownershipUnavailable); return
        }
        if Darwin.kill(original.process.pid, number) == 0 { diagnostics.record(requested) }
        else { diagnostics.record(failed, reason: .signalFailed, code: errno) }
    }
    func requestStop() {
        lock.lock()
        guard !stopping else { lock.unlock(); return }
        stopping = true
        lock.unlock()
        signalChild(SIGTERM, requested: .termRequested, refused: .termRefused, failed: .termSignalFailed)
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 2) { [self] in
            signalChild(SIGKILL, requested: .killRequested, refused: .killRefused, failed: .killSignalFailed)
        }
        retireReadersAfterGrace()
    }
    /// Retirement is independent of exit. An inherited writer can stay busy
    /// forever after the leader exits, never reaching EAGAIN/poll timeout.
    private func retireReadersAfterGrace() {
        lock.lock()
        guard !readerRetirementScheduled else { lock.unlock(); return }
        readerRetirementScheduled = true
        lock.unlock()
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 3) { [self] in
            lock.lock()
            let unresolved = !stdoutFinished || !stderrFinished
            abandonReads = true
            let leaderExited = exited
            lock.unlock()
            if unresolved {
                diagnostics.record(.readerDeadline, reason: leaderExited ? .leaderExitedReaderPending : .exitPending)
            }
        }
    }
    private func readerFinished(stderr: Bool) {
        lock.lock()
        if stderr { stderrFinished = true } else { stdoutFinished = true }
        lock.unlock()
    }
    func drainStdout(_ chunk: (Data) async -> Void) async { await drain(stdout, stderr: false, chunk: chunk) }
    func drainStderr(_ chunk: (Data) -> Void) async { await drain(stderr, stderr: true) { chunk($0) } }
    /// Test seam. True in production. A test that must prove the bounded
    /// retirement (the grace) sets it false, so an inherited pipe that is empty
    /// at some poll no longer lets the reader leave early; only the grace can
    /// then end it. Read once per idle poll on the reader's own thread.
    nonisolated(unsafe) static var retiresOnQuietPipeAfterExit = true

    private func drain(_ owned: Descriptor, stderr: Bool, chunk: (Data) async -> Void) async {
        guard let fd = owned.take() else { return }
        PipeReaderCensus.enter("stream")
        defer { PipeReaderCensus.leave("stream"); Darwin.close(fd); readerFinished(stderr: stderr) }
        var bytes = [UInt8](repeating: 0, count: 16_384)
        // Idle waits are `Task.sleep`, never a blocking poll: a poll(100ms)
        // loop holds one Swift pool thread for the whole life of the stream,
        // and a full pool strands every chat reader's resumption (2026-11-25).
        var blockingWait = false
        while !readsAbandoned {
            var descriptor = pollfd(fd: fd, events: Int16(POLLIN | POLLHUP | POLLERR), revents: 0)
            let ready = Darwin.poll(&descriptor, 1, blockingWait ? 100 : 0)
            blockingWait = false
            if ready < 0 {
                if errno == EINTR { continue }
                diagnostics.record(.readerFailed, reason: .readFailed, code: errno); requestStop(); return
            }
            if ready == 0 {
                // A leader may have exited while a descendant retains stdout.
                // Closing our own read descriptor is not an observed pipe EOF.
                if hasExited, Self.retiresOnQuietPipeAfterExit { return }
                // A cancelled task's sleep throws at once; fall back to one
                // bounded blocking poll rather than spin.
                do { try await Task.sleep(nanoseconds: 50_000_000) } catch { blockingWait = true }
                continue
            }
            let count = bytes.withUnsafeMutableBytes { Darwin.read(fd, $0.baseAddress, $0.count) }
            if count > 0 {
                if stderr { diagnostics.stderrChunk(count) } else { diagnostics.stdoutChunk(count) }
                await chunk(Data(bytes.prefix(count))); continue
            }
            if count == 0 { diagnostics.record(stderr ? .stderrEOF : .stdoutEOF); return }
            if errno == EINTR { continue }
            if errno == EAGAIN || errno == EWOULDBLOCK {
                if hasExited, Self.retiresOnQuietPipeAfterExit { return }
                continue
            }
            diagnostics.record(.readerFailed, reason: .readFailed, code: errno); requestStop(); return
        }
    }
}
