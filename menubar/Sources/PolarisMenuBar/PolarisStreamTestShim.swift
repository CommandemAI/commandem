import Foundation

// PolarisStreamTestShim re-implements the same per-project reason
// resolution that PolarisStream.attentionReason runs over the LIVE
// snapshot. The production version reads `model.projects`; for
// tests we want to pass a synthetic snapshot directly, so this
// shim takes the projects in as an argument.
//
// Identical decision tree to the live one. Any divergence here is
// a bug that this comment exists to surface.
enum PolarisStreamTestShim {
    static func attentionReason(projects: [PolarisProject],
                                project: String) -> String {
        guard let p = projects.first(where: { $0.name == project }) else {
            return "needs attention"
        }
        if let n = p.gh?.awaitingMyReview, n > 0 {
            return n == 1 ? "has a PR awaiting your review"
                          : "has \(n) PRs awaiting your review"
        }
        if let phase = p.agent?.phase {
            switch phase {
            case "planned": return "agent plan ready for review"
            case "awaiting_approval": return "agent awaiting approval"
            case "failed": return "agent run failed"
            default: break
            }
        }
        if p.runningPID == nil,
           let lc = p.lastCompletion, !lc.isEmpty {
            return "finished (\(lc))"
        }
        if let ok = p.checkOK, !ok {
            return "check failing"
        }
        if let err = p.error, !err.isEmpty {
            return "error: \(err)"
        }
        return "needs attention"
    }
}
