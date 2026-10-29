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
    var hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)? = nil
    var hoverScope: String = ""

    // Theming (design doc's "Theming" section): resolved exactly the way
    // `TerminalPane` resolves its own AppKit-surface accent -- the one
    // other precedent for a themed AppKit view in this codebase.
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @ThemeGeneration private var themeGen
    // Toolbar chrome style (ToolbarChrome.swift): "" follows the active
    // theme's own chrome.toolbar_style, else pins glass/underline. Lives
    // next to the theme @AppStorage keys above since it resolves through
    // the same ThemeStore read.
    @AppStorage(ThemePrefs.toolbarStyleKey) private var toolbarStyleRaw = ""

    private var accent: NSColor {
        if let theme = ThemeStore.current, let color = NSColor(hex: theme.accent) { return color }
        if let c = AccentChoice(rawValue: accentName)?.color { return NSColor(c) }
        return .controlAccentColor
    }

    var body: some View {
        let _ = themeGen  // re-applies the bar's chip colors on a theme change
        ScrollView(.horizontal, showsIndicators: false) {
            ChatTabBarRepresentable(items: items, selected: selected, paneKey: paneKey,
                                     accent: accent, themeGeneration: themeGen, style: ToolbarChromeStyle.current(prefRaw: toolbarStyleRaw),
                                     dark: ToolbarChromeAppearance.isDark(appearanceModeRaw: appearanceMode),
                                     onSelect: onSelect, onClose: onClose,
                                     onAdd: onAdd, closable: closable, onMove: onMove,
                                     onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction,
                                     hoverSnapshot: hoverSnapshot, hoverScope: hoverScope)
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
    // A surface-only theme change can leave accent, style and dark unchanged.
    // Carry its generation across the representable boundary so updateNSView
    // repaints the existing track without rebuilding a pressed chip.
    let themeGeneration: Int
    let style: ToolbarChromeStyle
    let dark: Bool
    let onSelect: (Int) -> Void
    let onClose: (Int) -> Void
    let onAdd: () -> Void
    let closable: (ChatTabStrip.Item) -> Bool
    let onMove: ((String, Int, Int?) -> Void)?
    let onMoveToOtherPane: ((Int) -> Void)?
    let moveAction: (Int, Int) -> (() -> Void)?
    var hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)? = nil
    var hoverScope: String = ""

    func makeNSView(context: Context) -> ChatTabBarView { ChatTabBarView() }

    func updateNSView(_ bar: ChatTabBarView, context: Context) {
        // Dragging a tab OUT (starting a session) needs both a destination
        // callback AND a known origin pane -- the exact condition the old
        // per-pill `.draggable` gated on (ChatTabStrip's doc history).
        // ACCEPTING a drop only needs `onMove`; an empty `paneKey` strip
        // (a snapshot/off-screen call site) still used to accept drops in
        // the old code, so that stays true here too.
        bar.apply(items: items, selected: selected, paneKey: paneKey, accent: accent, style: style,
                  dark: dark, canStartDrag: onMove != nil && !paneKey.isEmpty,
                  onSelect: onSelect, onClose: onClose, onAdd: onAdd, closable: closable,
                  onMove: onMove, onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction,
                  hoverSnapshot: hoverSnapshot, hoverScope: hoverScope)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ChatTabBarView, context: Context) -> CGSize? {
        let fitting = nsView.fittingSize
        return CGSize(width: fitting.width, height: max(ChatTabBarView.chipHeight, fitting.height))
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
    static let chipHeight: CGFloat = 28

    private(set) var items: [ChatTabStrip.Item] = []
    private(set) var selectedID: Int = -1
    private(set) var paneKey: String = ""
    private(set) var mountGeneration: UInt64 = 0
    private(set) var hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)?

    private var onSelectCallback: ((Int) -> Void)?
    private var onCloseCallback: ((Int) -> Void)?
    private var onAddCallback: (() -> Void)?
    private var closableCheck: (ChatTabStrip.Item) -> Bool = { _ in false }
    private var onMoveCallback: ((String, Int, Int?) -> Void)?
    private var onMoveToOtherPaneCallback: ((Int) -> Void)?
    private var moveActionCheck: (Int, Int) -> (() -> Void)? = { _, _ in nil }

    private let dropIndicator = ChatTabDropIndicatorView()
    private var addButton: NSButton?
    private var style: ToolbarChromeStyle = .glass
    private var dark = false
    // Both exist from init (never conditionally allocated/deallocated on a
    // style toggle); `isHidden` alone switches which one draws -- see
    // ToolbarChrome.swift's doctrine comment. Positioned via `layout()`,
    // the same raw-frame-math discipline `dropIndicator` already uses.
    private let glassTrack = ToolbarGlassTrackView()
    private let hairline = ToolbarHairlineView()
    private var lastStyle: ToolbarChromeStyle?
    // PRESS-IN-FLIGHT TRACKING (coordinator fix 2026-10-15, alongside Codex's
    // 21504c8e "preserve pressed chip across selection updates"): a chip
    // reports mouseDown/mouseUp/drag-end here. A STYLE change (track/hairline
    // visibility, per-chip fill shape, the underline accent bar) genuinely
    // needs a rebuild -- unlike a bare selection change, it can't be painted
    // in place -- but rebuilding while a chip is mid-press/drag would detach
    // AppKit's pressed source exactly the way the selection bug did. So a
    // style-only rebuild is DEFERRED while any chip reports a press in
    // flight, and replayed the instant the last one ends.
    private var pressedChipCount = 0
    private var deferredStyleRebuild: (() -> Void)?

    func chipPressBegan() { pressedChipCount += 1 }
    func chipPressEnded() {
        pressedChipCount = max(0, pressedChipCount - 1)
        if pressedChipCount == 0, let deferred = deferredStyleRebuild {
            deferredStyleRebuild = nil
            deferred()
        }
    }

    /// Data that requires rebuilding the chips (STRUCTURAL, not selection
    /// and not style -- see `lastStyle`/`pressedChipCount` above). Selection
    /// is painted in place via `applySelection` (Codex 21504c8e): mouseDown
    /// selects before mouseDragged, so replacing the pressed chip here would
    /// detach AppKit's drag source mid-gesture. Closures are excluded by
    /// design (the render-performance doctrine's "equatable child structs,
    /// closures excluded" rule, applied to an AppKit rebuild gate instead
    /// of a SwiftUI one): the bar always stores the LATEST closures, so an
    /// unrelated re-render that only rebinds callbacks never pays a
    /// subview teardown/rebuild it has no visible effect.
    private struct Signature: Equatable {
        let ids: [Int]
        let titles: [String]
        let modelLabels: [String?]
        let efforts: [String]
        let busy: [Bool]
        let filePaths: [String?]
        let closableFlags: [Bool]
        let paneKey: String
        let hoverScope: String
        let canStartDrag: Bool
        let accent: NSColor
        let dark: Bool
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
        // Added FIRST (and never removed), so both stay behind every
        // arranged chip in z-order -- rebuild() only adds/removes chips.
        glassTrack.isHidden = true
        addSubview(glassTrack)
        hairline.isHidden = true
        addSubview(hairline)
        dropIndicator.isHidden = true
        addSubview(dropIndicator)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    var hasMoveToOtherPane: Bool { onMoveToOtherPaneCallback != nil }

    func apply(items: [ChatTabStrip.Item], selected: Int, paneKey: String, accent: NSColor,
               style: ToolbarChromeStyle, dark: Bool, canStartDrag: Bool,
               onSelect: @escaping (Int) -> Void, onClose: @escaping (Int) -> Void,
               onAdd: @escaping () -> Void, closable: @escaping (ChatTabStrip.Item) -> Bool,
               onMove: ((String, Int, Int?) -> Void)?, onMoveToOtherPane: ((Int) -> Void)?,
               moveAction: @escaping (Int, Int) -> (() -> Void)?,
               hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)? = nil,
               hoverScope: String = "") {
        onSelectCallback = onSelect
        onCloseCallback = onClose
        onAddCallback = onAdd
        closableCheck = closable
        onMoveCallback = onMove
        onMoveToOtherPaneCallback = onMoveToOtherPane
        moveActionCheck = moveAction
        let hoverCapabilityChanged = (self.hoverSnapshot != nil) != (hoverSnapshot != nil)
        self.hoverSnapshot = hoverSnapshot
        if hoverCapabilityChanged { chipViews.forEach { $0.refreshHoverCapability() } }

        let signature = Signature(ids: items.map(\.id), titles: items.map(\.title),
            modelLabels: items.map(\.modelLabel), efforts: items.map(\.effort),
            busy: items.map(\.busy), filePaths: items.map(\.filePath),
            closableFlags: items.map(closable), paneKey: paneKey, hoverScope: hoverScope,
            canStartDrag: canStartDrag, accent: accent, dark: dark)
        let selectionChanged = selectedID != selected
        let structuralChanged = signature != lastSignature
        let styleChanged = style != lastStyle
        self.items = items
        selectedID = selected
        self.paneKey = paneKey
        self.dark = dark

        glassTrack.update(accent: accent, dark: dark)

        // A request returning to the rendered style supersedes any style
        // captured earlier in this press. Keep the pressed chip attached.
        if !styleChanged { deferredStyleRebuild = nil }
        guard structuralChanged || styleChanged else {
            if selectionChanged {
                for chip in chipViews { chip.applySelection(chip.item.id == selected, accent: accent) }
                scrollSelectedChipIntoView()
            }
            return
        }
        if structuralChanged {
            // Items/paneKey/canStartDrag/accent changed -- rebuild now.
            // Unlike a bare style change, a structural change mid-press is
            // not specially deferred (matches Codex 21504c8e's scope: it
            // closes the selection-on-mouseDown class, not every rebuild
            // trigger; the item list itself changing mid-drag is a
            // pre-existing, separate edge case this fix does not claim to
            // cover).
            lastSignature = signature
            self.style = style
            lastStyle = style
            deferredStyleRebuild = nil // superseded by this immediate rebuild
            rebuild(canStartDrag: canStartDrag, accent: accent)
        } else {
            // ONLY the style changed. Rebuilding tears down every chip
            // (including a pressed/mid-drag one, detaching it from AppKit's
            // drag tracking exactly like the selection bug) -- so defer
            // while any chip reports a press in flight, and replay the
            // instant the last one ends (chipPressEnded).
            lastSignature = signature
            if pressedChipCount == 0 {
                self.style = style
                lastStyle = style
                rebuild(canStartDrag: canStartDrag, accent: accent)
            } else {
                // The style rebuild waits, but selection is independent:
                // paint the currently mounted chips using their own style.
                if selectionChanged {
                    for chip in chipViews { chip.applySelection(chip.item.id == selected, accent: accent) }
                    scrollSelectedChipIntoView()
                }
                deferredStyleRebuild = { [weak self] in
                    guard let self else { return }
                    self.style = style
                    self.lastStyle = style
                    self.rebuild(canStartDrag: canStartDrag, accent: accent)
                }
            }
        }
    }

    private func rebuild(canStartDrag: Bool, accent: NSColor) {
        mountGeneration &+= 1
        for view in arrangedSubviews {
            removeArrangedSubview(view)
            view.removeFromSuperview()
        }
        // Style reconfiguration happens HERE -- gated behind the same
        // structural/style-change check as everything else, so a re-render
        // that doesn't change anything never touches these (no per-frame
        // work).
        edgeInsets = style == .glass
            ? NSEdgeInsets(top: 3, left: 6, bottom: 3, right: 6)
            : NSEdgeInsets(top: 0, left: 0, bottom: 0, right: 0)
        glassTrack.isHidden = style != .glass
        if style == .glass { glassTrack.update(accent: accent, dark: dark) }
        hairline.isHidden = style != .underline
        for item in items {
            let chip = ChatTabChipView(item: item, selected: item.id == selectedID,
                                        closable: closableCheck(item), paneKey: paneKey,
                                        canStartDrag: canStartDrag, accent: accent, style: style)
            chip.bar = self
            chip.refreshHoverCapability()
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
        needsLayout = true
    }

    private func scrollSelectedChipIntoView() {
        if let chip = chipView(for: selectedID) {
            DispatchQueue.main.async { [weak chip] in
                guard let chip else { return }
                chip.scrollToVisible(chip.bounds)
            }
        }
    }

    /// Positions the shared track/hairline to the bar's current bounds --
    /// raw frame math (not Auto Layout), matching `dropIndicator`. Runs on
    /// every layout pass (AppKit only calls this when something actually
    /// invalidated layout), never per animation frame.
    override func layout() {
        super.layout()
        glassTrack.layoutTrack(in: bounds)
        hairline.layoutHairline(in: bounds)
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
final class ChatTabChipView: NSView, NSDraggingSource, NSMenuDelegate {
    weak var bar: ChatTabBarView?
    let item: ChatTabStrip.Item
    private let isClosable: Bool
    private let canStartDrag: Bool
    private let paneKey: String
    private let style: ToolbarChromeStyle

    private var pressStart: NSPoint?
    private var dragging = false
    private var pressCounted = false
    private var closeButton: NSButton?
    private let iconView = NSImageView()
    private let titleField = NSTextField(labelWithString: "")
    private var selectedForAppearance = false
    private var pointerInside = false
    // Always created (never conditionally added post-init); `applySelection`
    // toggles `isHidden` so a selection change can repaint it IN PLACE
    // without rebuilding the chip -- see ChatTabBarView's press-in-flight
    // doctrine comment.
    private let underlineAccentBar = ToolbarUnderlineAccentBar()

    /// Resolved fresh by `menu(for:)`/`accessibilityCustomActions()` at
    /// invocation time (they depend on the BAR's current `moveAction`/
    /// `onMoveToOtherPane`, which can change between rebuilds); the chip's
    /// own @objc handlers below just call whichever was resolved last.
    private var pendingMoveLeft: (() -> Void)?
    private var pendingMoveRight: (() -> Void)?
    private var pendingMoveOther: (() -> Void)?
    private let hoverOwner = UUID()
    private var hoverGeneration: UInt64 = 0
    private var hoverTask: Task<Void, Never>?
    private var hoverTrackingArea: NSTrackingArea?
    /// True from `menu(for:)` opening a REAL context menu until that menu's
    /// `menuDidClose` fires. Checked by `admitsHover` so a dwell Task that
    /// was already past its sleep (scheduled before the right-click, not
    /// yet resumed) cannot show the card while the menu is up -- the
    /// mechanism behind the owner's 2026-10-28 report ("the context menu is
    /// obscured by the tooltip") was exactly this: a delayed dwell `show()`
    /// firing AFTER the menu had already opened, re-ordering the
    /// click-through hover panel to the front at the SAME `.popUpMenu`
    /// window level the menu itself uses.
    private var menuOpen = false

    init(item: ChatTabStrip.Item, selected: Bool, closable: Bool, paneKey: String,
         canStartDrag: Bool, accent: NSColor, style: ToolbarChromeStyle) {
        self.item = item
        self.isClosable = closable
        self.paneKey = paneKey
        self.canStartDrag = canStartDrag
        self.style = style
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false
        wantsLayer = true
        layer?.cornerRadius = Radius.sm
        widthAnchor.constraint(lessThanOrEqualToConstant: 240).isActive = true
        build(accent: accent)
        underlineAccentBar.translatesAutoresizingMaskIntoConstraints = false
        addSubview(underlineAccentBar)
        NSLayoutConstraint.activate([
            underlineAccentBar.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 8),
            underlineAccentBar.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -8),
            underlineAccentBar.bottomAnchor.constraint(equalTo: bottomAnchor),
            underlineAccentBar.heightAnchor.constraint(equalToConstant: 2),
        ])
        applySelection(selected, accent: accent)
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

    /// Repaints selection IN PLACE -- fill, border, and the underline accent
    /// bar -- without touching the chip's identity or subview tree. Callable
    /// post-init from `ChatTabBarView.apply` when only `selected` changed
    /// (Codex 21504c8e's fix, extended here to the two more style-dependent
    /// affordances this file added: the glass border ring and the underline
    /// accent bar). `style` is fixed per chip (a style change always
    /// rebuilds -- see ChatTabBarView), so this only ever varies `selected`.
    fileprivate func applySelection(_ selected: Bool, accent: NSColor) {
        selectedForAppearance = selected
        titleField.font = .systemFont(ofSize: 12, weight: selected ? .medium : .regular)
        titleField.textColor = selected ? .labelColor : .secondaryLabelColor
        iconView.contentTintColor = item.busy ? accent : .secondaryLabelColor
        updateCloseAppearance()
        layer?.backgroundColor = ToolbarChromeChip.fill(selected: selected, style: style, accent: accent).cgColor
        if let border = ToolbarChromeChip.border(selected: selected, style: style, accent: accent) {
            layer?.borderWidth = 1
            layer?.borderColor = border.cgColor
        } else {
            layer?.borderWidth = 0
        }
        underlineAccentBar.isHidden = !(style == .underline && selected)
        if style == .underline && selected { underlineAccentBar.update(accent: accent) }
    }

    private func updateCloseAppearance() {
        // Keep the same close target and AX action even while its glyph is quiet.
        // No hidden/removed view or width change can shift a pressed tab.
        closeButton?.alphaValue = selectedForAppearance || pointerInside ? 0.85 : 0.45
    }

    private func build(accent: NSColor) {
        let showsIcon = item.filePath != nil || item.busy
        if showsIcon {
            let symbolName = item.filePath != nil ? "doc.text" : "circle.fill"
            iconView.image = NSImage(systemSymbolName: symbolName, accessibilityDescription: nil)
            iconView.symbolConfiguration = NSImage.SymbolConfiguration(pointSize: item.busy ? 6 : 10, weight: .regular)
            iconView.contentTintColor = item.busy ? accent : .secondaryLabelColor
            iconView.translatesAutoresizingMaskIntoConstraints = false
            iconView.setContentHuggingPriority(.required, for: .horizontal)
            addSubview(iconView)
            NSLayoutConstraint.activate([
                iconView.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 8),
                iconView.centerYAnchor.constraint(equalTo: centerYAnchor),
                iconView.widthAnchor.constraint(equalToConstant: 12),
                iconView.heightAnchor.constraint(equalToConstant: 12),
            ])
        }
        titleField.stringValue = ChatTargetCaption.nativeLabel(item.displayTitle)
        titleField.font = .systemFont(ofSize: 12)
        titleField.textColor = .labelColor
        // Keep the provider and model identity visible when a
        // model-aware caption exceeds its pixel width. Legacy custom titles
        // retain their existing tail truncation; full evidence stays in AX.
        let hasModelCaption = item.modelLabel?.isEmpty == false
        titleField.lineBreakMode = item.filePath != nil || hasModelCaption
            ? .byTruncatingMiddle : .byTruncatingTail
        titleField.translatesAutoresizingMaskIntoConstraints = false
        titleField.setContentHuggingPriority(.defaultHigh, for: .horizontal)
        addSubview(titleField)
        NSLayoutConstraint.activate([
            titleField.leadingAnchor.constraint(equalTo: showsIcon ? iconView.trailingAnchor : leadingAnchor,
                                                constant: showsIcon ? 4 : 10),
            titleField.centerYAnchor.constraint(equalTo: centerYAnchor),
            titleField.widthAnchor.constraint(lessThanOrEqualToConstant: 176),
        ])

        if isClosable {
            let close = NSButton(image: NSImage(systemSymbolName: "xmark",
                                                 accessibilityDescription: "Close \(item.title)") ?? NSImage(),
                                 target: self, action: #selector(closeTapped))
            close.isBordered = false
            close.imagePosition = .imageOnly
            close.contentTintColor = .secondaryLabelColor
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

    @objc private func closeTapped() {
        cancelHover()
        bar?.closeChip(item.id)
    }

    private var hasHoverCard: Bool { item.filePath == nil && bar?.hoverSnapshot != nil }

    fileprivate func refreshHoverCapability() {
        toolTip = hasHoverCard ? nil : item.helpText
        if !hasHoverCard { cancelHover() }
    }

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let hoverTrackingArea { removeTrackingArea(hoverTrackingArea) }
        let area = NSTrackingArea(rect: .zero,
            options: [.mouseEnteredAndExited, .activeInActiveApp, .inVisibleRect],
            owner: self, userInfo: nil)
        addTrackingArea(area)
        hoverTrackingArea = area
    }

    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil { cancelHover() }
        super.viewWillMove(toWindow: newWindow)
    }

    override func mouseEntered(with event: NSEvent) {
        pointerInside = true
        updateCloseAppearance()
        cancelHover()
        guard hasHoverCard, let bar, let window else { return }
        let generation = hoverGeneration
        let mountGeneration = bar.mountGeneration
        hoverTask = Task { @MainActor [weak self, weak bar, weak window] in
            do { try await Task.sleep(nanoseconds: UInt64(SidebarCardHoverIntent.delay * 1_000_000_000)) }
            catch { return }
            guard let self, let bar, let window,
                  self.admitsHover(generation: generation, mount: mountGeneration, bar: bar, window: window),
                  let provider = bar.hoverSnapshot else { return }
            let snapshot = await provider(self.item.id)
            guard !Task.isCancelled,
                  self.admitsHover(generation: generation, mount: mountGeneration, bar: bar, window: window),
                  let snapshot else { return }
            let anchor = window.convertPoint(toScreen: self.convert(NSPoint(x: self.bounds.midX,
                                                                           y: self.bounds.minY), to: nil))
            ChatTabHoverCardController.shared.show(snapshot, owner: self.hoverOwner, near: anchor)
        }
    }

    private func admitsHover(generation: UInt64, mount: UInt64, bar: ChatTabBarView, window: NSWindow) -> Bool {
        hoverGeneration == generation && bar.mountGeneration == mount && self.window === window
            && self.bar === bar && bar.chipView(for: item.id) === self && hasHoverCard && !menuOpen
    }

    override func mouseExited(with event: NSEvent) {
        pointerInside = false
        updateCloseAppearance()
        cancelHover()
    }

    private func cancelHover() {
        hoverGeneration &+= 1
        hoverTask?.cancel()
        hoverTask = nil
        ChatTabHoverCardController.shared.hide(owner: hoverOwner)
    }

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
        cancelHover()
        pressStart = event.locationInWindow
        dragging = false
        pressCounted = true
        bar?.chipPressBegan()  // defers a concurrent style rebuild until this ends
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
        endPressIfCounted()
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
        endPressIfCounted()
    }

    /// A dragging session ends via `draggingSession(endedAt:)`, NOT
    /// `mouseUp` (AppKit hands tracking to the drag session once it
    /// begins) -- a plain click ends via `mouseUp` alone. Both call this,
    /// so the begin/end pair always balances exactly once regardless of
    /// which path the gesture actually took.
    private func endPressIfCounted() {
        guard pressCounted else { return }
        pressCounted = false
        bar?.chipPressEnded()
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
        // cancelHover() both hides an already-visible card for THIS chip and
        // bumps hoverGeneration, invalidating admitsHover's check for any
        // dwell Task already past its sleep but not yet resumed -- so a
        // show() that was about to fire cannot land after this point either.
        // menuOpen then suppresses a FRESH hover for as long as the menu
        // stays open (see its doc comment, and menuDidClose below).
        cancelHover()
        menuOpen = true
        guard let bar else { menuOpen = false; return nil }
        pendingMoveLeft = bar.moveAction(for: item.id, offset: -1)
        pendingMoveRight = bar.moveAction(for: item.id, offset: 1)
        if bar.hasMoveToOtherPane {
            let id = item.id
            pendingMoveOther = { [weak bar] in bar?.moveToOtherPane(id) }
        } else {
            pendingMoveOther = nil
        }
        guard pendingMoveLeft != nil || pendingMoveRight != nil || pendingMoveOther != nil else {
            menuOpen = false
            return nil
        }
        let menu = NSMenu()
        menu.delegate = self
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

    // NSMenuDelegate: the menu this chip vended is actually closing (dismissed,
    // an item chosen, or clicked away) -- only now is a fresh hover dwell
    // allowed to begin again.
    func menuDidClose(_ menu: NSMenu) {
        menuOpen = false
    }

    @objc private func moveLeftTapped() { pendingMoveLeft?() }
    @objc private func moveRightTapped() { pendingMoveRight?() }
    @objc private func moveOtherTapped() { pendingMoveOther?() }

    // MARK: accessibility (VoiceOver parity with the old SwiftUI pill)

    override func accessibilityRole() -> NSAccessibility.Role? { .button }
    override func isAccessibilityElement() -> Bool { true }
    override func accessibilityLabel() -> String? { item.accessibilityText }
    override func accessibilityHelp() -> String? { hasHoverCard ? nil : item.helpText }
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
