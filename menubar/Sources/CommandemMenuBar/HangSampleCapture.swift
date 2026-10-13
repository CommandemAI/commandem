import Foundation

/// Reports what a best-effort sample request actually did. A process exit
/// alone cannot establish that it produced a nonempty regular output file. Keep this
/// lifecycle separate from the watchdog's request budget and recovery policy.
enum HangSampleCapture {
    struct Command: Equatable {
        let executableURL: URL
        let targetPID: Int32
        let outputURL: URL

        var arguments: [String] { [String(targetPID), "2", "-file", outputURL.path] }
    }

    struct Exit: Equatable {
        let status: Int32
        let wasSignaled: Bool
    }

    struct Artifact: Equatable {
        let url: URL
        /// Verified sample bytes before any symbolication trailer is appended.
        let bytes: Int64
    }

    enum OutputProblem: Error, Equatable {
        case missing, unreadable, notRegular, empty
    }

    enum Outcome: Equatable {
        case disabled
        case unavailable
        case setupFailed(String)
        case outputAlreadyExists
        case launchFailed(String)
        case failedExit(Exit, partialOutput: Artifact?)
        case failedOutput(OutputProblem)
        case verifiedOutput(Artifact, trailerAppended: Bool)

        var logLine: String {
            switch self {
            case .disabled:
                return "hang sample skipped: sampling disabled"
            case .unavailable:
                return "hang sample skipped: sample executable unavailable"
            case .setupFailed(let detail):
                return "hang sample failed at output setup: " + HangSampleCapture.singleLine(detail)
            case .outputAlreadyExists:
                return "hang sample failed at output setup: request path already exists; no launch"
            case .launchFailed(let detail):
                return "hang sample failed to launch: " + HangSampleCapture.singleLine(detail)
            case .failedExit(let exit, let partial):
                let output = partial.map {
                    "partialFile=\($0.url.lastPathComponent) bytes=\($0.bytes)"
                } ?? "no verified nonempty output"
                return "hang sample failed: exit=\(exit.status) signaled=\(exit.wasSignaled) \(output)"
            case .failedOutput(let problem):
                return "hang sample failed: exit=0 output=\(problem)"
            case .verifiedOutput(let artifact, let appended):
                return "hang sample output verified: file=\(artifact.url.lastPathComponent) "
                    + "sampleBytes=\(artifact.bytes) exit=0 trailer=\(appended ? "appended" : "not-confirmed")"
            }
        }
    }

    static func outputURL(context: String, directory: URL, now: Date, requestID: UUID) -> URL {
        let safeContext = context.replacingOccurrences(of: "/", with: "-")
            .replacingOccurrences(of: " ", with: "_").prefix(24)
        let stamp = ISO8601DateFormatter().string(from: now).replacingOccurrences(of: ":", with: "-")
        return directory.appendingPathComponent("hang_\(stamp)_\(safeContext)_\(requestID.uuidString).txt")
    }

    /// The injected launcher is the async boundary: controls can acknowledge
    /// an exit only after delivering their actual output. Production launches
    /// the same two-second sample command and never waits for it on main.
    static func request(context: String, targetPID: Int32, outputDirectory: URL,
                        disabled: Bool,
                        executableURL: URL = URL(fileURLWithPath: "/usr/bin/sample"),
                        now: Date = Date(), requestID: UUID = UUID(),
                        isExecutable: (URL) -> Bool = {
                            FileManager.default.isExecutableFile(atPath: $0.path)
                        },
                        prepareDirectory: (URL) throws -> Void = {
                            try FileManager.default.createDirectory(at: $0, withIntermediateDirectories: true)
                        },
                        launch: ((Command, @escaping (Exit) -> Void) throws -> Void)? = nil,
                        processStarted: (Process) -> Void = { _ in },
                        prune: () -> Void = {},
                        trailer: @escaping () -> String = { "" },
                        appendTrailer: @escaping (URL, String) throws -> Void = {
                            try HangSampleCapture.appendTrailer($1, to: $0)
                        },
                        report: @escaping (Outcome) -> Void) {
        guard !disabled else { report(.disabled); return }
        guard isExecutable(executableURL) else { report(.unavailable); return }
        guard targetPID > 0 else { report(.setupFailed("invalid target PID")); return }
        do {
            try prepareDirectory(outputDirectory)
        } catch {
            report(.setupFailed(error.localizedDescription))
            return
        }
        let output = outputURL(context: context, directory: outputDirectory, now: now, requestID: requestID)
        // UUID names avoid same-time/context collisions. Reject an existing
        // file or link rather than accepting stale bytes as this request's
        // output, including when a deterministic control reuses an identifier.
        if (try? FileManager.default.attributesOfItem(atPath: output.path)) != nil {
            report(.outputAlreadyExists)
            return
        }
        prune()
        let command = Command(executableURL: executableURL, targetPID: targetPID, outputURL: output)
        let completion = CompletionClaim()
        do {
            let onExit: (Exit) -> Void = { exit in
                guard completion.claim() else { return }
                let inspection = inspectOutput(at: output)
                guard !exit.wasSignaled, exit.status == 0 else {
                    let partial: Artifact?
                    if case .success(let artifact) = inspection { partial = artifact } else { partial = nil }
                    report(.failedExit(exit, partialOutput: partial))
                    return
                }
                switch inspection {
                case .failure(let problem):
                    report(.failedOutput(problem))
                case .success(let artifact):
                    // Inspect BEFORE building/appending metadata: a trailer
                    // must never turn an empty failed capture into apparent
                    // evidence that the sample command wrote anything.
                    let text = trailer()
                    var appended = false
                    if !text.isEmpty {
                        do { try appendTrailer(output, text); appended = true } catch { }
                    }
                    report(.verifiedOutput(artifact, trailerAppended: appended))
                }
            }
            if let launch {
                try launch(command, onExit)
            } else {
                try launchProcess(command, processStarted: processStarted, completion: onExit)
            }
        } catch {
            if completion.claim() { report(.launchFailed(error.localizedDescription)) }
        }
    }

