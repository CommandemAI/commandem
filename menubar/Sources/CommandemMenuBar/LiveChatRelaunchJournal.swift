import Foundation

/// One snapshot worker and one coalesced frame; continuation claims are bounded
/// by recovery's startup slots. Stalled I/O has no filesystem deadline, while
/// UI observation and quit's finite callback remain responsive.
@MainActor
final class LiveChatRelaunchJournal {
    typealias Tab = LiveChatRelaunchPlan.Observed
    private let directory: URL
    private let reader: (@Sendable () async -> [Tab]?)?
    private let writer: (@Sendable ([Tab]) async -> Bool)?
    private var loading: Task<Void, Never>?
    private var initialized = false
    private var previous: [Tab]?
    private var taken = false
    private var readReason: String?
    private var working = false
    private var live: [Tab] = []
    private var retained: [Tab] = []
    private var retainedRecordedAt: Date?
    private var discarded: Set<[Data]> = []
    private var discardLoaded = false
    private var windowClosedBeforeLoad = false
    private var pending = false
    private var persisted: [Tab]?
    private let issue: ((String) -> Void)?
    private var lastWrite = true
    private var quitCompletion: ((Bool) -> Void)?

    init(directory: URL, reader: (@Sendable () async -> [Tab]?)? = nil,
         writer: (@Sendable ([Tab]) async -> Bool)? = nil, issue: ((String) -> Void)? = nil) {
        self.directory = directory; self.reader = reader; self.writer = writer; self.issue = issue
    }

    var inventoryDirectory: URL { directory }

    func prepare() {
        guard loading == nil, !initialized else { return }
        let directory = directory, reader = reader
        loading = Task {
            let value: [Tab]?
            if let reader { value = await reader() }
            else {
                let result = await Task.detached(priority: .utility) {
                    LiveChatRelaunchFile.read(directory: directory)
                }.value
                switch result {
                case .valid(let frame):
                    value = frame.tabs
                    if !frame.tabs.isEmpty {
                        retainedRecordedAt = min(retainedRecordedAt ?? frame.recordedAt, frame.recordedAt)
                    } else { readReason = "empty" }
                case .missing: value = []; readReason = "missing"
                case .expired: value = []; readReason = "expired"
                case .refused: value = nil; readReason = "refused"
                }
            }
            previous = value; persisted = value
            let counts = Dictionary(grouping: value ?? [], by: { $0.identity }).mapValues { $0.count }
            for original in value ?? [] where !discardLoaded && !discarded.contains(Array(original.identity.prefix(2))) {
                let tab = windowClosedBeforeLoad ? original.reattachOnly : original
                if let index = retained.firstIndex(where: { $0.identity == tab.identity }) {
                    // Never turn an ambiguous disk observation into unique
                    // authority for the next launch by deduplicating it.
                    if counts[tab.identity, default: 0] > 1 { retained.append(tab) }
                    else if retained[index].sessionID == nil, tab.sessionID != nil { retained[index] = tab }
                } else { retained.append(tab) }
            }
            initialized = true; loading = nil
            if value == nil {
                pending = false // terminal refusal, not queued filesystem work
                report("startup_read_failed_state_preserved")
            }
            flush()
        }
    }

    func take() async -> [Tab]? {
        prepare()
        await loading?.value
        guard !taken else { emit("taken=0 reason=consumed"); return [] }
        taken = true
        let reason = readReason ?? (previous == nil ? "refused" : (previous?.isEmpty == true ? "empty" : nil))
        emit("taken=\(previous?.count ?? 0)" + (reason.map { " reason=" + $0 } ?? ""))
        return previous
    }

    /// A failed relaunch leaves this process alive after its current chats
    /// drained. Keep their frozen records pending until recovery disposes of
    /// each one, just as a cold start does with records read from disk.
    func takeForFailedRelaunch() async -> [Tab]? {
        prepare()
        await loading?.value
        guard previous != nil else { return nil }
        let tabs = snapshotTabs()
        guard tabs.count <= 128 else { return nil }
        taken = true
        retained = tabs
        if !tabs.isEmpty && retainedRecordedAt == nil { retainedRecordedAt = Date() }
        live = []
        emit("taken=\(tabs.count) source=failed_relaunch")
        return tabs
    }

