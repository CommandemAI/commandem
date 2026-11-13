import CryptoKit
import Darwin
import Foundation

/// Pre-App admission for an owned seeded workspace using the normal application.
/// This is an accident guard for a local fixture, not a same-UID sandbox.
enum SeededDemoWorkspace {
    struct Refusal: Error, Equatable { let reason: String }
    static let bundlePrefix = "com.commandem.seeded-demo."

    static func requested(environment: [String: String] = ProcessInfo.processInfo.environment,
                          bundleIdentifier: String? = HarnessPrefsIsolation.applicationBundle.bundleIdentifier) -> Bool {
        environment.keys.contains { $0.hasPrefix("COMMANDEM_SEEDED_DEMO") || $0.hasPrefix("POLARIS_SEEDED_DEMO") }
            || bundleIdentifier?.hasPrefix(bundlePrefix) == true
    }

    // Frozen before CommandemApp's model, AppStorage and normal delegate exist.
    private static let admission: Result<Context?, Error> = Result {
        let environment = ProcessInfo.processInfo.environment
        guard requested(environment: environment) else { return nil }
        #if DEBUG
        return try Context.validate(environment: environment, foundationHome: NSHomeDirectory(),
            foundationTemporary: NSTemporaryDirectory(), bundleIdentifier: HarnessPrefsIsolation.applicationBundle.bundleIdentifier,
            bundlePath: HarnessPrefsIsolation.applicationBundle.bundleURL.path, info: HarnessPrefsIsolation.applicationBundle.infoDictionary ?? [:])
        #else
        throw Refusal(reason: "seeded demo requires a DEBUG application")
        #endif
    }

    static func admitIfRequested() throws { _ = try admission.get() }
    static var context: Context? { try? admission.get() }
    #if DEBUG
    // Restriction-only: tests can enable demo refusals, never bypass admission.
    nonisolated(unsafe) static var forceActiveForTesting = false
    #endif
    static var active: Bool {
        #if DEBUG
        if forceActiveForTesting { return true }
        #endif
        return context != nil
    }

    /// Explicit DEBUG-only replay admission. It does not relax ordinary demo guards.
    struct Simulation: Sendable {
        let root: URL
        let manifestSHA256: String
        let simulators: [String: String]
        var stateRelative: String { "projects/harbor-desk/.simulation/state" }

