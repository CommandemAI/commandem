import Foundation

/// Stored debug switches (Mission m-1bc9e5a5, "Relaunch, trace and update from
/// the app, not Terminal"). Trigger: the owner had to quit and relaunch from
/// Terminal with `open --env COMMANDEM_TRACE_CHANGES=1 ...` to get a trace, and a
/// normal relaunch lost it. Mechanism: the switches lived only in the process
/// environment, which a relaunch does not carry. Change: a small file in the
/// support directory that `ProcessInfo.commandemEnv` falls back to when the
/// environment variable is unset. The environment always wins.
///
/// File: `<support>/diagnostics/switches.json`
/// `{"schema":1,"switches":{"TRACE_CHANGES":"1"}}`. Keys are the name after
/// `COMMANDEM_`. State files evolve additively: a newer schema is never
/// rewritten, and a corrupt file is moved to `switches.json.corrupt`.
enum DebugSwitches {
    static let schema = 1

    struct Switch: Identifiable, Equatable {
        let name: String          // after COMMANDEM_, e.g. TRACE_CHANGES
        let title: String
        let summary: String       // what it records and what it costs
        let defaultOn: Bool       // on unless the value is "0"
        var id: String { name }
        var envName: String { "COMMANDEM_\(name)" }
    }

    static let known: [Switch] = [
        Switch(name: "TRACE_CHANGES", title: "Name what redraws the window",
               summary: "Records which property made the main window redraw. Heavy: it slows the app while on.",
               defaultOn: false),
        Switch(name: "TRACE_RENDERS", title: "Count redraws and catch storms",
               summary: "Counts redraws per view and flags a redraw storm. Cheap, and on by default.",
               defaultOn: true),
        Switch(name: "TRACE_LINKS", title: "Trace chat link and option clicks",
               summary: "Records each stage a chat link or option chip passes through. Cheap, no message text.",
               defaultOn: false),
        Switch(name: "TRACE_AUTOSCROLL", title: "Trace chat auto-follow",
               summary: "Records scroll geometry and each follow decision. Cheap, no message text, file capped at 128 KB.",
               defaultOn: false),
        Switch(name: "TRACE_MAILBOX_LOCKS", title: "Trace mailbox locks",
               summary: "Records when a mailbox lock is taken and released. Cheap, one line per lock.",
               defaultOn: false),
    ]

    // MARK: file

    /// Under XCTest the real support directory must never be read: stored
    /// switches only apply there when COMMANDEM_SUPPORT_DIR points elsewhere.
    static func storedLookupAllowed(environment: [String: String]) -> Bool {
        if environment["XCTestConfigurationFilePath"] != nil || environment["XCTestBundlePath"] != nil {
            return !(environment["COMMANDEM_SUPPORT_DIR"] ?? "").isEmpty
        }
        return true
    }

    static func fileURL(supportDir: URL) -> URL {
        supportDir.appendingPathComponent("diagnostics", isDirectory: true)
            .appendingPathComponent("switches.json")
    }

    private struct Document: Codable {
        var schema: Int
        var switches: [String: String]
    }

    /// Stored values, or empty when the file is missing, newer, or corrupt.
    static func load(supportDir: URL) -> [String: String] {
        guard let data = try? Data(contentsOf: fileURL(supportDir: supportDir)),
              let doc = try? JSONDecoder().decode(Document.self, from: data) else { return [:] }
        return doc.switches
    }

    enum SaveError: Error, Equatable { case newerSchema }

    /// Atomic write. Refuses a file stamped with a newer schema; moves a
    /// corrupt file aside first.
    static func save(_ values: [String: String], supportDir: URL) throws {
        let url = fileURL(supportDir: supportDir)
        let fm = FileManager.default
        if let data = try? Data(contentsOf: url) {
            if let doc = try? JSONDecoder().decode(Document.self, from: data) {
                if doc.schema > schema { throw SaveError.newerSchema }
            } else {
                let aside = url.appendingPathExtension("corrupt")
                try? fm.removeItem(at: aside)
                try? fm.moveItem(at: url, to: aside)
            }
        }
        try fm.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        let enc = JSONEncoder()
        enc.outputFormatting = [.prettyPrinted, .sortedKeys]
        try enc.encode(Document(schema: schema, switches: values)).write(to: url, options: .atomic)
    }

    // MARK: lookup

    private static let cacheLock = NSLock()
    nonisolated(unsafe) private static var cache: [String: String]?

    /// Process-wide stored values, read once (switches apply on the next launch).
    static func storedValues() -> [String: String] {
        cacheLock.lock(); defer { cacheLock.unlock() }
        if let cache { return cache }
        let env = ProcessInfo.processInfo.environment
        let loaded = storedLookupAllowed(environment: env) ? load(supportDir: CommandemSupportDir.resolved) : [:]
        cache = loaded
        return loaded
    }

    /// The effective value: environment (canonical, then legacy), then stored.
    static func value(_ name: String, environment: [String: String], stored: [String: String]) -> String? {
        environment["COMMANDEM_\(name)"] ?? environment["POLARIS_\(name)"] ?? stored[name]
    }

    static func isOn(_ sw: Switch, environment: [String: String], stored: [String: String]) -> Bool {
        let v = value(sw.name, environment: environment, stored: stored)
        return sw.defaultOn ? v != "0" : v == "1"
    }

    /// True when a trace that is not on by default is explicitly on.
    static func anyExplicitlyOn(environment: [String: String], stored: [String: String]) -> Bool {
        known.contains { !$0.defaultOn && isOn($0, environment: environment, stored: stored) }
    }

    // MARK: trace log

    static func traceLogURL(supportDir: URL, date: Date = Date()) -> URL {
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "yyyy-MM-dd"
        return supportDir.appendingPathComponent("diagnostics", isDirectory: true)
            .appendingPathComponent("trace-\(f.string(from: date)).log")
    }

    /// At launch, when any trace is on, point stdout and stderr at the dated
    /// log so `_printChanges` and the print-based traces land in a file. A
    /// stream already redirected to a regular file (`open --stdout`) is left alone.
    @discardableResult
    static func redirectOutputIfNeeded(
        environment: [String: String] = ProcessInfo.processInfo.environment,
        stored: [String: String]? = nil, supportDir: URL = CommandemSupportDir.resolved
    ) -> URL? {
        let stored = stored ?? storedValues()
        guard anyExplicitlyOn(environment: environment, stored: stored) else { return nil }
        let url = traceLogURL(supportDir: supportDir)
        try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        let fd = open(url.path, O_WRONLY | O_CREAT | O_APPEND, 0o600)
        guard fd >= 0 else { return nil }
        defer { close(fd) }
        var redirected = false
        for target in [STDOUT_FILENO, STDERR_FILENO] {
            var st = stat()
            if fstat(target, &st) == 0, (st.st_mode & S_IFMT) == S_IFREG { continue }
            if dup2(fd, target) >= 0 { redirected = true }
        }
        if redirected { setvbuf(stdout, nil, _IOLBF, 0) }
        return redirected ? url : nil
    }
}

extension ProcessInfo {
    /// Stored switch for `name` (after COMMANDEM_), used by `commandemEnv`.
    func commandemStoredSwitch(_ name: String) -> String? {
        guard DebugSwitches.storedLookupAllowed(environment: environment) else { return nil }
        return DebugSwitches.storedValues()[name]
    }
}
