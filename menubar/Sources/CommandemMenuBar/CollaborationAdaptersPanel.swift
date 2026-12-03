import CollaborationSyncContract
import SwiftUI

typealias CollaborationCatalogRunner = @Sendable ([String]) async -> CommandemExec.Result

@MainActor
final class CollaborationAdaptersPanelModel: ObservableObject {
    static let disconnectedExplanation = "This panel requires a connected Commandem CLI before it can read the catalog."
    @Published private(set) var snapshot: CollaborationSyncSnapshot?
    @Published private(set) var error: String?
    @Published private(set) var loading = false

    let commandemPath: String
    private let runner: CollaborationCatalogRunner
    private var recoveryReadPending = false

    init(commandemPath: String, snapshot: CollaborationSyncSnapshot? = nil,
         runner: CollaborationCatalogRunner? = nil) {
        self.commandemPath = commandemPath
        self.snapshot = snapshot
        self.runner = runner ?? { args in
            await CommandemExec.capture(commandemPath: commandemPath, args)
        }
    }

    func load() async {
        await load(afterRecovery: false)
    }

    func reloadAfterRecovery() async {
        await load(afterRecovery: true)
    }

    private func load(afterRecovery: Bool) async {
        // The actor yields during the read. A second Refresh must not launch
        // another command. Confirmed recovery is different: the in-flight
        // response may predate the write, so coalesce one fresh read after it.
        if loading {
            recoveryReadPending = recoveryReadPending || afterRecovery
            return
        }
        guard !commandemPath.isEmpty else {
            snapshot = nil
            error = Self.disconnectedExplanation
            return
        }
        loading = true
        defer { loading = false }
        repeat {
            recoveryReadPending = false
            await readCatalog()
        } while recoveryReadPending
    }

    private func readCatalog() async {
        let result = await runner(["sync", "collaboration", "--json"])
        // A confirmed recovery invalidates this older read. Do not publish it
        // as current evidence before the serialized follow-up completes.
        guard !recoveryReadPending else { return }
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
            self.error = UserErrorText.describe(error, fallback: "Could not read the collaboration contract.")
        }
    }
}

/// A value-only read status, shared by the live panel and hermetic snapshots.
/// Retry reads the existing catalog; it does not authorize sync or delivery.
struct CollaborationCatalogReadStatusView: View {
    let connected: Bool
    let loading: Bool
    let error: String?
    let retry: () -> Void

