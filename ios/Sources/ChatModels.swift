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
    let provider: String?
    let title: String?
    let lastActivity: Date?
    let messages: Int
    // sourceProject/workbenchAgent are additive (mobile workbench-clutter
    // fix): present only when this session actually lives under a
    // workbench LANE's own working dir, folded into the BASE project's
    // session list because the lane itself is hidden from the Chat project
    // list. sourceProject is what must be passed to /api/session|/api/chat
    // to read or continue it (not the base project name); workbenchAgent
    // (e.g. "codex") is the small lane label the session row shows.
    // `var`, not `let`: the synthesized Decodable skips an immutable property that
    // has a default value, so these never decoded (t-0f3a22bb). They stay optional
    // and nil for an older server that omits them.
    var sourceProject: String? = nil
    var workbenchAgent: String? = nil

    /// The row title: the session's own title as plain text (it is often the
    /// first words of an agent message, so it can carry markdown), or a short
    /// id when there is none.
    var listTitle: String {
        let plain = MobilePreviewText.plain(title ?? "")
        return plain.isEmpty ? "Session \(id.prefix(6))" : plain
    }

    // The project to actually request this session from -- its own lane
    // when this came from a folded-in workbench, else the project the list
    // was requested for.
    func effectiveProject(fallback: String) -> String {
        sourceProject?.isEmpty == false ? sourceProject! : fallback
    }

    enum CodingKeys: String, CodingKey {
        case id, provider, title, messages
        case lastActivity = "last_activity"
        case sourceProject = "source_project"
        case workbenchAgent = "workbench_agent"
    }
}

struct SessionsResponse: Codable {
    let project: String
    let provider: String?
    let sessions: [ChatSession]?
}

struct ChatProviderOption: Codable, Identifiable, Equatable {
    let id: String
    let label: String
    let models: [String]
    let efforts: [String]
    let effortsByModel: [String: [String]]?
    let defaultModel: String?
    let defaultEffort: String?
    let isDefault: Bool?

    enum CodingKeys: String, CodingKey {
        case id, label, models, efforts
        case effortsByModel = "efforts_by_model"
        case defaultModel = "default_model"
        case defaultEffort = "default_effort"
        case isDefault = "is_default"
    }

    var initialModel: String {
        let value = defaultModel ?? "default"
        return models.contains(value) ? value : "default"
    }

    var initialEffort: String {
        let value = defaultEffort ?? "default"
        return effortChoices(model: initialModel).contains(value) ? value : "default"
    }

    func modelLabel(_ value: String) -> String {
        guard value == "default" else { return value }
        return "\(label) decides"
    }

    func effortLabel(_ value: String) -> String {
        guard value == "default" else {
            switch value {
            case "xhigh": return "Extra high"
            case "max": return "Max"
            case "ultra": return "Ultra"
            default: return value.capitalized
            }
        }
        return "\(label) decides"
    }

    func effortChoices(model: String) -> [String] {
        if let values = effortsByModel?[model], !values.isEmpty {
            return ["default"] + values.filter { $0 != "default" }
        }
        return efforts.isEmpty ? ["default"] : efforts
    }

    func sessionModel(_ persisted: String?) -> String? {
        guard let persisted, !persisted.isEmpty else { return nil }
        if models.contains(persisted) { return persisted }
        if id == "claude" {
            // claude's transcript stores the full model id (e.g.
            // "claude-opus-5-5" or "claude-fable-5-1"), not the short alias
            // the composer picker and /api/chat send. Match against the
            // server's OWN discovered catalog (`models`, from
            // /api/chat/options) rather than a fixed short-name list here --
            // a hard-coded ["sonnet", "opus", "haiku"] silently stopped
            // resolving the instant a new family (Fable) shipped, which is
            // the exact "model list isn't accurate" TestFlight report this
            // fixes.
            let lower = persisted.lowercased()
            if let match = models.first(where: { $0 != "default" && lower.contains($0) }) {
                return match
            }
        }
        // Neither an exact catalog match nor (for claude) an alias match
        // was found -- this build's provider/model catalog (live OR the
        // static ChatProviderOption.fallbacks it falls back to) simply
        // doesn't know about this model yet. GENERALIZED beyond claude
        // (2026-10-14 TestFlight: "the list of models doesn't update and
        // isn't accurate. I thought we had some string to use the same
        // agent and model as the desktop session"): every provider's
        // session now trusts its OWN persisted model over the local
        // catalog rather than silently collapsing the picker to "default"
        // -- a codex session on "gpt-5.1-codex-max" shows exactly that,
        // never a generic "Codex decides" the session never actually ran.
        return persisted
    }

    func sessionEffort(_ persisted: String?, model: String) -> String? {
        guard let persisted, !persisted.isEmpty else { return nil }
        // Same trust-the-session principle as sessionModel above: an effort
        // the local effortChoices(model:) list doesn't recognize (because
        // the model itself wasn't recognized, or the catalog is stale) is
        // still the session's real effort, not grounds to show "default".
        return persisted
    }

