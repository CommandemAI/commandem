import Foundation

// CommandemExec runs a subprocess to completion and captures its
// output. The commandem-specific `capture` is the main caller (ask's
// plan, approve's output, a one-shot log tail) — unlike
// CommandemDispatch which is fire-and-forget. The lower-level
// `captureRaw` lets the Diff and Shell panes drive arbitrary
// binaries (git, /bin/zsh) without polluting their callers with
// the Process boilerplate. Still pure transport: it shells out
// and hands back stdout/stderr/exit; no logic in Swift.
enum CommandemExec {
    struct Result {
        let ok: Bool
        let output: String  // stdout ONLY, trimmed
        let stderr: String  // stderr ONLY, trimmed
        let exitCode: Int32

        // combined concatenates stdout then stderr (NOT interleaved — the
        // two are read from separate pipes, so original ordering is gone).
        // Use it for human-facing "show me what happened" display,
        // especially error paths: commandem and git print their diagnostics
        // to stderr, so an error message built from `output` alone would
        // be blank. JSON consumers must keep decoding `output` — that
        // separation is the whole point (a stderr warning can no longer
        // corrupt a `--json` payload).
        var combined: String {
            if stderr.isEmpty { return output }
            if output.isEmpty { return stderr }
            return output + "\n" + stderr
        }
    }

    // captureRaw runs `binary <args>` in cwd off the main actor and
    // returns when it exits. Generic over the binary so the Diff
    // pane can call git directly and the Shell pane can call
    // /bin/zsh -c. stdout and stderr are captured on SEPARATE pipes:
    // `.output` is stdout only, so a consumer that parses it (JSON,
    // porcelain, a drafted commit message) can never be corrupted by a
    // stderr diagnostic; `.stderr`/`.combined` carry the rest. (The
    // Shell tab's quick-runner wants genuinely interleaved text — it
    // streams from its own single merged pipe in CommandemShell and does
    // not go through here.) The stderr pipe is drained on a separate
    // queue while stdout is read, so a child filling both pipes can't
    // deadlock on a full pipe buffer.
    // `stdin`, when non-nil, is written to the child's stdin then closed --
    // for verbs that read a patch (e.g. `manifest --write`).
    static func captureRaw(binary: String, args: [String], cwd: String?,
                           stdin: String? = nil) async -> Result {
        await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: binary)
                p.arguments = args
                if let cwd, !cwd.isEmpty {
                    p.currentDirectoryURL = URL(fileURLWithPath: cwd)
                }
                let outPipe = Pipe()
                let errPipe = Pipe()
                p.standardOutput = outPipe
                p.standardError = errPipe
                var inPipe: Pipe?
                if stdin != nil {
                    inPipe = Pipe()
                    p.standardInput = inPipe
                }
                do {
                    try p.run()
                } catch {
                    cont.resume(returning: Result(
                        ok: false,
                        output: "spawn failed: \(error.localizedDescription)",
                        stderr: "",
                        exitCode: -1))
                    return
                }
                if let stdin, let inPipe {
                    let h = inPipe.fileHandleForWriting
                    h.write(Data(stdin.utf8))
                    h.closeFile()
                }
                // Drain stderr concurrently: reading the two pipes
                // sequentially could deadlock if the child fills the
                // unread one's buffer.
                var errData = Data()
                let errQueue = DispatchQueue(label: "commandem.exec.stderr")
                errQueue.async {
                    let h = errPipe.fileHandleForReading
                    errData = h.readDataToEndOfFile()
                    h.closeFile()
                }
                let outHandle = outPipe.fileHandleForReading
                let outData = outHandle.readDataToEndOfFile()
                outHandle.closeFile()
                errQueue.sync {}  // join the stderr drain
                p.waitUntilExit()
                let out = String(data: outData, encoding: .utf8)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                let err = String(data: errData, encoding: .utf8)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                cont.resume(returning: Result(
                    ok: p.terminationStatus == 0,
                    output: out,
                    stderr: err,
                    exitCode: p.terminationStatus))
            }
        }
    }

    // capture is the commandem-flavored wrapper: takes a path the
    // window resolves once via `which commandem`, refuses cleanly if
    // it's missing. Most window features call this one.
    static func capture(commandemPath: String?, _ args: [String],
                        stdin: String? = nil) async -> Result {
        guard let commandemPath else {
            return Result(ok: false,
                          output: "commandem path not resolved yet.",
                          stderr: "",
                          exitCode: -1)
        }
        return await captureRaw(binary: commandemPath, args: args, cwd: nil, stdin: stdin)
    }
}
