import Foundation

/// Pure selection only. Observations must eventually come from an owned live
/// process snapshot, not armed preferences or a historical ledger guess.
/// No process, persistence, history admission or continuation is performed here.
enum LiveChatRelaunchPlan {
    struct Observed: Codable, Equatable, Sendable {
        let project: String
        let namespace: String
        let agent: String
        let account: String
        let sessionID: String?
        let live: Bool
        let midTurn: Bool
        let privacy: String
        var awaitingDecision: Bool? = nil
        var quotaBlocked: Bool? = nil
        var lastTurnAt: Date? = nil
        var quitAt: Date? = nil
        var reattachOnly: Self {
            .init(project: project, namespace: namespace, agent: agent, account: account,
                sessionID: sessionID, live: live, midTurn: false, privacy: privacy,
                awaitingDecision: awaitingDecision, quotaBlocked: quotaBlocked, lastTurnAt: lastTurnAt, quitAt: quitAt)
        }
        var identity: [Data] { [project, namespace, agent, account].map { Data($0.utf8) } }
    }
    struct Current {
        let project: String
        let namespace: String
        let agent: String
        let account: String
        let open: Bool
        let privacy: String
        let stopped: Bool
        let accountAvailable: Bool
        var quotaBlocked: Bool
        var visible: Bool = true
        // Set by the app from its dedicated Admiral namespace, never from the journal.
        var isAdmiral: Bool = false
        var pendingQuotaSession: String? = nil
        var identity: [Data] { [project, namespace, agent, account].map { Data($0.utf8) } }
    }
    struct Resume: Equatable {
        let observation: Observed
        let exactSessionID: String
        let continueInterruptedTurn: Bool
    }
    enum Decision: Equatable {
        case resume(Resume)
        case interrupted(Observed)
        case timerOnly(Resume)
        var observation: Observed {
            switch self {
            case .resume(let target), .timerOnly(let target): return target.observation
            case .interrupted(let tab): return tab
            }
        }
    }

    static let defaultRecentHours: Double = 6

    static func recentWindow(_ preference: Any?) -> TimeInterval {
        guard let hours = preference as? Double, hours.isFinite, hours > 0, hours <= 168 else {
            return defaultRecentHours * 3600
        }
        return hours * 3600
    }

    static func select(observed: [Observed], current: [Current], restartMode: String,
                       killed: Bool, quit: Date = Date(), recentHours: Double = defaultRecentHours) -> [Decision] {
        guard !killed, ["off", "current", "all"].contains(restartMode),
              observed.count <= 128, current.count <= 128 else { return [] }
        // Count before filtering: conflicting records must never become a
        // unique authority merely because one is idle or names another agent.
        let prior = Dictionary(grouping: observed, by: { Array($0.identity.prefix(2)) })
        let present = Dictionary(grouping: current, by: { Array($0.identity.prefix(2)) })
        let window = recentWindow(recentHours)
        let decisions: [(admiral: Bool, visible: Bool, index: Int, decision: Decision)] = observed.enumerated().compactMap { index, tab in
            let key = Array(tab.identity.prefix(2))
            guard prior[key]?.count == 1, present[key]?.count == 1,
                  let now = present[key]?.first, tab.identity == now.identity,
                  tab.privacy == "standard", now.privacy == "standard",
                  now.open, !now.stopped, now.accountAvailable,
                  valid(tab.project), valid(tab.agent), valid(tab.account),
                  valid(tab.namespace, namespace: true),
                  (Data(tab.namespace.utf8) == Data(tab.project.utf8)
                    || tab.namespace.utf8.starts(with: (tab.project + "\u{1}").utf8)) else { return nil }
            let exact = tab.sessionID.flatMap { session in
                valid(session) && session != "@latest" && session != "latest" ? session : nil
            }
            if let exact, let pending = now.pendingQuotaSession,
               Data(exact.utf8) == Data(pending.utf8), tab.awaitingDecision != true {
                return (now.isAdmiral, now.visible, index, .timerOnly(.init(observation: tab, exactSessionID: exact,
                                                           continueInterruptedTurn: false)))
            }
            let recent = tab.lastTurnAt.map { (0...window).contains((tab.quitAt ?? quit).timeIntervalSince($0)) } ?? false
            guard tab.quotaBlocked != true, !now.quotaBlocked,
                  now.isAdmiral || (tab.live && (tab.midTurn || recent)) else { return nil }
            guard let exact else { return (now.isAdmiral, now.visible, index, .interrupted(tab)) }
            let canContinue = now.isAdmiral || restartMode == "all" || (restartMode == "current" && now.visible)
            return (now.isAdmiral, now.visible, index, .resume(.init(observation: tab, exactSessionID: exact,
                continueInterruptedTurn: tab.midTurn && tab.awaitingDecision != true && canContinue)))
        }
        return decisions.sorted {
            if $0.admiral != $1.admiral { return $0.admiral }
            if $0.visible != $1.visible { return $0.visible }
            return $0.index < $1.index
        }.map { $0.decision }
    }

    private static func valid(_ value: String, namespace: Bool = false) -> Bool {
        !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && value.utf8.count <= 4096
            && !value.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0)
                && !(namespace && $0.value == 1) }
    }
}

extension LiveChatRelaunchPlan.Observed {
    init(from decoder: Decoder) throws {
        let fields = try decoder.container(keyedBy: CodingKeys.self)
        project = try fields.decode(String.self, forKey: .project)
        namespace = try fields.decode(String.self, forKey: .namespace)
        agent = try fields.decode(String.self, forKey: .agent)
        account = try fields.decode(String.self, forKey: .account)
        sessionID = try fields.decodeIfPresent(String.self, forKey: .sessionID)
        live = try fields.decode(Bool.self, forKey: .live)
        midTurn = try fields.decode(Bool.self, forKey: .midTurn)
        privacy = try fields.decode(String.self, forKey: .privacy)
        awaitingDecision = try fields.decodeIfPresent(Bool.self, forKey: .awaitingDecision)
        quotaBlocked = try fields.decodeIfPresent(Bool.self, forKey: .quotaBlocked)
        lastTurnAt = try? fields.decode(Date.self, forKey: .lastTurnAt)
        quitAt = try? fields.decode(Date.self, forKey: .quitAt)
    }
}
