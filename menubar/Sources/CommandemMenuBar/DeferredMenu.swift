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
        // Native custom content remains a builder: even NSView construction
        // is deferred until Coordinator builds the opened menu. Existing
        // items and closed triggers retain their zero-content allocation path.
        var customView: (() -> NSView)? = nil
        // Keep action as the last closure parameter: ordinary trailing
        // closures must retain their existing menu-action meaning.
        var action: (() -> Void)?
        // Per-row SF Symbol (the shared LOCAL badge on a local model's row),
        // its accessibility description, and a descriptive tooltip. All optional and additive --
        // every existing Item literal compiles unchanged.
        var symbolName: String? = nil
        var symbolAccessibilityLabel: String? = nil
        var toolTip: String? = nil
        // Destructive verbs draw a red title (set after construction; additive).
        var isDestructive = false
        // Optional second line under the title (agent pickers). Additive.
        var subtitle: String? = nil
        // Optional NSMenuItem identifier so a live control can find sibling rows. Additive.
        var identifier: String? = nil
        // Preserve the original initializer's closure vocabulary. A custom
        // NSView factory must never compete with ordinary trailing actions.
        init(title: String, checked: Bool = false, isSeparator: Bool = false,
             isHeader: Bool = false, disabled: Bool = false, submenu: [Item]? = nil,
             action: (() -> Void)? = nil, symbolName: String? = nil,
             symbolAccessibilityLabel: String? = nil, toolTip: String? = nil) {
            self.title = title
            self.checked = checked
            self.isSeparator = isSeparator
            self.isHeader = isHeader
            self.disabled = disabled
            self.submenu = submenu
            self.action = action
            self.symbolName = symbolName
            self.symbolAccessibilityLabel = symbolAccessibilityLabel
            self.toolTip = toolTip
        }

        static func custom(title: String, builder: @escaping () -> NSView) -> Item {
            var item = Item(title: title)
            item.customView = builder
            return item
        }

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
    /// The density this trigger's font/symbol scale against (ControlDensityPrefs
    /// name: "compact"/"regular"/"large"). Defaults to the live
    /// `ControlDensityPrefs.current` -- the SAME default `.composerChip()`'s
    /// own padding reads -- so a pre-existing call site that never passed one
    /// (Home, Settings, ModeMenu's other hosts) stays in lockstep with its
    /// own `.composerChip()` wrapper rather than drifting out of sync with
    /// it (the AppKit font fixed while the SwiftUI padding scaled would be a
    /// NEW inconsistency, not a fix). Composer call sites pass it explicitly
    /// for clarity; the default already matches.
    let density: String
    /// Optional secondary-click content. Like the primary menu, this is built
    /// only when opened; adding a settings shortcut therefore preserves the
    /// deferred menu's measured zero-item closed state.
    let contextItems: (() -> [Item])?
    let items: () -> [Item]
    var onOpen: (() -> Void)? = nil
    var contentRevision: Int = 0
    /// Optional REGULAR-density point size for the title form's symbol. nil
    /// keeps the chip's small leading-glyph size (`ComposerChip.symbolSize`);
    /// an icon-only trigger that sits among 18pt row icons passes its base
    /// here and it is density-scaled like `cd()`. Not part of the chip, so
    /// text chips are unaffected.
    var symbolBaseSize: CGFloat? = nil
    var symbolWeight: NSFont.Weight = .regular
    var toolTip: String? = nil

    /// The symbol point size actually applied at `density`.
    var resolvedSymbolSize: CGFloat {
        symbolBaseSize.map { ControlDensityPrefs.scaled($0, for: density) }
            ?? ComposerChip.symbolSize(density: density)
    }

    init(symbolName: String, accessibilityLabel: String, tint: NSColor? = nil,
         contextItems: (() -> [Item])? = nil,
         items: @escaping () -> [Item]) {
        self.symbolName = symbolName
        self.title = nil
        self.isGlyph = false
        self.accessibilityLabel = accessibilityLabel
        self.tint = tint
        self.density = ControlDensityPrefs.current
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
         tint: NSColor? = nil, density: String = ControlDensityPrefs.current,
         symbolBaseSize: CGFloat? = nil, symbolWeight: NSFont.Weight = .regular,
         toolTip: String? = nil,
         contextItems: (() -> [Item])? = nil,
         onOpen: (() -> Void)? = nil, contentRevision: Int = 0,
         items: @escaping () -> [Item]) {
        self.onOpen = onOpen
        self.contentRevision = contentRevision
        self.symbolBaseSize = symbolBaseSize
        self.symbolWeight = symbolWeight
        self.toolTip = toolTip
        self.symbolName = symbolName
        self.title = title
        self.isGlyph = false
        self.accessibilityLabel = accessibilityLabel
        self.tint = tint
        self.density = density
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
        self.density = ControlDensityPrefs.current
        self.contextItems = contextItems
        self.items = items
    }

    func makeCoordinator() -> Coordinator {
        let coordinator = Coordinator(items: items, contextItems: contextItems)
        coordinator.onOpen = onOpen
        coordinator.contentRevision = contentRevision
        return coordinator
    }

    func makeNSView(context: Context) -> NSButton {
        let b = SecondaryMenuButton(title: "", target: context.coordinator,
                                    action: #selector(Coordinator.pop(_:)))
        // NSControl.target is weak. The button holds its coordinator strongly so
        // a Dock-style SwiftUI identity churn can never leave a live button
        // whose click goes to a released coordinator (the click would draw no
        // menu at all).
        b.retainedCoordinator = context.coordinator
        b.secondaryAction = { [weak coordinator = context.coordinator, weak b] event in
            guard let b else { return }
            coordinator?.popContext(b, event: event)
        }
        if let title, isGlyph {
            b.title = title
            b.isBordered = false
            b.bezelStyle = .regularSquare
            b.font = NSFont.systemFont(ofSize: 15, weight: .medium)
        } else if let title, !title.isEmpty {
            // Chip look: borderless text (+ optional leading symbol); the
            // rounded fill comes from the SwiftUI `.composerChip()` wrapper so
            // it is the SAME shape the SwiftUI selectors draw.
            b.title = title
            b.isBordered = false
            b.bezelStyle = .regularSquare
            b.font = NSFont.systemFont(ofSize: ComposerChip.fontSize(density: density))
            if let symbolName {
                b.image = NSImage(systemSymbolName: symbolName,
                                  accessibilityDescription: nil)?
                    .withSymbolConfiguration(.init(pointSize: resolvedSymbolSize,
                                                   weight: symbolWeight))
                b.imagePosition = .imageLeading
                b.imageHugsTitle = true
            }
        } else if title != nil {
            // The title-initializer's COMPACT form: an EXPLICIT empty title,
            // not a missing one (composer redesign narrow-width collapse --
            // ComposerStripMetrics.isCompact). Icon-only, but still scaled by
            // the SAME chip density as the labeled form (unlike the bare
            // symbolName-only initializer below, which was never a composer
            // chip and keeps its own unscaled sizing).
            b.isBordered = false
            b.bezelStyle = .regularSquare
            b.imagePosition = .imageOnly
            if let symbolName {
                b.image = NSImage(systemSymbolName: symbolName,
                                  accessibilityDescription: nil)?
                    .withSymbolConfiguration(.init(pointSize: resolvedSymbolSize,
                                                   weight: symbolWeight))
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
        if let toolTip { b.toolTip = toolTip }
        // The button hugs its content; never stretch under the composer's HStack.
        b.setContentHuggingPriority(.required, for: .horizontal)
        // Seed the applied-value cache to match what was just set.
        context.coordinator.appliedSymbol = symbolName
        context.coordinator.appliedTitle = title
        context.coordinator.appliedAccessibilityLabel = accessibilityLabel
        context.coordinator.appliedTint = tint
        context.coordinator.appliedDensity = density
        context.coordinator.appliedCompact = (title?.isEmpty ?? false) && !isGlyph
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
        // Re-bind the click target if it ever drifted (cheap pointer compare).
        if b.target !== context.coordinator {
            ChatTrace.note("MENU-REBIND target drifted accessibility=\(accessibilityLabel)")
            b.target = context.coordinator
            b.action = #selector(Coordinator.pop(_:))
            (b as? SecondaryMenuButton)?.retainedCoordinator = context.coordinator
        }
        context.coordinator.items = items
        context.coordinator.contextItems = contextItems
        context.coordinator.onOpen = onOpen
        context.coordinator.refreshOpenMenu(revision: contentRevision)
        if context.coordinator.appliedAccessibilityLabel != accessibilityLabel {
            context.coordinator.appliedAccessibilityLabel = accessibilityLabel
            b.setAccessibilityLabel(accessibilityLabel)
        }
        if let toolTip, b.toolTip != toolTip {
            b.toolTip = toolTip
        }
        if context.coordinator.appliedTint != tint {
            context.coordinator.appliedTint = tint
            b.contentTintColor = tint
        }
        // A density change (the user flips Compact/Regular/Large in Settings
        // while this exact button stays mounted) must re-scale the font + the
        // leading symbol -- compared against the coordinator's own cache, the
        // same no-AppKit-read discipline as every other field here.
        let densityChanged = context.coordinator.appliedDensity != density
        if densityChanged {
            context.coordinator.appliedDensity = density
            if title != nil {
                b.font = NSFont.systemFont(ofSize: ComposerChip.fontSize(density: density))
            }
        }
        if let title, isGlyph {
            if context.coordinator.appliedTitle != title {
                context.coordinator.appliedTitle = title
                b.title = title
            }
        } else if let title {
            // The title-initializer's labeled vs. icon-only (empty-title)
            // forms both land here. `compactChanged` catches the composer
            // redesign's narrow-width collapse toggling an ALREADY-MOUNTED
            // pill between them -- `appliedTitle`'s own content check alone
            // would miss it on the FIRST toggle where the string goes from
            // some label straight to "" or back, since imagePosition/
            // imageHugsTitle must flip too, not just the title text.
            let wasCompact = context.coordinator.appliedCompact
            let nowCompact = title.isEmpty
            let compactChanged = wasCompact != nowCompact
            if context.coordinator.appliedTitle != title {
                context.coordinator.appliedTitle = title
                b.title = title
            }
            if compactChanged {
                context.coordinator.appliedCompact = nowCompact
                b.imagePosition = nowCompact ? .imageOnly : .imageLeading
                b.imageHugsTitle = !nowCompact
            }
            if (densityChanged || compactChanged), let symbolName {
                b.image = NSImage(systemSymbolName: symbolName, accessibilityDescription: nil)?
                    .withSymbolConfiguration(.init(pointSize: resolvedSymbolSize,
                                                   weight: symbolWeight))
            }
        } else if title == nil, context.coordinator.appliedSymbol != symbolName || densityChanged, let symbolName {
            context.coordinator.appliedSymbol = symbolName
            b.image = NSImage(systemSymbolName: symbolName, accessibilityDescription: accessibilityLabel)
        }
    }

    @MainActor final class Coordinator: NSObject, NSMenuDelegate {
        var items: () -> [DeferredMenu.Item]
        var contextItems: (() -> [DeferredMenu.Item])?
        var onOpen: (() -> Void)?
        var contentRevision = 0
        private weak var visiblePrimaryMenu: NSMenu?
        // The chrome values ACTUALLY applied to the NSButton, so updateNSView
        // can detect no-change without asking AppKit (see its doc).
        var appliedSymbol: String?
        var appliedTitle: String?
        var appliedAccessibilityLabel: String?
        var appliedTint: NSColor?
        var appliedDensity: String?
        var appliedCompact = false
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
                if let identifier = item.identifier { mi.identifier = NSUserInterfaceItemIdentifier(identifier) }
                if let symbolName = item.symbolName {
                    mi.image = NSImage(systemSymbolName: symbolName,
                                        accessibilityDescription: item.symbolAccessibilityLabel)
                }
                if let toolTip = item.toolTip { mi.toolTip = toolTip }
                if item.isDestructive {
                    mi.attributedTitle = NSAttributedString(string: item.title, attributes: [
                        .foregroundColor: NSColor.systemRed, .font: NSFont.menuFont(ofSize: 0)])
                }
                if let subtitle = item.subtitle, !subtitle.isEmpty {
                    if #available(macOS 14.4, *) {
                        mi.subtitle = subtitle
                    } else {
                        let text = NSMutableAttributedString(string: item.title + "\n")
                        text.append(NSAttributedString(string: subtitle, attributes: [
                            .font: NSFont.menuFont(ofSize: NSFont.smallSystemFontSize),
                            .foregroundColor: NSColor.secondaryLabelColor]))
                        mi.attributedTitle = text
                    }
                }
                if let customView = item.customView {
                    mi.view = customView()
                    mi.isEnabled = !item.disabled
                } else if let sub = item.submenu {
                    mi.submenu = build(sub)
                } else if let action = item.action, !item.disabled {
                    let h = MenuHandler(action, title: item.title) { [weak self] in self?.noteFired() }
                    handlers.append(h)
                    // NSMenuItem.target is weak, and the coordinator clears this
                    // array whenever it rebuilds. The item itself owns the handler.
                    mi.representedObject = h
                    mi.target = h
                    mi.action = #selector(MenuHandler.fire)
                } else {
                    mi.isEnabled = false
                }
                menu.addItem(mi)
            }
            return menu
        }

        private var firedSinceOpen = false
        func noteFired() { firedSinceOpen = true }

        @objc func pop(_ sender: NSButton) {
            ChatTrace.note("MENU-POP start label=\(sender.accessibilityLabel() ?? "") window=\(sender.window != nil)")
            let menu = makePrimaryMenu()
            if menu.items.isEmpty { ChatTrace.note("MENU-POP empty menu, nothing to draw") }
            firedSinceOpen = false
            guard let window = sender.window else {
                ChatTrace.note("MENU-POP no window, popping relative to the button")
                menu.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.height + 4), in: sender)
                return
            }
            let buttonFrame = window.convertToScreen(sender.convert(sender.bounds, to: nil))
            // A spanning window's screen need not be the screen of its button.
            let center = NSPoint(x: buttonFrame.midX, y: buttonFrame.midY)
            guard let screen = NSScreen.screens.first(where: { $0.frame.contains(center) }) ?? window.screen else {
                ChatTrace.note("MENU-POP no screen for the button, popping relative to the button")
                menu.popUp(positioning: nil, at: NSPoint(x: 0, y: sender.bounds.height + 4), in: sender)
                return
            }
            let popPoint = Self.popupLocation(for: sender, menu: menu, visibleFrame: screen.visibleFrame)
            ChatTrace.note("MENU-POP anchor=\(NSStringFromRect(buttonFrame)) point=\(NSStringFromPoint(popPoint)) "
                + "screen=\(NSStringFromRect(screen.frame)) visible=\(NSStringFromRect(screen.visibleFrame))")
            menu.popUp(positioning: nil, at: popPoint, in: sender)
        }

        /// Internal so native sizing, item state and lazy construction can be
        /// checked without entering modal menu tracking or moving user windows.
        func makePrimaryMenu() -> NSMenu {
            handlers.removeAll()
            let menu = build(items())
            menu.delegate = self
            visiblePrimaryMenu = menu
            // Event only: callers enqueue asynchronous discovery; this never awaits.
            onOpen?()
            return menu
        }

        func refreshOpenMenu(revision: Int) {
            guard revision != contentRevision else { return }
            contentRevision = revision
            // Closed selectors stay one button: no item construction on updates.
            guard let menu = visiblePrimaryMenu else { return }
            ChatTrace.note("MENU-REFRESH replacing items of an open menu revision=\(revision)")
            handlers.removeAll()
            let replacement = build(items())
            menu.removeAllItems()
            for item in replacement.items {
                replacement.removeItem(item)
                menu.addItem(item)
            }
            menu.update()
        }

        func menuDidClose(_ menu: NSMenu) {
            if visiblePrimaryMenu === menu {
                visiblePrimaryMenu = nil
                ChatTrace.note("MENU-CLOSED fired=\(firedSinceOpen)")
            }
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
        private let title: String
        private let onFire: (() -> Void)?
        init(_ action: @escaping () -> Void, title: String = "", onFire: (() -> Void)? = nil) {
            self.action = action
            self.title = title
            self.onFire = onFire
        }
        @objc func fire() {
            ChatTrace.note("MENU-ACTION \(title)")
            onFire?()
            action()
        }
    }
}

