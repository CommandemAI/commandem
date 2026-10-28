// Behavior-preserving eligibility instrument for the legacy header siblings.
// Pure bounded status work only; not the one-row facade or an action router.
enum ChatNoticeHeaderEligibility {
    enum Source: CaseIterable, Equatable, Sendable {
        case flaggedRefusal, restoredUnsent, interrupted, pendingPeerNote
        case privacyIssue, privacyOverride, reconnect, limitResume, quotaHold, error, generic
        case headroom, vscode
    }

    struct Input: Equatable, Sendable {
        var flaggedRefusal = false
        var restoredUnsent = false
        var interrupted = false
        var pendingPeerNote = false
        var privacyIssue = false
        var privacyOverride = false
        var reconnect = false
        // A typed follow-up already owns a pending post-limit resume; it
        // REPLACES the quota row (ChatLimitResumeCard's own doc comment),
        // not an independent sibling.
        var limitResume = false
        var quotaHold = false
        var error = false
        var generic = false
        var headroom = false
        var vscode = false
    }

    // Preserve independent siblings and the original local exclusive chain.
    // An active quota hold (or a pending limit resume, which replaces it)
    // suppresses headroom even if reconnect masks its row.
    static func legacySources(_ input: Input) -> [Source] {
        var sources: [Source] = []
        if input.flaggedRefusal { sources.append(.flaggedRefusal) }
        if input.restoredUnsent { sources.append(.restoredUnsent) }
        if input.interrupted { sources.append(.interrupted) }
        if input.pendingPeerNote { sources.append(.pendingPeerNote) }
        if input.privacyIssue { sources.append(.privacyIssue) }
        if input.privacyOverride { sources.append(.privacyOverride) }
        if input.reconnect {
            sources.append(.reconnect)
        } else if input.limitResume {
            sources.append(.limitResume)
        } else if input.quotaHold {
            sources.append(.quotaHold)
        } else if input.error {
            sources.append(.error)
        } else if input.generic {
            sources.append(.generic)
        }
        if !input.quotaHold && !input.limitResume && input.headroom { sources.append(.headroom) }
        if input.vscode { sources.append(.vscode) }
        return sources
    }
}
