import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// AppKit-hosted chat-tab strip (docs/design-tab-strip-appkit-drag.md,
/// Mission m-22f667f4): Pathem's `TabbedPaneController`/`TabChipView`/
/// `TabBarStack` pattern, ported (not its types). `ChatTabStrip.swift` keeps
/// every DATA-LAYER decision (`Item`, `moveAction`, `closable`,
/// `dropInsertionPoint`/`beforeID`, and the `onSelect`/`onClose`/`onMove`/
/// `onMoveToOtherPane` callbacks CommandemWindow binds to `ChatTabStore`);
/// this file owns only RENDERING and DRAG MECHANICS, entirely in plain
/// AppKit view code and outside SwiftUI's render graph.
///
/// SwiftUI entry point: wraps the actual `NSViewRepresentable` in a
/// horizontal `ScrollView` -- SwiftUI's own, already proven elsewhere in
/// this app (`ProjectTabBar` uses the identical container for ITS OWN
/// content) -- so the scroll CONTAINER stays the well-tested SwiftUI
/// primitive while the bar + its chips are pure AppKit underneath.
struct ChatTabBarHost: View {
    let items: [ChatTabStrip.Item]
    let selected: Int
    let paneKey: String
    let onSelect: (Int) -> Void
    let onClose: (Int) -> Void
    let onAdd: () -> Void
    let closable: (ChatTabStrip.Item) -> Bool
    let onMove: ((_ sourcePane: String, _ sourceID: Int, _ beforeID: Int?) -> Void)?
    let onMoveToOtherPane: ((_ sourceID: Int) -> Void)?
    let moveAction: (_ id: Int, _ offset: Int) -> (() -> Void)?

    // Theming (design doc's "Theming" section): resolved exactly the way
    // `TerminalPane` resolves its own AppKit-surface accent -- the one
    // other precedent for a themed AppKit view in this codebase.
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(ThemeStore.generationKey) private var themeGen = 0

    private var accent: NSColor {
        if let c = AccentChoice(rawValue: accentName)?.color { return NSColor(c) }
        return .controlAccentColor
    }

    var body: some View {
        let _ = themeGen  // re-applies the bar's chip colors on a theme change
        ScrollView(.horizontal, showsIndicators: false) {
            ChatTabBarRepresentable(items: items, selected: selected, paneKey: paneKey,
                                     accent: accent, onSelect: onSelect, onClose: onClose,
                                     onAdd: onAdd, closable: closable, onMove: onMove,
                                     onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction)
        }
        .fixedSize(horizontal: false, vertical: true)
        .padding(.horizontal).padding(.top, Space.sm).padding(.bottom, Space.xs)
    }
}

private struct ChatTabBarRepresentable: NSViewRepresentable {
    let items: [ChatTabStrip.Item]
    let selected: Int
    let paneKey: String
    let accent: NSColor
    let onSelect: (Int) -> Void
    let onClose: (Int) -> Void
    let onAdd: () -> Void
    let closable: (ChatTabStrip.Item) -> Bool
    let onMove: ((String, Int, Int?) -> Void)?
    let onMoveToOtherPane: ((Int) -> Void)?
    let moveAction: (Int, Int) -> (() -> Void)?

    func makeNSView(context: Context) -> ChatTabBarView { ChatTabBarView() }

    func updateNSView(_ bar: ChatTabBarView, context: Context) {
        // Dragging a tab OUT (starting a session) needs both a destination
        // callback AND a known origin pane -- the exact condition the old
        // per-pill `.draggable` gated on (ChatTabStrip's doc history).
        // ACCEPTING a drop only needs `onMove`; an empty `paneKey` strip
        // (a snapshot/off-screen call site) still used to accept drops in
        // the old code, so that stays true here too.
        bar.apply(items: items, selected: selected, paneKey: paneKey, accent: accent,
                  canStartDrag: onMove != nil && !paneKey.isEmpty,
                  onSelect: onSelect, onClose: onClose, onAdd: onAdd, closable: closable,
                  onMove: onMove, onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ChatTabBarView, context: Context) -> CGSize? {
        CGSize(width: nsView.fittingSize.width, height: ChatTabBarView.barHeight)
    }
}

/// The ONE drop target for a chat-tab drag (Pathem's `TabBarStack`, ported).
/// Chips deliberately do NOT register the pasteboard type, so a drop
/// anywhere over a chip still resolves here, which computes an insertion
/// index from chip midpoints and shows a thin accent insertion line.
/// `draggingEnded:` is intentionally NOT overridden -- see Pathem's own
/// comment on `TabBarStack`: it is an optional `NSDraggingDestination`
/// method `NSView`/`NSStackView` does not implement, so overriding it is
/// invisible to the ObjC runtime and strands every later drag.
final class ChatTabBarView: NSStackView {
    static let barHeight: CGFloat = 34
    static let chipHeight: CGFloat = 24

