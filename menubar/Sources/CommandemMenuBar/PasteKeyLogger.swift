import AppKit

// Trigger: since the 2026-12-10 07:59 ET relaunch, Cmd-V in the Admiral
// composer never reaches ComposerTextView.paste (no COMPOSER-ATTACH line),
// while MOUSE-HIT shows the composer as first responder. Instrument, not fix:
// each Cmd-V keyDown logs one PASTE-KEY line naming who would handle paste:.
// It observes only: the event is returned unchanged, nothing is performed, and
// the pasteboard is read for changeCount and type identifiers, never contents.
enum PasteKeyLogger {
    struct Snapshot: Equatable {
        var responder: String?
        var keyWindow: String?
        var menuItem: String?
        var menuAction: String?
        var menuTarget: String?
        var actionTarget: String?
        var validated: Bool?
        var changeCount: Int
        var types: [String]
    }

    static func line(_ s: Snapshot) -> String {
        let item = s.menuItem.map { "\"\($0)\"" } ?? "none"
        return "PASTE-KEY responder=\(s.responder ?? "none") key_window=\(s.keyWindow ?? "none") "
            + "menu_item=\(item) menu_action=\(s.menuAction ?? "none") menu_target=\(s.menuTarget ?? "none") "
            + "paste_target=\(s.actionTarget ?? "none") paste_valid=\(s.validated.map { String($0) } ?? "-") "
            + "change=\(s.changeCount) types=[\(s.types.joined(separator: ","))]"
    }

    private static var monitor: Any?

    private static func className(_ o: Any?) -> String? { o.map { String(describing: type(of: $0)) } }

    /// The main-menu item bound to Cmd-V, found by walking the menu (no
    /// performKeyEquivalent, which would fire the action).
    private static func pasteMenuItem(_ menu: NSMenu?) -> NSMenuItem? {
        guard let menu else { return nil }
        for item in menu.items {
            if item.keyEquivalent == "v",
               item.keyEquivalentModifierMask.intersection(.deviceIndependentFlagsMask) == .command { return item }
            if let found = pasteMenuItem(item.submenu) { return found }
        }
        return nil
    }

    @MainActor static func snapshot(window: NSWindow?) -> Snapshot {
        let item = pasteMenuItem(NSApp.mainMenu)
        let action = #selector(NSText.paste(_:))
        let target = NSApp.target(forAction: action, to: nil, from: item)
        var valid: Bool?
        if let item, let v = target as? NSMenuItemValidation { valid = v.validateMenuItem(item) }
        else if let item, let v = target as? NSUserInterfaceValidations { valid = v.validateUserInterfaceItem(item) }
        else if target != nil { valid = true }
        let board = NSPasteboard.general
        return Snapshot(
            responder: className(NSApp.keyWindow?.firstResponder ?? window?.firstResponder),
            keyWindow: className(NSApp.keyWindow),
            menuItem: item?.title, menuAction: item?.action.map(NSStringFromSelector),
            menuTarget: item.map { className($0.target) ?? "nil" },
            actionTarget: className(target), validated: valid,
            changeCount: board.changeCount, types: (board.types ?? []).map(\.rawValue))
    }

    /// Installed once at launch next to MouseHitLogger.
    @MainActor static func install() {
        guard monitor == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            let mods = event.modifierFlags.intersection(.deviceIndependentFlagsMask)
            if mods == .command, event.charactersIgnoringModifiers?.lowercased() == "v" {
                MainActor.assumeIsolated { ChatTrace.note(line(snapshot(window: event.window))) }
            }
            return event
        }
    }
}
