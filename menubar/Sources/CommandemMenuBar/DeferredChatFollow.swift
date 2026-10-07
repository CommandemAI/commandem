import Foundation

/// Enqueue eligibility is decided by the transcript. A later preference
/// change to Never revokes automatic activity, not opening/replay navigation.
@MainActor
enum DeferredChatFollow {
    static func deliver(openingConversation: Bool = false,
                        in defaults: UserDefaults = .standard,
                        _ action: () -> Void) {
        guard openingConversation || ChatAutoScrollPrefs.mode(in: defaults) != .never else { return }
        action()
    }
}
