import SwiftUI

struct CredentialRoutePresentation: Decodable, Equatable, Identifiable {
    let name: String
    let reference: String
    let grants: [Grant]
    /// "required" means every read needs Touch ID or the password.
    var presence: String? = nil
    var id: String { name }
    struct Grant: Decodable, Equatable {
        let project: String
        let root: String
        /// Empty or absent means any agent.
        var agents: [String]? = nil
        var expiresAt: String? = nil
        var runId: String? = nil
        enum CodingKeys: String, CodingKey { case project, root, agents, expiresAt = "expires_at", runId = "run_id" }
    }
    static let agentChoices = ["claude", "codex", "gemini", "antigravity", "grok", "muse", "local"]
    static let expiryChoices: [(label: String, span: String)] = [("No expiry", ""), ("1 hour", "1h"), ("8 hours", "8h"), ("24 hours", "24h"), ("7 days", "7d")]
    static func accessMessage(status: String?, reason: String?, ok: Bool) -> String {
        if ok && status == "resolved" { return "Access resolved in memory. No value was displayed or logged." }
        switch reason {
        case "project_not_granted": return "Grant this exact project before checking access. No credential was read."
        case "agent_not_granted": return "This agent is not in the grant. Add it to the grant, or check as an agent the grant names. No credential was read."
        case "grant_expired": return "The grant has expired. Grant the project again to allow reads. No credential was read."
        case "presence_required_unattended": return "This credential needs you present (Touch ID or password), so an unattended run cannot read it. No credential was read."
        case "presence_denied": return "Touch ID or the password was declined or timed out. No credential was read."
        case "presence_helper_unavailable": return "Touch ID per read is not available in this build (the Keychain helper is missing or not signed to store protected items). Nothing was saved."
        case "presence_helper_missing": return "The Touch ID helper is missing from the app. Reinstall Commandem; no fallback read was attempted."
        case "grant_changed": return "The project grant changed during the read. No value was passed to a consumer."
        case "missing_cli": return "The credential manager CLI is missing. Set it up separately; this pane installs nothing."
        case "reader_timeout": return "The credential manager did not finish within the read bound. No value is displayed."
        case "reader_refused_or_locked": return "The credential manager refused the read or is locked. Check it separately."
        case "empty_response": return "The credential manager returned an empty value; access is unavailable."
        case "oversized_response": return "The credential exceeds the response bound; access is unavailable."
        case "receipt_write_failed": return "The access receipt could not be saved; no confirmed result is shown."
        default: return "Access denied or unavailable. No value or backend diagnostic is displayed."
        }
    }
    static func arguments(_ action: String, name: String = "", reference: String = "", project: String = "",
                          agents: [String] = [], span: String = "", presenceRequired: Bool = false, since: String = "7d") -> [String] {
        var args = ["provider", "credential-" + action]
        if action != "list" && action != "audit" && action != "capabilities" { args += [name] }
        if action == "add" { args += ["--credential-ref", reference] }
        if action == "add" && presenceRequired { args += ["--presence", "required"] }
        if ["grant", "revoke", "check"].contains(action) { args += ["--for-project", project] }
        if action == "grant" { for agent in agents { args += ["--agent", agent] } }
        if action == "check", let first = agents.first { args += ["--agent", first] }
        if action == "grant" && !span.isEmpty { args += ["--for", span] }
        if action == "audit" { args += ["--since", since] }
        return args + ["--json"]
    }

    struct Read: Decodable, Equatable {
        let at: String
        let name: String
        let project: String
        let agent: String
        let outcome: String
        let reason: String
    }
    struct AuditEnvelope: Decodable { let reads: [Read] }
    /// What this build can do. The presence option is offered only when the
    /// helper's self-check passed, so nobody can pick a setting that fails.
    struct Capabilities: Decodable, Equatable {
        struct Presence: Decodable, Equatable { let available: Bool }
        let presence: Presence
    }
    static func presenceOffered(_ output: String?) -> Bool {
        guard let data = output?.data(using: .utf8),
              let caps = try? JSONDecoder().decode(Capabilities.self, from: data) else { return false }
        return caps.presence.available
    }

    /// Grant summary shared by the inventory document.
    static func grantSummary(_ g: Grant) -> String {
        var s = g.project + " (" + g.root + ")"
        s += " for " + ((g.agents ?? []).isEmpty ? "any agent" : (g.agents ?? []).joined(separator: ", "))
        if let e = g.expiresAt { s += ", expires " + e }
        if let r = g.runId { s += ", run " + r }
        return s
    }
}

