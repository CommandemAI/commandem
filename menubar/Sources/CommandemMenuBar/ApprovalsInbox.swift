import SwiftUI

// ApprovalsInboxView is the cross-project "needs you" queue: pending
// tool approvals raised by ANY live chat, answerable from one place
// (not just the chat pane that raised them). It is a pure stream
// consumer + dispatcher — model.pendingApprovals is fed by the stream's
// `approvals` event, and Allow/Deny shell out to `commandem approve-tool`,
// which routes the decision to the owning proxy.
struct ApprovalsInboxView: View {
    let model: CommandemModel
    // embedded: true when hosted as NeedsYouView's Approvals tab (owner
    // decision 2026-10-28, Option C -- see this workbench's
    // docs/design-needs-you-view.md). Embedded mode drops this view's OWN
    // title header + "Done" button + fixed frame -- NeedsYouView already
    // supplies one shared header/close and sizes the pane -- but keeps the
    // Allow all/Deny all action row and every row's rich ApprovalCard +
    // keyboard flow untouched. Default false preserves the standalone
    // behavior for Snapshot.swift's existing isolated case.
    var embedded: Bool = false
    @Environment(\.dismiss) private var dismiss
    @ObservedObject private var expired = ExpiredApprovalLedger.shared

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if embedded {
                if !model.pendingApprovals.isEmpty {
                    embeddedActionBar
                    Divider()
                }
            } else {
                header
                Divider()
            }

            if model.pendingApprovals.isEmpty && expired.items.isEmpty {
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
                        ForEach(expired.items) { row in
                            ExpiredApprovalRow(row: row) {
                                ChatTabRouting.open(project: row.project, preferenceKey: row.preferenceKey, model: model)
                            } dismiss: { expired.dismiss(row.id) }
                        }
                    }
                    .padding()
                }
            }
        }
        .frame(width: embedded ? nil : 480, height: embedded ? nil : 380)
        .frame(maxWidth: embedded ? .infinity : nil, maxHeight: embedded ? .infinity : nil)
    }

    private var header: some View {
        HStack {
            Label("Approval inbox", systemImage: "hand.raised")
                .font(.headline)
            Spacer()
            if !model.pendingApprovals.isEmpty {
                Button("Deny all") { decideAll(allow: false) }
            }
            if model.pendingApprovals.contains(where: { $0.kind != "cap" }) {
                Button("Allow all") { decideAll(allow: true) }
            }
            Button("Done") { dismiss() }
                .keyboardShortcut(.defaultAction)
        }
        .padding()
    }

    private var embeddedActionBar: some View {
        HStack {
            Spacer()
            Button("Deny all") { decideAll(allow: false) }
            if model.pendingApprovals.contains(where: { $0.kind != "cap" }) {
                Button("Allow all") { decideAll(allow: true) }
            }
        }
        .padding(.horizontal).padding(.vertical, Space.sm)
    }

    // decideAll answers every pending approval at once. Optimistic clear;
    // the next `approvals` stream event reconciles the authoritative list.
    private func decideAll(allow: Bool) {
        let items = allow ? model.pendingApprovals.filter { $0.kind != "cap" }
                          : model.pendingApprovals
        for a in items {
            CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: a.id, allow: allow,
                                          source: "approval_inbox")
        }
        model.pendingApprovals.removeAll()
        model.flash("\(allow ? "Allowed" : "Denied") \(items.count)")
    }
}

/// A read-only row for a request that waited, expired and never ran. It offers
/// no Allow: the request is dead, so answering it could not run anything.
struct ExpiredApprovalRow: View {
    let row: ExpiredApproval
    var open: () -> Void = {}
    var dismiss: () -> Void = {}

