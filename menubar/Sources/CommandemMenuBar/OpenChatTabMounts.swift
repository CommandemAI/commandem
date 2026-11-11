import Foundation

/// Content-free input from a real pane mount. This is neither a provider
/// process nor permission to start one. Private/file/started tabs must not be
/// published as never-started idle tabs.
struct OpenChatTabMount: Equatable, Sendable {
    let project: String
    let preferenceKey: String
    let agent: String
    let chatStarted: Bool
    let ephemeral: Bool
    let fileTab: Bool

    var identityBytes: [Data] {
        [Data(project.utf8), Data(preferenceKey.utf8), Data(agent.utf8)]
    }
    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.identityBytes == rhs.identityBytes && lhs.chatStarted == rhs.chatStarted
            && lhs.ephemeral == rhs.ephemeral && lhs.fileTab == rhs.fileTab
    }
}

/// Current pane leases, deliberately independent of saved preferences and the
/// process ledger. This model does no disk I/O and starts no process.
@MainActor
final class OpenChatTabMounts {
    static let shared = OpenChatTabMounts()
    // Retirement follows the token's lifetime, rather than accumulating a set
    // of every old UUID. A late update from an unmounted view cannot revive it.
    final class Lease: Hashable {
        fileprivate var retired = false
        static func == (lhs: Lease, rhs: Lease) -> Bool { lhs === rhs }
        func hash(into hasher: inout Hasher) { hasher.combine(ObjectIdentifier(self)) }
    }
    private var frames: [Lease: [OpenChatTabMount]] = [:]

    func update(_ lease: Lease, tabs: [OpenChatTabMount]) {
        guard !lease.retired else { return }
        frames[lease] = tabs
    }
    func remove(_ lease: Lease) {
        lease.retired = true
        frames[lease] = nil
    }

    private struct Namespace: Hashable {
        let project: Data
        let key: Data
        init(project: String, key: String) {
            self.project = Data(project.utf8)
            self.key = Data(key.utf8)
        }
    }

    private var consistentTabs: [OpenChatTabMount] {
        let grouped = Dictionary(grouping: frames.values.flatMap { $0 }) {
            Namespace(project: $0.project, key: $0.preferenceKey)
        }
        // Multiple hosts of the same tab agree or refuse. Dictionary order
        // must never choose a provider or privacy state for an ambiguous tab.
        return grouped.values.compactMap { tabs -> OpenChatTabMount? in
            guard let first = tabs.first, tabs.allSatisfy({ $0 == first }) else { return nil }
            return first
        }.sorted { lhs, rhs in
            for (left, right) in zip(lhs.identityBytes, rhs.identityBytes) where left != right {
                return left.lexicographicallyPrecedes(right)
            }
            return false
        }
    }

    var reportedIdleTabs: [OpenChatTabMount] {
        consistentTabs.filter { !$0.chatStarted && !$0.ephemeral && !$0.fileTab }
    }

    /// Observation only; privacy, stop, account and readiness still need their
    /// own admission checks before any effect, including starting a process.
    func isMounted(project: String, preferenceKey: String) -> Bool {
        let namespace = Namespace(project: project, key: preferenceKey)
        return consistentTabs.contains {
            !$0.fileTab && Namespace(project: $0.project, key: $0.preferenceKey) == namespace
        }
    }
}
