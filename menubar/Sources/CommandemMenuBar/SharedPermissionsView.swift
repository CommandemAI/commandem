import SwiftUI

struct SharedPermissionsView: View {
    struct Action: Decodable { let kind: String; let resource: String; let directory: String? }
    struct Grant: Decodable, Identifiable {
        let id: String
        let scope: String
        let project: String?
        let provider: String
        let actions: [Action]
        let created_at: String?
        let last_used_at: String?
    }
    struct Report: Decodable { let grants: [Grant] }
    let commandemPath: String?
    // Snapshot-harness fixture seam (the RoadmapView `preview:` pattern):
    // non-nil renders these grants and never shells the CLI.
    var preview: [Grant]? = nil
    @Environment(\.dismiss) private var dismiss
    @State private var grants: [Grant] = []
    @State private var error: String?
    @State private var busy = false

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            HStack {
                Text("Shared permissions").font(.headline)
                Spacer()
                Button("Done") { dismiss() }
            }
            Text("Grants apply across compatible agents. Revocation takes effect on the next request; it cannot undo an action already allowed.")
                .font(.caption).foregroundStyle(.secondary)
            if let error { Text(error).foregroundStyle(.red) }
            List(grants) { grant in
                HStack(alignment: .top) {
                    VStack(alignment: .leading) {
                        Text("\(grant.scope) · \(grant.project ?? "All projects")").font(.headline)
                        ForEach(Array(grant.actions.enumerated()), id: \.offset) { _, action in
                            Text("\(action.kind): \(action.resource)").font(.caption.monospaced()).textSelection(.enabled)
                            if let directory = action.directory { Text("Working directory: \(directory)").font(.caption2) }
                        }
                        Text("Approved through \(grant.provider)").font(.caption2).foregroundStyle(.secondary)
                        if let created = grant.created_at { Text("Created: \(created)").font(.caption2) }
                        Text("Last used: \(grant.last_used_at ?? "Not used yet")").font(.caption2)
                    }
                    Spacer()
                    Button("Revoke") { Task { await refresh(revoke: grant.id) } }.disabled(busy)
                }
            }
            if grants.isEmpty && error == nil { Text("No saved grants.").foregroundStyle(.secondary) }
        }
        .padding(16).frame(width: 650, height: 440)
        .task {
            if let preview { grants = preview } else { await refresh() }
        }
    }
    @MainActor private func refresh(revoke: String? = nil) async {
        busy = true; defer { busy = false }
        // Grants live under the fleet-policy surface (the rework of the codex
        // shared-permissions donor: policy owns BOTH rule kinds), so the
        // manager reads/revokes through `policy grants`.
        var args = ["policy", "grants", "--json"]
        if let revoke { args += ["--revoke", revoke] }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args)
        guard result.exitCode == 0, let data = result.output.data(using: .utf8),
              let report = try? JSONDecoder().decode(Report.self, from: data) else {
            error = "Could not load or update permissions. Check that the installed CLI supports shared grants."
            return
        }
        error = nil; grants = report.grants
    }
}

struct SharedPermissionsButton: View {
    let commandemPath: String?
    @State private var presented = false
    var body: some View {
        Button { presented = true } label: { Image(systemName: "lock.shield") }
            .buttonStyle(.plain).help("Manage shared permissions")
            .accessibilityLabel("Manage shared permissions")
            .sheet(isPresented: $presented) { SharedPermissionsView(commandemPath: commandemPath) }
    }
}
