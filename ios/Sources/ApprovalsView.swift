import SwiftUI

// A durable phone inbox over the SAME cross-process approval registry used by
// the desktop and CLI. The server remains authoritative: every poll reconciles
// dead owners, and every tap is revalidated before nonce-protected delivery.
struct ApprovalsView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @State private var approvals: [RemoteApproval] = []
    @State private var loading = true
    @State private var error: String?
    @State private var decisionError: String?
    @State private var resolving: Set<String> = []
    @State private var resolvedDemo: Set<String> = []

    private var visibleApprovals: [RemoteApproval] {
        approvals.filter { !resolvedDemo.contains($0.id) }
    }

    var body: some View {
        NavigationStack {
            Group {
                if loading && approvals.isEmpty {
                    ProgressView("Loading approvals…")
                } else if let error, approvals.isEmpty {
                    ContentUnavailableView(
                        "Couldn't load approvals", systemImage: "hand.raised.slash",
                        description: Text(error))
                } else if visibleApprovals.isEmpty {
                    ContentUnavailableView(
                        "No approvals waiting", systemImage: "checkmark.shield",
                        description: Text("Requests from live agents will appear here."))
                } else {
                    List(visibleApprovals) { approval in
                        ApprovalInboxRow(
                            approval: approval,
                            resolving: resolving.contains(approval.id),
                            onDecision: { decision, scope in
                                decide(approval, decision, scope: scope)
                            })
                    }
                    .listStyle(.insetGrouped)
                    .mobileThemedScrollableBackground()
                    .accessibilityIdentifier("approvals.list")
                }
            }
            .navigationTitle("Approvals")
            .safeAreaInset(edge: .top) {
                VStack(spacing: 8) {
                    ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                       onRetry: { Task { await retry() } })
                    if let decisionError {
                        InlineErrorBanner(
                            title: "Approval wasn't sent", message: decisionError,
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
            try? await Task.sleep(for: .seconds(3))
            if Task.isCancelled { return }
            await load()
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        do {
            approvals = try await api.approvals()
            error = nil
        } catch {
            if approvals.isEmpty { self.error = error.localizedDescription }
        }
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
                // A 404/409 is intentionally rendered: another surface may
                // have answered first, and stale decisions never succeed.
                decisionError = error.localizedDescription
                await load()
            }
        }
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
