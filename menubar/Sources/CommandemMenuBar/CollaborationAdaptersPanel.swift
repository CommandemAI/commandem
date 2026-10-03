import CollaborationSyncContract
import SwiftUI

typealias CollaborationCatalogRunner = @Sendable ([String]) async -> CommandemExec.Result

@MainActor
final class CollaborationAdaptersPanelModel: ObservableObject {
    @Published private(set) var snapshot: CollaborationSyncSnapshot?
    @Published private(set) var error: String?
    @Published private(set) var loading = false

    let commandemPath: String
    private let runner: CollaborationCatalogRunner

    init(commandemPath: String, snapshot: CollaborationSyncSnapshot? = nil,
         runner: CollaborationCatalogRunner? = nil) {
        self.commandemPath = commandemPath
        self.snapshot = snapshot
        self.runner = runner ?? { args in
            await CommandemExec.capture(commandemPath: commandemPath, args)
        }
    }

    func load() async {
        guard !commandemPath.isEmpty else { return }
        loading = true
        defer { loading = false }
        let result = await runner(["sync", "collaboration", "--json"])
        guard result.ok else {
            snapshot = nil
            error = result.combined.isEmpty
                ? "The collaboration contract command did not return a catalog."
                : result.combined
            return
        }
        do {
            let envelope = try CollaborationSyncEnvelope.decode(Data(result.output.utf8))
            guard let decoded = envelope.collaborationSync else {
                snapshot = nil
                error = "The collaboration contract returned no catalog."
                return
            }
            snapshot = decoded
            error = nil
        } catch {
            snapshot = nil
            self.error = "Collaboration contract mismatch: \(error.localizedDescription)"
        }
    }
}

struct CollaborationCatalogPresentation: Equatable {
    struct Adapter: Equatable, Identifiable {
        let id: String
        let name: String
        let status: String
        let location: String
        let credential: String
        let resources: String
        let privacy: String
        let evidence: String
        let conformance: String
        let limitations: [String]
    }

    struct Watcher: Equatable, Identifiable {
        let id: String
        let state: String
        let detail: String
        let lastReconciliation: String
        let healthy: Bool
    }

    let adapters: [Adapter]
    let watchers: [Watcher]
    let privacy: String
    let gaps: [CollaborationSyncGap]
    let excludedFixtureCount: Int

    init(snapshot: CollaborationSyncSnapshot) {
        privacy = "Content-free catalog · Local only by default · Incognito does not persist or sync · Outbound review required"
        adapters = snapshot.productAdapters.map { adapter in
            let resources: String
            switch (adapter.supportsNotes, adapter.supportsComments) {
            case (true, true): resources = "Notes + Comments"
            case (true, false): resources = "Notes"
            case (false, true): resources = "Comments"
            case (false, false): resources = "No supported resources"
            }
            let privacy: String
            switch adapter.privateResourceSupport {
            case .supported: privacy = "Private resources supported"
            case .partial, .readOnly, .writeOnly:
                privacy = "Private resources partially supported"
            case .unsupported: privacy = "Private resources unavailable"
            case nil: privacy = "Private-resource support unknown"
            }
            return Adapter(
                id: adapter.id,
                name: adapter.label,
                status: adapter.status == .reference ? "Reference" : adapter.status.rawValue,
                location: adapter.network ? "Uses a provider network" : "On this Mac",
                credential: adapter.credential == "none" ? "No credentials" : "Credential required",
                resources: resources,
                privacy: privacy,
                evidence: adapter.capabilities.evidenceRevision,
                conformance: adapter.conformance,
                limitations: adapter.limitations)
        }
        watchers = snapshot.health.compactMap { health in
            guard let watcherState = health.watcherState else { return nil }
            let failure = health.watcherFailureCode?
                .replacingOccurrences(of: "_", with: " ") ?? ""
            return Watcher(
                id: health.bindingID,
                state: watcherState.capitalized,
                detail: failure.isEmpty ? "Filesystem changes reconcile automatically" : failure,
                lastReconciliation: health.watcherLastReconciliationAt
                    ?? "No successful reconciliation yet",
                healthy: watcherState == "running" && failure.isEmpty)
        }
        gaps = snapshot.open
        excludedFixtureCount = snapshot.adapters.count - snapshot.productAdapters.count
    }

