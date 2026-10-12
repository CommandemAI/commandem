import Darwin
import Foundation

/// Private, bounded transport for the standalone archive readers. This does
/// not use CommandemExec's optional invocation/performance logging: roots and
/// responses can contain private imported material.
enum ImportedArchiveBrowserTransport {
    static let stdoutLimit = 10 * 1024 * 1024
    static let stderrLimit = 16 * 1024
    static let timeout: TimeInterval = 15

    enum Failure: String, Sendable {
        case launch, timeout, outputLimit, stderrLimit, cancelled
    }

    struct Result: Sendable {
        let ok: Bool
        let output: Data
        let exitCode: Int32
        let failure: Failure?

        init(ok: Bool, output: Data, exitCode: Int32, failure: Failure? = nil) {
            self.ok = ok
            self.output = output
            self.exitCode = exitCode
            self.failure = failure
        }
    }

    /// Launch the exact app-selected executable, not a shell or PATH search.
    /// Limits are overrideable for harmless receiving-process controls only.
    static func capture(commandemPath: String, arguments: [String],
                        timeout: TimeInterval = ImportedArchiveBrowserTransport.timeout,
                        stdoutLimit: Int = ImportedArchiveBrowserTransport.stdoutLimit,
                        stderrLimit: Int = ImportedArchiveBrowserTransport.stderrLimit) async -> Result {
        let operation = Capture(commandemPath: commandemPath, arguments: arguments,
                                timeout: timeout, stdoutLimit: stdoutLimit,
                                stderrLimit: stderrLimit)
        return await awaitCapture(operation)
    }

    #if DEBUG
    /// Exact XCTest-only receiving-process seam. Production callers have no
    /// descriptor override, environment switch or mutable global configurator.
    static func captureForTesting(commandemPath: String, arguments: [String],
                                  timeout: TimeInterval = 3,
                                  configuration: @escaping @Sendable (FileHandle, Int32) -> Bool) async -> Result {
        let binary = URL(fileURLWithPath: commandemPath).standardizedFileURL
        let directory = binary.deletingLastPathComponent()
        guard NSClassFromString("XCTestCase") != nil,
              binary.lastPathComponent == "receiving-fake",
              directory.lastPathComponent.hasPrefix("imported-browser-test-"),
              directory.deletingLastPathComponent() == FileManager.default.temporaryDirectory.standardizedFileURL else {
            return Result(ok: false, output: Data(), exitCode: -1, failure: .launch)
        }
        let operation = Capture(commandemPath: commandemPath, arguments: arguments,
                                timeout: timeout, stdoutLimit: stdoutLimit, stderrLimit: stderrLimit,
                                configuration: configuration)
        return await awaitCapture(operation)
    }
    #endif

    private static func awaitCapture(_ operation: Capture) async -> Result {
        return await withTaskCancellationHandler {
            await withCheckedContinuation { continuation in
                operation.start(continuation)
            }
        } onCancel: {
            operation.cancel()
        }
    }

    /// All process, descriptor and continuation state belongs to this serial
    /// queue. No signal is ever addressed to a process not launched here.
    private final class Capture: @unchecked Sendable {
        let queue = DispatchQueue(label: "commandem.imported-archive.capture")
        let process = Process()
        let stdout = Pipe()
        let stderr = Pipe()
        let commandemPath: String
        let arguments: [String]
        let duration: TimeInterval
        let outputCap: Int
        let diagnosticCap: Int
        let configuration: @Sendable (FileHandle, Int32) -> Bool
        var continuation: CheckedContinuation<Result, Never>?
        var output = Data()
        var diagnosticBytes = 0
        var failure: Failure?
        var outputSource: DispatchSourceRead?
        var diagnosticSource: DispatchSourceRead?
        var deadline: DispatchWorkItem?
        var outputClosed = false
        var diagnosticClosed = false
        var launched = false
        var exited = false
        var cancelled = false

        init(commandemPath: String, arguments: [String], timeout: TimeInterval,
             stdoutLimit: Int, stderrLimit: Int,
             configuration: @escaping @Sendable (FileHandle, Int32) -> Bool = { handle, _ in
                 let descriptor = handle.fileDescriptor
                 return fcntl(descriptor, F_SETFL, fcntl(descriptor, F_GETFL) | O_NONBLOCK) != -1
             }) {
            self.commandemPath = commandemPath
            self.arguments = arguments
            self.duration = timeout
            self.outputCap = stdoutLimit
            self.diagnosticCap = stderrLimit
            self.configuration = configuration
        }

