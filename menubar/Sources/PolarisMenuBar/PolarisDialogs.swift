import SwiftUI

// PolarisDialogs.swift — shared dialog-logic hub.
//
// The dialog view types have been split into one file each:
//   AddProjectDialog.swift, CommandPaletteDialog.swift, AgentsDialog.swift,
//   UsageDialog.swift, OverviewDialog.swift, BriefDialog.swift,
//   RunnerDialog.swift, HealthDialog.swift, ActivityDialog.swift,
//   MonitorDialog.swift, ChatTabPicker.swift, ContentUnavailableCompat.swift
//
// Shared formatters live in PolarisDialogsShared.swift.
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
    case .planning, .executing, .running: return .blue
    case .awaitingApproval, .planned: return .orange
    case .done: return StatusPalette.good
    case .failed, .killed: return StatusPalette.bad
    // queued / executed / unrecognized keep the prior default tone.
    case .queued, .executed, .none: return .secondary
    }
}

/// Determine the status-dot color for a project card.
func projectDotColor(_ p: PolarisProject) -> Color {
    if p.checkOK == false || p.error != nil { return .orange }
    if p.runningPID != nil || p.vscodeOpen == true { return .blue }
    return .secondary
}

/// Human-readable status label derived from the dot color.
func projectStatusLabel(_ p: PolarisProject) -> String {
    let c = projectDotColor(p)
    if c == .orange { return "needs attention" }
    if c == .blue { return "active" }
    return "idle"
}

/// Event color-coding for the activity timeline: check_failed=red,
/// recovered/finished=green/orange, agent phases=blue, fallback=secondary.
/// UI-only heuristic over a free-form event string -- the `event` field is
/// not a typed wire enum, so these substring checks are deliberately raw
/// (not a WireVocab comparison).
func activityEventTone(event: String,
                       detailOK: Bool?) -> (Color, String) {
    if let ok = detailOK {
        return ok ? (.green, "checkmark.circle.fill")
                  : (.red, "xmark.octagon.fill")
    }
    let ev = event.lowercased()
    if ev.contains("check_failed") || ev.contains("fail") || ev.contains("error") {
        return (.red, "xmark.octagon.fill")
    }
    if ev.contains("recover") {
        return (.green, "checkmark.circle.fill")
    }
    if ev.contains("finish") || ev.contains("complete") {
        return (.orange, "flag.fill")
    }
    if ev.contains("planning") || ev.contains("executing")
        || ev.contains("agent") || ev.contains("enqueue") {
        return (.blue, "brain")
    }
    return (.secondary, "circle.fill")
}