        static let providers = ["claude", "codex", "gemini"]
        // These are runtime wire keys, not selected-provider display copy.
        // Derive them from the same fixed roster used to validate the manifest.
        static let environmentKeys = Set([
            "COMMANDEM_SEEDED_DEMO_SIMULATION", "COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256"
        ] + providers.map { "COMMANDEM_" + $0.uppercased() + "_BIN" })
        static func requested(_ env: [String: String]) -> Bool {
            !environmentKeys.isDisjoint(with: env.keys)
        }
        static func validate(environment env: [String: String], root: URL, uid: uid_t) throws -> Simulation? {
            guard requested(env) else { return nil }
            #if DEBUG
            guard env["COMMANDEM_SEEDED_DEMO_SIMULATION"] == "1",
                  let pin = env["COMMANDEM_SEEDED_DEMO_SIMULATION_SHA256"], validDigest(pin) else {
                throw Refusal(reason: "seeded simulation requires an exact pinned opt-in")
            }
            let result = Simulation(root: root, manifestSHA256: pin,
                simulators: Dictionary(uniqueKeysWithValues: providers.map {
                    ($0, root.appendingPathComponent("simulators/" + $0).path)
                }))
            try result.revalidate(environment: env, uid: uid, includeApp: true)
            return result
            #else
            throw Refusal(reason: "seeded simulation requires a DEBUG application")
            #endif
        }
        private static func validDigest(_ value: String) -> Bool {
            value.utf8.count == 64 && value.allSatisfy { "0123456789abcdef".contains($0) }
        }
        func revalidate(environment env: [String: String], uid: uid_t = getuid(), includeApp: Bool = false) throws {
            let data = try read(root.appendingPathComponent("SIMULATION.json"), maximum: 65536, uid: uid)
            guard SHA256.hash(data: data).map({ String(format: "%02x", $0) }).joined() == manifestSHA256 else {
                throw Refusal(reason: "seeded simulation manifest changed")
            }
            var scanner = MarkerKeys(bytes: Array(data))
            let values = try scanner.validate()
            guard Set(values.keys) == ["schema_version", "app", "simulators"], values["schema_version"] == Data("1".utf8),
                  let object = try JSONSerialization.jsonObject(with: data) as? [String: Any],
                  let app = object["app"] as? [String: String],
                  let providers = object["simulators"] as? [String: [String: String]],
                  Set(providers.keys) == Set(Self.providers) else {
                throw Refusal(reason: "seeded simulation exact manifest schema refused")
            }
            func check(_ record: [String: String], relative: String, maximum: Int, hash: Bool = true) throws {
                guard Set(record.keys) == ["path", "sha256"], record["path"] == relative,
                      let expected = record["sha256"], Self.validDigest(expected) else {
                    throw Refusal(reason: "seeded simulation artifact binding refused")
                }
                let path = root.appendingPathComponent(relative)
                try admit(path, directory: false, mode: 0o700, uid: uid, maximum: maximum)
                if hash, try SeededDemoWorkspace.digestArtifact(path, maximum: maximum) != expected {
                    throw Refusal(reason: "seeded simulation executable changed")
                }
            }
            try check(app, relative: "application/Commandem Demo.app/Contents/MacOS/CommandemDemo",
                      maximum: 536870912, hash: includeApp)
            try admit(root.appendingPathComponent("simulators"), directory: true, mode: 0o700, uid: uid)
            for provider in Self.providers {
                guard let record = providers[provider],
                      env["COMMANDEM_" + provider.uppercased() + "_BIN"] == simulators[provider] else {
                    throw Refusal(reason: "seeded simulation exact provider override refused")
                }
                try check(record, relative: "simulators/" + provider, maximum: 1048576)
            }
        }
    }

    struct Context: Sendable {
        let root: URL
        let cli: URL
        let backend: URL
        let cliSHA256: String
        let backendSHA256: String
        let bundleIdentifier: String
        let simulation: Simulation?
        var stateDirectory: URL { root.appendingPathComponent(simulation?.stateRelative ?? "state", isDirectory: true) }
        var title: String { "Demo workspace" }
        var temporaryDirectory: URL { root.appendingPathComponent("tmp", isDirectory: true) }

        /// Only the three explicit fresh replay sessions may pass the central
        /// start guard. Normal pane auto-start, privacy and execution guards stay.
        func admitSimulationStart(commandemPath: String?, project: String, preferenceKey: String,
                                  agent: String, registeredAgent: String, mode: String, resume: String?,
                                  fork: Bool, model: String, effort: String, account: String,
                                  workbench: Bool, noSeed: Bool, ephemeral: Bool, handoff: Bool,
                                  environment: [String: String] = ProcessInfo.processInfo.environment) throws {
            guard let simulation, project == "Harbor Desk", agent == registeredAgent,
                  Simulation.providers.contains(agent), commandemPath == cli.path,
                  mode == "default", resume == nil, !fork, ["", "default"].contains(model),
                  ["", "default"].contains(effort), account == "default", !workbench, noSeed,
                  !ephemeral, !handoff, preferenceKey.utf8.count <= 4096,
                  (preferenceKey == project || preferenceKey.hasPrefix(project + "\u{1}")),
                  !preferenceKey.unicodeScalars.contains(where: { ($0.value < 32 && $0.value != 1) || $0.value == 127 }) else {
                throw Refusal(reason: "seeded simulation requires an exact fresh registered Harbor replay tab")
            }
            guard try SeededDemoWorkspace.digest(cli) == cliSHA256,
                  try SeededDemoWorkspace.digest(backend) == backendSHA256 else {
                throw Refusal(reason: "seeded simulation CLI changed before start")
            }
            try simulation.revalidate(environment: environment)
        }

        static let projects = [
            (slug: "harbor-desk", name: "Harbor Desk"),
            (slug: "harbor-api", name: "Harbor API"),
            (slug: "harbor-pocket", name: "Harbor Pocket"),
            (slug: "harbor-guide", name: "Harbor Guide"),
            (slug: "harbor-ops", name: "Harbor Ops")
        ]