    static let fallbacks: [ChatProviderOption] = [
        .init(id: "claude", label: AgentDisplayLabels.label("claude"), models: ["default", "sonnet", "opus", "haiku"], efforts: ["default", "low", "medium", "high", "xhigh", "max"], effortsByModel: nil, defaultModel: nil, defaultEffort: nil, isDefault: true),
        .init(id: "codex", label: AgentDisplayLabels.label("codex"), models: ["default"], efforts: ["default", "low", "medium", "high", "xhigh"], effortsByModel: nil, defaultModel: nil, defaultEffort: nil, isDefault: nil),
        .init(id: "antigravity", label: AgentDisplayLabels.label("antigravity"), models: ["default"], efforts: ["default", "low", "medium", "high"], effortsByModel: nil, defaultModel: nil, defaultEffort: nil, isDefault: nil),
        .init(id: "gemini", label: AgentDisplayLabels.label("gemini"), models: ["default"], efforts: ["default"], effortsByModel: nil, defaultModel: nil, defaultEffort: nil, isDefault: nil),
        .init(id: "local", label: AgentDisplayLabels.label("local"), models: ["default"], efforts: ["default"], effortsByModel: nil, defaultModel: nil, defaultEffort: nil, isDefault: nil),
    ]
}

// ChatPickerResolution holds the picker's decisions as pure functions so the
// views only render them (and tests can fail them). Mission m-21b895f2.
enum ChatPickerResolution {
    struct Catalog: Equatable {
        let providers: [ChatProviderOption]
        // true when the server gave nothing usable and the built-in list is
        // shown instead; the UI must say so.
        let isFallback: Bool
    }

    struct State {
        let provider: ChatProviderOption
        let model: String
        let effort: String
    }

    static func catalog(from result: Result<[ChatProviderOption], Error>) -> Catalog {
        if case .success(let loaded) = result, !loaded.isEmpty {
            return Catalog(providers: loaded, isFallback: false)
        }
        return Catalog(providers: ChatProviderOption.fallbacks, isFallback: true)
    }

    // The session's own agent, never another agent's catalog. When neither
    // the catalog nor the built-ins know the id, synthesize a bare entry.
    static func provider(in providers: [ChatProviderOption], id: String) -> ChatProviderOption {
        if let found = providers.first(where: { $0.id == id }) { return found }
        if let known = ChatProviderOption.fallbacks.first(where: { $0.id == id }) { return known }
        return ChatProviderOption(id: id, label: id.capitalized, models: ["default"], efforts: ["default"],
                                  effortsByModel: nil, defaultModel: nil, defaultEffort: nil, isDefault: nil)
    }

    static func agentOptions(providers: [ChatProviderOption], providerID: String) -> [ChatProviderOption] {
        if providers.contains(where: { $0.id == providerID }) { return providers }
        return providers + [provider(in: providers, id: providerID)]
    }

    static func resolve(providers: [ChatProviderOption], providerID: String,
                        persistedModel: String?, persistedEffort: String?) -> State {
        let option = provider(in: providers, id: providerID)
        let model = option.sessionModel(persistedModel) ?? option.initialModel
        let effort = option.sessionEffort(persistedEffort, model: model) ?? option.initialEffort
        return State(provider: option, model: model, effort: effort)
    }
}

struct ChatOptionsResponse: Codable {
    let providers: [ChatProviderOption]
}

struct ChatMessage: Codable, Identifiable, Hashable {
    let role: String // user | assistant
    let text: String
    let ts: Date?
    var provider: String? = nil
    var details: [MobileChatDetail]? = nil
    var usage: MobileChatUsage? = nil
    var localID: String? = nil
    // Optional storage preserves an older payload's absent-key encoding.
    // The presentation default is zero; no missing records are fabricated.
    var earlierSteps: Int? = nil

    var earlierStepsNotice: String? {
        guard let count = earlierSteps, count > 0 else { return nil }
        return "\(count) earlier steps not shown"
    }
    // Stable identity: role+text+ts is unique enough for a transcript; a UUID
    // is minted for streamed messages that have no server id.
    var id: String { localID ?? "\(role)-\(ts?.timeIntervalSince1970 ?? 0)-\(text.hashValue)" }
}

// has_more/next_before/truncated are additive (2026-10-13, the mobile-chat-
// timeout fix): the server now returns one bounded page by default plus a
// cursor to page older history. An older build that doesn't declare these
// fields decodes the same response fine (unknown keys are ignored); this
// build decodes them as optional so a server that hasn't shipped the fix
// yet (nil has_more/next_before) still works.
struct SessionMessagesResponse: Codable {
    let project: String
    let provider: String?
    let id: String
    let model: String?
    let effort: String?
    let messages: [ChatMessage]?
    let hasMore: Bool?
    let nextBefore: Int?
    let truncated: Bool?

    enum CodingKeys: String, CodingKey {
        case project, provider, id, model, effort, messages, truncated
        case hasMore = "has_more"
        case nextBefore = "next_before"
    }
}

