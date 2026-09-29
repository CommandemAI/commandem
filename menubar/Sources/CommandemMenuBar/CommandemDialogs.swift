import SwiftUI

// CommandemDialogs.swift — shared dialog-logic hub.
//
// The dialog view types have been split into one file each:
//   AddProjectDialog.swift, CommandPaletteDialog.swift, AgentsDialog.swift,
//   UsageDialog.swift, OverviewDialog.swift, BriefDialog.swift,
//   RunnerDialog.swift, HealthDialog.swift, ActivityDialog.swift,
//   MonitorDialog.swift, ProjectTabBar.swift, ContentUnavailableCompat.swift
//
// Shared formatters live in CommandemDialogsShared.swift.
//
// This file retains only the extracted testable logic helpers referenced
// across multiple dialog files; keeping them here (rather than in a
// dialog file) avoids circular cross-file dependencies and lets them
// be tested without importing any SwiftUI view.

// MARK: - Extracted logic (testable without SwiftUI)

/// Palette AND-match: every whitespace-delimited token in `query`
/// (already lowercased) must appear somewhere in `title` (case-
/// insensitive). Returns true when `query` is empty.
func paletteMatch(title: String, query: String) -> Bool {
    guard !query.isEmpty else { return true }
    let toks = query.split(separator: " ").map(String.init)
    let t = title.lowercased()
    return toks.allSatisfy { t.contains($0) }
}

/// Map an agent-run phase string to its display color. Routes through the
/// typed AgentPhase so a wire-string rename is caught by WireVocabTests
/// rather than silently falling through to .secondary.
func agentPhaseColor(_ phase: String) -> Color {
    switch AgentPhase(rawValue: phase) {
    case .planning, .executing, .waitingQuota, .running: return .blue
    case .awaitingApproval, .awaitingContextReview, .planned: return .orange
    case .done: return StatusPalette.good
    case .failed, .killed: return StatusPalette.bad
    // queued / executed / unrecognized keep the prior default tone.
    case .queued, .executed, .none: return .secondary
    }
}

/// The semantic status bucket for a project card -- the single source both the
/// dot color and the label derive from, so semantics are never re-read back
/// out of a color (which breaks when StatusPalette swaps for color-blind-safe).
func projectState(_ p: CommandemProject) -> StatusPalette.State {
    if p.checkOK == false || p.error != nil { return .warn }
    if p.runningPID != nil || p.vscodeOpen == true { return .info }
    return .neutral
}

/// Determine the status-dot color for a project card (via StatusPalette, so the
/// color-blind-safe toggle reaches it).
func projectDotColor(_ p: CommandemProject) -> Color {
    StatusPalette.color(projectState(p))
}

/// Human-readable status label for the same semantic state.
func projectStatusLabel(_ p: CommandemProject) -> String {
    switch projectState(p) {
    case .warn: return "needs attention"
    case .info: return "active"
    default: return "idle"
    }
}

/// Event color-coding for the activity timeline: check_failed=red,
/// recovered/finished=green/orange, agent phases=blue, fallback=secondary.
/// UI-only heuristic over a free-form event string -- the `event` field is
/// not a typed wire enum, so these substring checks are deliberately raw
/// (not a WireVocab comparison).
func activityEventTone(event: String,
                       detailOK: Bool?) -> (Color, String) {
    if let ok = detailOK {
        return ok ? (StatusPalette.good, "checkmark.circle.fill")
                  : (StatusPalette.bad, "xmark.octagon.fill")
    }
    let ev = event.lowercased()
    if ev.contains("check_failed") || ev.contains("fail") || ev.contains("error") {
        return (StatusPalette.bad, "xmark.octagon.fill")
    }
    if ev.contains("recover") {
        return (StatusPalette.good, "checkmark.circle.fill")
    }
    if ev.contains("finish") || ev.contains("complete") {
        return (StatusPalette.warn, "flag.fill")
    }
    if ev.contains("planning") || ev.contains("executing")
        || ev.contains("agent") || ev.contains("enqueue") {
        return (StatusPalette.info, "brain")
    }
    return (.secondary, "circle.fill")
}
