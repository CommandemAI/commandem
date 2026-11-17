import AppKit
import CryptoKit
import Darwin
import Foundation

/// DEBUG test admission only. Never constructs an alternate application/view.
enum OperationLiveFixture {
    static let bundlePrefix = "org.commandem.fixture.operation."
    struct Refusal: Error { let reason: String }
    static func requested(environment: [String: String], bundleID: String?) -> Bool {
        environment.keys.contains { $0.hasPrefix("COMMANDEM_OPERATION_LIVE_") }
            || environment["COMMANDEM_OPERATION_PLAN_ONLY"] != nil
            || bundleID?.hasPrefix(bundlePrefix) == true
    }
    static func admitBeforeNormalApplication() throws {
#if DEBUG
        _ = try admission.get() // The immutable result is frozen before App properties.
#else
        guard !requested(environment: ProcessInfo.processInfo.environment, bundleID: HarnessPrefsIsolation.applicationBundle.bundleIdentifier) else {
            throw Refusal(reason: "Operation live fixture requires the reviewed DEBUG executable")
        }
#endif
    }
#if DEBUG
    private static let admission: Result<Configuration?, Error> = Result {
        let env = ProcessInfo.processInfo.environment
        guard requested(environment: env, bundleID: HarnessPrefsIsolation.applicationBundle.bundleIdentifier) else { return nil }
        return try Configuration.validate(environment: env,
            bundleID: HarnessPrefsIsolation.applicationBundle.bundleIdentifier, bundlePath: HarnessPrefsIsolation.applicationBundle.bundleURL.path,
            info: HarnessPrefsIsolation.applicationBundle.infoDictionary ?? [:], foundationHome: NSHomeDirectory(),
            foundationTemporary: NSTemporaryDirectory())
    }
    static var configuration: Configuration? { try? admission.get() }
    static var active: Bool { configuration != nil }
    struct Configuration {
        let root: URL
        let nonce: String
        let bundleID: String
        let cli: URL // Reviewed logging shim, not the Go executable.
        let backend: URL // Hash-pinned real Go CLI delegated by the shim.
        let cliSHA256: String
        let backendSHA256: String
        var captures: URL { root.appendingPathComponent("captures") }
        var receipts: URL { root.appendingPathComponent("receipts") }
        var expectedRefs: [String] { ["CedarFixture@m-0000000a", "CedarFixture@m-0000000b"] }
        var expectedControlIDs: [String] { expectedRefs.map { "operation.select." + $0 } }

