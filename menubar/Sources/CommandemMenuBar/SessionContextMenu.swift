/// Session-history row operations only. Copy Summary as JSON retains the existing
/// selected summary callback; it does not fetch or export a session transcript.
/// Session/provider/account identity stays captured by the canonical owner.
enum SessionContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case resumeInChat
        case copySessionID
        case copySummaryJSON

        var menuIdentifier: String { "session.context." + rawValue }
    }

    struct Capabilities {
        let disabledReasons: [Action: String]

        init(disabledReasons: [Action: String] = [:]) {
            self.disabledReasons = disabledReasons
        }
    }

    static func entries(capabilities: Capabilities = .init(),
                        dispatch: @escaping (Action) -> Void) -> [ContextMenuEntry<Action>] {
        func row(_ action: Action, _ title: String) -> ContextMenuEntry<Action> {
            .action(ContextMenuAction(id: action, title: title,
                                      disabledReason: capabilities.disabledReasons[action]) {
                dispatch(action)
            })
        }
        return [
            row(.resumeInChat, "Resume in Chat"),
            .separator,
            row(.copySessionID, "Copy Session ID"),
            row(.copySummaryJSON, "Copy Summary as JSON")
        ]
    }
}
