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
        var disabled = false
        // A nested item list renders as a native NSMenu submenu (the
        // composer's slash-command list). Built at click time like the rest.
        var submenu: [Item]? = nil
        var action: (() -> Void)?
        // Per-row SF Symbol (the shared LOCAL badge on a local model's row),
        // its accessibility description, and a descriptive tooltip. All optional and additive --
        // every existing Item literal compiles unchanged.
        var symbolName: String? = nil
        var symbolAccessibilityLabel: String? = nil
        var toolTip: String? = nil
        static let separator = Item(title: "", isSeparator: true)
    }

    // Three trigger styles: a symbol icon button (the original), a bordered
    // TITLE button (a pop-up-shaped control like "Tools: Full auto"), or a
    // bare text GLYPH (the composer's "/"). All are ONE
    // NSButton while closed -- the whole point.
    let symbolName: String?
    let title: String?
    let isGlyph: Bool
    let accessibilityLabel: String
    let tint: NSColor?
    /// Optional secondary-click content. Like the primary menu, this is built
    /// only when opened; adding a settings shortcut therefore preserves the
    /// deferred menu's measured zero-item closed state.
    let contextItems: (() -> [Item])?
    let items: () -> [Item]

    init(symbolName: String, accessibilityLabel: String, tint: NSColor? = nil,
         contextItems: (() -> [Item])? = nil,
         items: @escaping () -> [Item]) {
        self.symbolName = symbolName
        self.title = nil
        self.isGlyph = false
        self.accessibilityLabel = accessibilityLabel
        self.tint = tint
        self.contextItems = contextItems
        self.items = items
    }

    /// A title-labeled trigger: the deferred replacement for a `Menu` whose
    /// label is Text. Drawn BORDERLESS with an optional leading symbol, and
    /// meant to be wrapped in `.composerChip()` at the call site, so it shares
    /// one shape with the SwiftUI Agent/Model/Effort selectors (owner,
    /// 2026-10-08: "loadout and internal have a different design than the
    /// other buttons" -- the old accessory-bar bezel was the odd one out).
    init(title: String, symbolName: String? = nil, accessibilityLabel: String,
         tint: NSColor? = nil,
         contextItems: (() -> [Item])? = nil,
         items: @escaping () -> [Item]) {
        self.symbolName = symbolName
        self.title = title
        self.isGlyph = false
        self.accessibilityLabel = accessibilityLabel
        self.tint = tint
        self.contextItems = contextItems
        self.items = items
    }

    /// A bare text-glyph trigger (no border, no chevron): the composer's "/"
    /// button. Size it at the call site (.frame) for the hit area.
    init(glyph: String, accessibilityLabel: String, tint: NSColor? = nil,
         contextItems: (() -> [Item])? = nil,
         items: @escaping () -> [Item]) {
        self.symbolName = nil
        self.title = glyph
        self.isGlyph = true
        self.accessibilityLabel = accessibilityLabel
        self.tint = tint
        self.contextItems = contextItems
        self.items = items
    }

    func makeCoordinator() -> Coordinator {
        Coordinator(items: items, contextItems: contextItems)
    }

    func makeNSView(context: Context) -> NSButton {
        let b = SecondaryMenuButton(title: "", target: context.coordinator,
                                    action: #selector(Coordinator.pop(_:)))
        b.secondaryAction = { [weak coordinator = context.coordinator, weak b] event in
            guard let b else { return }
            coordinator?.popContext(b, event: event)
        }
        if let title, isGlyph {
            b.title = title
            b.isBordered = false
            b.bezelStyle = .regularSquare
            b.font = NSFont.systemFont(ofSize: 15, weight: .medium)
        } else if let title {
            // Chip look: borderless text (+ optional leading symbol); the
            // rounded fill comes from the SwiftUI `.composerChip()` wrapper so
            // it is the SAME shape the SwiftUI selectors draw.
            b.title = title
            b.isBordered = false
            b.bezelStyle = .regularSquare
            b.font = NSFont.systemFont(ofSize: ComposerChip.fontSize)
            if let symbolName {
                b.image = NSImage(systemSymbolName: symbolName,
                                  accessibilityDescription: nil)?
                    .withSymbolConfiguration(.init(pointSize: ComposerChip.symbolSize,
                                                   weight: .regular))
                b.imagePosition = .imageLeading
                b.imageHugsTitle = true
            }
        } else {
            b.isBordered = false
            b.bezelStyle = .regularSquare
            if let symbolName {
                b.image = NSImage(systemSymbolName: symbolName,
                                  accessibilityDescription: accessibilityLabel)
            }
        }
        b.contentTintColor = tint
        b.setAccessibilityLabel(accessibilityLabel)
        // The button hugs its content; never stretch under the composer's HStack.
        b.setContentHuggingPriority(.required, for: .horizontal)
        // Seed the applied-value cache to match what was just set.
        context.coordinator.appliedSymbol = symbolName
        context.coordinator.appliedTitle = b.title.isEmpty ? nil : b.title
        context.coordinator.appliedTint = tint
        return b
    }

    func updateNSView(_ b: NSButton, context: Context) {
        // O(1) per update BY CONSTRUCTION -- this is the entire point. Refresh
        // the closure (it captures live state) and the cheap button chrome;
        // never touch menu items here, because there are none.
        //
        // COMPARE AGAINST COORDINATOR-CACHED VALUES, never AppKit reads
        // (2026-08-13 10:34Z field wedge, build 1123): the old no-change
        // check asked `b.image?.name()` per update, and NSImage.name() on a
        // system-symbol image is a real AppKit call -- 244 main-thread
        // samples across two DeferredMenu.updateNSView branches in the
        // wedge's transaction, because this runs per composer KEYSTROKE for
        // every instance in the chat pane (the composer pair + a footer
        // ellipsis per visible row). `b.title` reads were the same class in
        // miniature. The applied values now live on the coordinator; the
        // no-change path touches no AppKit property at all.
        context.coordinator.items = items
        context.coordinator.contextItems = contextItems
        if context.coordinator.appliedTint != tint {
            context.coordinator.appliedTint = tint
            b.contentTintColor = tint
        }
        if let title {
            let want = title
            if context.coordinator.appliedTitle != want {
                context.coordinator.appliedTitle = want
                b.title = want
            }
        } else if let symbolName, context.coordinator.appliedSymbol != symbolName {
            context.coordinator.appliedSymbol = symbolName
            b.image = NSImage(systemSymbolName: symbolName, accessibilityDescription: accessibilityLabel)
        }
    }

    @MainActor final class Coordinator: NSObject {
        var items: () -> [DeferredMenu.Item]
        var contextItems: (() -> [DeferredMenu.Item])?
        // The chrome values ACTUALLY applied to the NSButton, so updateNSView
        // can detect no-change without asking AppKit (see its doc).
        var appliedSymbol: String?
        var appliedTitle: String?
        var appliedTint: NSColor?
        private var handlers: [MenuHandler] = []
        init(items: @escaping () -> [DeferredMenu.Item],
             contextItems: (() -> [DeferredMenu.Item])?) {
            self.items = items
            self.contextItems = contextItems
        }

        private func build(_ list: [DeferredMenu.Item]) -> NSMenu {
            let menu = NSMenu()
            menu.autoenablesItems = false
            for item in list {
                if item.isSeparator { menu.addItem(.separator()); continue }
                if item.isHeader {
                    menu.addItem(NSMenuItem.sectionHeader(title: item.title)); continue
                }
                let mi = NSMenuItem(title: item.title, action: nil, keyEquivalent: "")
                mi.state = item.checked ? .on : .off
                if let symbolName = item.symbolName {
                    mi.image = NSImage(systemSymbolName: symbolName,
                                        accessibilityDescription: item.symbolAccessibilityLabel)
                }
                if let toolTip = item.toolTip { mi.toolTip = toolTip }
                if let sub = item.submenu {
                    mi.submenu = build(sub)
                } else if let action = item.action, !item.disabled {
                    let h = MenuHandler(action)
                    handlers.append(h) // retain for the menu's lifetime
                    mi.target = h
                    mi.action = #selector(MenuHandler.fire)
                } else {
                    mi.isEnabled = false
                }
                menu.addItem(mi)
            }
            return menu
        }

        @objc func pop(_ sender: NSButton) {
            let menu = makePrimaryMenu()
            guard let window = sender.window else {
                menu.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.height + 4), in: sender)
                return
            }
            let buttonFrame = window.convertToScreen(sender.convert(sender.bounds, to: nil))
            // A spanning window's screen need not be the screen of its button.
            let center = NSPoint(x: buttonFrame.midX, y: buttonFrame.midY)
            guard let screen = NSScreen.screens.first(where: { $0.frame.contains(center) }) ?? window.screen else {
                menu.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.height + 4), in: sender)
                return
            }
            menu.popUp(positioning: nil,
                       at: Self.popupLocation(for: sender, menu: menu, visibleFrame: screen.visibleFrame),
                       in: sender)
        }

        /// Internal so native sizing, item state and lazy construction can be
        /// checked without entering modal menu tracking or moving user windows.
        func makePrimaryMenu() -> NSMenu {
            handlers.removeAll()
            return build(items())
        }

        static func popupLocation(buttonFrame: NSRect, menuSize: NSSize,
                                  visibleFrame: NSRect, rightToLeft: Bool) -> NSPoint {
            // `positioning: nil` pins the TOP of the native menu. Pinning it at
            // the composer near the screen bottom forces a tiny scroll viewport.
            // Measure only on click, and fit the full menu above/below instead.
            let gap: CGFloat = 4
            // Leave edge breathing room only when it won't hide a row/column.
            let usable = visibleFrame.insetBy(dx: menuSize.width + 16 <= visibleFrame.width ? 8 : 0,
                                              dy: menuSize.height + 16 <= visibleFrame.height ? 8 : 0)
            let width = min(menuSize.width, usable.width)
            let height = min(menuSize.height, usable.height)
            let x: CGFloat
            if rightToLeft {
                x = min(max(buttonFrame.maxX, usable.minX + width), usable.maxX)
            } else {
                x = min(max(buttonFrame.minX, usable.minX), usable.maxX - width)
            }
            let below = buttonFrame.minY - gap
            let above = buttonFrame.maxY + gap + menuSize.height
            let y: CGFloat
            if below - menuSize.height >= usable.minY {
                y = min(below, usable.maxY)
            } else if above <= usable.maxY {
                y = max(above, usable.minY + height)
            } else {
                // Neither side fits: allow overlap with the button and use the
                // whole screen. Only a truly screen-taller menu must scroll.
                y = min(max(below, usable.minY + height), usable.maxY)
            }
            return NSPoint(x: x, y: y)
        }

        static func popupLocation(for sender: NSButton, menu: NSMenu,
                                  visibleFrame: NSRect) -> NSPoint {
            guard let window = sender.window else {
                return NSPoint(x: 0, y: sender.bounds.height + 4)
            }
            let frame = window.convertToScreen(sender.convert(sender.bounds, to: nil))
            let top = popupLocation(buttonFrame: frame, menuSize: menu.size, visibleFrame: visibleFrame,
                                    rightToLeft: sender.userInterfaceLayoutDirection == .rightToLeft)
            return sender.convert(window.convertFromScreen(NSRect(origin: top, size: .zero)).origin, from: nil)
        }

        func popContext(_ sender: NSButton, event: NSEvent) {
            guard let menu = makeContextMenu() else { return }
            NSMenu.popUpContextMenu(menu, with: event, for: sender)
        }

        /// Kept internal so the performance contract is testable without
        /// opening a modal native menu: no closure evaluation until this call.
        func makeContextMenu() -> NSMenu? {
            guard let contextItems else { return nil }
            handlers.removeAll()
            return build(contextItems())
        }
    }

    @MainActor final class MenuHandler: NSObject {
        private let action: () -> Void
        init(_ action: @escaping () -> Void) { self.action = action }
        @objc func fire() { action() }
    }
}

