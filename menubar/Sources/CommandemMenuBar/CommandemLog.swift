import Foundation
import SwiftUI

// CommandemLog streams `commandem log` for the window's Log tab. One class
// serves both modes: a one-shot tail (process prints the trailing
// lines and exits) and --follow (long-lived, lines arrive live) —
// same read-loop idiom as CommandemStream/CommandemChat. Pure transport;
// the Go `commandem log` verb owns log discovery/tailing.
@MainActor
final class CommandemLog: ObservableObject {
    @Published var lines: [String] = []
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
            lastError = "log spawn failed: \(error.localizedDescription)"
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
                return { @MainActor in self?.running = false }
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
