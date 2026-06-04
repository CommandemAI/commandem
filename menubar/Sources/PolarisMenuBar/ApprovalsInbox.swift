import SwiftUI

// ApprovalsInboxView is the cross-project "needs you" queue: pending
// tool approvals raised by ANY live chat, answerable from one place
// (not just the chat pane that raised them). It is a pure stream
// consumer + dispatcher — model.pendingApprovals is fed by the stream's
// `approvals` event, and Allow/Deny shell out to `polaris approve-tool`,
// which routes the decision to the owning proxy.
struct ApprovalsInboxView: View {
    @ObservedObject var model: PolarisModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Approval inbox", systemImage: "hand.raised")
                    .font(.headline)
                Spacer()
                Button("Done") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()

            if model.pendingApprovals.isEmpty {
                VStack(spacing: 8) {
                    Image(systemName: "checkmark.circle")
                        .font(.largeTitle)
                        .foregroundStyle(.secondary)
                    Text("No pending approvals")
                        .foregroundStyle(.secondary)
                    Text("Tool prompts from live chats appear here.")
                        .font(.caption)
                        .foregroundStyle(.tertiary)
                }
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .padding(40)
            } else {
                ScrollView {
                    VStack(spacing: 8) {
                        ForEach(model.pendingApprovals) { item in
                            ApprovalCard(model: model, item: item)
                        }
                    }
                    .padding()
                }
            }
        }
        .frame(width: 480, height: 380)
    }
}

private struct ApprovalCard: View {
    @ObservedObject var model: PolarisModel
    let item: ApprovalItem

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "hand.raised.fill")
                    .foregroundStyle(.orange)
                Text(item.project)
                    .font(.system(.caption, design: .rounded))
                    .foregroundStyle(.secondary)
                Text(item.tool)
                    .font(.body.weight(.semibold))
                Spacer()
            }
            if !item.preview.isEmpty {
                Text(item.preview)
                    .font(.system(.caption, design: .monospaced))
                    .lineLimit(3)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            HStack {
                Spacer()
                Button("Deny") { decide(allow: false) }
                    .keyboardShortcut(.cancelAction)
                Button("Allow") { decide(allow: true) }
                    .buttonStyle(.borderedProminent)
            }
        }
        .padding(10)
        .background(Color.orange.opacity(0.08))
        .overlay(
            RoundedRectangle(cornerRadius: 8)
                .stroke(Color.orange.opacity(0.4))
        )
    }

    private func decide(allow: Bool) {
        PolarisDispatch.approveTool(polarisPath: model.polarisPath, id: item.id, allow: allow)
        // Optimistic removal so the card vanishes immediately; the next
        // stream `approvals` event reconciles the authoritative list.
        model.pendingApprovals.removeAll { $0.id == item.id }
        model.flash("\(allow ? "Allowed" : "Denied") \(item.tool) in \(item.project)")
    }
}