    private(set) var items: [ChatTabStrip.Item] = []
    private(set) var selectedID: Int = -1
    private(set) var paneKey: String = ""

    private var onSelectCallback: ((Int) -> Void)?
    private var onCloseCallback: ((Int) -> Void)?
    private var onAddCallback: (() -> Void)?
    private var closableCheck: (ChatTabStrip.Item) -> Bool = { _ in false }
    private var onMoveCallback: ((String, Int, Int?) -> Void)?
    private var onMoveToOtherPaneCallback: ((Int) -> Void)?
    private var moveActionCheck: (Int, Int) -> (() -> Void)? = { _, _ in nil }

    private let dropIndicator = ChatTabDropIndicatorView()
    private var addButton: NSButton?

    /// Data that requires rebuilding the chips. Selection is painted in
    /// place: mouseDown selects before mouseDragged, so replacing the
    /// pressed chip here would detach AppKit's drag source. Closures are
    /// excluded by design (the render-performance doctrine's "equatable child structs,
    /// closures excluded" rule, applied to an AppKit rebuild gate instead
    /// of a SwiftUI one): the bar always stores the LATEST closures, so an
    /// unrelated re-render that only rebinds callbacks never pays a
    /// subview teardown/rebuild it has no visible effect.
    private struct Signature: Equatable {
        let ids: [Int]
        let titles: [String]
        let busy: [Bool]
        let filePaths: [String?]
        let closableFlags: [Bool]
        let paneKey: String
        let canStartDrag: Bool
        let accent: NSColor
    }
    private var lastSignature: Signature?

