import Foundation

/// "Resume latest session" for a chat tab that started fresh (owner request,
/// 2026-10-10). New tabs deliberately start fresh so two tabs never resume
/// the same conversation; this is the explicit, one-click way back to the
/// provider's most recent session when that IS what the owner wanted.
///
/// The one safety rule: never resume a session another open tab already
/// holds. Claude refuses `--resume` of a live-held session ("No
/// conversation found"), and for every provider two tabs on one
/// conversation would interleave turns. A held latest session is reported,
/// not silently skipped to an older one -- "latest" must mean latest.
extension ChatPaneView {
    enum ResumeLatestDecision: Equatable {
        case resume(SessionPick)
        /// This provider has no earlier session for the project.
        case noSession
        /// The latest session is already open in another tab.
        case heldElsewhere
    }

    /// Pure, so the choice is testable without a provider or a window.
    /// `sessions` need not be pre-sorted: the newest by lastActivity wins
    /// (RFC 3339 timestamps compare correctly as strings).
    static func resumeLatestDecision(sessions: [CommandemSessions.SessionInfo],
                                     heldSessionIDs: Set<String>) -> ResumeLatestDecision {
        guard let latest = sessions.max(by: { $0.lastActivity < $1.lastActivity }) else {
            return .noSession
        }
        if heldSessionIDs.contains(latest.id) { return .heldElsewhere }
        return .resume(latest.resumePick)
    }

    func resumeLatestSession() {
        let agent = chatAgent
        let account = agentAccount
        let label = ChatAgentPrefs.label(agent)
        let current = chat
        Task { @MainActor in
            let sessions = await CommandemSessions.list(
                commandemPath: model.commandemPath, project: project,
                agent: agent, account: account) ?? []
            let latest = sessions.max(by: { $0.lastActivity < $1.lastActivity })
            let blocked = latest.flatMap {
                SessionPickerOwnership.refusal(for: $0.id, excluding: current.registryPreferenceKey)
            }
            if let blocked {
                ChatRegistry.shared.existingViewState(key: current.registryPreferenceKey)?.resumeRefusal = blocked
                model.flash(blocked.pickerReason)
                return
            }
            switch Self.resumeLatestDecision(sessions: sessions, heldSessionIDs: []) {
            case .resume(let next):
                pick = next
                reloadNonce &+= 1
            case .noSession:
                model.flash("No earlier \(label) session for \(project).")
            case .heldElsewhere:
                model.flash("Your latest \(label) session is already open in another tab.")
            }
        }
    }
}
