import SwiftUI

// BearMood maps "what's happening in the app" to the sunglasses: a lens
// tint + an optional symbol drawn in the lenses.
enum BearMood: Equatable {
    case quiet
    case attention(Int)
    case waitingInput
    case approvals(Int)
    case working
    case offline
    case failed(Int) // one or more agent runs failed -> the robot worries
    case proud       // runs finished clean, nothing else pressing -> the robot is proud

    var symbol: String? {
        switch self {
        case .attention, .approvals, .failed: return "!"
        case .waitingInput: return "?"
        case .working: return "•"
        case .proud: return "✓"
        case .quiet, .offline: return nil
        }
    }

    var tint: Color {
        switch self {
        case .attention, .approvals: return .orange
        case .failed: return .red
        case .waitingInput: return .yellow
        case .working: return .blue
        case .proud: return .green
        case .quiet: return .black
        case .offline: return Color(white: 0.45)
        }
    }

    var label: String {
        switch self {
        case .quiet: return "All quiet"
        case .attention(let n): return "\(n) need\(n == 1 ? "s" : "") attention"
        case .waitingInput: return "Chat waiting for you"
        case .approvals(let n): return "\(n) approval\(n == 1 ? "" : "s") pending"
        case .working: return "Working"
        case .offline: return "Reconnecting…"
        case .failed(let n): return "\(n) run\(n == 1 ? "" : "s") failed"
        case .proud: return "Work done"
        }
    }

    var isQuiet: Bool { if case .quiet = self { return true }; return false }
}

// bearMood derives the single most-important mood from live model state,
// in priority order (offline > approvals > attention > waiting > working).
@MainActor
func bearMood(_ model: CommandemModel) -> BearMood {
    if !model.streamConnected { return .offline }
    // A failed agent run worries the robot -- ranked high (above generic
    // attention) so the distinct worried face shows, not the generic alert.
    let failed = model.projects.filter { $0.agent?.phase == "failed" }.count
    if failed > 0 { return .failed(failed) }
    let appr = model.pendingApprovals.count
    if appr > 0 { return .approvals(appr) }
    let attn = model.attentionProjects.count
    if attn > 0 { return .attention(attn) }
    if model.projects.contains(where: { $0.claude?.waitingInput == true }) { return .waitingInput }
    if !model.activeProjects.isEmpty { return .working }
    // Nothing pressing, but a run finished clean and is waiting to be reviewed:
    // the robot is proud of the completed work instead of merely resting.
    if model.projects.contains(where: { $0.agent?.phase == "done" }) { return .proud }
    return .quiet
}
