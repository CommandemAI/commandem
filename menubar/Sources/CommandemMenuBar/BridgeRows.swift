import Foundation

// Row models for the Bridge document (build order 18, slice B2). Plain values,
// Equatable over data only: no closures, so a row can be compared and cached.

/// One action the document can carry as a link run. `confirm` marks the actions
/// that spend, stop work or discard it: the host shows its existing confirmation
/// for those; the document itself only emits the link.
struct BridgeAction: Equatable {
    enum Verb: String, Equatable, CaseIterable {
        case open, openChat, debrief, approve, taskOnly, reviewedMatrix, cancelContext
        case allow, deny, stop, retry, retryOtherAccount
        case runCheck, checkNow, fix, goTo, nudge, showError
        case diff, merge, reject
        /// Open the Inbox approval record for a tool call (no decision is made here).
        case reviewApproval
        case reviewPrivacyRecovery
        /// Squadron stop actions. Targets are `<squadron id>/<member id>` and `<squadron id>`.
        case stopMember, stopSquadron
        case pauseSquadronQueue, resumeSquadronQueue
        case openSquadronChat, openSquadronWorkbench, closeSquadron
        /// Admiral's Guard click or shortcut: focus the member's EXISTING chat tab, never create one.
        case focusGuardMember
    }
    let verb: Verb
    let targetID: String
    let label: String
    var confirm: Bool = false
}

struct BridgeRow: Equatable, Identifiable {
    enum Kind: String, Equatable {
        case waitingPlan, waitingContext, waitingTool, waitingFailed, waitingStalled, waitingBlocked
        case troubleCheck, troubleSite, troubleQuota, troubleOutpost
        case running, queued, squadron
    }
    let id: String
    let kind: Kind
    let project: String
    /// Raw task or summary. The builder clips it; the plan never shortens text.
    let headline: String
    var detail: String = ""
    /// Raw RFC3339 stamp, or nil when the source gave none (the doc prints "age unknown").
    var stamp: String? = nil
    /// Signal id this run exists to fix ("for: <signal summary>"), when Go linked one.
    var forSignal: String? = nil
    var node: String? = nil
    var phase: String? = nil
    var fixState: String? = nil
    var actions: [BridgeAction] = []
    /// Pre-formatted age from the needs-you list, when that is where the row came from.
    var ageLabel: String? = nil
    /// The summary of the signal `forSignal` names, when that signal is still in the snapshot.
    var forSummary: String? = nil
    /// Title of the squadron this run belongs to, when it is a member's run.
    var squadronTitle: String? = nil
    /// Run rows only: the engine, model and account `queue --json` reported. nil = not reported.
    var agent: String? = nil
    var model: String? = nil
    var account: String? = nil
}

/// One member as the Bridge lays it out. `run` is the member's own run when one
/// was folded out of Running, so it appears exactly once.
struct BridgeSquadronMember: Equatable, Identifiable {
    let member: SquadronMemberJSON
    var run: AgentRunJSON? = nil
    var actions: [BridgeAction] = []
    /// "Skipper (claude-4)" when the member has a profile; nil keeps the bare id.
    var displayName: String? = nil
    /// The profile's full tag set, for hover where a surface can show one.
    var tagHelp: String? = nil
    var id: String { member.id }
}

/// One squadron: header facts plus every member that has not been dismissed. A
/// stale or dead member is never dropped.
struct BridgeSquadron: Equatable, Identifiable {
    let id: String
    let title: String
    let project: String
    var missionRef: String? = nil
    var coordinator: String? = nil
    var createdAt: String? = nil
    var summary: SquadronSummaryJSON = SquadronSummaryJSON()
    var overlaps: [SquadronOverlapJSON] = []
    var coordinatorSilent: String? = nil
    var members: [BridgeSquadronMember] = []
    var overlapFiles: [SquadronOverlapFileJSON] = []
    var landingOrder: [SquadronLandingStepJSON] = []
    var stopAll: BridgeAction? = nil
    var queue: SquadronQueueJSON? = nil
    var plannedTasks: [SquadronPlannedTaskJSON] = []
    var queueAction: BridgeAction? = nil
}

struct SquadronProgressSegment: Equatable {
    let status: SquadronMemberStatusVocab
    let count: Int
    var stale: Int = 0
    var dead: Int = 0
}

extension BridgeSquadron {
    var progressSegments: [SquadronProgressSegment] {
        let counts: [(SquadronMemberStatusVocab, Int)] = [
            (.running, summary.running), (.waitingBuildSlot, summary.waiting_build_slot),
            (.waitingOwner, summary.waiting_owner), (.blocked, summary.blocked),
            (.done, summary.done), (.stopped, summary.stopped),
        ]
        let membersByStatus = Dictionary(grouping: members.filter { $0.member.dismissed != true },
                                         by: { $0.member.statusVocab })
        return counts.compactMap { status, count in
            guard count > 0 else { return nil }
            let entries = membersByStatus[status] ?? []
            let dead = min(count, entries.count { $0.member.stalenessVocab == .dead })
            let stale = min(count - dead, entries.count { $0.member.stalenessVocab == .stale })
            return SquadronProgressSegment(status: status, count: count, stale: stale, dead: dead)
        }
    }
}
