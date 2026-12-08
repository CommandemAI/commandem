import Foundation

/// What the Reload Tab and Reopen Closed Tab menu items must be (Mission
/// m-09da4bf0, t-c903f44a). The two titles are the product contract; the
/// check compares them with the items the app really offers: the File item
/// (`ReopenClosedTab.title`) and the chat tab's context menu actions.
/// A renamed or missing item shows up in `Verdict.missing`.
enum ReloadReopenMenu {
    static let reopenTitle = "Reopen Closed Tab"
    static let reloadTitle = "Reload Tab"
    static let expected = [reopenTitle, reloadTitle]

    /// Expected items the app does not offer yet (t-21e41f46 builds the Reload
    /// Tab item). Each entry is a disclosed gap, never silent: the test fails
    /// when an item listed here has shipped, so the entry must be removed.
    static let notBuiltYet: Set<String> = [reloadTitle]

    struct Verdict: Equatable {
        var missing: [String]
        var pending: [String]
    }

    /// Titles the app offers today, from the real sources.
    @MainActor
    static func presentTitles() -> [String] {
        let noop: () -> Void = {}
        let tabMenu = ChatTabContextMenu.actions(
            moveLeft: noop, moveRight: noop, moveToOtherPane: noop, close: noop,
            copyName: noop, renameName: noop, renameCaption: noop).map(\.title)
        return [ReopenClosedTab.title] + tabMenu
    }

    static func evaluate(present: [String]) -> Verdict {
        var verdict = Verdict(missing: [], pending: [])
        for title in expected where !present.contains(title) {
            if notBuiltYet.contains(title) { verdict.pending.append(title) } else { verdict.missing.append(title) }
        }
        return verdict
    }
}
