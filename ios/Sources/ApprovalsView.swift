import SwiftUI
import UIKit

// The phone's unified review surface. Rich tool approvals retain their
// nonce-protected endpoint; every other row comes from the same canonical,
// urgency-ranked inbox as the CLI and desktop app.
struct ApprovalsView: View {
    @EnvironmentObject var api: CommandemAPI
    @EnvironmentObject var reach: ReachabilityModel
    @EnvironmentObject var reviews: MobileReviewModel
    @State private var decisionError: String?
    @State private var decisionReceipt: String?
    @State private var resolving: Set<String> = []
    @State private var resolvedDemo: Set<String> = []
    /// Set when shown from a project page: only that project's items, and no
    /// stack of its own (the page already provides one).
    var project: String? = nil

    private var visibleApprovals: [RemoteApproval] {
        let all = reviews.approvals.filter { !resolvedDemo.contains($0.id) }
        return project.map { MobileProjectScope.approvals(all, project: $0) } ?? all
    }

    // Grouped by project so a run with several pending tool calls reads as
    // one "<project> — N pending" section instead of N separate full-detail
    // cards stacked flat -- the condensing the mobile review tab needed.
    // Groups order by their oldest pending approval (matches the prior
    // flat list's implicit oldest-first order); items within a group stay
    // oldest-first too.
    private var groupedApprovals: [(project: String, items: [RemoteApproval])] {
        let grouped = Dictionary(grouping: visibleApprovals, by: { $0.project })
        return grouped
            .map { project, items in
                (project: project, items: items.sorted { $0.createdAt < $1.createdAt })
            }
            .sorted { ($0.items.first?.createdAt ?? .distantFuture) < ($1.items.first?.createdAt ?? .distantFuture) }
    }

    private var reviewItems: [RemoteInboxItem] {
        let all = reviews.visibleInbox.filter { !resolvedDemo.contains($0.id) }
        return project.map { MobileProjectScope.inbox(all, project: $0) } ?? all
    }

    // UI acceptance uses synthetic presentation only; release and connected
    // profiles never consult this seam or alter the canonical review queue.
    private var recoveryReviewFixture: String? {
        #if DEBUG
        guard api.demo else { return nil }
        return ProcessInfo.processInfo.environment["COMMANDEM_IOS_RECOVERY_REVIEW_STATE"]
        #else
        return nil
        #endif
    }

    var body: some View {
        if project == nil {
            NavigationStack { content }
        } else {
            content
        }
    }