/// NSButton normally treats a secondary click like an unhandled event. This
/// small subclass gives DeferredMenu a separate lazy menu without assigning
/// `NSView.menu` (which would collide with the primary pull-down semantics).
final class SecondaryMenuButton: NSButton {
    var secondaryAction: ((NSEvent) -> Void)?
    /// Strong: NSControl.target is weak.
    var retainedCoordinator: AnyObject?

    override func rightMouseDown(with event: NSEvent) {
        if let secondaryAction { secondaryAction(event) }
        else { super.rightMouseDown(with: event) }
    }
}

/// The ONE pill shape every composer configuration control shares: Loadout,
/// privacy, Profile, Agent/Model/Effort, Mode, and session. Before the
/// composer redesign (Mission: composer glass-dock + two-tier strip, owner
/// 2026-10-20), the AppKit-backed menus drew an accessory-bar bezel while the
/// SwiftUI selectors drew a label plus a filled value -- one row, two
/// designs (owner, 2026-10-08) -- and even after that fix the shape was a
/// flat `RoundedRectangle(cornerRadius: 5)`, visually unrelated to the glass
/// toolbar's capsule pills. Both now draw icon + value inside ONE capsule
/// fill; the control's name moves to the tooltip and VoiceOver.
///
/// SCALED BY `ControlDensityPrefs`, not fixed (the design-notes "open
/// question": `cd()` already scaled attach/Stop/Send against the density
/// pref while this chip's font/symbol/padding stayed fixed constants, so
/// Compact/Regular/Large visibly un-aligned the composer row). `fontSize`/
/// `symbolSize` are now density-scaled FUNCTIONS -- called from both this
/// SwiftUI modifier and `DeferredMenu`'s AppKit side (which has no SwiftUI
/// environment to read density from, so it takes the resolved density name
/// as an explicit parameter instead). `ControlDensityPrefs.current` is a
/// direct UserDefaults read (no @AppStorage subscription of its own), the
/// same "safe to call from a render leaf" pattern `AgentIdentityPrefs.name`
/// already uses; it refreshes correctly because every composer call site
/// sits under `ChatPaneView`'s own `@AppStorage(ControlDensityPrefs.key)`,
/// which re-evaluates this whole subtree on a density change.
/// The composer input row's icon-only controls (attach, quick actions, the
/// loadout trigger) share one glyph size and hit square so they read as one
/// family. Base values are REGULAR density; both scale through `cd()`'s rule.
enum ComposerRowIcon {
    static let pointBase: CGFloat = 18
    static let hitBase: CGFloat = 30
    static func pointSize(density: String) -> CGFloat {
        ControlDensityPrefs.scaled(pointBase, for: density)
    }
    static func hitSide(density: String) -> CGFloat {
        ControlDensityPrefs.scaled(hitBase, for: density)
    }
}

