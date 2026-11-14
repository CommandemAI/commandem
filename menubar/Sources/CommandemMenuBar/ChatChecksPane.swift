import SwiftUI

/// Explicit owner actions over the Go-owned scope/check protocol. No provider
/// turn, source inspection, gate classification or Mission mutation lives here.
enum ChatCheckPresentation {
    static func arguments(action: String, project: String, id: String, provider: String = "claude", account: String = "default") -> [String] {
        var args = ["gate", "chat-" + action, project, "--id", id, "--json"]
        if action == "create" { args += ["--agent", provider, "--account", account] }
        return args
    }
    static func canCreate(hasMessages: Bool, session: String?, busy: Bool, ephemeral: Bool) -> Bool {
        !hasMessages && (session?.isEmpty ?? true) && !busy && !ephemeral
    }
    struct Scope: Decodable, Equatable {
        let id: String
        let workspace: String
        let mission: String
        let provider: String
        let account: String
        let sessionID: String
        enum CodingKeys: String, CodingKey { case id, workspace, mission = "mission_ref", provider, account, sessionID = "session_id" }
    }
    struct Attempt: Decodable {
        let id: String
        let status: String
        let reason: String
        let subjectKind: String
        /// Go's trust label and how it is known (additive, 2026-11-13).
        var trustState: String? = nil
        var trustLabel: String? = nil
        var knownBy: String? = nil
        enum CodingKeys: String, CodingKey {
            case id, status, reason, subjectKind = "subject_kind"
            case trustState = "trust_state", trustLabel = "trust_label", knownBy = "known_by"
        }
        /// The label to show given whether the check process itself
        /// succeeded: a verified label from a failed process is not shown.
        func shownTrustLabel(processOK: Bool) -> String? {
            if MissionTrustStateVocab.from(trustState) == .verified && !processOK { return nil }
            return trustLabel
        }
    }
    struct CurrentTrustReading: Decodable {
        let trustState: String
        let trustLabel: String
        let knownBy: String
        enum CodingKeys: String, CodingKey {
            case trustState = "trust_state", trustLabel = "trust_label", knownBy = "known_by"
        }
    }
    struct Debrief: Decodable {
        let status: String
        let scope: Scope
        let checks: Int
        let latest: Attempt?
        var trust: CurrentTrustReading? = nil
        let limitations: [String]
        enum CodingKeys: String, CodingKey { case status, scope, checks, limitations, trust, latest = "latest_check" }
    }
    /// The headline for a check: Go's trust label when the CLI sent one
    /// ("Verified by check" for a pass that failed on the base and passed on
    /// the candidate, approved or not), else the older status wording.
    static func headline(status: String, trustLabel: String?) -> String {
        if let trustLabel, !trustLabel.isEmpty { return trustLabel }
        return label(status)
    }
    /// The message body: the attempt's reason plus how the label is known.
    static func message(reason: String, knownBy: String?) -> String {
        guard let knownBy, !knownBy.isEmpty else { return reason }
        return reason + "\nHow it is known: " + knownBy
    }
    static func label(_ status: String) -> String {
        switch status {
        case "verified": return "Verified candidate"
        case "failed": return "Check failed"
        case "unverified": return "Unverified"
        default: return "No bound verdict"
        }
    }
}

struct ChatChecksPane: View {
    let commandemPath: String?
    let project: String
    let provider: String
    let account: String
    let chat: CommandemChat
    let ephemeral: Bool
    let adopt: (ChatCheckPresentation.Scope) -> Void

    @State private var mission = ""
    @State private var scope: ChatCheckPresentation.Scope?
    @State private var message = "Checks run only when you request them. They never send a message or mark a Mission done."
    @State private var status = "unverified"
    @State private var trustLabel: String?
    @State private var running = false
    @State private var operation: Task<Void, Never>?
    @State private var alive = true

