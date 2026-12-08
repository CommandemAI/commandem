import Foundation
import Combine

/// The permanent @name of each open chat tab, held in memory so a tab caption
/// can show it without any read on the render path. `ChatTabNameReader` fills
/// it whenever it completes a directory read or assigns a name; the strip
/// observes `version` and re-resolves its items when it changes.
final class ChatTabHandleCache: ObservableObject, @unchecked Sendable {
    struct Key: Hashable, Sendable {
        let project: String
        let preferenceKey: String
    }

    static let shared = ChatTabHandleCache()

    @Published private(set) var version = 0
    private let lock = NSLock()
    private var handles: [Key: String] = [:]

    /// The tab's current @name without "@", or nil. A dictionary read only.
    func handle(for key: Key) -> String? {
        lock.lock(); defer { lock.unlock() }
        return handles[key]
    }

    /// Replaces every entry (a completed directory read, or nil when the read
    /// failed: no stale name survives an unreadable registry).
    func replace(with next: [Key: String]) {
        lock.lock()
        let changed = handles != next
        handles = next
        lock.unlock()
        if changed { bump() }
    }

    func set(_ name: String, for key: Key) {
        lock.lock()
        let changed = handles[key] != name
        handles[key] = name
        lock.unlock()
        if changed { bump() }
    }

    private func bump() {
        if Thread.isMainThread { version += 1 }
        else { DispatchQueue.main.async { [self] in version += 1 } }
    }
}