struct ChatSessionSnapshot: Equatable {
    let messages: [ChatMessage]
    let model: String?
    let effort: String?
    let revision: String?
    let notModified: Bool
    // Paging cursor (see SessionMessagesResponse above). Not yet wired to a
    // "load older messages" gesture in ChatView -- there was no existing
    // paging UI to extend, and this fix is scoped to the timeout. The data
    // is here for that follow-up.
    var hasMore: Bool = false
    var nextBefore: Int? = nil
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
    let runID: String?
    let createdAt: Date

    enum CodingKeys: String, CodingKey {
        case id, project, tool, preview, diff, pattern, kind
        case runID = "run_id"
        case createdAt = "created_at"
    }
}

struct ApprovalsResponse: Codable {
    let approvals: [RemoteApproval]
    let count: Int
}

// The phone consumes the same normalized rows as `commandem inbox --json`.
// The action string is explanatory only: mutations go through typed endpoints,
// never by asking the phone to execute the server-provided command text.
struct RemoteInboxItem: Codable, Identifiable, Hashable {
    let kind: String
    let urgency: Int
    let project: String
    let title: String
    let detail: String?
    let ref: String
    let action: String
    let url: String?
    let age: String?
    let created: Date?
    let node: String?
    let risk: Int?
    let riskWhy: String?

    var id: String { "\(kind):\(node ?? "local"):\(ref)" }

    enum CodingKeys: String, CodingKey {
        case kind, urgency, project, title, detail, ref, action, url, age, created, node, risk
        case riskWhy = "risk_why"
    }
}

struct InboxResponse: Codable {
    let items: [RemoteInboxItem]
    let total: Int
    let byKind: [String: Int]

    enum CodingKeys: String, CodingKey {
        case items, total
        case byKind = "by_kind"
    }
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
    var provider: String? = nil
    var role: String? = nil
    var toolId: String? = nil
    var filePath: String? = nil
    var toolError: Bool? = nil
    var failureKind: String? = nil
    var usageReported: Bool? = nil
    var promptTokens: Int? = nil
    var outputTokens: Int? = nil
    var contextWindow: Int? = nil
    var costUSD: Double? = nil
    var capabilities: [String]? = nil
    var userMessageID: String? = nil
    var turnID: String? = nil
    // Live summaries use the same additive counts as saved messages.
    var stepCount: Int? = nil
    var earlierSteps: Int? = nil

    enum CodingKeys: String, CodingKey {
        case event, text, message, tool, pattern, provider, role, capabilities
        case stepCount, earlierSteps
        case userMessageID = "user_message_id"
        case turnID = "turn_id"
        case sessionId = "session_id"
        case toolInput = "tool_input"
        case confirmId = "confirm_id"
        case toolId = "tool_id"
        case filePath = "file_path"
        case toolError = "tool_error"
        case failureKind = "failure_kind"
        case usageReported = "usage_reported"
        case promptTokens = "prompt_tokens"
        case outputTokens = "output_tokens"
        case contextWindow = "context_window"
        case costUSD = "cost_usd"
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

// PairingPayload parses the commandem://pair?u=<url>&c=<code>[&pin=sha256/<base64>]
// QR contents (the string a scanned QR yields). `pin` is the SHA-256 of the
// Mac certificate's public key; it is optional so a QR from a Mac that
// predates pins still pairs. Pure -> testable without the camera.
struct PairingPayload {
    let url: String
    let code: String
    let pin: TransportPin?

    init?(_ scanned: String) {
        guard let comps = URLComponents(string: scanned),
              comps.scheme == "commandem", comps.host == "pair",
              let items = comps.queryItems else { return nil }
        var u: String?
        var cc: String?
        var rawPin: String?
        for it in items {
            if it.name == "u" { u = it.value }
            if it.name == "c" { cc = it.value }
            if it.name == "pin" { rawPin = it.value }
        }
        guard let uu = u, let code = cc, !uu.isEmpty, !code.isEmpty else { return nil }
        // A pin that is present but unreadable fails the scan: pairing
        // without it would silently drop the protection the Mac asked for.
        if let rawPin, !rawPin.isEmpty {
            guard let parsed = TransportPin(rawPin) else { return nil }
            pin = parsed
        } else {
            pin = nil
        }
        url = uu
        self.code = code
    }
}


/// Agent display names. Mirrors contract/agent_display.json (the Go catalog's
/// words); AgentDisplayContractTests fails when any id drifts from it, so edit
/// the contract first, then this table.
enum AgentDisplayLabels {
    static let table: [String: String] = [
        "claude": "Claude",
        "codex": "Codex",
        "gemini": "Gemini",
        "antigravity": "Antigravity",
        "goose": "Goose",
        "local": "Local",
        "grok": "Grok Build (experimental)",
        "muse": "Meta Muse (experimental)",
    ]

    static func label(_ id: String) -> String { table[id] ?? id }
}
