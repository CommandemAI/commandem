import Foundation

// DirectiveSyncCheck is the Swift-side half of the `directive_sync`
// preference's "ask" notification (docs/design-notification-center.md,
// deferred Phase 4 item 5): a periodic, bounded read of `commandem brief`'s
// dry-run output so the in-app Notification Center can offer a real
// "Sync now" action instead of relying only on the fire-and-forget OS
// notification `commandem notify`'s separate standalone watcher posts
// today (cmd/commandem/directivesync.go -- a different process entirely
// from this app, so its notification carries no in-app action).
//
// HONEST LIMIT: there is no `commandem brief --status --json` (or
// inbox-folded) surface yet -- the design doc names that as the natural
// next Go-side step. This parses the EXISTING, already-depended-upon
// (BriefDialog.dryRun already shells bare `commandem brief` and shows its
// raw output) dry-run summary line instead: `cmd/commandem/brief.go`'s
// `"commandem: dry run - %d file(s) would change."`. That is a COUNT, not
// the Go side's content hash -- two different directive states that
// happen to produce the same count will not re-notify each other (see
// `NotificationCenterView.directiveSyncItem`'s revision scheme).
enum DirectiveSyncCheck {
    /// Parses the out-of-date file count from a `commandem brief` (dry-run,
    /// no project argument -- fleet-wide) stdout. Returns nil when the
    /// summary line is missing or unparseable, so a caller keeps its last
    /// known count rather than guessing 0.
    static func parseOutOfDateCount(_ output: String) -> Int? {
        for line in output.split(separator: "\n") where line.contains("dry run -") {
            let tokens = line.split(separator: " ")
            guard let dash = tokens.firstIndex(of: "-") else { continue }
            let numIndex = tokens.index(after: dash)
            guard numIndex < tokens.endIndex, let n = Int(tokens[numIndex]) else { continue }
            return n
        }
        return nil
    }

    /// One bounded, fleet-wide dry-run read (no project argument --
    /// `commandem brief` composes and previews every registered project).
    /// nil on a subprocess failure or an unparseable summary.
    static func check(commandemPath: String?) async -> Int? {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["brief"])
        return parseOutOfDateCount(r.output)
    }
}
