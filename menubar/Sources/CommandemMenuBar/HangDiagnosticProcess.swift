import Darwin
import Foundation

/// Own one diagnostic child through its async termination receipt. No wait or
/// pipe read blocks main, and a deadline targets only this Process's child.
enum HangDiagnosticProcess {
    struct Exit: Equatable {
        let status: Int32
        let wasSignaled: Bool
        let timedOut: Bool
    }
    private final class State: @unchecked Sendable {
        let lock = NSLock()
        var finished = false
        var timedOut = false
        func expire() -> Bool {
            lock.lock(); defer { lock.unlock() }
            guard !finished else { return false }
            timedOut = true; return true
        }
        func complete() -> Bool {
            lock.lock(); defer { lock.unlock() }
            finished = true; return timedOut
        }
    }
    static func launch(executable: URL, arguments: [String], timeout: TimeInterval,
                       outputLimit: Int = 0, processStarted: (Process) -> Void = { _ in },
                       completion: @escaping (Exit, Data) -> Void) throws {
        let process = Process(), state = State()
        process.executableURL = executable; process.arguments = arguments
        process.standardInput = FileHandle.nullDevice; process.standardError = FileHandle.nullDevice
        let pipe = outputLimit > 0 ? Pipe() : nil
        if let pipe { process.standardOutput = pipe } else { process.standardOutput = FileHandle.nullDevice }
        let deadline = DispatchWorkItem { [weak process] in
            guard let process, process.isRunning, state.expire() else { return }
            kill(process.processIdentifier, SIGKILL)
        }
        process.terminationHandler = { [process] finished in
            process.terminationHandler = nil
            deadline.cancel()
            let timedOut = state.complete()
            var data = Data()
            if let pipe {
                // A descendant retaining stdout cannot turn cleanup into an
                // unbounded read. Diagnostic output is consumed only up to cap.
                let descriptor = pipe.fileHandleForReading.fileDescriptor
                let flags = fcntl(descriptor, F_GETFL)
                var buffer = [UInt8](repeating: 0, count: 4096)
                if flags >= 0, fcntl(descriptor, F_SETFL, flags | O_NONBLOCK) >= 0 {
                    while data.count < outputLimit {
                        let count = buffer.withUnsafeMutableBytes { bytes in
                            Darwin.read(descriptor, bytes.baseAddress, min(bytes.count, outputLimit - data.count))
                        }
                        if count <= 0 { break }
                        data.append(contentsOf: buffer.prefix(count))
                    }
                }
                try? pipe.fileHandleForReading.close()
            }
            completion(.init(status: finished.terminationStatus,
                             wasSignaled: finished.terminationReason == .uncaughtSignal,
                             timedOut: timedOut), data)
        }
        do { try process.run() } catch {
            process.terminationHandler = nil; deadline.cancel()
            try? pipe?.fileHandleForReading.close(); try? pipe?.fileHandleForWriting.close()
            throw error
        }
        try? pipe?.fileHandleForWriting.close()
        processStarted(process)
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + max(0, timeout), execute: deadline)
    }
}
