import SwiftUI

// Commit identity: which author name and email commits carry in every
// registered repository. A pure VIEW per the shell doctrine: it renders
// `commandem identity --json` and changes things only through
// `commandem identity ... --apply`. No identity logic lives Swift-side; the
// noreply address, the per-repository plan and the history counts all come
// from the CLI.
//
// Nothing is written while the owner edits. "Review changes" runs the CLI's
// dry run with the draft and shows the per-repository plan; "Apply" then runs
// the same arguments with --apply.

// --- wire model (decodes `commandem identity --json`) ------------------------

enum CommitIdentityMode: String, CaseIterable, Identifiable {
    case leave
    case githubNoreply = "github-noreply"
    case custom
    var id: String { rawValue }
    var label: String {
        switch self {
        case .leave: return "Leave as is"
        case .githubNoreply: return "GitHub noreply address"
        case .custom: return "Custom email"
        }
    }
}

struct CommitIdentityState: Decodable, Equatable {
    struct Settings: Decodable, Equatable {
        var mode: String
        var name: String?
        var email: String?
        var githubLogin: String?
        var githubId: Int64?
        var enforce: Bool
    }
    struct PlanRow: Decodable, Equatable {
        var project: String
        var kind: String
        var mode: String
        var wantName: String?
        var wantEmail: String?
        var nameAction: String
        var emailAction: String
        var hook: String
        var hookNote: String?
        var sharedWith: String?
        var skipped: String?
        var changes: Bool
        var applied: Bool
        var error: String?
    }
    struct ScanRow: Decodable, Equatable {
        var project: String
        var commits: Int
        var authors: Int
        var otherCommits: Int?
        var otherAuthors: Int?
        var skipped: String?
    }
    var settings: Settings
    var fleetEmail: String
    var noreplyEmail: String
    var detectError: String?
    var changed: Bool
    var saved: Bool
    var dryRun: Bool
    var plan: [PlanRow]?
    var scan: [ScanRow]?

    private struct Envelope: Decodable { let identity: CommitIdentityState }

    static func decode(_ json: String) -> CommitIdentityState? {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        return (try? decoder.decode(Envelope.self, from: Data(json.utf8)))?.identity
    }
}

/// What the owner has chosen in the section but not yet applied.
struct CommitIdentityDraft: Equatable {
    var mode: CommitIdentityMode = .leave
    var email = ""
    var name = ""
    var enforce = false
    var login = ""
    var accountID = ""

    init() {}
    init(_ s: CommitIdentityState.Settings) {
        mode = CommitIdentityMode(rawValue: s.mode) ?? .leave
        email = s.email ?? ""
        name = s.name ?? ""
        enforce = s.enforce
    }

    /// The `commandem identity` arguments for this draft. The same list
    /// drives the dry run and, with `apply`, the write.
    func arguments(apply: Bool) -> [String] {
        func trimmed(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }
        var args = ["identity", "--mode", mode.rawValue, "--name", trimmed(name),
                    "--enforce", enforce && mode != .leave ? "on" : "off"]
        if mode == .custom { args += ["--email", trimmed(email)] }
        if mode == .githubNoreply, !trimmed(login).isEmpty, !trimmed(accountID).isEmpty {
            args += ["--login", trimmed(login), "--id", trimmed(accountID)]
        }
        if apply { args.append("--apply") }
        return args + ["--json"]
    }
}

/// The plan and the history check as plain text. Each renders as ONE
/// document, so a fleet of many repositories is a single text view and
/// never a stack of rows; `cap` bounds what is rendered.
enum CommitIdentityText {
    static let rowCap = 60

    static func planLine(_ r: CommitIdentityState.PlanRow, wrote: Bool) -> String {
        if let why = r.skipped, !why.isEmpty { return "\(r.project): skipped, \(why)" }
        if let base = r.sharedWith, !base.isEmpty { return "\(r.project): shares git config and hooks with \(base)" }
        let done = wrote && r.applied
        var parts: [String] = []
        switch r.emailAction {
        case "set": parts.append("\(done ? "wrote" : "set") user.email \(r.wantEmail ?? "")")
        case "ok": parts.append("user.email already set")
        default: break
        }
        switch r.nameAction {
        case "set": parts.append("\(done ? "wrote" : "set") user.name \"\(r.wantName ?? "")\"")
        case "ok": parts.append("user.name already set")
        default: break
        }
        switch r.hook {
        case "install": parts.append(done ? "installed the commit check" : "install the commit check")
        case "update": parts.append(done ? "updated the commit check" : "update the commit check")
        case "remove": parts.append(done ? "removed the commit check" : "remove the commit check")
        case "current": parts.append("commit check installed")
        case "foreign": parts.append("commit check not installed: this repository has its own pre-commit hook")
        case "unsupported": parts.append("commit check not installed: this repository uses its own hooks folder")
        default: break
        }
        if parts.isEmpty { parts.append("nothing to do") }
        if let e = r.error, !e.isEmpty { parts.append("failed: \(e)") }
        return "\(r.project): " + parts.joined(separator: "; ")
    }

