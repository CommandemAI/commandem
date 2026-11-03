import Darwin
import Foundation

/// A private receiving-process boundary for the additive news CLI. Its lease
/// outlives publication cancellation: release means direct-child termination
/// and actual receiver descriptor closure, not just a watchdog firing.
enum ProjectNewsTransport {
    static let stdoutLimit = 1024 * 1024 + 1 // compact body plus trailing newline
    static let stderrLimit = 16 * 1024
    static let timeout: TimeInterval = 10

    enum Failure: String, Sendable {
        case invalidRequest, launch, busy, cancelled, deadline
        case stdoutLimit, stderrLimit, read
    }

    struct Result: Sendable {
        let output: Data
        let exitCode: Int32?
        let failure: Failure?
        let launched: Bool
        let childTerminated: Bool
        let descriptorsClosed: Bool

        var closed: Bool { (!launched || childTerminated) && descriptorsClosed }
        var ok: Bool { closed && failure == nil && exitCode == 0 }

        static func refused(_ failure: Failure) -> Result {
            Result(output: Data(), exitCode: nil, failure: failure,
                   launched: false, childTerminated: false, descriptorsClosed: true)
        }
    }

    /// A second reader cannot evade the app's bound by replacing a cancelled
    /// Task. Tests inject a separate pool; production always shares this one.
    final class Admission: @unchecked Sendable {
        static let shared = Admission()
        private let lock = NSLock()
        private var leases = Set<UUID>()

        func acquire() -> UUID? {
            lock.lock(); defer { lock.unlock() }
            guard leases.count < 2 else { return nil }
            let id = UUID(); leases.insert(id)
            return id
        }

        func release(_ id: UUID) {
            lock.lock(); defer { lock.unlock() }
            leases.remove(id)
        }

        var activeCount: Int {
            lock.lock(); defer { lock.unlock() }
            return leases.count
        }
    }

    struct Configuration: @unchecked Sendable {
        var duration: TimeInterval = ProjectNewsTransport.timeout
        var stdoutCap = ProjectNewsTransport.stdoutLimit
        var stderrCap = ProjectNewsTransport.stderrLimit
        var admission: Admission = .shared
        // These seams are private implementation dependencies, never argv,
        // preferences or environment switches. The receiving-process tests use
        // them to hold actual cleanup and to independently join fixture children.
        var didLaunch: (@Sendable (Process) -> Void)?
        var didPreparePipes: (@Sendable (FileHandle, FileHandle) -> Void)?
        var didObserveBytes: (@Sendable (_ stdout: Bool, _ count: Int) -> Void)?
        var didCloseReader: (@Sendable (_ descriptor: Int32) -> Void)?
        var didObserveCancellation: (@Sendable () -> Void)?
        var finishGate: (@Sendable (@escaping @Sendable () -> Void) -> Void)?
        var cleanupUnresolved: (@Sendable () -> Void)?
        var terminate: @Sendable (Process) -> Bool = { process in
            guard process.isRunning else { return true }
            return Darwin.kill(process.processIdentifier, SIGKILL) == 0 || errno == ESRCH
        }
    }

    static func read(executable: String, project: String, limit: Int = 5) async -> Result {
        await read(executable: executable, project: project, limit: limit, configuration: Configuration())
    }

    static func read(executable: String, project: String, limit: Int = 5,
                     configuration: Configuration) async -> Result {
        guard executable.hasPrefix("/"), !executable.contains("\0"),
              !project.isEmpty, !project.contains("\0"), (1...50).contains(limit),
              configuration.duration.isFinite, configuration.duration > 0,
              (1...stdoutLimit).contains(configuration.stdoutCap),
              (1...stderrLimit).contains(configuration.stderrCap) else {
            return .refused(.invalidRequest)
        }
        guard !Task.isCancelled else { return .refused(.cancelled) }
        guard let lease = configuration.admission.acquire() else { return .refused(.busy) }
        let operation = Capture(executable: executable,
            arguments: ["activity", project, "--news-json", "--limit", String(limit)],
            configuration: configuration, lease: lease)
        return await withTaskCancellationHandler {
            await withCheckedContinuation { operation.start($0) }
        } onCancel: {
            operation.cancel()
        }
    }