    private static func inspectOutput(at url: URL) -> Result<Artifact, OutputProblem> {
        let attributes: [FileAttributeKey: Any]
        do { attributes = try FileManager.default.attributesOfItem(atPath: url.path) } catch {
            return .failure(classifyOutputReadError(error))
        }
        guard attributes[.type] as? FileAttributeType == .typeRegular else { return .failure(.notRegular) }
        guard let bytes = attributes[.size] as? NSNumber else { return .failure(.unreadable) }
        guard bytes.int64Value > 0 else { return .failure(.empty) }
        return .success(Artifact(url: url, bytes: bytes.int64Value))
    }

    /// A denied or failed metadata lookup is not proof that its target is
    /// missing. Prefer the underlying cause over a generic Cocoa wrapper;
    /// any contradictory POSIX/permission failure preserves uncertainty.
    static func classifyOutputReadError(_ error: Error) -> OutputProblem {
        var cause = error as NSError
        var seen = Set<ObjectIdentifier>()
        for _ in 0..<16 {
            guard seen.insert(ObjectIdentifier(cause)).inserted else { return .unreadable }
            if cause.domain == NSPOSIXErrorDomain,
               cause.code != Int(POSIXErrorCode.ENOENT.rawValue) { return .unreadable }
            if cause.domain == NSCocoaErrorDomain,
               cause.code == CocoaError.Code.fileReadNoPermission.rawValue
                || cause.code == CocoaError.Code.fileWriteNoPermission.rawValue { return .unreadable }
            if let underlying = cause.userInfo[NSUnderlyingErrorKey] {
                guard let next = underlying as? NSError else { return .unreadable }
                cause = next
                continue
            }
            let definiteAbsence = cause.domain == NSPOSIXErrorDomain
                && cause.code == Int(POSIXErrorCode.ENOENT.rawValue)
                || cause.domain == NSCocoaErrorDomain
                && (cause.code == CocoaError.Code.fileNoSuchFile.rawValue
                    || cause.code == CocoaError.Code.fileReadNoSuchFile.rawValue)
            return definiteAbsence ? .missing : .unreadable
        }
        return .unreadable
    }

    private static func launchProcess(_ command: Command, processStarted: (Process) -> Void,
                                      completion: @escaping (Exit) -> Void) throws {
        let process = Process()
        process.executableURL = command.executableURL
        process.arguments = command.arguments
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        // Keep the Process alive until its async receipt without relying on
        // Foundation's implementation or a caller's observer retaining it.
        // Break that deliberate cycle on either completion or launch failure.
        process.terminationHandler = { [process] finished in
            process.terminationHandler = nil
            completion(Exit(status: finished.terminationStatus,
                            wasSignaled: finished.terminationReason == .uncaughtSignal))
        }
        do { try process.run() } catch {
            process.terminationHandler = nil
            throw error
        }
        processStarted(process)
    }

    private static func appendTrailer(_ text: String, to url: URL) throws {
        let handle = try FileHandle(forWritingTo: url)
        defer { try? handle.close() }
        _ = try handle.seekToEnd()
        try handle.write(contentsOf: Data(text.utf8))
    }

    private static func singleLine(_ detail: String) -> String {
        detail.replacingOccurrences(of: "\n", with: " ").replacingOccurrences(of: "\r", with: " ")
    }

    private final class CompletionClaim {
        private let lock = NSLock()
        private var completed = false

        func claim() -> Bool {
            lock.lock(); defer { lock.unlock() }
            guard !completed else { return false }
            completed = true
            return true
        }
    }
}
