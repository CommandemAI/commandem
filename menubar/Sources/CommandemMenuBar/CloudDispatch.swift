import AppKit
import Foundation
import SwiftTerm

// CloudDispatch: dispatch a Claude Code CLOUD session from inside the app,
// with no external Terminal.app window.
//
// Trigger (owner, 2026-09-24): `commandem open --cloud` always bounced out to
// macOS Terminal.app via AppleScript (internal/actions.OpenCloud) -- the
// owner's real objection was to the external window, not to any missing
// capability, and asked for it handled "within the app's terminal, more
// gracefully" and "also... in the background".
//
// Mechanism, verified before writing a line of this file: Anthropic's CLI
// refuses to CREATE a cloud session unless stdin/stdout is a real TTY, but
// that TTY need not be a visible window -- a bare `pty.fork()` with no
// Terminal.app in the process tree at all was sufficient (probed 2026-09-24,
// created session_015DTRg5Mu6SykzcdmhnGC4R). SwiftTerm's `HeadlessTerminal`
// (a first-class, documented package feature, not a private hack) is exactly
// this: a real PTY-backed `LocalProcess` feeding a real `Terminal` emulator
// buffer with nothing rendered to screen. So dispatch runs fully off-screen by
// construction, one primitive serving both of the owner's asks: no external
// window, and nothing the user has to watch.
//
// `claude`'s own binary is resolved by shelling `commandem __resolve-claude-bin`
// (cmd/commandem/cloudresolve.go) rather than re-implementing claudebin's
// lookup order in Swift -- the app is a separate process from the Go binary
// with no import path to internal/claudebin, and a second, drifting copy of
// "where is claude" is exactly the dual-source-of-truth class this codebase's
// doctrine avoids everywhere else.

/// One dispatched cloud session's outcome, the AutoContinueOutcome pattern:
/// additive Codable fields, unknown keys ignored by future readers.
struct CloudDispatchOutcome: Codable, Equatable {
    var ts: String
    var project: String
    /// Bounded: this is a log of what was dispatched, not a transcript.
    var task_preview: String
    var status: String // "created" | "error" | "timeout"
    var title: String?
    var url: String?
    var session_id: String?
    var error: String?
    var duration_s: Double?

    init(project: String, task: String, status: String, title: String? = nil,
         url: String? = nil, sessionID: String? = nil, error: String? = nil,
         durationS: Double? = nil, ts: String = CloudDispatchOutcome.stamp()) {
        self.ts = ts
        self.project = project
        self.task_preview = String(task.prefix(200))
        self.status = status
        self.title = title
        self.url = url
        self.session_id = sessionID
        self.error = error
        self.duration_s = durationS
    }

    static func stamp(_ d: Date = Date()) -> String {
        let f = ISO8601DateFormatter()
        f.timeZone = TimeZone(identifier: "UTC")
        return f.string(from: d)
    }

    func line() -> String {
        let enc = JSONEncoder()
        enc.outputFormatting = [.sortedKeys]
        guard let d = try? enc.encode(self), let s = String(data: d, encoding: .utf8) else { return "" }
        return s
    }
}

/// Durable log at <support>/cloud_sessions.jsonl. Same shape as
/// AutoContinueOutcomeLog: size-capped by truncation, 0600, best-effort
/// (a logging failure must never surface as a dispatch failure).
enum CloudDispatchLog {
    static let maxBytes = 512 * 1024
    nonisolated(unsafe) static var pathOverride: URL?

    static var url: URL {
        pathOverride ?? ThemeStore.supportDir.appendingPathComponent("cloud_sessions.jsonl")
    }

    static func append(_ o: CloudDispatchOutcome) {
        let text = o.line()
        if text.isEmpty { return }
        write(text + "\n")
    }

    static func read() -> [CloudDispatchOutcome] {
        guard let data = try? Data(contentsOf: url),
              let text = String(data: data, encoding: .utf8) else { return [] }
        return text.split(separator: "\n").compactMap {
            try? JSONDecoder().decode(CloudDispatchOutcome.self, from: Data($0.utf8))
        }
    }

    private static func write(_ s: String) {
        let fm = FileManager.default
        let target = url
        try? fm.createDirectory(at: target.deletingLastPathComponent(), withIntermediateDirectories: true)
        if let attrs = try? fm.attributesOfItem(atPath: target.path),
           let size = attrs[.size] as? Int, size > maxBytes {
            try? fm.removeItem(at: target)
        }
        guard let d = s.data(using: .utf8) else { return }
        if let h = try? FileHandle(forWritingTo: target) {
            defer { try? h.close() }
            h.seekToEndOfFile()
            h.write(d)
        } else {
            try? d.write(to: target)
            try? fm.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
        }
    }
}