    /// Dashboard-only additive read. The caller supplies one exact project,
    /// never arbitrary argv; News keeps its existing validation and arguments.
    /// This shares the real receiving admission, caps, deadline and descriptor
    /// closure with News instead of treating Task cancellation as child exit.
    static func readProjectDashboard(executable: String, project: String) async -> Result {
        await readProjectDashboard(executable: executable, project: project,
                                   configuration: Configuration())
    }

    static func readProjectDashboard(executable: String, project: String,
                                     configuration: Configuration) async -> Result {
        guard executable.hasPrefix("/"), !executable.contains("\0"),
              !project.isEmpty, !project.contains("\0"),
              configuration.duration.isFinite, configuration.duration > 0,
              (1...stdoutLimit).contains(configuration.stdoutCap),
              (1...stderrLimit).contains(configuration.stderrCap) else {
            return .refused(.invalidRequest)
        }
        guard !Task.isCancelled else { return .refused(.cancelled) }
        guard let lease = configuration.admission.acquire() else { return .refused(.busy) }
        let operation = Capture(executable: executable,
            arguments: ["projects", "dashboard", project, "--json"],
            configuration: configuration, lease: lease)
        return await withTaskCancellationHandler {
            await withCheckedContinuation { operation.start($0) }
        } onCancel: {
            operation.cancel()
        }
    }

    private final class Capture: @unchecked Sendable {
        let queue = DispatchQueue(label: "commandem.project-news.capture")
        let executable: String
        let arguments: [String]
        let configuration: Configuration
        let lease: UUID
        let process = Process()
        let stdout = Pipe()
        let stderr = Pipe()
        var continuation: CheckedContinuation<Result, Never>?
        var outputSource: DispatchSourceRead?
        var diagnosticSource: DispatchSourceRead?
        var deadline: DispatchWorkItem?
        var output = Data()
        var diagnosticCount = 0
        var failure: Failure?
        var launched = false
        var childTerminated = false
        var cancelled = false
        var outputEOF = false
        var diagnosticEOF = false
        var outputClosed = false
        var diagnosticClosed = false
        var outputClosing = false
        var diagnosticClosing = false
        var gateStarted = false
        var gatePassed = false

        init(executable: String, arguments: [String], configuration: Configuration, lease: UUID) {
            self.executable = executable; self.arguments = arguments
            self.configuration = configuration; self.lease = lease
        }

        func start(_ continuation: CheckedContinuation<Result, Never>) {
            queue.async {
                self.continuation = continuation
                if self.cancelled {
                    self.failure = .cancelled
                    self.closeWriters(); self.closeReaders(); self.finish()
                    return
                }
                self.process.executableURL = URL(fileURLWithPath: self.executable)
                self.process.arguments = self.arguments
                self.process.standardInput = FileHandle.nullDevice
                self.process.standardOutput = self.stdout
                self.process.standardError = self.stderr
                self.configuration.didPreparePipes?(self.stdout.fileHandleForWriting, self.stderr.fileHandleForWriting)
                self.process.terminationHandler = { [self] _ in
                    queue.async {
                        self.childTerminated = true
                        self.finish()
                    }
                }
                do {
                    try self.process.run()
                    self.launched = true
                    self.closeWriters()
                    self.configuration.didLaunch?(self.process)
                    self.installReader(output: true)
                    self.installReader(output: false)
                    if self.failure != nil { return }
                    let watchdog = DispatchWorkItem { [self] in self.fail(.deadline) }
                    self.deadline = watchdog
                    self.queue.asyncAfter(deadline: .now() + self.configuration.duration, execute: watchdog)
                } catch {
                    self.failure = .launch
                    self.process.terminationHandler = nil
                    self.closeWriters(); self.closeReaders(); self.finish()
                }
            }
        }

        func cancel() {
            queue.async {
                self.cancelled = true
                if self.continuation != nil {
                    self.fail(.cancelled)
                    self.configuration.didObserveCancellation?()
                }
            }
        }

        func closeWriters() {
            try? stdout.fileHandleForWriting.close()
            try? stderr.fileHandleForWriting.close()
        }

