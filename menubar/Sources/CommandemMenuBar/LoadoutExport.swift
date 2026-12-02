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
        var ask: AskNote?

        enum CodingKeys: String, CodingKey {
            case id, name, agent, model, effort, account, integrations, ask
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

    private struct VersionStamp: Decodable {
        var schemaVersion: Int
        enum CodingKeys: String, CodingKey { case schemaVersion = "schema_version" }
    }

    static func rows(from modes: [WorkMode]) -> [Row] {
        func keep(_ s: String) -> String? { s.isEmpty ? nil : s }
        return modes.map { m in
            Row(id: m.id, name: m.name, builtIn: m.builtIn ? true : nil, agent: m.agent,
                model: keep(m.model), effort: keep(m.effort), account: keep(m.account),
                permissionMode: keep(m.permissionMode), privacyMode: m.privacyMode.rawValue,
                integrations: m.integrations.isEmpty ? nil : m.integrations,
                ask: m.askNote.flatMap { $0.validationError == nil ? $0 : nil })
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
            try fm.createDirectory(at: dir, withIntermediateDirectories: true,
                                   attributes: [.posixPermissions: 0o700])
            if let existing = try? Data(contentsOf: target) {
                if existing == data { return .unchanged }
                // Read only the version stamp, so a newer file whose rows have
                // a shape this build cannot decode is still left alone.
                if let stamp = try? JSONDecoder().decode(VersionStamp.self, from: existing) {
                    if stamp.schemaVersion > schemaVersion { return .refusedNewerSchema }
                } else {
                    // Not a loadouts document: keep its bytes as <name>.corrupt
                    // and write fresh, never overwrite in place.
                    let q = dir.appendingPathComponent(fileName + ".corrupt")
                    try? fm.removeItem(at: q)
                    try fm.moveItem(at: target, to: q)
                }
            }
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

    /// True when this process is a test run (XCTest loaded).
    static var runningUnderTest: Bool {
        NSClassFromString("XCTestCase") != nil
            || ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] != nil
    }

    /// Whether an export may touch the support directory. Pure, so a test can
    /// prove the real path is never written: only the app's own standard
    /// preferences feed it, and under a test run it needs an explicit support
    /// directory override (COMMANDEM_SUPPORT_DIR or COMMANDEM_HOME).
    static func mayExport(defaultsAreStandard: Bool, prefsOverrideActive: Bool,
                          underTest: Bool, environment: [String: String]) -> Bool {
        guard defaultsAreStandard, !prefsOverrideActive else { return false }
        if underTest {
            let overridden = ["COMMANDEM_SUPPORT_DIR", "COMMANDEM_HOME"].contains {
                !(environment[$0] ?? "").isEmpty
            }
            return overridden
        }
        return true
    }

    /// Export the Loadouts to the support directory (see `mayExport`).
    static func syncToSupportDir(defaults: UserDefaults = TestPrefsOverride.defaults) {
        guard mayExport(defaultsAreStandard: defaults === UserDefaults.standard,
                        prefsOverrideActive: TestPrefsOverride.active != nil,
                        underTest: runningUnderTest,
                        environment: ProcessInfo.processInfo.environment) else { return }
        _ = write(WorkModeStore.all(defaults: defaults), into: CommandemSupportDir.resolved)
    }
}
