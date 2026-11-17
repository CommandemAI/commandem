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
}
