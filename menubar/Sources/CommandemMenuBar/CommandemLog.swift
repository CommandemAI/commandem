import Foundation
import SwiftUI

// CommandemLog streams `commandem log` for the window's Log tab. One class
// serves both modes: a one-shot tail (process prints the trailing
// lines and exits) and --follow (long-lived, lines arrive live) —
// same read-loop idiom as CommandemStream/CommandemChat. Pure transport;
// the Go `commandem log` verb owns log discovery/tailing.
/// How a finished `commandem log` run maps to the Output tab. Decided by exit
/// status only (never by matching stderr prose): 0 shows the tail, the Go verb's
/// dedicated "no log" status shows the empty state, anything else is a real read
/// error whose reason is the verb's own last line.
enum LogOutcome: Equatable {
    case tail
    case noLogSet
    case readFailed(reason: String)

    /// Mirrors `exitNoLogResolvable` in cmd/commandem/verbs.go.
    static let noLogExitStatus: Int32 = 3

    static func map(exitStatus: Int32, output: [String]) -> LogOutcome {
        if exitStatus == 0 { return .tail }
        if exitStatus == noLogExitStatus { return .noLogSet }
        let last = output.last { !$0.trimmingCharacters(in: .whitespaces).isEmpty } ?? ""
        let reason = last.hasPrefix("commandem: ") ? String(last.dropFirst("commandem: ".count)) : last
        return .readFailed(reason: reason.isEmpty ? "exit status \(exitStatus)" : reason)
    }
}

/// Process is not Sendable; the reader thread only calls waitUntilExit and
/// reads the termination status after EOF.
private final class LogProcessBox: @unchecked Sendable {
    let process: Process
    init(_ p: Process) { process = p }
}

@MainActor
final class CommandemLog: ObservableObject {
    @Published var lines: [String] = []
    @Published var outcome: LogOutcome = .tail
    @Published var running = false
    @Published var lastError: String?

    private var process: Process?
    private var readTask: PipeReaderThread?
    private let diagnosticsEnabled: Bool
    private var diagnosticGeneration: UInt64 = 0
    private var diagnostics: LogReaderDiagnostics?

    init(diagnosticsEnabled: Bool = false) {
        self.diagnosticsEnabled = diagnosticsEnabled
    }

    var readerProgress: LogReaderProgress? { diagnostics?.snapshot() }

    func start(commandemPath: String?, project: String,
               lineCount: Int, follow: Bool) {
        stop()
        if diagnosticsEnabled {
            diagnosticGeneration &+= 1
            diagnostics = LogReaderDiagnostics(generation: diagnosticGeneration)
        }
        guard let commandemPath else {
            lastError = "commandem path not resolved yet."
            return
        }
        lines = []
        lastError = nil
        outcome = .tail

        let p = Process()
        p.executableURL = URL(fileURLWithPath: commandemPath)
        // Flags before the positional (stdlib `flag` quirk).
        var args = ["log", "--lines", String(lineCount)]
        if follow { args.append("--follow") }
        args.append(project)
        p.arguments = args

        let outPipe = Pipe()
        p.standardOutput = outPipe
        p.standardError = outPipe
        diagnostics?.stage(.spawning)
        do {
            try p.run()
        } catch {
            diagnostics?.stage(.spawnFailed)
            lastError = UserErrorText.describe(error, fallback: "Could not read the log.")
            return
        }
        process = p
        running = true

        // Reader runs on a DETACHED task so the byte->line accumulator
        // is off the main actor. Same fix as CommandemChat: the prior
        // `for try await line in handle.bytes.lines` ran on main
        // (captured from this @MainActor method), and AsyncBytes
        // iterates a byte at a time -- death-by-a-thousand-hops on
        // any chatty log. Read pipe-buffer-sized chunks, split on
        // '\n' off-main, hop to main per LINE.
        let readerDiagnostics = diagnostics
        let box = LogProcessBox(p)
        // Dedicated thread, not the Swift pool: see PipeReaderThread.
        let readFD = outPipe.fileHandleForReading.fileDescriptor
        readTask = PipeReaderThread(
            fd: readFD, kind: "log", name: "commandem.log.reader", keepAlive: outPipe,
            willRead: { readerDiagnostics?.stage(.reading) },
            didRead: { readerDiagnostics?.chunk(bytes: $0) },
            lines: { [weak self] batch in
                let strings = batch.map { data -> String in
                    readerDiagnostics?.parsed()
                    return String(data: data, encoding: .utf8) ?? ""
                }
                return { @MainActor in
                    for s in strings {
                        self?.append(s)
                        readerDiagnostics?.delivered()
                    }
                }
            },
            ended: { [weak self] in
                readerDiagnostics?.stage(.ended)
                // EOF: the verb is exiting. Reaping it here (reader thread, never
                // main) gives the exit status the outcome mapping needs.
                box.process.waitUntilExit()
                let reason = box.process.terminationReason
                let status = box.process.terminationStatus
                return { @MainActor in
                    guard let self else { return }
                    // Our own stop() terminates with a signal; not an outcome.
                    if reason == .exit, self.process === box.process {
                        let mapped = LogOutcome.map(exitStatus: status, output: self.lines)
                        if mapped != .tail {
                            self.outcome = mapped
                            self.lines = []
                        }
                    }
                    self.running = false
                }
            })
    }

    private func append(_ s: String) {
        lines.append(s)
        // Bound memory — a follow on a chatty log is unbounded.
        if lines.count > 4000 { lines.removeFirst(lines.count - 4000) }
    }

    func stop() {
        diagnostics?.stop()
        readTask?.cancel()
        readTask = nil
        process?.terminate()
        process = nil
        running = false
    }
}
