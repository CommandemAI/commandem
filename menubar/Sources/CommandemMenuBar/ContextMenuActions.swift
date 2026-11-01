import AppKit
import SwiftUI

/// IDs describe an operation, never the selected text, path or credential.
/// Each surface supplies its own small enum rather than sharing policy here.
protocol ContextMenuActionID: Hashable {
    var menuIdentifier: String { get }
}

/// Presentation is a snapshot. The supplied callback remains the canonical
/// owner's action, including its action-time target/admission checks.
struct ContextMenuAction<ID: ContextMenuActionID> {
    let id: ID
    let title: String
    var checked: Bool?
    var disabledReason: String?
    private let action: () -> Void

    init(id: ID, title: String, checked: Bool? = nil,
         disabledReason: String? = nil, action: @escaping () -> Void) {
        self.id = id
        self.title = title
        self.checked = checked
        self.disabledReason = disabledReason
        self.action = action
    }

    var isEnabled: Bool { disabledReason == nil }

    func perform() {
        guard isEnabled else { return }
        action()
    }
}

indirect enum ContextMenuEntry<ID: ContextMenuActionID> {
    case action(ContextMenuAction<ID>)
    case submenu(title: String, items: [ContextMenuEntry<ID>])
    case separator
}

/// These adapters only present already-admitted descriptors. They never read
/// files, enumerate providers/fonts, run commands or replace native edit rows.
enum ContextMenuPresentation {
    static func deferredItems<ID>(_ entries: [ContextMenuEntry<ID>]) -> [DeferredMenu.Item] {
        entries.map { entry in
            switch entry {
            case .action(let action):
                return DeferredMenu.Item(title: action.title, checked: action.checked == true,
                                         disabled: !action.isEnabled, action: action.perform,
                                         toolTip: action.disabledReason)
            case .submenu(let title, let items):
                return DeferredMenu.Item(title: title, submenu: deferredItems(items))
            case .separator:
                return .separator
            }
        }
    }

    @MainActor
    static func nativeMenu<ID>(_ entries: [ContextMenuEntry<ID>]) -> NSMenu {
        let menu = NSMenu()
        menu.autoenablesItems = false
        append(entries, to: menu)
        return menu
    }

    /// Compose with the menu returned by super.menu(for:). Its existing
    /// responder targets, Services/spelling submenus and validation survive.
    @MainActor
    static func append<ID>(_ entries: [ContextMenuEntry<ID>], to menu: NSMenu) {
        for entry in entries {
            switch entry {
            case .separator:
                menu.addItem(.separator())
            case .submenu(let title, let children):
                let item = NSMenuItem(title: title, action: nil, keyEquivalent: "")
                item.submenu = nativeMenu(children)
                menu.addItem(item)
            case .action(let action):
                let item = NSMenuItem(title: action.title, action: nil, keyEquivalent: "")
                item.identifier = NSUserInterfaceItemIdentifier(action.id.menuIdentifier)
                item.state = action.checked == true ? .on : .off
                item.isEnabled = action.isEnabled
                item.toolTip = action.disabledReason
                item.setAccessibilityHelp(action.disabledReason)
                if action.isEnabled {
                    let handler = Handler(action.perform)
                    // NSMenuItem's target is weak. This item owns only its own
                    // handler, including when AppKit retains the native menu.
                    item.representedObject = handler
                    item.target = handler
                    item.action = #selector(Handler.fire)
                }
                menu.addItem(item)
            }
        }
    }

    @MainActor private final class Handler: NSObject {
        let action: () -> Void
        init(_ action: @escaping () -> Void) { self.action = action }
        @objc func fire() { action() }
    }
}

/// Use in cold chrome; hot composer/transcript triggers keep DeferredMenu's
/// lazy open boundary and call deferredItems only inside its items closure.
struct ContextMenuItems<ID: ContextMenuActionID>: View {
    let entries: [ContextMenuEntry<ID>]

    var body: some View {
        ForEach(entries.indices, id: \.self) { index in
            element(entries[index])
        }
    }

    private func element(_ entry: ContextMenuEntry<ID>) -> AnyView {
        switch entry {
        case .separator:
            return AnyView(Divider())
        case .submenu(let title, let items):
            return AnyView(Menu(title) { ContextMenuItems(entries: items) })
        case .action(let action):
            return AnyView(Button(action: action.perform) {
                Text((action.checked == true ? "✓ " : "") + action.title)
            }
            .disabled(!action.isEnabled)
            .help(action.disabledReason ?? "")
            .accessibilityIdentifier(action.id.menuIdentifier)
            .accessibilityLabel(action.title)
            .accessibilityValue(action.checked.map { $0 ? "On" : "Off" } ?? ""))
        }
    }
}
