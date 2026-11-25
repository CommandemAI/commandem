import Foundation

/// Exports the saved Loadouts to `<support>/loadouts.json` so the Go binary can
/// resolve a Loadout by id or name (squadron templates, `swarm run`). Go never
/// reads the app's preference store. The file is the contract: schema_version 1,
/// mode 0600, written atomically, additive fields only. Go quarantines a
/// corrupt file and refuses a newer schema; this writer likewise refuses to
/// rewrite a file stamped newer than it knows.
enum LoadoutExport {
    static let schemaVersion = 1
    static let fileName = "loadouts.json"

    struct Row: Codable, Equatable {
        var id: String
        var name: String
        var builtIn: Bool?
        var agent: String
        var model: String?
        var effort: String?
        var account: String?
        var permissionMode: String?
        var privacyMode: String?
        var integrations: [String]?

        enum CodingKeys: String, CodingKey {
            case id, name, agent, model, effort, account, integrations
            case builtIn = "built_in"
            case permissionMode = "permission_mode"
            case privacyMode = "privacy_mode"
        }
    }

    struct Document: Codable, Equatable {
        var schemaVersion: Int
        var loadouts: [Row]
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version"
            case loadouts
        }
    }

    static func rows(from modes: [WorkMode]) -> [Row] {
        func keep(_ s: String) -> String? { s.isEmpty ? nil : s }
        return modes.map { m in
            Row(id: m.id, name: m.name, builtIn: m.builtIn ? true : nil, agent: m.agent,
                model: keep(m.model), effort: keep(m.effort), account: keep(m.account),
                permissionMode: keep(m.permissionMode), privacyMode: m.privacyMode.rawValue,
                integrations: m.integrations.isEmpty ? nil : m.integrations)
        }
    }

    static func encode(_ modes: [WorkMode]) throws -> Data {
        let enc = JSONEncoder()
        enc.outputFormatting = [.sortedKeys, .prettyPrinted]
        return try enc.encode(Document(schemaVersion: schemaVersion, loadouts: rows(from: modes)))
    }

    enum Outcome: Equatable { case written, unchanged, refusedNewerSchema, failed(String) }

    /// Writes `modes` into `dir`. Skips the write when the bytes are identical,
    /// and refuses to replace a file written under a newer schema.
    @discardableResult
    static func write(_ modes: [WorkMode], into dir: URL, fileManager fm: FileManager = .default) -> Outcome {
        do {
            let data = try encode(modes)
            let target = dir.appendingPathComponent(fileName)
            if let existing = try? Data(contentsOf: target) {
                if existing == data { return .unchanged }
                if let doc = try? JSONDecoder().decode(Document.self, from: existing),
                   doc.schemaVersion > schemaVersion { return .refusedNewerSchema }
            }
            try fm.createDirectory(at: dir, withIntermediateDirectories: true,
                                   attributes: [.posixPermissions: 0o700])
            let tmp = dir.appendingPathComponent(".\(fileName).\(UUID().uuidString).tmp")
            guard fm.createFile(atPath: tmp.path, contents: data, attributes: [.posixPermissions: 0o600]) else {
                return .failed("could not create temp file")
            }
            if fm.fileExists(atPath: target.path) {
                _ = try fm.replaceItemAt(target, withItemAt: tmp)
            } else {
                try fm.moveItem(at: tmp, to: target)
            }
            try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
            return .written
        } catch {
            return .failed(String(describing: error))
        }
    }

    /// Export the real Loadouts to the real support directory. Only the app's
    /// own preferences feed it: under tests `TestPrefsOverride.active` is set
    /// and this is a no-op, so no test can touch the real support directory.
    static func syncToSupportDir(defaults: UserDefaults = TestPrefsOverride.defaults) {
        guard TestPrefsOverride.active == nil, defaults === UserDefaults.standard else { return }
        _ = write(WorkModeStore.all(defaults: defaults), into: CommandemSupportDir.resolved)
    }
}