        // Explicit input seam: validation tests never set process environment,
        // mutate global configuration, launch the App or invoke an executable.
        static func validate(environment env: [String: String], bundleID: String?, bundlePath: String,
                             info: [String: Any], foundationHome: String, foundationTemporary: String,
                             uid: uid_t = getuid()) throws -> Configuration {
            func refuse(_ message: String) throws -> Never { throw Refusal(reason: message) }
            let allowed: Set<String> = ["PATH", "HOME", "CFFIXED_USER_HOME", "TMPDIR", "LANG", "LC_ALL",
                "CODEX_HOME", "CLAUDE_CONFIG_DIR", "COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR",
                "COMMANDEM_NO_DOTENV", "COMMANDEM_SOAK", "COMMANDEM_LIVE_SNAPSHOT",
                "COMMANDEM_OPERATION_PLAN_ONLY", "COMMANDEM_RENDER_NO_NOTIFY",
                "COMMANDEM_OPERATION_LIVE_ROOT", "COMMANDEM_OPERATION_LIVE_NONCE",
                "COMMANDEM_OPERATION_LIVE_CLI_SHA256", "COMMANDEM_OPERATION_LIVE_BACKEND_SHA256",
                "COMMANDEM_OPERATION_LIVE_APP_SHA256"]
            guard Set(env.keys).isSubset(of: allowed), env["PATH"] == "/usr/bin:/bin",
                  env["COMMANDEM_NO_DOTENV"] == "1", env["COMMANDEM_SOAK"] == "1",
                  env["COMMANDEM_OPERATION_PLAN_ONLY"] == "1", env["COMMANDEM_RENDER_NO_NOTIFY"] == "1",
                  let nonce = env["COMMANDEM_OPERATION_LIVE_NONCE"], nonce.count == 32,
                  nonce.allSatisfy({ "0123456789abcdef".contains($0) }),
                  let path = env["COMMANDEM_OPERATION_LIVE_ROOT"],
                  path == "/private/tmp/commandem-operation-live-" + nonce,
                  bundleID == OperationLiveFixture.bundlePrefix + nonce else {
                try refuse("exact isolated fixture environment and unique bundle identity required")
            }
            let root = URL(fileURLWithPath: path, isDirectory: true)
            func child(_ relative: String) -> URL { root.appendingPathComponent(relative) }
            func physical(_ value: String) -> String? {
                guard let pointer = realpath(value, nil) else { return nil }
                defer { free(pointer) }; return String(cString: pointer)
            }
            func admit(_ url: URL, directory: Bool, mode: mode_t) throws {
                var s = stat()
                guard physical(url.path) == url.path, lstat(url.path, &s) == 0,
                      (s.st_mode & mode_t(S_IFMT)) == mode_t(directory ? S_IFDIR : S_IFREG),
                      s.st_uid == uid, (s.st_mode & mode_t(0o777)) == mode,
                      directory || s.st_nlink == 1 else { try refuse("fixture path type/owner/mode/physical identity refused") }
            }
            func read(_ url: URL, mode: mode_t = 0o600, maximum: Int = 65536) throws -> Data {
                try admit(url, directory: false, mode: mode)
                let fd = url.path.withCString { Darwin.open($0, O_RDONLY | O_NOFOLLOW) }
                guard fd >= 0 else { try refuse("fixture nofollow input open refused") }
                let handle = FileHandle(fileDescriptor: fd, closeOnDealloc: false)
                defer { try? handle.close() }
                var s = stat()
                guard fstat(fd, &s) == 0, (s.st_mode & mode_t(S_IFMT)) == mode_t(S_IFREG),
                      s.st_uid == uid, s.st_nlink == 1, (s.st_mode & mode_t(0o777)) == mode,
                      s.st_size >= 0, s.st_size <= maximum else { try refuse("fixture input descriptor refused") }
                let bytes = try handle.read(upToCount: maximum + 1) ?? Data()
                guard bytes.count == s.st_size, bytes.count <= maximum else { try refuse("fixture input changed or exceeded bound") }
                return bytes
            }
            func names(_ relative: String) throws -> Set<String> {
                Set(try FileManager.default.contentsOfDirectory(atPath: child(relative).path))
            }
            try admit(root, directory: true, mode: 0o700)
            for relative in ["home", "tmp", "go", "swift-support", "providers",
                             "providers/codex", "providers/claude", "bin", "workspace", "captures", "receipts",
                             "OperationLiveFixture.app", "OperationLiveFixture.app/Contents",
                             "OperationLiveFixture.app/Contents/MacOS"] {
                try admit(child(relative), directory: true, mode: 0o700)
            }
            for (key, relative) in [("HOME", "home"), ("CFFIXED_USER_HOME", "home"), ("TMPDIR", "tmp"),
                                    ("COMMANDEM_HOME", "go"), ("COMMANDEM_SUPPORT_DIR", "swift-support"),
                                    ("CODEX_HOME", "providers/codex"), ("CLAUDE_CONFIG_DIR", "providers/claude"),
                                    ("COMMANDEM_LIVE_SNAPSHOT", "captures")] {
                guard env[key] == child(relative).path else { try refuse("fixture environment directory binding refused") }
            }
            // The CLI and app share the canonical support root. Seed admission
            // must secure that root rather than the lower-priority COMMANDEM_HOME.
            let support = CommandemSupportDir.resolve(environment: env,
                applicationSupport: child("home/Library/Application Support"))
            guard support.path == child("swift-support").path else {
                try refuse("fixture canonical support directory binding refused")
            }
            try admit(support.appendingPathComponent("projects"), directory: true, mode: 0o700)
            guard foundationHome == child("home").path,
                  foundationTemporary == child("tmp").path || foundationTemporary == child("tmp").path + "/",
                  bundlePath == child("OperationLiveFixture.app").path,
                  info["OperationLiveFixtureNonce"] as? String == nonce,
                  info["CFBundleExecutable"] as? String == "OperationLiveFixture",
                  info["CFBundlePackageType"] as? String == "APPL" else {
                try refuse("actual Foundation home/temp or bundle metadata is not isolated")
            }
            for key in ["CFBundleURLTypes", "CFBundleDocumentTypes", "UTExportedTypeDeclarations", "UTImportedTypeDeclarations"] {
                guard info[key] == nil else { try refuse("fixture cannot register URL/document/type handlers") }
            }
            for relative in ["home", "tmp", "go", "providers/codex", "providers/claude", "captures"] {
                guard try names(relative).isEmpty else { try refuse("fixture initial private directories must be empty") }
            }
            guard Set(try FileManager.default.contentsOfDirectory(atPath: support.path)) == ["projects", "agents.runner.stop"],
                  Set(try FileManager.default.contentsOfDirectory(atPath: support.appendingPathComponent("projects").path)) == ["CedarFixture.toml"],
                  try names("workspace") == ["commandem.toml"],
                  try names("receipts") == ["argv.jsonl"],
                  try read(support.appendingPathComponent("agents.runner.stop")) == Data("stop\n".utf8),
                  try read(child("receipts/argv.jsonl")).isEmpty else { try refuse("fixture seed allowlist refused") }
            let seed = "name = \"CedarFixture\"\nworking_dir = \"\(child("workspace").path)\"\nforge = \"none\"\n\n[op]\nmissions = [\"m-0000000a\", \"m-0000000b\"]\n\n[[mission]]\nid = \"m-0000000a\"\ntitle = \"Preview first fixture Mission\"\nstatus = \"now\"\n\n[[mission]]\nid = \"m-0000000b\"\ntitle = \"Preview second fixture Mission\"\nstatus = \"next\"\n"
            guard try read(child("workspace/commandem.toml")) == Data(seed.utf8),
                  try read(support.appendingPathComponent("projects/CedarFixture.toml")) == Data(seed.utf8) else {
                try refuse("only exact synthetic two-Mission registry/manifest seed is admitted")
            }
            let cli = child("bin/commandem"), backend = child("bin/commandem-real")
            var pins: [String: String] = [:]
            for (key, url) in [("COMMANDEM_OPERATION_LIVE_CLI_SHA256", cli),
                               ("COMMANDEM_OPERATION_LIVE_BACKEND_SHA256", backend),
                               ("COMMANDEM_OPERATION_LIVE_APP_SHA256", child("OperationLiveFixture.app/Contents/MacOS/OperationLiveFixture"))] {
                guard let pin = env[key], pin.count == 64, pin.allSatisfy({ "0123456789abcdef".contains($0) }),
                      SHA256.hash(data: try read(url, mode: 0o700, maximum: 268435456)).map({ String(format: "%02x", $0) }).joined() == pin else {
                    try refuse("fixture executable does not match reviewed byte pin")
                }
                pins[key] = pin
            }
            // Validate the complete bounded tree without following symlinks.
            var pending = [root], count = 0
            while let directory = pending.popLast() {
                for name in try FileManager.default.contentsOfDirectory(atPath: directory.path) {
                    count += 1; guard count <= 8192 else { try refuse("fixture tree bound exceeded") }
                    let url = directory.appendingPathComponent(name); var s = stat()
                    guard physical(url.path) == url.path, lstat(url.path, &s) == 0, s.st_uid == uid else { try refuse("fixture tree entry refused") }
                    if (s.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR) {
                        guard (s.st_mode & 0o777) == 0o700 else { try refuse("fixture directory mode refused") }; pending.append(url)
                    } else {
                        guard (s.st_mode & mode_t(S_IFMT)) == mode_t(S_IFREG), s.st_nlink == 1,
                              [mode_t(0o600), mode_t(0o700)].contains(s.st_mode & 0o777) else { try refuse("fixture regular file refused") }
                    }
                }
            }
            return Configuration(root: root, nonce: nonce, bundleID: bundleID!, cli: cli, backend: backend,
                cliSHA256: pins["COMMANDEM_OPERATION_LIVE_CLI_SHA256"]!, backendSHA256: pins["COMMANDEM_OPERATION_LIVE_BACKEND_SHA256"]!)
        }
    }
    static func record(_ stage: String, selectedIDs: [String] = [], previewPresses: Int = 0,
                       captures: [[String: Any]] = [], outcome: String = "IN_PROGRESS") throws {
        guard let config = configuration, stage.range(of: "^[a-z0-9-]{1,64}$", options: .regularExpression) != nil else {
            throw Refusal(reason: "fixture receipt identity unavailable")
        }
        let payload: [String: Any] = ["schema": "commandem.operation-live-fixture/1", "nonce": config.nonce,
            "bundle_id": config.bundleID, "cli_sha256": config.cliSHA256, "backend_sha256": config.backendSHA256,
            "phase": stage, "selected_control_ids": selectedIDs, "preview_presses": previewPresses, "save_presses": 0,
            "captures": captures, "outcome": outcome]
        let bytes = try JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys])
        guard bytes.count <= 1048576 else { throw Refusal(reason: "fixture receipt bound exceeded") }
        let d = config.receipts.path.withCString { Darwin.open($0, O_RDONLY | O_DIRECTORY | O_NOFOLLOW) }
        guard d >= 0 else { throw Refusal(reason: "fixture receipt directory unavailable") }; defer { Darwin.close(d) }
        var s = stat()
        guard fstat(d, &s) == 0, s.st_uid == getuid(), (s.st_mode & mode_t(S_IFMT)) == mode_t(S_IFDIR),
              (s.st_mode & mode_t(0o777)) == 0o700 else { throw Refusal(reason: "fixture receipt directory changed") }
        let fd = (stage + ".json").withCString { openat(d, $0, O_WRONLY | O_CREAT | O_EXCL | O_NOFOLLOW, mode_t(0o600)) }
        guard fd >= 0 else { throw Refusal(reason: "fixture receipt exclusive create refused") }
        let file = FileHandle(fileDescriptor: fd, closeOnDealloc: false); defer { try? file.close() }
        guard fstat(fd, &s) == 0, s.st_uid == getuid(), s.st_nlink == 1, (s.st_mode & mode_t(S_IFMT)) == mode_t(S_IFREG),
              fchmod(fd, mode_t(0o600)) == 0 else { throw Refusal(reason: "fixture receipt descriptor refused") }
        try file.write(contentsOf: bytes)
    }
#endif
}