    static func planDocument(_ rows: [CommitIdentityState.PlanRow], wrote: Bool, cap: Int = rowCap) -> String {
        if rows.isEmpty { return "No registered projects." }
        var lines = rows.prefix(cap).map { planLine($0, wrote: wrote) }
        if rows.count > cap { lines.append("and \(rows.count - cap) more") }
        return lines.joined(separator: "\n")
    }

    /// How many repositories the plan would change.
    static func pendingCount(_ rows: [CommitIdentityState.PlanRow]) -> Int {
        rows.filter { $0.changes && !$0.applied }.count
    }

    static func planSummary(_ rows: [CommitIdentityState.PlanRow], wrote: Bool) -> String {
        if wrote {
            let failed = rows.filter { !($0.error ?? "").isEmpty }.count
            let done = rows.filter { $0.applied }.count
            let base = "Updated \(count(done, "repository", "repositories"))."
            return failed == 0 ? base : base + " \(failed) could not be updated."
        }
        let n = pendingCount(rows)
        return n == 0 ? "Every repository already matches. Nothing to write."
                      : "\(count(n, "repository", "repositories")) would change. Nothing is written until you apply."
    }

    static func scanDocument(_ rows: [CommitIdentityState.ScanRow], cap: Int = rowCap) -> String {
        if rows.isEmpty { return "No registered projects." }
        // Projects with commits under another email first, most first.
        let ordered = rows.sorted { ($0.otherCommits ?? 0, $1.project) > ($1.otherCommits ?? 0, $0.project) }
        var lines = ordered.prefix(cap).map { r -> String in
            if let why = r.skipped, !why.isEmpty { return "\(r.project): skipped, \(why)" }
            guard let other = r.otherCommits else {
                return "\(r.project): \(count(r.commits, "commit", "commits")), \(count(r.authors, "author email", "author emails"))"
            }
            return other == 0
                ? "\(r.project): all \(count(r.commits, "commit", "commits")) match"
                : "\(r.project): \(other) of \(count(r.commits, "commit", "commits")) under another email"
        }
        if rows.count > cap { lines.append("and \(rows.count - cap) more") }
        return lines.joined(separator: "\n")
    }

    static func scanSummary(_ rows: [CommitIdentityState.ScanRow]) -> String {
        let compared = rows.filter { $0.otherCommits != nil }
        if compared.isEmpty { return "Choose an identity to compare past commits against it." }
        let commits = compared.reduce(0) { $0 + ($1.otherCommits ?? 0) }
        let projects = compared.filter { ($0.otherCommits ?? 0) > 0 }.count
        return commits == 0
            ? "Every commit on each current branch matches your identity."
            : "\(count(commits, "commit", "commits")) in \(count(projects, "project", "projects")) carry another author email. Nothing is rewritten."
    }

    static func count(_ n: Int, _ one: String, _ many: String) -> String { "\(n) \(n == 1 ? one : many)" }
}

// --- the section -------------------------------------------------------------

struct CommitIdentitySection: View {
    let commandemPath: String?

    @State private var state: CommitIdentityState?
    @State private var draft = CommitIdentityDraft()
    @State private var plan: [CommitIdentityState.PlanRow]?
    @State private var planWasWritten = false
    @State private var scan: [CommitIdentityState.ScanRow]?
    @State private var busy = false
    @State private var status = ""
    @State private var statusIsError = false

    private let fixture: Bool
    init(commandemPath: String?) { self.commandemPath = commandemPath; self.fixture = false }
    init(fixtureState: CommitIdentityState, draft: CommitIdentityDraft? = nil,
         plan: [CommitIdentityState.PlanRow]? = nil, scan: [CommitIdentityState.ScanRow]? = nil) {
        commandemPath = nil; fixture = true
        _state = State(initialValue: fixtureState)
        _draft = State(initialValue: draft ?? CommitIdentityDraft(fixtureState.settings))
        _plan = State(initialValue: plan)
        _scan = State(initialValue: scan)
    }

    private var noreply: String { state?.noreplyEmail ?? "" }

