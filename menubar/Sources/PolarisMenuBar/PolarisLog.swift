import Foundation
import SwiftUI

// PolarisLog streams `polaris log` for the window's Log tab. One class
// serves both modes: a one-shot tail (process prints the trailing
// lines and exits) and --follow (long-lived, lines arrive live) —
// same read-loop idiom as PolarisStream/PolarisChat. Pure transport;
// the Go `polaris log` verb owns log discovery/tailing.
@MainActor
final class PolarisLog: ObservableObject {
    @Published var lines: [String] = []
    @Published var running = false
    @Published var lastError: String?

    private var process: Process?
    private var readTask: Task<Void, Never>?

    func start(polarisPath: String?, project: String,
               lineCount: Int, follow: Bool) {
        stop()
        guard let polarisPath else {
            lastError = "polaris path not resolved yet."
            return
        }
        lines = []
        lastError = nil

        let p = Process()
        p.executableURL = URL(fileURLWithPath: polarisPath)
        // Flags before the positional (stdlib `flag` quirk).
        var args = ["log", "--lines", String(lineCount)]
        if follow { args.append("--follow") }
        args.append(project)
        p.arguments = args

        let outPipe = Pipe()
        p.standardOutput = outPipe
        p.standardError = outPipe
        do {
            try p.run()
        } catch {
            lastError = "log spawn failed: \(error.localizedDescription)"
            return
        }
        process = p
        running = true

        readTask = Task { [weak self] in
            let h = outPipe.fileHandleForReading
            do {
                for try await line in h.bytes.lines {
                    if Task.isCancelled { break }
                    self?.append(line)
                }
            } catch {
                self?.lastError = "log read: \(error.localizedDescription)"
            }
            self?.running = false
        }
    }

    private func append(_ s: String) {
        lines.append(s)
        // Bound memory — a follow on a chatty log is unbounded.
        if lines.count > 4000 { lines.removeFirst(lines.count - 4000) }
    }

    func stop() {
        readTask?.cancel()
        readTask = nil
        process?.terminate()
        process = nil
        running = false
    }
}
