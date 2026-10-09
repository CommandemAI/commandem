import Foundation

/// Lets code OUTSIDE a composer's own view hierarchy force a synchronous
/// flush of its live native editor into the draft binding -- the same
/// guarantee `send()` already relies on (ComposerField.Coordinator.flush),
/// now reachable by the cross-pane tab-move handler (Mission 667's design
/// doc: "snapshot the actual namespace-scoped native editor, not only the
/// possibly stale SwiftUI draft... cancel both debounce layers"). Typing
/// debounces 450ms before reaching the SwiftUI binding; a move started
/// inside that window must not drop the keystrokes.
///
/// Registration tokens (design doc, verbatim): "use registration tokens so a
/// late old-host disappearance cannot unregister a new host or overwrite its
/// text." A composer is torn down and a new one for the SAME namespace can
/// mount before the old one's dismantle runs (SwiftUI does not guarantee
/// ordering). Keep every live token, not just the latest registration: two
/// windows may have DIFFERENT uncommitted native drafts for the same namespace.
/// Choosing either one would silently overwrite the shared committed draft.
/// Refuse transfer while that handoff is ambiguous; teardown removes only its
/// own token, so it cannot evict a different host.
@MainActor
enum ComposerFlushRegistry {
    private static var entries: [String: [UUID: () -> Void]] = [:]

    @discardableResult
    static func register(namespace: String, flush: @escaping () -> Void) -> UUID {
        let token = UUID()
        entries[namespace, default: [:]][token] = flush
        return token
    }

    static func unregister(namespace: String, token: UUID) {
        entries[namespace]?.removeValue(forKey: token)
        if entries[namespace]?.isEmpty == true { entries.removeValue(forKey: namespace) }
    }

    /// False means multiple mounted editors: no flush has occurred and the
    /// caller must refuse BEFORE changing tab placement. A sole editor flushes
    /// synchronously; no editor is a successful no-op. That chat already has its
    /// last COMMITTED draft (debounced-and-pushed or flushed on a prior
    /// send), which is exactly what the design doc treats as sufficient for
    /// a non-selected tab.
    @discardableResult
    static func flushIfMounted(_ namespace: String) -> Bool {
        guard let mounted = entries[namespace] else { return true }
        guard mounted.count == 1 else { return false }
        mounted.values.first?()
        return true
    }

#if DEBUG
    static func resetForTesting() { entries = [:] }
    static func isRegistered(_ namespace: String) -> Bool { entries[namespace] != nil }
#endif
}
