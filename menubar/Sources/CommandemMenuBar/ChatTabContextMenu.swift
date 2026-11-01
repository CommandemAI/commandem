/// Existing chat-tab move choices only. The tab owner resolves callbacks at
/// the entry point; this factory has no tab identity, selection or lifecycle.
enum ChatTabContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case moveLeft
        case moveRight
        case moveToOtherPane

        var menuIdentifier: String { "chat.tab.context." + rawValue }
    }

    /// Missing callbacks retain the current omission rule. Disabled reasons
    /// can only restrict a supplied operation, never manufacture support.
    static func actions(moveLeft: (() -> Void)?, moveRight: (() -> Void)?,
                        moveToOtherPane: (() -> Void)?,
                        disabledReasons: [Action: String] = [:]) -> [ContextMenuAction<Action>] {
        let choices: [(Action, String, (() -> Void)?)] = [
            (.moveLeft, "Move Left", moveLeft),
            (.moveRight, "Move Right", moveRight),
            (.moveToOtherPane, "Move to Other Pane", moveToOtherPane)
        ]
        return choices.compactMap { id, title, callback in
            guard let callback else { return nil }
            return ContextMenuAction(id: id, title: title,
                                     disabledReason: disabledReasons[id], action: callback)
        }
    }
}
