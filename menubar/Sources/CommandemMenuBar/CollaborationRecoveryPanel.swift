import CollaborationSyncContract
import SwiftUI

struct CollaborationRecoveryPresentation {
    static let rowLimit = 30
    let operations: [CollaborationSyncOperation]
    let conflicts: [CollaborationSyncConflict]
    let operationTotal: Int
    let conflictTotal: Int
    let bindings: [CollaborationSyncBindingRecord]

    init(snapshot: CollaborationSyncSnapshot) {
        operationTotal = snapshot.operationCount
        conflictTotal = snapshot.conflictCount
        bindings = snapshot.bindings
        // Pending/problematic deliveries come first; completed history cannot
        // bury an actionable failure. Stable IDs break ties reproducibly.
        func rank(_ state: String) -> Int {
            switch state {
            case "failed": return 0
            case "retry": return 1
            case "executing": return 2
            case "queued": return 3
            case "done": return 5
            default: return 4
            }
        }
        operations = Array(snapshot.operations.sorted {
            if rank($0.state) != rank($1.state) { return rank($0.state) < rank($1.state) }
            if $0.updatedAt != $1.updatedAt { return $0.updatedAt > $1.updatedAt }
            return $0.id < $1.id
        }.prefix(Self.rowLimit))
        conflicts = Array(snapshot.conflicts.sorted {
            if ($0.state == "pending") != ($1.state == "pending") { return $0.state == "pending" }
            if $0.createdAt != $1.createdAt { return $0.createdAt > $1.createdAt }
            return $0.id < $1.id
        }.prefix(Self.rowLimit))
    }

    static func guidance(_ state: String) -> String {
        switch state {
        case "queued": return "Waiting for delivery. A local save is not proof of external delivery."
        case "executing": return "Delivery is in progress. Do not create a duplicate operation."
        case "retry": return "Retry is pending. Review the original durable delivery; leases and the deadline below still apply."
        case "failed": return "Delivery stopped. Keep the local edit and review the destination/account before preparing another attempt."
        case "done": return "The shared runtime recorded completed delivery."
        default: return "This delivery state is not recognized. Refresh with a compatible CLI; no recovery action is inferred."
        }
    }
}

/// Inspect, refresh and select/copy evidence. No raw state mutation, provider
/// call or implicit retry is authorized by opening this surface.
struct CollaborationRecoveryPanel: View {
    let presentation: CollaborationRecoveryPresentation
    @StateObject private var resolution: CollaborationNoteResolutionModel
    @StateObject private var retry: CollaborationDeliveryRetryModel
    let onResolved: () -> Void
    @State private var inspected: CollaborationOperationEvidence?

