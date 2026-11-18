import Foundation

/// Whether the "Set up <agent> for this chat" card may show. The card means
/// only "this chat object is empty"; a tab that has a recorded live session
/// but has not been started since a relaunch is empty too, and must not be
/// told to set up. Pure: reads the recorded session id from preferences, once.
enum ChatSetupCardEligibility {
    static func isEligible(project: String, agent: String, preferenceKey: String?,
                           hasMessages: Bool, loading: Bool, busy: Bool,
                           dismissed: Bool) -> Bool {
        guard !hasMessages, !loading, !busy, !dismissed else { return false }
        let key = (preferenceKey?.isEmpty == false) ? preferenceKey : nil
        return ChatLiveSessionPrefs.id(for: project, agent: agent, preferenceKey: key) == nil
    }

    /// The pane's setup-card decision: reconnecting after a relaunch wins, then
    /// eligibility. Same truth table as `ChatBlankState.resolve(...) == .setupCard`
    /// (pinned by a test), written as an early return because the enum-compare
    /// form crashed the Swift 6.4.2 release optimizer (SimplifyCFG) in the pane.
    static func showsCard(reconnecting: Bool, eligible: () -> Bool) -> Bool {
        if reconnecting { return false }
        return eligible()
    }
}