extension DeferredMenu {
    /// Icon-only menu trigger sized like the composer row's other icons.
    static func rowIcon(symbolName: String, accessibilityLabel: String,
                        tint: NSColor? = nil, density: String,
                        toolTip: String? = nil,
                        contextItems: (() -> [Item])? = nil,
                        items: @escaping () -> [Item]) -> DeferredMenu {
        DeferredMenu(title: "", symbolName: symbolName,
                     accessibilityLabel: accessibilityLabel, tint: tint,
                     density: density, symbolBaseSize: ComposerRowIcon.pointBase,
                     toolTip: toolTip,
                     contextItems: contextItems, items: items)
    }
}

struct ComposerChip: ViewModifier {
    static func fontSize(density: String = ControlDensityPrefs.current) -> CGFloat {
        ControlDensityPrefs.scaled(11, for: density)
    }
    static func symbolSize(density: String = ControlDensityPrefs.current) -> CGFloat {
        ControlDensityPrefs.scaled(9, for: density)
    }

    /// The imported theme's foreground (else the system label color), pinned
    /// explicitly: an unpinned borderless NSButton title dims to the inactive
    /// control color, and a light theme once left a title white on a pale
    /// control across a nested hosting boundary.
    static var foreground: NSColor {
        ThemeStore.current.map { NSColor(Color(hex: $0.foreground)) } ?? .labelColor
    }

    var density: String = ControlDensityPrefs.current

    func body(content: Content) -> some View {
        let h = ControlDensityPrefs.scaled(7, for: density)
        let v = ControlDensityPrefs.scaled(3, for: density)
        content
            .padding(.horizontal, h)
            .padding(.vertical, v)
            // A translucent primary fill rather than Surface.elevated: in the
            // composer the elevated surface matched the inset it sits on, so
            // the chip shape disappeared and only the text spacing remained.
            // Capsule (not a fixed-radius rect): one pill language shared with
            // the toolbar's glass chips, every control the same corner style.
            .background(Color.primary.opacity(0.08), in: Capsule())
    }
}

extension View {
    func composerChip() -> some View { modifier(ComposerChip()) }
}
