import Foundation

// The read-only Bots screen: GET /api/bots, the squadron templates (shipped
// and the owner's own) and the Loadout names, the same list the web Bots
// screen draws (web/src/screens/BotsScreen.tsx). Templates and Loadouts are
// authored on the Mac; nothing here writes. A failed read never looks like an
// empty list, and an unreadable Loadouts file never hides the templates.

struct BotTemplate: Codable, Equatable {
    var name: String
    var description: String?
    var version: Int
    var builtin: Bool
    var shadowsBuiltin: Bool?

    enum CodingKeys: String, CodingKey {
        case name, description, version, builtin
        case shadowsBuiltin = "shadows_builtin"
    }

    init(name: String, description: String? = nil, version: Int, builtin: Bool, shadowsBuiltin: Bool? = nil) {
        self.name = name
        self.description = description
        self.version = version
        self.builtin = builtin
        self.shadowsBuiltin = shadowsBuiltin
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        description = try c.decodeIfPresent(String.self, forKey: .description)
        version = try c.decodeIfPresent(Int.self, forKey: .version) ?? 0
        builtin = try c.decodeIfPresent(Bool.self, forKey: .builtin) ?? false
        shadowsBuiltin = try c.decodeIfPresent(Bool.self, forKey: .shadowsBuiltin)
    }
}

struct BotLoadout: Codable, Equatable {
    var id: String
    var name: String
    var builtIn: Bool?
    var agent: String?

    enum CodingKeys: String, CodingKey {
        case id, name, agent
        case builtIn = "built_in"
    }

    init(id: String, name: String, builtIn: Bool? = nil, agent: String? = nil) {
        self.id = id
        self.name = name
        self.builtIn = builtIn
        self.agent = agent
    }

    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        id = try c.decodeIfPresent(String.self, forKey: .id) ?? ""
        name = try c.decodeIfPresent(String.self, forKey: .name) ?? ""
        builtIn = try c.decodeIfPresent(Bool.self, forKey: .builtIn)
        agent = try c.decodeIfPresent(String.self, forKey: .agent)
    }
}

struct BotsResponse: Codable, Equatable {
    var templates: [BotTemplate]
    var loadouts: [BotLoadout]
    var loadoutsError: String?

    enum CodingKeys: String, CodingKey {
        case templates, loadouts
        case loadoutsError = "loadouts_error"
    }

    init(templates: [BotTemplate], loadouts: [BotLoadout], loadoutsError: String? = nil) {
        self.templates = templates
        self.loadouts = loadouts
        self.loadoutsError = loadoutsError
    }

    // Go writes a nil slice as null and may add fields later; decode leniently.
    init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        templates = try c.decodeIfPresent([BotTemplate].self, forKey: .templates) ?? []
        loadouts = try c.decodeIfPresent([BotLoadout].self, forKey: .loadouts) ?? []
        loadoutsError = try c.decodeIfPresent(String.self, forKey: .loadoutsError)
    }
}

/// Where the read stands. `stale` is a failed refresh over an older list.
enum MobileBotsPhase: Equatable {
    case loading, failed, ok, stale
}

struct MobileBotTemplateRow: Equatable {
    var name: String
    var versionLine: String
    /// "Built-in" or "Yours".
    var badge: String
    var description: String?
}

struct MobileBotLoadoutRow: Equatable {
    var id: String
    var name: String
    /// "Built-in" for a shipped Loadout, nil otherwise.
    var badge: String?
}

/// The owner-approved product vocabulary (Mission m-004f079c Stage 6). Screens
/// take concept words from here; MobileBotsTests asserts each pair equals
/// contract/vocab.json concept_labels.
enum MobileConceptLabels {
    static let all: [String: (singular: String, plural: String)] = [
        "account": ("Account", "Accounts"), "profile": ("Profile", "Profiles"),
        "persona": ("Persona", "Personas"), "guardrails": ("Guardrails", "Guardrails"),
        "member": ("Member", "Members"), "squadron_template": ("Squadron template", "Squadron templates"),
        "tier": ("Tier", "Tiers"), "loadout": ("Loadout", "Loadouts"),
        "standing_squadron": ("Admiral's Guard", "Admiral's Guards"),
    ]
    static let templatesPlural = "Squadron templates"
    static let loadoutsPlural = "Loadouts"
}

/// The screen's pure model: it only words what the server sent.
struct MobileBotsScreen: Equatable {
    /// The screen title and the Fleet link label; asserted equal to
    /// contract/vocab.json web_screen_labels.bots by MobileBotsTests.
    static let title = "Bots"
    static let templatesHeading = MobileConceptLabels.templatesPlural
    static let loadoutsHeading = MobileConceptLabels.loadoutsPlural
    static let readOnlyNote =
        "Read-only. \(MobileConceptLabels.templatesPlural) and \(MobileConceptLabels.loadoutsPlural) are authored on the Mac."

    var data: BotsResponse?
    var error: String?

    var phase: MobileBotsPhase {
        if data != nil { return error == nil ? .ok : .stale }
        return error == nil ? .loading : .failed
    }

    var hasData: Bool { data != nil }

    var failureMessage: String? {
        phase == .failed ? "Could not reach your Mac: \(error ?? "")" : nil
    }

    var staleMessage: String? {
        phase == .stale ? "The last refresh failed (\(error ?? "")). Showing the last list that was read." : nil
    }

    var templateRows: [MobileBotTemplateRow] {
        (data?.templates ?? []).map { t in
            let badge = t.builtin ? "Built-in" : "Yours"
            let shadow = t.shadowsBuiltin == true ? " (replaces the built-in)" : ""
            let note = t.description.flatMap { $0.isEmpty ? nil : $0 }
            return MobileBotTemplateRow(name: t.name, versionLine: "Version \(t.version) · \(badge)\(shadow)",
                                        badge: badge, description: note)
        }
    }

    var loadoutRows: [MobileBotLoadoutRow] {
        (data?.loadouts ?? []).map {
            MobileBotLoadoutRow(id: $0.id.isEmpty ? $0.name : $0.id, name: $0.name,
                                badge: $0.builtIn == true ? "Built-in" : nil)
        }
    }

    var templatesEmptyMessage: String? {
        guard let data, data.templates.isEmpty else { return nil }
        return "No \(MobileConceptLabels.templatesPlural.lowercased()) yet."
    }

    var loadoutsEmptyMessage: String? {
        guard let data else { return nil }
        if let reason = data.loadoutsError, !reason.isEmpty { return "\(MobileConceptLabels.loadoutsPlural) could not be read: \(reason)" }
        return data.loadouts.isEmpty ? "No \(MobileConceptLabels.loadoutsPlural) yet." : nil
    }
}

@MainActor
final class MobileBotsModel: ObservableObject {
    @Published private(set) var data: BotsResponse?
    @Published private(set) var error: String?

    var screen: MobileBotsScreen { MobileBotsScreen(data: data, error: error) }

    func refresh(_ fetch: () async throws -> BotsResponse) async {
        do {
            let next = try await fetch()
            guard !Task.isCancelled else { return }
            data = next
            error = nil
        } catch {
            guard !Task.isCancelled, !(error is CancellationError) else { return }
            self.error = MobileReadFailure.reason(for: error)
        }
    }
}