    var body: some View {
        Group {
            if loading {
                VStack(spacing: 8) {
                    ProgressView("Loading collaboration adapters…")
                        .accessibilityIdentifier("collaboration.catalog.loading")
                    Text("Reading the local catalog. No sync or delivery is started.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            } else {
                ContentUnavailableView {
                    Label("Collaboration adapters unavailable",
                        systemImage: "externaldrive.badge.questionmark")
                } description: {
                    Text(CollaborationCatalogBrowserContent.clip(error ?? (connected
                        ? "No authoritative collaboration catalog is available."
                        : CollaborationAdaptersPanelModel.disconnectedExplanation), limit: 1200))
                        .lineLimit(6)
                    Text("Retry reads the local catalog only. It does not start synchronization or deliver Notes and Comments.")
                        .font(.caption)
                } actions: {
                    Button("Retry catalog", systemImage: "arrow.clockwise", action: retry)
                        .disabled(!connected)
                        .accessibilityIdentifier("collaboration.catalog.retry")
                        .accessibilityLabel("Retry reading the collaboration catalog; no sync or delivery")
                }
                .accessibilityIdentifier("collaboration.catalog.unavailable")
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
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
    let healthDocument: NSAttributedString?
    let privacy: String
    let gaps: [CollaborationSyncGap]
    let excludedFixtureCount: Int

    init(snapshot: CollaborationSyncSnapshot) {
        healthDocument = snapshot.health.isEmpty ? nil
            : CollaborationHealthEvidence.document(snapshot.health)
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
        if let healthDocument { rows.append(healthDocument.string) }
        rows += gaps.map { "Open: \($0.name) | \($0.reason)" }
        rows.append("Excluded fixtures: \(excludedFixtureCount)")
        return rows.joined(separator: "\n")
    }
}

/// Catalog reads and explicitly reviewed destination setup are separate paths.
/// Adding a destination saves configuration only; it never exports content.
struct CollaborationAdaptersPanel: View {
    @StateObject private var model: CollaborationAdaptersPanelModel
    @State private var addingDestination = false
    @State private var inspectingRecoveryInbox = false
    let projectNames: [String]?

    init(commandemPath: String, projectNames: [String]? = nil) {
        _model = StateObject(wrappedValue: CollaborationAdaptersPanelModel(
            commandemPath: commandemPath))
        self.projectNames = projectNames
    }

    init(snapshot: CollaborationSyncSnapshot) {
        _model = StateObject(wrappedValue: CollaborationAdaptersPanelModel(
            commandemPath: "", snapshot: snapshot))
        projectNames = nil
    }

    var body: some View {
        VStack(spacing: 0) {
            Group {
                if let snapshot = model.snapshot {
                    catalog(snapshot)
                } else {
                    CollaborationCatalogReadStatusView(connected: !model.commandemPath.isEmpty,
                        loading: model.loading, error: model.error,
                        retry: { Task { await model.load() } })
                }
            }
            Divider()
            HStack {
                Button("Recovery inbox", systemImage: "tray") { inspectingRecoveryInbox = true }
                    .disabled(model.commandemPath.isEmpty)
                    .accessibilityIdentifier("collaboration.recovery-inbox.open")
                    .help("Read retained retry and conflict evidence. No repair or delivery is started.")
                Spacer()
            }
            .padding(12)
        }
        .frame(minWidth: 680, minHeight: 600)
        .task { if model.snapshot == nil { await model.load() } }
        .sheet(isPresented: $inspectingRecoveryInbox) {
            CollaborationRecoveryInboxSheet(commandemPath: model.commandemPath,
                close: { inspectingRecoveryInbox = false })
        }
        .sheet(isPresented: $addingDestination) {
            CollaborationDestinationSetupSheet(commandemPath: model.commandemPath,
                referenceChoices: .init(projectNames: projectNames,
                    profileReferences: model.snapshot.map { snapshot in
                        snapshot.bindings.compactMap { record in
                            guard record.binding?.connection?.provider == "local_markdown" else { return nil }
                            return record.binding?.connection?.profile
                        }
                    }),
                close: { addingDestination = false },
                onSaved: { Task { await model.reloadAfterRecovery() } })
        }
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
                Button("Add destination", systemImage: "plus") { addingDestination = true }
                    .disabled(model.commandemPath.isEmpty)
                    .help("Review and save a new Local Markdown destination. No content is exported.")
                    .accessibilityIdentifier("collaboration.destinations.add")
                Button("Refresh", systemImage: "arrow.clockwise") { Task { await model.load() } }
                    .buttonStyle(.borderless)
                    .disabled(model.loading || model.commandemPath.isEmpty)
            }
            .padding(16)
            Divider()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 14) {
                    privacyPosture(presentation)
                    if let document = presentation.healthDocument {
                        CollaborationHealthEvidenceView(document: document)
                    }
                    CollaborationSavedDestinationsView(bindings: snapshot.bindings,
                        commandemPath: model.commandemPath,
                        onRemoved: { Task { await model.reloadAfterRecovery() } })
                    CollaborationRecoveryPanel(presentation: .init(snapshot: snapshot),
                        commandemPath: model.commandemPath,
                        onResolved: { Task { await model.reloadAfterRecovery() } })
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
                        CollaborationCatalogBrowser(adapters: snapshot.productAdapters)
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
            Text("Catalog inspection starts no sync. Add destination saves reviewed Local Markdown configuration only; it does not export content or start a watcher. The commandem daemon owns configured folder watchers.")
                .font(.caption2).foregroundStyle(.tertiary)
        }
        .padding(12)
        .background(Color.orange.opacity(0.07), in: RoundedRectangle(cornerRadius: 10))
    }
}
