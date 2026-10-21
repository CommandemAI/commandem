import SwiftUI

// NeedsYouRow unifies three "needs you" sources into ONE urgency-ranked list
// for the Status tab's attention-first home (part 2 of the 2026-10-13 iOS UX
// audit): attention-bucket projects (Go-computed rules.Urgency/
// AttentionReason), pending tool approvals (/api/approvals), and the unified
// review inbox (/api/inbox). The Go core computes ordering and the reason;
// this view renders it, never re-derives it ("shell owns no business
// logic"). A project whose attention reason IS "approvals" is represented by
// its richer approval row instead (Allow/Deny with the tool preview), not
// duplicated as a plain project row.
struct NeedsYouRow: Identifiable {
    enum Source {
        case project(Project)
        case approval(RemoteApproval)
        case inbox(RemoteInboxItem)
    }

    let source: Source
    let urgency: Int

    var id: String {
        switch source {
        case .project(let p): return "project:\(p.name)"
        case .approval(let a): return "approval:\(a.id)"
        case .inbox(let i): return "inbox:\(i.id)"
        }
    }

    var projectName: String {
        switch source {
        case .project(let p): return p.name
        case .approval(let a): return a.project
        case .inbox(let i): return i.project
        }
    }

    /// The one-line "why" -- the project's own suggested action, the tool
    /// about to run, or the inbox item's title.
    var why: String {
        switch source {
        case .project(let p):
            if let suggest = p.suggest, !suggest.isEmpty { return suggest }
            return p.summary
        case .approval(let a):
            return "\(a.tool) wants to run"
        case .inbox(let i):
            return i.title
        }
    }

    var glyph: String {
        switch source {
        case .project(let p): return Self.glyph(forReason: p.attentionReason)
        case .approval: return "hand.raised.fill"
        case .inbox(let i): return Self.glyph(forInboxKind: i.kind)
        }
    }

    static func glyph(forReason reason: String?) -> String {
        switch reason {
        case "approvals": return "hand.raised.fill"
        case "stalled": return "moon.zzz.fill"
        case "monitor-down": return "network.slash"
        case "vuln-critical": return "ant.fill"
        case "links": return "link.badge.plus"
        case "budget-warn": return "dollarsign.circle.fill"
        case "agent-plan": return "doc.text.magnifyingglass"
        case "killed": return "stop.circle.fill"
        case "review": return "arrow.triangle.pull"
        case "error": return "exclamationmark.triangle.fill"
        case "failing-checks": return "xmark.circle.fill"
        case "finished-run": return "checkmark.seal.fill"
        case "workbench": return "shippingbox.fill"
        default: return "exclamationmark.circle.fill"
        }
    }

    static func glyph(forInboxKind kind: String) -> String {
        switch kind {
        case "plan": return "doc.text.magnifyingglass"
        case "blocked": return "questionmark.diamond.fill"
        case "killed": return "stop.circle.fill"
        case "review": return "arrow.triangle.pull"
        case "run": return "checklist"
        // reminder: a due, agent-owned reminder (D6, Mission m-ad137ec2 task
        // t-54617d52). Mirrors the menubar's NotifKind.reminder glyph
        // (NotificationCenterView.swift) for cross-platform consistency.
        case "reminder": return "bell.fill"
        default: return "exclamationmark.circle.fill"
        }
    }

    /// Merge + sort by urgency (highest first; stable by project name within
    /// a tier, mirroring the CLI/desktop attention view's own tie-break).
    static func merged(attention: [Project], approvals: [RemoteApproval], inbox: [RemoteInboxItem]) -> [NeedsYouRow] {
        var rows: [NeedsYouRow] = []
        rows += attention
            .filter { $0.attentionReason != "approvals" }
            .map { NeedsYouRow(source: .project($0), urgency: $0.urgency ?? 0) }
        // Approvals carry no urgency field of their own; the reason-chain
        // doc (rules.Urgency) ranks "approvals" as the single highest tier
        // (100), above every other reason, so every pending approval sorts
        // first regardless of its project's other issues.
        rows += approvals.map { NeedsYouRow(source: .approval($0), urgency: 100) }
        rows += inbox
            .filter { $0.kind != "approval" }
            .map { NeedsYouRow(source: .inbox($0), urgency: $0.urgency) }
        return rows.sorted { lhs, rhs in
            if lhs.urgency != rhs.urgency { return lhs.urgency > rhs.urgency }
            return lhs.projectName < rhs.projectName
        }
    }
}

// NeedsYouRowView renders one merged row with its reason glyph, one-line
// why, and the ONE inline primary action appropriate to its source: Allow/
// Deny for a tool approval, Approve/Deny for an actionable plan, Ack for a
// plain attention project. Everything else (review/killed/finished/blocked
// inbox items, or a plan already delegated to a fleet node) is view-only
// here -- its full detail and actions live in the Inbox tab.
struct NeedsYouRowView: View {
    let row: NeedsYouRow
    let resolving: Bool
    let onAck: () -> Void
    let onApprovalDecision: (String) -> Void   // "allow" | "deny"
    let onPlanDecision: (String) -> Void       // "approve" | "deny"

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(alignment: .top, spacing: 8) {
                Image(systemName: row.glyph)
                    .foregroundStyle(.orange)
                    .frame(width: 20)
                VStack(alignment: .leading, spacing: 2) {
                    Text(row.projectName).font(.subheadline.weight(.semibold))
                    Text(row.why).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                }
                Spacer(minLength: 0)
            }
            primaryAction
        }
        .padding(.vertical, 3)
        .opacity(resolving ? 0.5 : 1)
        .disabled(resolving)
        .accessibilityIdentifier("needsyou.\(row.id)")
    }

    @ViewBuilder
    private var primaryAction: some View {
        switch row.source {
        case .project:
            HStack {
                Spacer()
                Button("Ack", systemImage: "bell.slash", action: onAck)
                    .buttonStyle(.bordered).controlSize(.small)
                    .accessibilityIdentifier("needsyou.\(row.id).ack")
            }
        case .approval:
            HStack(spacing: 10) {
                Spacer()
                Button("Deny", role: .destructive) { onApprovalDecision("deny") }
                    .buttonStyle(.bordered).controlSize(.small)
                    .accessibilityIdentifier("needsyou.\(row.id).deny")
                Button("Allow") { onApprovalDecision("allow") }
                    .buttonStyle(.borderedProminent).controlSize(.small)
                    .accessibilityIdentifier("needsyou.\(row.id).allow")
            }
        case .inbox(let item):
            if item.kind == "plan" && (item.node ?? "").isEmpty {
                HStack(spacing: 10) {
                    Spacer()
                    Button("Deny", role: .destructive) { onPlanDecision("deny") }
                        .buttonStyle(.bordered).controlSize(.small)
                        .accessibilityIdentifier("needsyou.\(row.id).deny")
                    Button("Approve") { onPlanDecision("approve") }
                        .buttonStyle(.borderedProminent).controlSize(.small)
                        .accessibilityIdentifier("needsyou.\(row.id).approve")
                }
            }
        }
    }
}
