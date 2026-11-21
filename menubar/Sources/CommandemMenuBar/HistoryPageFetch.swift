import Darwin
import Foundation

// Bounded local source-page capture and adoption; never starts a model turn.
enum HistoryPageFetch {
    struct Input: @unchecked Sendable {
        let executable: String // absolute CLI executable, distinct from captured CLI identity
        let request: HistoryPageStore.Request
        let representation: String
        let limit: Int

        var arguments: [String] {
            var args = ["sessions", "--view", "--page", "--json", "--agent", request.scope.provider,
                        "--account", request.scope.account, "--session", request.scope.session,
                        "--limit", String(limit), "--before", request.before]
            if request.scope.workbench { args.append("--workbench") }
            args += ["--", request.scope.project]
            return args
        }
        var valid: Bool {
            let scope = request.scope
            return ["codex", "claude"].contains(scope.provider) && !scope.account.isEmpty && !scope.session.isEmpty
                && !scope.project.isEmpty && !scope.commandemIdentity.isEmpty
                && !request.before.isEmpty && request.before.utf8.count <= HistoryPageWire.cursorLimit
                && HistoryPageWire.supports(provider: scope.provider, representation: representation)
                && (1...120).contains(limit) // conversation target, independent of the raw-row cap
                && ![scope.account, scope.session, scope.project, scope.commandemIdentity, request.before]
                    .contains(where: { $0.contains("\0") })
        }
    }

    struct Fetched: @unchecked Sendable {
        let input: Input
        let capture: HistoryPageCapture.Result
        let decoded: HistoryPageWire.Outcome?
        let decodeRejected: Bool
        let originCancelled: Bool // originating read Task, not adoption consumer
    }

    static func read(_ input: Input,
                     configuration: HistoryPageCapture.Configuration = .init(),
                     decodedRow: (@Sendable (Int) -> Void)? = nil,
                     trace: @escaping @Sendable (String) -> Void = { ChatTrace.note($0) }) async -> Fetched {
        let began = ProcessInfo.processInfo.systemUptime
        let scope = input.request.scope
        let context = "project=\(String(scope.project.prefix(128)).debugDescription) provider=\(scope.provider) session=\(String(scope.session.prefix(128)).debugDescription)"
        var completion = "FAILED error=invalidRequest"
        trace("HISTORY-PAGE-LOAD " + context + " conversation_target=\(input.limit)")
        defer {
            let milliseconds = Int(max(0, ProcessInfo.processInfo.systemUptime - began) * 1000)
            trace("HISTORY-PAGE-" + completion + " " + context + " elapsed_ms=\(milliseconds)")
        }
        guard input.valid else {
            return Fetched(input: input, capture: .refused(.invalidRequest), decoded: nil, decodeRejected: false, originCancelled: Task.isCancelled)
        }
        completion = "FAILED error=capture_incomplete"
        let capture = await HistoryPageCapture.read(executable: input.executable,
            arguments: input.arguments, configuration: configuration)
        if let failure = capture.failure { completion = "FAILED error=" + failure.rawValue }
        guard capture.closed, capture.failure == nil, let exitCode = capture.exitCode,
              !Task.isCancelled else {
            return Fetched(input: input, capture: capture, decoded: nil, decodeRejected: false, originCancelled: Task.isCancelled)
        }
        // A detached task avoids inherited MainActor decoding. Its result is
        // NOT cancellation provenance: recheck the originating Task after the
        // await, retain that fact, and independently veto consumer adoption.
        let decoded = await Task.detached(priority: .utility) {
            let expected = HistoryPageWire.Expected(account: input.request.scope.account,
                session: input.request.scope.session, representation: input.representation,
                before: input.request.before, provider: input.request.scope.provider)
            do {
                let page = try HistoryPageWire.decode(capture.output, exitCode: exitCode,
                                                      expected: expected, decodedRow: decodedRow)
                return Fetched(input: input, capture: capture, decoded: page,
                               decodeRejected: false, originCancelled: false)
            } catch {
                return Fetched(input: input, capture: capture, decoded: nil,
                               decodeRejected: true, originCancelled: false)
            }
        }.value
        guard !Task.isCancelled else {
            completion = "CANCELLED"
            return Fetched(input: input, capture: capture, decoded: nil,
                           decodeRejected: false, originCancelled: true)
        }
        if decoded.decodeRejected { completion = "FAILED error=unsupported_page exit=\(exitCode)" }
        else if let outcome = decoded.decoded {
            switch outcome {
            case .serverError(let error):
                let known: Set<String> = ["refresh_required", "invalid_cursor", "session_not_found", "source_unavailable", "unsupported_representation", "invalid_request"]
                completion = "FAILED error=" + (known.contains(error.code) ? error.code : "server_error")
            case .page(let page):
                let conversations = page.typedRows.filter { $0.event == "message" && ["user", "assistant"].contains($0.role ?? "") }.count
                completion = "LOADED rows=\(page.typedRows.count) conversations=\(conversations) has_more=\(page.storePage.metadata.hasMore) limits=\(page.limits.count)"
            }
        }
        return decoded
    }

