import CollaborationSyncContract
import Foundation
import SwiftUI

/// Saved configuration inspection only. All buttons fetch the catalog; none
/// configure, authorize, retry delivery, remove or open a provider/destination.
struct MobileDestinationsView: View {
    let projectName: String
    @EnvironmentObject private var api: CommandemAPI
    @StateObject private var model = MobileDestinationsModel()

    var body: some View {
        Form {
            Section("Saved destinations") {
                Text(projectName).textSelection(.enabled)
                    .accessibilityIdentifier("destinations.project")
                if model.demo {
                    Label("Synthetic demo — no destination was contacted", systemImage: "theatermasks")
                        .accessibilityIdentifier("destinations.demo")
                }
                stateSummary
                if let refreshed = model.lastRefresh {
                    LabeledContent("Last successful catalog read", value: refreshed.formatted())
                }
                if model.bounded {
                    Text("Showing the first \(model.rows.count) of \(model.matchingCount) matching saved records. Ambiguity was checked against the full catalog.")
                        .font(.footnote)
                }
                if model.unassociatedCount > 0 {
                    Text("\(model.unassociatedCount) saved record(s) lack project identity and cannot be associated with this project.")
                        .font(.footnote)
                }
                Button("Refresh", systemImage: "arrow.clockwise") {
                    Task { await model.refresh(api, projectName: projectName) }
                }.disabled(model.loading)
                    .accessibilityIdentifier("destinations.refresh")
            }
            ForEach(model.rows) { row in
                Section {
                    metadata("Saved binding ID", row.bindingID, identifier: "destinations.binding.\(row.id)")
                    if let explanation = row.explanation { Text(explanation).foregroundStyle(.secondary) }
                    metadata("Provider", row.provider)
                    metadata("Account", row.account)
                    metadata("Profile", row.profile)
                    metadata("Destination", row.container)
                    metadata("Direction", row.direction)
                    metadata("Authority", row.authority)
                    metadata("Stored capability evidence", row.capabilityRevision)
                    metadata("Saved record updated", row.updatedAt)
                    Text(credentialDescription(row.credentialConfigured)).font(.footnote)
                    if let health = row.health {
                        metadata("Observed health", health.state)
                        Text("Queued \(health.queued) · retrying \(health.retrying) · failed \(health.failed) · pending inbox \(health.pendingInbox) · conflicts \(health.pendingConflicts)")
                            .font(.footnote)
                        metadata("Health observed", health.updatedAt)
                        metadata("Watcher", health.watcherState)
                    } else { Text(row.healthExplanation ?? "Health unavailable").foregroundStyle(.secondary) }
                    if let adapter = row.adapter {
                        Text("Static adapter evidence — not live authorization").font(.footnote)
                        metadata("Conformance scope", adapter.conformance)
                        ForEach(adapter.capabilities.resources.keys.sorted(), id: \.self) { kind in
                            if let resource = adapter.capabilities.resources[kind] {
                                Text("\(kind): declared operations").font(.footnote)
                                ForEach(resource.operations.keys.sorted(), id: \.self) { operation in
                                    if let evidence = resource.operations[operation] {
                                        metadata(operation, evidence.support.rawValue)
                                    }
                                }
                            }
                        }
                        ForEach(Array(adapter.limitations.enumerated()), id: \.offset) { _, limitation in
                            Text(limitation).font(.footnote).foregroundStyle(.secondary)
                        }
                    } else { Text("Static capability and limitation evidence unavailable.").font(.footnote) }
                    Text("Audience and retention policy are not established by this saved catalog.").font(.footnote)
                } header: { Text("Saved record") }
            }
            Section {
                Text("Read-only saved configuration. A stored account, credential reference or healthy record does not establish current provider authorization. This screen cannot set up, remove or recover destinations.")
                    .font(.footnote).foregroundStyle(.secondary)
                    .accessibilityIdentifier("destinations.read-only")
            }
        }
        .accessibilityIdentifier("destinations.inspector")
        .navigationTitle("Destinations")
        .task(id: RefreshScope(context: api.destinationsContext, project: Data(projectName.utf8))) {
            await model.refresh(api, projectName: projectName)
        }
        .refreshable { await model.refresh(api, projectName: projectName) }
        .onDisappear { model.reset() }
    }

    @ViewBuilder private var stateSummary: some View {
        switch model.state {
        case .idle: Text("Refresh to inspect this Mac's saved configuration.")
        case .loading: ProgressView("Reading saved configuration…")
        case .ready: Text("\(model.matchingCount) saved record(s) match this project's exact identity.")
                .accessibilityIdentifier("destinations.ready")
        case .empty: Text("The validated catalog contains no saved destination for this exact project identity.")
                .accessibilityIdentifier("destinations.empty")
        case .unavailable, .failed: Text(model.errorMessage ?? "Saved configuration unavailable.").foregroundStyle(.secondary)
        case .stale:
            Text("Last-good saved configuration — refresh failed. This data may be stale.").foregroundStyle(.orange)
            if let error = model.errorMessage { Text(error).font(.footnote) }
        }
        if model.loading && model.state != .loading { ProgressView("Refreshing…") }
    }

    private func metadata(_ label: String, _ value: String?, identifier: String? = nil) -> some View {
        LabeledContent(label) {
            if let identifier {
                Text(value ?? "Unavailable").textSelection(.enabled).accessibilityIdentifier(identifier)
            } else {
                Text(value ?? "Unavailable").textSelection(.enabled)
            }
        }
    }

    private struct RefreshScope: Hashable {
        let context: MobileDestinationsContext
        let project: Data
    }

    private func credentialDescription(_ configured: Bool?) -> String {
        switch configured {
        case true: return "A credential reference is stored; current authorization is not verified."
        case false: return "No credential reference is stored; current authorization is not verified."
        case nil: return "Stored credential-reference metadata is unavailable."
        }
    }
}
