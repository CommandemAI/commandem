import Foundation

struct ChatRoute: Hashable {
    let project: String
    let sessionID: String
    let title: String
    let provider: String
    let model: String
    let effort: String
}

/// Where a tap on a project in the Chats tab lands. The shared layout makes a
/// reply two taps: tap the conversation (it opens straight into the newest
/// session with the composer ready), then Send. Choosing the newest session is
/// presentation of data the Mac already sorted by activity, not new policy.
enum MobileChatEntry {
    /// The route to open for `project`: its newest session, or a new chat when
    /// it has none.
    static func route(project: String, sessions: [ChatSession], fallbackProvider: String) -> ChatRoute {
        let newest = sessions.enumerated().max { lhs, rhs in
            let l = lhs.element.lastActivity ?? .distantPast
            let r = rhs.element.lastActivity ?? .distantPast
            // Equal times keep the server's order: the earlier entry wins.
            return l == r ? lhs.offset > rhs.offset : l < r
        }?.element
        guard let session = newest else {
            return ChatRoute(project: project, sessionID: "", title: "New chat",
                             provider: fallbackProvider, model: "default", effort: "default")
        }
        return ChatRoute(project: session.effectiveProject(fallback: project), sessionID: session.id,
                         title: session.title?.isEmpty == false ? session.title! : "Session",
                         provider: session.provider ?? fallbackProvider, model: "default", effort: "default")
    }

    /// Projects offered as one-tap conversations: the Go-ranked attention then
    /// active buckets, capped so the section stays a short list.
    static func continueProjects(attention: [Project], active: [Project], limit: Int = 6) -> [Project] {
        Array((attention + active).prefix(max(limit, 0)))
    }
}