    init(presentation: CollaborationRecoveryPresentation, commandemPath: String = "",
         onResolved: @escaping () -> Void = {}) {
        self.presentation = presentation
        _resolution = StateObject(wrappedValue: CollaborationNoteResolutionModel(commandemPath: commandemPath))
        _retry = StateObject(wrappedValue: CollaborationDeliveryRetryModel(commandemPath: commandemPath))
        self.onResolved = onResolved
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label("Sync Activity", systemImage: "arrow.triangle.2.circlepath").font(.headline)
            Text("Deliveries: \(presentation.operationTotal) · Conflicts: \(presentation.conflictTotal)")
                .font(.caption).foregroundStyle(.secondary)
            if presentation.operationTotal == 0 && presentation.conflictTotal == 0 {
                Text("No recorded deliveries or conflicts. This does not certify an external connection.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            ForEach(presentation.operations) { operation in
                VStack(alignment: .leading, spacing: 4) {
                    Text("\(operation.state.capitalized) · \(operation.attempts) attempts")
                        .font(.caption.weight(.semibold))
                    Text(CollaborationRecoveryPresentation.guidance(operation.state))
                        .font(.caption).foregroundStyle(.secondary)
                    evidence("Operation", operation.id)
                    evidence("Binding", operation.bindingID)
                    Button("Inspect evidence") {
                        inspected = CollaborationOperationEvidence(operation: operation, bindings: presentation.bindings)
                    }
                    .font(.caption)
                    .accessibilityIdentifier("collaboration.operation.inspect.\(operation.id)")
                    .accessibilityLabel("Inspect delivery evidence for operation \(CollaborationCatalogBrowserContent.clip(operation.id, limit: 120))")
                    if let deadline = operation.nextAttemptAt { evidence("Not before", deadline) }
                    if let code = operation.failureCode { evidence("Failure code", code) }
                    if ["queued", "retry", "executing"].contains(operation.state) {
                        Button("Review original delivery") {
                            Task { await retry.preview(operationID: operation.id) }
                        }
                        .font(.caption)
                        .disabled(retry.working || resolution.working || retry.commandemPath.isEmpty)
                        Text("Local Markdown recovery only. Other providers require their original adapter review; no account is inferred.")
                            .font(.caption2).foregroundStyle(.secondary)
                    }
                }
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.secondary.opacity(0.07), in: RoundedRectangle(cornerRadius: 8))
            }
            ForEach(presentation.conflicts) { conflict in
                VStack(alignment: .leading, spacing: 4) {
                    Label("\(conflict.kind.capitalized) conflict · \(conflict.state)", systemImage: "exclamationmark.triangle")
                        .font(.caption.weight(.semibold))
                    Text(conflict.state == "resolved"
                         ? "Resolved locally. Both original branches remain preserved; this does not prove external delivery."
                         : "Both branches remain preserved. Review a local choice before applying; opening this evidence never chooses a winner.")
                        .font(.caption).foregroundStyle(.secondary)
                    evidence("Conflict", conflict.id)
                    evidence("Binding", conflict.bindingID)
                    evidence("Object", conflict.objectID)
                    evidence("Base revision", conflict.baseRevision ?? "Not recorded")
                    evidence("Local revision", conflict.localRevision)
                    evidence("Remote revision", conflict.remoteRevision)
                    if conflict.kind == "note" && conflict.state == "pending" {
                        HStack {
                            Button("Review keep local") {
                                Task { await resolution.preview(conflictID: conflict.id, choice: "keep_local") }
                            }
                            Button("Review use remote") {
                                Task { await resolution.preview(conflictID: conflict.id, choice: "use_remote") }
                            }
                        }
                        .font(.caption)
                        .disabled(resolution.working || retry.working || resolution.commandemPath.isEmpty)
                        if resolution.commandemPath.isEmpty {
                            Text("Review requires a connected Commandem CLI. This preview cannot apply a choice.")
                                .font(.caption2).foregroundStyle(.secondary)
                        }
                    }
                }
                .padding(10)
                .frame(maxWidth: .infinity, alignment: .leading)
                .background(Color.orange.opacity(0.08), in: RoundedRectangle(cornerRadius: 8))
            }
            if presentation.operationTotal > presentation.operations.count || presentation.conflictTotal > presentation.conflicts.count {
                Text("Showing up to 30 deliveries and 30 conflicts. The CLI retains the complete evidence.")
                    .font(.caption2).foregroundStyle(.secondary)
            }
            if let error = resolution.error, resolution.plan == nil {
                Text(error).font(.caption).foregroundStyle(.red)
            }
            if let error = retry.error, retry.plan == nil {
                Text(error).font(.caption).foregroundStyle(.red)
            }
        }
        .textSelection(.enabled)
        .padding(12)
        .background(Color.secondary.opacity(0.05), in: RoundedRectangle(cornerRadius: 10))
        .sheet(item: $inspected) { evidence in
            CollaborationOperationEvidenceSheet(evidence: evidence, close: { inspected = nil })
        }
        .sheet(item: $resolution.plan) { plan in
            CollaborationNoteResolutionSheet(plan: plan, working: resolution.working,
                error: resolution.error, close: { resolution.plan = nil },
                apply: { Task { if await resolution.apply() { onResolved() } } })
        }
        .sheet(item: retry.presentationBinding()) { review in
            CollaborationDeliveryRetrySheet(plan: review.plan, working: retry.working,
                error: retry.error, close: { retry.cancel(generation: review.generation) },
                apply: { Task {
                    if await retry.apply(reviewID: review.plan.id, generation: review.generation) { onResolved() }
                } })
                .onDisappear { retry.cancel(generation: review.generation) }
        }
        .onDisappear { retry.cancel() }
    }

    private func evidence(_ label: String, _ value: String) -> some View {
        Text("\(label): \(value)").font(.caption2.monospaced())
            .fixedSize(horizontal: false, vertical: true)
    }
}