    func claimContinuation(_ tab: Tab) async -> Bool {
        let directory = directory
        return await Task.detached(priority: .utility) {
            LiveChatRelaunchFile.claimContinuation(tab, directory: directory)
        }.value
    }

    func windowClosed() {
        windowClosedBeforeLoad = true
        retained = retained.map(\.reattachOnly); live = live.map(\.reattachOnly)
        pending = true; prepare(); flush()
    }
    /// A last-window teardown preserves the exact last live record, unlike Stop.
    func retain(_ tab: Tab) {
        guard retained.contains(where: { $0.identity == tab.identity }) || retained.count < 128 else {
            report("snapshot_capacity_refused"); return
        }
        discarded.remove(Array(tab.identity.prefix(2)))
        if retained.contains(where: { $0.identity == tab.identity && $0.sessionID != nil
            && (tab.sessionID == nil || $0.sessionID == tab.sessionID) }) { return }
        if retained.isEmpty { retainedRecordedAt = Date() }
        retained.removeAll { $0.identity == tab.identity }
        retained.append(tab); pending = true; prepare(); flush()
    }
    func discard(project: String, namespace: String) {
        let key = [Data(project.utf8), Data(namespace.utf8)]
        if !initialized { discarded.insert(key) }
        retained.removeAll { Array($0.identity.prefix(2)) == key }
        if retained.isEmpty { retainedRecordedAt = nil }
        pending = true; prepare(); flush()
    }
    func discardAll() {
        discardLoaded = true; discarded.removeAll(); retained = []; retainedRecordedAt = nil; live = []
        pending = true; prepare(); flush()
    }
    func submit(_ tabs: [Tab]) {
        guard !initialized || previous != nil else {
            report("snapshot_write_refused_unknown_state"); return
        }
        guard tabs.count <= 128 else { report("snapshot_capacity_refused"); return }
        live = tabs; pending = true
        prepare(); flush()
    }
    private func report(_ reason: String) {
        if let issue { issue(reason) }
        else { emit("reason=" + reason) }
    }
    private func emit(_ fields: String) {
        if let issue { issue(fields) }
        else { Task.detached(priority: .utility) { ChatTrace.note("CHAT-RELAUNCH-JOURNAL " + fields) } }
    }
    private func snapshotTabs() -> [Tab] {
        // Pending startup records win over incomplete spawn observations. Only
        // explicit disposition removes them, never an unrelated live snapshot.
        (retained + live.filter { tab in !retained.contains { $0.identity == tab.identity } }).sorted {
            $0.identity.map { $0.base64EncodedString() }.joined(separator: "/")
                < $1.identity.map { $0.base64EncodedString() }.joined(separator: "/")
        }
    }

    private func flush() {
        guard initialized, previous != nil, !working, pending else { return }
        pending = false
        let tabs = snapshotTabs()
        if lastWrite, persisted == tabs { finishQuit(true); return }
        guard tabs.count <= 128 else { lastWrite = false; report("snapshot_capacity_refused"); finishQuit(false); return }
        working = true
        let directory = directory, writer = writer
        let recordedAt = retained.isEmpty ? Date() : (retainedRecordedAt ?? Date())
        Task {
            if let writer { lastWrite = await writer(tabs) }
            else { lastWrite = await Task.detached(priority: .utility) { LiveChatRelaunchFile.write(tabs, directory: directory, now: recordedAt) }.value }
            if lastWrite { persisted = tabs } else { report("snapshot_write_unconfirmed") }
            working = false
            flush()
            if !pending && !working { finishQuit(lastWrite) }
        }
    }

    func finishForQuit(completion: @escaping (Bool) -> Void) {
        guard quitCompletion == nil else { completion(false); return }
        if initialized && !working && !pending { completion(previous != nil && lastWrite); return }
        quitCompletion = completion
        Task {
            try? await Task.sleep(for: .seconds(2))
            finishQuit(false)
        }
    }

    private func finishQuit(_ persisted: Bool) {
        guard let callback = quitCompletion else { return }
        quitCompletion = nil; callback(persisted)
    }

#if DEBUG
    var isIdleForTesting: Bool { initialized && !working && !pending }
#endif
}