    var body: some View {
        HStack(spacing: 8) {
            Image(systemName: "clock.badge.xmark")
                .foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 2) {
                Text(row.project)
                    .font(.system(.caption, design: .rounded))
                    .foregroundStyle(.secondary)
                Text(row.summary).font(.body).lineLimit(3)
            }
            Spacer()
            Button("Open chat", action: open).buttonStyle(.link)
            Button { dismiss() } label: { Image(systemName: "xmark") }
                .buttonStyle(.plain).foregroundStyle(.secondary)
                .accessibilityLabel("Dismiss")
        }
        .padding(10)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(Color.secondary.opacity(0.08))
        .overlay(RoundedRectangle(cornerRadius: Radius.md).stroke(Color.secondary.opacity(0.3)))
        .accessibilityIdentifier("approval.expired.\(row.id)")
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
                if item.kind == "cap" {
                    Text("Touch ID required")
                        .font(.caption2.weight(.semibold))
                        .foregroundStyle(StatusPalette.bad)
                }
                Spacer()
            }
            ApprovalWhyDisclosure(source: item.approvalSource, reason: item.approvalReason)
            if !item.preview.isEmpty {
                Text(item.preview)
                    .font(.system(.caption, design: .monospaced))
                    .lineLimit(2)
                    .truncationMode(.middle)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
            if let diff = item.diff, !diff.isEmpty {
                // DiffPreview owns its FIXED-height box now -- an outer
                // .frame(maxHeight:) here would recreate the content-probe
                // wedge (see the DiffPreview doc comment).
                DiffPreview(diff: diff)
            }
            HStack {
                Spacer()
                // Standing always-allow (no dead ends): the same scoped grant
                // the chat card offers, now in the inbox too (owner: "i also
                // want the approval all option in the inbox"). Shown whenever a
                // pattern is known -- floor included; a floor grant is disclosed
                // by the Go gate as a guardrail lift.
                if let pat = item.pattern, !pat.isEmpty {
                    Menu {
                        Button("This session") { always("session", pat) }
                        Button("This project") { always("project", pat) }
                        Button("All projects") { always("global", pat) }
                    } label: {
                        Text("Always allow")
                    }
                    .menuStyle(.borderlessButton)
                    .fixedSize()
                }
                Button("Open chat") {
                    ChatTabRouting.open(project: item.project, preferenceKey: item.preference_key, model: model)
                }
                .buttonStyle(.link)
                .accessibilityIdentifier("approval.openChat.\(item.id)")
                Button("Deny", role: .destructive) { decide(allow: false) }
                    .keyboardShortcut(.cancelAction)
                    .tint(StatusPalette.bad)
                Button(item.kind == "cap" ? "Touch ID…" : "Allow") { decide(allow: true) }
                    .buttonStyle(.borderedProminent)
            }
        }
        .padding(10)
        // Fill the pane width so a long, unbreakable preview token truncates
        // WITHIN the card instead of widening it past the pane.
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(StatusPalette.warn.opacity(0.08))
        .overlay(
            RoundedRectangle(cornerRadius: Radius.md)
                .stroke(StatusPalette.warn.opacity(0.4))
        )
    }

    private func decide(allow: Bool) {
        CommandemDispatch.approveTool(commandemPath: model.commandemPath, id: item.id, allow: allow,
                                      source: "approval_inbox")
        // Optimistic removal so the card vanishes immediately; the next
        // stream `approvals` event reconciles the authoritative list.
        model.pendingApprovals.removeAll { $0.id == item.id }
        let action = allow && item.kind == "cap" ? "Requested Touch ID for" :
            (allow ? "Allowed" : "Denied")
        model.flash("\(action) \(item.tool) in \(item.project)")
    }

    // A successful CLI request can acknowledge delivery only. Keep the row
    // until the authoritative approvals stream reconciles its actual outcome.
    private func always(_ scope: String, _ pattern: String) {
        let where_ = scope == "session" ? "this session" : (scope == "project" ? item.project : "all projects")
        model.flash("Requested approval for \(item.tool) (\(where_))")
        Task {
            let result = await CommandemExec.capture(commandemPath: model.commandemPath,
                CommandemDispatch.approveToolAlwaysArgs(id: item.id, scope: scope,
                    pattern: pattern, source: "approval_inbox"))
            if result.ok {
                model.flash("Approval request accepted")
            } else {
                let reason = result.combined.isEmpty ? "commandem exited \(result.exitCode)" : result.combined
                model.flash("Approval request failed: \(reason)")
            }
        }
    }
}

