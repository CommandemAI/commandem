import SwiftUI

// ApprovalsInboxView is the cross-project "needs you" queue: pending
// tool approvals raised by ANY live chat, answerable from one place
// (not just the chat pane that raised them). It is a pure stream
// consumer + dispatcher — model.pendingApprovals is fed by the stream's
// `approvals` event, and Allow/Deny shell out to `commandem approve-tool`,
// which routes the decision to the owning proxy.
struct ApprovalsInboxView: View {
    let model: CommandemModel
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack {
                Label("Approval inbox", systemImage: "hand.raised")
                    .font(.headline)
                Spacer()
                if !model.pendingApprovals.isEmpty {
                    Button("Deny all") { decideAll(allow: false) }
                    Button("Allow all") { decideAll(allow: true) }
                }
                Button("Done") { dismiss() }
                    .keyboardShortcut(.defaultAction)
            }
            .padding()
            Divider()

            if model.pendingApprovals.isEmpty {
                VStack(spacing: Space.sm) {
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
                    VStack(spacing: Space.sm) {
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

    // decideAll answers every pending approval at once. Optimistic clear;
    // the next `approvals` stream event reconciles the authoritative list.
    private func decideAll(allow: Bool) {
        let items = model.pendingApprovals
        for a in items {
            CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: a.id, allow: allow)
        }
        model.pendingApprovals.removeAll()
        model.flash("\(allow ? "Allowed" : "Denied") \(items.count)")
    }
}

private struct ApprovalCard: View {
    let model: CommandemModel
    let item: ApprovalItem

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 6) {
                Image(systemName: "hand.raised.fill")
                    .foregroundStyle(StatusPalette.warn)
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
                    .lineLimit(2)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let diff = item.diff, !diff.isEmpty {
                DiffPreview(diff: diff)
                    .frame(maxHeight: 130)
            }
            HStack {
                Spacer()
                Button("Deny", role: .destructive) { decide(allow: false) }
                    .keyboardShortcut(.cancelAction)
                    .tint(StatusPalette.bad)
                Button("Allow") { decide(allow: true) }
                    .buttonStyle(.borderedProminent)
            }
        }
        .padding(10)
        .background(StatusPalette.warn.opacity(0.08))
        .overlay(
            RoundedRectangle(cornerRadius: Radius.md)
                .stroke(StatusPalette.warn.opacity(0.4))
        )
    }

    private func decide(allow: Bool) {
        CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: item.id, allow: allow)
        // Optimistic removal so the card vanishes immediately; the next
        // stream `approvals` event reconciles the authoritative list.
        model.pendingApprovals.removeAll { $0.id == item.id }
        model.flash("\(allow ? "Allowed" : "Denied") \(item.tool) in \(item.project)")
    }
}

// DiffPreview renders a bounded "-/+" edit preview with red/green lines,
// so an approval shows WHAT changes, not just a path. Shared by the inbox
// card and the in-chat permission card.
struct DiffPreview: View {
    let diff: String

    // A large tool-approval diff (an agent editing a big file) must not
    // materialize a selectable Text per line up front: this used to be a plain
    // VStack, which builds + lays out EVERY line even though the pane is clamped
    // to ~130pt, and textSelection is not free per view. LazyVStack renders only
    // visible rows; the line cap bounds the ForEach itself (a LazyVStack still
    // walks the full ForEach on first layout, per the CommandemDiff doctrine).
    static let maxLines = 400

    var body: some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 0) {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, line in
                    Text(line.isEmpty ? " " : line)
                        .font(.system(.subheadline, design: .monospaced))
                        .foregroundStyle(color(line))
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
                if truncated {
                    Text("… diff truncated (\(allLines.count) lines). Review the full change before approving.")
                        .font(.caption2).foregroundStyle(.secondary).padding(.top, 4)
                }
            }
            .padding(6)
        }
        .background(Color.secondary.opacity(0.06))
        .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
    }

    private var allLines: [String] {
        diff.split(separator: "\n", omittingEmptySubsequences: false).map(String.init)
    }
    private var truncated: Bool { allLines.count > Self.maxLines }
    private var lines: [String] {
        let a = allLines
        return a.count > Self.maxLines ? Array(a.prefix(Self.maxLines)) : a
    }

    private func color(_ line: String) -> Color {
        if line.hasPrefix("- ") { return StatusPalette.bad }
        if line.hasPrefix("+ ") { return StatusPalette.good }
        return .secondary
    }
}
