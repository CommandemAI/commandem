import Foundation
import Combine
import AgentCatalogContract

/// Go declarations and local discovery own choices; persisted selections stay intact.
@MainActor final class ClaudeModelCatalog: ObservableObject {
    static let shared = ClaudeModelCatalog()
    @Published private(set) var revision = 0
    private var refreshing = false
    private var lastRefresh: Date?
    private final class Cache: @unchecked Sendable {
        let lock = NSLock()
        var labels: [String: String] = [:]
        var declaredLabels: [String: String] = [:]
        var declared: [String] = []
        var discovered: [String] = []
        var available = false
    }
    private nonisolated static let cache = Cache()
    nonisolated static var choices: [String] {
        cache.lock.lock(); defer { cache.lock.unlock() }
        var seen = Set<String>()
        return (["default"] + cache.declared + cache.discovered).filter { seen.insert($0).inserted }
    }
    nonisolated static func label(_ alias: String) -> String? {
        cache.lock.lock(); defer { cache.lock.unlock() }
        return cache.labels[alias] ?? cache.declaredLabels[alias] ?? (cache.available ? alias : nil)
    }
    @discardableResult func acceptDeclaration(_ data: Data) -> Bool {
        guard AgentCatalogDiscovery.arguments(from: data, selectedID: "claude") != nil,
              let wire = try? JSONDecoder().decode(AgentCatalogResponse.self, from: data),
              let entry = wire.catalog?.first(where: { $0.id == "claude" }),
              let models = entry.models.`static` else { return false }
        Self.cache.lock.lock()
        Self.cache.declared = models.map(\.id)
        Self.cache.declaredLabels = Dictionary(uniqueKeysWithValues: models.map { ($0.id, $0.label) })
        Self.cache.lock.unlock()
        revision += 1
        return true
    }
    @discardableResult func accept(_ data: Data) -> Bool {
        struct Target: Decodable { let id: String; let name: String }
        struct Entry: Decodable { let id: String }
        struct Wire: Decodable { let alias_targets: [String: Target]?; let catalog: [Entry]? }
        guard data.count <= 1_048_576, let wire = try? JSONDecoder().decode(Wire.self, from: data),
              (wire.alias_targets ?? [:]).count <= 256, (wire.catalog ?? []).count <= 256 else { return false }
        var labels: [String: String] = [:]
        var models: [String] = []
        var seen = Set<String>()
        for entry in wire.catalog ?? [] {
            guard !entry.id.isEmpty, entry.id.utf8.count <= 256,
                  entry.id.trimmingCharacters(in: .whitespacesAndNewlines) == entry.id,
                  !entry.id.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains),
                  seen.insert(entry.id).inserted else { return false }
            models.append(entry.id)
        }
        for (alias, target) in wire.alias_targets ?? [:] {
            guard !alias.isEmpty, alias.utf8.count <= 128, !target.id.isEmpty, target.id.utf8.count <= 256,
                  !target.id.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains),
                  target.name.utf8.count <= 256,
                  !target.name.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) else { return false }
            labels[alias] = target.name.isEmpty ? target.id : target.name
        }
        Self.cache.lock.lock(); Self.cache.labels = labels; Self.cache.discovered = models
        Self.cache.available = wire.alias_targets != nil || !models.isEmpty
        Self.cache.lock.unlock()
        revision += 1
        return true
    }
    typealias Runner = @MainActor (String, [String]) async -> CommandemExec.Result
    func refresh(commandemPath: String?, force: Bool = false, runner: Runner? = nil) async {
        guard let commandemPath, !refreshing else { return }
        if !force, let lastRefresh, Date().timeIntervalSince(lastRefresh) < 60 { return }
        refreshing = true; lastRefresh = Date()
        defer { refreshing = false }
        let capture: Runner = runner ?? { path, arguments in
            await CommandemExec.capture(commandemPath: path, arguments)
        }
        let declaration = await capture(commandemPath, ["clis", "--catalog", "--json"])
        guard declaration.ok, acceptDeclaration(Data(declaration.output.utf8)) else {
            Self.cache.lock.lock(); Self.cache.declared = []; Self.cache.declaredLabels = [:]
            Self.cache.discovered = []; Self.cache.lock.unlock()
            revision += 1
            return
        }
        let result = await capture(commandemPath, ["model", "--agent", "claude", "--json"])
        if result.ok { _ = accept(Data(result.output.utf8)) }
    }
}
