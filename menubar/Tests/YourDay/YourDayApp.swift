import Foundation
import XCTest

/// One action for the app-side hook (YourDayHook.swift). Factories cover the
/// interface in the shared design doc; flow lanes add their own with `.raw`.
struct YourDayAction {
    var name: String
    var params: [String: Any] = [:]

    static func openMenu(_ target: String, index: Int = 0, project: String? = nil) -> YourDayAction {
        var params: [String: Any] = ["target": target, "index": index]
        if let project { params["project"] = project }
        return YourDayAction(name: "openMenu", params: params)
    }
    static func chooseMenuItem(_ title: String) -> YourDayAction {
        YourDayAction(name: "chooseMenuItem", params: ["title": title])
    }
    static func sendMessage(project: String, tab: Int = 0, agent: String = "claude", text: String,
                            mode: String = "default") -> YourDayAction {
        YourDayAction(name: "sendMessage", params: ["project": project, "tab": tab, "agent": agent, "text": text, "mode": mode])
    }
    static func selectProject(_ project: String) -> YourDayAction {
        YourDayAction(name: "selectProject", params: ["project": project])
    }
    static func selectTab(project: String, id: Int) -> YourDayAction {
        YourDayAction(name: "selectTab", params: ["project": project, "id": id])
    }
    static func reloadHistory(project: String, tab: Int = 0, agent: String = "claude") -> YourDayAction {
        YourDayAction(name: "reloadHistory", params: ["project": project, "tab": tab, "agent": agent])
    }
    static func raw(_ name: String, _ params: [String: Any] = [:]) -> YourDayAction {
        YourDayAction(name: name, params: params)
    }
}

struct YourDayResult {
    var ok: Bool
    var detail: String
    var data: [String: Any]
    var state: [String: Any]
}

enum YourDayError: Error, CustomStringConvertible {
    case timeout(String)
    case setup(String)
    var description: String {
        switch self {
        case .timeout(let m): return "timeout: \(m)"
        case .setup(let m): return "setup: \(m)"
        }
    }
}

/// Launches the REAL built app (the signed debug executable, the same binary
/// `make live-snapshots` runs) with an isolated environment, and drives it
/// through the file-based hook. Never touches the owner's running app, real
/// support directory or real preferences: the environment is built from
/// scratch (nothing inherited), prefs are isolated by the harness re-exec.
final class YourDayApp {
    let root: URL
    let home: URL
    let support: URL
    let captures: URL
    private(set) var process: Process?
    private var launchCount = 0
    /// A per-run hard link to the app executable, beside the original so the
    /// SwiftPM resource bundles still resolve. The harness derives the app's
    /// preferences domain from the executable's NAME, so a unique name gives
    /// this run its own domain; concurrent runs (other workbenches) would
    /// otherwise share, wipe and race on one domain.
    private var executableLink: URL?
    private var prefsDomain: String { (executableLink?.lastPathComponent ?? "CommandemMenuBar") + "-harness" }

    /// Provider-binary overrides, one per agent. Keys are env names.
    var extraEnvironment: [String: String] = [:]

    private static func env(_ name: String) throws -> String {
        guard let v = ProcessInfo.processInfo.environment[name], !v.isEmpty else {
            throw YourDayError.setup("\(name) is not set; run through `make your-day`")
        }
        return v
    }