/// Parses `claude --cloud`'s own three-line success shape, read off a REAL
/// terminal emulator's resolved screen buffer (HeadlessTerminal), never a
/// hand-rolled ANSI strip over raw bytes -- a redraw (cursor reposition,
/// overwritten status line) is exactly what a naive strip gets wrong and a
/// real emulator resolves correctly by construction.
enum CloudDispatchParse {
    struct Parsed { let title: String; let url: String; let sessionID: String }

    static func parse(screenText: String) -> Parsed? {
        var title: String?, url: String?, sessionID: String?
        for raw in screenText.split(separator: "\n", omittingEmptySubsequences: false) {
            let line = raw.trimmingCharacters(in: .whitespaces)
            if let r = line.range(of: "Created cloud session: ") {
                title = String(line[r.upperBound...]).trimmingCharacters(in: .whitespaces)
            } else if let r = line.range(of: "View: ") {
                url = String(line[r.upperBound...]).trimmingCharacters(in: .whitespaces)
            } else if let r = line.range(of: "claude --teleport ") {
                sessionID = String(line[r.upperBound...]).trimmingCharacters(in: .whitespaces)
            }
        }
        guard let title, let url, let sessionID else { return nil }
        return Parsed(title: title, url: url, sessionID: sessionID)
    }
}

/// The UI half: a synchronous NSAlert prompt (multi-line, since a real task
/// spec runs to paragraphs -- see how mission 276/317.6 were actually worded)
/// and the completion notification. Deliberately AppKit, not new SwiftUI
/// state on CommandemWindow -- see the call site's comment.
@MainActor
enum CloudDispatchPrompt {
    /// Shows the prompt and returns the trimmed task text, or nil if the user
    /// cancelled or left it empty.
    static func ask(projectName: String) -> String? {
        let alert = NSAlert()
        alert.messageText = "Dispatch a cloud session for \(projectName)"
        alert.informativeText = "Runs on Anthropic's hosted infrastructure using your account's " +
            "cloud session credits, off-screen -- no Terminal.app window. You'll get a " +
            "notification with the result; nothing blocks while it runs."
        alert.addButton(withTitle: "Dispatch")
        alert.addButton(withTitle: "Cancel")

        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: 420, height: 140))
        scroll.hasVerticalScroller = true
        scroll.borderType = .bezelBorder
        let textView = NSTextView(frame: scroll.bounds)
        textView.isRichText = false
        textView.font = .systemFont(ofSize: 12)
        textView.autoresizingMask = [.width]
        scroll.documentView = textView
        alert.accessoryView = scroll
        alert.window.initialFirstResponder = textView

        guard alert.runModal() == .alertFirstButtonReturn else { return nil }
        let task = textView.string.trimmingCharacters(in: .whitespacesAndNewlines)
        return task.isEmpty ? nil : task
    }

    static func notify(_ outcome: CloudDispatchOutcome) {
        switch outcome.status {
        case "created":
            NotificationManager.shared.post(
                kind: .run,
                title: "Cloud session created: \(outcome.title ?? outcome.project)",
                body: outcome.url ?? "",
                identifier: outcome.session_id,
                project: outcome.project)
        case "timeout":
            NotificationManager.shared.post(kind: .run,
                title: "Cloud dispatch timed out: \(outcome.project)",
                body: outcome.error ?? "no result in time", project: outcome.project)
        default:
            NotificationManager.shared.post(kind: .run,
                title: "Cloud dispatch failed: \(outcome.project)",
                body: outcome.error ?? "unknown error", project: outcome.project)
        }
    }
}

/// One in-flight dispatch. Self-owning (`CloudDispatcher.active`) because a
/// fire-and-forget background operation otherwise has no view holding it
/// alive -- the same shape TerminalRegistry uses for a different lifetime
/// problem (keeping a terminal alive across navigation instead of across "no
/// UI at all").
@MainActor
final class CloudDispatcher {
    private static var active: [ObjectIdentifier: CloudDispatcher] = [:]
    /// Generous but bounded so a provisioning line is never off the grid the
    /// parser reads; real dispatches (probed) finish in single-digit seconds.
    private static let gridRows = 400
    private static let gridCols = 200
    private static let timeoutSeconds: TimeInterval = 180

    private let project: String
    private let task: String
    private let startedAt = Date()
    private var completion: ((CloudDispatchOutcome) -> Void)?
    private var headless: HeadlessTerminal?
    private var timeoutWork: DispatchWorkItem?
    private var finished = false

    private init(project: String, task: String) {
        self.project = project
        self.task = task
    }

