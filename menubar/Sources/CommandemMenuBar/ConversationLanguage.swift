import Foundation

/// User-facing vocabulary for the product's distinct collaboration surfaces.
/// Keeping the labels and symbols together prevents a local comment, a stored
/// roadmap event, or an addressed handoff from looking like agent Chat.
enum ConversationLanguage {
    static let comments = "Comments"
    // Was "text.bubble": still bubble-SHAPED, so at icon-only toolbar size it
    // read as a second chat icon right next to ProjectTabBar's own
    // bubble.left.and.bubble.right (owner, 2026-10-06: "kinda redundant").
    // "note.text" (the obvious non-bubble choice) is already privateNotesIcon
    // below -- this app's own distinct-icons rule rules it out here.
    static let commentsIcon = "square.and.pencil"

    static let roadmapHistory = "Roadmap history"
    static let roadmapHistoryIcon = "clock.arrow.circlepath"

    static let workInChat = "Work in Chat"
    static let workInChatIcon = "bubble.left.and.text.bubble.right"

    static let boardMessages = "Board Messages"
    static let boardMessageIcon = "paperplane"

    static let privateNotes = "Private Notes"
    static let privateNotesIcon = "note.text"

    static let tracker = "Tracker"
    static let trackerIcon = "link"
}
