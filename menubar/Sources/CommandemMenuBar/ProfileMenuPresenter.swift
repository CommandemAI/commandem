import AppKit

/// Turns the pure menu rows into a native NSMenu at click time. The rows are
/// already in memory; this only allocates menu items.
@MainActor
enum ProfileMenuPresenter {
    private final class ActionItem: NSMenuItem {
        var run: (() -> Void)?
        @objc func fire() { run?() }
    }

    static func menu(_ rows: [ProfileMenuRow], handler: @escaping (ProfileMenuAction) -> Void) -> NSMenu {
        let menu = NSMenu()
        menu.autoenablesItems = false
        menu.minimumWidth = 300
        for row in rows {
            switch row.kind {
            case .separator:
                menu.addItem(.separator())
            case .header:
                menu.addItem(NSMenuItem.sectionHeader(title: row.title))
            case .item:
                let item = ActionItem(title: row.title, action: nil, keyEquivalent: row.keyEquivalent)
                item.state = row.checked ? .on : .off
                if !row.detail.isEmpty {
                    if #available(macOS 14.4, *) {
                        item.subtitle = row.detail
                    } else {
                        let text = NSMutableAttributedString(string: row.title + "\n")
                        text.append(NSAttributedString(string: row.detail, attributes: [
                            .font: NSFont.menuFont(ofSize: NSFont.smallSystemFontSize),
                            .foregroundColor: NSColor.secondaryLabelColor]))
                        item.attributedTitle = text
                    }
                }
                if !row.accessibilityLabel.isEmpty { item.setAccessibilityLabel(row.accessibilityLabel) }
                if !row.submenu.isEmpty {
                    item.submenu = Self.menu(row.submenu, handler: handler)
                    item.isEnabled = row.enabled
                } else if let action = row.action, row.enabled {
                    item.run = { handler(action) }
                    item.target = item
                    item.action = #selector(ActionItem.fire)
                } else {
                    item.isEnabled = false
                }
                menu.addItem(item)
            }
        }
        return menu
    }

    /// Pops above the footer row, left-aligned with it.
    static func pop(_ menu: NSMenu, from anchor: NSView) {
        let origin = NSPoint(x: 0, y: anchor.isFlipped ? -4 : anchor.bounds.height + 4)
        // Position the last item at the anchor so the menu opens upward from
        // the bottom of the sidebar instead of running off the screen.
        menu.popUp(positioning: menu.items.last, at: origin, in: anchor)
    }
}