    /// A deterministic semantic snapshot used beside the rendered PNG.
    var snapshotText: String {
        var rows = ["Privacy: \(privacy)"]
        rows += adapters.map { adapter in
            ([adapter.name, adapter.status, adapter.location, adapter.credential,
              adapter.resources, adapter.privacy, adapter.evidence] + adapter.limitations)
                .joined(separator: " | ")
        }
        rows += watchers.map {
            "Watcher: \($0.id) | \($0.state) | \($0.detail) | \($0.lastReconciliation)"
        }
        rows += gaps.map { "Open: \($0.name) | \($0.reason)" }
        rows.append("Excluded fixtures: \(excludedFixtureCount)")
        return rows.joined(separator: "\n")
    }
}

/// Read-only adapter inventory backed only by `sync collaboration --json`.
/// It never creates a binding, starts a watcher, or runs a provider operation.
struct CollaborationAdaptersPanel: View {
    @StateObject private var model: CollaborationAdaptersPanelModel

    init(commandemPath: String) {
        _model = StateObject(wrappedValue: CollaborationAdaptersPanelModel(
            commandemPath: commandemPath))
    }

    init(snapshot: CollaborationSyncSnapshot) {
        _model = StateObject(wrappedValue: CollaborationAdaptersPanelModel(
            commandemPath: "", snapshot: snapshot))
    }