/// NSButton normally treats a secondary click like an unhandled event. This
/// small subclass gives DeferredMenu a separate lazy menu without assigning
/// `NSView.menu` (which would collide with the primary pull-down semantics).
private final class SecondaryMenuButton: NSButton {
    var secondaryAction: ((NSEvent) -> Void)?

    override func rightMouseDown(with event: NSEvent) {
        if let secondaryAction { secondaryAction(event) }
        else { super.rightMouseDown(with: event) }
    }
}

/// The ONE chip shape every composer configuration control shares: Loadout,
/// privacy, Profile, Agent, Model, Effort, and Tools. Before this, the
/// AppKit-backed menus drew an accessory-bar bezel while the SwiftUI selectors
/// drew a label plus a filled value, so one row mixed two designs (owner,
/// 2026-10-08). Both now draw icon + value inside this fill; the control's
/// name moves to the tooltip and VoiceOver, which is what condenses the row.
struct ComposerChip: ViewModifier {
    static let fontSize: CGFloat = 11
    static let symbolSize: CGFloat = 9

    /// The imported theme's foreground (else the system label color), pinned
    /// explicitly: an unpinned borderless NSButton title dims to the inactive
    /// control color, and a light theme once left a title white on a pale
    /// control across a nested hosting boundary.
    static var foreground: NSColor {
        ThemeStore.current.map { NSColor(Color(hex: $0.foreground)) } ?? .labelColor
    }

    func body(content: Content) -> some View {
        content
            .padding(.horizontal, 6)
            .padding(.vertical, 2)
            // A translucent primary fill rather than Surface.elevated: in the
            // composer the elevated surface matched the inset it sits on, so
            // the chip shape disappeared and only the text spacing remained.
            .background(Color.primary.opacity(0.08), in: RoundedRectangle(cornerRadius: 5))
    }
}

extension View {
    func composerChip() -> some View { modifier(ComposerChip()) }
}