    enum Adoption {
        case stale
        case failed
        case completed(HistoryPageStore.Completion)
    }

    // currentScope MUST be freshly resolved from the installed/presented chat;
    // callers cannot pass the captured request.scope as a substitute. The
    // returned replacements must be applied to the latest tail in this same
    // synchronous MainActor transaction, through publish, before any await.
    @MainActor
    static func adopt(_ fetched: Fetched, store: inout HistoryPageStore,
                      currentScope: HistoryPageStore.Scope, currentRepresentation: String, anchorID: UUID?,
                      protectedIDs: Set<UUID> = [], provenBelowViewport: Set<UUID> = [],
                      provenAboveViewport: Set<UUID> = [],
                      publish: (HistoryPageStore.Adoption) -> Void) -> Adoption {
        let request = fetched.input.request
        guard !Task.isCancelled, !fetched.originCancelled, currentScope == request.scope,
              currentRepresentation == fetched.input.representation,
              store.isCurrent(request, currentScope: currentScope) else { return .stale }
        if let failure = fetched.capture.failure {
            let unresolved = failure == .cleanupUnresolved
            _ = store.fail(request, currentScope: currentScope,
                reason: unresolved ? "History reader cleanup is unresolved; its read slot remains held."
                    : "The local history reader did not complete.",
                disposition: unresolved ? .unavailable : .retryable)
            return .failed
        }
        guard fetched.capture.closed else {
            _ = store.fail(request, currentScope: currentScope,
                reason: "History reader cleanup was not confirmed.", disposition: .unavailable)
            return .failed
        }
        if fetched.capture.exitCode != 0 && fetched.capture.output.isEmpty {
            // An older installed CLI can reject --page on stderr. Do not turn
            // that into EOF or fall back to legacy capped NDJSON.
            _ = store.fail(request, currentScope: currentScope,
                reason: "This local CLI does not provide a history page.", disposition: .unavailable)
            return .failed
        }
        guard !fetched.decodeRejected, let decoded = fetched.decoded else {
            _ = store.fail(request, currentScope: currentScope,
                reason: "The local CLI did not return a supported history page.", disposition: .invalidResponse)
            return .failed
        }
        switch decoded {
        case .serverError(let error):
            // Raw server reason is retained in the typed result for review,
            // never interpolated into a global banner or diagnostic log.
            let refresh = ["refresh_required", "invalid_cursor"].contains(error.code)
            _ = store.fail(request, currentScope: currentScope,
                reason: refresh ? "Saved history changed. Reload the latest history to continue."
                    : "Saved history is unavailable from the local CLI.",
                disposition: refresh ? .refreshRequired : .unavailable)
            return .failed
        case .page(let page):
            let completion = store.complete(request, currentScope: currentScope, page: page.storePage,
                anchorID: anchorID, protectedIDs: protectedIDs, provenBelowViewport: provenBelowViewport,
                provenAboveViewport: provenAboveViewport)
            if case .adopted(let adoption) = completion { publish(adoption) }
            return .completed(completion)
        }
    }
}

/// A private receiving-process boundary for the additive history page CLI. Its lease
/// outlives publication cancellation: release means direct-child termination
/// and actual receiver descriptor closure, not just a watchdog firing.
enum HistoryPageCapture {
    static let stdoutLimit = 8 * 1024 * 1024
    static let stderrLimit = 16 * 1024
    static let timeout: TimeInterval = 10
    static let cleanupAllowance: TimeInterval = 2

    enum Failure: String, Sendable {
        case invalidRequest, launch, busy, cancelled, deadline
        case stdoutLimit, stderrLimit, read, cleanupUnresolved
    }

    struct Result: Sendable {
        let output: Data
        let exitCode: Int32?
        let failure: Failure?
        let trigger: Failure? // initiating failure if cleanup is unresolved
        let launched: Bool
        let childTerminated: Bool
        let descriptorsClosed: Bool

        var closed: Bool { failure != .cleanupUnresolved && (!launched || childTerminated) && descriptorsClosed }
        var ok: Bool { closed && failure == nil && exitCode == 0 }

