import Foundation
import Observation

/// Generation guard for overlapping loads (the 20s poll, the refresh button and
/// an action's follow-up refresh can all be in flight): only the newest
/// generation may publish its result, so a slow old answer never overwrites a
/// newer one.
final class LoadCounter {
    private(set) var current = 0
    func next() -> Int { current += 1; return current }
    func isCurrent(_ generation: Int) -> Bool { generation == current }
}

/// Peer-review work that must survive the pane being closed (the sidebar closes
/// a work pane when a project is selected): a typed comment and a PAID AI
/// review result. They live here, keyed by PR id, instead of in a row's @State,
/// which is destroyed with the pane. An in-flight AI review also keeps running
/// and lands here, not in a dead view.
@MainActor @Observable
final class ReviewsSession {
    static let shared = ReviewsSession()

    struct AIResult: Equatable {
        let findings: [String]
        let at: Date
    }

    private(set) var results: [String: AIResult] = [:]
    private(set) var loadingIDs: Set<String> = []
    /// Written through by rows; rows read it only at creation, so keystrokes
    /// never invalidate another row's body.
    @ObservationIgnored var comments: [String: String] = [:]

    /// True while a comment is typed or a paid AI review is running: the
    /// condition a close guard should protect.
    var hasUnsavedWork: Bool {
        !loadingIDs.isEmpty || comments.values.contains { !$0.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty }
    }

    func comment(for id: String) -> String { comments[id] ?? "" }

    func setComment(_ text: String, for id: String) {
        if text.isEmpty { comments[id] = nil } else { comments[id] = text }
    }

    /// Starts one AI review for `id` unless one is already running. The work
    /// is not tied to any view's lifetime.
    func startAIReview(id: String, run: @escaping () async -> [String]) {
        guard !loadingIDs.contains(id) else { return }
        loadingIDs.insert(id)
        Task { [weak self] in
            let findings = await run()
            guard let self else { return }
            self.results[id] = AIResult(findings: findings, at: Date())
            self.loadingIDs.remove(id)
        }
    }

    /// After a SUCCESSFUL load: a comment for a PR that left the list (merged or
    /// closed) is dropped, since there is nothing to post it on. A PAID result is
    /// kept for `resultRetention` even when its PR is absent, because the CLI's
    /// per-project fan-out can return a short list, and discarding paid work on
    /// a short list would be the worse error. A running review is never discarded.
    static let resultRetention: TimeInterval = 24 * 3600

    func prune(keeping ids: [String], now: Date = Date()) {
        let keep = Set(ids)
        for id in results.keys where !keep.contains(id) {
            if let r = results[id], now.timeIntervalSince(r.at) > Self.resultRetention { results[id] = nil }
        }
        for id in comments.keys where !keep.contains(id) { comments[id] = nil }
    }
}
