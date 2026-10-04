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
    private var readTask: Task<Void, Never>?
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
        readTask = Task.detached { [weak self] in
            let h = outPipe.fileHandleForReading
            var buffer = Data()
            while !Task.isCancelled {
                readerDiagnostics?.stage(.reading)
                let chunk = h.availableData
                if chunk.isEmpty { break }  // EOF
                readerDiagnostics?.chunk(bytes: chunk.count)
                buffer.append(chunk)
                // Cursor + one compaction per chunk (NOT removeSubrange per line,
                // which is an O(remaining) memmove per line -- quadratic; it pinned
                // a core grinding chat-resume replays. See CommandemChat's reader.)
                var cursor = buffer.startIndex
                while let nl = buffer[cursor...].firstIndex(of: 0x0A) {
                    let s = String(data: Data(buffer[cursor..<nl]), encoding: .utf8) ?? ""
                    cursor = buffer.index(after: nl)
                    readerDiagnostics?.parsed()
                    await MainActor.run { [weak self] in
                        guard let self else { return }
                        self.append(s)
                        readerDiagnostics?.delivered()
                    }
                }
                if cursor > buffer.startIndex { buffer = Data(buffer[cursor...]) }
            }
            readerDiagnostics?.stage(.ended)
            await MainActor.run { [weak self] in self?.running = false }
        }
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
