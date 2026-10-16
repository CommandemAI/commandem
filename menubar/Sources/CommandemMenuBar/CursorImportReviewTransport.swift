import Darwin
import Foundation

/// Private transport for the standalone selected-file preview. The immutable
/// request goes on stdin, never argv, a request file, or an invocation log.
enum CursorImportReviewTransport {
    static let inputLimit = 512 * 1024
    static let stdoutLimit = 2 * 1024 * 1024
    static let stderrLimit = 16 * 1024
    static let timeout: TimeInterval = 15

    enum Failure: String, Sendable {
        case launch, inputLimit, timeout, outputLimit, stderrLimit, cancelled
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

    /// Launch only the exact app-selected executable. Reduced runtime bounds
    /// allow harmless receiving-process controls; the default caps stay fixed.
    static func capture(commandemPath: String, arguments: [String], input: Data,
                        timeout: TimeInterval = CursorImportReviewTransport.timeout,
                        stdoutLimit: Int = CursorImportReviewTransport.stdoutLimit,
                        stderrLimit: Int = CursorImportReviewTransport.stderrLimit) async -> Result {
        let operation = Capture(commandemPath: commandemPath, arguments: arguments,
                                input: input, timeout: timeout,
                                stdoutLimit: stdoutLimit, stderrLimit: stderrLimit)
        return await awaitCapture(operation)
    }

    #if DEBUG
    /// Descriptor refusal is injectable only for an exact XCTest-owned,
    /// temporary receiving executable. No Release override or global switch.
    static func captureForTesting(commandemPath: String, arguments: [String], input: Data,
                                  timeout: TimeInterval = CursorImportReviewTransport.timeout,
                                  stdoutLimit: Int = CursorImportReviewTransport.stdoutLimit,
                                  stderrLimit: Int = CursorImportReviewTransport.stderrLimit,
                                  configureDescriptor: @escaping @Sendable (FileHandle, Int32) -> Bool) async -> Result {
        let binary = URL(fileURLWithPath: commandemPath).standardizedFileURL
        let directory = binary.deletingLastPathComponent()
        guard NSClassFromString("XCTestCase") != nil,
              binary.lastPathComponent == "receiving-fake",
              directory.lastPathComponent.hasPrefix("cursor-review-test-"),
              directory.deletingLastPathComponent() == FileManager.default.temporaryDirectory.standardizedFileURL else {
            return Result(ok: false, output: Data(), exitCode: -1, failure: .launch)
        }
        let operation = Capture(commandemPath: commandemPath, arguments: arguments,
                                input: input, timeout: timeout,
                                stdoutLimit: stdoutLimit, stderrLimit: stderrLimit,
                                configuration: configureDescriptor)
        return await awaitCapture(operation)
    }
    #endif

    private static func awaitCapture(_ operation: Capture) async -> Result {
        await withTaskCancellationHandler {
            await withCheckedContinuation { continuation in
                operation.start(continuation)
            }
        } onCancel: {
            operation.cancel()
        }
    }

    /// Process, buffers, descriptor sources and continuation have one owner.
    /// Nonblocking pipe events share its serial queue, so a child filling both
    /// output pipes before reading stdin cannot wedge the writer or deadline.
    private final class Capture: @unchecked Sendable {
        enum Descriptor: CaseIterable, Hashable {
            case output, diagnostic, input
        }

        let queue = DispatchQueue(label: "commandem.cursor-import-preview.capture", qos: .userInitiated)
        let process = Process()
        let stdout = Pipe()
        let stderr = Pipe()
        let stdin = Pipe()
        let commandemPath: String
        let arguments: [String]
        let duration: TimeInterval
        let outputCap: Int
        let diagnosticCap: Int
        let expectedInputBytes: Int
        let configuration: @Sendable (FileHandle, Int32) -> Bool
        var continuation: CheckedContinuation<Result, Never>?
        var input: Data
        var inputOffset = 0
        var output = Data()
        var diagnosticBytes = 0
        var failure: Failure?
        var outputSource: DispatchSourceRead?
        var diagnosticSource: DispatchSourceRead?
        var inputSource: DispatchSourceWrite?
        var closing: Set<Descriptor> = []
        var closed: Set<Descriptor> = []
        var deadline: DispatchWorkItem?
        var launched = false
        var exited = false
        var cancelled = false

