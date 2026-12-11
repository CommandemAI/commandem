import Foundation
import Combine
import AgentCatalogContract
import Darwin

struct ClaudeModelCatalogueSnapshot: Codable, Sendable, Equatable {
    var schemaVersion = 1
    var provider = "claude"
    var account = "default"
    var fetchedAt = Date()
    var declared: [String] = []
    var declaredLabels: [String: String] = [:]
    var discovered: [String] = []
    var labels: [String: String] = [:]
    var available = false
    enum CodingKeys: String, CodingKey {
        case schemaVersion = "schema_version"
        case provider, account, fetchedAt, declared, declaredLabels, discovered, labels, available
    }
}

/// Built-in aliases are always available; passive discovery only adds choices.
@MainActor final class ClaudeModelCatalog: ObservableObject {
    static let shared = ClaudeModelCatalog(persistenceEnabled: true)
    nonisolated static let builtInChoices = ["default", "opus", "fable", "sonnet", "haiku"]
    @Published private(set) var revision = 0
    private var refreshing: Set<String> = []
    private var lastRefresh: [String: Date] = [:]
    private var loaded: Set<String> = []
    private var failures: [String: String] = [:]
    private var storageDirectory: URL?
    private var persistenceEnabled: Bool
    private var generation: UInt64 = 0

    typealias Snapshot = ClaudeModelCatalogueSnapshot
    private final class Cache: @unchecked Sendable {
        let lock = NSLock()
        var entries: [String: Snapshot] = [:]
        // Entries are shared across catalogue instances, so their live origin
        // must be shared too. Wall-clock timestamps cannot establish origin.
        var liveAccounts: Set<String> = []
    }
    private nonisolated static let cache = Cache()
    init(storageDirectory: URL? = nil, persistenceEnabled: Bool = false) {
        self.storageDirectory = storageDirectory
        self.persistenceEnabled = persistenceEnabled || storageDirectory != nil
    }
    nonisolated private static func cached(_ account: String) -> Snapshot {
        cache.lock.lock(); defer { cache.lock.unlock() }
        return cache.entries[account] ?? Snapshot(account: account)
    }
    private enum Source: Equatable { case declaration, live, disk }
    private func install(_ value: Snapshot, source: Source = .declaration) {
        Self.cache.lock.lock()
        let old = Self.cache.entries[value.account] ?? Snapshot(account: value.account)
        if source == .disk {
            // Recheck after the asynchronous read, under the same lock as the
            // entry. A live result may have arrived while disk was loading.
            guard !Self.cache.liveAccounts.contains(value.account),
                  value.fetchedAt <= Date(),
                  !old.available || value.fetchedAt > old.fetchedAt else {
                Self.cache.lock.unlock()
                return
            }
        }
        if source == .live { Self.cache.liveAccounts.insert(value.account) }
        Self.cache.entries[value.account] = value
        Self.cache.lock.unlock()
        func presented(_ entry: Snapshot) -> ([String], [String: String]) {
            var seen = Set<String>()
            let choices = (Self.builtInChoices + entry.declared + entry.discovered).filter { seen.insert($0).inserted }
            let labels = Dictionary(uniqueKeysWithValues: choices.map { id in
                (id, entry.labels[id] ?? (Self.builtInChoices.contains(id) ? "" : entry.declaredLabels[id] ?? ""))
            })
            return (choices, labels)
        }
        let before = presented(old), after = presented(value)
        if before.0 != after.0 || before.1 != after.1 { revision &+= 1 }
    }
    nonisolated static var choices: [String] { choices(account: "default") }
    nonisolated static func choices(account: String) -> [String] {
        let entry = cached(account)
        var seen = Set<String>()
        return (builtInChoices + entry.declared + entry.discovered).filter { seen.insert($0).inserted }
    }
    nonisolated static func knownAccounts() -> [String] {
        cache.lock.lock()
        let keys = cache.entries.values.filter {
            $0.available || !$0.discovered.isEmpty || !$0.declared.isEmpty
        }.map(\.account)
        cache.lock.unlock()
        var out: [String] = []
        if keys.contains("default") { out.append("default") }
        for k in keys.sorted() where k != "default" && !out.contains(k) { out.append(k) }
        return out.isEmpty ? ["default"] : out
    }
    nonisolated static func discoveredOrDeclared(account: String) -> [String] {
        let entry = cached(account)
        var seen = Set<String>()
        return (entry.declared + entry.discovered).filter { seen.insert($0).inserted }
    }
    nonisolated static func labels(account: String) -> [String: String] {
        let entry = cached(account)
        return entry.declaredLabels.merging(entry.labels) { _, live in live }
    }
    nonisolated static func explicitlyOffers(_ model: String, account: String) -> Bool {
        let entry = cached(account)
        let all = entry.declared + entry.discovered
        if all.contains(where: { $0.caseInsensitiveCompare(model) == .orderedSame }) { return true }
        let allLabels = labels(account: account)
        return allLabels.values.contains(where: { $0.caseInsensitiveCompare(model) == .orderedSame })
    }
    nonisolated static func label(_ alias: String, account: String = "default") -> String? {
        let entry = cached(account)
        // Only an observed alias target can claim the alias's current version.
        if builtInChoices.contains(alias) { return entry.labels[alias] }
        return entry.labels[alias] ?? entry.declaredLabels[alias]
    }
    func status(account: String = "default") -> String? {
        let value = Self.cached(account)
        if let failure = failures[account] {
            return failure + (value.available ? " Showing cached model choices." : " Showing built-in models.")
        }
        guard value.available, Date().timeIntervalSince(value.fetchedAt) >= 60 else { return nil }
        return "Saved model catalogue; refreshing when opened."
    }
    func isRefreshing(account: String = "default") -> Bool { refreshing.contains(account) }

