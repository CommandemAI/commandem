import Foundation
import Observation

/// Settings > Agents install wizard model. Shell owns no business logic: every
/// fact, the install plan and the install itself come from
/// `commandem setup agents --json`. This type only decodes that contract, holds
/// the confirm-sheet state and sequences the calls: plan first (nothing runs),
/// then, after the owner's own confirm, the install pinned to the plan's
/// sha256, then a status refresh.
enum AgentInstallWire {
    struct Row: Decodable, Equatable, Identifiable {
        let id: String
        let label: String
        let support: String
        let supportNote: String
        let docsURL: String?
        let installMethod: String
        let installed: Bool
        let binary: String?
        let onPath: Bool
        let version: String?
        let versionState: String
        let accountState: String
        let accountDetail: String?
        let expectedLocation: String?
        let installSource: String?
        let signInCommand: String?
        /// A tool the install needs and the machine lacks ("npm"); additive.
        var prerequisite: String? = nil
        /// A script installer with a reviewed hash; only then may the card run it.
        var scriptReviewed: Bool? = nil

        enum CodingKeys: String, CodingKey {
            case id, label, support, installed, binary, version, prerequisite
            case scriptReviewed = "script_reviewed"
            case supportNote = "support_note", docsURL = "docs_url"
            case installMethod = "install_method", onPath = "on_path"
            case versionState = "version_state", accountState = "account_state"
            case accountDetail = "account_detail", expectedLocation = "expected_location"
            case installSource = "install_source", signInCommand = "sign_in_command"
        }
    }

    struct Install: Decodable, Equatable {
        let agent: String
        let method: String
        let source: String
        let version: String?
        let sha256: String?
        let sizeBytes: Int64?
        let command: [String]?
        let rollback: [String]?
        let publisherNote: String?
        let result: String
        let failureDetail: String?
        let pathNote: String?
        let receipt: String?
        let signInCommand: String?

        enum CodingKeys: String, CodingKey {
            case agent, method, source, version, sha256, command, rollback, result, receipt
            case sizeBytes = "size_bytes", publisherNote = "publisher_note"
            case pathNote = "path_note", signInCommand = "sign_in_command"
            case failureDetail = "failure_detail"
        }
    }

    struct Report: Decodable {
        let schemaVersion: Int
        let agents: [Row]
        let install: Install?
        enum CodingKeys: String, CodingKey {
            case schemaVersion = "schema_version", agents, install
        }
    }
}

/// What the confirm sheet shows. Built only from a `--plan` result.
struct AgentInstallPlan: Identifiable, Equatable {
    let agentID: String
    let label: String
    let install: AgentInstallWire.Install
    var id: String { agentID }

    var commandLine: String { (install.command ?? []).joined(separator: " ") }
    /// The registry reported a publisher the catalog did not expect.
    var publisherWarning: Bool { (install.publisherNote ?? "").hasPrefix("WARNING") }
}

@MainActor
@Observable
final class AgentInstallModel {
    typealias Runner = @Sendable (_ args: [String], _ timeout: TimeInterval) async -> CommandemExec.Result

    private(set) var rows: [AgentInstallWire.Row] = []
    private(set) var loading = false
    private(set) var busy: Set<String> = []
    private(set) var lastError: String?
    /// One line per agent describing the last action's outcome.
    private(set) var notices: [String: String] = [:]
    private(set) var nodeInstallers: [String: URL] = [:]
    var plan: AgentInstallPlan?
    private(set) var confirming = false

    @ObservationIgnored private let run: Runner

    init(run: @escaping Runner) { self.run = run }

    /// The CLI path the window resolves asynchronously. The card is built
    /// before it lands, so the model reads the CURRENT value on every run
    /// instead of freezing the (nil) value it was constructed with.
    final class PathBox: @unchecked Sendable {
        private let lock = NSLock()
        private var value: String?
        init(_ value: String?) { self.value = value }
        var path: String? { lock.lock(); defer { lock.unlock() }; return value }
        func set(_ v: String?) { lock.lock(); value = v; lock.unlock() }
    }

    @ObservationIgnored private var pathBox: PathBox?

    convenience init(commandemPath: String?) {
        let box = PathBox(commandemPath)
        self.init(run: { args, timeout in
            await CommandemExec.capture(commandemPath: box.path, args, timeout: timeout)
        })
        pathBox = box
    }

    /// Called when the window's CLI path resolves (or changes).
    func setPath(_ path: String?) { pathBox?.set(path) }

    /// True while the CLI path has not resolved: not a failure, the card
    /// shows its checking state and refreshes again when the path lands.
    private(set) var waitingForPath = false

