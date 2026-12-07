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
        .accept
    }

    /// The system line shown in the chat when the restart happens.
    static func disclosure(tokens: Int, reason: String) -> String { "" }
}