        func installReader(output isOutput: Bool) {
            if failure != nil { closeReader(output: isOutput); return }
            let handle = isOutput ? stdout.fileHandleForReading : stderr.fileHandleForReading
            let descriptor = handle.fileDescriptor
            guard fcntl(descriptor, F_SETFL, fcntl(descriptor, F_GETFL) | O_NONBLOCK) != -1 else {
                fail(.read); return
            }
            let source = DispatchSource.makeReadSource(fileDescriptor: descriptor, queue: queue)
            source.setEventHandler { [self] in drain(descriptor: descriptor, output: isOutput) }
            source.setCancelHandler { [self] in
                let closed = close(handle)
                if isOutput { outputClosed = closed } else { diagnosticClosed = closed }
                finish()
            }
            if isOutput { outputSource = source } else { diagnosticSource = source }
            source.resume()
        }

        func drain(descriptor: Int32, output isOutput: Bool) {
            while continuation != nil && failure == nil {
                let used = isOutput ? output.count : diagnosticCount
                let cap = isOutput ? configuration.stdoutCap : configuration.stderrCap
                var buffer = [UInt8](repeating: 0, count: min(16 * 1024, cap - used + 1))
                let count = Darwin.read(descriptor, &buffer, buffer.count)
                if count == 0 {
                    if isOutput { outputEOF = true } else { diagnosticEOF = true }
                    closeReader(output: isOutput); finish(); return
                }
                if count < 0 {
                    if errno == EINTR { continue }
                    if errno == EAGAIN || errno == EWOULDBLOCK { return }
                    fail(.read); return
                }
                configuration.didObserveBytes?(isOutput, count)
                guard count <= cap - used else {
                    fail(isOutput ? .stdoutLimit : .stderrLimit); return
                }
                if isOutput { output.append(contentsOf: buffer.prefix(count)) }
                else { diagnosticCount += count } // no diagnostic bytes retained
            }
        }

        func closeReader(output isOutput: Bool) {
            if isOutput {
                guard !outputClosing else { return }
                outputClosing = true
                if let outputSource { outputSource.cancel() }
                else { outputClosed = close(stdout.fileHandleForReading) }
            } else {
                guard !diagnosticClosing else { return }
                diagnosticClosing = true
                if let diagnosticSource { diagnosticSource.cancel() }
                else { diagnosticClosed = close(stderr.fileHandleForReading) }
            }
        }

        func close(_ handle: FileHandle) -> Bool {
            let descriptor = handle.fileDescriptor
            do { try handle.close() }
            catch {
                // Close errors are unresolved unless the receiver is actually
                // gone. Do not release a lease based on a requested close.
                errno = 0
                guard fcntl(descriptor, F_GETFD) == -1 && errno == EBADF else {
                    if failure == nil { failure = .read }
                    configuration.cleanupUnresolved?()
                    return false
                }
            }
            configuration.didCloseReader?(descriptor)
            return true
        }

        func closeReaders() { closeReader(output: true); closeReader(output: false) }

        func fail(_ reason: Failure) {
            guard continuation != nil else { return }
            if failure == nil { failure = reason }
            output.removeAll(keepingCapacity: false)
            closeReaders()
            if launched && !childTerminated && process.isRunning,
               !configuration.terminate(process) {
                // No timeout-return fiction: this operation and its lease stay
                // owned until the actual termination callback arrives.
                configuration.cleanupUnresolved?()
            }
            finish()
        }

        func finish() {
            guard continuation != nil, (!launched || childTerminated),
                  outputClosed, diagnosticClosed else { return }
            if !gatePassed, let gate = configuration.finishGate {
                guard !gateStarted else { return }
                gateStarted = true
                gate { [self] in queue.async { self.gatePassed = true; self.finish() } }
                return
            }
            guard let continuation else { return }
            self.continuation = nil
            deadline?.cancel(); deadline = nil
            process.terminationHandler = nil
            let status: Int32? = launched ? process.terminationStatus : nil
            // Both EOFs are required for ordinary success/nonzero evidence.
            let captureFailure = failure ?? (launched && (!outputEOF || !diagnosticEOF) ? .read : nil)
            let result = Result(output: captureFailure == nil ? output : Data(),
                exitCode: status, failure: captureFailure, launched: launched,
                childTerminated: childTerminated, descriptorsClosed: true)
            output.removeAll(keepingCapacity: false)
            outputSource = nil; diagnosticSource = nil
            configuration.admission.release(lease)
            continuation.resume(returning: result)
        }
    }
}
