import Foundation

/// One snapshot worker and one coalesced frame; continuation claims are bounded
/// by recovery's two startup slots. Stalled I/O has no filesystem deadline, while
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
    private var working = false
    private var latest: [Tab]?
    private var lastWrite = true
    private var quitCompletion: ((Bool) -> Void)?

    init(directory: URL, reader: (@Sendable () async -> [Tab]?)? = nil,
         writer: (@Sendable ([Tab]) async -> Bool)? = nil) {
        self.directory = directory; self.reader = reader; self.writer = writer
    }

    func prepare() {
        guard loading == nil, !initialized else { return }
        let directory = directory, reader = reader
        loading = Task {
            let value: [Tab]?
            if let reader { value = await reader() }
            else { value = await Task.detached(priority: .utility) { LiveChatRelaunchFile.take(directory: directory) }.value }
            previous = value; initialized = true; loading = nil
            flush()
        }
    }

    func take() async -> [Tab]? {
        prepare()
        await loading?.value
        guard !taken else { return [] }
        taken = true
        return previous
    }

    func claimContinuation(_ tab: Tab) async -> Bool {
        let directory = directory
        return await Task.detached(priority: .utility) {
            LiveChatRelaunchFile.claimContinuation(tab, directory: directory)
        }.value
    }

    func submit(_ tabs: [Tab]) {
        guard tabs.count <= 128 else { return }
        latest = tabs
        prepare(); flush()
    }

    private func flush() {
        guard initialized, previous != nil, !working, let tabs = latest else { return }
        latest = nil; working = true
        let directory = directory, writer = writer
        Task {
            if let writer { lastWrite = await writer(tabs) }
            else { lastWrite = await Task.detached(priority: .utility) { LiveChatRelaunchFile.write(tabs, directory: directory) }.value }
            working = false
            flush()
            if latest == nil && !working { finishQuit(lastWrite) }
        }
    }

    func finishForQuit(completion: @escaping (Bool) -> Void) {
        guard quitCompletion == nil else { completion(false); return }
        if initialized && !working && latest == nil { completion(previous != nil && lastWrite); return }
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
    var isIdleForTesting: Bool { initialized && !working && latest == nil }
#endif
}
