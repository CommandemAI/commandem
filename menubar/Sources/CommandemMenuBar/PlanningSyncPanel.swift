import PlanningSyncContract
import SwiftUI

@MainActor
final class PlanningSyncPanelModel: ObservableObject {
    @Published private(set) var snapshot: PlanningSyncSnapshot?
    @Published private(set) var error: String?
    @Published private(set) var loading = false

    let commandemPath: String

    init(commandemPath: String, snapshot: PlanningSyncSnapshot? = nil) {
        self.commandemPath = commandemPath
        self.snapshot = snapshot
    }

    func load() async {
        guard !commandemPath.isEmpty else { return }
        loading = snapshot == nil
        defer { loading = false }
        let result = await CommandemExec.capture(
            commandemPath: commandemPath, ["sync", "planning", "--json"])
        guard result.ok else {
            error = result.combined.isEmpty ? "Planning Sync is unavailable." : result.combined
            return
        }
        do {
            let envelope = try PlanningSyncEnvelope.decode(Data(result.output.utf8))
            guard let decoded = envelope.planningSync else {
                error = "Planning Sync returned no contract snapshot."
                return
            }
            snapshot = decoded
            error = nil
        } catch {
            self.error = "Planning Sync contract mismatch: \(error.localizedDescription)"
        }
    }
}
/// Provider-neutral Planning Sync inspector. It renders only the versioned
/// shared contract; providers never branch the view or acquire UI-only rules.
struct PlanningSyncPanel: View {
    @StateObject private var model: PlanningSyncPanelModel
    @State private var showingCollaborationAdapters = false

    init(commandemPath: String) {
        _model = StateObject(wrappedValue: PlanningSyncPanelModel(commandemPath: commandemPath))
    }

    init(snapshot: PlanningSyncSnapshot) {
        _model = StateObject(wrappedValue: PlanningSyncPanelModel(commandemPath: "", snapshot: snapshot))
    }

    var body: some View {
        Group {
            if model.loading && model.snapshot == nil {
                ProgressView("Loading Planning Sync…")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
            } else if let snapshot = model.snapshot {
                syncContent(snapshot)
            } else {
                ContentUnavailableView(
                    "Planning Sync unavailable",
                    systemImage: "arrow.triangle.2.circlepath",
                    description: Text(model.error ?? "No shared contract snapshot is available."))
            }
        }
        .frame(minWidth: 660, minHeight: 560)
        .task { if model.snapshot == nil { await model.load() } }
        .sheet(isPresented: $showingCollaborationAdapters) {
            CollaborationAdaptersPanel(commandemPath: model.commandemPath)
        }
    }

    private func syncContent(_ snapshot: PlanningSyncSnapshot) -> some View {
        let summary = PlanningSyncSummary(snapshot: snapshot)
        return VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 10) {
                Label("Planning Sync", systemImage: "arrow.triangle.2.circlepath")
                    .font(.title3.weight(.semibold))
                Text(summary.state.rawValue)
                    .font(.caption.weight(.semibold))
                    .padding(.horizontal, 8).padding(.vertical, 3)
                    .background(summary.state == .attention ? Color.orange.opacity(0.18) : Color.accentColor.opacity(0.14),
                                in: Capsule())
                Spacer()
                Button("Adapters", systemImage: "externaldrive.connected.to.line.below") {
                    showingCollaborationAdapters = true
                }
                .buttonStyle(.borderless)
                .disabled(model.commandemPath.isEmpty)
                .help("View the read-only Notes and Comments adapter catalog")
                Button("Refresh", systemImage: "arrow.clockwise") { Task { await model.load() } }
                    .buttonStyle(.borderless)
                    .disabled(model.commandemPath.isEmpty)
            }
            .padding(16)
            Divider()
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 16) {
                    availability(snapshot)
                    contractSection("Bindings", count: snapshot.bindings.count, icon: "link") {
                        ForEach(snapshot.bindings) { record in
                            let binding = record.binding
                            contractRow(
                                binding.localProject + " ↔ " + binding.remoteContainer,
                                detail: [binding.connection.provider, binding.connection.account,
                                         binding.connection.profile, binding.direction, binding.authority]
                                    .filter { !$0.isEmpty }.joined(separator: " · "))
                        }
                    }
                    contractSection("Previews", count: snapshot.previews.count, icon: "eye") {
                        ForEach(Array(snapshot.previews.enumerated()), id: \.offset) { _, preview in
                            contractRow(
                                preview.source.kind + " " + preview.source.id,
                                detail: "\(preview.writes.count) writes · \(preview.coercions.count) coercions · \(preview.losses.count) losses")
                        }
                    }
                    contractSection("Apply & Pull", count: snapshot.operations.count,
                                    icon: "arrow.left.arrow.right") {
                        ForEach(snapshot.operations) { operation in
                            contractRow(operation.action.rawValue.capitalized + " · " + operation.status,
                                        detail: operation.bindingID)
                        }
                    }
                    contractSection("Health", count: snapshot.health.count, icon: "heart.text.square") {
                        ForEach(snapshot.health) { health in
                            contractRow(health.state.capitalized,
                                        detail: health.detail ?? health.bindingID)
                        }
                    }
                    contractSection("Conflicts", count: snapshot.conflicts.count,
                                    icon: "exclamationmark.triangle") {
                        ForEach(snapshot.conflicts) { conflict in
                            contractRow(conflict.source.kind + " " + conflict.source.id,
                                        detail: (conflict.field ?? "object") + " · " + conflict.state)
                        }
                    }
                    contractSection("Receipts", count: snapshot.receipts.count, icon: "doc.text") {
                        ForEach(snapshot.receipts) { receipt in
                            contractRow(receipt.action.rawValue.capitalized + " · " + receipt.status,
                                        detail: receipt.at)
                        }
                    }
                }
                .padding(16)
            }
        }
    }

    private func availability(_ snapshot: PlanningSyncSnapshot) -> some View {
        HStack(spacing: 8) {
            ForEach(snapshot.availability, id: \.action) { item in
                VStack(spacing: 4) {
                    Image(systemName: item.available ? "checkmark.circle.fill" : "minus.circle")
                        .foregroundStyle(item.available ? Color.green : Color.secondary)
                    Text(item.action.rawValue.capitalized).font(.caption2)
                }
                .frame(maxWidth: .infinity)
                .help(item.reason ?? (item.available ? "Available" : "Unavailable"))
            }
        }
        .padding(12)
        .background(Color.secondary.opacity(0.08), in: RoundedRectangle(cornerRadius: 10))
    }

    private func contractSection<Content: View>(
        _ title: String, count: Int, icon: String, @ViewBuilder content: () -> Content
    ) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack {
                Label(title, systemImage: icon).font(.headline)
                Spacer()
                Text("\(count)").font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
            if count == 0 {
                Text("No \(title.lowercased()) yet")
                    .font(.caption).foregroundStyle(.secondary).padding(.vertical, 4)
            } else {
                content()
            }
        }
        .padding(12)
        .background(Color.secondary.opacity(0.06), in: RoundedRectangle(cornerRadius: 10))
    }

    private func contractRow(_ title: String, detail: String) -> some View {
        HStack(alignment: .firstTextBaseline) {
            Text(title).font(.callout.weight(.medium)).lineLimit(1)
            Spacer(minLength: 12)
            Text(detail).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                .multilineTextAlignment(.trailing)
        }
    }
}