        static func expectedBundleIdentifier(rootPath: String) -> String {
            bundlePrefix + SHA256.hash(data: Data(rootPath.utf8)).prefix(8)
                .map { String(format: "%02x", $0) }.joined()
        }

        #if DEBUG
        /// Capture is a separate paired opt-in. Normal demo launch stays unchanged.
        /// Never permit a general snapshot driver or an output outside this seed.
        static func captureDirectory(environment env: [String: String], root: URL) throws -> URL? {
            guard env["COMMANDEM_SEEDED_DEMO_CAPTURE"] != nil || env["COMMANDEM_LIVE_SNAPSHOT"] != nil || env["COMMANDEM_SEEDED_DEMO_CAPTURE_THEME"] != nil || env["COMMANDEM_SEEDED_DEMO_CAPTURE_PROBE"] != nil else { return nil }
            let destination = root.appendingPathComponent("captures", isDirectory: true)
            guard env["COMMANDEM_SEEDED_DEMO_CAPTURE"] == "1",
                  env["COMMANDEM_LIVE_SNAPSHOT"] == destination.path,
                  ["light", "dark"].contains(env["COMMANDEM_SEEDED_DEMO_CAPTURE_THEME"] ?? "") else {
                throw Refusal(reason: "seeded capture requires its exact paired opt-in and output directory")
            }
            if let probe = env["COMMANDEM_SEEDED_DEMO_CAPTURE_PROBE"], probe != "1" {
                throw Refusal(reason: "seeded capture probe requires exact opt-in")
            }
            return destination
        }
        #endif