    override init(frame: NSRect) {
        super.init(frame: frame)
        orientation = .horizontal
        spacing = 6
        alignment = .centerY
        edgeInsets = NSEdgeInsets(top: 0, left: 0, bottom: 0, right: 0)
        translatesAutoresizingMaskIntoConstraints = false
        setHuggingPriority(.required, for: .vertical)
        registerForDraggedTypes([ChatTabDragPasteboard.type])
        dropIndicator.isHidden = true
        addSubview(dropIndicator)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    var hasMoveToOtherPane: Bool { onMoveToOtherPaneCallback != nil }

    func apply(items: [ChatTabStrip.Item], selected: Int, paneKey: String, accent: NSColor,
               canStartDrag: Bool, onSelect: @escaping (Int) -> Void, onClose: @escaping (Int) -> Void,
               onAdd: @escaping () -> Void, closable: @escaping (ChatTabStrip.Item) -> Bool,
               onMove: ((String, Int, Int?) -> Void)?, onMoveToOtherPane: ((Int) -> Void)?,
               moveAction: @escaping (Int, Int) -> (() -> Void)?) {
        onSelectCallback = onSelect
        onCloseCallback = onClose
        onAddCallback = onAdd
        closableCheck = closable
        onMoveCallback = onMove
        onMoveToOtherPaneCallback = onMoveToOtherPane
        moveActionCheck = moveAction

        let signature = Signature(ids: items.map(\.id), titles: items.map(\.title),
            busy: items.map(\.busy), filePaths: items.map(\.filePath),
            closableFlags: items.map(closable), paneKey: paneKey,
            canStartDrag: canStartDrag, accent: accent)
        let selectionChanged = selectedID != selected
        self.items = items
        selectedID = selected
        self.paneKey = paneKey
        guard signature != lastSignature else {
            if selectionChanged {
                for chip in chipViews { chip.applySelection(chip.item.id == selected, accent: accent) }
                scrollSelectedChipIntoView()
            }
            return
        }
        lastSignature = signature
        rebuild(canStartDrag: canStartDrag, accent: accent)
    }

    private func rebuild(canStartDrag: Bool, accent: NSColor) {
        for view in arrangedSubviews {
            removeArrangedSubview(view)
            view.removeFromSuperview()
        }
        for item in items {
            let chip = ChatTabChipView(item: item, selected: item.id == selectedID,
                                        closable: closableCheck(item), paneKey: paneKey,
                                        canStartDrag: canStartDrag, accent: accent)
            chip.bar = self
            addArrangedSubview(chip)
            chip.heightAnchor.constraint(equalToConstant: Self.chipHeight).isActive = true
        }
        let plus = makeAddButton()
        addButton = plus
        addArrangedSubview(plus)
        // Keep the indicator above every freshly-added arranged subview.
        dropIndicator.removeFromSuperview()
        addSubview(dropIndicator)
        scrollSelectedChipIntoView()
    }

    private func scrollSelectedChipIntoView() {
        if let chip = chipView(for: selectedID) {
            DispatchQueue.main.async { [weak chip] in
                guard let chip else { return }
                chip.scrollToVisible(chip.bounds)
            }
        }
    }

    private func makeAddButton() -> NSButton {
        let button = NSButton(image: NSImage(systemSymbolName: "plus", accessibilityDescription: "New chat tab")
                                ?? NSImage(), target: self, action: #selector(addTapped))
        button.isBordered = false
        button.imagePosition = .imageOnly
        button.toolTip = "New chat tab"
        button.translatesAutoresizingMaskIntoConstraints = false
        button.widthAnchor.constraint(equalToConstant: 22).isActive = true
        button.heightAnchor.constraint(equalToConstant: Self.chipHeight).isActive = true
        return button
    }

    @objc private func addTapped() { onAddCallback?() }

    func chipView(for id: Int) -> ChatTabChipView? {
        arrangedSubviews.compactMap { $0 as? ChatTabChipView }.first { $0.item.id == id }
    }

    private var chipViews: [ChatTabChipView] { arrangedSubviews.compactMap { $0 as? ChatTabChipView } }

    // MARK: actions chips call into (the bar always has the LATEST closures)

    func selectChip(_ id: Int) { onSelectCallback?(id) }
    func closeChip(_ id: Int) { onCloseCallback?(id) }
    func moveToOtherPane(_ id: Int) { onMoveToOtherPaneCallback?(id) }
    func moveAction(for id: Int, offset: Int) -> (() -> Void)? { moveActionCheck(id, offset) }

    // MARK: drag / drop

    /// Where a drop AT `point` (bar-local coordinates) would land: after
    /// every chip whose midpoint the cursor is past -- Pathem's
    /// `insertionIndex(at:)`, unchanged.
    func insertionSlot(at point: NSPoint) -> Int {
        var slot = 0
        for (i, chip) in chipViews.enumerated() where point.x > chip.frame.midX { slot = i + 1 }
        return slot
    }

    private func showIndicator(atSlot slot: Int?, accent: NSColor) {
        guard let slot else { dropIndicator.isHidden = true; return }
        let chips = chipViews
        let x: CGFloat
        if chips.isEmpty {
            x = bounds.minX + 2
        } else if slot >= chips.count {
            x = chips[chips.count - 1].frame.maxX + spacing / 2
        } else {
            x = chips[slot].frame.minX - spacing / 2
        }
        dropIndicator.layer?.backgroundColor = accent.cgColor
        dropIndicator.frame = NSRect(x: x, y: 3, width: 2, height: max(0, bounds.height - 6))
        dropIndicator.isHidden = false
    }

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation { update(sender) }
    override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation { update(sender) }
    override func draggingExited(_ sender: NSDraggingInfo?) {
        showIndicator(atSlot: nil, accent: lastSignature?.accent ?? .controlAccentColor)
    }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        showIndicator(atSlot: nil, accent: lastSignature?.accent ?? .controlAccentColor)
        guard let onMove = onMoveCallback,
              let payload = ChatTabDragPasteboard.payload(sender.draggingPasteboard) else { return false }
        let slot = insertionSlot(at: convert(sender.draggingLocation, from: nil))
        let before = ChatTabStrip.beforeID(in: items, forSlot: slot)
        onMove(payload.pane, payload.id, before)
        return true
    }

    private func update(_ sender: NSDraggingInfo) -> NSDragOperation {
        // Accepting a drop needs only `onMove` -- NOT `canStartDrag` -- so
        // a strip with no own pane key (a snapshot/off-screen call site, or
        // one whose chips can't be dragged OUT) can still accept a drop
        // from elsewhere, matching the old per-pill `.dropDestination`'s
        // unconditional-on-`onMove` gate.
        guard onMoveCallback != nil,
              ChatTabDragPasteboard.payload(sender.draggingPasteboard) != nil else { return [] }
        showIndicator(atSlot: insertionSlot(at: convert(sender.draggingLocation, from: nil)),
                      accent: lastSignature?.accent ?? .controlAccentColor)
        return .move
    }
}

/// A thin vertical line showing where a dragged tab would land. Positioned
/// via raw frame math (not Auto Layout) inside the bar's own coordinate
/// space, exactly like Pathem's `dropIndicator`. No animation on show/hide
/// -- the render doctrine's Motion.animation convention is for things that
/// DO animate; the simplest Reduce-Motion-safe choice here is to not
/// animate at all.
private final class ChatTabDropIndicatorView: NSView {
    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }
    override var isFlipped: Bool { false }
}

/// One AppKit chat-tab chip: the entire area selects (on mouseDown, Pathem's
/// "clicking a tab still selects it immediately" -- see
/// docs/design-tab-strip-appkit-drag.md's "Disclosed behavior changes"), a
/// 6pt `mouseDragged` threshold starts a real `NSDraggingSession` carrying
/// the chip's OWN cached pixels as the drag image -- the direct fix for the
/// owner's "opaque accent-blue capsule, not the tab" screenshot: the drag
/// image IS the tab, not a decorative substitute.
final class ChatTabChipView: NSView, NSDraggingSource {
    weak var bar: ChatTabBarView?
    let item: ChatTabStrip.Item
    private let isClosable: Bool
    private let canStartDrag: Bool
    private let paneKey: String