/// A single selectable document. Keystrokes in the form do not rebuild every
/// route row, and no backend work or defaults write happens while rendering.
struct CredentialRoutesDocument: View, Equatable {
    let routes: [CredentialRoutePresentation]
    var available = true
    static func text(routes: [CredentialRoutePresentation], available: Bool) -> String {
        guard available else { return "Credential inventory unavailable. Saved references and grants could not be loaded." }
        return routes.isEmpty ? "No credential references saved. Add a reference, then grant one project explicitly." : routes.map { route in
            route.name + (route.presence == "required" ? "  [Touch ID on every read]" : "") + "\n" + route.reference + "\nGranted: " + (route.grants.isEmpty ? "No projects" : route.grants.map { CredentialRoutePresentation.grantSummary($0) }.joined(separator: "; "))
        }.joined(separator: "\n\n")
    }
    var body: some View {
        ScrollView {
            Text(Self.text(routes: routes, available: available))
                .font(.system(.body, design: .monospaced)).textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .topLeading).padding()
        }
    }
}

/// The Activity section: every credential read from the receipts as ONE
/// selectable document (never a stack of rows). Values are never in a receipt.
struct CredentialActivityDocument: View, Equatable {
    let reads: [CredentialRoutePresentation.Read]
    var available = true
    static let cap = 200
    static func text(reads: [CredentialRoutePresentation.Read], available: Bool) -> String {
        guard available else { return "Activity unavailable. Credential read receipts could not be loaded." }
        guard !reads.isEmpty else { return "No credential reads in the last 7 days." }
        let shown = reads.suffix(cap).reversed()
        let head = reads.count > cap ? "Showing the newest \(cap) of \(reads.count) reads.\n" : ""
        return head + shown.map { r in
            let agent = r.agent.isEmpty ? "owner" : r.agent
            return r.at + "  " + r.name + "  project " + r.project + "  agent " + agent + "  " + r.outcome + " (" + r.reason + ")"
        }.joined(separator: "\n")
    }
    var body: some View {
        ScrollView {
            Text(Self.text(reads: reads, available: available))
                .font(.system(.callout, design: .monospaced)).textSelection(.enabled)
                .frame(maxWidth: .infinity, alignment: .topLeading).padding()
        }
        .accessibilityIdentifier("credentials.activity")
    }
}

struct CredentialRoutesPane: View {
    let model: CommandemModel
    var paneHost: WorkPaneHost? = nil
    @State private var routes: [CredentialRoutePresentation] = []
    @State private var sourceAvailable = false
    @State private var selected = ""
    @State private var project = ""
    @State private var newName = ""
    @State private var newReference = ""
    @State private var presenceRequired = false
    @State private var presenceAvailable = false
    @State private var agents: Set<String> = []
    @State private var span = ""
    @State private var reads: [CredentialRoutePresentation.Read] = []
    @State private var activityAvailable = false
    @State private var message = "Only references are stored here. Values stay in your credential manager."
    @State private var busy = false
    @State private var operation: Task<Void, Never>?
    @State private var hostGeneration = 0