    private var content: some View {
        Group {
            Group {
                if recoveryReviewFixture == "loading" {
                    ProgressView("Loading review queue…")
                } else if recoveryReviewFixture == "failed" {
                    ContentUnavailableView("Couldn't load review queue", systemImage: "tray.and.arrow.down.fill")
                } else if recoveryReviewFixture == "empty" {
                    ContentUnavailableView("Review queue clear", systemImage: "checkmark.shield")
                } else if reviews.loading && reviews.approvals.isEmpty && reviews.inbox.isEmpty {
                    ProgressView("Loading review queue…")
                } else if let error = reviews.errorMessage,
                          reviews.approvals.isEmpty && reviews.inbox.isEmpty {
                    ContentUnavailableView(
                        "Couldn't load review queue", systemImage: "tray.and.arrow.down.fill",
                        description: Text(error))
                } else if visibleApprovals.isEmpty && reviewItems.isEmpty {
                    ContentUnavailableView(
                        "Review queue clear", systemImage: "checkmark.shield",
                        description: Text("Approvals, plans, run outcomes, and pull requests will appear here."))
                } else {
                    List {
                        ForEach(groupedApprovals, id: \.project) { group in
                            Section("\(group.project) (\(group.items.count) pending)") {
                                ForEach(group.items) { approval in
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
            .loadedMarker("projectReview.loaded",
                          when: recoveryReviewFixture != "loading"
                              && !(reviews.loading && reviews.approvals.isEmpty && reviews.inbox.isEmpty))
            .navigationTitle(project.map { "\($0) review" } ?? "Review")
            .safeAreaInset(edge: .top) {
                VStack(spacing: 8) {
                    ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                       onRetry: { Task { await retry() } })
                    if let decisionError {
                        InlineErrorBanner(
                            title: "Decision wasn't sent", message: decisionError,
                            onRetry: { self.decisionError = nil; Task { await load() } })
                    }
                    if let decisionReceipt {
                        Label(decisionReceipt, systemImage: "checkmark.shield")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .background(.ultraThinMaterial)
                            .accessibilityIdentifier("review.decision.receipt")
                    }
                    ReviewSyncStatus(message: reviews.statusMessage,
                                     failed: reviews.errorMessage != nil,
                                     loading: reviews.loading)
                }
            }
            .refreshable { await load() }
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    private func load() async {
        await reviews.refresh(api)
    }

    private func decide(_ approval: RemoteApproval, _ decision: String, scope: String = "") {
        guard !resolving.contains(approval.id) else { return }
        decisionError = nil
        decisionReceipt = nil
        resolving.insert(approval.id)
        Task {
            defer { resolving.remove(approval.id) }
            // A remembered scope passes the owner check first; when that
            // check fails nothing is sent and the approval stays pending.
            let gate = await MobileApprovalScopeGate.resolve(
                decision: decision, scope: scope, unlock: MobileOwnerUnlock.shared)
            guard case .send(let scope) = gate else {
                decisionError = MobileApprovalScopeGate.blockedNotice
                return
            }
            do {
                let accepted = try await api.approvalDecision(
                    id: approval.id, decision: decision, scope: scope, runID: approval.runID)
                if api.demo { resolvedDemo.insert(approval.id) }
                else { reviews.removeApproval(id: approval.id) }
                decisionReceipt = accepted == "deny"
                    ? "Denied from this phone."
                    : "Allowed from this phone."
                decisionError = nil
                MobileHaptics.notify(accepted == "deny" ? .warning : .success)
            } catch {
                decisionError = MobileReadFailure.reason(for: error)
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
                else { reviews.removeInboxItem(id: item.id) }
                decisionError = nil
                MobileHaptics.notify(decision == "deny" ? .warning : .success)
            } catch {
                decisionError = MobileReadFailure.reason(for: error)
                await load()
            }
        }
    }
}

private struct ReviewSyncStatus: View {
    let message: String
    let failed: Bool
    let loading: Bool

    var body: some View {
        HStack(spacing: 7) {
            if loading {
                ProgressView().controlSize(.small)
            } else {
                Image(systemName: failed ? "exclamationmark.arrow.triangle.2.circlepath" : "checkmark.circle")
                    .foregroundStyle(failed ? .orange : .secondary)
            }
            Text(message)
                .font(.caption)
                .foregroundStyle(failed ? .primary : .secondary)
                .lineLimit(2)
            Spacer(minLength: 0)
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .background(.ultraThinMaterial)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("review.sync.status")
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

    // A short, meaningful one-line summary shown collapsed, instead of the
    // raw command/diff by default -- the project name already lives in the
    // section header, so this is tool + the first line of the preview. The
    // full first line is kept (no manual character truncation, which could
    // cut mid-word or mid-codepoint) and clipped with a native lineLimit +
    // ellipsis instead, so it reflows correctly at every Dynamic Type size.
    private var summaryLine: String {
        approval.preview.split(separator: "\n").first.map(String.init) ?? approval.preview
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(approval.tool)
                    .font(.system(.callout, design: .monospaced).weight(.semibold))
                Spacer()
            }
            DisclosureGroup {
                VStack(alignment: .leading, spacing: 8) {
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
                }
                .padding(.top, 6)
            } label: {
                Text(summaryLine).lineLimit(1)
            }
            .font(.system(.callout, design: .monospaced))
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
                Button(role: .destructive) { onDecision("deny", "") } label: {
                    Text("Deny")
                        .frame(maxWidth: .infinity)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.bordered)
                .accessibilityIdentifier("approval.\(approval.id).deny")
                Button {
                    onDecision("allow", approval.kind == "cap" ? "" : duration.rawValue)
                } label: {
                    Text(approval.kind == "cap" ? "Touch ID on Mac…" : "Allow")
                        .frame(maxWidth: .infinity)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.borderedProminent)
                .accessibilityIdentifier("approval.\(approval.id).allow")
            }
            .disabled(resolving)
        }
        .padding(.vertical, 6)
        .overlay { if resolving { ProgressView() } }
        .accessibilityIdentifier("approval.\(approval.id)")
    }
}
