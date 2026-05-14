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