    /// Resolves the claude binary via the Go binary (never re-implements the
    /// lookup), then dispatches headless. Always calls `completion` exactly
    /// once, on the main actor, and always logs the outcome first.
    static func dispatch(project: String, workingDir: String, task: String,
                         commandemPath: String?, completion: @escaping (CloudDispatchOutcome) -> Void) {
        guard !SeededDemoWorkspace.active else {
            let outcome = CloudDispatchOutcome(project: project, task: task, status: "error",
                error: "Demo workspace: cloud dispatch is disabled.")
            CloudDispatchLog.append(outcome)
            completion(outcome)
            return
        }
        Task { @MainActor in
            let res = await CommandemExec.capture(commandemPath: commandemPath, ["__resolve-claude-bin"])
            guard res.ok else {
                let o = CloudDispatchOutcome(project: project, task: task, status: "error",
                                             error: res.stderr.isEmpty ? res.output : res.stderr)
                CloudDispatchLog.append(o)
                completion(o)
                return
            }
            let bin = res.output.trimmingCharacters(in: .whitespacesAndNewlines)
            guard !bin.isEmpty else {
                let o = CloudDispatchOutcome(project: project, task: task, status: "error",
                                             error: "empty claude path from __resolve-claude-bin")
                CloudDispatchLog.append(o)
                completion(o)
                return
            }
            let dispatcher = CloudDispatcher(project: project, task: task)
            active[ObjectIdentifier(dispatcher)] = dispatcher
            dispatcher.completion = completion
            dispatcher.start(claudeBinary: bin, workingDir: workingDir)
        }
    }

    private func start(claudeBinary: String, workingDir: String) {
        let options = TerminalOptions(cols: Self.gridCols, rows: Self.gridRows)
        headless = HeadlessTerminal(options: options) { [weak self] exitCode in
            self?.finish(exitCode: exitCode)
        }
        let work = DispatchWorkItem { [weak self] in self?.finish(exitCode: nil, timedOut: true) }
        timeoutWork = work
        DispatchQueue.main.asyncAfter(deadline: .now() + Self.timeoutSeconds, execute: work)
        headless?.process.startProcess(executable: claudeBinary, args: ["--cloud", task],
                                       environment: Self.childEnvironment(),
                                       currentDirectory: workingDir)
    }

    /// SwiftTerm's own default (`environment: nil`) deliberately drops PATH
    /// (Terminal.getEnvironmentVariables, upstream: `/* "PATH" */`) and copies
    /// only a short allowlist otherwise -- fine for an interactive `$SHELL`,
    /// which resolves its own rc files, but `claude` is an npm-global Node
    /// shim: a bare-env spawn exited in ~1.5s with EMPTY output (verified
    /// 2026-09-24, the live dispatch test's first real run) before it could
    /// even reach a TTY check, let alone print the session line. Passing the
    /// app's own inherited environment -- the one every other Process() spawn
    /// in this app already uses successfully -- fixed it.
    private static func childEnvironment() -> [String] {
        var env = ProcessInfo.processInfo.environment
        env["TERM"] = "xterm-256color"
        env["COLORTERM"] = "truecolor"
        return env.map { "\($0.key)=\($0.value)" }
    }

    private func finish(exitCode: Int32?, timedOut: Bool = false) {
        guard !finished else { return }
        finished = true
        timeoutWork?.cancel()
        let duration = Date().timeIntervalSince(startedAt)
        let outcome: CloudDispatchOutcome
        if timedOut {
            headless?.process.terminate()
            outcome = CloudDispatchOutcome(project: project, task: task, status: "timeout",
                                           error: "no result after \(Int(Self.timeoutSeconds))s",
                                           durationS: duration)
        } else if let terminal = headless?.terminal,
                  let parsed = CloudDispatchParse.parse(screenText: terminal.getText(
                      start: Position(col: 0, row: 0),
                      end: Position(col: terminal.cols - 1, row: terminal.rows - 1))) {
            outcome = CloudDispatchOutcome(project: project, task: task, status: "created",
                                           title: parsed.title, url: parsed.url,
                                           sessionID: parsed.sessionID, durationS: duration)
        } else {
            let tail = headless?.terminal.getText(
                start: Position(col: 0, row: max(0, Self.gridRows - 30)),
                end: Position(col: Self.gridCols - 1, row: Self.gridRows - 1))
            outcome = CloudDispatchOutcome(project: project, task: task, status: "error",
                                           error: "no session line in output (exit \(exitCode.map(String.init) ?? "?")); tail: \((tail ?? "").suffix(500))",
                                           durationS: duration)
        }
        CloudDispatchLog.append(outcome)
        completion?(outcome)
        completion = nil
        Self.active[ObjectIdentifier(self)] = nil
    }
}
