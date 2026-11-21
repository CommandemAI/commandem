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
    // Account preservation is memory-only and may outlive a privacy refresh.
    // It is not idle-start authority, which retains membershipBytes above.
    var accountPinMembershipBytes: [Data] {
        identityBytes + [Data([fileTab ? 1 : 0])]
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
        let accountPinRevision: UUID
        let tab: OpenChatTabMount
    }
    private struct Frame {
        let entries: [Entry]
        var tabs: [OpenChatTabMount] { entries.map(\.tab) }
    }
    struct Witness {
        let tab: OpenChatTabMount
        fileprivate let owners: [(Lease, UUID)]
        /// True for an open tab with no pane mount, read from the persisted
        /// tab record. Never produced for a mounted tab.
        fileprivate(set) var unmounted = false
    }
    /// Only account preservation may use this witness. It never admits a
    /// start/delivery and is not convertible to an ordinary Witness.
    struct AccountPinWitness {
        let tab: OpenChatTabMount
        fileprivate let owners: [(Lease, UUID)]
    }
    private var frames: [Lease: Frame] = [:]

    func update(_ lease: Lease, tabs: [OpenChatTabMount]) {
        guard !lease.retired else { return }
        var old: [[Data]: UUID] = [:]
        var oldAccountPins: [[Data]: UUID] = [:]
        for entry in frames[lease]?.entries ?? [] {
            old[entry.tab.membershipBytes] = entry.revision
            oldAccountPins[entry.tab.accountPinMembershipBytes] = entry.accountPinRevision
        }
        frames[lease] = Frame(entries: tabs.map {
            Entry(revision: old[$0.membershipBytes] ?? UUID(),
                  accountPinRevision: oldAccountPins[$0.accountPinMembershipBytes] ?? UUID(), tab: $0)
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

    enum AccountSwitchSnapshot {
        case ready([Witness])
        case ambiguous
    }
    /// Explicit owner account changes inspect all current non-file mounts,
    /// including private and already-started tabs. No disk or process inference.
    var accountSwitchSnapshot: AccountSwitchSnapshot {
        let groups = Dictionary(grouping: frames.values.flatMap(\.tabs)) {
            Namespace(project: $0.project, key: $0.preferenceKey)
        }
        for tabs in groups.values where tabs.contains(where: { !$0.fileTab }) {
            guard let first = tabs.first, tabs.allSatisfy({ $0 == first }) else { return .ambiguous }
        }
        let witnesses = consistentTabs.filter { !$0.fileTab }.map { tab in
            Witness(tab: tab, owners: frames.flatMap { lease, frame in
                frame.entries.compactMap { $0.tab == tab ? (lease, $0.revision) : nil }
            })
        }
        return .ready(witnesses)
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

    /// The persisted record of an open conversation tab that has NO pane
    /// mount (an app relaunch restores tabs lazily). It applies the same
    /// refusals the mounted path does: open, not a file tab, not private, and
    /// not already started. Content-free; starts nothing.
    func unmountedTab(project: String, preferenceKey: String, commandemPath: String?,
                      requireNeverStarted: Bool = true) -> OpenChatTabMount? {
        guard let commandemPath, !commandemPath.isEmpty,
              !frames.values.flatMap(\.tabs).contains(where: {
                  Namespace(project: $0.project, key: $0.preferenceKey) == Namespace(project: project, key: preferenceKey)
              }),
              ChatTabStore.isOpenConversation(namespace: preferenceKey),
              Data(ChatRegistry.projectName(forPaneKey: ChatRegistry.basePaneKey(preferenceKey)).utf8) == Data(project.utf8),
              !PrivacyModePrefs.effective(project: project, paneKey: preferenceKey).usesEphemeralRetention
        else { return nil }
        let agent = ChatAgentPrefs.agent(for: project, preferenceKey: preferenceKey)
        let existing = ChatRegistry.shared.existingChat(project: project, key: preferenceKey, agent: agent)
        guard !requireNeverStarted || !(existing?.everStarted ?? false) else { return nil }
        return OpenChatTabMount(project: project, preferenceKey: preferenceKey, agent: agent,
            chatStarted: false, ephemeral: false, fileTab: false, commandemPath: commandemPath)
    }

    func captureUnmounted(project: String, preferenceKey: String, commandemPath: String?) -> Witness? {
        guard let tab = unmountedTab(project: project, preferenceKey: preferenceKey, commandemPath: commandemPath)
        else { return nil }
        return Witness(tab: tab, owners: [], unmounted: true)
    }

    func isCurrent(_ witness: Witness) -> Bool {
        if witness.unmounted {
            return unmountedTab(project: witness.tab.project, preferenceKey: witness.tab.preferenceKey,
                                commandemPath: witness.tab.commandemPath,
                                requireNeverStarted: false) == witness.tab
        }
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

    /// Capture a separate same-member incarnation while the strict witness
    /// is current. Only privacy/chatStarted refreshes may keep this token.
    func captureAccountPin(_ witness: Witness) -> AccountPinWitness? {
        guard !witness.tab.fileTab, isCurrent(witness) else { return nil }
        let owners = witness.owners.compactMap { lease, revision -> (Lease, UUID)? in
            guard let entry = frames[lease]?.entries.first(where: {
                $0.revision == revision && $0.tab == witness.tab
            }) else { return nil }
            return (lease, entry.accountPinRevision)
        }
        guard !owners.isEmpty else { return nil }
        return AccountPinWitness(tab: witness.tab, owners: owners)
    }

    func isCurrentAccountPin(_ witness: AccountPinWitness) -> Bool {
        let target = Namespace(project: witness.tab.project, key: witness.tab.preferenceKey)
        let current = frames.values.flatMap(\.tabs).filter {
            Namespace(project: $0.project, key: $0.preferenceKey) == target
        }
        guard !current.isEmpty, current.allSatisfy({
            !$0.fileTab && $0.accountPinMembershipBytes == witness.tab.accountPinMembershipBytes
        }) else { return false }
        // Removing/re-adding the member, even on one retained pane lease,
        // creates a new token. A replacement host cannot inherit the pin.
        return witness.owners.contains { lease, revision in
            frames[lease]?.entries.contains {
                $0.accountPinRevision == revision && $0.tab.accountPinMembershipBytes == witness.tab.accountPinMembershipBytes
            } == true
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
