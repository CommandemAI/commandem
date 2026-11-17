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
    enum DeadlineEvent: Equatable {
        case signalRequested, ownershipUnavailable, identityChanged, exitReceiptPending, signalFailed(Int32)
        var note: String {
            switch self {
            case .signalRequested: return "deadline=expired signal=requested child_exit=pending"
            case .ownershipUnavailable: return "deadline=expired signal=refused ownership=unknown child_exit=pending"
            case .identityChanged: return "deadline=expired signal=refused ownership=mismatch child_exit=pending"
            case .exitReceiptPending: return "deadline=expired signal=not-needed child_exit=pending"
            case .signalFailed(let code): return "deadline=expired signal=failed errno=\(code) child_exit=pending"
            }
        }
    }
    private final class State: @unchecked Sendable {
        let lock = NSLock()
        var finished = false
        var timedOut = false
        var identity: RelaunchProcessCensus.SignalIdentity?
        private var bound = false
        func bind(_ value: RelaunchProcessCensus.SignalIdentity?) {
            lock.lock(); defer { lock.unlock() }
            guard !bound, !finished else { return }
            bound = true; identity = value
        }
        func boundIdentity() -> RelaunchProcessCensus.SignalIdentity? {
            lock.lock(); defer { lock.unlock() }; return identity
        }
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
                       deadlineObserved: @escaping (DeadlineEvent) -> Void = { _ in },
                       identity: @escaping (Int32) -> RelaunchProcessCensus.SignalIdentity? = RelaunchProcessCensus.signalIdentity,
                       signal: @escaping (Int32, Int32) -> Int32 = { Darwin.kill($0, $1) },
                       completion: @escaping (Exit, Data) -> Void) throws {
        let process = Process(), state = State()
        process.executableURL = executable; process.arguments = arguments
        process.standardInput = FileHandle.nullDevice; process.standardError = FileHandle.nullDevice
        let pipe = outputLimit > 0 ? Pipe() : nil
        if let pipe { process.standardOutput = pipe } else { process.standardOutput = FileHandle.nullDevice }
        let deadline = DispatchWorkItem { [weak process] in
            guard let process, state.expire() else { return }
            // Deadline is an observation, not a claimed termination receipt.
            guard process.isRunning else { deadlineObserved(.exitReceiptPending); return }
            guard let original = state.boundIdentity() else { deadlineObserved(.ownershipUnavailable); return }
            guard original.process.ppid == getpid(),
                  let current = identity(process.processIdentifier), current.process.ppid == getpid(),
                  original.matches(current, expectedUID: UInt32(geteuid())) else {
                deadlineObserved(.identityChanged); return
            }
            if signal(process.processIdentifier, SIGKILL) == 0 { deadlineObserved(.signalRequested) }
            else { deadlineObserved(.signalFailed(errno)) }
            // Only terminationHandler completes the caller/relinquishes its
            // shared capture slot. A refused/failed signal leaves it owned.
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
        let launchedIdentity = process.isRunning ? identity(process.processIdentifier) : nil
        let ownedIdentity = launchedIdentity.flatMap { value in
            value.process.ppid == getpid() && value.matches(value, expectedUID: geteuid()) ? value : nil
        }
        state.bind(process.isRunning ? ownedIdentity : nil)
        processStarted(process)
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + max(0, timeout), execute: deadline)
    }
}
