import SwiftUI

// The phone's unified review surface. Rich tool approvals retain their
// nonce-protected endpoint; every other row comes from the same canonical,
// urgency-ranked inbox as the CLI and desktop app.
struct ApprovalsView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @State private var approvals: [RemoteApproval] = []
    @State private var inbox: [RemoteInboxItem] = []
    @State private var loading = true
    @State private var error: String?
    @State private var decisionError: String?
    @State private var resolving: Set<String> = []
    @State private var resolvedDemo: Set<String> = []

    private var visibleApprovals: [RemoteApproval] {
        approvals.filter { !resolvedDemo.contains($0.id) }
    }

    private var reviewItems: [RemoteInboxItem] {
        inbox.filter { $0.kind != "approval" && !resolvedDemo.contains($0.id) }
    }

    var body: some View {
        NavigationStack {
            Group {
                if loading && approvals.isEmpty && inbox.isEmpty {
                    ProgressView("Loading review queue…")
                } else if let error, approvals.isEmpty && inbox.isEmpty {
                    ContentUnavailableView(
                        "Couldn't load review queue", systemImage: "tray.and.arrow.down.fill",
                        description: Text(error))
                } else if visibleApprovals.isEmpty && reviewItems.isEmpty {
                    ContentUnavailableView(
                        "Review queue clear", systemImage: "checkmark.shield",
                        description: Text("Approvals, plans, run outcomes, and pull requests will appear here."))
                } else {
                    List {
                        if !visibleApprovals.isEmpty {
                            Section("Tool approvals") {
                                ForEach(visibleApprovals) { approval in
                                    ApprovalInboxRow(
                                        approval: approval,
                                        resolving: resolving.contains(approval.id),
                                        onDecision: { decision, scope in
                                            decide(approval, decision, scope: scope)
                                        })
                                }
                            }
                        }
                        if !reviewItems.isEmpty {
                            Section("Plans and results") {
                                ForEach(reviewItems) { item in
                                    ReviewInboxRow(
                                        item: item,
                                        resolving: resolving.contains(item.id),
                                        onDecision: { decision in decide(item, decision) })
                                }
                            }
                        }
                    }
                    .listStyle(.insetGrouped)
                    .mobileThemedScrollableBackground()
                    .accessibilityIdentifier("review.list")
                }
            }
            .navigationTitle("Review")
            .safeAreaInset(edge: .top) {
                VStack(spacing: 8) {
                    ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                       onRetry: { Task { await retry() } })
                    if let decisionError {
                        InlineErrorBanner(
                            title: "Decision wasn't sent", message: decisionError,
                            onRetry: { self.decisionError = nil; Task { await load() } })
                    }
                }
            }
            .refreshable { await load() }
            .task { await pollLoop() }
        }
    }

    private func pollLoop() async {
        await load()
        while !Task.isCancelled {
            try? await Task.sleep(for: .seconds(10))
            if Task.isCancelled { return }
            await load()
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        var failures: [String] = []
        do {
            approvals = try await api.approvals()
        } catch {
            failures.append(error.localizedDescription)
        }
        do {
            inbox = try await api.inbox()
        } catch {
            failures.append(error.localizedDescription)
        }
        error = failures.isEmpty ? nil : failures.joined(separator: " ")
        loading = false
    }

    private func decide(_ approval: RemoteApproval, _ decision: String, scope: String = "") {
        guard !resolving.contains(approval.id) else { return }
        decisionError = nil
        resolving.insert(approval.id)
        Task {
            defer { resolving.remove(approval.id) }
            do {
                try await api.approvalDecision(id: approval.id, decision: decision, scope: scope)
                if api.demo { resolvedDemo.insert(approval.id) }
                else { approvals.removeAll { $0.id == approval.id } }
                decisionError = nil
            } catch {
                decisionError = error.localizedDescription
                await load()
            }
        }
    }

    private func decide(_ item: RemoteInboxItem, _ decision: String) {
        guard item.kind == "plan", !resolving.contains(item.id) else { return }
        decisionError = nil
        resolving.insert(item.id)
        Task {
            defer { resolving.remove(item.id) }
            do {
                try await api.inboxDecision(ref: item.ref, decision: decision)
                if api.demo { resolvedDemo.insert(item.id) }
                else { inbox.removeAll { $0.id == item.id } }
                decisionError = nil
            } catch {
                decisionError = error.localizedDescription
                await load()
            }
        }
    }
}