        static func refused(_ failure: Failure) -> Result {
            Result(output: Data(), exitCode: nil, failure: failure, trigger: nil,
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
        var duration: TimeInterval = HistoryPageCapture.timeout
        var stdoutCap = HistoryPageCapture.stdoutLimit
        var stderrCap = HistoryPageCapture.stderrLimit
        var admission: Admission = .shared
        // These seams are private implementation dependencies, never argv,
        // preferences or environment switches. The receiving-process tests use
        // them to hold actual cleanup and to independently join fixture children.
        var didLaunch: (@Sendable (Process) -> Void)?
        var didPreparePipes: (@Sendable (FileHandle, FileHandle) -> Void)?
        var didObserveBytes: (@Sendable (_ stdout: Bool, _ count: Int) -> Void)?
        var didCloseReader: (@Sendable (_ descriptor: Int32) -> Void)?
        var didObserveCancellation: (@Sendable () -> Void)?
        var didReleaseLease: (@Sendable () -> Void)?
        var finishGate: (@Sendable (@escaping @Sendable () -> Void) -> Void)?
        var cleanupUnresolved: (@Sendable () -> Void)?
        var terminate: @Sendable (Process) -> Bool = { process in
            guard process.isRunning else { return true }
            return Darwin.kill(process.processIdentifier, SIGKILL) == 0 || errno == ESRCH
        }
    }

    // Exact argv supplied only by the typed history facade, never a shell.
    // Shared by validated cursor reads and passive first-page restoration.
    static func read(executable: String, arguments: [String],
                     configuration: Configuration = .init()) async -> Result {
        guard executable.hasPrefix("/"), !executable.contains("\0"),
              arguments.allSatisfy({ !$0.contains("\0") }),
              configuration.duration.isFinite, configuration.duration > 0,
              (1...stdoutLimit).contains(configuration.stdoutCap),
              (1...stderrLimit).contains(configuration.stderrCap) else {
            return .refused(.invalidRequest)
        }
        guard !Task.isCancelled else { return .refused(.cancelled) }
        guard let lease = configuration.admission.acquire() else { return .refused(.busy) }
        let operation = Capture(executable: executable, arguments: arguments,
                                configuration: configuration, lease: lease)
        return await withTaskCancellationHandler {
            await withCheckedContinuation { operation.start($0) }
        } onCancel: {
            operation.cancel()
        }
    }

    private final class Capture: @unchecked Sendable {
        let queue = DispatchQueue(label: "commandem.history-page.capture")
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
        var cleanupDeadline: DispatchWorkItem?
        var leaseReleased = false
        // Keep ownership after an unresolved result has resumed its caller.
        // At most the two admission leases can retain quarantined captures.
        var cleanupOwner: Capture?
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
                self.cleanupOwner = self
                if self.cancelled {
                    self.closeWriters(); self.fail(.cancelled)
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
                    self.process.terminationHandler = nil
                    self.closeWriters(); self.fail(.launch)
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
                    armCleanupDeadline()
                    configuration.cleanupUnresolved?()
                    return false
                }
            }
            configuration.didCloseReader?(descriptor)
            return true
        }

        func closeReaders() { closeReader(output: true); closeReader(output: false) }

        func fail(_ reason: Failure) {
            guard !leaseReleased else { return }
            if failure == nil { failure = reason }
            output.removeAll(keepingCapacity: false)
            armCleanupDeadline()
            closeReaders()
            if launched && !childTerminated && process.isRunning,
               !configuration.terminate(process) {
                configuration.cleanupUnresolved?()
            }
            finish()
        }

        func armCleanupDeadline() {
            guard !leaseReleased, cleanupDeadline == nil else { return }
            let watchdog = DispatchWorkItem { [self] in publishUnresolved() }
            cleanupDeadline = watchdog
            queue.asyncAfter(deadline: .now() + HistoryPageCapture.cleanupAllowance, execute: watchdog)
        }

        func publishUnresolved() {
            guard !leaseReleased, let continuation else { return }
            // This deadline settles publication, never fabricates a join,
            // descriptor acknowledgement, or released admission slot.
            self.continuation = nil
            deadline?.cancel(); deadline = nil
            output.removeAll(keepingCapacity: false)
            configuration.cleanupUnresolved?()
            continuation.resume(returning: Result(output: Data(),
                exitCode: launched && childTerminated ? process.terminationStatus : nil,
                failure: .cleanupUnresolved, trigger: failure, launched: launched,
                childTerminated: childTerminated,
                descriptorsClosed: outputClosed && diagnosticClosed))
            // terminationHandler / close acknowledgements can still call
            // finish() and release this quarantined lease later.
        }

        func finish() {
            guard !leaseReleased, (!launched || childTerminated),
                  outputClosed, diagnosticClosed else { return }
            if !gatePassed, let gate = configuration.finishGate {
                guard !gateStarted else { return }
                gateStarted = true
                gate { [self] in queue.async { self.gatePassed = true; self.finish() } }
                return
            }
            leaseReleased = true
            let continuation = self.continuation
            self.continuation = nil
            deadline?.cancel(); deadline = nil
            cleanupDeadline?.cancel(); cleanupDeadline = nil
            process.terminationHandler = nil
            let status: Int32? = launched ? process.terminationStatus : nil
            // Both EOFs are required for ordinary success/nonzero evidence.
            let captureFailure = failure ?? (launched && (!outputEOF || !diagnosticEOF) ? .read : nil)
            let result = Result(output: captureFailure == nil ? output : Data(),
                exitCode: status, failure: captureFailure, trigger: nil, launched: launched,
                childTerminated: childTerminated, descriptorsClosed: true)
            output.removeAll(keepingCapacity: false)
            outputSource = nil; diagnosticSource = nil
            configuration.admission.release(lease)
            configuration.didReleaseLease?()
            continuation?.resume(returning: result)
            cleanupOwner = nil
        }
    }
}
