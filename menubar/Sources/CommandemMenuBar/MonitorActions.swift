import Foundation

extension CommandemMonitor {
    enum SourceRoute: Equatable {
        case receipt(String)
        case replay(String)
        case externalURL(String)
        case approvals
        case runs
        case profiles
        case board(String)
        case project(String)
        case unavailable
    }

    enum ActionID: String, CaseIterable {
        case open
        case approve
        case deny
        case stop
        case retry
        case snooze
        case markRead = "mark-read"
        case reroute
        case contextTaskOnly = "context-task-only"
        case contextReviewed = "context-reviewed"
        case contextCancel = "context-cancel"

        var title: String {
            switch self {
            case .open: return "Open"
            case .approve: return "Approve"
            case .deny: return "Deny"
            case .stop: return "Stop"
            case .retry: return "Retry"
            case .snooze: return "Snooze"
            case .markRead: return "Mark read"
            case .reroute: return "Reroute"
            case .contextTaskOnly: return "Continue task only"
            case .contextReviewed: return "Transfer reviewed context"
            case .contextCancel: return "Cancel run"
            }
        }
    }

    enum ActionEffect: Equatable {
        case openSource
        case command([String])
    }

    struct ActionPlan: Identifiable, Equatable {
        let action: ActionID
        let target: String
        let effect: ActionEffect
        let destructive: Bool
        let detail: String

        var id: String { action.rawValue }
        var title: String { action.title }
        var confirmationTitle: String { "\(title) \(target)?" }
    }

    static func actionPlans(for signal: Signal, snoozeDuration: String) -> [ActionPlan] {
        signal.actions.compactMap { raw in
            guard let action = ActionID(rawValue: raw) else { return nil }
            let runID = signal.references.first(where: { $0.kind == "run" })?.id
            let approvalID = signal.references.first(where: { $0.kind == "approval" })?.id
            let project = signal.project?.trimmingCharacters(in: .whitespacesAndNewlines)
            let resource = project.flatMap { $0.isEmpty ? nil : $0 }
                ?? signal.node ?? signal.account ?? signal.summary

            switch action {
            case .open:
                guard sourceRoute(for: signal) != .unavailable else { return nil }
                return ActionPlan(action: action, target: resource, effect: .openSource,
                                  destructive: false, detail: "Open the canonical source object for this signal.")
            case .approve:
                if let approvalID {
                    return ActionPlan(action: action, target: approvalID,
                                      effect: .command(CommandemDispatch.approveToolArgs(id: approvalID, allow: true)),
                                      destructive: false,
                                      detail: "Allow this exact pending tool request. No standing permission is created.")
                }
                guard let runID else { return nil }
                return ActionPlan(action: action, target: runID,
                                  effect: .command(["approve", "--run", runID]), destructive: false,
                                  detail: "Execute the exact plan already stored for this run.")
            case .deny:
                guard let approvalID else { return nil }
                return ActionPlan(action: action, target: approvalID,
                                  effect: .command(CommandemDispatch.approveToolArgs(id: approvalID, allow: false)),
                                  destructive: true, detail: "Deny this exact pending tool request.")
            case .stop:
                guard let runID else { return nil }
                return ActionPlan(action: action, target: runID,
                                  effect: .command(["kill", "--run", runID]), destructive: true,
                                  detail: "Stop only this run. This does not engage the fleet-wide kill sentinel.")
            case .retry:
                if signal.source == "runs", let runID {
                    return ActionPlan(action: action, target: runID,
                                      effect: .command(["retry", "--run", runID, "--json"]), destructive: false,
                                      detail: "Stage a new queued run with the source run's model, mode, role, and verification contract. It will not start until the runner drains it.")
                }
                guard let project, !project.isEmpty else { return nil }
                if signal.kind == "service" {
                    return ActionPlan(action: action, target: project,
                                      effect: .command(["monitor", "--json", project]), destructive: false,
                                      detail: "Run the configured endpoint checks now and persist the new samples.")
                }
                if signal.kind == "project-health" {
                    return ActionPlan(action: action, target: project,
                                      effect: .command(["health", "--json", project]), destructive: false,
                                      detail: "Rerun the read-only engineering health audit for this project.")
                }
                return nil
            case .snooze:
                guard let project, !project.isEmpty else { return nil }
                return ActionPlan(action: action, target: project,
                                  effect: .command(CommandemDispatch.snoozeArgs(
                                    project: project, duration: snoozeDuration, clear: false)),
                                  destructive: false,
                                  detail: "Hide this project's attention signal for \(SnoozePrefs.label(for: snoozeDuration)).")
            case .markRead:
                guard let project, !project.isEmpty else { return nil }
                return ActionPlan(action: action, target: project,
                                  effect: .command(["board", project, "--unread", "--mark-read", "--json"]),
                                  destructive: false,
                                  detail: "Mark this project's unread board messages read. Message history is preserved.")
            case .reroute:
                // Rerouting needs an explicit destination account/loadout. A
                // signal that merely says "reroute" is not enough authority to
                // choose one, so no executable plan is fabricated here.
                return nil
            case .contextTaskOnly:
                guard let runID else { return nil }
                return ActionPlan(action: action, target: runID,
                                  effect: .command(["approve", "--run", runID, "--context", "task_only"]),
                                  destructive: false,
                                  detail: "Continue on the declared fallback with the reviewed task and plan only. Provider session context is not transferred.")
            case .contextReviewed:
                guard let runID else { return nil }
                return ActionPlan(action: action, target: runID,
                                  effect: .command(["approve", "--run", runID, "--context", "reviewed_matrix"]),
                                  destructive: false,
                                  detail: "Transfer the exact reviewed Matrix bridge to the declared fallback, then continue.")
            case .contextCancel:
                guard let runID else { return nil }
                return ActionPlan(action: action, target: runID,
                                  effect: .command(["approve", "--run", runID, "--context", "cancel"]),
                                  destructive: true,
                                  detail: "Cancel this paused run without starting another provider request.")
            }
        }
    }

