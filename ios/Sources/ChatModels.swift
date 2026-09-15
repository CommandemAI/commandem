import Foundation

// Wire models for the remote chat + reachability surface (the mobile-parity
// endpoints: /api/health, /api/sessions, /api/session, /api/chat, /api/pair).

struct HealthResponse: Codable {
    let ok: Bool
    let app: String?
    let version: String?
    let allowDispatch: Bool?

    enum CodingKeys: String, CodingKey {
        case ok, app, version
        case allowDispatch = "allow_dispatch"
    }
}

struct ChatSession: Codable, Identifiable, Hashable {
    let id: String
    let title: String?
    let lastActivity: Date?
    let messages: Int

    enum CodingKeys: String, CodingKey {
        case id, title, messages
        case lastActivity = "last_activity"
    }
}

struct SessionsResponse: Codable {
    let project: String
    let sessions: [ChatSession]?
}

struct ChatMessage: Codable, Identifiable, Hashable {
    let role: String // user | assistant
    let text: String
    let ts: Date?
    // Stable identity: role+text+ts is unique enough for a transcript; a UUID
    // is minted for streamed messages that have no server id.
    var id: String { "\(role)-\(ts?.timeIntervalSince1970 ?? 0)-\(text.hashValue)" }
}

struct SessionMessagesResponse: Codable {
    let project: String
    let id: String
    let messages: [ChatMessage]?
}

// Redacted projection of the Mac's shared approval registry. Transport
// details and the decision nonce remain server-only.
struct RemoteApproval: Codable, Identifiable, Hashable {
    let id: String
    let project: String
    let tool: String
    let preview: String
    let diff: String?
    let pattern: String?
    let kind: String?
    let createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, project, tool, preview, diff, pattern, kind
        case createdAt = "created_at"
    }
}

struct ApprovalsResponse: Codable {
    let approvals: [RemoteApproval]
    let count: Int
}

enum ApprovalDuration: String, CaseIterable, Identifiable {
    case once = ""
    case conversation = "session"
    case project
    case allProjects = "global"

    var id: String { rawValue }
    var label: String {
        switch self {
        case .once: return "Once"
        case .conversation: return "Conversation"
        case .project: return "Project"
        case .allProjects: return "All projects"
        }
    }
}

// A ChatEvent is one NDJSON line streamed from POST /api/chat. The proxy's
// vocabulary is broad; the client only needs a few kinds to render a live turn
// (text deltas, the assistant's final text, the session id, errors).
struct ChatEvent: Codable {
    let event: String?       // "delta" | "assistant" | "result" | "session" | "error" | "confirm" | ...
    let text: String?        // delta / assistant text
    let sessionId: String?   // the (possibly new) session id to resume next
    let message: String?     // error message
    // confirm: a tool wants approval. tool = name, toolInput = input preview,
    // confirmId = the id to answer via /api/chat/decision (mobile steering).
    // Defaulted so existing constructors (DemoData) need no change.
    var tool: String? = nil
    var toolInput: String? = nil
    var confirmId: String? = nil
    var pattern: String? = nil

    enum CodingKeys: String, CodingKey {
        case event, text, message, tool, pattern
        case sessionId = "session_id"
        case toolInput = "tool_input"
        case confirmId = "confirm_id"
    }
}

struct PairResponse: Codable {
    let token: String
    let name: String
    let allowDispatch: Bool?

    enum CodingKeys: String, CodingKey {
        case token, name
        case allowDispatch = "allow_dispatch"
    }
}

// PairingPayload parses the commandem://pair?u=<url>&c=<code> QR contents (the
// string a scanned QR yields). Pure -> testable without the camera.
struct PairingPayload {
    let url: String
    let code: String

    init?(_ scanned: String) {
        guard let comps = URLComponents(string: scanned),
              comps.scheme == "commandem", comps.host == "pair",
              let items = comps.queryItems else { return nil }
        var u: String?
        var cc: String?
        for it in items {
            if it.name == "u" { u = it.value }
            if it.name == "c" { cc = it.value }
        }
        guard let uu = u, let code = cc, !uu.isEmpty, !code.isEmpty else { return nil }
        url = uu
        self.code = code
    }
}
