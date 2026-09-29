import XCTest
@testable import CommandemMenuBar

final class ConversationLanguageTests: XCTestCase {
    func testCollaborationSurfacesHaveDistinctIconsAndProviderNeutralLabels() {
        let icons = [
            ConversationLanguage.commentsIcon,
            ConversationLanguage.roadmapHistoryIcon,
            ConversationLanguage.workInChatIcon,
            ConversationLanguage.boardMessageIcon,
            ConversationLanguage.privateNotesIcon,
            ConversationLanguage.trackerIcon,
        ]
        XCTAssertEqual(Set(icons).count, icons.count,
                       "Comments, history, Chat, handoffs, Notes, and tracker links must scan differently")

        let labels = [
            ConversationLanguage.comments,
            ConversationLanguage.roadmapHistory,
            ConversationLanguage.workInChat,
            ConversationLanguage.boardMessages,
            ConversationLanguage.privateNotes,
            ConversationLanguage.tracker,
        ].joined(separator: " ").lowercased()
        for provider in ["github", "claude", "codex", "gemini"] {
            XCTAssertFalse(labels.contains(provider), "generic collaboration UI named provider \(provider)")
        }
    }

    func testPersistedHomeModeUsesWorkInChatAsItsDisplayName() {
        XCTAssertEqual(HomeCommandBar.Mode.message.rawValue, "Message a project",
                       "existing SceneStorage values must keep decoding")
        XCTAssertEqual(HomeCommandBar.Mode.message.displayName,
                       ConversationLanguage.workInChat)
    }
}
