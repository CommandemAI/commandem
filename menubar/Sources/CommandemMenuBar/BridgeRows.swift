import Foundation

// Row models for the Bridge document (build order 18, slice B2). Plain values,
// Equatable over data only: no closures, so a row can be compared and cached.

/// One action the document can carry as a link run. `confirm` marks the actions
/// that spend, stop work or discard it: the host shows its existing confirmation
/// for those; the document itself only emits the link.
struct BridgeAction: Equatable {
    enum Verb: String, Equatable, CaseIterable {
        case open, debrief, approve, taskOnly, reviewedMatrix, cancelContext
        case allow, deny, stop, retry, retryOtherAccount
        case runCheck, checkNow, fix, goTo, nudge, showError
        case diff, merge, reject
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
}