        init(commandemPath: String, arguments: [String], input: Data,
             timeout: TimeInterval, stdoutLimit: Int, stderrLimit: Int,
             configuration: @escaping @Sendable (FileHandle, Int32) -> Bool = { handle, _ in
                 let descriptor = handle.fileDescriptor
                 let flags = fcntl(descriptor, F_GETFL)
                 return flags != -1 && fcntl(descriptor, F_SETFL, flags | O_NONBLOCK) != -1
             }) {
            self.commandemPath = commandemPath
            self.arguments = arguments
            self.input = input
            self.expectedInputBytes = input.count
            self.duration = timeout
            self.outputCap = stdoutLimit
            self.diagnosticCap = stderrLimit
            self.configuration = configuration
        }

        var continuationPending: Bool { continuation != nil }

        func start(_ continuation: CheckedContinuation<Result, Never>) {
            queue.async {
                self.continuation = continuation
                guard !self.cancelled else {
                    self.refuseBeforeLaunch(.cancelled)
                    return
                }
                guard self.expectedInputBytes <= CursorImportReviewTransport.inputLimit else {
                    self.refuseBeforeLaunch(.inputLimit)
                    return
                }
                guard self.commandemPath.hasPrefix("/"), !self.commandemPath.contains("\0"),
                      !self.arguments.contains(where: { $0.contains("\0") }),
                      self.duration.isFinite, self.duration > 0,
                      self.duration <= CursorImportReviewTransport.timeout,
                      self.outputCap > 0, self.outputCap <= CursorImportReviewTransport.stdoutLimit,
                      self.diagnosticCap > 0, self.diagnosticCap <= CursorImportReviewTransport.stderrLimit else {
                    self.refuseBeforeLaunch(.launch)
                    return
                }
                self.process.executableURL = URL(fileURLWithPath: self.commandemPath)
                self.process.arguments = self.arguments
                self.process.standardInput = self.stdin
                self.process.standardOutput = self.stdout
                self.process.standardError = self.stderr
                self.process.terminationHandler = { [self] _ in
                    queue.async {
                        self.exited = true
                        // Successful exit before full stdin delivery is not a
                        // successful preview transport. Nonzero keeps its own
                        // actual exit status, without interpreting diagnostics.
                        if self.inputOffset != self.expectedInputBytes,
                           self.process.terminationStatus == 0, self.failure == nil {
                            self.fail(.launch)
                        } else {
                            self.closeDescriptor(.input)
                            self.finish()
                        }
                    }
                }
                do {
                    try self.process.run()
                    self.launched = true
                    self.closeChildEnds()
                    let deadline = DispatchWorkItem { [self] in
                        guard continuationPending else { return }
                        fail(.timeout)
                    }
                    self.deadline = deadline
                    self.queue.asyncAfter(deadline: .now() + self.duration, execute: deadline)
                    self.installReader(.output)
                    guard self.failure == nil else { return }
                    self.installReader(.diagnostic)
                    guard self.failure == nil else { return }
                    self.installWriter()
                } catch {
                    self.process.terminationHandler = nil
                    self.refuseBeforeLaunch(.launch)
                }
            }
        }

        func cancel() {
            queue.async {
                self.cancelled = true
                if self.continuationPending { self.fail(.cancelled) }
            }
        }

        /// These are the parent's unused copies, not the child's inherited
        /// endpoints. Closing them is necessary for real EOF in either direction.
        func closeChildEnds() {
            try? stdout.fileHandleForWriting.close()
            try? stderr.fileHandleForWriting.close()
            try? stdin.fileHandleForReading.close()
        }

        func refuseBeforeLaunch(_ reason: Failure) {
            failure = reason
            input.removeAll(keepingCapacity: false)
            output.removeAll(keepingCapacity: false)
            closeChildEnds()
            closeDescriptors()
            finish()
        }

