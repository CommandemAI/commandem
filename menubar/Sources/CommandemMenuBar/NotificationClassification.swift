import Foundation

// NotificationClassification is the Swift-side, hand-kept-in-sync mirror of
// internal/notifications' pure Go functions (ClassifyKilledRun /
// ClassifyFailedRun) -- the SAME discipline contract/vocab.json already
// uses for the wire vocabulary: there is no cross-compiled Go-in-Swift, so
// this table is a deliberate, by-hand port, not a derivation. Re-verify
// both sides agree whenever either changes
// (docs/design-notification-center.md, deferred Phase 4 items 1 and 4).
//
// It exists specifically for ProgressWatch's blanket "Agent run finished"
// follow-up, the one native-post call site the design doc named as NOT
// reading the Go classification (`queue --json` carries the same `kind`
// field `inbox --json` does via internal/agents.AgentRun, so no Go change
// was needed -- only the Swift decode + this gate).
enum NotificationClassification {
    /// Mirrors internal/notifications.ClassifyKilledRun: every code path
    /// that sets a run's phase to (owner request) is the owner's OWN deliberate
    /// stop (`commandem kill` / `commandem kill --swarm` / `commandem swarm
    /// kill` / a cancelled context review); a genuine crash is reconciled
    /// to "failed" instead. So a killed run is never notification-worthy.
    static func classifyKilledRun() -> Bool { false }

    /// Mirrors internal/notifications.ClassifyFailedRun: a failed run
    /// dispatched as a single command (`kind` empty or "autopilot") is
    /// notification-worthy; a failed cross-project fan-out SUBTASK (`kind`
    /// "conduct"/"orchestrate") is reviewed through its batch's own receipt
    /// (`commandem queue --receipts`) instead of a per-subtask ping.
    static func classifyFailedRun(_ kind: String?) -> Bool {
        let k = kind ?? ""
        return k != "conduct" && k != "orchestrate"
    }

    /// Whether ProgressWatch's "agent run finished" follow-up should fire
    /// for a run that just left the in-flight set. A done (or worktree-done)
    /// run always notifies -- there's a branch to review; a killed run
    /// never does; a failed run follows `classifyFailedRun`.
    static func shouldNotifyRunCompletion(phase: String, kind: String?) -> Bool {
        switch phase {
        case "killed": return classifyKilledRun()
        case "failed": return classifyFailedRun(kind)
        default: return true
        }
    }

    /// Mirrors internal/notifications.ClassifyBoardMessage. OWNER DECISION
    /// 2026-10-14: no board message notifies a human, of any kind. A real
    /// board.jsonl audit (2,253 posts) found 2,025 sent agent/project-to-
    /// project-or-`all` and 228 From=="" (the owner/orchestrator posting to
    /// itself); zero recipients were ever a person (`To` is always a project
    /// name or `all`). The board stays a full audit/tracking/graph record
    /// (commandem board / BoardPaneView / the Activity feed / the a2a graph
    /// all keep showing every message unchanged) -- this only decides
    /// whether a message ALSO raises a human notification. The `kind`
    /// parameter is kept (not dropped) so a future genuinely human-addressed
    /// recipient can be special-cased here without changing every call site.
    static func classifyBoardMessage(_ kind: String) -> Bool {
        false
    }
}