    private nonisolated static func valid(_ value: String, limit: Int = 256) -> Bool {
        !value.isEmpty && value.utf8.count <= limit && value.trimmingCharacters(in: .whitespacesAndNewlines) == value &&
            !value.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains)
    }
    private nonisolated static func declaration(_ data: Data) -> ([String], [String: String])? {
        guard data.count <= 1_048_576,
              AgentCatalogDiscovery.arguments(from: data, selectedID: "claude") != nil,
              let wire = try? JSONDecoder().decode(AgentCatalogResponse.self, from: data),
              let models = wire.catalog?.first(where: { $0.id == "claude" })?.models.`static`,
              models.count <= 256, Set(models.map(\.id)).count == models.count,
              models.allSatisfy({ valid($0.id) && ($0.label.isEmpty || valid($0.label)) }) else { return nil }
        return (models.map(\.id), Dictionary(models.map { ($0.id, $0.label.isEmpty ? $0.id : $0.label) }, uniquingKeysWith: { first, _ in first }))
    }
    @discardableResult func acceptDeclaration(_ data: Data) -> Bool {
        guard let (models, labels) = Self.declaration(data) else { return false }
        var value = Self.cached("default"); value.declared = models; value.declaredLabels = labels
        install(value); return true
    }
    private nonisolated static func discovery(_ data: Data, account: String) -> ([String], [String: String])? {
        struct Target: Decodable { let id: String; let name: String }
        struct Entry: Decodable { let id: String }
        struct Wire: Decodable {
            let agent: String?; let account: String?
            let alias_targets: [String: Target]?; let catalog: [Entry]?; let models: [String]?
        }
        guard data.count <= 1_048_576, let wire = try? JSONDecoder().decode(Wire.self, from: data),
              wire.agent == nil || wire.agent == "claude",
              wire.account == nil || wire.account == account,
              wire.alias_targets != nil || wire.catalog != nil || wire.models != nil,
              (wire.alias_targets ?? [:]).count <= 256,
              (wire.catalog ?? []).count <= 256, (wire.models ?? []).count <= 256 else { return nil }
        let catalogIDs = (wire.catalog ?? []).map(\.id)
        guard Set(catalogIDs).count == catalogIDs.count,
              Set(wire.models ?? []).count == (wire.models ?? []).count else { return nil }
        var models: [String] = []; var seen = Set<String>(); var labels: [String: String] = [:]
        for id in (wire.catalog ?? []).map(\.id) + (wire.models ?? []) {
            guard valid(id) else { return nil }
            if seen.insert(id).inserted { models.append(id) }
        }
        for (alias, target) in wire.alias_targets ?? [:] {
            guard valid(alias, limit: 128), valid(target.id), target.name.utf8.count <= 256,
                  !target.name.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) else { return nil }
            labels[alias] = target.name.isEmpty ? target.id : target.name
        }
        guard !models.isEmpty || !labels.isEmpty else { return nil }
        return (models, labels)
    }
    @discardableResult func accept(_ data: Data, account: String = "default") -> Bool {
        guard let (models, labels) = Self.discovery(data, account: account) else { return false }
        var value = Self.cached(account); value.discovered = models; value.labels = labels
        value.available = true; value.fetchedAt = Date(); install(value, source: .live); return true
    }
    typealias Runner = @MainActor (String, [String]) async -> CommandemExec.Result
    func loadPersisted(account: String = "default") async {
        guard persistenceEnabled, !loaded.contains(account) else { return }
        loaded.insert(account)
        let directory = storageDirectory
        let ticket = generation
        do {
            let stored = try await Task.detached(priority: .utility) {
                try ClaudeModelCatalogDisk.load(directory: directory, account: account)
            }.value
            guard generation == ticket else { return }
            if let stored { install(stored, source: .disk) }
        } catch { guard generation == ticket else { return }; failures[account] = "Model catalogue cache unavailable: \(error.localizedDescription)" }
    }
    func refresh(commandemPath: String?, account: String = "default", force: Bool = false, runner: Runner? = nil) async {
        guard let commandemPath, !commandemPath.isEmpty, !refreshing.contains(account) else { return }
        let existing = Self.cached(account)
        if !force, existing.available, let last = lastRefresh[account], Date().timeIntervalSince(last) < 60 { return }
        refreshing.insert(account)
        let ticket = generation
        await loadPersisted(account: account)
        guard generation == ticket else { return }
        let capture: Runner = runner ?? { path, arguments in await CommandemExec.capture(commandemPath: path, arguments) }
        let declaration = await capture(commandemPath, ["clis", "--catalog", "--json"])
        var arguments = ["model", "--agent", "claude", "--json"]
        if account != "default", !account.isEmpty { arguments += ["--account", account] }
        let result: CommandemExec.Result
        if declaration.ok, Self.declaration(Data(declaration.output.utf8)) != nil {
            result = await capture(commandemPath, arguments)
        } else { result = .init(ok: false, output: "", stderr: "Model declaration unavailable", exitCode: 1) }
        guard generation == ticket else { return }
        guard !Task.isCancelled, declaration.ok,
              let (declared, declaredLabels) = Self.declaration(Data(declaration.output.utf8)), result.ok,
              let (discovered, labels) = Self.discovery(Data(result.output.utf8), account: account) else {
            refreshing.remove(account); failures[account] = "Could not refresh models."
            return
        }
        var value = Snapshot(account: account)
        value.declared = declared; value.declaredLabels = declaredLabels; value.discovered = discovered
        value.labels = labels; value.available = true; value.fetchedAt = Date()
        let directory = storageDirectory
        var saveFailure: String?
        do {
            if persistenceEnabled {
                let saving = value
                try await Task.detached(priority: .utility) { try ClaudeModelCatalogDisk.save(saving, directory: directory) }.value
            }
        } catch { saveFailure = "Could not save model catalogue: \(error.localizedDescription)" }
        guard generation == ticket else { return }
        failures[account] = saveFailure
        lastRefresh[account] = Date(); refreshing.remove(account); install(value, source: .live)
    }

    /// Exact test restoration includes cache contents, refresh timing and store routing.
    struct FixtureState: Equatable {
        fileprivate var entries: [String: Snapshot]
        fileprivate var liveAccounts: Set<String>
        fileprivate var refresh: [String: Date]
        fileprivate var loaded: Set<String>
        fileprivate var failures: [String: String]
        fileprivate var revision: Int
        fileprivate var directory: URL?
        fileprivate var persistenceEnabled: Bool
        fileprivate var refreshing: Set<String>
    }
    func snapshotForTesting() -> FixtureState {
        Self.cache.lock.lock()
        let entries = Self.cache.entries, liveAccounts = Self.cache.liveAccounts
        Self.cache.lock.unlock()
        return .init(entries: entries, liveAccounts: liveAccounts, refresh: lastRefresh, loaded: loaded, failures: failures,
                     revision: revision, directory: storageDirectory, persistenceEnabled: persistenceEnabled, refreshing: refreshing)
    }
    func resetForTesting(directory: URL?) {
        Self.cache.lock.lock(); Self.cache.entries = [:]; Self.cache.liveAccounts = []; Self.cache.lock.unlock()
        generation &+= 1; refreshing = []
        lastRefresh = [:]; loaded = []; failures = [:]; storageDirectory = directory
        persistenceEnabled = directory != nil; revision &+= 1
    }
    func restoreForTesting(_ value: FixtureState) {
        Self.cache.lock.lock()
        Self.cache.entries = value.entries; Self.cache.liveAccounts = value.liveAccounts
        Self.cache.lock.unlock()
        lastRefresh = value.refresh; loaded = value.loaded; failures = value.failures
        generation &+= 1; refreshing = value.refreshing
        storageDirectory = value.directory; persistenceEnabled = value.persistenceEnabled; revision = value.revision
    }
}

