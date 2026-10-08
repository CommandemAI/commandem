import SwiftUI

/// Automatic transcript activity is distinct from opening a conversation and
/// explicitly pressing Latest or finding a message. Those navigation actions
/// remain available in every mode.
enum ChatAutoScrollMode: String, CaseIterable, Identifiable {
    case always
    case atBottomOnly
    case never

    var id: String { rawValue }
    var title: String {
        switch self {
        case .always: "Always"
        case .atBottomOnly: "Only when at bottom"
        case .never: "Never"
        }
    }

    func followsActivity(wasAtBottom: Bool) -> Bool {
        switch self {
        case .always: true
        case .atBottomOnly: wasAtBottom
        case .never: false
        }
    }

    /// Fallback count enrollment, shared with its queue-policy controls.
    /// Opening/replay is navigation; a local send keeps the historical default
    /// jump. Neither exception lets automatic activity follow under Never.
    func followsFallbackCount(opening: Bool, ownSend: Bool, wasAtBottom: Bool) -> Bool {
        opening || (self != .never && ownSend) || followsActivity(wasAtBottom: wasAtBottom)
    }
}

enum ChatAutoScrollPrefs {
    static let key = "commandem.chatAutoScroll"
    static let defaultMode = ChatAutoScrollMode.atBottomOnly

    static func mode(in defaults: UserDefaults = .standard) -> ChatAutoScrollMode {
        defaults.string(forKey: key).flatMap(ChatAutoScrollMode.init(rawValue:)) ?? defaultMode
    }
}

/// Explicit pane navigation, independent of provider restart bookkeeping.
/// Model/account changes and a clearing/restored runtime session ID do not
/// denote a new presentation while the selected conversation stays the same.
struct ChatTranscriptPresentationIdentity: Equatable {
    let project: String
    let provider: String
    let selection: SessionPick
    let reloadNonce: Int
    /// The chat namespace (Mission 662). Two fresh chat tabs on the same
    /// project and provider are otherwise identical, so an explicit tab
    /// switch must change this to reset the reader. Empty for pane keys,
    /// keeping single-tab identities unchanged.
    var paneKey: String = ""
}
