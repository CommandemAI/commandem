import Foundation

/// The File-menu "Reopen Closed Tab" item, as a pure model. The store
/// (`ChatTabStore.undoClose`) already restores the closed tab with its
/// account, model, effort, mode and conversation for every agent, newest
/// first, for 30 minutes; this names the item and says when it has nothing to
/// reopen. Product label only: the key-binding id `undoClosedTab` and the
/// command `chatTab:undoClose` are stored by users and stay.
enum ReopenClosedTab {
    static let title = "Reopen Closed Tab"
    static let keyBindingTitle = "Reopen closed tab"
    static let noneReason = "No recently closed tab"

    /// nil when a tab can be reopened in `pane`.
    @MainActor
    static func disabledReason(pane: String) -> String? {
        ChatTabStore.canUndoClose(in: pane) ? nil : noneReason
    }
}
