import AppKit

@MainActor struct RelaunchGuardEffects {
    let descendants: ([Int32]) async -> [Int32: Int]
    let confirm: ([RelaunchGuardChat], @escaping @MainActor (Bool) -> Void) -> Void
    let launch: () -> Bool
    let log: (String) -> Void
    var refuse: (String) -> Void = { _ in }
    var pendingTimeout: TimeInterval = 120
    var isPresented: () -> Bool = { AppUpdateWatch.isRelaunchConfirmationPresented }
    var bringForward: () -> Void = { _ = AppUpdateWatch.bringRelaunchConfirmationForward() }
    /// Checked before any chat is stopped; nil = the helper can run. Tests default to "can run".
    var preflight: () -> RelaunchFailure? = { nil }
    /// One plain notice with the reason and a Retry. Tests record instead of presenting.
    var failed: (RelaunchFailure, _ chatsStopped: Bool, _ retry: @escaping @MainActor () -> Void) -> Void = { _, _, _ in }
    /// Reopen the chats a relaunch stopped when its helper then failed. Tests record instead of restarting.
    var restartChats: () -> Void = {}
}

/// Every managed user/script relaunch enters here before any chat is stopped.
@MainActor enum AppRelaunchWorkAdmission {
    private static var pending = false
    private static var generation = UUID()
    private static var watchdog: Task<Void, Never>?
    private static var checking: Task<Void, Never>?
    private static var pendingEffects: RelaunchGuardEffects?
    private static var context = RelaunchJournal.Context(requester: .unknown)
    /// The request that was just admitted, read by `beginAdmittedRelaunch` inside `proceed`.
    private(set) static var admittedContext: (context: RelaunchJournal.Context, chats: [RelaunchJournal.ChatRow])?

    static func request(requester: RelaunchRequester = .unknown, proceed: @escaping () -> Void) {
        guard !pending else {
            pendingEffects?.bringForward()
            return
        }
        AppUpdateWatch.dismissRelaunchRefusal()
        pending = true
        generation = UUID()
        let token = generation
        context = RelaunchJournal.Context(requester: requester)
        admittedContext = nil
        RelaunchJournal.record(.requested, context, chats: ChatRegistry.shared.relaunchJournalRows(census: [:]))
        // Keep this request's effects through every await. A fixture reset must
        // never make a late callback fetch the production launch/presenter.
        let effects = AppUpdateWatch.relaunchGuardEffects
        pendingEffects = effects
        guard effects.pendingTimeout.isFinite, effects.pendingTimeout > 0,
              effects.pendingTimeout <= Double(UInt64.max / 1_000_000_000) else {
            refuse(token: token, effects: effects, code: "invalid-timeout",
                   reason: "Relaunch could not be checked. Try again.")
            return
        }
        let nanoseconds = UInt64(effects.pendingTimeout * 1_000_000_000)
        watchdog = Task {
            while !Task.isCancelled {
                do { try await Task.sleep(nanoseconds: nanoseconds) } catch { return }
                guard pending, token == generation else { return }
                // A person reading an onscreen choice has no answer deadline.
                // Keep checking so a later hidden/lost completion still retires.
                if effects.isPresented() { continue }
                refuse(token: token, effects: effects, code: "timeout",
                       reason: "Relaunch timed out. Try again.", outcome: .expired)
                return
            }
        }
        checking = Task { await check(token: token, effects: effects, approved: [], attempts: 0, proceed: proceed) }
    }

    private static func retire() {
        pending = false
        pendingEffects = nil
        generation = UUID()
        watchdog?.cancel(); watchdog = nil
        checking?.cancel(); checking = nil
    }
    static func resetForTesting() {
        retire()
        AppUpdateWatch.dismissRelaunchConfirmation()
        AppUpdateWatch.dismissRelaunchRefusal()
    }
    private static func refuse(token: UUID, effects: RelaunchGuardEffects, code: String, reason: String,
                               outcome: RelaunchJournal.Outcome = .refused) {
        guard pending, token == generation else { return }
        RelaunchJournal.record(outcome, context, chats: ChatRegistry.shared.relaunchJournalRows(census: [:]), reason: code)
        retire() // Invalidates any synchronous dismissal completion first.
        AppUpdateWatch.dismissRelaunchConfirmation()
        effects.log("relaunch-work refused=" + code)
        effects.refuse(reason)
    }

    private static func check(token: UUID, effects: RelaunchGuardEffects, approved: Set<String>,
                              attempts: Int, proceed: @escaping () -> Void) async {
        guard pending, token == generation, !Task.isCancelled else { return }
        let before = ChatRegistry.shared.relaunchGuardChats()
        let counts = await effects.descendants(before.compactMap(\.pid))
        guard pending, token == generation, !Task.isCancelled else { return }
        let current = ChatRegistry.shared.relaunchGuardChats()
        guard before == current else {
            guard attempts < 3 else {
                refuse(token: token, effects: effects, code: "chat-state-changed",
                       reason: "Chat state kept changing. Try relaunching again.")
                return
            }
            await check(token: token, effects: effects, approved: approved, attempts: attempts + 1, proceed: proceed)
            return
        }
        for chat in current { effects.log(RelaunchWorkGuard.logLine(chat: chat, descendants: counts)) }
        let groups = RelaunchWorkGuard.grouped(chats: current, descendants: counts)
        let needsDecision = Set((groups.busy + groups.unknown).map(\.chat.id))
        guard needsDecision.contains(where: { !approved.contains($0) }) else {
            admittedContext = (context, ChatRegistry.shared.relaunchJournalRows(census: counts))
            retire()
            proceed()
            return
        }
        // Nothing grants a script or agent the right to stop busy chats, so only the owner's answer to
        // this prompt can admit it. Journal that fact; the prompt itself is unchanged in this stage.
        let rows = ChatRegistry.shared.relaunchJournalRows(census: counts)
        if context.origin == .owner {
            RelaunchJournal.record(.deferred, context, chats: rows, reason: "owner-prompt")
        } else {
            RelaunchJournal.record(.refused, context, chats: rows, reason: "needs-owner")
        }
        // Busy and unchecked chats are listed; idle ones are summarized and restart where they left off.
        let stopping = (groups.busy + groups.unknown + groups.idle).map { entry -> RelaunchGuardChat in
            var row = entry.chat
            row.disposition = entry.disposition
            if case .unknown = entry.disposition { row.workUncertain = true }
            return row
        }
        effects.confirm(stopping) { accepted in
            guard pending, token == generation else { return }
            guard accepted else {
                RelaunchJournal.record(.declined, context, chats: rows, reason: "not-now")
                effects.log("relaunch-work declined by owner requester=\(context.requester.rawValue)")
                retire()
                return
            }
            checking = Task {
                await check(token: token, effects: effects, approved: Set(stopping.map(\.id)), attempts: 0, proceed: proceed)
            }
        }
    }
}