        /// All external inputs are explicit, including Foundation's actual roots.
        /// The digest seam lets tests use small owned files, never a live CLI.
        static func validate(environment env: [String: String], foundationHome: String,
                             foundationTemporary: String, bundleIdentifier: String?,
                             bundlePath: String, info: [String: Any], uid: uid_t = getuid(),
                             cliDigest: (URL) throws -> String = SeededDemoWorkspace.digest) throws -> Context {
            func refuse(_ reason: String) throws -> Never { throw Refusal(reason: reason) }
            var allowed: Set<String> = [
                "PATH", "HOME", "CFFIXED_USER_HOME", "TMPDIR", "LANG", "LC_ALL", "__CF_USER_TEXT_ENCODING",
                "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR", "COMMANDEM_NO_DOTENV", "COMMANDEM_NO_WEEK_BG",
                "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME",
                "COMMANDEM_SEEDED_DEMO", "COMMANDEM_SEEDED_DEMO_ROOT",
                "COMMANDEM_SEEDED_DEMO_CLI_SHA256", "COMMANDEM_SEEDED_DEMO_BACKEND_SHA256"
            ]
            #if DEBUG
            allowed.formUnion(Simulation.environmentKeys)
            allowed.insert(SeededDemoSimulationProbe.environmentKey)
            allowed.formUnion(["COMMANDEM_HARBOR_COORDINATION_CAPTURE", "COMMANDEM_HARBOR_CAPTURE_READINESS", "COMMANDEM_HARBOR_LAYOUT_COMPARISON"])
            allowed.formUnion(["COMMANDEM_SEEDED_DEMO_CAPTURE", "COMMANDEM_LIVE_SNAPSHOT", "COMMANDEM_SEEDED_DEMO_CAPTURE_THEME", "COMMANDEM_SEEDED_DEMO_CAPTURE_PROBE"])
            #endif
            guard Set(env.keys).isSubset(of: allowed) else {
                try refuse("seeded demo inherited environment keys refused: " + Set(env.keys).subtracting(allowed).sorted().joined(separator: ","))
            }
            // Core Foundation adds this locale metadata during actual bundle
            // startup even after execve receives our clean environment. It
            // carries encoding identifiers, never credentials or a home path.
            if let encoding = env["__CF_USER_TEXT_ENCODING"] {
                let fields = encoding.split(separator: ":", omittingEmptySubsequences: false)
                func identifier(_ field: Substring) -> UInt32? {
                    if field.hasPrefix("0x") {
                        guard (3...10).contains(field.utf8.count),
                              field.dropFirst(2).allSatisfy({ "0123456789abcdefABCDEF".contains($0) }) else { return nil }
                        return UInt32(field.dropFirst(2), radix: 16)
                    }
                    guard (1...10).contains(field.utf8.count),
                          field.allSatisfy({ "0123456789".contains($0) }) else { return nil }
                    return UInt32(field, radix: 10)
                }
                guard fields.count == 3,
                      fields[0].hasPrefix("0x"), identifier(fields[0]) == uid,
                      identifier(fields[1]) != nil, identifier(fields[2]) != nil else {
                    let lengths = fields.map { String($0.utf8.count) }.joined(separator: ",")
                    let prefixes = fields.map { $0.hasPrefix("0x") ? "hex" : "other" }.joined(separator: ",")
                    let identityMatches = fields.first.flatMap { UInt32($0.dropFirst(2), radix: 16) } == uid
                    try refuse("seeded demo system text encoding identity refused (fields=\(fields.count); lengths=\(lengths); forms=\(prefixes); uid_matches=\(identityMatches))")
                }
            }
            guard env["COMMANDEM_SEEDED_DEMO"] == "1",
                  env["PATH"] == "/usr/bin:/bin:/usr/sbin:/sbin",
                  env["COMMANDEM_NO_DOTENV"] == "1", env["COMMANDEM_NO_WEEK_BG"] == "1",
                  let path = env["COMMANDEM_SEEDED_DEMO_ROOT"], path.hasPrefix("/"), path != "/" else {
                try refuse("seeded demo opt-in or directory bindings refused")
            }
            guard physical(path) == path, !path.hasPrefix("/Applications/") else {
                try refuse("seeded demo physical root refused")
            }
            let root = URL(fileURLWithPath: path, isDirectory: true)
            func child(_ relative: String) -> URL { root.appendingPathComponent(relative) }
            try admit(root, directory: true, mode: 0o700, uid: uid)
            let simulation = try Simulation.validate(environment: env, root: root, uid: uid)
            let stateRelative = simulation?.stateRelative ?? "state"
            #if DEBUG
            if let probe = env[SeededDemoSimulationProbe.environmentKey] {
                guard probe == "1", simulation != nil, env["COMMANDEM_SEEDED_DEMO_CAPTURE"] == nil else {
                    try refuse("seeded simulation probe requires admitted replay and no capture")
                }
            }
            if let capture = try captureDirectory(environment: env, root: root) {
                try admit(capture, directory: true, mode: 0o700, uid: uid)
                guard try FileManager.default.contentsOfDirectory(atPath: capture.path).isEmpty else {
                    try refuse("seeded capture output must start empty")
                }
            }
            #endif
            let expectedID = expectedBundleIdentifier(rootPath: path)
            guard bundleIdentifier == expectedID,
                  bundlePath == child("application/Commandem Demo.app").path,
                  info["CFBundleIdentifier"] as? String == expectedID,
                  info["CFBundlePackageType"] as? String == "APPL" else {
                try refuse("seeded demo bundle identity refused")
            }
            for key in ["CFBundleURLTypes", "CFBundleDocumentTypes", "UTExportedTypeDeclarations", "UTImportedTypeDeclarations"] {
                guard info[key] == nil else { try refuse("seeded demo cannot register external handlers") }
            }
            for (key, relative) in [
                ("HOME", "home"), ("CFFIXED_USER_HOME", "home"), ("TMPDIR", "tmp"),
                ("COMMANDEM_HOME", stateRelative), ("COMMANDEM_SUPPORT_DIR", stateRelative),
                ("CLAUDE_CONFIG_DIR", "providers/claude"), ("CODEX_HOME", "providers/codex"),
                ("GEMINI_CLI_HOME", "providers/gemini")
            ] {
                guard env[key] == child(relative).path else { try refuse("seeded demo directory binding refused") }
            }
            guard foundationHome == child("home").path,
                  foundationTemporary == child("tmp").path || foundationTemporary == child("tmp").path + "/"
                    || SeededDemoWorkspace.isSystemUserTemporary(foundationTemporary, uid: uid) else {
                try refuse("seeded demo Foundation home or temporary directory refused")
            }
            let directories = ["", "home", "home/go", "home/go/bin", "tmp", "state", "state/projects",
                "projects", "providers", "providers/claude", "providers/codex", "providers/gemini", "bin",
                "application", "application/Commandem Demo.app", "application/Commandem Demo.app/Contents",
                "application/Commandem Demo.app/Contents/MacOS"] + projects.map { "projects/" + $0.slug }
            let simulationDirectories = simulation == nil ? [] : ["simulators", "projects/harbor-desk/.simulation", stateRelative, stateRelative + "/projects"]
            for relative in directories + simulationDirectories { try admit(child(relative), directory: true, mode: 0o700, uid: uid) }
            for relative in ["providers/claude", "providers/codex", "providers/gemini"] {
                guard try FileManager.default.contentsOfDirectory(atPath: child(relative).path).isEmpty else {
                    try refuse("seeded demo provider directory must be empty")
                }
            }
            let marker = try read(child(".commandem-demo-workspace.json"), maximum: 65536, uid: uid)
            guard (try? JSONSerialization.jsonObject(with: marker)) is [String: Any] else {
                try refuse("seeded demo marker must be a JSON object")
            }
            var scanner = MarkerKeys(bytes: Array(marker))
            let values = try scanner.validate()
            guard values["schema_version"] == Data("1".utf8),
                  let purpose = values["purpose"],
                  (try? JSONDecoder().decode(String.self, from: purpose)) == "seeded-demo-workspace" else {
                try refuse("seeded demo marker schema or purpose refused")
            }
            guard try read(child(stateRelative + "/agents.runner.stop"), maximum: 16, uid: uid) == Data("stop\n".utf8) else {
                try refuse("seeded demo runner must remain stopped")
            }
            let registry = child(stateRelative + "/projects")
            guard Set(try FileManager.default.contentsOfDirectory(atPath: registry.path)) == Set(projects.map { $0.slug + ".toml" }) else {
                try refuse("seeded demo registry must contain exactly five projects")
            }
            for project in projects {
                let bytes = try read(registry.appendingPathComponent(project.slug + ".toml"), maximum: 16384, uid: uid)
                guard let text = String(data: bytes, encoding: .utf8) else { try refuse("seeded demo registry encoding refused") }
                let lines = text.components(separatedBy: "\n")
                // Closed seed grammar: rich project metadata belongs in each
                // workspace's commandem.toml, never an ambiguous TOML record.
                guard lines.count == 4, lines[3].isEmpty,
                      decodeRegistration(lines[0], key: "name") == project.name,
                      decodeRegistration(lines[1], key: "working_dir") == child("projects/" + project.slug).path,
                      lines[2] == "forge = \"none\"" else {
                    try refuse("seeded demo registry name or workspace escaped its seed")
                }
            }
            let cli = child("home/go/bin/commandem"), backend = child("bin/commandem-core")
            var pins: [String] = []
            for (key, executable) in [("COMMANDEM_SEEDED_DEMO_CLI_SHA256", cli),
                                      ("COMMANDEM_SEEDED_DEMO_BACKEND_SHA256", backend)] {
                guard let pin = env[key], pin.count == 64,
                      pin.allSatisfy({ "0123456789abcdef".contains($0) }) else { try refuse("seeded demo executable pin refused") }
                try admit(executable, directory: false, mode: 0o700, uid: uid, maximum: 268435456)
                guard try cliDigest(executable) == pin else { try refuse("seeded demo executable bytes do not match pin") }
                pins.append(pin)
            }
            try validateTree(root, uid: uid)
            return Context(root: root, cli: cli, backend: backend, cliSHA256: pins[0],
                backendSHA256: pins[1], bundleIdentifier: expectedID, simulation: simulation)
        }
    }

