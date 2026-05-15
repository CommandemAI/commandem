import Foundation

// PolarisDispatch fires polaris CLI verbs in response to menubar
// clicks. Every action shells out to the Go binary — the shell
// owns no business logic, just translates user clicks into
// `polaris <verb>` calls. stdout/stderr are dropped because the
// menubar reflects state changes via the stream feed, not via
// direct stdout capture.
enum PolarisDispatch {
    static func open(polarisPath: String?, project: String) {
        run(polarisPath, ["open", project, "--claude"])
    }

    static func openCode(polarisPath: String?, project: String) {
        run(polarisPath, ["open", project, "--code"])
    }

    static func openTerminal(polarisPath: String?, project: String) {
        run(polarisPath, ["open", project, "--terminal"])
    }

    static func ack(polarisPath: String?, project: String) {
        run(polarisPath, ["ack", project])
    }

    static func snooze(polarisPath: String?, project: String, duration: String) {
        // Stdlib `flag` quirk: --for must precede the positional.
        run(polarisPath, ["snooze", "--for", duration, project])
    }

    // setup scaffolds an in-repo polaris.toml then opens it for
    // editing. `polaris init` deliberately writes a template (you pick
    // mode A/B and fill the command — only you know that), so this
    // sequences init -> open, NOT init -> blind add (which would fail
    // SPEC validation with no mode set). Register is the separate
    // explicit step once the file is filled.
    static func setup(polarisPath: String?, workingDir: String) {
        guard let polarisPath else {
            NSLog("polaris menubar: setup skipped — polaris path not resolved yet")
            return
        }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: polarisPath)
        p.arguments = ["init", workingDir]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        do {
            try p.run()
            p.waitUntilExit()  // the file must exist before we open it
        } catch {
            NSLog("polaris menubar: setup init failed: \(error.localizedDescription)")
            return
        }
        // Open the scaffolded manifest in a text editor (`open -t`).
        let opener = Process()
        opener.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        opener.arguments = ["-t", "\(workingDir)/polaris.toml"]
        try? opener.run()
    }

    // register validates + registers the (now filled-in) in-repo
    // manifest. State reflects via the stream feed, like every other
    // dispatch — fire and forget.
    static func register(polarisPath: String?, workingDir: String) {
        run(polarisPath, ["add", workingDir])
    }

    // remove un-tracks a project (deletes its registry entry). The
    // in-repo polaris.toml is kept by the Go side, so this is
    // reversible via register(). The sidebar updates via the stream.
    static func remove(polarisPath: String?, project: String) {
        run(polarisPath, ["remove", project])
    }

    // runJob / stopJob are phase-15a process control: start the
    // project's run_command (detached) / SIGTERM its process_pattern.
    // Explicit verbs, fire-and-forget; the stream reflects the state
    // change (running pid -> idle and back).
    static func runJob(polarisPath: String?, project: String) {
        run(polarisPath, ["run", project])
    }

    static func stopJob(polarisPath: String?, project: String) {
        run(polarisPath, ["stop", project])
    }

    private static func run(_ path: String?, _ args: [String]) {
        guard let path else {
            NSLog("polaris menubar: dispatch \(args.joined(separator: " ")) skipped — polaris path not resolved yet")
            return
        }
        let process = Process()
        process.executableURL = URL(fileURLWithPath: path)
        process.arguments = args
        process.standardOutput = FileHandle.nullDevice
        process.standardError = FileHandle.nullDevice
        do {
            try process.run()
            // Fire and forget — stream events will reflect any state
            // change. open spawns a child the menubar doesn't track.
        } catch {
            NSLog("polaris menubar: dispatch \(args.joined(separator: " ")) failed: \(error.localizedDescription)")
        }
    }
}
