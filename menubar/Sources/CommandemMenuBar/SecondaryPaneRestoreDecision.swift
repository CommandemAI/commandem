import Foundation

/// Decides how a persisted project pane participates in the next launch.
///
/// Same-project panes used to be discarded wholesale because they could be an
/// invisible pin that stopped following sidebar selection. Pane-scoped chats
/// changed that contract: a secondary Chat tab is now a deliberate independent
/// conversation and can safely follow selection. Keeping this decision pure
/// also lets the first-frame split reservation mirror the eventual restore.
enum SecondaryPaneRestoreDecision {
    enum Action: Equatable {
        case restoreFollowingSelection
        case restorePinned
        case discard
    }

    static func decide(pinnedProject: String, primaryProject: String?,
                       projectExists: Bool, defaultSecondPane: String,
                       savedSecondaryIsChat: Bool) -> Action {
        guard projectExists else { return .discard }
        if pinnedProject != primaryProject { return .restorePinned }
        if defaultSecondPane == "none" || savedSecondaryIsChat {
            return .restoreFollowingSelection
        }
        return .discard
    }
}
