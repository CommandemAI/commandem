import Foundation

/// Presentation from already-observed catalog and turn data. Never discovers a
/// server, probes a model, reads a transcript, or writes a preference.
struct LocalModelTabIdentity: Equatable, Sendable {
    let model: String?
    let server: String?
    let tier: String?
    var serverUnavailable = false
    /// False when the model comes only from the user's configuration and the
    /// local server has not confirmed it (catalog not loaded, or it does not list it).
    var confirmed = true

    static let unconfirmedNote = "selected; not yet confirmed by the local server"

    var title: String { model ?? "Local (no model)" }
    var tooltip: String {
        let base = baseTooltip
        return model != nil && !confirmed ? base + " (" + Self.unconfirmedNote + ")" : base
    }
    private var baseTooltip: String {
        if let model {
            guard let server else {
                return "Local model · \(model) · server unknown · \(tier ?? "unknown") tier. Server details are not yet available from the local catalog."
            }
            if serverUnavailable {
                return "Local model · \(model) · server availability unknown · \(tier ?? "unknown") tier. Last catalog: the local model server was unreachable at \(server). Refresh models to update server details."
            }
            return "Local model · \(model) · served by \(server) · \(tier ?? "unknown") tier"
        }
        guard let server else { return "Local (no model). No local server is known. Choose a server in Agents & Models settings." }
        if serverUnavailable { return "Local (no model). Last catalog: the local model server is unreachable at \(server). Refresh models after starting it." }
        return "Local (no model). No local model is selected or available on \(server)."
    }
    var pickerSubtitle: String? {
        // Only a model the server confirmed, on a server that was reachable at the
        // last catalog, may be advertised as "<model> on <server>".
        guard let model, let server, confirmed, !serverUnavailable else { return nil }
        return "\(model) on \(server). No sign-in."
    }
}

/// The synchronous menu/@-suggestion seam also runs off the main actor. Publish
/// immutable, bounded snapshots on catalog completion and session events only.
final class LocalModelTabCache: @unchecked Sendable {
    static let shared = LocalModelTabCache()
    private struct Catalog {
        var server: String?
        var defaultModel: String?
        var tiers: [String: String] = [:]
        var serverUnavailable = false
        var hasModels = false
        var models: Set<String> = []
    }
    private let lock = NSLock()
    private var catalog = Catalog()
    private var reported: [Data: String] = [:]

    private static func token(_ value: String?) -> String? {
        guard let value, value.utf8.prefix(513).count <= 512 else { return nil }
        let trimmed = value.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed != "default",
              !trimmed.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) else { return nil }
        return trimmed
    }

    func replace(_ value: ChatProviderModels.LocalCatalog) {
        var next = Catalog()
        // Server attribution never includes credentials, query, or path tokens.
        if let raw = value.server, raw.utf8.prefix(2049).count <= 2048,
           var url = URLComponents(string: raw), url.scheme.map({ ["http", "https"].contains($0) }) == true,
           url.host?.isEmpty == false {
            url.user = nil; url.password = nil; url.query = nil; url.fragment = nil; url.path = ""
            next.server = url.string
        }
        let models = value.models.prefix(1024).compactMap(Self.token)
        next.serverUnavailable = !["ready", "no_models"].contains(value.state)
        next.hasModels = value.state == "ready" && !models.isEmpty
        next.models = Set(models)
        next.defaultModel = value.evidence.prefix(1024).first(where: { $0.isDefault && models.contains($0.model) })?.model
            ?? models.first
        for row in value.evidence.prefix(1024) {
            if let model = Self.token(row.model), let tier = Self.token(row.tier), tier.utf8.count <= 32 {
                next.tiers[model] = tier
            }
        }
        lock.lock(); catalog = next; lock.unlock()
    }

    func identity(configured: String = "default", reported actual: String = "", namespace: String? = nil) -> LocalModelTabIdentity {
        lock.lock()
        let snapshot = catalog
        let last = namespace.flatMap { reported[Data($0.utf8)] }
        lock.unlock()
        // Precedence: a model a turn reported, then the user's configured
        // model (named even before the catalog loads, so a selection is never
        // dropped), then the catalog's default when a usable catalog exists.
        let observed = Self.token(actual) ?? last
        let loaded = snapshot.server != nil && snapshot.hasModels
        let model = observed ?? Self.token(configured) ?? (loaded ? snapshot.defaultModel : nil)
        let confirmed = observed != nil || (loaded && model.map { snapshot.models.contains($0) } == true)
        return LocalModelTabIdentity(model: model,
                                     server: snapshot.server,
                                     tier: snapshot.hasModels ? model.flatMap { snapshot.tiers[$0] } : nil,
                                     serverUnavailable: snapshot.serverUnavailable,
                                     confirmed: confirmed)
    }

    func record(model: String, namespace: String) {
        guard !namespace.isEmpty, let model = Self.token(model) else { return }
        lock.lock()
        let key = Data(namespace.utf8)
        if reported[key] == nil, reported.count >= 1024, let oldest = reported.keys.first { reported.removeValue(forKey: oldest) }
        reported[key] = model
        lock.unlock()
    }

    func forget(namespace: String) {
        lock.lock(); reported.removeValue(forKey: Data(namespace.utf8)); lock.unlock()
    }
}
