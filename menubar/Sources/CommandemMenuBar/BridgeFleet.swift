import Foundation

struct BridgeMissionProgress: Equatable {
    let title: String
    var deadline: PlanDeadline.State? = nil

    var isAtRisk: Bool { deadline == .atRisk || deadline == .late }
}

/// Project facts already present in the status snapshot and roadmap board.
struct BridgeFleetProject: Equatable, Identifiable {
    let name: String
    var emoji: String? = nil
    var imagePath: String? = nil
    var colorHex: String? = nil
    var monogram: String? = nil
    var lastActivity: String? = nil
    var lastSummary: String? = nil
    var checksFailing: Int? = nil
    var mission: BridgeMissionProgress? = nil
    var activeChatAgents: [String] = []
    var runningTask: String? = nil
    var snapshotAgentRunning = false
    var waitingChat = false
    var aheadOfUpstream: Int? = nil
    var uncommitted = false
    var id: String { name }

    var avatar: ProjectAvatar {
        ProjectAvatar(emoji: emoji, imagePath: imagePath, colorHex: colorHex,
                      monogram: monogram ?? String(name.prefix(1)).uppercased(), size: 22)
    }
}

struct BridgeFleetCard: Equatable, Identifiable {
    let project: BridgeFleetProject
    let waiting: Int
    let liveWork: String?
    let result: String?
    let resultAt: String?
    let action: BridgeAction
    var id: String { project.name }
}

struct BridgeFleetSelection: Equatable {
    let active: [BridgeFleetCard]
    let quiet: [BridgeFleetCard]
    let hiddenActive: Int
    var total: Int { active.count + quiet.count + hiddenActive }
}

enum BridgeFleet {
    static let cardCap = 12

    /// Prefer a late or at-risk Mission, otherwise the first Mission in Now.
    static func currentMissions(_ missions: [CommandemRoadmapBoard.Mission], now: Date = Date()) -> [String: BridgeMissionProgress] {
        var out: [String: BridgeMissionProgress] = [:]
        for mission in missions.sorted(by: { ($0.project, $0.index) < ($1.project, $1.index) })
        where mission.status != "done" {
            let state = PlanDeadline.state(mission, now: now)
            let progress = BridgeMissionProgress(title: mission.title, deadline: state)
            guard progress.isAtRisk || mission.status == "now" else { continue }
            if let previous = out[mission.project] {
                guard progress.isAtRisk && !previous.isAtRisk ||
                        state == .late && previous.deadline == .atRisk else { continue }
            }
            out[mission.project] = progress
        }
        return out
    }

    static func latestReceipts(_ receipts: [ReceiptJSON]) -> [String: ReceiptJSON] {
        var latest: [String: ReceiptJSON] = [:]
        for receipt in receipts {
            guard let at = ISODateCache.parse(receipt.finished_at) else { continue }
            if let current = latest[receipt.project], let previous = ISODateCache.parse(current.finished_at),
               previous >= at { continue }
            latest[receipt.project] = receipt
        }
        return latest
    }

    private static func recent(_ stamp: String?, within seconds: TimeInterval, now: Date) -> Bool {
        guard let stamp, let at = ISODateCache.parse(stamp) else { return false }
        let elapsed = now.timeIntervalSince(at)
        return elapsed >= 0 && elapsed <= seconds
    }

    static func select(_ projects: [BridgeFleetProject], input: BridgeInput, scope: BridgeScope,
                       now: Date, cap: Int = cardCap) -> BridgeFleetSelection {
        let waiting = Dictionary(grouping: input.needsYou.filter(BridgePlan.isWaitingOnYou), by: \.project)
        let runs = Dictionary(grouping: input.runs.filter {
            $0.isInFlight && $0.phase != AgentPhase.waitingQuota.rawValue
        }, by: \.project)
        let latest = input.fleetLatestReceipts ?? latestReceipts(input.recent ?? [])
        let failures = latestReceipts((input.failedRecent ?? input.recent ?? []).filter {
            ReviewPlan.isFailure($0.reason) && recent($0.finished_at, within: 24 * 3600, now: now)
        })
        let cards = projects.filter { scope.project == nil || $0.name == scope.project }.map { project in
            let work = runs[project.name] ?? []
            let count = project.activeChatAgents.count + max(work.count, project.snapshotAgentRunning ? 1 : 0)
            let waitingItems = waiting[project.name] ?? []
            let waitCount = max(waitingItems.count, project.waitingChat ? 1 : 0)
            let waitingForReply = project.waitingChat || waitingItems.contains { $0.kind != .failedRun }
            let receipt = latest[project.name]
            let recentFailure = failures[project.name]
            let action: BridgeAction
            if count > 0 || waitingForReply {
                action = BridgeAction(verb: .openChat, targetID: project.name, label: "Open chat")
            } else if let runID = recentFailure?.run_id, !runID.isEmpty,
                      receipt.map({ ReviewPlan.isFailure($0.reason) }) != false {
                action = BridgeAction(verb: .retry, targetID: runID, label: "Retry")
            } else if let receipt, receipt.branch_state == "open", !ReviewPlan.isFailure(receipt.reason),
                      let runID = receipt.run_id, !runID.isEmpty {
                action = BridgeAction(verb: .debrief, targetID: runID, label: "Review")
            } else {
                action = BridgeAction(verb: .open, targetID: project.name, label: "Open")
            }
            let result = receipt.map { $0.reason == "verify-failed" ? "Check failed" : receiptDisplayLabel($0) }
            let detail: String?
            if let running = work.first {
                let provider = running.agent.flatMap { AgentDisplay.label(for: $0) ?? $0 }
                detail = [provider, running.task.isEmpty ? nil : running.task].compactMap { $0 }.joined(separator: " on ")
            } else if let provider = project.activeChatAgents.first {
                detail = ChatAgentPrefs.label(provider) + " in chat"
            } else {
                detail = count > 0 ? project.runningTask : nil
            }
            let liveWork = count > 0
                ? "\(count) \(count == 1 ? "agent running" : "agents running")" + (detail.flatMap { $0.isEmpty ? nil : ": " + $0 } ?? "")
                : nil
            let card = BridgeFleetCard(project: project, waiting: waitCount, liveWork: liveWork,
                                       result: result, resultAt: receipt?.finished_at, action: action)
            let rank: Int
            if recentFailure != nil || (input.finished?.failedLastDayByProject[project.name] ?? 0) > 0 { rank = 0 }
            else if waitCount > 0 { rank = 1 }
            else if project.mission?.isAtRisk == true { rank = 2 }
            else if count > 0 { rank = 3 }
            else if recent(project.lastActivity, within: 7 * 24 * 3600, now: now)
                        || recent(receipt?.finished_at, within: 7 * 24 * 3600, now: now) { rank = 4 }
            else { rank = 5 }
            return (card, rank)
        }.sorted { ($0.1, $0.0.project.name) < ($1.1, $1.0.project.name) }
        let active = cards.filter { $0.1 < 5 }.map { $0.0 }
        let quiet = cards.filter { $0.1 == 5 }.map { $0.0 }
        return BridgeFleetSelection(active: Array(active.prefix(cap)), quiet: quiet,
                                    hiddenActive: max(0, active.count - cap))
    }
}
