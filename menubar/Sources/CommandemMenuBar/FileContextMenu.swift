/// The existing file/sidebar/search row actions, in their existing order.
/// Targets and operations stay in the caller's canonical callbacks: this
/// factory never receives a path, match text, line number or working directory.
enum FileContextMenu {
    enum Action: String, CaseIterable, ContextMenuActionID {
        case openInVSCode
        case revealInFinder
        case copyPath
        case copyPathLine
        case copyMatchText

        var menuIdentifier: String { "file.context." + rawValue }
    }

    enum Surface: CaseIterable {
        case files
        case sidebar
        case searchResult
    }

    /// A bounded presentation snapshot supplied by the existing owner. The
    /// factory does not discover support or infer admission from path contents.
    /// An absent reason retains the existing enabled behavior. Unsupported
    /// operations are omitted by the surface's fixed action list below.
    struct Capabilities {
        let disabledReasons: [Action: String]

        init(disabledReasons: [Action: String] = [:]) {
            self.disabledReasons = disabledReasons
        }
    }

    static func entries(for surface: Surface, capabilities: Capabilities = .init(),
                        dispatch: @escaping (Action) -> Void) -> [ContextMenuEntry<Action>] {
        let rows: [(Action, String)]
        switch surface {
        case .files, .sidebar:
            rows = [
                (.openInVSCode, "Open in VS Code"),
                (.revealInFinder, "Reveal in Finder"),
                (.copyPath, "Copy Path")
            ]
        case .searchResult:
            rows = [
                (.openInVSCode, "Open in VS Code"),
                (.copyPath, "Copy path"),
                (.copyPathLine, "Copy path:line"),
                (.copyMatchText, "Copy match text"),
                (.revealInFinder, "Reveal in Finder")
            ]
        }
        return rows.map { action, title in
            .action(ContextMenuAction(id: action, title: title,
                                      disabledReason: capabilities.disabledReasons[action]) {
                dispatch(action)
            })
        }
    }
}
