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
        case newFile
        case newFolder
        case rename
        case moveToTrash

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
        case .files:
            rows = [
                (.openInVSCode, "Open in VS Code"),
                (.revealInFinder, FileReveal.revealTitle),
                (.copyPath, "Copy Path")
            ]
        case .sidebar:
            // The sidebar tree also edits: new items, rename, Trash. Separators
            // keep the destructive row apart from the legacy three.
            let legacy: [(Action, String)] = [
                (.openInVSCode, "Open in VS Code"),
                (.revealInFinder, FileReveal.revealTitle),
                (.copyPath, "Copy Path")
            ]
            var entries = legacy.map { entry($0.0, $0.1, capabilities, dispatch) }
            entries.append(.separator)
            entries += [(Action.newFile, "New File"), (.newFolder, "New Folder")]
                .map { entry($0.0, $0.1, capabilities, dispatch) }
            entries.append(.separator)
            entries += [(Action.rename, "Rename"), (.moveToTrash, "Move to Trash")]
                .map { entry($0.0, $0.1, capabilities, dispatch) }
            return entries
        case .searchResult:
            rows = [
                (.openInVSCode, "Open in VS Code"),
                (.revealInFinder, FileReveal.revealTitle),
                (.copyPath, "Copy Path"),
                (.copyPathLine, "Copy Path:Line"),
                (.copyMatchText, "Copy Match Text")
            ]
        }
        return rows.map { entry($0.0, $0.1, capabilities, dispatch) }
    }

    private static func entry(_ action: Action, _ title: String, _ capabilities: Capabilities,
                              _ dispatch: @escaping (Action) -> Void) -> ContextMenuEntry<Action> {
        .action(ContextMenuAction(id: action, title: title,
                                  disabledReason: capabilities.disabledReasons[action]) {
            dispatch(action)
        })
    }
}
