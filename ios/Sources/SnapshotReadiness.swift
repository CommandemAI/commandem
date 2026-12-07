import Foundation

/// Readiness signal for the snapshot harness (task t-54e8f456, Mission
/// m-10ee9e67). Each route attaches a zero-size marker with an accessibility
/// identifier (needsYou.loaded, bridge.loaded, ...) once its content has
/// loaded, and the marker records itself here when it appears. The harness
/// waits on that signal instead of a fixed 2.5 s sleep, logs the elapsed time
/// to ready per screen, and fails if the signal never appears.
///
/// Foundation only, so the logic is covered by `make ios-test` on the Mac.
/// The SwiftUI marker lives in SnapshotReadinessView.swift.
enum SnapshotReadiness {
    /// Snapshot screen name to its readiness identifier.
    static let identifiers: [String: String] = [
        "needs_you": "needsYou.loaded",
        "chats": "chats.loaded",
        "fleet": "fleet.loaded",
        "bridge": "bridge.loaded",
        "bots": "bots.loaded",
        "project": "project.loaded",
        "project_plan": "projectPlan.loaded",
        "project_queue": "projectQueue.loaded",
        "project_review": "projectReview.loaded",
        "project_diff": "projectDiff.loaded",
    ]

    static func identifier(for screen: String) -> String? { identifiers[screen] }

    /// Thread-safe record of which readiness markers have appeared.
    final class Registry: @unchecked Sendable {
        private let lock = NSLock()
        private var seen: Set<String> = []

        func mark(_ id: String) { lock.lock(); seen.insert(id); lock.unlock() }
        func isReady(_ id: String) -> Bool { lock.lock(); defer { lock.unlock() }; return seen.contains(id) }
        func reset() { lock.lock(); seen.removeAll(); lock.unlock() }
    }

    static let shared = Registry()

    enum Outcome: Equatable {
        case ready(elapsed: TimeInterval)
        case timedOut(elapsed: TimeInterval)

        var elapsed: TimeInterval {
            switch self { case .ready(let e), .timedOut(let e): return e }
        }
        var isReady: Bool { if case .ready = self { return true } else { return false } }
    }

    /// Polls until `id` is marked or `timeout` passes. `pump` runs the run loop
    /// for one interval; `now` is injectable so tests never sleep.
    static func wait(for id: String, in registry: Registry = shared, timeout: TimeInterval,
                     interval: TimeInterval = 0.05, now: () -> Date = Date.init,
                     pump: (TimeInterval) -> Void) -> Outcome {
        let start = now()
        while true {
            if registry.isReady(id) { return .ready(elapsed: now().timeIntervalSince(start)) }
            let elapsed = now().timeIntervalSince(start)
            if elapsed >= timeout { return .timedOut(elapsed: elapsed) }
            pump(interval)
        }
    }
}
