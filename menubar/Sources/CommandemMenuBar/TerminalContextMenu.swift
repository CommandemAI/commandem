import AppKit
import SwiftTerm

// SwiftTerm 1.13.0 supplies these responder actions, but no menu constructor.
// Do not synthesize shell input or replace terminal selection behavior.
class CommandemTerminalMenuView: LocalProcessTerminalView {
    // Registry installs an exact view/session membership check. A detached or
    // closed session must not receive an action from a retained opened menu.
    var contextMenuIsCurrent: () -> Bool = { false }

    /// Set by the registry. Instrument for the "huge gap above the prompt"
    /// report: one line per frame change with the grid SwiftTerm believes it
    /// has against the pane, so a rows/height mismatch is visible in the log.
    var traceLabel = ""
    override func setFrameSize(_ newSize: NSSize) {
        super.setFrameSize(newSize)
        guard !traceLabel.isEmpty else { return }
        let t = getTerminal()
        ChatTrace.note("TERM-RESIZE \(traceLabel) frame=\(Int(newSize.width))x\(Int(newSize.height)) grid=\(t.cols)x\(t.rows)")
    }

    override func menu(for event: NSEvent) -> NSMenu? {
        augmentContextMenu(super.menu(for: event) ?? NSMenu())
    }

    func contextMenuEntries() -> [ContextMenuEntry<TerminalMenuActionID>] {
        TerminalMenuActions.entries(validate: { [weak self] id in
            self?.admits(id) == true
        }, perform: { [weak self] id in
            guard let self, self.admits(id) else { return }
            let sender = Self.responderItem(id)
            switch id {
            case .copy: self.copy(sender)
            case .paste: self.paste(sender)
            case .selectAll: self.selectAll(sender)
            case .find: self.performTextFinderAction(sender)
            }
        })
    }

    // Internal for a native menu-construction fixture. Never opens/tracks a
    // menu, changes the first responder, or starts a process.
    func augmentContextMenu(_ menu: NSMenu) -> NSMenu {
        // NSView can return the same inherited menu on repeated requests.
        // Refresh only our own rows, preserving native items and submenus.
        let owned = Set(TerminalMenuActionID.allCases.map(\.menuIdentifier) + ["terminal.menu.separator"])
        for item in menu.items where item.identifier.map({ owned.contains($0.rawValue) }) == true {
            menu.removeItem(item)
        }
        let additions = contextMenuEntries().filter { entry in
            guard case .action(let action) = entry else { return true }
            let native = Self.responderItem(action.id)
            return !menu.items.contains { $0.action == native.action && $0.tag == native.tag }
        }
        if !additions.isEmpty && !menu.items.isEmpty {
            let separator = NSMenuItem.separator()
            separator.identifier = NSUserInterfaceItemIdentifier("terminal.menu.separator")
            menu.addItem(separator)
        }
        ContextMenuPresentation.append(additions, to: menu)
        return menu
    }

    private func admits(_ id: TerminalMenuActionID) -> Bool {
        contextMenuIsCurrent() && window != nil && validateUserInterfaceItem(Self.responderItem(id))
    }

    private static func responderItem(_ id: TerminalMenuActionID) -> NSMenuItem {
        let selector: Selector
        switch id {
        case .copy: selector = #selector(TerminalView.copy(_:))
        case .paste: selector = #selector(TerminalView.paste(_:))
        case .selectAll: selector = #selector(TerminalView.selectAll(_:))
        case .find: selector = #selector(TerminalView.performTextFinderAction(_:))
        }
        let item = NSMenuItem(title: "", action: selector, keyEquivalent: "")
        if id == .find { item.tag = NSTextFinder.Action.showFindInterface.rawValue }
        return item
    }
}
