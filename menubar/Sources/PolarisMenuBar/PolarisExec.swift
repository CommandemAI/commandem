import Foundation

// PolarisExec runs a subprocess to completion and captures its
// output. The polaris-specific `capture` is the main caller (ask's
// plan, approve's output, a one-shot log tail) — unlike
// PolarisDispatch which is fire-and-forget. The lower-level
// `captureRaw` lets the Diff and Shell panes drive arbitrary
// binaries (git, /bin/zsh) without polluting their callers with
// the Process boilerplate. Still pure transport: it shells out
// and hands back stdout/exit; no logic in Swift.
enum PolarisExec {
    struct Result {
        let ok: Bool
        let output: String  // stdout + stderr, trimmed
        let exitCode: Int32
    }

    // captureRaw runs `binary <args>` in cwd off the main actor and
    // returns when it exits. Generic over the binary so the Diff
    // pane can call git directly and the Shell pane can call
    // /bin/zsh -c. Output is stdout + stderr interleaved (one pipe);
    // separating them would require two readers and complicates the
    // simple "show me what happened" UX every caller wants.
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
                let pipe = Pipe()
                p.standardOutput = pipe
                p.standardError = pipe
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
                        exitCode: -1))
                    return
                }
                if let stdin, let inPipe {
                    let h = inPipe.fileHandleForWriting
                    h.write(Data(stdin.utf8))
                    h.closeFile()
                }
                let handle = pipe.fileHandleForReading
                let data = handle.readDataToEndOfFile()
                handle.closeFile()
                p.waitUntilExit()
                let out = String(data: data, encoding: .utf8)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                cont.resume(returning: Result(
                    ok: p.terminationStatus == 0,
                    output: out,
                    exitCode: p.terminationStatus))
            }
        }
    }

    // capture is the polaris-flavored wrapper: takes a path the
    // window resolves once via `which polaris`, refuses cleanly if
    // it's missing. Most window features call this one.
    static func capture(polarisPath: String?, _ args: [String],
                        stdin: String? = nil) async -> Result {
        guard let polarisPath else {
            return Result(ok: false,
                          output: "polaris path not resolved yet.",
                          exitCode: -1)
        }
        return await captureRaw(binary: polarisPath, args: args, cwd: nil, stdin: stdin)
    }
}
