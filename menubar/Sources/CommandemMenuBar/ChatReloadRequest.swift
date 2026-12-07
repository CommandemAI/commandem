import Foundation

/// `announce --command reload`: restart this chat's process and resume the SAME session, so it re-reads settings and
/// policy (an owner lift takes effect). Refused while a turn runs unless forced; always says why in the chat.
struct ChatReloadRequest: Equatable {
    let reason: String
    let force: Bool

    enum Decision: Equatable { case reload(resume: String), refuseBusy, refuseNoSession }

    /// No session means nothing to resume (a force cannot change that); a running turn refuses unless forced.
    static func decide(busy: Bool, force: Bool, sessionID: String?) -> Decision {
        guard let session = sessionID, !session.isEmpty else { return .refuseNoSession }
        return busy && !force ? .refuseBusy : .reload(resume: session)
    }

    static func disclosure(reason: String) -> String {
        "Reloaded this chat to re-read settings and policy (reason: \(reason)). Its session was resumed."
    }

    static func refusal(reason: String, decision: Decision) -> String {
        switch decision {
        case .refuseBusy:
            return "A reload was requested (reason: \(reason)) but a turn is running, so it was not applied. Send it again with --force to interrupt the turn."
        default:
            return "A reload was requested (reason: \(reason)) but this chat has no session to resume yet, so it was not applied."
        }
    }
}

extension CommandemChat {
    /// Applies a reload request: stop the proxy and start it again on the same arguments, resuming the same session
    /// id. Disclosed in the chat and traced with the reason.
    @MainActor func handleReloadRequest(_ request: ChatReloadRequest) {
        let decision = ChatReloadRequest.decide(busy: busy, force: request.force, sessionID: sessionID)
        ChatTrace.note("RELOAD-REQUEST \(decision) force=\(request.force) reason=\(request.reason)")
        guard case .reload(let resume) = decision, let args = startArgsForRestart else {
            messages.append(ChatMessage(role: "system", text: ChatReloadRequest.refusal(reason: request.reason, decision: decision)))
            return
        }
        stop()
        let restartGeneration = generation  // superseded-restart guard, as restartOnCurrentSettings
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 300_000_000)  // let the stopped process flush its session file
            start(commandemPath: args.commandemPath, project: args.project, mode: args.mode, resume: resume,
                  model: args.model, effort: args.effort, agent: args.agent, account: args.account,
                  workbench: args.workbench, noSeed: args.noSeed, privacyMode: args.privacyMode,
                  expectedGeneration: restartGeneration)
            messages.append(ChatMessage(role: "system", text: ChatReloadRequest.disclosure(reason: request.reason)))
        }
    }
}
