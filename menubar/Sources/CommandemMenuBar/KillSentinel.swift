import Foundation

// KillSentinel mirrors the Go core's stop sentinel
// (internal/agents/sentinel.go -> support.Path("agents.runner.stop")).
// `commandem kill` writes it; `commandem kill --clear` removes it. The CLI
// runner/autopilot poll it between turns as the emergency brake; the
// interactive full-auto loop checks it at TURN BOUNDARIES too, so the same
// `commandem kill` also halts GUI auto-continue -- closing the gap the audit
// flagged (the menubar full-auto loop was invisible to kill).
//
// The GUI usually inherits the default support dir (~/Library/Application
// Support/commandem), but honors a COMMANDEM_HOME (legacy POLARIS_HOME) override
// like the Go core does, so `commandem kill` is seen even under a relocated
// support dir. A file stat is cheap enough for a turn-boundary check (turns are
// seconds; this is microseconds) and never touches the per-token render path.
enum KillSentinel {
    static var path: String {
        CommandemSupportDir.resolved.appendingPathComponent("agents.runner.stop").path
    }

    static var active: Bool {
        FileManager.default.fileExists(atPath: path)
    }
}