        func installReader(_ kind: Descriptor) {
            let handle = kind == .output ? stdout.fileHandleForReading : stderr.fileHandleForReading
            guard configuration(handle, process.processIdentifier) else {
                fail(.launch)
                return
            }
            let descriptor = handle.fileDescriptor
            let source = DispatchSource.makeReadSource(fileDescriptor: descriptor, queue: queue)
            source.setEventHandler { [self] in
                var buffer = [UInt8](repeating: 0, count: 16 * 1024)
                while continuationPending && failure == nil && !closing.contains(kind) {
                    let count = Darwin.read(descriptor, &buffer, buffer.count)
                    if count == 0 {
                        closeDescriptor(kind)
                        return
                    }
                    if count < 0 {
                        if errno == EINTR { continue }
                        if errno == EAGAIN || errno == EWOULDBLOCK { return }
                        fail(.launch)
                        return
                    }
                    if kind == .output {
                        guard count <= outputCap - output.count else {
                            fail(.outputLimit)
                            return
                        }
                        output.append(contentsOf: buffer.prefix(count))
                    } else {
                        guard count <= diagnosticCap - diagnosticBytes else {
                            fail(.stderrLimit)
                            return
                        }
                        // Only a byte count survives; stderr bytes never enter
                        // a Result, error message, document, cache, or log.
                        diagnosticBytes += count
                    }
                }
            }
            source.setCancelHandler { [self] in
                try? handle.close()
                closed.insert(kind)
                finish()
            }
            if kind == .output { outputSource = source }
            else { diagnosticSource = source }
            source.resume()
        }

        func installWriter() {
            let handle = stdin.fileHandleForWriting
            let descriptor = handle.fileDescriptor
            // A receiver may exit while stdin is pending. Suppress SIGPIPE on
            // this owned descriptor, not process-wide; EPIPE is a fixed refusal.
            guard fcntl(descriptor, F_SETNOSIGPIPE, 1) != -1,
                  configuration(handle, process.processIdentifier) else {
                fail(.launch)
                return
            }
            let source = DispatchSource.makeWriteSource(fileDescriptor: descriptor, queue: queue)
            source.setEventHandler { [self] in
                while continuationPending && failure == nil && !closing.contains(.input) {
                    if inputOffset == expectedInputBytes {
                        closeDescriptor(.input)
                        return
                    }
                    let amount = min(16 * 1024, expectedInputBytes - inputOffset)
                    let count = input.withUnsafeBytes { (bytes: UnsafeRawBufferPointer) -> Int in
                        guard let start = bytes.baseAddress else { return 0 }
                        return Darwin.write(descriptor, start.advanced(by: inputOffset), amount)
                    }
                    if count < 0 {
                        if errno == EINTR { continue }
                        if errno == EAGAIN || errno == EWOULDBLOCK { return }
                        fail(.launch)
                        return
                    }
                    guard count > 0 else {
                        fail(.launch)
                        return
                    }
                    inputOffset += count
                }
            }
            source.setCancelHandler { [self] in
                try? handle.close()
                input.removeAll(keepingCapacity: false)
                closed.insert(.input)
                finish()
            }
            inputSource = source
            source.resume()
        }

        func closeDescriptor(_ kind: Descriptor) {
            guard closing.insert(kind).inserted else { return }
            switch kind {
            case .output:
                if let outputSource { outputSource.cancel() }
                else { try? stdout.fileHandleForReading.close(); closed.insert(kind) }
            case .diagnostic:
                if let diagnosticSource { diagnosticSource.cancel() }
                else { try? stderr.fileHandleForReading.close(); closed.insert(kind) }
            case .input:
                if let inputSource { inputSource.cancel() }
                else {
                    try? stdin.fileHandleForWriting.close()
                    input.removeAll(keepingCapacity: false)
                    closed.insert(kind)
                }
            }
            finish()
        }

        func closeDescriptors() {
            for kind in Descriptor.allCases { closeDescriptor(kind) }
        }

        func fail(_ reason: Failure) {
            guard continuationPending else { return }
            if failure == nil { failure = reason }
            output.removeAll(keepingCapacity: false)
            closeDescriptors()
            if launched && !exited && process.isRunning {
                // Signal only this operation's actual child, then require its
                // termination callback before returning a failed Result.
                _ = Darwin.kill(process.processIdentifier, SIGKILL)
            }
            finish()
        }

        func finish() {
            guard let continuation, (!launched || exited),
                  closed.count == Descriptor.allCases.count else { return }
            self.continuation = nil
            deadline?.cancel()
            deadline = nil
            process.terminationHandler = nil
            let status = launched ? process.terminationStatus : -1
            let ok = failure == nil && status == 0 && inputOffset == expectedInputBytes
            let result = Result(ok: ok, output: ok ? output : Data(), exitCode: status, failure: failure)
            input.removeAll(keepingCapacity: false)
            output.removeAll(keepingCapacity: false)
            outputSource = nil
            diagnosticSource = nil
            inputSource = nil
            continuation.resume(returning: result)
        }
    }
}