    private var pressStart: NSPoint?
    private var dragging = false
    private var closeButton: NSButton?
    private let iconView = NSImageView()
    private let titleField = NSTextField(labelWithString: "")

    /// Resolved fresh by `menu(for:)`/`accessibilityCustomActions()` at
    /// invocation time (they depend on the BAR's current `moveAction`/
    /// `onMoveToOtherPane`, which can change between rebuilds); the chip's
    /// own @objc handlers below just call whichever was resolved last.
    private var pendingMoveLeft: (() -> Void)?
    private var pendingMoveRight: (() -> Void)?
    private var pendingMoveOther: (() -> Void)?

    init(item: ChatTabStrip.Item, selected: Bool, closable: Bool, paneKey: String,
         canStartDrag: Bool, accent: NSColor) {
        self.item = item
        self.isClosable = closable
        self.paneKey = paneKey
        self.canStartDrag = canStartDrag
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false
        wantsLayer = true
        layer?.cornerRadius = ChatTabBarView.chipHeight / 2
        applySelection(selected, accent: accent)
        widthAnchor.constraint(lessThanOrEqualToConstant: 200).isActive = true
        build()
        // Mission 662 task 9 / Mission ???'s drag probe (ChatTabClickLiveProbe.swift
        // / ChatTabDragLiveProbe.swift): a real-window geometry witness, gated
        // behind the SAME env-var checks as before. The chip IS a real NSView
        // now, so it registers ITSELF -- no separate overlay/FrameProbe needed
        // (the old `ChatTabPillFrameProbe` is deleted).
        if ChatTabClickLiveProbe.enabled || ChatTabDragLiveProbe.enabled {
            ChatTabClickLiveProbe.register(self, paneKey: paneKey, id: item.id)
        }
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    fileprivate func applySelection(_ selected: Bool, accent: NSColor) {
        layer?.backgroundColor = (selected ? accent.withAlphaComponent(0.20)
                                            : NSColor.labelColor.withAlphaComponent(0.08)).cgColor
    }

    private func build() {
        let symbolName = item.filePath != nil ? "doc.text" : (item.busy ? "circle.fill" : "bubble.left")
        iconView.image = NSImage(systemSymbolName: symbolName, accessibilityDescription: nil)
        iconView.symbolConfiguration = NSImage.SymbolConfiguration(pointSize: 10, weight: .regular)
        iconView.contentTintColor = item.busy ? .controlAccentColor : .secondaryLabelColor
        iconView.translatesAutoresizingMaskIntoConstraints = false
        iconView.setContentHuggingPriority(.required, for: .horizontal)
        addSubview(iconView)

        titleField.stringValue = item.displayTitle
        titleField.font = .systemFont(ofSize: 11)
        titleField.textColor = .labelColor
        titleField.lineBreakMode = item.filePath == nil ? .byTruncatingTail : .byTruncatingMiddle
        titleField.translatesAutoresizingMaskIntoConstraints = false
        addSubview(titleField)

        NSLayoutConstraint.activate([
            iconView.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 8),
            iconView.centerYAnchor.constraint(equalTo: centerYAnchor),
            iconView.widthAnchor.constraint(equalToConstant: 12),
            iconView.heightAnchor.constraint(equalToConstant: 12),
            titleField.leadingAnchor.constraint(equalTo: iconView.trailingAnchor, constant: 4),
            titleField.centerYAnchor.constraint(equalTo: centerYAnchor),
            titleField.widthAnchor.constraint(lessThanOrEqualToConstant: 120),
        ])

        if isClosable {
            let close = NSButton(image: NSImage(systemSymbolName: "xmark",
                                                 accessibilityDescription: "Close \(item.title)") ?? NSImage(),
                                 target: self, action: #selector(closeTapped))
            close.isBordered = false
            close.imagePosition = .imageOnly
            close.toolTip = "Close \(item.title)"
            close.translatesAutoresizingMaskIntoConstraints = false
            addSubview(close)
            closeButton = close
            NSLayoutConstraint.activate([
                close.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -6),
                close.centerYAnchor.constraint(equalTo: centerYAnchor),
                close.widthAnchor.constraint(equalToConstant: 16),
                close.heightAnchor.constraint(equalToConstant: 16),
                titleField.trailingAnchor.constraint(lessThanOrEqualTo: close.leadingAnchor, constant: -4),
            ])
        } else {
            titleField.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -8).isActive = true
        }
    }

