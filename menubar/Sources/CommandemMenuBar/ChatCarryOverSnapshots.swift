#if DEBUG
import AppKit
import SwiftUI

enum ChatCarryOverSnapshotCatalog {
    static let cases = ["notice", "choice", "settings", "narrow"]
    static var names: [String] {
        cases.flatMap { name in ["light", "dark"].map { "carry-over-\(name)-\($0).png" } }
    }
}

extension Snapshot {
    /// Synthetic data only: the carry-over notice with and without its action,
    /// and the Settings control over a fixture model (no CLI is run).
    static func renderCarryOverSamples(into dir: String) {
        for dark in [false, true] {
            for name in ChatCarryOverSnapshotCatalog.cases {
                shot("carry-over-\(name)-\(dark ? "dark" : "light")", into: dir,
                     size: CGSize(width: name == "narrow" ? 280 : 560,
                            height: name == "settings" ? 190 : (name == "narrow" ? 190 : 70))) {
                    VStack(alignment: .leading, spacing: 8) {
                        switch name {
                        case "notice":
                            ChatNoticeBanner(
                                notice: ChatNoticeOccurrence(
                                    text: "Continued from your \"console\" session (412 messages). Copied to \"share\"; the original stays under \"console\" as a backup.",
                                    category: ChatCarryOverVocab.noticeCategory),
                                onDismiss: {}, onStartFresh: {})
                        case "choice":
                            ChatNoticeBanner(
                                notice: ChatNoticeOccurrence(
                                    text: "This session exists under more than one account (\"console\", \"share\") with different content, so I did not guess which to carry. Switch the tab to the account you used for it, or keep chatting here in a new session.",
                                    category: ChatCarryOverVocab.choiceCategory),
                                onDismiss: {}, onStartFresh: {})
                        case "narrow":
                            // The Details popover of a long notice at a narrow panel
                            // width: it must wrap inside the box, never run past it.
                            ChatNoticeBanner(
                                notice: ChatNoticeOccurrence(
                                    text: "Started with context from project memory (6 files: project_phase46_diff_wedge.md, feedback_fully_permissive_chat_posture.md, project_capstone_experiments.md) and the project handoff note (just now) and 2 recent sessions (share-scarcrux-com, just now, share-scarcrux-com, 2h ago)."),
                                onDismiss: {})
                        default:
                            ChatCarryOverSettings(commandemPath: nil)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(8)
                    .preferredColorScheme(dark ? .dark : .light)
                }
            }
        }
    }
}
#endif