    static func sourceRoute(for signal: Signal) -> SourceRoute {
        if let receipt = signal.references.first(where: { $0.kind == "receipt" })?.id {
            return .receipt(receipt)
        }
        if let raw = signal.references.compactMap(\.url).first,
           let url = URL(string: raw), ["http", "https"].contains(url.scheme?.lowercased() ?? "") {
            return .externalURL(raw)
        }
        if signal.references.contains(where: { $0.kind == "approval" }) { return .approvals }
        if let run = signal.references.first(where: { $0.kind == "run" })?.id, !run.isEmpty { return .replay(run) }
        if signal.references.contains(where: { $0.kind == "account" }) { return .profiles }
        guard let project = signal.project, !project.isEmpty else { return .unavailable }
        if signal.references.contains(where: { $0.kind == "board" }) { return .board(project) }
        return .project(project)
    }

    static func sourceRoute(for reference: Reference, project: String?) -> SourceRoute {
        if let raw = reference.url,
           let url = URL(string: raw), ["http", "https"].contains(url.scheme?.lowercased() ?? "") {
            return .externalURL(raw)
        }
        let cleanID = reference.id.trimmingCharacters(in: .whitespacesAndNewlines)
        let cleanProject = project?.trimmingCharacters(in: .whitespacesAndNewlines)
        let projectTarget = cleanProject.flatMap { $0.isEmpty ? nil : $0 }
        switch reference.kind {
        case "receipt": return cleanID.isEmpty ? .unavailable : .receipt(cleanID)
        case "approval": return .approvals
        case "run": return cleanID.isEmpty ? .unavailable : .replay(cleanID)
        case "account": return .profiles
        case "board":
            return projectTarget.map(SourceRoute.board) ?? .unavailable
        case "project":
            return projectTarget.map(SourceRoute.project) ?? .unavailable
        default: return .unavailable
        }
    }
}