    init(name: String) throws {
        let base = try YourDayApp.env("YOUR_DAY_RUN_DIR")
        root = URL(fileURLWithPath: base).appendingPathComponent(name, isDirectory: true)
        home = root.appendingPathComponent("home", isDirectory: true)
        support = root.appendingPathComponent("support", isDirectory: true)
        captures = root.appendingPathComponent("captures", isDirectory: true)
        let fm = FileManager.default
        try? fm.removeItem(at: root)
        for d in [home.appendingPathComponent("go/bin"), support, captures, root.appendingPathComponent("tmp")] {
            try fm.createDirectory(at: d, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
        }
        // The app resolves the CLI from $HOME/go/bin: hand it the freshly built one.
        try fm.createSymbolicLink(at: home.appendingPathComponent("go/bin/commandem"),
                                  withDestinationURL: URL(fileURLWithPath: try YourDayApp.env("YOUR_DAY_CLI")))
        let seed = Process()
        seed.executableURL = URL(fileURLWithPath: "/bin/sh")
        seed.arguments = [try YourDayApp.env("YOUR_DAY_SEED"), support.path]
        seed.standardOutput = FileHandle.nullDevice
        try seed.run(); seed.waitUntilExit()
        guard seed.terminationStatus == 0 else { throw YourDayError.setup("fixture registry seed failed") }
    }

    var logURL: URL { root.appendingPathComponent("app.log") }
    var chatEventsLog: URL { support.appendingPathComponent("chat_events.log") }
    var fakeAgentLog: URL { root.appendingPathComponent("fakeagent.log") }
    var hookRoot: URL { support.appendingPathComponent("your-day") }

    private func environment() throws -> [String: String] {
        let fake = try YourDayApp.env("YOUR_DAY_FAKEAGENTS")
        var e: [String: String] = [
            "HOME": home.path, "CFFIXED_USER_HOME": home.path,
            "TMPDIR": root.appendingPathComponent("tmp").path + "/",
            "PATH": "/usr/bin:/bin:/usr/sbin:/sbin",
            "COMMANDEM_HOME": support.path, "COMMANDEM_SUPPORT_DIR": support.path,
            "COMMANDEM_NO_DOTENV": "1",
            "COMMANDEM_YOUR_DAY": "1",
            // The live-harness marker: isolates prefs (re-exec under a throwaway
            // domain), bypasses the singleton locks, silences notifications.
            "COMMANDEM_LIVE_SNAPSHOT": captures.path,
            "COMMANDEM_PRIVACY_MODE": "standard",
            "COMMANDEM_CLAUDE_BIN": fake + "/claude", "COMMANDEM_CODEX_BIN": fake + "/codex",
            "COMMANDEM_GEMINI_BIN": fake + "/gemini", "COMMANDEM_ANTIGRAVITY_BIN": fake + "/antigravity",
            "COMMANDEM_GROK_BIN": fake + "/grok",
            "FAKE_AGENT_LOG": fakeAgentLog.path,
        ]
        // Prefs persist across a relaunch inside one run (the interrupted and
        // approval marks live there). The first launch wipes the throwaway
        // domain; quit() wipes it again.
        if launchCount > 1 { e["COMMANDEM_HARNESS_KEEP_PREFS"] = "1" }
        // Fake-agent script selection travels from the test process to the app.
        for (k, v) in ProcessInfo.processInfo.environment where k.hasPrefix("FAKE_AGENT_") && k != "FAKE_AGENT_LOG" { e[k] = v }
        for (k, v) in extraEnvironment { e[k] = v }
        return e
    }

    /// Starts the app and waits until its hook answers a ping.
    func launch(timeout: TimeInterval = 90) throws {
        launchCount += 1
        try? FileManager.default.removeItem(at: hookRoot.appendingPathComponent("ready.json"))
        FileManager.default.createFile(atPath: logURL.path, contents: nil)
        let p = Process()
        p.executableURL = try uniqueExecutable()
        p.environment = try environment()
        let log = try FileHandle(forWritingTo: logURL)
        log.seekToEndOfFile()
        p.standardOutput = log
        p.standardError = log
        try p.run()
        process = p
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if !p.isRunning { throw YourDayError.setup("app exited early (status \(p.terminationStatus)); see \(logURL.path)") }
            if FileManager.default.fileExists(atPath: hookRoot.appendingPathComponent("ready.json").path) {
                let r = try perform(.raw("ping"), timeout: 30)
                if r.ok { return }
            }
            Thread.sleep(forTimeInterval: 0.25)
        }
        throw YourDayError.timeout("hook did not come up; see \(logURL.path)")
    }

    private func uniqueExecutable() throws -> URL {
        if let link = executableLink { return link }
        let original = URL(fileURLWithPath: try YourDayApp.env("YOUR_DAY_APP")).resolvingSymlinksInPath()
        let token = UUID().uuidString.prefix(8).lowercased()
        let link = original.deletingLastPathComponent().appendingPathComponent("\(original.lastPathComponent)-yd\(token)")
        try FileManager.default.linkItem(at: original, to: link)
        executableLink = link
        return link
    }

    /// Graceful quit, then launch again with the same support dir and HOME.
    func relaunchPlanned() throws {
        let r = try perform(.raw("relaunchPlanned"), timeout: 15)
        guard r.ok else { throw YourDayError.setup("relaunch refused: \(r.detail)") }
        try waitForExit(60)
        try launch()
    }

    /// kill -9 the app (no quit handlers run), then launch again.
    func killHard(relaunch: Bool = true) throws {
        if let p = process, p.isRunning { kill(p.processIdentifier, SIGKILL); p.waitUntilExit() }
        if relaunch { try launch() }
    }

    func quit() {
        _ = try? perform(.raw("quit"), timeout: 5)
        if (try? waitForExit(15)) == nil, let p = process, p.isRunning { kill(p.processIdentifier, SIGKILL); p.waitUntilExit() }
        // Run end: leave no throwaway prefs behind.
        let d = Process()
        d.executableURL = URL(fileURLWithPath: "/usr/bin/defaults")
        d.arguments = ["delete", prefsDomain]
        d.standardError = FileHandle.nullDevice
        try? d.run(); d.waitUntilExit()
        if let link = executableLink { try? FileManager.default.removeItem(at: link); executableLink = nil }
    }

