import Foundation

// PolarisExec runs a polaris subcommand to completion and captures its
// output. For verbs that produce a result the user must see (ask's
// plan, approve's output, a one-shot log tail) — unlike PolarisDispatch
// which is fire-and-forget. Still pure transport: it shells the Go CLI
// and hands back stdout/exit; no logic in Swift.
enum PolarisExec {
    struct Result {
        let ok: Bool
        let output: String  // stdout + stderr, trimmed
    }

    // capture runs `polaris <args>` off the main actor and returns
    // when it exits. Long-running verbs (ask/approve invoke claude) are
    // fine — the caller shows a busy state and awaits.
    static func capture(polarisPath: String?, _ args: [String]) async -> Result {
        guard let polarisPath else {
            return Result(ok: false, output: "polaris path not resolved yet.")
        }
        return await withCheckedContinuation { cont in
            DispatchQueue.global(qos: .userInitiated).async {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: polarisPath)
                p.arguments = args
                let pipe = Pipe()
                p.standardOutput = pipe
                p.standardError = pipe
                do {
                    try p.run()
                } catch {
                    cont.resume(returning: Result(
                        ok: false, output: "spawn failed: \(error.localizedDescription)"))
                    return
                }
                let data = pipe.fileHandleForReading.readDataToEndOfFile()
                p.waitUntilExit()
                let out = String(data: data, encoding: .utf8)?
                    .trimmingCharacters(in: .whitespacesAndNewlines) ?? ""
                cont.resume(returning: Result(ok: p.terminationStatus == 0, output: out))
            }
        }
    }
}