/// Passive catalogue state only. No I/O occurs in choices, labels or menu building.
enum ClaudeModelCatalogDisk {
    enum CacheError: LocalizedError {
        case refused(String)
        var errorDescription: String? { if case let .refused(message) = self { return message }; return nil }
    }
    static func fileURL(directory: URL?, account: String) -> URL {
        let key = Data(account.utf8).base64EncodedString().replacingOccurrences(of: "/", with: "_")
        return (directory ?? CommandemSupportDir.resolve()).appendingPathComponent("claude-models-\(key).json")
    }
    private static func locked<T>(directory: URL?, account: String, body: (URL) throws -> T) throws -> T {
        let url = fileURL(directory: directory, account: account)
        try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let descriptor = open(url.path + ".lock", O_RDWR | O_CREAT | O_CLOEXEC | O_NOFOLLOW, mode_t(0o600))
        guard descriptor >= 0 else { throw CacheError.refused("cannot open catalogue lock") }
        defer { close(descriptor) }
        var lockInfo = stat()
        guard fstat(descriptor, &lockInfo) == 0, (lockInfo.st_mode & S_IFMT) == S_IFREG, lockInfo.st_nlink == 1 else {
            throw CacheError.refused("unsafe catalogue lock")
        }
        guard flock(descriptor, LOCK_EX | LOCK_NB) == 0 else { throw CacheError.refused("catalogue cache is busy") }
        defer { flock(descriptor, LOCK_UN) }
        return try body(url)
    }
    private static func bytes(_ url: URL) throws -> Data? {
        let fd = open(url.path, O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
        if fd < 0 {
            if errno == ENOENT { return nil }
            throw CacheError.refused("cannot read catalogue cache")
        }
        defer { close(fd) }
        var info = stat(); guard fstat(fd, &info) == 0, (info.st_mode & S_IFMT) == S_IFREG,
                                 info.st_size <= 1_048_576 else { throw CacheError.refused("unsafe or oversized catalogue cache") }
        var data = Data(); var buffer = [UInt8](repeating: 0, count: 8192)
        while true {
            let count = buffer.withUnsafeMutableBytes { pointer in
                Darwin.read(fd, pointer.baseAddress, pointer.count)
            }
            if count < 0 { if errno == EINTR { continue }; throw CacheError.refused("cannot read catalogue cache") }
            if count == 0 { return data }
            data.append(contentsOf: buffer.prefix(count))
            guard data.count <= 1_048_576 else { throw CacheError.refused("oversized catalogue cache") }
        }
    }
    private static func inspect(_ data: Data, account: String) throws -> ClaudeModelCatalog.Snapshot {
        if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
           let version = object["schema_version"] as? Int, version > 1 {
            throw CacheError.refused("catalogue uses a newer schema; update Commandem before writing it")
        }
        guard let value = try? JSONDecoder().decode(ClaudeModelCatalog.Snapshot.self, from: data),
              value.schemaVersion == 1, value.provider == "claude", value.account == account,
              value.declared.count <= 256, value.discovered.count <= 512,
              value.labels.count <= 256, value.declaredLabels.count <= 256,
              [value.labels, value.declaredLabels].allSatisfy({ labels in
                  labels.allSatisfy { key, label in
                      !key.isEmpty && key.utf8.count <= 256 && !label.isEmpty && label.utf8.count <= 256 &&
                          !key.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) &&
                          !label.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains)
                  }
              }),
              (value.declared + value.discovered).allSatisfy({ !$0.isEmpty && $0.utf8.count <= 256 && !$0.unicodeScalars.contains(where: CharacterSet.controlCharacters.contains) }) else {
            throw CacheError.refused("invalid catalogue cache")
        }
        return value
    }
    private static func preserveCorrupt(_ data: Data, url: URL) throws {
        let evidence = url.appendingPathExtension("corrupt-" + UUID().uuidString)
        try write(data, to: evidence, replace: false)
        guard unlink(url.path) == 0 else { throw CacheError.refused("cannot preserve invalid catalogue cache") }
    }
    static func load(directory: URL?, account: String) throws -> ClaudeModelCatalog.Snapshot? {
        try locked(directory: directory, account: account) { url in
            guard let data = try bytes(url) else { return nil }
            do { return try inspect(data, account: account) }
            catch {
                if let object = try? JSONSerialization.jsonObject(with: data) as? [String: Any],
                   (object["schema_version"] as? Int ?? 0) > 1 { throw error }
                try preserveCorrupt(data, url: url); return nil
            }
        }
    }
    static func save(_ value: ClaudeModelCatalog.Snapshot, directory: URL?) throws {
        try locked(directory: directory, account: value.account) { url in
            if let old = try bytes(url) {
                do { _ = try inspect(old, account: value.account) }
                catch {
                    if let object = try? JSONSerialization.jsonObject(with: old) as? [String: Any],
                       (object["schema_version"] as? Int ?? 0) > 1 { throw error }
                    try preserveCorrupt(old, url: url)
                }
            }
            try write(try JSONEncoder().encode(value), to: url, replace: true)
        }
    }
    private static func write(_ data: Data, to url: URL, replace: Bool) throws {
        let temporary = replace ? url.appendingPathExtension("tmp-" + UUID().uuidString) : url
        let fd = open(temporary.path, O_WRONLY | O_CREAT | O_EXCL | O_CLOEXEC | O_NOFOLLOW, mode_t(0o600))
        guard fd >= 0 else { throw CacheError.refused("cannot create private catalogue cache") }
        var completed = false
        defer { close(fd); if !completed { unlink(temporary.path) } }
        try data.withUnsafeBytes { pointer in
            var offset = 0
            while offset < data.count {
                let count = Darwin.write(fd, pointer.baseAddress!.advanced(by: offset), data.count - offset)
                if count < 0 { if errno == EINTR { continue }; throw CacheError.refused("cannot write catalogue cache") }
                guard count > 0 else { throw CacheError.refused("incomplete catalogue cache write") }
                offset += count
            }
        }
        guard fsync(fd) == 0 else { throw CacheError.refused("cannot sync catalogue cache") }
        if replace, rename(temporary.path, url.path) != 0 { throw CacheError.refused("cannot replace catalogue cache") }
        let directory = open(url.deletingLastPathComponent().path, O_RDONLY | O_DIRECTORY | O_CLOEXEC)
        guard directory >= 0 else { throw CacheError.refused("cannot open catalogue directory") }
        defer { close(directory) }
        guard fsync(directory) == 0 else { throw CacheError.refused("cannot sync catalogue directory") }
        completed = true
    }
}