    private static func physical(_ path: String) -> String? {
        guard let pointer = realpath(path, nil) else { return nil }
        defer { free(pointer) }
        return String(cString: pointer)
    }
    // macOS Foundation ignores TMPDIR here. Accept only the OS's independently
    // reported private per-user framework directory, never an arbitrary path.
    // Seed data and project-authored scratch still use Context.temporaryDirectory.
    private static func isSystemUserTemporary(_ path: String, uid: uid_t) -> Bool {
        let key = Int32(_CS_DARWIN_USER_TEMP_DIR)
        let count = confstr(key, nil, 0)
        guard count > 1, count <= 4096 else { return false }
        var bytes = [CChar](repeating: 0, count: count)
        guard confstr(key, &bytes, count) == count,
              let expected = physical(String(cString: bytes)),
              physical(path) == expected else { return false }
        var info = stat()
        return lstat(expected, &info) == 0 && (info.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR)
            && info.st_uid == uid && (info.st_mode & 0o777) == 0o700
    }
    private static func admit(_ url: URL, directory: Bool, mode: mode_t, uid: uid_t,
                              maximum: Int = 268435456) throws {
        var info = stat()
        guard physical(url.path) == url.path, lstat(url.path, &info) == 0,
              (info.st_mode & mode_t(S_IFMT)) == mode_t(directory ? S_IFDIR : S_IFREG),
              info.st_uid == uid, (info.st_mode & 0o777) == mode,
              directory || (info.st_nlink == 1 && info.st_size >= 0 && info.st_size <= maximum) else {
            throw Refusal(reason: "seeded demo path owner, mode, type or physical identity refused")
        }
    }
    private static func read(_ url: URL, maximum: Int, uid: uid_t) throws -> Data {
        try admit(url, directory: false, mode: 0o600, uid: uid, maximum: maximum)
        let fd = url.path.withCString { Darwin.open($0, O_RDONLY | O_NOFOLLOW | O_NONBLOCK) }
        guard fd >= 0 else { throw Refusal(reason: "seeded demo input open refused") }
        defer { Darwin.close(fd) }
        var info = stat()
        guard fstat(fd, &info) == 0, (info.st_mode & mode_t(S_IFMT)) == mode_t(S_IFREG),
              info.st_uid == uid, (info.st_mode & 0o777) == 0o600, info.st_nlink == 1,
              info.st_size >= 0, info.st_size <= maximum else { throw Refusal(reason: "seeded demo input descriptor refused") }
        let bytes = try FileHandle(fileDescriptor: fd, closeOnDealloc: false).read(upToCount: maximum + 1) ?? Data()
        guard bytes.count == info.st_size, bytes.count <= maximum else { throw Refusal(reason: "seeded demo input changed or exceeded bound") }
        return bytes
    }
    private static func decodeRegistration(_ line: String, key: String) -> String? {
        let prefix = key + " = "
        guard line.hasPrefix(prefix) else { return nil }
        return try? JSONDecoder().decode(String.self, from: Data(line.dropFirst(prefix.count).utf8))
    }
    private static func validateTree(_ root: URL, uid: uid_t) throws {
        var pending = [root], count = 0
        while let directory = pending.popLast() {
            for name in try FileManager.default.contentsOfDirectory(atPath: directory.path) {
                count += 1
                guard count <= 5000 else { throw Refusal(reason: "seeded demo tree entry bound exceeded") }
                let url = directory.appendingPathComponent(name)
                var info = stat()
                guard physical(url.path) == url.path, lstat(url.path, &info) == 0, info.st_uid == uid else {
                    throw Refusal(reason: "seeded demo tree ownership or symlink refused")
                }
                if (info.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR) {
                    guard (info.st_mode & 0o777) == 0o700 else { throw Refusal(reason: "seeded demo directory mode refused") }
                    pending.append(url)
                } else {
                    guard (info.st_mode & mode_t(S_IFMT)) == mode_t(S_IFREG), info.st_nlink == 1,
                          [mode_t(0o600), mode_t(0o700)].contains(info.st_mode & 0o777) else {
                        throw Refusal(reason: "seeded demo tree file type or mode refused")
                    }
                }
            }
        }
    }
    static func digest(_ url: URL) throws -> String {
        try digestArtifact(url, maximum: 268435456)
    }
    private static func digestArtifact(_ url: URL, maximum: Int) throws -> String {
        let fd = url.path.withCString { Darwin.open($0, O_RDONLY | O_NOFOLLOW | O_NONBLOCK) }
        guard fd >= 0 else { throw Refusal(reason: "seeded demo executable open refused") }
        defer { Darwin.close(fd) }
        var info = stat()
        guard fstat(fd, &info) == 0, (info.st_mode & mode_t(S_IFMT)) == mode_t(S_IFREG),
              info.st_uid == getuid(), (info.st_mode & 0o777) == 0o700, info.st_nlink == 1,
              info.st_size > 0, info.st_size <= maximum else { throw Refusal(reason: "seeded demo executable descriptor refused") }
        let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
        var hash = SHA256(), count = 0
        while let bytes = try handle.read(upToCount: 1048576), !bytes.isEmpty {
            count += bytes.count
            guard count <= maximum else { throw Refusal(reason: "seeded demo executable byte bound exceeded") }
            hash.update(data: bytes)
        }
        guard count == info.st_size else { throw Refusal(reason: "seeded demo executable changed while reading") }
        return hash.finalize().map { String(format: "%02x", $0) }.joined()
    }

