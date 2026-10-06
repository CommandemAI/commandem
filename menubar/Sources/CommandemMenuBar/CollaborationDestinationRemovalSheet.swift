import SwiftUI

/// The selection is immutable. The CLI owns unused-state eligibility and the
/// store transaction; this sheet never deletes content or contacts a provider.
struct CollaborationDestinationRemovalSheet: View {
    @StateObject private var model: CollaborationDestinationRemovalModel
    @State private var acknowledged = false
    let request: CollaborationDestinationRemovalRequest
    let close: () -> Void
    let onRemoved: () -> Void

    init(commandemPath: String, request: CollaborationDestinationRemovalRequest,
         close: @escaping () -> Void, onRemoved: @escaping () -> Void) {
        _model = StateObject(wrappedValue: CollaborationDestinationRemovalModel(commandemPath: commandemPath))
        self.request = request
        self.close = close
        self.onRemoved = onRemoved
    }

    var body: some View {
        CollaborationDestinationRemovalContent(request: request, plan: model.plan, result: model.result,
            working: model.working, error: model.error, unconfirmed: model.unconfirmed,
            acknowledged: $acknowledged, close: { model.cancel(); close() }, preview: {
                acknowledged = false
                let capturedRequest = request
                Task { await model.preview(request: capturedRequest) }
            }, apply: {
                let capturedRequest = request
                let capturedAcknowledgement = acknowledged
                Task {
                    if await model.apply(request: capturedRequest, acknowledged: capturedAcknowledgement) { onRemoved() }
                }
            })
            .onChange(of: model.plan?.id) { _, _ in acknowledged = false }
            .interactiveDismissDisabled(model.working)
            .onDisappear { model.cancel() }
    }
}

/// Value-only presentation for real offscreen review, denial and receipt captures.
struct CollaborationDestinationRemovalContent: View {
    let request: CollaborationDestinationRemovalRequest
    let plan: CollaborationDestinationRemovalPlan?
    let result: CollaborationDestinationRemovalResult?
    let working: Bool
    let error: String?
    let unconfirmed: Bool
    @Binding var acknowledged: Bool
    let close: () -> Void
    let preview: () -> Void
    let apply: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label(title, systemImage: result != nil ? "checkmark.circle" : "folder.badge.minus")
                .font(.title3.weight(.semibold))
            Text("Saved destination · Configuration only").font(.subheadline.weight(.medium))
            ScrollView {
                VStack(alignment: .leading, spacing: 14) {
                    if let result {
                        confirmation(result)
                    } else if let plan {
                        review(plan)
                    } else {
                        selection
                    }
                    if let error {
                        Text(error).font(.caption).foregroundStyle(unconfirmed ? .orange : .red)
                            .fixedSize(horizontal: false, vertical: true)
                            .accessibilityIdentifier("collaboration.removal.error")
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            Divider()
            HStack {
                Button(result != nil || unconfirmed ? "Done" : "Cancel", action: close)
                    .keyboardShortcut(.cancelAction).disabled(working)
                Spacer()
                if working { ProgressView().controlSize(.small) }
                if let plan, result == nil {
                    Button("Remove configuration", role: .destructive, action: apply)
                        .disabled(working || !plan.wire.allowed || !acknowledged)
                        .accessibilityIdentifier("collaboration.removal.apply")
                        .accessibilityLabel("Remove only the reviewed unused destination configuration, preserving content and files")
                } else if result == nil && !unconfirmed {
                    Button("Review removal", action: preview).buttonStyle(.borderedProminent)
                        .disabled(working || !request.valid)
                        .accessibilityIdentifier("collaboration.removal.preview")
                }
            }
        }
        .padding(20)
        .frame(width: 620, height: 660)
    }

    private var title: String {
        if result != nil { return "Configuration removed" }
        if unconfirmed { return "Removal unconfirmed" }
        if let plan, !plan.wire.allowed { return "Removal unavailable" }
        return "Remove unused destination"
    }

    private var selection: some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(unconfirmed
                ? "Close this review and refresh the inventory. A missing receipt is not proof that configuration was left unchanged."
                : "Review the selected saved configuration before removing it. Retained use, a touched checkpoint or any saved-state change can prevent removal.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 8) {
                row("Binding", request.bindingID)
                row("Captured contract", request.contractDigest)
            }
            Text("This local action preserves content, destination files, provider objects and credentials. It is not account authentication or approval to send content.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
        .accessibilityIdentifier("collaboration.removal.selection")
    }

    private func review(_ plan: CollaborationDestinationRemovalPlan) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text(plan.wire.allowed ? "Review exact configuration" : "Configuration cannot be removed")
                .font(.headline)
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 8) {
                row("Binding", plan.submittedRequest.bindingID)
                if let binding = plan.wire.binding {
                    row("Project", binding.localProject)
                    row("Provider", binding.provider)
                    row("Account", binding.account)
                    row("Profile", binding.profile)
                    row("Destination", binding.remoteContainer)
                    row("Direction", binding.direction)
                    row("Authority", binding.authority)
                }
            }
            Divider()
            ForEach(Array(plan.wire.denials.enumerated()), id: \.offset) { _, denial in
                Label(denial, systemImage: "exclamationmark.circle")
                    .font(.caption).foregroundStyle(.orange).fixedSize(horizontal: false, vertical: true)
            }
            ForEach(Array(plan.wire.disclosures.enumerated()), id: \.offset) { _, disclosure in
                Text(disclosure).font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if plan.wire.allowed {
                Toggle("I understand that only unused configuration is removed. Content and files remain.",
                       isOn: $acknowledged)
                    .toggleStyle(.checkbox).font(.caption).disabled(working)
                    .accessibilityIdentifier("collaboration.removal.acknowledgement")
            } else {
                Text("Used destinations need a separate recovery workflow. This review cannot erase their history.")
                    .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
            }
            Text("Review: \(plan.id)").font(.caption2.monospaced()).foregroundStyle(.secondary)
                .textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            Text("Saved-state proof: \(plan.wire.stateDigest)").font(.caption2.monospaced()).foregroundStyle(.secondary)
                .textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
        }
        .accessibilityIdentifier(plan.wire.allowed ? "collaboration.removal.review" : "collaboration.removal.denied")
    }

    private func confirmation(_ result: CollaborationDestinationRemovalResult) -> some View {
        VStack(alignment: .leading, spacing: 12) {
            Text("The CLI confirmed removal of this unused destination configuration and its empty checkpoint.")
                .font(.caption).fixedSize(horizontal: false, vertical: true)
            Grid(alignment: .leading, horizontalSpacing: 12, verticalSpacing: 8) {
                row("Binding", result.bindingID)
                row("Confirmed review", result.reviewDigest)
            }
            Text("Content, destination files, provider objects, credentials and other saved records remain. The inventory will refresh through its existing local read.")
                .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
        }
        .accessibilityIdentifier("collaboration.removal.confirmed")
    }

    private func row(_ title: String, _ value: String) -> some View {
        GridRow(alignment: .top) {
            Text(title).font(.caption.weight(.medium)).foregroundStyle(.secondary)
            Text(value).font(.caption).textSelection(.enabled)
                .fixedSize(horizontal: false, vertical: true)
        }
    }
}