    var body: some View {
        Group {
            if model.loading && model.snapshot == nil {
                ProgressView("Loading collaboration adapters…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let snapshot = model.snapshot {
                catalog(snapshot)
            } else {
                ContentUnavailableView(
                    "Collaboration adapters unavailable",
                    systemImage: "externaldrive.badge.questionmark",
                    description: Text(model.error ?? "No authoritative collaboration catalog is available."))
            }
        }
        .frame(minWidth: 680, minHeight: 600)
        .task { if model.snapshot == nil { await model.load() } }
    }

    private func catalog(_ snapshot: CollaborationSyncSnapshot) -> some View {
        let presentation = CollaborationCatalogPresentation(snapshot: snapshot)
        return VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                VStack(alignment: .leading, spacing: 3) {
                    Label("Collaboration adapters", systemImage: "externaldrive.connected.to.line.below")
                        .font(.title3.weight(.semibold))
                    Text("Available to Notes and Comments from the versioned CLI contract")
                        .font(.caption).foregroundStyle(.secondary)
                }
                Spacer()
                Text("Read catalog · Reviewed recovery")
                    .font(.caption.weight(.semibold))
                    .padding(.horizontal, 8).padding(.vertical, 3)
                    .background(Color.secondary.opacity(0.12), in: Capsule())
                Button("Refresh", systemImage: "arrow.clockwise") { Task { await model.load() } }
                    .buttonStyle(.borderless)
                    .disabled(model.commandemPath.isEmpty)
            }
            .padding(16)
            Divider()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 14) {
                    privacyPosture(presentation)
                    CollaborationRecoveryPanel(presentation: .init(snapshot: snapshot),
                        commandemPath: model.commandemPath,
                        onResolved: { Task { await model.load() } })
                    if !presentation.watchers.isEmpty {
                        watcherHealth(presentation.watchers)
                    }
                    if presentation.adapters.isEmpty {
                        ContentUnavailableView(
                            "No product adapters available",
                            systemImage: "externaldrive.badge.xmark",
                            description: Text("The contract contains no reference or supported adapter. Test fixtures are not product choices."))
                            .frame(maxWidth: .infinity, minHeight: 180)
                    } else {
                        ForEach(presentation.adapters) { adapter in adapterCard(adapter) }
                    }
                    limits(presentation)
                }
                .padding(16)
            }
        }
    }

    private func watcherHealth(_ watchers: [CollaborationCatalogPresentation.Watcher]) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Label("Folder watcher health", systemImage: "waveform.path.ecg").font(.headline)
            ForEach(watchers) { watcher in
                HStack(alignment: .top, spacing: 9) {
                    Image(systemName: watcher.healthy
                          ? "checkmark.circle.fill" : "exclamationmark.triangle.fill")
                        .foregroundStyle(watcher.healthy ? Color.green : Color.orange)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(watcher.id).font(.caption.weight(.semibold).monospaced())
                            Text(watcher.state).font(.caption2.weight(.semibold))
                                .padding(.horizontal, 6).padding(.vertical, 2)
                                .background((watcher.healthy ? Color.green : Color.orange)
                                    .opacity(0.12), in: Capsule())
                        }
                        Text(watcher.detail).font(.caption).foregroundStyle(.secondary)
                        Text("Last reconciliation: \(watcher.lastReconciliation)")
                            .font(.caption2).foregroundStyle(.tertiary)
                    }
                }
            }
        }
        .padding(12)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 10))
    }

    private func privacyPosture(_ presentation: CollaborationCatalogPresentation) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            Label("Privacy posture", systemImage: "hand.raised.fill").font(.headline)
            Text(presentation.privacy + ". Any future outbound action still requires a saved account/Profile binding, exact audience and retention review, and the approved payload digest.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .padding(12)
        .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: 10))
    }

    private func adapterCard(_ adapter: CollaborationCatalogPresentation.Adapter) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .firstTextBaseline) {
                Label(adapter.name, systemImage: "doc.plaintext").font(.headline)
                Text(adapter.status)
                    .font(.caption2.weight(.semibold))
                    .padding(.horizontal, 7).padding(.vertical, 2)
                    .background(Color.green.opacity(0.14), in: Capsule())
                Spacer()
                Text(adapter.evidence).font(.caption2.monospaced()).foregroundStyle(.tertiary)
            }
            HStack(spacing: 7) {
                postureChip(adapter.location, icon: adapter.location == "On this Mac" ? "desktopcomputer" : "network")
                postureChip(adapter.credential, icon: "key.slash")
                postureChip(adapter.resources, icon: ConversationLanguage.commentsIcon)
                postureChip(adapter.privacy, icon: "lock.shield")
            }
            .accessibilityElement(children: .combine)
            Text("Evidence: \(adapter.conformance)")
                .font(.caption).foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 4) {
                Text("Current limits").font(.caption.weight(.semibold))
                ForEach(adapter.limitations, id: \.self) { limitation in
                    Label(limitation, systemImage: "minus.circle")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .padding(13)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 10))
    }

    private func postureChip(_ text: String, icon: String) -> some View {
        Label(text, systemImage: icon)
            .font(.caption2)
            .padding(.horizontal, 7).padding(.vertical, 4)
            .background(Color.secondary.opacity(0.10), in: Capsule())
    }

    private func limits(_ presentation: CollaborationCatalogPresentation) -> some View {
        VStack(alignment: .leading, spacing: 7) {
            Label("Not available yet", systemImage: "exclamationmark.triangle").font(.headline)
            ForEach(presentation.gaps) { gap in
                VStack(alignment: .leading, spacing: 2) {
                    Text(gap.name.replacingOccurrences(of: "_", with: " ").capitalized)
                        .font(.caption.weight(.semibold))
                    Text(gap.reason).font(.caption).foregroundStyle(.secondary)
                }
            }
            if presentation.excludedFixtureCount > 0 {
                Text("Deterministic test fixtures are excluded from this product catalog.")
                    .font(.caption2).foregroundStyle(.tertiary)
            }
            Text("This read-only surface cannot create bindings or write providers. The commandem daemon owns configured folder watchers.")
                .font(.caption2).foregroundStyle(.tertiary)
        }
        .padding(12)
        .background(Color.orange.opacity(0.07), in: RoundedRectangle(cornerRadius: 10))
    }
}