    var body: some View {
        VStack(alignment: .leading, spacing: Space.sm) {
            Text("The author name and email your commits carry, in every registered project and workbench. This is the setting the privacy directive follows.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)

            Picker("Commit email", selection: $draft.mode) {
                ForEach(CommitIdentityMode.allCases) { Text($0.label).tag($0) }
            }
            .pickerStyle(.radioGroup)
            .onChange(of: draft) { _, _ in plan = nil }

            switch draft.mode {
            case .leave:
                Text("Commandem changes nothing. Each repository keeps the name and email it has.")
                    .font(.caption).foregroundStyle(.secondary)
            case .githubNoreply:
                HStack(spacing: Space.sm) {
                    Text(noreply.isEmpty ? "No GitHub account found yet." : noreply)
                        .font(.system(.caption, design: .monospaced))
                        .foregroundStyle(noreply.isEmpty ? .secondary : .primary)
                        .textSelection(.enabled)
                    Button(noreply.isEmpty ? "Detect from GitHub" : "Detect again") { detect() }
                        .controlSize(.small).disabled(busy)
                }
                if noreply.isEmpty {
                    HStack(spacing: Space.sm) {
                        TextField("GitHub login", text: $draft.login).textFieldStyle(.roundedBorder)
                        TextField("Numeric user id", text: $draft.accountID).textFieldStyle(.roundedBorder).frame(width: 140)
                    }
                    .font(.caption)
                    Text("Enter these when the GitHub command-line tool is not signed in. Your id is on github.com under Settings, Emails.")
                        .font(.caption2).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            case .custom:
                TextField("Email address", text: $draft.email).textFieldStyle(.roundedBorder).font(.caption)
            }

            if draft.mode != .leave {
                HStack(spacing: Space.sm) {
                    Text("Author name").font(.caption).foregroundStyle(.secondary)
                    TextField("Optional pseudonym. Leave blank to keep each repository's name.", text: $draft.name)
                        .textFieldStyle(.roundedBorder).font(.caption)
                }
                Toggle("Refuse commits made under another email", isOn: $draft.enforce)
                Text("Adds a small commit check to each repository. It never replaces a commit hook you already have.")
                    .font(.caption2).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }

            HStack(spacing: Space.sm) {
                Button("Review changes…") { review() }.disabled(busy)
                Button("Check past commits") { runScan() }.disabled(busy)
                if busy { ProgressView().controlSize(.small) }
                Spacer()
            }

            if let plan {
                Text(CommitIdentityText.planSummary(plan, wrote: planWasWritten)).font(.caption)
                document(CommitIdentityText.planDocument(plan, wrote: planWasWritten))
                if !planWasWritten {
                    HStack(spacing: Space.sm) {
                        Button(applyLabel(plan)) { apply() }
                            .keyboardShortcut(.defaultAction).disabled(busy)
                        Button("Cancel") { self.plan = nil }.disabled(busy)
                    }
                }
            }

            if let scan {
                Text(CommitIdentityText.scanSummary(scan)).font(.caption)
                document(CommitIdentityText.scanDocument(scan))
            }

            if !status.isEmpty {
                Text(status).font(.caption)
                    .foregroundStyle(statusIsError ? StatusPalette.bad : .secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(.vertical, 2)
        .task { if !fixture { await load() } }
    }

    // One text document in one scroll region, however many repositories.
    private func document(_ text: String) -> some View {
        ScrollView {
            Text(text)
                .font(.system(.caption, design: .monospaced))
                .textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(Space.sm)
        }
        .frame(maxHeight: 150)
        .background(RoundedRectangle(cornerRadius: Radius.sm).fill(Color.primary.opacity(0.05)))
    }

    private func applyLabel(_ plan: [CommitIdentityState.PlanRow]) -> String {
        let n = CommitIdentityText.pendingCount(plan)
        return n == 0 ? "Save setting" : "Apply to \(CommitIdentityText.count(n, "repository", "repositories"))"
    }

    // --- CLI calls (never on the render path) --------------------------------

    private func run(_ args: [String], then: @escaping (CommitIdentityState) -> Void) {
        guard !fixture else { return }
        busy = true
        Task {
            let r = await CommandemExec.capture(commandemPath: commandemPath, args)
            busy = false
            guard let decoded = CommitIdentityState.decode(r.output), r.ok || decoded.plan != nil else {
                let message = r.stderr.isEmpty ? r.output : r.stderr
                status = message.replacingOccurrences(of: "commandem: ", with: "")
                    .trimmingCharacters(in: .whitespacesAndNewlines)
                statusIsError = true
                return
            }
            status = ""; statusIsError = false
            then(decoded)
        }
    }

    private func load() async {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["identity", "--no-plan", "--json"])
        guard let decoded = CommitIdentityState.decode(r.output) else { return }
        state = decoded
        draft = CommitIdentityDraft(decoded.settings)
    }

    private func detect() {
        run(["identity", "--detect", "--no-plan", "--json"]) { decoded in
            if let why = decoded.detectError, !why.isEmpty {
                status = "Could not read your GitHub account. Enter your login and id below."
                statusIsError = true
            }
            state?.noreplyEmail = decoded.noreplyEmail
            if state == nil { state = decoded }
        }
    }

    private func review() {
        scan = nil
        run(draft.arguments(apply: false)) { decoded in
            state?.noreplyEmail = decoded.noreplyEmail
            plan = decoded.plan ?? []
            planWasWritten = false
        }
    }

    private func apply() {
        run(draft.arguments(apply: true)) { decoded in
            state = decoded
            plan = decoded.plan ?? []
            planWasWritten = true
            status = "Saved. New commits in these repositories use this identity."
        }
    }

    private func runScan() {
        plan = nil
        run(["identity", "--scan", "--json"]) { decoded in scan = decoded.scan ?? [] }
    }
}
