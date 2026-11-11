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
    // Native-only source identity. Never serialized into observational rows.
    var commandemPath: String? = nil

    var identityBytes: [Data] {
        [Data(project.utf8), Data(preferenceKey.utf8), Data(agent.utf8),
         Data([commandemPath == nil ? 0 : 1]), Data((commandemPath ?? "").utf8)]
    }
    static func == (lhs: Self, rhs: Self) -> Bool {
        lhs.identityBytes == rhs.identityBytes && lhs.chatStarted == rhs.chatStarted
            && lhs.ephemeral == rhs.ephemeral && lhs.fileTab == rhs.fileTab
    }
    var membershipBytes: [Data] {
        identityBytes + [Data([ephemeral ? 1 : 0, fileTab ? 1 : 0])]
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
    private struct Entry {
        let revision: UUID
        let tab: OpenChatTabMount
    }
    private struct Frame {
        let entries: [Entry]
        var tabs: [OpenChatTabMount] { entries.map(\.tab) }
    }
    struct Witness {
        let tab: OpenChatTabMount
        fileprivate let owners: [(Lease, UUID)]
    }
    private var frames: [Lease: Frame] = [:]

    func update(_ lease: Lease, tabs: [OpenChatTabMount]) {
        guard !lease.retired else { return }
        var old: [[Data]: UUID] = [:]
        for entry in frames[lease]?.entries ?? [] { old[entry.tab.membershipBytes] = entry.revision }
        frames[lease] = Frame(entries: tabs.map {
            Entry(revision: old[$0.membershipBytes] ?? UUID(), tab: $0)
        })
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
        let grouped = Dictionary(grouping: frames.values.flatMap(\.tabs)) {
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

    func captureIdle(project: String, preferenceKey: String) -> Witness? {
        let namespace = Namespace(project: project, key: preferenceKey)
        guard let tab = reportedIdleTabs.first(where: {
            Namespace(project: $0.project, key: $0.preferenceKey) == namespace
        }) else { return nil }
        let owners = frames.flatMap { lease, frame in
            frame.entries.compactMap { entry -> (Lease, UUID)? in
                entry.tab == tab ? (lease, entry.revision) : nil
            }
        }
        return Witness(tab: tab, owners: owners)
    }

    func isCurrent(_ witness: Witness) -> Bool {
        let target = Namespace(project: witness.tab.project, key: witness.tab.preferenceKey)
        let current = frames.values.flatMap(\.tabs).filter {
            Namespace(project: $0.project, key: $0.preferenceKey) == target
        }
        guard !current.isEmpty, current.allSatisfy({
            $0.membershipBytes == witness.tab.membershipBytes
        }) else { return false }
        // Starting the captured controller changes only chatStarted, not the
        // mount's ownership. Removing/replacing/moving a view changes its token.
        return witness.owners.contains { lease, revision in
            frames[lease]?.entries.contains { $0.revision == revision } == true
        }
    }

    /// Memory retention only, including ambiguous/private mounts. This cannot
    /// authorize startup; it prevents eviction from erasing an open tab's Stop.
    func retainsController(project: String, preferenceKey: String) -> Bool {
        let namespace = Namespace(project: project, key: preferenceKey)
        return frames.values.flatMap(\.tabs).contains {
            !$0.fileTab && Namespace(project: $0.project, key: $0.preferenceKey) == namespace
        }
    }
}
