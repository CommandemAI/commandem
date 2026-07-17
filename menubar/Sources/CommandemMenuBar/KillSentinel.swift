import Foundation

// KillSentinel mirrors the Go core's stop sentinel
// (internal/agents/sentinel.go -> support.Path("agents.runner.stop")).
// `commandem kill` writes it; `commandem kill --clear` removes it. The CLI
// runner/autopilot poll it between turns as the emergency brake; the
// interactive full-auto loop checks it at TURN BOUNDARIES too, so the same
// `commandem kill` also halts GUI auto-continue -- closing the gap the audit
// flagged (the menubar full-auto loop was invisible to kill).
//
// The GUI is a launchd process, so it inherits the default support dir
// (~/Library/Application Support/commandem); a COMMANDEM_SUPPORT_DIR override is
// a test-only concern and never set for the app. A file stat is cheap enough
// for a turn-boundary check (turns are seconds; this is microseconds) and never
// touches the per-token render path.
enum KillSentinel {
    static var path: String {
        let base = FileManager.default
            .urls(for: .applicationSupportDirectory, in: .userDomainMask).first?.path
            ?? (NSHomeDirectory() + "/Library/Application Support")
        return base + "/commandem/agents.runner.stop"
    }

    static var active: Bool {
        FileManager.default.fileExists(atPath: path)
    }
}