private struct ReviewInboxRow: View {
    let item: RemoteInboxItem
    let resolving: Bool
    let onDecision: (String) -> Void

    private var kindLabel: String {
        switch item.kind {
        case "plan": return "Plan"
        case "blocked": return "Blocked"
        case "killed": return "Stopped"
        case "review": return "Pull request"
        case "run": return "Run"
        default: return item.kind.capitalized
        }
    }

    private var icon: String {
        switch item.kind {
        case "plan": return "doc.text.magnifyingglass"
        case "blocked": return "questionmark.diamond"
        case "killed": return "stop.circle"
        case "review": return "arrow.triangle.pull"
        default: return "checklist"
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 9) {
            HStack {
                Label(kindLabel, systemImage: icon)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(.secondary)
                Spacer()
                Text(item.node.map { "\($0):\(item.project)" } ?? item.project)
                    .font(.caption.monospaced())
                    .foregroundStyle(.secondary)
            }
            Text(item.title).font(.headline)
            if let detail = item.detail, !detail.isEmpty {
                Text(detail).font(.callout).foregroundStyle(.secondary)
                    .textSelection(.enabled)
            }
            if let riskWhy = item.riskWhy, !riskWhy.isEmpty {
                Label(riskWhy, systemImage: "exclamationmark.triangle")
                    .font(.caption).foregroundStyle(.orange)
            }
            if item.kind == "plan" && (item.node ?? "").isEmpty {
                HStack(spacing: 12) {
                    Button("Deny", role: .destructive) { onDecision("deny") }
                        .buttonStyle(.bordered).frame(maxWidth: .infinity)
                    Button("Approve") { onDecision("approve") }
                        .buttonStyle(.borderedProminent).frame(maxWidth: .infinity)
                }
                .disabled(resolving)
            } else if item.kind == "plan", let node = item.node, !node.isEmpty {
                Label("Approve this plan from the \(node) Outpost.", systemImage: "network")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if item.kind == "review", let rawURL = item.url, let url = URL(string: rawURL) {
                Link("Open pull request", destination: url)
                    .buttonStyle(.bordered)
            }
        }
        .padding(.vertical, 6)
        .overlay { if resolving { ProgressView() } }
        .accessibilityIdentifier("review.\(item.id)")
    }
}

private struct ApprovalInboxRow: View {
    let approval: RemoteApproval
    let resolving: Bool
    let onDecision: (String, String) -> Void
    @State private var duration = ApprovalDuration.once

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(approval.project).font(.headline)
                Spacer()
                Text(approval.tool)
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(.secondary)
            }
            Text(approval.preview)
                .font(.system(.callout, design: .monospaced))
                .textSelection(.enabled)
            if let diff = approval.diff, !diff.isEmpty {
                Text(diff)
                    .font(.system(.caption, design: .monospaced))
                    .foregroundStyle(.secondary)
                    .lineLimit(8)
                    .textSelection(.enabled)
            }
            if approval.pattern?.isEmpty == false {
                HStack {
                    Text("Allow for").foregroundStyle(.secondary)
                    Spacer()
                    Picker("Permission duration", selection: $duration) {
                        ForEach(ApprovalDuration.allCases) { duration in
                            Text(duration.label).tag(duration)
                        }
                    }
                    .labelsHidden().pickerStyle(.menu).fixedSize()
                }
            }
            if approval.kind == "cap" {
                Label("A fingerprint on the paired Mac is still required.",
                      systemImage: "touchid")
                    .font(.caption)
                    .foregroundStyle(.secondary)
            }
            HStack(spacing: 12) {
                Button("Deny", role: .destructive) { onDecision("deny", "") }
                    .buttonStyle(.bordered)
                    .frame(maxWidth: .infinity)
                Button(approval.kind == "cap" ? "Touch ID on Mac…" : "Allow") {
                    onDecision("allow", approval.kind == "cap" ? "" : duration.rawValue)
                }
                    .buttonStyle(.borderedProminent)
                    .frame(maxWidth: .infinity)
            }
            .disabled(resolving)
        }
        .padding(.vertical, 6)
        .overlay { if resolving { ProgressView() } }
        .accessibilityIdentifier("approval.\(approval.id)")
    }
}
