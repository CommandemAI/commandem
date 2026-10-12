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
/// Only opt-in editors with byte-identical live snapshots can coordinate a
/// flush. Refuse every other mirrored handoff; teardown removes only its own
/// token, so it cannot evict a different host.
@MainActor
enum ComposerFlushRegistry {
    private struct Entry {
        let canFlush: () -> Bool
        let snapshot: (() -> String?)?
        let flush: () -> Void
    }
    private static var entries: [String: [UUID: Entry]] = [:]
    private static var coordinating: Set<String> = []

    @discardableResult
    static func register(namespace: String, snapshot: (() -> String?)? = nil,
                         canFlush: @escaping () -> Bool = { true },
                         flush: @escaping () -> Void) -> UUID {
        let token = UUID()
        entries[namespace, default: [:]][token] = Entry(canFlush: canFlush, snapshot: snapshot, flush: flush)
        return token
    }

    static func unregister(namespace: String, token: UUID) {
        entries[namespace]?.removeValue(forKey: token)
        if entries[namespace]?.isEmpty == true { entries.removeValue(forKey: namespace) }
    }

    /// Multiple editors qualify only with readable, byte-identical native
    /// snapshots. Preflight mismatch never flushes; every qualifying editor
    /// flushes synchronously to cancel BOTH of its debounce layers. Recheck
    /// registration and live text around each callback: a callback that changes
    /// another editor or replaces a host must refuse BEFORE tab placement,
    /// even if earlier callbacks already flushed the initially matching text.
    /// A sole editor flushes synchronously; no editor is a successful no-op.
    /// That chat already has its last COMMITTED draft (debounced-and-pushed or
    /// flushed on a prior send), which is exactly what the design doc treats as sufficient for
    /// a non-selected tab.
    /// Flushes the composer of `pane`'s currently selected chat tab, before a
    /// caller changes that pane's selection (a new tab, a file tab, the
    /// Cmd+Shift+[ / ] cycle). A selected FILE tab has no composer. Shared so
    /// every selection-changing path gets the e7006372 draft-loss guard, not
    /// just the strip's own clicks.
    @discardableResult
    static func flushSelectedChatTab(inPane pane: String) -> Bool {
        let tabs = ChatTabStore.state(for: pane)
        guard tabs.fileTab(tabs.selected) == nil else { return true }
        return flushIfMounted(ChatTabStore.resolvedNamespace(forLocalID: tabs.selected, inPane: pane))
    }

    @discardableResult
    static func flushIfMounted(_ namespace: String) -> Bool {
        #if DEBUG
        // Test-only discriminating control (Mission 667 task "certify ...
        // with discriminating controls"): simulates the exact historical bug
        // class the design doc names -- a move that proceeds WITHOUT running
        // the native-editor flush, so the destination reads a draft up to
        // 450/400ms stale. Reports success (matching a real mount's "nothing
        // to flush" shape) but skips every registered flush() closure, so a
        // test can prove its own draft-survival assertion actually
        // discriminates rather than passing vacuously. Never read outside
        // DEBUG, never set by production code.
        if skipFlushForTesting { return true }
        #endif
        guard !coordinating.contains(namespace) else { return false }
        guard let mounted = entries[namespace] else { return true }
        guard mounted.values.allSatisfy({ $0.canFlush() }) else { return false }
        if mounted.count == 1 {
            mounted.values.first?.flush()
            return true
        }
        coordinating.insert(namespace)
        defer { coordinating.remove(namespace) }
        guard let first = mounted.values.first, let snapshot = first.snapshot,
              let expected = snapshot() else { return false }
        let tokens = Set(mounted.keys)
        guard editorsMatch(namespace, tokens: tokens, expected: expected) else { return false }
        for editor in mounted.values {
            guard editorsMatch(namespace, tokens: tokens, expected: expected) else { return false }
            editor.flush()
            guard editorsMatch(namespace, tokens: tokens, expected: expected) else { return false }
        }
        return true
    }

    private static func editorsMatch(_ namespace: String, tokens: Set<UUID>,
                                     expected: String) -> Bool {
        guard let mounted = entries[namespace], Set(mounted.keys) == tokens else { return false }
        for editor in mounted.values {
            guard editor.canFlush(), let snapshot = editor.snapshot, let text = snapshot(),
                  text.utf8.elementsEqual(expected.utf8) else { return false }
        }
        // Snapshot callbacks are read-only in production, but keep a reentrant
        // registration change from qualifying a set that was already inspected.
        return entries[namespace].map { Set($0.keys) == tokens } ?? false
    }

#if DEBUG
    static var skipFlushForTesting = false
    static func resetForTesting() { entries = [:]; coordinating = []; skipFlushForTesting = false }
    static func isRegistered(_ namespace: String) -> Bool { entries[namespace] != nil }
#endif
}
