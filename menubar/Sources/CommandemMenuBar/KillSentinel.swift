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
        // Mirror the Go support.homeOverride: COMMANDEM_HOME (legacy POLARIS_HOME)
        // is used VERBATIM as the whole support dir (no "commandem" subdir), so a
        // `commandem kill` that writes the sentinel there is still seen. Without
        // this, an app started with the override would never see the brake.
        let env = ProcessInfo.processInfo.environment
        for k in ["COMMANDEM_HOME", "POLARIS_HOME"] {
            if let v = env[k]?.trimmingCharacters(in: .whitespaces), !v.isEmpty {
                return v + "/agents.runner.stop"
            }
        }
        let base = FileManager.default
            .urls(for: .applicationSupportDirectory, in: .userDomainMask).first?.path
            ?? (NSHomeDirectory() + "/Library/Application Support")
        return base + "/commandem/agents.runner.stop"
    }

    static var active: Bool {
        FileManager.default.fileExists(atPath: path)
    }
}
