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
/// ordering); unregister checks the token so a late, stale teardown can never
/// evict a newer registration.
@MainActor
enum ComposerFlushRegistry {
    private struct Entry {
        let token: UUID
        let flush: () -> Void
    }
    private static var entries: [String: Entry] = [:]

    @discardableResult
    static func register(namespace: String, flush: @escaping () -> Void) -> UUID {
        let token = UUID()
        entries[namespace] = Entry(token: token, flush: flush)
        return token
    }

    static func unregister(namespace: String, token: UUID) {
        guard entries[namespace]?.token == token else { return }
        entries.removeValue(forKey: namespace)
    }

    /// Flushes `namespace`'s live editor if one is currently mounted; a
    /// no-op otherwise. A chat without a mounted composer already has its
    /// last COMMITTED draft (debounced-and-pushed or flushed on a prior
    /// send), which is exactly what the design doc treats as sufficient for
    /// a non-selected tab.
    static func flushIfMounted(_ namespace: String) {
        entries[namespace]?.flush()
    }

#if DEBUG
    static func resetForTesting() { entries = [:] }
    static func isRegistered(_ namespace: String) -> Bool { entries[namespace] != nil }
#endif
}
