import AppKit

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
        case openInTerminal

        var menuIdentifier: String { "chat.tab.context." + rawValue }
    }

    /// Missing callbacks retain the current omission rule. Disabled reasons
    /// can only restrict a supplied operation, never manufacture support.
    static func actions(moveLeft: (() -> Void)?, moveRight: (() -> Void)?,
                        moveToOtherPane: (() -> Void)?, close: (() -> Void)? = nil,
                        copyName: (() -> Void)? = nil,
                        renameName: (() -> Void)? = nil,
                        renameCaption: (() -> Void)? = nil,
                        openInTerminal: (() -> Void)? = nil,
                        disabledReasons: [Action: String] = [:]) -> [ContextMenuAction<Action>] {
        let choices: [(Action, String, (() -> Void)?)] = [
            (.moveLeft, "Move Left", moveLeft),
            (.moveRight, "Move Right", moveRight),
            (.moveToOtherPane, "Move to Other Pane", moveToOtherPane),
            (.close, "Close", close),
            (.copyName, "Copy @name", copyName),
            (.renameName, "Rename @name…", renameName),
            (.renameCaption, "Rename Tab…", renameCaption),
            (.openInTerminal, "Open in Terminal", openInTerminal)
        ]
        return choices.compactMap { id, title, callback in
            guard let callback else { return nil }
            return ContextMenuAction(id: id, title: title,
                                     disabledReason: disabledReasons[id], action: callback)
        }
    }

    /// Terminal.app's bundle id; opened by NSWorkspace with the folder URL (no AppleScript).
    static let terminalBundleID = "com.apple.Terminal"

    /// The folder to open, or nil when the tab has no existing directory.
    static func terminalFolder(path: String?) -> URL? {
        guard let path, !path.isEmpty else { return nil }
        var isDir: ObjCBool = false
        guard FileManager.default.fileExists(atPath: path, isDirectory: &isDir), isDir.boolValue
        else { return nil }
        return URL(fileURLWithPath: path, isDirectory: true)
    }

    /// Opens Terminal.app at `folder`. `activates` is false so a scripted run never
    /// takes focus; a real click passes true through the caller.
    @MainActor
    static func openInTerminal(folder: URL, activates: Bool = true) {
        guard let app = NSWorkspace.shared.urlForApplication(withBundleIdentifier: terminalBundleID)
        else { return }
        let config = NSWorkspace.OpenConfiguration()
        config.activates = activates
        NSWorkspace.shared.open([folder], withApplicationAt: app, configuration: config)
    }
}