    var body: some View {
        VStack(alignment: .leading, spacing: 14) {
            Text("Mission checks").font(.title2.weight(.semibold))
            Text("Changes are checked in a dedicated workspace. Existing or shared chat work remains Unverified.")
                .foregroundStyle(.secondary)
            if let scope {
                LabeledContent("Mission", value: scope.mission)
                LabeledContent("Conversation", value: scope.provider + " / " + scope.account)
                Text(scope.workspace).font(.caption).textSelection(.enabled)
                Text(ChatCheckPresentation.headline(status: status, trustLabel: trustLabel)).font(.headline)
                HStack {
                    Button("Run checks") { performCheck(scope.id) }
                        .disabled(running || chat.busy || ephemeral)
                        .accessibilityIdentifier("chat.check.run")
                    Button("Debrief") { readDebrief(scope.id) }
                        .disabled(running || ephemeral)
                        .accessibilityIdentifier("chat.check.debrief")
                }
            } else if chat.checkScopeID != nil {
                Button("Read this chat's Debrief") { if let id = chat.checkScopeID { readDebrief(id) } }
                    .disabled(running || ephemeral)
            } else {
                TextField("Durable Mission id (m-12345678)", text: $mission)
                    .textFieldStyle(.roundedBorder)
                    .accessibilityIdentifier("chat.check.mission")
                Button("Create isolated workspace for this fresh chat") { create() }
                    .disabled(running || mission.isEmpty || !ChatCheckPresentation.canCreate(
                        hasMessages: chat.hasMessages, session: chat.sessionID, busy: chat.busy, ephemeral: ephemeral))
                    .accessibilityIdentifier("chat.check.create")
                Text("Start a fresh empty chat first. The project must have a clean committed base and a gate marked reviewed with a current passing preflight.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if running { ProgressView().controlSize(.small) }
            Text(message).font(.callout).textSelection(.enabled)
            Spacer(minLength: 0)
        }
        .padding(20).frame(width: 600, height: 420, alignment: .topLeading)
        .interactiveDismissDisabled(running)
        .onAppear { alive = true }
        .onDisappear { alive = false; operation?.cancel() }
    }

    private func create() {
        guard ChatCheckPresentation.canCreate(hasMessages: chat.hasMessages, session: chat.sessionID,
            busy: chat.busy, ephemeral: ephemeral), !running else { return }
        running = true
        let generation = chat.generation
        let requestedMission = mission.trimmingCharacters(in: .whitespacesAndNewlines)
        operation = Task { @MainActor in
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                ChatCheckPresentation.arguments(action: "create", project: project, id: requestedMission, provider: provider, account: account), timeout: 60)
            guard alive, !Task.isCancelled else { return }
            running = false
            guard r.ok, let data = r.output.data(using: .utf8),
                  let created = try? JSONDecoder().decode(ChatCheckPresentation.Scope.self, from: data) else {
                message = "Workspace was not admitted. " + String(r.combined.prefix(600)); return
            }
            scope = created
            guard chat.generation == generation,
                  ChatCheckPresentation.canCreate(hasMessages: chat.hasMessages, session: chat.sessionID,
                      busy: chat.busy, ephemeral: ephemeral) else {
                message = "Workspace created, but the chat changed before attachment. It was not started there. Keep the workspace for recovery."; return
            }
            adopt(created)
            message = "This fresh chat now uses the isolated workspace. After a successful turn, request a check; no provider message was sent."
        }
    }
    private func performCheck(_ id: String) {
        guard !running, !chat.busy, !ephemeral else { return }
        running = true
        operation = Task { @MainActor in
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                ChatCheckPresentation.arguments(action: "check", project: project, id: id), timeout: 300)
            guard alive, !Task.isCancelled else { return }; running = false
            // A real failed/inconclusive attempt has useful JSON and nonzero
            // exit. Process success alone never establishes a check outcome.
            guard let data = r.output.data(using: .utf8),
                  let attempt = try? JSONDecoder().decode(ChatCheckPresentation.Attempt.self, from: data),
                  attempt.subjectKind == "chat" else {
                status = "inconclusive"; trustLabel = nil
                message = "Check evidence unavailable. " + String(r.combined.prefix(600)); return
            }
            // Failed checks intentionally return useful JSON with nonzero exit.
            // A success claim additionally needs the process to have succeeded.
            guard attempt.status != "verified" || r.ok else {
                status = "inconclusive"; trustLabel = nil
                message = "The check process failed; verification was not accepted. " + attempt.reason
                return
            }
            // A success label additionally needs the process to have
            // succeeded, exactly like the status above.
            status = attempt.status
            trustLabel = attempt.shownTrustLabel(processOK: r.ok)
            message = ChatCheckPresentation.message(reason: attempt.reason, knownBy: trustLabel == nil ? nil : attempt.knownBy)
        }
    }
    private func readDebrief(_ id: String) {
        guard !running, !ephemeral else { return }; running = true
        operation = Task { @MainActor in
            let r = await CommandemExec.capture(commandemPath: commandemPath,
                ChatCheckPresentation.arguments(action: "debrief", project: project, id: id), timeout: 30)
            guard alive, !Task.isCancelled else { return }; running = false
            guard r.ok, let data = r.output.data(using: .utf8),
                  let d = try? JSONDecoder().decode(ChatCheckPresentation.Debrief.self, from: data) else {
                status = "inconclusive"; trustLabel = nil
                message = "Debrief unavailable. " + String(r.combined.prefix(600)); return
            }
            scope = d.scope; status = d.status; trustLabel = d.trust?.trustLabel
            message = "\(d.checks) recorded check attempt(s). "
                + ChatCheckPresentation.message(reason: d.latest?.reason ?? "No check requested.", knownBy: d.trust?.knownBy)
                + "\nCost and tokens are not reported here.\n" + d.limitations.joined(separator: "\n")
        }
    }
}
