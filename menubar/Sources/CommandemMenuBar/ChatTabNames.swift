import Foundation

enum ChatTabNameLookup: Equatable, Sendable {
    /// Raw validated Go names; every alias belongs to the exact durable tab.
    case available([String])
    case unavailable
    /// Go refused to allocate because the name registry is full
    /// (`ChatTabNameReader.nameLimitExitCode`); not a read failure.
    case limitReached

    var detailText: String {
        switch self {
        case .available(let names):
            guard !names.isEmpty else { return "No permanent @name assigned" }
            let sorted = names.sorted()
            let shown = sorted.prefix(4).map { "@" + $0 }.joined(separator: ", ")
            let prefix = names.count == 1 ? "Name: " : "Names: "
            let remainder = names.count > 4
                ? " and \(names.count - 4) more; Copy @name copies all" : ""
            return prefix + shown + remainder
        case .unavailable:
            return "Permanent @name unavailable"
        case .limitReached:
            return "Name limit reached"
        }
    }

    var copyText: String? {
        guard case .available(let names) = self, !names.isEmpty else { return nil }
        return names.sorted().map { "@" + $0 }.joined(separator: "\n")
    }
}

/// Demand-only passive directory read. One directory serves every tab; no
/// provider/session/title inference, defaults, filesystem fallback or polling.
actor ChatTabNameReader {
    struct CaptureResult: Sendable {
        let ok: Bool
        let output: String
        let truncated: Bool
        let exitCode: Int32

        init(ok: Bool, output: String, truncated: Bool = false, exitCode: Int32 = 0) {
            self.ok = ok
            self.output = output
            self.truncated = truncated
            self.exitCode = exitCode
        }
    }

    typealias Capture = @Sendable (String, [String], TimeInterval) async -> CaptureResult
    typealias Clock = @Sendable () -> Date
    static let shared = ChatTabNameReader()
    static let arguments = ["announce", "name", "ls", "--json"]
    /// Exit status of `announce name ensure` when only the 128-name cap refused
    /// it (`announce.ExitNameLimit` in Go).
    static let nameLimitExitCode: Int32 = 3
    static let captureTimeout: TimeInterval = 8
    static let cacheTTL: TimeInterval = 10

    private struct Binding: Decodable, Sendable {
        let name: String
        let project: String
        let preferenceKey: String
        let aliasFor: String?
        enum CodingKeys: String, CodingKey { case name, project, preferenceKey = "preference_key", aliasFor = "alias_for" }
    }
    private struct Envelope: Decodable {
        let schemaVersion: Int
        let bindings: [Binding]
        let truncated: Bool?
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", bindings, truncated }
    }
    private enum Directory: Sendable {
        case available([Binding])
        case unavailable

        func lookup(project: String, preferenceKey: String) -> ChatTabNameLookup {
            guard case .available(let bindings) = self else { return .unavailable }
            // Go strings compare bytes. Swift String equality would silently
            // equate composed/decomposed namespaces and select another tab.
            let projectBytes = Data(project.utf8)
            let keyBytes = Data(ChatRegistry.laneKey(forNamespace: preferenceKey).utf8)
            return .available(bindings.filter {
                ($0.aliasFor == nil || $0.aliasFor == "") && Data($0.project.utf8) == projectBytes
                    && Data(ChatRegistry.laneKey(forNamespace: $0.preferenceKey).utf8) == keyBytes
            }.map(\.name).sorted())
        }
    }
    private struct Cached {
        let directory: Directory
        let completedAt: Date
    }
    private struct Flight {
        let id: UUID
        let task: Task<Directory, Never>
    }

    private let capture: Capture
    private let clock: Clock
    // CLI paths also retain byte identity; no Unicode/path canonicalization.
    private var cache: [Data: Cached] = [:]
    private var flights: [Data: Flight] = [:]
    /// Tabs whose last allocation was refused for the limit, so the hover can
    /// say why instead of "No permanent @name assigned". Cleared on success.
    private var limitRefused: Set<Data> = []

    private static func tabKey(project: String, preferenceKey: String) -> Data {
        Data((project + "\u{0}" + preferenceKey).utf8)
    }

    init(capture: Capture? = nil, clock: Clock? = nil) {
        self.capture = capture ?? { path, arguments, timeout in
            let result = await CommandemExec.capture(commandemPath: path, arguments, timeout: timeout)
            // CommandemExec currently returns complete stdout, or ok=false on
            // its deadline; it does not truncate successful captures.
            return CaptureResult(ok: result.ok && result.exitCode == 0, output: result.output,
                                 exitCode: result.exitCode)
        }
        self.clock = clock ?? { Date() }
    }

    func invalidate(commandemPath: String) {
        let key = Data(commandemPath.utf8)
        cache[key] = nil
        flights[key]?.task.cancel()
        flights[key] = nil
    }

    func lookup(commandemPath: String?, project: String, preferenceKey: String,
                forceRefresh: Bool = false) async -> ChatTabNameLookup {
        guard let path = commandemPath, !path.isEmpty, !project.isEmpty, !preferenceKey.isEmpty else {
            return .unavailable
        }
        let directory = await loadDirectory(path: path, forceRefresh: forceRefresh)
        let found = directory.lookup(project: project, preferenceKey: preferenceKey)
        if case .available(let names) = found, names.isEmpty,
           limitRefused.contains(Self.tabKey(project: project, preferenceKey: preferenceKey)) {
            return .limitReached
        }
        return found
    }

    /// Every CURRENT (non-alias) name of one project, as (name, preferenceKey).
    /// Same cached/single-flight passive read as `lookup`; nil when the
    /// directory is unavailable. Renamed aliases are never returned.
    func projectNames(commandemPath: String?, project: String,
                      forceRefresh: Bool = false) async -> [(name: String, preferenceKey: String)]? {
        guard let path = commandemPath, !path.isEmpty, !project.isEmpty else { return nil }
        let directory = await loadDirectory(path: path, forceRefresh: forceRefresh)
        guard case .available(let bindings) = directory else { return nil }
        let projectBytes = Data(project.utf8)
        return bindings.filter {
            ($0.aliasFor == nil || $0.aliasFor == "") && Data($0.project.utf8) == projectBytes
        }.map { ($0.name, ChatRegistry.namespace(forLaneKey: $0.preferenceKey)) }
    }

    private func loadDirectory(path: String, forceRefresh: Bool) async -> Directory {
        let key = Data(path.utf8)
        let now = clock()
        // Explicit Copy refresh bypasses a completed cache, while concurrent
        // hover/copy demands share the same current passive read.
        if let flight = flights[key] {
            return await flight.task.value
        }
        if !forceRefresh, let cached = cache[key] {
            let age = now.timeIntervalSince(cached.completedAt)
            if age >= 0, age < Self.cacheTTL {
                return cached.directory
            }
        }
        let capture = self.capture
        let task = Task.detached(priority: .utility) {
            let result = await capture(path, Self.arguments, Self.captureTimeout)
            return Self.decode(result)
        }
        let id = UUID()
        flights[key] = Flight(id: id, task: task)
        let directory = await task.value
        if flights[key]?.id == id {
            flights[key] = nil
            publishHandles(directory)
            // Failure replaces success. No stale names survive an unreadable
            // or refused refresh, including an explicit Copy demand.
            cache[key] = Cached(directory: directory, completedAt: clock())
            if cache.count > 8, let oldest = cache.min(by: { $0.value.completedAt < $1.value.completedAt })?.key {
                cache[oldest] = nil
            }
        }
        return directory
    }

    /// Mirrors a completed read into the in-memory cache the tab captions use.
    private func publishHandles(_ directory: Directory) {
        guard case .available(let bindings) = directory else {
            ChatTabHandleCache.shared.replace(with: [:])
            return
        }
        var next: [ChatTabHandleCache.Key: String] = [:]
        for binding in bindings where binding.aliasFor == nil || binding.aliasFor == "" {
            next[.init(project: binding.project, preferenceKey: ChatRegistry.namespace(forLaneKey: binding.preferenceKey))] = binding.name
        }
        ChatTabHandleCache.shared.replace(with: next)
    }

    /// Asks Go to rename a provider-named tab after its agent changed. Go owns
    /// the rule (which names change, the new number, the notices) and refuses
    /// it inside an agent run; the app only reports the switch.
    @discardableResult
    func switchName(_ target: OpenChatTabName) async -> Bool {
        guard !target.commandemPath.isEmpty, !target.agent.isEmpty else { return false }
        let reply = await capture(target.commandemPath,
            ["announce", "name", "switch", target.project, target.preferenceKey, target.agent], Self.captureTimeout)
        // A rename changes the directory the hover and the @ list read.
        invalidate(commandemPath: target.commandemPath)
        return reply.ok
    }

    /// A bounded mutation for an explicitly registered open tab. Hover/list
    /// remain passive. Reject a reply for a different exact namespace before
    /// it can become a rename target or a displayed name.
    func ensureName(_ target: OpenChatTabName) async -> ChatTabNameLookup {
        guard !target.commandemPath.isEmpty, !target.agent.isEmpty,
              Self.validNamespace(Binding(name: "fixture", project: target.project,
                  preferenceKey: target.preferenceKey, aliasFor: nil)) else { return .unavailable }
        let reply = await capture(target.commandemPath,
            ["announce", "name", "ensure", target.project, target.agent, target.preferenceKey, "--json"], Self.captureTimeout)
        struct Assigned: Decodable {
            let schemaVersion: Int
            let binding: Binding
            enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version", binding }
        }
        let tab = Self.tabKey(project: target.project, preferenceKey: target.preferenceKey)
        if !reply.ok, reply.exitCode == Self.nameLimitExitCode {
            limitRefused.insert(tab)
            return .limitReached
        }
        guard reply.ok, !reply.truncated, reply.output.utf8.count <= 2_097_152,
              let assigned = try? JSONDecoder().decode(Assigned.self, from: Data(reply.output.utf8)),
              assigned.schemaVersion == 1 else { return .unavailable }
        let binding = assigned.binding
        guard binding.aliasFor == nil || binding.aliasFor == "",
              binding.name.range(of: "^[a-z][a-z0-9-]{0,47}$", options: .regularExpression) != nil,
              Data(binding.project.utf8) == Data(target.project.utf8),
              ChatRegistry.sameLaneKey(binding.preferenceKey, target.preferenceKey),
              Self.validNamespace(binding) else { return .unavailable }
        limitRefused.remove(tab)
        ChatTabHandleCache.shared.set(binding.name, for: .init(project: binding.project, preferenceKey: ChatRegistry.namespace(forLaneKey: binding.preferenceKey)))
        invalidate(commandemPath: target.commandemPath)
        return .available([binding.name])
    }

    private nonisolated static func decode(_ result: CaptureResult) -> Directory {
        // Go limits its source registry to 1 MiB and128 names. Allow room for
        // the CLI's indented response envelope, while bounding native decode.
        guard result.ok, !result.truncated, result.output.utf8.count <= 2_097_152,
              let wire = try? JSONDecoder().decode(Envelope.self, from: Data(result.output.utf8)),
              wire.schemaVersion == 1, wire.truncated != true, wire.bindings.count <= 128 else {
            return .unavailable
        }
        var names = Set<String>()
        for binding in wire.bindings {
            let name = Array(binding.name.utf8)
            guard (1...48).contains(name.count), let first = name.first,
                  (97...122).contains(first),
                  name.allSatisfy({ (97...122).contains($0) || (48...57).contains($0) || $0 == 45 }),
                  names.insert(binding.name).inserted,
                  validNamespace(binding) else { return .unavailable }
        }
        return .available(wire.bindings)
    }

    private nonisolated static func validNamespace(_ binding: Binding) -> Bool {
        let project = binding.project
        let key = binding.preferenceKey
        guard !project.isEmpty, project.utf8.count <= 512,
              project.unicodeScalars.contains(where: { !CharacterSet.whitespacesAndNewlines.contains($0) }),
              !project.unicodeScalars.contains(where: { $0.value < 32 || $0.value == 127 }),
              key.utf8.count <= 4096,
              !key.unicodeScalars.contains(where: { ($0.value < 32 && $0.value != 1) || $0.value == 127 }) else {
            return false
        }
        let projectBytes = Data(project.utf8)
        let keyBytes = Data(key.utf8)
        return keyBytes == projectBytes || keyBytes.starts(with: projectBytes + Data([1]))
    }
}
