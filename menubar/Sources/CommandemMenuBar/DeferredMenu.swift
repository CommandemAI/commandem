import SwiftUI
import AppKit

/// A menu whose content DOES NOT EXIST while the menu is closed.
///
/// SwiftUI's `Menu` builds its content eagerly: every item is materialized on
/// every update of the hosting subtree, and each materialization re-resolves
/// the item's accessibility label (`AppKitPopUpAdaptor` ->
/// `PlatformItemList.Item.accessibilityEffectiveText` -> `Text.resolve`).
/// Inside a streaming chat pane that update runs many times a second, so a
/// 15-item menu became the dominant cost of the 2026-08-12 wedges. The soak
/// A/B isolated it cleanly: the field composition FAILS with 15 items and
/// PASSES with 0, same everything else.
///
/// This is the tray-menu fix (372feb7) taken to its limit: while closed, this
/// is ONE NSButton -- no items, no popup adaptor, nothing to re-resolve. The
/// click builds a native NSMenu from `items()` and pops it at the button, so
/// content is always current at the moment it opens (fresher than the eager
/// Menu, whose closed content lags whatever equality gate feeds it).
///
/// Use for menus that live inside HOT subtrees (streaming panes). A menu in
/// cold chrome can stay a plain SwiftUI Menu.
struct DeferredMenu: NSViewRepresentable {
    struct Item {
        let title: String
        var checked = false
        var isSeparator = false
        var isHeader = false
        var action: (() -> Void)?
        static let separator = Item(title: "", isSeparator: true)
    }

    let symbolName: String
    let accessibilityLabel: String
    let tint: NSColor?
    let items: () -> [Item]

    init(symbolName: String, accessibilityLabel: String, tint: NSColor? = nil,
         items: @escaping () -> [Item]) {
        self.symbolName = symbolName
        self.accessibilityLabel = accessibilityLabel
        self.tint = tint
        self.items = items
    }

    func makeCoordinator() -> Coordinator { Coordinator(items: items) }

    func makeNSView(context: Context) -> NSButton {
        let b = NSButton(title: "", target: context.coordinator,
                         action: #selector(Coordinator.pop(_:)))
        b.isBordered = false
        b.bezelStyle = .regularSquare
        b.image = NSImage(systemSymbolName: symbolName, accessibilityDescription: accessibilityLabel)
        b.contentTintColor = tint
        b.setAccessibilityLabel(accessibilityLabel)
        // The button hugs its icon; never stretch under the composer's HStack.
        b.setContentHuggingPriority(.required, for: .horizontal)
        return b
    }

    func updateNSView(_ b: NSButton, context: Context) {
        // O(1) per update BY CONSTRUCTION -- this is the entire point. Refresh
        // the closure (it captures live state) and the cheap button chrome;
        // never touch menu items here, because there are none.
        context.coordinator.items = items
        if b.contentTintColor != tint { b.contentTintColor = tint }
        if b.image?.name() != symbolName {
            b.image = NSImage(systemSymbolName: symbolName, accessibilityDescription: accessibilityLabel)
        }
    }

    @MainActor final class Coordinator: NSObject {
        var items: () -> [DeferredMenu.Item]
        private var handlers: [MenuHandler] = []
        init(items: @escaping () -> [DeferredMenu.Item]) { self.items = items }

        @objc func pop(_ sender: NSButton) {
            let menu = NSMenu()
            handlers.removeAll()
            for item in items() {
                if item.isSeparator { menu.addItem(.separator()); continue }
                if item.isHeader {
                    menu.addItem(NSMenuItem.sectionHeader(title: item.title)); continue
                }
                let mi = NSMenuItem(title: item.title, action: nil, keyEquivalent: "")
                mi.state = item.checked ? .on : .off
                if let action = item.action {
                    let h = MenuHandler(action)
                    handlers.append(h) // retain for the menu's lifetime
                    mi.target = h
                    mi.action = #selector(MenuHandler.fire)
                } else {
                    mi.isEnabled = false
                }
                menu.addItem(mi)
            }
            menu.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.height + 4), in: sender)
        }
    }

    @MainActor final class MenuHandler: NSObject {
        private let action: () -> Void
        init(_ action: @escaping () -> Void) { self.action = action }
        @objc func fire() { action() }
    }
}
