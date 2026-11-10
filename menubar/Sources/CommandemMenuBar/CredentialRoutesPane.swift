import SwiftUI

struct CredentialRoutePresentation: Decodable, Equatable, Identifiable {
    let name: String
    let reference: String
    let grants: [Grant]
    var id: String { name }
    struct Grant: Decodable, Equatable { let project: String; let root: String }
    static func accessMessage(status: String?, reason: String?, ok: Bool) -> String {
        if ok && status == "resolved" { return "Access resolved in memory. No value was displayed or logged." }
        switch reason {
        case "project_not_granted": return "Grant this exact project before checking access. No credential was read."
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
    static func arguments(_ action: String, name: String = "", reference: String = "", project: String = "") -> [String] {
        var args = ["provider", "credential-" + action]
        if action != "list" { args += [name] }
        if action == "add" { args += ["--credential-ref", reference] }
        if ["grant", "revoke", "check"].contains(action) { args += ["--for-project", project] }
        return args + ["--json"]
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
            route.name + "\n" + route.reference + "\nGranted: " + (route.grants.isEmpty ? "No projects" : route.grants.map { $0.project + " (" + $0.root + ")" }.joined(separator: ", "))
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

struct CredentialRoutesPane: View {
    let model: CommandemModel
    var paneHost: WorkPaneHost? = nil
    @State private var routes: [CredentialRoutePresentation] = []
    @State private var sourceAvailable = false
    @State private var selected = ""
    @State private var project = ""
    @State private var newName = ""
    @State private var newReference = ""
    @State private var message = "Only references are stored here. Values stay in your credential manager."
    @State private var busy = false
    @State private var operation: Task<Void, Never>?
    @State private var hostGeneration = 0

    static let introCopy = "Save a reference to a Keychain item or external vault entry, and record which exact project it is granted to. Grants are recorded only: they are not enforced yet, so they do not restrict what any feature can read today. Keychain uses existing Commandem provider accounts; external tools are set up separately. No vault is created."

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
    }
    private func start(_ action: String) {
        guard !busy else { return }; busy = true
        let name = action == "add" ? newName : selected
        let args = CredentialRoutePresentation.arguments(action, name: name, reference: newReference, project: project)
        operation = Task { @MainActor in
            defer { busy = false }
            if action == "list" { await load(); return }
            let result = await CommandemExec.capture(commandemPath: model.commandemPath, args, timeout: 15)
            guard !Task.isCancelled else { return }
            if action == "check" {
                struct Access: Decodable { let status: String; let reason: String? }
                let access = result.output.data(using: .utf8).flatMap { try? JSONDecoder().decode(Access.self, from: $0) }
                message = CredentialRoutePresentation.accessMessage(status: access?.status, reason: access?.reason, ok: result.ok)
            } else {
                message = result.ok ? "Reference or project grant updated." : "Action refused. Check the reference and project; revoke grants before removing a reference."
                if result.ok && action == "add" { newName = ""; newReference = ""; selected = name }
                if result.ok { await load() }
            }
        }
    }
}
