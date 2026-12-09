import Foundation

/// The proxy's `restart_requested` event (contract/vocab.json chat_restart): at an idle turn end it asks
/// the app to restart this chat with a deterministic brief instead of compacting a second time. The
/// brief is the whole first turn of the new session. `session` is the session the request was made under:
/// a request whose session is no longer the live one is stale and dropped.
struct ChatRestartRequest: Equatable {
    let brief: String
    let session: String
    let tokens: Int
    let reason: String

    enum Decision: Equatable { case accept, dropStale, refuseBusy }

    init(brief: String, session: String, tokens: Int, reason: String) {
        self.brief = brief; self.session = session; self.tokens = tokens; self.reason = reason
    }

    /// nil unless the event is a complete restart request (a brief and a session to link back to).
    init?(_ ev: ChatEvent) {
        guard ev.event == ChatRestartVocab.event, let brief = ev.text, !brief.isEmpty,
              let session = ev.sessionID, !session.isEmpty else { return nil }
        self.init(brief: brief, session: session, tokens: ev.promptTokens ?? 0,
                  reason: ev.message ?? "second compaction since the last restart")
    }

    /// Stale first (a late request from an older session must never restart the current one), then busy.
    static func decide(_ request: ChatRestartRequest, currentSession: String?, busy: Bool, queued: Bool) -> Decision {
        guard let current = currentSession, !current.isEmpty, current == request.session else { return .dropStale }
        return busy || queued ? .refuseBusy : .accept
    }

    /// The slim divider after the kept earlier conversation. One line, no em-dash; the document builder
    /// recognizes it by `isDivider` and draws it as a rule.
    static func dividerLine(tokens: Int) -> String {
        "New session from here (context was \(tokens / 1000)k tokens; earlier turns above)"
    }
    static func isDivider(_ text: String) -> Bool { text.hasPrefix("New session from here (context was ") }

    /// The injected brief (Go restartbrief.Build opens with this marker).
    static func isBrief(_ text: String) -> Bool { text.hasPrefix("RESTART BRIEF") }

    /// The system line shown in the chat when the restart happens (kept for callers that want the reason).
    static func disclosure(tokens: Int, reason: String) -> String {
        "Restarted this chat with a short brief instead of compacting again "
            + "(context was \(tokens / 1000)k tokens; reason: \(reason)). The earlier conversation is kept in history."
    }
}

extension CommandemChat {
    /// Applies a restart request from the proxy. A stale session is dropped, a busy chat refuses (the proxy
    /// decides again at the next idle turn end), and an accepted request starts a FRESH session on the same
    /// start arguments (same tab, account, project and model), sends the brief as its first turn and shows
    /// the disclosure line. The old session id is kept in `restartedFromSessions`; its transcript stays in history.
    @MainActor func handleRestartRequest(_ request: ChatRestartRequest) {
        let decision = Self.restartDecision(request, currentSession: sessionID, busy: busy,
                                             queued: pendingResend != nil)
        ChatTrace.note("RESTART-REQUEST \(decision) session=\(request.session)")
        guard decision == .accept, let args = startArgsForRestart else { return }
        noteRestartedFrom(request.session)
        stop()
        let restartGeneration = generation  // superseded-restart guard, as restartOnCurrentSettings
        Task { @MainActor in
            try? await Task.sleep(nanoseconds: 300_000_000)  // let the stopped process flush its session file
            restartCarryPending = true  // stop() may have run other starts; the carry belongs to this one
            start(commandemPath: args.commandemPath, project: args.project, mode: args.mode, resume: nil,
                  model: args.model, effort: args.effort, agent: args.agent, account: args.account,
                  workbench: args.workbench, noSeed: true, privacyMode: args.privacyMode,
                  expectedGeneration: restartGeneration)
            messages.append(ChatMessage(role: "system",
                text: ChatRestartRequest.dividerLine(tokens: request.tokens)))
            // The brief is the whole first turn: automatic, so the privacy gate treats it as non-owner text.
            pendingResend = request.brief
            pendingResendAuthorship = .automatic
            pendingResendAutomaticReason = .restartBrief
        }
    }

    static func restartDecision(_ request: ChatRestartRequest, currentSession: String?, busy: Bool,
                                queued: Bool) -> ChatRestartRequest.Decision {
        ChatRestartRequest.decide(request, currentSession: currentSession, busy: busy, queued: queued)
    }
}