    static func isPathUnresolved(_ r: CommandemExec.Result) -> Bool {
        r.didNotStart && r.output == "commandem path not resolved yet."
    }

    static func decode(_ text: String) -> AgentInstallWire.Report? {
        guard let data = text.data(using: .utf8) else { return nil }
        return decodeJSON(AgentInstallWire.Report.self, from: data, context: "setup-agents")
    }

    func refresh() async {
        loading = true
        defer { loading = false }
        let r = await run(["setup", "agents", "--json"], 90)
        if Self.isPathUnresolved(r) {
            waitingForPath = true
            lastError = nil
            return
        }
        waitingForPath = false
        if let report = Self.decode(r.output) {
            rows = report.agents
            lastError = nil
        } else {
            lastError = "commandem setup agents --json failed: " + Self.firstLine(r.combined)
        }
    }

    /// Step 1 of install: ask the CLI for the plan. Nothing is installed.
    func requestInstall(_ id: String) async {
        guard !busy.contains(id) else { return }
        busy.insert(id)
        nodeInstallers[id] = nil
        notices[id] = "Fetching the install plan..."
        defer { busy.remove(id) }
        let r = await run(["setup", "agents", "--agent", id, "--install", "--plan", "--json"], 90)
        let report = Self.decode(r.output)
        if r.exitCode == 0, report?.install == nil, report?.agents.contains(where: { $0.id == id && $0.installed }) == true {
            notices[id] = "Already installed."
            await refresh()
            return
        }
        guard r.exitCode == 0, let install = report?.install, install.result == "planned" else {
            reportInstallFailure(id, result: r, fallback: "No install plan: ")
            return
        }
        notices[id] = nil
        let label = rows.first(where: { $0.id == id })?.label ?? id
        plan = AgentInstallPlan(agentID: id, label: label, install: install)
    }

    func cancelPlan() {
        if let p = plan { notices[p.agentID] = "Cancelled. Nothing was installed." }
        plan = nil
    }

    /// Step 2: only after the owner confirms the sheet. A script installer is
    /// pinned to the sha256 the plan showed, so a changed script is refused.
    func confirmInstall() async {
        guard let p = plan, !confirming else { return }
        confirming = true
        busy.insert(p.agentID)
        defer { confirming = false; busy.remove(p.agentID); plan = nil }
        var args = ["setup", "agents", "--agent", p.agentID, "--install", "--yes", "--json"]
        if p.install.method == "script", let sha = p.install.sha256, !sha.isEmpty {
            args += ["--sha256", sha]
        }
        let r = await run(args, 660)
        let report = Self.decode(r.output)
        let result = report?.install
        if r.exitCode != 0, let detail = result?.failureDetail, !detail.isEmpty {
            notices[p.agentID] = detail
        } else if r.exitCode == 0, result?.result == "installed" {
            var line = "Installed."
            if let note = result?.pathNote { line += " " + note }
            notices[p.agentID] = line
        } else if r.exitCode == 0, result == nil,
                  report?.agents.contains(where: { $0.id == p.agentID && $0.installed }) == true {
            notices[p.agentID] = "Already installed."
        } else {
            reportInstallFailure(p.agentID, result: r, fallback: "Install did not complete: ")
        }
        await refresh()
    }

    /// Opens the agent's native sign-in (the CLI launches Terminal), then re-checks.
    func signIn(_ id: String) async {
        guard !busy.contains(id) else { return }
        busy.insert(id)
        notices[id] = "Opening sign-in..."
        defer { busy.remove(id) }
        let r = await run(["model", "--agent", id, "--sign-in"], 120)
        notices[id] = r.exitCode == 0
            ? "Sign-in opened. Finish it there, then choose Re-check."
            : "Sign-in did not start: " + Self.firstLine(r.combined)
        await refresh()
    }

    func recheck(_ id: String) async {
        guard !busy.contains(id) else { return }
        busy.insert(id)
        defer { busy.remove(id) }
        notices[id] = nil
        nodeInstallers[id] = nil
        await refresh()
    }

    private func reportInstallFailure(_ id: String, result: CommandemExec.Result, fallback: String) {
        let diagnostic = result.stderr.isEmpty ? result.output : result.stderr
        let installer = FirstRunDependency.nodeInstaller(diagnostic)
        nodeInstallers[id] = installer
        notices[id] = installer == nil
            ? fallback + Self.firstLine(diagnostic)
            : "This agent needs npm. Install Node.js, which includes npm, then try again."
    }

    static func firstLine(_ s: String) -> String {
        let line = s.split(whereSeparator: \.isNewline).first.map(String.init) ?? ""
        return line.isEmpty ? "no output" : String(line.prefix(240))
    }
}