    private func waitForExit(_ seconds: TimeInterval) throws {
        let deadline = Date().addingTimeInterval(seconds)
        while let p = process, p.isRunning, Date() < deadline { Thread.sleep(forTimeInterval: 0.1) }
        if process?.isRunning == true { throw YourDayError.timeout("app did not exit") }
    }

    private var sequence = 0

    @discardableResult
    func perform(_ action: YourDayAction, timeout: TimeInterval = 60) throws -> YourDayResult {
        sequence += 1
        let id = String(format: "a%d-%04d-%@", launchCount, sequence, action.name)
        let inbox = hookRoot.appendingPathComponent("inbox")
        let outbox = hookRoot.appendingPathComponent("outbox/\(id).json")
        let body = try JSONSerialization.data(withJSONObject: ["id": id, "action": action.name, "params": action.params])
        let tmp = inbox.appendingPathComponent(".\(id).tmp")
        try body.write(to: tmp)
        try FileManager.default.moveItem(at: tmp, to: inbox.appendingPathComponent("\(id).json"))
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if let data = try? Data(contentsOf: outbox),
               let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] {
                return YourDayResult(ok: obj["ok"] as? Bool ?? false, detail: obj["detail"] as? String ?? "",
                                     data: obj["data"] as? [String: Any] ?? [:],
                                     state: obj["state"] as? [String: Any] ?? [:])
            }
            if let p = process, !p.isRunning { throw YourDayError.setup("app exited during \(action.name)") }
            Thread.sleep(forTimeInterval: 0.1)
        }
        throw YourDayError.timeout("action \(action.name)")
    }

    func state() throws -> [String: Any] { try perform(.raw("state")).state }

    func capture(name: String) {
        _ = try? perform(.raw("capture", ["name": name]), timeout: 30)
    }

    /// Polls `chat_events.log` (the app's own breadcrumbs) for a line matching
    /// `pattern`; returns the first match.
    func waitFor(logLine pattern: String, timeout: TimeInterval, since offset: UInt64 = 0) throws -> String {
        let regex = try NSRegularExpression(pattern: pattern)
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            if let data = try? Data(contentsOf: chatEventsLog), UInt64(data.count) > offset,
               let text = String(data: data.suffix(from: Int(offset)), encoding: .utf8) {
                for line in text.split(separator: "\n") {
                    let s = String(line)
                    if regex.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)) != nil { return s }
                }
            }
            Thread.sleep(forTimeInterval: 0.2)
        }
        throw YourDayError.timeout("no chat_events.log line matching \(pattern)")
    }

    /// Current size of chat_events.log, to scope `waitFor(since:)` to new lines.
    var logOffset: UInt64 { UInt64((try? Data(contentsOf: chatEventsLog).count) ?? 0) }

    /// Polls the hook state until `check` is true.
    func waitForState(timeout: TimeInterval, _ check: ([String: Any]) -> Bool) throws -> [String: Any] {
        let deadline = Date().addingTimeInterval(timeout)
        var last: [String: Any] = [:]
        while Date() < deadline {
            last = try state()
            if check(last) { return last }
            Thread.sleep(forTimeInterval: 0.3)
        }
        throw YourDayError.timeout("state condition; last state chats=\((last["chats"] as? [[String: Any]])?.count ?? -1)")
    }
}

/// Appends one flow verdict to the run's report fragment directory. The runner
/// (scripts/your-day.sh) merges fragments into report-<timestamp>.json.
enum YourDayReport {
    static func record(flow: String, pass: Bool, evidence: [String], failure: String? = nil) {
        guard let dir = ProcessInfo.processInfo.environment["YOUR_DAY_REPORT_PARTS"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        let obj: [String: Any] = ["name": flow, "pass": pass, "evidence": evidence, "failure": failure ?? ""]
        if let data = try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys]) {
            try? data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("\(flow).json"))
        }
    }
}

extension YourDayReport {
    /// Run-level facts (screen recording state, ...) merged into the report.
    static func recordMeta(_ meta: [String: Any]) {
        guard let dir = ProcessInfo.processInfo.environment["YOUR_DAY_REPORT_PARTS"] else { return }
        try? FileManager.default.createDirectory(atPath: dir, withIntermediateDirectories: true)
        if let data = try? JSONSerialization.data(withJSONObject: meta, options: [.sortedKeys]) {
            try? data.write(to: URL(fileURLWithPath: dir).appendingPathComponent("_meta.json"))
        }
    }
}

/// Base class: skips unless run by `make your-day`, so the ordinary Swift
/// cohorts (which also see this target) never launch an app.
class YourDayTestCase: XCTestCase {
    override func setUpWithError() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["YOUR_DAY_RUN"] == "1",
                          "YourDayTests run only through `make your-day`")
        continueAfterFailure = false
    }
}