    @objc private func closeTapped() { bar?.closeChip(item.id) }

    /// The whole chip selects (clicking padding or empty space counts, not
    /// just the label); only the close button is carved out. Mirrors
    /// Pathem's `TabChipView.hitTest`.
    override func hitTest(_ point: NSPoint) -> NSView? {
        let local = convert(point, from: superview)
        guard bounds.contains(local) else { return nil }
        if let close = closeButton, !close.isHidden, close.frame.contains(local) { return close }
        return self
    }

    // Click vs drag via the standard responder overrides (Pathem's own
    // comment on `TabChipView.mouseDown` applies verbatim here): pumping
    // the event queue to distinguish a click from a drag races a quick
    // flick and can strand an orphaned `NSDraggingSession`; `mouseDragged`
    // only fires while the button is down, so a session can never begin
    // after release.
    override func mouseDown(with event: NSEvent) {
        pressStart = event.locationInWindow
        dragging = false
        bar?.selectChip(item.id)  // selects immediately, even if a drag follows
    }

    override func mouseDragged(with event: NSEvent) {
        guard canStartDrag, let start = pressStart, !dragging else { return }
        let point = event.locationInWindow
        guard abs(point.x - start.x) > 6 || abs(point.y - start.y) > 6 else { return }
        dragging = true
        let pasteboardItem = ChatTabDragPasteboard.item(pane: paneKey, id: item.id)
        let draggingItem = NSDraggingItem(pasteboardWriter: pasteboardItem)
        draggingItem.setDraggingFrame(bounds, contents: snapshot())
        beginDraggingSession(with: [draggingItem], event: event, source: self)
    }

