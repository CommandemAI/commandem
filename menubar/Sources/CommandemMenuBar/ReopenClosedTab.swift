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

    /// What "Reopen Closed Tab" brings back, newest close first.
    enum Target: Equatable { case chatTab, admiralPanel }

    /// The Admiral is a side panel, not a tab, so the tab store never sees it
    /// close. Its close time is kept here, in memory, for the same 30 minutes.
    @MainActor private static var admiralClosedAt: Date?
    static let window: TimeInterval = 1800

    @MainActor
    static func noteAdmiralPanelClosed(now: Date = Date()) { admiralClosedAt = now }

    @MainActor
    static func resetAdmiralForTesting() { admiralClosedAt = nil }

    @MainActor
    static func target(pane: String, now: Date = Date()) -> Target? {
        let panel = admiralClosedAt.flatMap { now.timeIntervalSince($0) < window ? $0 : nil }
        let tab = ChatTabStore.lastClosureDate(in: pane, now: now)
        switch (tab, panel) {
        case (nil, nil): return nil
        case (.some, nil): return .chatTab
        case (nil, .some): return .admiralPanel
        case let (t?, p?): return p >= t ? .admiralPanel : .chatTab
        }
    }

    /// Marks the Admiral panel as reopened (it is open again, nothing to redo).
    @MainActor
    static func consumeAdmiralPanel() { admiralClosedAt = nil }

    /// nil when a tab or the Admiral panel can be reopened in `pane`.
    @MainActor
    static func disabledReason(pane: String) -> String? {
        target(pane: pane) == nil ? noneReason : nil
    }
}
