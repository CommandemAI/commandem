/// Chat-tab move, close and permanent-name copy choices. The tab owner supplies captured
/// callbacks; this factory has no tab identity, selection or close policy.
enum ChatTabContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case moveLeft
        case moveRight
        case moveToOtherPane
        case close
        case copyName
        case renameName
        case renameCaption

        var menuIdentifier: String { "chat.tab.context." + rawValue }
    }

    /// Missing callbacks retain the current omission rule. Disabled reasons
    /// can only restrict a supplied operation, never manufacture support.
    static func actions(moveLeft: (() -> Void)?, moveRight: (() -> Void)?,
                        moveToOtherPane: (() -> Void)?, close: (() -> Void)? = nil,
                        copyName: (() -> Void)? = nil,
                        renameName: (() -> Void)? = nil,
                        renameCaption: (() -> Void)? = nil,
                        disabledReasons: [Action: String] = [:]) -> [ContextMenuAction<Action>] {
        let choices: [(Action, String, (() -> Void)?)] = [
            (.moveLeft, "Move Left", moveLeft),
            (.moveRight, "Move Right", moveRight),
            (.moveToOtherPane, "Move to Other Pane", moveToOtherPane),
            (.close, "Close", close),
            (.copyName, "Copy @name", copyName),
            (.renameName, "Rename @name…", renameName),
            (.renameCaption, "Rename Tab…", renameCaption)
        ]
        return choices.compactMap { id, title, callback in
            guard let callback else { return nil }
            return ContextMenuAction(id: id, title: title,
                                     disabledReason: disabledReasons[id], action: callback)
        }
    }
}
