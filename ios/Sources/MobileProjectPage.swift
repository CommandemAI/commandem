import Foundation

struct RunReviewTarget: Identifiable, Hashable {
    let project: String
    let branch: String
    var id: String { project + "\u{1f}" + branch }
}

/// What lives under a project page now that the shell has only the shared
/// three tabs: the project's plan (roadmap), its queue, its review items and
/// the diffs of its finished runs. Order is the order on the page.
enum MobileProjectSection: String, CaseIterable, Identifiable {
    case plan, queue, review, diff

    var id: String { rawValue }

    var title: String {
        switch self {
        case .plan: "Plan"
        case .queue: "Queue"
        case .review: "Review"
        case .diff: "Diff"
        }
    }

    var symbol: String {
        switch self {
        case .plan: "map"
        case .queue: "list.bullet.rectangle"
        case .review: "tray.full"
        case .diff: "doc.text.magnifyingglass"
        }
    }
}

/// Narrows the fleet-wide payloads the Mac already returned to one project.
/// This is a filter on server data, not new policy.
enum MobileProjectScope {
    static func runs(_ runs: [WebRun], project: String) -> [WebRun] {
        runs.filter { $0.project == project }
    }

    static func receipts(_ receipts: [Receipt], project: String) -> [Receipt] {
        receipts.filter { $0.project == project }
    }

    /// One diff target per distinct branch among the project's finished runs.
    static func diffTargets(_ receipts: [Receipt], project: String) -> [RunReviewTarget] {
        var seen = Set<String>()
        var targets: [RunReviewTarget] = []
        for receipt in Self.receipts(receipts, project: project) {
            guard let branch = receipt.branch, !branch.isEmpty, seen.insert(branch).inserted else { continue }
            targets.append(RunReviewTarget(project: project, branch: branch))
        }
        return targets
    }

    static func approvals(_ approvals: [RemoteApproval], project: String) -> [RemoteApproval] {
        approvals.filter { $0.project == project }
    }

    static func inbox(_ items: [RemoteInboxItem], project: String) -> [RemoteInboxItem] {
        items.filter { $0.project == project && $0.kind != "approval" }
    }
}
