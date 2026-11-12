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
        var reattachOnly: Self {
            .init(project: project, namespace: namespace, agent: agent, account: account,
                sessionID: sessionID, live: live, midTurn: false, privacy: privacy,
                awaitingDecision: awaitingDecision, quotaBlocked: quotaBlocked)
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
        let quotaBlocked: Bool
        var visible: Bool = true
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
    }

    static func select(observed: [Observed], current: [Current], restartMode: String,
                       killed: Bool) -> [Decision] {
        guard !killed, ["off", "current", "all"].contains(restartMode),
              observed.count <= 128, current.count <= 128 else { return [] }
        // Count before filtering: conflicting records must never become a
        // unique authority merely because one is idle or names another agent.
        let prior = Dictionary(grouping: observed, by: { Array($0.identity.prefix(2)) })
        let present = Dictionary(grouping: current, by: { Array($0.identity.prefix(2)) })
        return observed.compactMap { tab in
            let key = Array(tab.identity.prefix(2))
            guard prior[key]?.count == 1, present[key]?.count == 1,
                  let now = present[key]?.first, tab.identity == now.identity,
                  tab.live, tab.quotaBlocked != true, tab.privacy == "standard", now.privacy == "standard",
                  now.open, !now.stopped, now.accountAvailable, !now.quotaBlocked,
                  valid(tab.project), valid(tab.agent), valid(tab.account),
                  valid(tab.namespace, namespace: true),
                  (Data(tab.namespace.utf8) == Data(tab.project.utf8)
                    || tab.namespace.utf8.starts(with: (tab.project + "\u{1}").utf8)) else { return nil }
            guard let session = tab.sessionID, valid(session),
                  session != "@latest", session != "latest" else { return .interrupted(tab) }
            return .resume(.init(observation: tab, exactSessionID: session,
                continueInterruptedTurn: tab.midTurn && tab.awaitingDecision != true
                    && (restartMode == "all" || (restartMode == "current" && now.visible))))
        }
    }

    private static func valid(_ value: String, namespace: Bool = false) -> Bool {
        !value.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty && value.utf8.count <= 4096
            && !value.unicodeScalars.contains { CharacterSet.controlCharacters.contains($0)
                && !(namespace && $0.value == 1) }
    }
}