    /// JSONSerialization establishes grammar; this bounded lexical pass rejects
    /// duplicate decoded keys (including escaped spellings) at every depth.
    private struct MarkerKeys {
        let bytes: [UInt8]
        var index = 0
        var values = 0
        var rootValues: [String: Data] = [:]
        mutating func validate() throws -> [String: Data] {
            try value(depth: 0); whitespace()
            guard index == bytes.count else { throw Refusal(reason: "seeded demo marker trailing data") }
            return rootValues
        }
        mutating func whitespace() { while index < bytes.count && [9, 10, 13, 32].contains(bytes[index]) { index += 1 } }
        mutating func string() throws -> String {
            whitespace(); let start = index
            guard index < bytes.count, bytes[index] == 34 else { throw Refusal(reason: "seeded demo marker key refused") }
            index += 1
            while index < bytes.count {
                if bytes[index] == 92 { index += 2; continue }
                if bytes[index] == 34 {
                    index += 1
                    guard let result = try? JSONDecoder().decode(String.self, from: Data(bytes[start..<index])) else {
                        throw Refusal(reason: "seeded demo marker string refused")
                    }
                    return result
                }
                index += 1
            }
            throw Refusal(reason: "seeded demo marker unterminated string")
        }
        mutating func value(depth: Int) throws {
            whitespace(); values += 1
            guard depth <= 32, values <= 4096, index < bytes.count else { throw Refusal(reason: "seeded demo marker structure bound") }
            switch bytes[index] {
            case 123:
                index += 1; whitespace(); var keys = Set<String>()
                if index < bytes.count, bytes[index] == 125 { index += 1; return }
                while true {
                    let key = try string()
                    guard keys.insert(key).inserted else { throw Refusal(reason: "seeded demo marker duplicate key") }
                    whitespace()
                    guard index < bytes.count, bytes[index] == 58 else { throw Refusal(reason: "seeded demo marker colon refused") }
                    index += 1; whitespace(); let start = index
                    try value(depth: depth + 1)
                    if depth == 0 { rootValues[key] = Data(bytes[start..<index]) }
                    whitespace()
                    guard index < bytes.count else { throw Refusal(reason: "seeded demo marker object refused") }
                    if bytes[index] == 125 { index += 1; return }
                    guard bytes[index] == 44 else { throw Refusal(reason: "seeded demo marker comma refused") }
                    index += 1
                }
            case 91:
                index += 1; whitespace()
                if index < bytes.count, bytes[index] == 93 { index += 1; return }
                while true {
                    try value(depth: depth + 1); whitespace()
                    guard index < bytes.count else { throw Refusal(reason: "seeded demo marker array refused") }
                    if bytes[index] == 93 { index += 1; return }
                    guard bytes[index] == 44 else { throw Refusal(reason: "seeded demo marker array comma refused") }
                    index += 1
                }
            case 34: _ = try string()
            default:
                let start = index
                while index < bytes.count && ![9, 10, 13, 32, 44, 93, 125].contains(bytes[index]) { index += 1 }
                guard index > start else { throw Refusal(reason: "seeded demo marker value refused") }
            }
        }
    }
}