/// Approval reasons and source labels come only from the proxy's dedicated fields.
struct ApprovalWhyDisclosure: View {
    let source: String?
    let reason: String?

    var body: some View {
        let sourceLabel = Self.sourceLabel(source)
        let reasonText = reason?.trimmingCharacters(in: .whitespacesAndNewlines)
        if sourceLabel != nil || reasonText?.isEmpty == false {
            DisclosureGroup("Why am I seeing this?") {
                VStack(alignment: .leading, spacing: 4) {
                    if let sourceLabel {
                        Text(verbatim: sourceLabel)
                    }
                    if let reasonText, !reasonText.isEmpty {
                        Text(verbatim: reasonText)
                    }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .font(.caption)
            .foregroundStyle(.secondary)
        }
    }

    static func sourceLabel(_ source: String?) -> String? {
        switch source {
        case "gate": return "Commandem gate"
        case "engine": return "Agent permission request"
        case "override": return "Approval override"
        case "cross_worktree": return "Cross-worktree request"
        default: return nil
        }
    }
}

// DiffPreview renders a bounded "-/+" edit preview with red/green lines,
// so an approval shows WHAT changes, not just a path. Shared by the inbox
// card and the in-chat permission card.
//
// THE 2026-08-10 23:40 FIELD WEDGE lived here (hang_2026-08-10T23-40-51Z,
// 5.5s HANG pane=detail:Diff, then a macOS .hang report + a relaunch): the
// call sites wrapped this view in `.frame(maxHeight:)`, and the in-chat
// permission card sits in the transcript's LazyVStack -- so every transcript
// estimate pass ideal-probed the nested ScrollView, defeating the inner
// LazyVStack (up to 400 rows re-measured per proposal), while the computed
// `lines`/`allLines` vars re-split the whole diff on EVERY body eval. Three
// fixes, pinned by DiffPreviewContractTests + NestedScrollGuardTests:
// - parse ONCE into @State via DiffText.displayLines (byte-bounded split +
//   the 500-char per-line render cap for free);
// - the preview budget drops to DiffText.embeddedLineCap (this is a ~130pt
//   PREVIEW box, not a review pane);
// - the view owns a FIXED-height box (`.frame(height:)`, sized from the
//   parsed line count) so no ancestor can ever content-probe the scroller.
struct DiffPreview: View {
    let diff: String
    // The viewport ceiling; the box shrinks to fit short diffs.
    var maxBoxHeight: CGFloat = 130

    static let maxLines = DiffText.embeddedLineCap
    // Estimated per-row height (subheadline monospaced) for the box sizing.
    // An estimate is fine: the inner scroller absorbs any misfit; what
    // matters is that the height answer never requires measuring content.
    static let estRowHeight: CGFloat = 16
    static let boxChrome: CGFloat = 12   // the 6pt padding, both ends

    // Pure, unit-pinned: the fixed box height for a parsed preview.
    static func boxHeight(rows: Int, ceiling: CGFloat) -> CGFloat {
        min(ceiling, CGFloat(max(rows, 1)) * estRowHeight + boxChrome)
    }

    @State private var lines: [String] = []
    @State private var total = 0

    private var truncated: Bool { total > lines.count }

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
                    Text("… diff truncated (\(total) lines). Review the full change before approving.")
                        .font(.caption2).foregroundStyle(.secondary).padding(.top, 4)
                }
            }
            .padding(6)
        }
        .frame(maxWidth: .infinity)
        .frame(height: Self.boxHeight(rows: lines.count + (truncated ? 1 : 0),
                                      ceiling: maxBoxHeight))
        .themedSurface(.inset, fallback: Color.secondary.opacity(0.06))
        .clipShape(RoundedRectangle(cornerRadius: Radius.sm))
        .task(id: diff) {
            let d = DiffText.displayLines(diff, cap: Self.maxLines)
            lines = d.lines
            total = d.total
        }
    }

    private func color(_ line: String) -> Color {
        if line.hasPrefix("- ") { return StatusPalette.bad }
        if line.hasPrefix("+ ") { return StatusPalette.good }
        return .secondary
    }
}