    static let introCopy = "Save a reference to a Keychain item or external vault entry, and record which exact project it is granted to. A grant can name the agents allowed and an expiry, and a Keychain reference can require Touch ID on every read. Grants are recorded only: they are not enforced yet, so they do not restrict what any feature can read today; only a read through the Commandem credential API checks them. Keychain uses existing Commandem provider accounts; external tools are set up separately. No vault is created."

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            if paneHost == nil { Text("Credential routes").font(.title2.weight(.semibold)) }
            Text(Self.introCopy)
                .font(.callout).foregroundStyle(.secondary)
            HStack {
                TextField("Reference name", text: $newName).disabled(busy)
                TextField("keychain:item, bitwarden:item-UUID, op://vault/item/field", text: $newReference).disabled(busy)
                Button("Add reference") { start("add") }.disabled(busy || newName.isEmpty || newReference.isEmpty)
            }
            if presenceAvailable {
                Toggle("Require Touch ID or password on every read (keychain: references only)", isOn: $presenceRequired)
                    .disabled(busy || !newReference.hasPrefix("keychain:"))
                    .accessibilityIdentifier("credentials.presence")
            }
            HStack {
                Picker("Reference", selection: $selected) {
                    Text("Choose reference").tag("")
                    ForEach(routes) { Text($0.name).tag($0.name) }
                }.disabled(busy)
                Picker("Project", selection: $project) {
                    Text("Choose project").tag("")
                    ForEach(model.projects.map(\.name).sorted(), id: \.self) { Text($0).tag($0) }
                }.disabled(busy)
            }
            HStack(spacing: 10) {
                Text("Agents (none checked means any):").font(.callout)
                ForEach(CredentialRoutePresentation.agentChoices, id: \.self) { agent in
                    Toggle(agent, isOn: Binding(get: { agents.contains(agent) },
                                                set: { if $0 { agents.insert(agent) } else { agents.remove(agent) } }))
                        .toggleStyle(.checkbox).disabled(busy)
                }
                Picker("Expires", selection: $span) {
                    ForEach(CredentialRoutePresentation.expiryChoices, id: \.span) { Text($0.label).tag($0.span) }
                }.frame(maxWidth: 170).disabled(busy)
            }
            HStack {
                Button("Grant project") { start("grant") }.disabled(busy || !sourceAvailable || selected.isEmpty || project.isEmpty)
                Button("Revoke project") { start("revoke") }.disabled(busy || !sourceAvailable || selected.isEmpty || project.isEmpty)
                Button("Check access") { start("check") }.disabled(busy || !sourceAvailable || selected.isEmpty || project.isEmpty)
                Button("Remove reference") { start("remove") }.disabled(busy || !sourceAvailable || selected.isEmpty)
                Button("Refresh") { start("list") }.disabled(busy)
                if busy { ProgressView().controlSize(.small) }
            }
            Text(message).font(.callout).accessibilityIdentifier("credentials.status")
            CredentialRoutesDocument(routes: routes, available: sourceAvailable).equatable()
            Text("Activity").font(.headline)
            CredentialActivityDocument(reads: reads, available: activityAvailable).equatable().frame(maxHeight: 180)
            Text("Access receipts contain references and status only. A resolved credential is not a verified job outcome.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .padding(16).frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        .task { await load() }
        .onAppear { hostGeneration = paneHost?.generation ?? 0 }
        .onChange(of: newName + newReference) { _, value in
            paneHost?.hasUnsavedWork = { !value.isEmpty }
            paneHost?.unsavedWorkSummary = "An unsaved credential reference is in the form."
        }
        .onDisappear { operation?.cancel(); paneHost?.reset(generation: hostGeneration) }
    }
    @MainActor private func load() async {
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
            CredentialRoutePresentation.arguments("list"), timeout: 15)
        guard !Task.isCancelled else { return }
        guard result.ok, let data = result.output.data(using: .utf8),
              let loaded = try? JSONDecoder().decode([CredentialRoutePresentation].self, from: data) else {
            sourceAvailable = false
            message = "Credential references unavailable. No value or backend diagnostic is displayed."; return
        }
        sourceAvailable = true
        if routes != loaded { routes = loaded }
        if !routes.contains(where: { $0.name == selected }) { selected = routes.first?.name ?? "" }
        await loadActivity()
        let caps = await CommandemExec.capture(commandemPath: model.commandemPath,
            CredentialRoutePresentation.arguments("capabilities"), timeout: 20)
        guard !Task.isCancelled else { return }
        presenceAvailable = caps.ok && CredentialRoutePresentation.presenceOffered(caps.output)
        if !presenceAvailable { presenceRequired = false }
    }
    @MainActor private func loadActivity() async {
        let result = await CommandemExec.capture(commandemPath: model.commandemPath,
            CredentialRoutePresentation.arguments("audit"), timeout: 15)
        guard !Task.isCancelled else { return }
        guard result.ok, let data = result.output.data(using: .utf8),
              let envelope = try? JSONDecoder().decode(CredentialRoutePresentation.AuditEnvelope.self, from: data) else {
            activityAvailable = false; return
        }
        activityAvailable = true
        if reads != envelope.reads { reads = envelope.reads }
    }
    private func start(_ action: String) {
        guard !busy else { return }; busy = true
        let name = action == "add" ? newName : selected
        let args = CredentialRoutePresentation.arguments(action, name: name, reference: newReference, project: project,
            agents: CredentialRoutePresentation.agentChoices.filter { agents.contains($0) }, span: span, presenceRequired: presenceAvailable && presenceRequired)
        operation = Task { @MainActor in
            defer { busy = false }
            if action == "list" { await load(); return }
            let result = await CommandemExec.capture(commandemPath: model.commandemPath, args, timeout: 15)
            guard !Task.isCancelled else { return }
            if action == "check" {
                struct Access: Decodable { let status: String; let reason: String? }
                let access = result.output.data(using: .utf8).flatMap { try? JSONDecoder().decode(Access.self, from: $0) }
                message = CredentialRoutePresentation.accessMessage(status: access?.status, reason: access?.reason, ok: result.ok)
                await loadActivity()
            } else {
                message = result.ok ? "Reference or project grant updated." : "Action refused. Check the reference and project; revoke grants before removing a reference."
                if result.ok && action == "add" { newName = ""; newReference = ""; selected = name }
                if result.ok { await load() }
            }
        }
    }
}