    override func mouseUp(with event: NSEvent) {
        pressStart = nil
        dragging = false
    }

    func draggingSession(_ session: NSDraggingSession,
                          sourceOperationMaskFor context: NSDraggingContext) -> NSDragOperation {
        .move  // a tab is always MOVED, never copied -- reorder, cross-pane, or nowhere
    }

    func draggingSession(_ session: NSDraggingSession, endedAt screenPoint: NSPoint,
                          operation: NSDragOperation) {
        // Tear-off is explicitly out of scope (docs/design-tab-strip-appkit-drag.md's
        // "Disclosed behavior changes"): a drop with no valid target is a
        // no-op, byte-for-byte the old SwiftUI drag source's behavior (it
        // had no "dropped outside" concept at all).
        pressStart = nil
        dragging = false
    }

    /// The chip's own pixels, so the thing under the cursor looks like the
    /// tab being dragged -- the direct fix for the owner's screenshot.
    private func snapshot() -> NSImage {
        guard let rep = bitmapImageRepForCachingDisplay(in: bounds) else { return NSImage(size: bounds.size) }
        cacheDisplay(in: bounds, to: rep)
        let image = NSImage(size: bounds.size)
        image.addRepresentation(rep)
        return image
    }

    // MARK: context menu (Move Left / Move Right / Move to Other Pane --
    // unchanged availability rule, `ChatTabStrip.moveAction`)

    override func menu(for event: NSEvent) -> NSMenu? {
        guard let bar else { return nil }
        pendingMoveLeft = bar.moveAction(for: item.id, offset: -1)
        pendingMoveRight = bar.moveAction(for: item.id, offset: 1)
        if bar.hasMoveToOtherPane {
            let id = item.id
            pendingMoveOther = { [weak bar] in bar?.moveToOtherPane(id) }
        } else {
            pendingMoveOther = nil
        }
        guard pendingMoveLeft != nil || pendingMoveRight != nil || pendingMoveOther != nil else { return nil }
        let menu = NSMenu()
        if pendingMoveLeft != nil {
            menu.addItem(withTitle: "Move Left", action: #selector(moveLeftTapped), keyEquivalent: "")
                .target = self
        }
        if pendingMoveRight != nil {
            menu.addItem(withTitle: "Move Right", action: #selector(moveRightTapped), keyEquivalent: "")
                .target = self
        }
        if pendingMoveOther != nil {
            menu.addItem(withTitle: "Move to Other Pane", action: #selector(moveOtherTapped), keyEquivalent: "")
                .target = self
        }
        return menu
    }

    @objc private func moveLeftTapped() { pendingMoveLeft?() }
    @objc private func moveRightTapped() { pendingMoveRight?() }
    @objc private func moveOtherTapped() { pendingMoveOther?() }

    // MARK: accessibility (VoiceOver parity with the old SwiftUI pill)

    override func accessibilityRole() -> NSAccessibility.Role? { .button }
    override func isAccessibilityElement() -> Bool { true }
    override func accessibilityLabel() -> String? { item.accessibilityText }
    override func accessibilityHelp() -> String? { item.helpText }
    override func accessibilityPerformPress() -> Bool {
        bar?.selectChip(item.id)
        return true
    }

    override func accessibilityCustomActions() -> [NSAccessibilityCustomAction]? {
        guard let bar else { return nil }
        var actions: [NSAccessibilityCustomAction] = []
        if let left = bar.moveAction(for: item.id, offset: -1) {
            actions.append(NSAccessibilityCustomAction(name: "Move Left") { left(); return true })
        }
        if let right = bar.moveAction(for: item.id, offset: 1) {
            actions.append(NSAccessibilityCustomAction(name: "Move Right") { right(); return true })
        }
        if bar.hasMoveToOtherPane {
            let id = item.id
            actions.append(NSAccessibilityCustomAction(name: "Move to Other Pane") { [weak bar] in
                bar?.moveToOtherPane(id)
                return true
            })
        }
        return actions.isEmpty ? nil : actions
    }
}