        func start(_ continuation: CheckedContinuation<Result, Never>) {
            queue.async {
                self.continuation = continuation
                guard !self.cancelled else {
                    self.failure = .cancelled
                    self.closeReaders()
                    self.finish()
                    return
                }
                guard self.commandemPath.hasPrefix("/"), !self.commandemPath.contains("\0"),
                      self.duration.isFinite, self.duration > 0,
                      self.outputCap > 0, self.outputCap <= ImportedArchiveBrowserTransport.stdoutLimit,
                      self.diagnosticCap > 0, self.diagnosticCap <= ImportedArchiveBrowserTransport.stderrLimit else {
                    self.failure = .launch
                    self.closeReaders()
                    self.finish()
                    return
                }
                self.process.executableURL = URL(fileURLWithPath: self.commandemPath)
                self.process.arguments = self.arguments
                self.process.standardInput = FileHandle.nullDevice
                self.process.standardOutput = self.stdout
                self.process.standardError = self.stderr
                self.process.terminationHandler = { [self] _ in
                    queue.async {
                        self.exited = true
                        self.finish()
                    }
                }
                do {
                    try self.process.run()
                    self.launched = true
                    // The parent's write descriptors must close for genuine
                    // EOF, while the child retains its own inherited copies.
                    try? self.stdout.fileHandleForWriting.close()
                    try? self.stderr.fileHandleForWriting.close()
                    self.installReader(output: true)
                    guard self.failure == nil else { return }
                    self.installReader(output: false)
                    guard self.failure == nil else { return }
                    let deadline = DispatchWorkItem { [self] in
                        guard continuationPending else { return }
                        fail(.timeout)
                    }
                    self.deadline = deadline
                    self.queue.asyncAfter(deadline: .now() + self.duration, execute: deadline)
                } catch {
                    self.failure = .launch
                    self.process.terminationHandler = nil
                    try? self.stdout.fileHandleForWriting.close()
                    try? self.stderr.fileHandleForWriting.close()
                    self.closeReaders()
                    self.finish()
                }
            }
        }

        var continuationPending: Bool { continuation != nil }

        func cancel() {
            queue.async {
                self.cancelled = true
                if self.continuationPending { self.fail(.cancelled) }
            }
        }

        func installReader(output isOutput: Bool) {
            let handle = isOutput ? stdout.fileHandleForReading : stderr.fileHandleForReading
            guard configuration(handle, process.processIdentifier) else {
                fail(.launch)
                return
            }
            let descriptor = handle.fileDescriptor
            let source = DispatchSource.makeReadSource(fileDescriptor: descriptor, queue: queue)
            source.setEventHandler { [self] in
                var buffer = [UInt8](repeating: 0, count: 16 * 1024)
                while continuationPending {
                    let count = Darwin.read(descriptor, &buffer, buffer.count)
                    if count == 0 {
                        closeReader(output: isOutput)
                        finish()
                        return
                    }
                    if count < 0 {
                        if errno == EINTR { continue }
                        if errno == EAGAIN || errno == EWOULDBLOCK { return }
                        fail(.launch)
                        return
                    }
                    if isOutput {
                        guard count <= outputCap - output.count else {
                            fail(.outputLimit)
                            return
                        }
                        self.output.append(contentsOf: buffer.prefix(count))
                    } else {
                        guard count <= diagnosticCap - diagnosticBytes else {
                            fail(.stderrLimit)
                            return
                        }
                        // Drain diagnostics without retaining private bytes.
                        diagnosticBytes += count
                    }
                }
            }
            source.setCancelHandler { try? handle.close() }
            if isOutput { outputSource = source } else { diagnosticSource = source }
            source.resume()
        }

        func closeReader(output isOutput: Bool) {
            if isOutput {
                guard !outputClosed else { return }
                outputClosed = true
                if let outputSource { outputSource.cancel() }
                else { try? stdout.fileHandleForReading.close() }
            } else {
                guard !diagnosticClosed else { return }
                diagnosticClosed = true
                if let diagnosticSource { diagnosticSource.cancel() }
                else { try? stderr.fileHandleForReading.close() }
            }
        }

        func closeReaders() {
            closeReader(output: true)
            closeReader(output: false)
        }

        func fail(_ reason: Failure) {
            if failure == nil { failure = reason }
            output.removeAll(keepingCapacity: false)
            closeReaders()
            if launched && !exited && process.isRunning {
                // A timeout/cancellation/overflow kills only this owned child.
                // Wait for its termination handler before resolving the call.
                _ = Darwin.kill(process.processIdentifier, SIGKILL)
            }
            finish()
        }

        func finish() {
            guard let continuation, (!launched || exited), outputClosed, diagnosticClosed else { return }
            self.continuation = nil
            deadline?.cancel()
            deadline = nil
            process.terminationHandler = nil
            let status = launched ? process.terminationStatus : -1
            let ok = failure == nil && status == 0
            let result = Result(ok: ok, output: ok ? output : Data(), exitCode: status, failure: failure)
            output.removeAll(keepingCapacity: false)
            outputSource = nil
            diagnosticSource = nil
            continuation.resume(returning: result)
        }
    }
}

typealias ImportedArchiveBrowserRunner = @Sendable ([String]) async -> ImportedArchiveBrowserTransport.Result
