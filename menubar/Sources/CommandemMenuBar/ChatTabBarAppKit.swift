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
/// SwiftUI entry point: wraps `ChatTabBarContainerView`
/// (ChatTabBarLayout.swift's `ChatTabWidthPlan` + this file), which owns its
/// OWN internal `NSScrollView` around just the chips plus an always-visible,
/// never-scrolled "+" button. PRIOR DESIGN (superseded, owner screenshot
/// 2026-10-31): this used to wrap the whole `ChatTabBarView` -- "+" button
/// included -- in a plain SwiftUI `ScrollView(.horizontal)`, so a bar wider
/// than the window just ran off the trailing edge with "+" itself clipped in
/// half and no fade/overflow affordance; nothing ever asked a chip to get
/// smaller. `ChatTabBarContainerView` fixes that: chips fit at natural width
/// when there's room, compress evenly toward a floor when there isn't, and
/// only scroll (with an edge fade + an overflow menu) once even floor widths
/// don't fit -- the browser-tab model. The width math itself lives in the
/// pure, unit-tested `ChatTabWidthPlan`; this file only measures and applies.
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
    var tabNameLookup: ((Int) async -> ChatTabNameLookup?)? = nil
    var tabNameIdentity: ((Int) -> [Data]?)? = nil
    var nameCopyFeedback: ((String) -> Void)? = nil
    var providerSeeds: ProviderSeedContext = .production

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
    // Leaf-only subscription; the root pane never observes this display setting.
    @AppStorage("commandem.chatTabIconsOnly") private var iconsOnly = false
    @AppStorage(ChatTabSearchSide.key) private var searchSideRaw = ChatTabSearchSide.default.rawValue
    @AppStorage(TranscriptLookPrefs.colourKey) private var colourLevelRaw = ""
    @AppStorage(StatusPalette.styleKey) private var statusStyleRaw = ""
    @AppStorage(StatusPalette.cbSafeKey) private var legacyStatusCVD = false
    private var statusStyle: StatusPaletteStyle {
        StatusPalette.resolveStyle(privateRequested: PrivateDemoLaunch.requestedInProcess,
            readString: { statusStyleRaw }, readBool: { legacyStatusCVD })
    }

    private var accent: NSColor {
        if let theme = ThemeStore.current, let color = NSColor(hex: theme.accent) { return color }
        if let c = AccentChoice(rawValue: accentName)?.color { return NSColor(c) }
        return .controlAccentColor
    }

    var body: some View {
        let _ = themeGen  // re-applies the bar's chip colors on a theme change
        // No SwiftUI ScrollView here (see the type doc comment above) -- the
        // representable's own NSScrollView handles scrolling internally, so
        // it needs the PARENT's actual proposed width (not a content-hugging
        // one) to decide fit/compress/scroll. `.fixedSize(horizontal: false,
        // ...)` is what makes that width flow through: only the vertical
        // dimension is fixed to the view's own ideal height.
        ChatTabBarRepresentable(items: items, selected: selected, paneKey: paneKey,
                                 accent: accent, themeGeneration: themeGen, style: ToolbarChromeStyle.current(prefRaw: toolbarStyleRaw),
                                 dark: ToolbarChromeAppearance.isDark(appearanceModeRaw: appearanceMode),
                                 colourLevel: ChatColourLevel(rawValue: colourLevelRaw) ?? .chatDefault, statusStyle: statusStyle, iconsOnly: iconsOnly,
                                 searchSide: ChatTabSearchSide.resolve(searchSideRaw),
                                 onSelect: onSelect, onClose: onClose,
                                 onAdd: onAdd, closable: closable, onMove: onMove,
                                 onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction,
                                 hoverSnapshot: hoverSnapshot, hoverScope: hoverScope,
                                 tabNameLookup: tabNameLookup, tabNameIdentity: tabNameIdentity,
                                 nameCopyFeedback: nameCopyFeedback, providerSeeds: providerSeeds)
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
    let colourLevel: ChatColourLevel
    let statusStyle: StatusPaletteStyle
    var iconsOnly: Bool = false
    var searchSide: ChatTabSearchSide = .right
    let onSelect: (Int) -> Void
    let onClose: (Int) -> Void
    let onAdd: () -> Void
    let closable: (ChatTabStrip.Item) -> Bool
    let onMove: ((String, Int, Int?) -> Void)?
    let onMoveToOtherPane: ((Int) -> Void)?
    let moveAction: (Int, Int) -> (() -> Void)?
    var hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)? = nil
    var hoverScope: String = ""
    var tabNameLookup: ((Int) async -> ChatTabNameLookup?)? = nil
    var tabNameIdentity: ((Int) -> [Data]?)? = nil
    var nameCopyFeedback: ((String) -> Void)? = nil
    var providerSeeds: ProviderSeedContext = .production

    func makeNSView(context: Context) -> ChatTabBarContainerView { ChatTabBarContainerView() }

    func updateNSView(_ container: ChatTabBarContainerView, context: Context) {
        // Dragging a tab OUT (starting a session) needs both a destination
        // callback AND a known origin pane -- the exact condition the old
        // per-pill `.draggable` gated on (ChatTabStrip's doc history).
        // ACCEPTING a drop only needs `onMove`; an empty `paneKey` strip
        // (a snapshot/off-screen call site) still used to accept drops in
        // the old code, so that stays true here too.
        container.apply(items: items, selected: selected, paneKey: paneKey, accent: accent, style: style,
                  dark: dark, canStartDrag: onMove != nil && !paneKey.isEmpty,
                  onSelect: onSelect, onClose: onClose, onAdd: onAdd, closable: closable,
                  onMove: onMove, onMoveToOtherPane: onMoveToOtherPane, moveAction: moveAction,
                  hoverSnapshot: hoverSnapshot, hoverScope: hoverScope, iconsOnly: iconsOnly, searchSide: searchSide,
                  tabNameLookup: tabNameLookup, tabNameIdentity: tabNameIdentity,
                                 nameCopyFeedback: nameCopyFeedback, colourLevel: colourLevel, statusStyle: statusStyle, providerSeeds: providerSeeds)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ChatTabBarContainerView, context: Context) -> CGSize? {
        // The container needs the PARENT's actual available width (not a
        // content-hugging one) to decide fit/compress/scroll internally --
        // the whole point of this file's fix (see the type doc comment on
        // `ChatTabBarHost`). A nil/unspecified proposal (an unusual host,
        // e.g. a bare off-screen measurement) falls back to the chip row's
        // own fitting width plus the always-reserved "+" button.
        //
        // HEIGHT reads `nsView.bar.fittingSize`, NOT `nsView.fittingSize`:
        // the container itself has no Auto Layout constraints tying its own
        // size to its content (its subviews are positioned by raw frame
        // math in `reflow()`), so its OWN fittingSize is meaningless: the
        // real, style-dependent row height (28pt `.underline`, 34pt
        // `.glass`) only exists on the chip stack itself.
        let barFitting = nsView.bar.fittingSize
        let width = proposal.width ?? (barFitting.width + ChatTabBarContainerView.addButtonReservedWidth)
        return CGSize(width: width, height: max(ChatTabBarContainerView.barHeight, barFitting.height))
    }
}

/// Which end of the chat tab strip the tab search chip sits at (owner 2026-12-09: a Left or Right
/// setting, default Right). The raw value is the stored preference; unknown values read as Right.
enum ChatTabSearchSide: String, CaseIterable, Identifiable {
    case left, right
    static let key = "commandem.chatTabSearchSide"
    static let `default`: ChatTabSearchSide = .right
    var id: String { rawValue }
    var label: String { self == .left ? "Left" : "Right" }
    static func resolve(_ raw: String?) -> ChatTabSearchSide { raw.flatMap(ChatTabSearchSide.init(rawValue:)) ?? .default }
    static func current(defaults: UserDefaults = .standard) -> ChatTabSearchSide { resolve(defaults.string(forKey: key)) }
}

/// The "+"-always-visible, fit/compress/scroll container around the chip
/// stack. `ChatTabWidthPlan` (ChatTabBarLayout.swift) does the actual width
/// math -- a pure function, unit-tested in isolation; this view supplies its
/// inputs (each chip's own natural width, the space actually available) and
/// applies its result. It owns an internal `NSScrollView` that scrolls ONLY
/// the chips; the "+" button is a sibling, pinned outside that scroll
/// region, so it is NEVER part of what can be clipped or compressed,
/// regardless of chip count or window width -- the direct fix for the owner
/// screenshot (five tabs ran the whole bar, "+" included, off the trailing
/// edge with no affordance).
/// A pointer-only icon button: it never becomes first responder (`refusesFirstResponder` alone does not stop a
/// programmatic `makeFirstResponder`, which is how a focus reset reached it), so it never shows a ring.
final class ChatTabBarIconButton: NSButton {
    override var acceptsFirstResponder: Bool { false }

    /// Chrome-style flat control: transparent at rest, a subtle theme-aware rounded fill only while
    /// the pointer is over it. Only a layer color changes per hover event; nothing is persisted.
    private(set) var isHovering = false
    private var hoverArea: NSTrackingArea?

    override func updateTrackingAreas() {
        super.updateTrackingAreas()
        if let hoverArea { removeTrackingArea(hoverArea) }
        let area = NSTrackingArea(rect: bounds, options: [.mouseEnteredAndExited, .activeInActiveApp, .inVisibleRect],
                                  owner: self, userInfo: nil)
        addTrackingArea(area)
        hoverArea = area
    }
    override func mouseEntered(with event: NSEvent) { setHovering(true) }
    override func mouseExited(with event: NSEvent) { setHovering(false) }
    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyHoverFill()
    }

    func setHovering(_ hovering: Bool) {
        isHovering = hovering
        applyHoverFill()
    }

    private func applyHoverFill() {
        wantsLayer = true
        layer?.cornerCurve = .continuous
        effectiveAppearance.performAsCurrentDrawingAppearance {
            layer?.backgroundColor = isHovering ? NSColor.labelColor.withAlphaComponent(0.09).cgColor : nil
        }
    }
}

final class ChatTabBarContainerView: NSView {
    // Matches `ChatTabBarView.chipHeight`, NOT its (unused-for-sizing)
    // `.barHeight` constant -- the old `ChatTabBarRepresentable.sizeThatFits`
    // reported `max(ChatTabBarView.chipHeight, fitting.height)`, and this
    // preserves that exact rendered row height.
    static let barHeight: CGFloat = ChatTabBarView.chipHeight
    private static let addButtonWidth: CGFloat = 28
    static var addButtonReservedWidth: CGFloat { addButtonWidth }
    static let overflowButtonWidth: CGFloat = 28
    static let edgeFadeWidth: CGFloat = 18
    private static let trailingGap: CGFloat = 2
    /// Clear space between the tab strip's rounded end and the search chip, so the chip never
    /// butts against or overlaps the strip's border.
    static let searchLeadGap: CGFloat = 6
    private var chromeStyle: ToolbarChromeStyle = .glass
    private var searchSide: ChatTabSearchSide = .right

    let bar = ChatTabBarView()
    private let scrollView = NSScrollView()
    private let addButton: NSButton
    private let overflowButton: NSButton
    private let fadeLeading = ChatTabEdgeFadeView(leading: true)
    private let fadeTrailing = ChatTabEdgeFadeView(leading: false)

    private var onAddCallback: (() -> Void)?
    private var searchOnSelect: ((Int) -> Void)?
    private var searchOnClose: ((Int) -> Void)?
    private var searchPaneKey = ""
    private var searchPopover: NSPopover?
    private var searchModel: ChatTabSearchModel?
    private struct SelectedRevealState: Equatable {
        let viewportSize: NSSize
        let documentSize: NSSize
        let selectedID: Int
        let mountGeneration: UInt64
    }
    private var selectedRevealState: SelectedRevealState?
    private var selectedRevealQueued = false
    /// True once even floor-width chips do not fit the scroll viewport.
    /// Controls edge fades and is also read by geometry probes.
    private(set) var overflowing = false

    override init(frame: NSRect) {
        addButton = ChatTabBarContainerView.makeIconButton(systemSymbolName: "plus",
            accessibilityDescription: "New chat tab", toolTip: "New chat tab")
        overflowButton = ChatTabBarContainerView.makeIconButton(systemSymbolName: "chevron.down",
            accessibilityDescription: "Search tabs", toolTip: "Search tabs (\u{2325}\u{2318}A)")
        super.init(frame: frame)
        translatesAutoresizingMaskIntoConstraints = false
        overflowButton.imagePosition = .imageLeading
        overflowButton.font = .monospacedDigitSystemFont(ofSize: 11, weight: .medium)
        // Flat like Chrome's tab-search control: no resting plate, hover fill only (owner 2026-12-09).
        (overflowButton as? ChatTabBarIconButton)?.setHovering(false)
        overflowButton.contentTintColor = .secondaryLabelColor
        addButton.contentTintColor = .secondaryLabelColor
        (addButton as? ChatTabBarIconButton)?.setHovering(false)

        scrollView.drawsBackground = false
        scrollView.hasHorizontalScroller = false
        scrollView.hasVerticalScroller = false
        scrollView.horizontalScrollElasticity = .automatic
        scrollView.verticalScrollElasticity = .none
        scrollView.automaticallyAdjustsContentInsets = false
        // reflow owns this viewport's frame. Disabling mask translation
        // let document Auto Layout collapse it to 0x0: the add button still
        // worked, but native chip hit tests stopped at the container.
        scrollView.translatesAutoresizingMaskIntoConstraints = true
        scrollView.documentView = bar
        // Scrolling-with-Auto-Layout: pin only the LEADING edge and TOP
        // corner, deliberately with NO height or width constraint on `bar`
        // itself -- its own intrinsic content size (chip heights + its
        // style-dependent `edgeInsets`, same as before this file's fix:
        // 28pt under `.underline`, 34pt under `.glass`'s extra 3pt top/
        // bottom breathing room) must keep driving both dimensions. An
        // explicit height constraint here was tried and WRONG: it forced
        // every style to the floor height and silently ate the glass
        // style's vertical padding (caught by
        // ToolbarComposerRedesignTests.testMountedProjectControlsHaveSymmetricVerticalRoom,
        // which asserts the chat strip and the project toolbar share the
        // same control height).
        NSLayoutConstraint.activate([
            bar.topAnchor.constraint(equalTo: scrollView.contentView.topAnchor),
            bar.leadingAnchor.constraint(equalTo: scrollView.contentView.leadingAnchor),
        ])

        addSubview(scrollView)
        addSubview(fadeLeading)
        addSubview(fadeTrailing)
        addSubview(overflowButton)
        addSubview(addButton)
        overflowButton.isHidden = true
        fadeLeading.isHidden = true
        fadeTrailing.isHidden = true
        addButton.target = self
        addButton.action = #selector(addTapped)
        overflowButton.target = self
        overflowButton.action = #selector(overflowTapped)

        scrollView.contentView.postsBoundsChangedNotifications = true
        NotificationCenter.default.addObserver(self, selector: #selector(scrollPositionChanged),
            name: NSView.boundsDidChangeNotification, object: scrollView.contentView)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    deinit { NotificationCenter.default.removeObserver(self) }

    private static func makeIconButton(systemSymbolName: String, accessibilityDescription: String,
                                        toolTip: String) -> NSButton {
        let button = ChatTabBarIconButton(image: NSImage(systemSymbolName: systemSymbolName,
                                             accessibilityDescription: accessibilityDescription) ?? NSImage(),
                              target: nil, action: nil)
        button.isBordered = false
        button.imagePosition = .imageOnly
        // Pointer controls with a menu command of their own: they must not take focus or draw a ring. A
        // plain NSButton accepts first responder, so a first-responder reset landed on the "+" and left a
        // blue ring on it after an unrelated toolbar click.
        button.focusRingType = .none
        button.toolTip = toolTip
        button.translatesAutoresizingMaskIntoConstraints = false
        return button
    }

    func apply(items: [ChatTabStrip.Item], selected: Int, paneKey: String, accent: NSColor,
               style: ToolbarChromeStyle, dark: Bool, canStartDrag: Bool,
               onSelect: @escaping (Int) -> Void, onClose: @escaping (Int) -> Void,
               onAdd: @escaping () -> Void, closable: @escaping (ChatTabStrip.Item) -> Bool,
               onMove: ((String, Int, Int?) -> Void)?, onMoveToOtherPane: ((Int) -> Void)?,
               moveAction: @escaping (Int, Int) -> (() -> Void)?,
               hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)? = nil,
               hoverScope: String = "", iconsOnly: Bool = false, searchSide: ChatTabSearchSide = .right,
               tabNameLookup: ((Int) async -> ChatTabNameLookup?)? = nil,
               tabNameIdentity: ((Int) -> [Data]?)? = nil,
               nameCopyFeedback: ((String) -> Void)? = nil,
               colourLevel: ChatColourLevel = .calm, statusStyle: StatusPaletteStyle = .standard,
               providerSeeds: ProviderSeedContext = .production) {
        self.searchSide = searchSide
        let fadeGround = ChatTabEdgeFadeView.ground(theme: ThemeStore.current, dark: dark)
        fadeLeading.setGround(fadeGround)
        fadeTrailing.setGround(fadeGround)
        onAddCallback = onAdd
        searchOnSelect = onSelect
        searchOnClose = onClose
        searchPaneKey = paneKey
        ChatTabSearchRegistry.register(self, pane: paneKey)
        chromeStyle = style
        bar.apply(items: items, selected: selected, paneKey: paneKey, accent: accent, style: style,
                  dark: dark, canStartDrag: canStartDrag, onSelect: onSelect, onClose: onClose,
                  closable: closable, onMove: onMove, onMoveToOtherPane: onMoveToOtherPane,
                  moveAction: moveAction, hoverSnapshot: hoverSnapshot, hoverScope: hoverScope, iconsOnly: iconsOnly,
                  tabNameLookup: tabNameLookup, tabNameIdentity: tabNameIdentity,
                                 nameCopyFeedback: nameCopyFeedback, colourLevel: colourLevel, statusStyle: statusStyle, providerSeeds: providerSeeds)
        reflow()
    }

    override func layout() {
        super.layout()
        reflow()
    }

    /// The whole point of this file's fix, run from AppKit `layout()` --
    /// never per-frame, only when something actually invalidated layout
    /// (same discipline `ChatTabBarView.layout()` already documents).
    /// Reserve the pinned search and add controls before sizing the chips.
    /// Search keeps the same frame whether all the chips fit or some scroll.
    private func reflow() {
        let width = max(0, bounds.width)
        let height = max(0, bounds.height)
        let addWidth = min(Self.addButtonWidth, width)
        let beforeAdd = width - addWidth
        addButton.frame = NSRect(x: beforeAdd, y: 0, width: addWidth, height: height)

        let chips = bar.chipViews
        let countFont = overflowButton.font ?? .systemFont(ofSize: 11)
        let countWidth = ("999+" as NSString).size(withAttributes: [.font: countFont]).width
        let searchWidth = ceil(Self.overflowButtonWidth + countWidth)
        let searchVisible = !chips.isEmpty && beforeAdd >= searchWidth + Self.trailingGap + Self.searchLeadGap
        let viewportWidth = searchVisible ? beforeAdd - searchWidth - Self.trailingGap - Self.searchLeadGap : beforeAdd
        overflowButton.isHidden = !searchVisible
        let chipH = min(ChatTabBarView.chipHeight, height)
        let left = searchSide == .left
        let slotX = left ? 0 : viewportWidth + Self.searchLeadGap
        searchSlot = searchVisible
            ? NSRect(x: slotX, y: ((height - chipH) / 2).rounded(), width: searchWidth, height: chipH)
            : .zero
        placeSearchChip()
        overflowButton.layer?.cornerRadius = ToolbarChromeChip.cornerRadius(style: chromeStyle, height: chipH)
        addButton.layer?.cornerRadius = ToolbarChromeChip.cornerRadius(style: chromeStyle, height: chipH)
        scrollView.frame = NSRect(x: searchVisible && left ? searchWidth + Self.searchLeadGap : 0, y: 0, width: viewportWidth, height: height)

        guard !chips.isEmpty else {
            overflowing = false
            updateOverflowChrome()
            return
        }
        let naturalWidths = chips.map { $0.measureNaturalWidth() }
        let selectedIdx = chips.firstIndex { $0.item.id == bar.selectedID }
        // The stack view's own edge insets (0 under `.underline`, 6pt each
        // side under `.glass` -- see `ChatTabBarView.rebuild`) widen its
        // actual rendered width beyond the sum of its chips, so they must be
        // reserved here too; otherwise a "fits" plan under `.glass` could
        // still render a few points wider than `chipsAvailable` and clip.
        let edgeInsetsWidth = bar.edgeInsets.left + bar.edgeInsets.right
        let chipsAvailable = max(0, viewportWidth - edgeInsetsWidth)
        // Chrome-style floors: every tab may shrink to its icon alone, the
        // selected tab keeps icon plus close (ChatTabWidthPlan.iconOnlyWidth).
        let plan = ChatTabWidthPlan.plan(naturalWidths: naturalWidths, selectedIndex: selectedIdx,
                                          availableWidth: chipsAvailable,
                                          spacing: bar.spacing)
        for (chip, width) in zip(chips, plan.widths) { chip.applyPlannedWidth(width) }
        overflowing = plan.overflowing
        // Count the same final chip frames the menu uses, after the new
        // width constraints have been applied to the document.
        scrollView.layoutSubtreeIfNeeded()
        revealSelectedAfterGeometryChange()
        updateOverflowChrome()
    }

    private func revealSelectedAfterGeometryChange() {
        // A resize can hide the selected chip without a selection/rebuild.
        // Clip origin is intentionally excluded: user scrolling must never
        // re-arm this request and snap back to the selected tab.
        let state = SelectedRevealState(viewportSize: scrollView.contentView.bounds.size,
            documentSize: bar.bounds.size, selectedID: bar.selectedID,
            mountGeneration: bar.mountGeneration)
        guard state != selectedRevealState else { return }
        selectedRevealState = state
        guard !selectedRevealQueued else { return }
        selectedRevealQueued = true
        DispatchQueue.main.async { [weak self] in
            guard let self else { return }
            // Coalesce geometry invalidations until the latest layout is
            // applied. Reveal uses the current chip, never a select callback.
            self.layoutSubtreeIfNeeded()
            self.selectedRevealQueued = false
            if let chip = self.bar.chipView(for: self.bar.selectedID) {
                chip.revealClearOfEdgeFades()
            }
            self.updateOverflowChrome()
        }
    }

    private var hiddenChips: [ChatTabChipView] {
        let visible = scrollView.documentVisibleRect
        return bar.chipViews.filter { !visible.contains($0.frame) }
    }

    private func updateOverflowChrome() {
        let count = hiddenChips.count
        overflowButton.title = count == 0 ? "" : (count > 999 ? "999+" : String(count))
        // An empty title with .imageLeading leaves the glyph left of center; image-only centers it.
        overflowButton.imagePosition = count == 0 ? .imageOnly : .imageLeading
        overflowButton.setAccessibilityLabel(count == 0 ? "Search tabs" : "Search tabs, \(count) hidden")
        placeSearchChip()
        updateFades()
    }

    /// The reserved search slot (fixed, so the strip never jumps when tabs start
    /// to overflow) is wider than the chip needs without a count. The chip hugs
    /// its chevron and any count at the slot's trailing edge, beside "+"; a full
    /// width empty capsule read as a blank tab (owner screenshot 2026-12-09).
    private var searchSlot: NSRect = .zero
    private func placeSearchChip() {
        guard searchSlot.width > 0 else { overflowButton.frame = .zero; return }
        let title = overflowButton.title
        let font = overflowButton.font ?? .systemFont(ofSize: 11)
        let countWidth = title.isEmpty ? 0 : ceil((title as NSString).size(withAttributes: [.font: font]).width) + 4
        let width = min(searchSlot.width, Self.overflowButtonWidth + countWidth)
        overflowButton.frame = NSRect(x: searchSide == .left ? searchSlot.minX : searchSlot.maxX - width, y: searchSlot.minY, width: width, height: searchSlot.height)
    }

    @objc private func scrollPositionChanged() { updateOverflowChrome() }

    /// Edge fades are purely an affordance -- "there is more content this
    /// direction" -- so they only ever show while actually overflowing
    /// (scrolling is even possible) AND there's content past that edge
    /// right now; a fully-scrolled-to-one-end strip hides that side's fade.
    private func updateFades() {
        guard overflowing && scrollView.frame.width > 0 else {
            fadeLeading.isHidden = true
            fadeTrailing.isHidden = true
            return
        }
        let visible = scrollView.documentVisibleRect
        let contentWidth = bar.frame.width
        let fadeWidth = min(Self.edgeFadeWidth, scrollView.frame.width)
        fadeLeading.frame = NSRect(x: 0, y: 0, width: fadeWidth, height: bounds.height)
        fadeTrailing.frame = NSRect(x: max(0, scrollView.frame.width - fadeWidth), y: 0,
                                     width: fadeWidth, height: bounds.height)
        fadeLeading.isHidden = visible.minX <= 0.5
        fadeTrailing.isHidden = visible.maxX >= contentWidth - 0.5
    }

    @objc private func addTapped() { onAddCallback?() }

    /// Lists every chip NOT fully inside the current scroll viewport and
    /// selects whichever one is chosen -- the "still reachable, not merely
    /// scrollable" half of the overflow affordance. Reuses `bar.selectChip`,
    /// the SAME path a direct chip click takes, so picking a hidden tab here
    /// re-renders selection and scrolls it into view exactly like clicking
    /// any visible chip would (`scrollSelectedChipIntoView`, unchanged).
    private func makeOverflowMenu(for hidden: [ChatTabChipView]) -> NSMenu {
        let menu = NSMenu()
        // Standard AppKit menu appearance/material, independent of custom
        // chip chrome. No popup or selected background is sampled here.
        menu.appearance = effectiveAppearance
        let images = bar.overflowIdentityImages(for: hidden.map(\.item), appearance: menu.effectiveAppearance)
        for chip in hidden {
            // Same short caption as the strip even when its title is visually
            // hidden. Working is separate text, never a replacement agent mark.
            let caption = ChatTargetCaption.nativeLabel(chip.item.displayTitle)
            let title = caption + (chip.item.busy ? " · Working" : "")
            let item = menu.addItem(withTitle: title,
                                    action: #selector(overflowItemSelected(_:)), keyEquivalent: "")
            item.image = images[chip.item.id]
            item.toolTip = chip.item.helpText
            item.target = self
            item.representedObject = chip.item.id
        }
        return menu
    }

    @objc private func overflowTapped() { presentTabSearch() }

    /// Opens the Chrome-style tab search for this pane (the overflow control
    /// and the Option-Command-A shortcut). Every tab is listed, hidden or not.
    /// A second call closes it. Returns whether a list is now showing.
    @discardableResult
    func presentTabSearch() -> Bool {
        if let popover = searchPopover, popover.isShown { popover.close(); return false }
        let items = bar.chipViews.map(\.item)
        guard !items.isEmpty, window != nil else { return false }
        let rows = ChatTabSearch.rows(items: items, selected: bar.selectedID,
                                      project: ChatRegistry.projectName(forPaneKey: searchPaneKey))
        var icons = bar.overflowIdentityImages(for: items, appearance: effectiveAppearance)
        // Other projects: one read of the window's in-memory data source when
        // the list opens. Typing filters what was read here and asks for nothing.
        var otherShown: [ChatTabSearch.Row] = []
        var otherPool: [ChatTabSearch.Row] = []
        if let source = ChatTabSearchRegistry.crossProject {
            let built = ChatTabSearch.otherRows(source(searchPaneKey))
            otherShown = built.shown
            otherPool = built.pool
            for row in otherPool { icons[row.id] = AgentIconImages.image(for: row.item) }
        }
        let popover = NSPopover()
        popover.behavior = .transient
        popover.animates = false
        let model = ChatTabSearchModel(rows: rows, icons: icons, otherShown: otherShown, otherPool: otherPool,
            onSelect: { [weak self] id in self?.searchOnSelect?(id) },
            onClose: { [weak self] id in self?.searchOnClose?(id) },
            onDismiss: { [weak popover] in popover?.close() },
            onSelectOther: { row in ChatTabSearchRegistry.openOther?(row) })
        let host = NSHostingController(rootView: ChatTabSearchView(model: model))
        host.sizingOptions = [.preferredContentSize]
        popover.contentViewController = host
        searchPopover = popover
        searchModel = model
        let anchor = overflowButton.isHidden ? addButton : overflowButton
        popover.show(relativeTo: anchor.bounds, of: anchor, preferredEdge: .maxY)
        return true
    }

    @objc private func overflowItemSelected(_ sender: NSMenuItem) {
        guard let id = sender.representedObject as? Int else { return }
        bar.selectChip(id)
    }

#if DEBUG
    /// Test-only geometry probes (mirrors `ChatTabStrip.moveAvailableForTesting`'s
    /// convention): exercise the real private add-button/overflow-button/
    /// scroll-view frames without widening their access for production code.
    var addButtonFrameForTesting: NSRect { addButton.frame }
    var addButtonHiddenForTesting: Bool { addButton.isHidden }
    var addButtonForTesting: NSButton { addButton }
    var overflowButtonForTesting: NSButton { overflowButton }
    var overflowButtonFrameForTesting: NSRect { overflowButton.frame }
    var overflowButtonHiddenForTesting: Bool { overflowButton.isHidden }
    var scrollViewFrameForTesting: NSRect { scrollView.frame }
    var fadeGroundForTesting: NSColor? { fadeTrailing.groundForTesting }
    var visibleFadeFramesForTesting: [NSRect] { [fadeLeading, fadeTrailing].filter { !$0.isHidden }.map(\.frame) }
    var overflowMenuForTesting: NSMenu { makeOverflowMenu(for: hiddenChips) }
    var tabSearchShownForTesting: Bool { searchPopover?.isShown ?? false }
    var tabSearchModelForTesting: ChatTabSearchModel? { searchModel }
    func closeTabSearchForTesting() { searchPopover?.close() }
    var overflowButtonTitleForTesting: String { overflowButton.title }
#endif
}

/// A one-directional edge fade (the toolbar background fading to
/// transparent) showing "there is more content this way" while the chip
/// strip is scrolled. Click-through by construction (`hitTest` always
/// returns nil) -- it is a purely visual overlay that can sit on top of the
/// leading/trailing chip, and must never steal that chip's click.
final class ChatTabEdgeFadeView: NSView {
    private let gradient = CAGradientLayer()

    init(leading: Bool) {
        super.init(frame: .zero)
        wantsLayer = true
        applyGradientColors()
        gradient.startPoint = leading ? CGPoint(x: 0, y: 0.5) : CGPoint(x: 1, y: 0.5)
        gradient.endPoint = leading ? CGPoint(x: 1, y: 0.5) : CGPoint(x: 0, y: 0.5)
        layer?.addSublayer(gradient)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    /// The color the strip sits on: the theme's window background, else the
    /// system window background resolved for the theme's dark or light mode
    /// (NOT the ambient appearance, which is light in a themed dark window
    /// and made the fades read as pale boxes; owner review 2026-12-06).
    private var ground: NSColor?

    @MainActor
    static func ground(theme: LoadedTheme?, dark: Bool) -> NSColor {
        if let theme, let hex = NSColor(hex: theme.background) { return hex }
        var color = NSColor.windowBackgroundColor
        NSAppearance(named: dark ? .darkAqua : .aqua)?.performAsCurrentDrawingAppearance {
            color = NSColor.windowBackgroundColor.usingColorSpace(.sRGB) ?? .windowBackgroundColor
        }
        return color
    }

    var groundForTesting: NSColor? { ground }

    func setGround(_ color: NSColor) {
        guard ground != color else { return }
        ground = color
        applyGradientColors()
    }

    /// Gradient stops are fixed CGColors; re-resolve them against the strip's ground.
    private func applyGradientColors() {
        let base = ground ?? .windowBackgroundColor
        effectiveAppearance.performAsCurrentDrawingAppearance {
            gradient.colors = [base.withAlphaComponent(0.9).cgColor, base.withAlphaComponent(0).cgColor]
        }
    }
    override func viewDidChangeEffectiveAppearance() {
        super.viewDidChangeEffectiveAppearance()
        applyGradientColors()
    }
    override var isFlipped: Bool { false }
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    override func layout() {
        super.layout()
        gradient.frame = bounds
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
    private(set) var iconsOnly = false
    private(set) var hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)?
    private(set) var tabNameLookup: ((Int) async -> ChatTabNameLookup?)?
#if DEBUG
    /// Owned-window fixtures may observe/respond without showing a real sheet.
    var nameEditorForTesting: ((NSAlert, NSWindow, @escaping (NSApplication.ModalResponse) -> Void) -> Void)?
#endif
    private(set) var tabNameIdentity: ((Int) -> [Data]?)?
    private(set) var nameLookupGeneration: UInt64 = 0
    private(set) var nameCopyFeedback: ((String) -> Void)?
    var copyNameText: (String) -> Void = { text in
        NSPasteboard.general.clearContents()
        NSPasteboard.general.setString(text, forType: .string)
    }

    private var onSelectCallback: ((Int) -> Void)?
    private var onCloseCallback: ((Int) -> Void)?
    private var closableCheck: (ChatTabStrip.Item) -> Bool = { _ in false }
    private var onMoveCallback: ((String, Int, Int?) -> Void)?
    private var onMoveToOtherPaneCallback: ((Int) -> Void)?
    private var moveActionCheck: (Int, Int) -> (() -> Void)? = { _, _ in nil }

    private let dropIndicator = ChatTabDropIndicatorView()
    private var style: ToolbarChromeStyle = .glass
    private var dark = false
    private var iconColourLevel: ChatColourLevel = .calm
    private var providerSeeds: ProviderSeedContext = .production
    private var iconColours: AgentIconColours?
    private var statusColours: NativeIconStatusColours?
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
        let displayTitles: [String]
        let agents: [String]
        let customCaptions: [Bool]
        let roles: [String?]
        let iconsOnly: Bool
        let modelLabels: [String?]
        let localModelDetails: [String?]
        let efforts: [String]
        let busy: [Bool]
        let needsYou: [Bool]
        let filePaths: [String?]
        let closableFlags: [Bool]
        let paneKey: String
        let hoverScope: Data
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

    /// Normal standard-menu images. AppKit's menu material has no public solid
    /// NSColor ground; prepared originals keep raw provider stops, while
    /// Off/Calm and untinted fallbacks retain AppKit's standard template path.
    func overflowIdentityImages(for items: [ChatTabStrip.Item], appearance: NSAppearance) -> [Int: NSImage] {
        var result: [Int: NSImage] = [:]
        appearance.performAsCurrentDrawingAppearance {
            let dark = appearance.bestMatch(from: [.darkAqua, .aqua]) == .darkAqua
            let palette = TranscriptPalette(.init(dark: dark, accent: .controlAccentColor,
                status: .standard, theme: nil, providerSeeds: providerSeeds))
            for item in items {
                if item.filePath != nil { result[item.id] = ChatTabChipView.symbolIdentityImage(for: item); continue }
                let kind = AgentIconKind.resolve(item.agent)
                let identity = ProviderIdentityPalette.identity(named: kind.rawValue)
                if !iconColourLevel.atLeast(.balanced) || identity == .other {
                    result[item.id] = AgentIconImages.image(for: item)
                } else {
                    result[item.id] = ProviderGlyphPaint.image(for: kind, palette: palette,
                        level: iconColourLevel, background: nil, neutral: .labelColor)
                }
            }
        }
        return result
    }

    /// Note: no `onAdd` parameter -- the "+" button lives on the owning
    /// `ChatTabBarContainerView` now, not inside this stack view, so this
    /// class has no add-button concern at all (see that type's doc comment).
    func apply(items: [ChatTabStrip.Item], selected: Int, paneKey: String, accent: NSColor,
               style: ToolbarChromeStyle, dark: Bool, canStartDrag: Bool,
               onSelect: @escaping (Int) -> Void, onClose: @escaping (Int) -> Void,
               closable: @escaping (ChatTabStrip.Item) -> Bool,
               onMove: ((String, Int, Int?) -> Void)?, onMoveToOtherPane: ((Int) -> Void)?,
               moveAction: @escaping (Int, Int) -> (() -> Void)?,
               hoverSnapshot: ((Int) async -> ChatTabHoverSnapshot?)? = nil,
               hoverScope: String = "", iconsOnly: Bool = false,
               tabNameLookup: ((Int) async -> ChatTabNameLookup?)? = nil,
               tabNameIdentity: ((Int) -> [Data]?)? = nil,
               nameCopyFeedback: ((String) -> Void)? = nil,
               colourLevel: ChatColourLevel = .calm, statusStyle: StatusPaletteStyle = .standard,
               providerSeeds: ProviderSeedContext = .production) {
        onSelectCallback = onSelect
        onCloseCallback = onClose
        closableCheck = closable
        onMoveCallback = onMove
        onMoveToOtherPaneCallback = onMoveToOtherPane
        moveActionCheck = moveAction
        let hoverCapabilityChanged = (self.hoverSnapshot != nil) != (hoverSnapshot != nil)
        self.hoverSnapshot = hoverSnapshot
        if (self.tabNameLookup != nil) != (tabNameLookup != nil)
            || (self.tabNameIdentity != nil) != (tabNameIdentity != nil) {
            nameLookupGeneration &+= 1
        }
        self.tabNameLookup = tabNameLookup
        self.tabNameIdentity = tabNameIdentity
        self.nameCopyFeedback = nameCopyFeedback
        if hoverCapabilityChanged { chipViews.forEach { $0.refreshHoverCapability() } }

        let signature = Signature(ids: items.map(\.id), titles: items.map(\.title),
            displayTitles: items.map(\.displayTitle), agents: items.map(\.agent), customCaptions: items.map(\.customCaption), roles: items.map(\.roleID), iconsOnly: iconsOnly,
            modelLabels: items.map(\.modelLabel), localModelDetails: items.map(\.localModelDetail), efforts: items.map(\.effort),
            busy: items.map(\.busy), needsYou: items.map(\.needsYou), filePaths: items.map(\.filePath),
            closableFlags: items.map(closable), paneKey: paneKey, hoverScope: Data(hoverScope.utf8),
            canStartDrag: canStartDrag, accent: accent, dark: dark)
        let selectionChanged = selectedID != selected
        let structuralChanged = signature != lastSignature
        let styleChanged = style != lastStyle
        self.items = items
        self.iconsOnly = iconsOnly
        selectedID = selected
        self.paneKey = paneKey
        self.dark = dark

        glassTrack.update(accent: accent, dark: dark)
        let badgeLevelChanged = iconColourLevel != colourLevel
        iconColourLevel = colourLevel
        self.providerSeeds = providerSeeds
        // While a style change waits for mouseUp, solve against the style
        // of the still-mounted chips, not the requested replacement style.
        let resolvedIconColours = AgentIconColours.resolve(level: colourLevel, style: self.style, dark: dark, accent: accent, providerSeeds: providerSeeds)
        let iconColoursChanged = iconColours !== resolvedIconColours
        iconColours = resolvedIconColours
        let resolvedStatusColours = NativeIconStatusColours.resolve(style: statusStyle, theme: ThemeStore.current, dark: dark)
        let statusColoursChanged = statusColours !== resolvedStatusColours
        statusColours = resolvedStatusColours

        // A request returning to the rendered style supersedes any style
        // captured earlier in this press. Keep the pressed chip attached.
        if !styleChanged { deferredStyleRebuild = nil }
        guard structuralChanged || styleChanged else {
            if selectionChanged || iconColoursChanged || badgeLevelChanged || statusColoursChanged {
                for chip in chipViews {
                    chip.applySelection(chip.item.id == selected, accent: accent, iconColours: resolvedIconColours,
                        badgeColourLevel: colourLevel, statusColours: resolvedStatusColours)
                }
                if selectionChanged { scrollSelectedChipIntoView() }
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
                if selectionChanged || iconColoursChanged || badgeLevelChanged || statusColoursChanged {
                    for chip in chipViews {
                        chip.applySelection(chip.item.id == selected, accent: accent, iconColours: resolvedIconColours,
                            badgeColourLevel: colourLevel, statusColours: resolvedStatusColours)
                    }
                    if selectionChanged { scrollSelectedChipIntoView() }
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
        edgeInsets = ToolbarChromeChip.edgeInsets(style: style)
        glassTrack.isHidden = style != .glass
        if style == .glass { glassTrack.update(accent: accent, dark: dark) }
        hairline.isHidden = style != .underline
        iconColours = AgentIconColours.resolve(level: iconColourLevel, style: style, dark: dark, accent: accent, providerSeeds: providerSeeds)
        for item in items {
            let chip = ChatTabChipView(item: item, selected: item.id == selectedID,
                                        closable: closableCheck(item), paneKey: paneKey,
                                        canStartDrag: canStartDrag, accent: accent, style: style, iconsOnly: iconsOnly, badgeDark: dark, iconColours: iconColours, badgeColourLevel: iconColourLevel, statusColours: statusColours)
            chip.bar = self
            chip.refreshHoverCapability()
            addArrangedSubview(chip)
            chip.heightAnchor.constraint(equalToConstant: Self.chipHeight).isActive = true
        }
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
                chip.revealClearOfEdgeFades()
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

    func chipView(for id: Int) -> ChatTabChipView? {
        arrangedSubviews.compactMap { $0 as? ChatTabChipView }.first { $0.item.id == id }
    }

    /// `fileprivate`, not `private` -- `ChatTabBarContainerView` (same file)
    /// reads this every `reflow()` to measure natural widths, apply the
    /// `ChatTabWidthPlan` result, and find which chips are scrolled out of
    /// view for the overflow menu.
    fileprivate var chipViews: [ChatTabChipView] { arrangedSubviews.compactMap { $0 as? ChatTabChipView } }

    // MARK: actions chips call into (the bar always has the LATEST closures)

    func selectChip(_ id: Int) { onSelectCallback?(id) }
    func closeChip(_ id: Int) { onCloseCallback?(id) }
    func moveToOtherPane(_ id: Int) { onMoveToOtherPaneCallback?(id) }
    func moveAction(for id: Int, offset: Int) -> (() -> Void)? { moveActionCheck(id, offset) }

    /// Capture the exact existing close owner, never the selected position or
    /// a future callback after this bar is reused. The canonical callback still
    /// owns last-tab fallback, busy confirmation and draft/file admission.
    func closeAction(for chip: ChatTabChipView) -> (() -> Void)? {
        let id = chip.item.id
        guard chipView(for: id) === chip,
              let current = items.first(where: { $0.id == id }), closableCheck(current),
              let callback = onCloseCallback else { return nil }
        let scope = paneKey
        let generation = mountGeneration
        return { [weak self, weak chip] in
            guard let self, let chip, self.paneKey == scope,
                  self.mountGeneration == generation, self.chipView(for: id) === chip,
                  let current = self.items.first(where: { $0.id == id }),
                  self.closableCheck(current) else { return }
            callback(id)
        }
    }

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
        let glass = style == .glass
        let ix = glass ? min(max(x, bounds.minX + 5), bounds.maxX - 7) : x
        let iy: CGFloat = glass ? 5 : 3
        dropIndicator.frame = NSRect(x: ix, y: iy, width: 2, height: max(0, bounds.height - 2 * iy))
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
    private let iconsOnly: Bool

    private var pressStart: NSPoint?
    private var dragging = false
    private var pressCounted = false
    private var closeButton: NSButton?
    private let identityImageView = NSImageView()
    private let workingIndicatorView: NativeIconStatusBadge
    private let identitySide: CGFloat
    private let badgeDark: Bool
    private var badgeColourLevel: ChatColourLevel
    private var iconColours: AgentIconColours?
    private var statusColours: NativeIconStatusColours?
    fileprivate static let fileIdentityImage = NSImage(systemSymbolName: "doc.text", accessibilityDescription: nil)
    fileprivate static let terminalIdentityImage = NSImage(systemSymbolName: "terminal", accessibilityDescription: nil)
    /// Symbol-identified tabs (files, and terminal sessions reusing this strip
    /// with agent "terminal" and the working directory as their path).
    fileprivate static func symbolIdentityImage(for item: ChatTabStrip.Item) -> NSImage? {
        item.agent == "terminal" ? terminalIdentityImage : fileIdentityImage
    }
    private let titleField = NSTextField(labelWithString: "")
    /// Brand plus family, and the family alone for a chip too narrow for it.
    private var fullCaption = ""
    private var familyCaption: String?
    private var brandCaption: String?
    private var selectedForAppearance = false
    /// Icon-only presentation (width below `ChatTabWidthPlan.captionMinWidth`):
    /// caption hidden, its constraints off, icon centered, close button only
    /// on the selected or hovered tab. Set by `applyPlannedWidth`.
    private var narrow = false
    private var plannedWidth: CGFloat = 0
    private var identityLeading: NSLayoutConstraint?
    private var closeTrailing: NSLayoutConstraint?
    private var titleConstraints: [NSLayoutConstraint] = []
    private var hidesTitleAlways: Bool { iconsOnly && item.filePath == nil }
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
    private var nameCopyTask: Task<Void, Never>?
    private var nameCopyGeneration: UInt64 = 0
#if DEBUG
    /// Lets focused tests join the exact selected Copy action without polling.
    var pendingNameCopyForTesting: Task<Void, Never>? { nameCopyTask }
#endif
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

    /// The chip's owning container's width allocation (ChatTabBarLayout.swift's
    /// `ChatTabWidthPlan`), applied by `applyPlannedWidth`. Starts inactive
    /// so `measureNaturalWidth` -- called BEFORE a plan exists for this
    /// layout pass -- measures the chip's true, unconstrained intrinsic
    /// width rather than whatever width a previous pass imposed.
    private lazy var exactWidthConstraint: NSLayoutConstraint = {
        let constraint = widthAnchor.constraint(equalToConstant: 0)
        constraint.priority = .required
        return constraint
    }()

    init(item: ChatTabStrip.Item, selected: Bool, closable: Bool, paneKey: String,
         canStartDrag: Bool, accent: NSColor, style: ToolbarChromeStyle, iconsOnly: Bool = false, badgeDark: Bool = false, iconColours: AgentIconColours? = nil, badgeColourLevel: ChatColourLevel = .calm, statusColours: NativeIconStatusColours? = nil) {
        self.item = item
        self.isClosable = closable
        self.paneKey = paneKey
        self.canStartDrag = canStartDrag
        self.style = style
        self.iconsOnly = iconsOnly
        self.badgeDark = badgeDark
        self.badgeColourLevel = badgeColourLevel
        self.iconColours = iconColours
        self.statusColours = statusColours ?? NativeIconStatusColours.resolve(style: .standard, theme: ThemeStore.current, dark: badgeDark)
        let side: CGFloat = item.filePath == nil ? (item.roleID == nil ? 14 : 20) : 12
        self.identitySide = side
        self.workingIndicatorView = NativeIconStatusBadge(iconSide: side)
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false
        wantsLayer = true
        layer?.cornerRadius = ToolbarChromeChip.cornerRadius(style: style, height: ChatTabBarView.chipHeight)
        layer?.cornerCurve = .continuous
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

    /// This chip's own natural (title-driven) width under its `<= 240` cap,
    /// with any previously-imposed exact width TEMPORARILY deactivated first
    /// so a prior layout pass's compression can never skew this
    /// measurement -- `ChatTabBarContainerView.reflow()` calls this for
    /// every chip before computing a fresh `ChatTabWidthPlan`.
    func measureNaturalWidth() -> CGFloat {
        let wasActive = exactWidthConstraint.isActive
        let wasNarrow = narrow
        if wasActive { exactWidthConstraint.isActive = false }
        if wasNarrow { setNarrow(false) }
        // A chip already shortened by layout() must still report the width of
        // its full caption, or it could never grow back to show it.
        let shown = titleField.stringValue
        if !titleField.isHidden, shown != fullCaption { titleField.stringValue = fullCaption }
        let width = fittingSize.width
        if titleField.stringValue != shown { titleField.stringValue = shown }
        if wasNarrow { setNarrow(true) }
        if wasActive { exactWidthConstraint.isActive = true }
        return width
    }

    /// Scrolls this chip into view with the edge-fade width to spare on both
    /// sides, so a selected tab at the end of the visible run (and its close
    /// button) is never under a fade. Clamps at the ends of the document.
    func revealClearOfEdgeFades() {
        scrollToVisible(bounds.insetBy(dx: -ChatTabBarContainerView.edgeFadeWidth, dy: 0))
    }

    /// Applies one chip's width from a `ChatTabWidthPlan.Result` -- the
    /// container's reflow always calls this for every chip, whether the
    /// plan fit (natural width, unchanged), compressed, or hit the overflow
    /// floor, so a chip's rendered width always matches the current plan.
    func applyPlannedWidth(_ width: CGFloat) {
        exactWidthConstraint.constant = max(0, width)
        exactWidthConstraint.isActive = true
        plannedWidth = width
        setNarrow(width < ChatTabWidthPlan.captionMinWidth - 0.5)
        applyNarrowGeometry()
    }

    /// Switches between the captioned and the icon-only presentation. The
    /// caption's constraints are turned off while narrow so a 28pt chip never
    /// has an unsatisfiable required constraint (and so no Auto Layout log).
    private func setNarrow(_ value: Bool) {
        guard value != narrow else { return }
        narrow = value
        titleConstraints.forEach { $0.isActive = !value }
        titleField.isHidden = value || hidesTitleAlways
    }

    /// Positions the icon and close button for the current width: centered
    /// icon when no close shows, icon plus close on the selected tab, and the
    /// close button taking the icon's place on a hovered tab too narrow for
    /// both. Constants only; no view is added, removed or hidden, so a
    /// pressed chip never shifts.
    private func applyNarrowGeometry() {
        let hasClose = closeButton != nil
        let closeShown = hasClose && (!narrow || selectedForAppearance || pointerInside)
        let swap = narrow && closeShown && !selectedForAppearance
            && plannedWidth < ChatTabWidthPlan.selectedIconOnlyWidth
        let identityAlpha: CGFloat = swap ? 0 : 1
        identityImageView.alphaValue = identityAlpha
        workingIndicatorView.alphaValue = identityAlpha
        let regularLeading: CGFloat = hidesTitleAlways ? 4 : 8
        let regularTrailing: CGFloat = hidesTitleAlways ? -4 : -6
        if narrow {
            if closeShown && !swap {
                identityLeading?.constant = 4
                closeTrailing?.constant = -4
            } else if swap {
                closeTrailing?.constant = -max(0, (plannedWidth - 16) / 2)
            } else {
                identityLeading?.constant = max(0, (plannedWidth - identitySide) / 2)
            }
        } else {
            identityLeading?.constant = regularLeading
            closeTrailing?.constant = regularTrailing
        }
        closeButton?.alphaValue = narrow && !closeShown ? 0
            : (selectedForAppearance || pointerInside ? 0.85 : 0.45)
    }

    /// Repaints selection IN PLACE -- fill, border, and the underline accent
    /// bar -- without touching the chip's identity or subview tree. Callable
    /// post-init from `ChatTabBarView.apply` when only `selected` changed
    /// (Codex 21504c8e's fix, extended here to the two more style-dependent
    /// affordances this file added: the glass border ring and the underline
    /// accent bar). `style` is fixed per chip (a style change always
    /// rebuilds -- see ChatTabBarView), so this only ever varies `selected`.
    private func identityInk(selected: Bool) -> NSColor {
        guard item.filePath == nil, item.roleID == nil else { return .secondaryLabelColor }
        return iconColours?.ink(for: AgentIconKind.resolve(item.agent), selected: selected) ?? .secondaryLabelColor
    }

    private func applyIdentityPaint(selected: Bool) {
        guard item.filePath == nil else {
            identityImageView.contentTintColor = .secondaryLabelColor
            return
        }
        if let roleID = item.roleID {
            identityImageView.image = OperatorNoteAvatar.dynamicImage(
                for: OperatorNoteSender(provider: item.agent, roleID: roleID), px: 20,
                level: badgeColourLevel, providerSeeds: iconColours?.providerSeeds ?? .production)
            identityImageView.contentTintColor = nil
            return
        }
        let kind = AgentIconKind.resolve(item.agent)
        if let image = iconColours?.gradientImage(for: kind, selected: selected) {
            identityImageView.image = image
            identityImageView.contentTintColor = nil
        } else {
            // Only Gemini changes its prepared/template representation.
            // Other cached marks retain the existing selection-only tint path.
            if kind == .gemini { identityImageView.image = AgentIconImages.image(for: item) }
            identityImageView.contentTintColor = identityInk(selected: selected)
        }
    }

    fileprivate func applySelection(_ selected: Bool, accent: NSColor, iconColours: AgentIconColours? = nil, badgeColourLevel: ChatColourLevel? = nil, statusColours: NativeIconStatusColours? = nil) {
        if let badgeColourLevel { self.badgeColourLevel = badgeColourLevel }
        if let statusColours { self.statusColours = statusColours }
        if let iconColours { self.iconColours = iconColours }
        selectedForAppearance = selected
        titleField.font = .systemFont(ofSize: 12, weight: selected ? .medium : .regular)
        titleField.textColor = selected ? .labelColor : .secondaryLabelColor
        applyIdentityPaint(selected: selected)
        let fill = ToolbarChromeChip.fill(selected: selected, style: style, accent: accent)
        let workspace = NSWorkspace.shared
        let track = ChromePalette.resolve(theme: ThemeStore.current, dark: badgeDark,
            accessibility: ChromeAccessibility(reduceTransparency: workspace.accessibilityDisplayShouldReduceTransparency,
                                              increaseContrast: workspace.accessibilityDisplayShouldIncreaseContrast)).ground
        let ground = TranscriptContrast.blend(fill, over: track, alpha: fill.alphaComponent)
        let signal = IconStatusBadgeSignal.chat(busy: item.busy, pendingConfirm: item.needsYou, pendingPlan: false)
        workingIndicatorView.update(colour: self.statusColours?.ink(signal) ?? .secondaryLabelColor,
            ground: ground, state: signal.state, level: self.badgeColourLevel)
        workingIndicatorView.isHidden = signal == .idle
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
        applyNarrowGeometry()
    }

    private func build(accent: NSColor) {
        let isChat = item.filePath == nil
        let hidesTitle = iconsOnly && isChat
        identityImageView.image = isChat
            ? item.roleID.map { OperatorNoteAvatar.dynamicImage(for: OperatorNoteSender(provider: item.agent, roleID: $0), px: 20,
                    level: badgeColourLevel, providerSeeds: iconColours?.providerSeeds ?? .production) }
                ?? AgentIconImages.image(for: item)
            : Self.symbolIdentityImage(for: item)
        identityImageView.setAccessibilityElement(false)
        workingIndicatorView.setAccessibilityElement(false)
        identityImageView.imageScaling = .scaleProportionallyUpOrDown
        applyIdentityPaint(selected: selectedForAppearance)
        identityImageView.translatesAutoresizingMaskIntoConstraints = false
        identityImageView.setContentHuggingPriority(.required, for: .horizontal)
        addSubview(identityImageView)
        let leading = identityImageView.leadingAnchor.constraint(equalTo: leadingAnchor, constant: hidesTitle ? 4 : 8)
        identityLeading = leading
        NSLayoutConstraint.activate([
            leading,
            identityImageView.centerYAnchor.constraint(equalTo: centerYAnchor),
            identityImageView.widthAnchor.constraint(equalToConstant: identitySide),
            identityImageView.heightAnchor.constraint(equalToConstant: identitySide),
        ])
        if isChat {
            workingIndicatorView.isHidden = true // applySelection installs the one shared signal after construction
            workingIndicatorView.translatesAutoresizingMaskIntoConstraints = false
            addSubview(workingIndicatorView)
            let badge = IconStatusBadgeGeometry.metrics(for: identitySide)
            NSLayoutConstraint.activate([
                workingIndicatorView.trailingAnchor.constraint(equalTo: identityImageView.trailingAnchor, constant: badge.offset),
                workingIndicatorView.bottomAnchor.constraint(equalTo: identityImageView.bottomAnchor, constant: badge.offset),
                workingIndicatorView.widthAnchor.constraint(equalToConstant: badge.diameter),
                workingIndicatorView.heightAnchor.constraint(equalToConstant: badge.diameter),
            ])
        }
        fullCaption = ChatTargetCaption.nativeLabel(item.displayTitle)
        familyCaption = item.narrowTitle.map { ChatTargetCaption.nativeLabel($0) }
        brandCaption = item.brandTitle.map { ChatTargetCaption.nativeLabel($0) }
        titleField.stringValue = fullCaption
        titleField.font = .systemFont(ofSize: 12)
        titleField.textColor = .labelColor
        // The root-owned chat projection is already a short caption. Full
        // model/effort remains in hover and the composite chip's AX detail.
        titleField.lineBreakMode = item.filePath != nil || item.agent == "local" ? .byTruncatingMiddle : .byTruncatingTail
        titleField.translatesAutoresizingMaskIntoConstraints = false
        titleField.setContentHuggingPriority(.defaultHigh, for: .horizontal)
        titleField.isHidden = hidesTitle
        addSubview(titleField)
        var titleOwn: [NSLayoutConstraint] = [
            titleField.leadingAnchor.constraint(equalTo: identityImageView.trailingAnchor,
                                                constant: hidesTitle ? 0 : (isChat ? 6 : 4)),
            titleField.centerYAnchor.constraint(equalTo: centerYAnchor),
            titleField.widthAnchor.constraint(lessThanOrEqualToConstant: 176),
        ]
        if hidesTitle { titleOwn.append(titleField.widthAnchor.constraint(equalToConstant: 0)) }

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
            let trailing = close.trailingAnchor.constraint(equalTo: trailingAnchor, constant: hidesTitle ? -4 : -6)
            closeTrailing = trailing
            NSLayoutConstraint.activate([
                trailing,
                close.centerYAnchor.constraint(equalTo: centerYAnchor),
                close.widthAnchor.constraint(equalToConstant: 16),
                close.heightAnchor.constraint(equalToConstant: 16),
            ])
            titleOwn.append(titleField.trailingAnchor.constraint(lessThanOrEqualTo: close.leadingAnchor, constant: hidesTitle ? -3 : -4))
        } else if hidesTitle {
            // Zero-width hidden text must not fix an unclosable chip's total width.
            titleOwn.append(titleField.trailingAnchor.constraint(lessThanOrEqualTo: trailingAnchor, constant: -8))
        } else {
            titleOwn.append(titleField.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -8))
        }
        titleConstraints = titleOwn
        NSLayoutConstraint.activate(titleOwn)
    }

#if DEBUG
    var identityImageForTesting: NSImage? { identityImageView.image }
    var identityFrameForTesting: NSRect { identityImageView.frame }
    var workingIndicatorFrameForTesting: NSRect { workingIndicatorView.frame }
    var workingIndicatorDrawnPathFrameForTesting: NSRect? {
        guard let local = workingIndicatorView.drawnPathBoundsForTesting else { return nil }
        return workingIndicatorView.convert(local, to: self)
    }
    var workingIndicatorVisibleForTesting: Bool { workingIndicatorView.superview != nil && !workingIndicatorView.isHidden }
    var titleHiddenForTesting: Bool { titleField.isHidden }
    var identityAlphaForTesting: CGFloat { identityImageView.alphaValue }
    var closeAlphaForTesting: CGFloat? { closeButton?.alphaValue }
    var narrowForTesting: Bool { narrow }
    func setPointerInsideForTesting(_ inside: Bool) { pointerInside = inside; updateCloseAppearance() }
    var titleStringForTesting: String { titleField.stringValue }
    var titleFrameForTesting: NSRect { titleField.frame }
    var closeFrameForTesting: NSRect? { closeButton?.frame }
    var closeAlignmentRectForTesting: NSRect? { closeButton.map { $0.alignmentRect(forFrame: $0.frame) } }
    var closeHitDeliveredForTesting: Bool {
        guard let closeButton else { return false }
        let center = NSPoint(x: closeButton.frame.midX, y: closeButton.frame.midY)
        return hitTest(convert(center, to: superview)) === closeButton
    }
    func invokeCloseForTesting() { closeButton?.performClick(nil) }
#endif

    @objc private func closeTapped() {
        cancelHover()
        bar?.closeChip(item.id)
    }

    private var hasHoverCard: Bool { item.filePath == nil && bar?.hoverSnapshot != nil }

    fileprivate func refreshHoverCapability() {
        toolTip = hasHoverCard && !item.customCaption && item.localModelDetail == nil ? nil : item.helpText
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
        if newWindow == nil {
            cancelHover()
            nameCopyGeneration &+= 1
            nameCopyTask?.cancel(); nameCopyTask = nil
        }
        super.viewWillMove(toWindow: newWindow)
    }

    /// A chip too narrow for brand plus family shows the family alone (owner
    /// decision 2026-11-27), decided from the chip's own width so the choice
    /// is stable and never feeds back through the title's size. One string
    /// measurement per layout; no I/O.
    override func layout() {
        super.layout()
        guard let family = familyCaption, !titleField.isHidden, bounds.width > 0 else { return }
        let available = bounds.width - ChatTabWidthPlan.chipChromeWidth
        let font = titleField.font ?? .systemFont(ofSize: 12)
        let fullWidth = (fullCaption as NSString).size(withAttributes: [.font: font]).width
        var wanted = fullCaption
        if fullWidth > available + 0.5 {
            wanted = family
            // A role and @name chip whose @name alone still overflows falls
            // back to the brand caption.
            if let brand = brandCaption,
               (family as NSString).size(withAttributes: [.font: font]).width > available + 0.5 { wanted = brand }
        }
        if titleField.stringValue != wanted { titleField.stringValue = wanted }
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
            // The caption the strip may have shortened leads the card.
            let shown = snapshot.withCaption(self.item.narrowTitle != nil ? self.item.displayTitle : nil)
            ChatTabHoverCardController.shared.show(shown, owner: self.hoverOwner, near: anchor)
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
        if let close = closeButton, !close.isHidden, close.alphaValue > 0.01, close.frame.contains(local) { return close }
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

    // MARK: context menu (existing move callbacks and conditional Close)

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
        let actions = ChatTabContextMenu.actions(
            moveLeft: pendingMoveLeft, moveRight: pendingMoveRight,
            moveToOtherPane: pendingMoveOther, close: contextCloseAction(in: bar),
            copyName: contextCopyNameAction(in: bar), renameName: contextRenameNameAction(in: bar),
            renameCaption: contextRenameCaptionAction(in: bar),
            openInTerminal: contextOpenInTerminalAction(in: bar))
        guard !actions.isEmpty else {
            menuOpen = false
            return nil
        }
        // Keep AppKit's default validation and existing chip selectors. The
        // generic native adapter deliberately disables autoenablesItems and
        // is not interchangeable with this existing native owner.
        let menu = NSMenu()
        menu.delegate = self
        for action in actions {
            let selector: Selector
            switch action.id {
            case .moveLeft: selector = #selector(moveLeftTapped)
            case .moveRight: selector = #selector(moveRightTapped)
            case .moveToOtherPane: selector = #selector(moveOtherTapped)
            case .close, .copyName, .renameName, .renameCaption, .openInTerminal:
                // append keeps this menu's native validation policy. Each
                // retained item owns its captured callback; a second menu/AX
                // refresh cannot replace it through a shared pending slot.
                ContextMenuPresentation.append([.action(action)], to: menu)
                continue
            }
            let item = menu.addItem(withTitle: action.title, action: selector, keyEquivalent: "")
            item.target = self
        }
        appendRoleMenu(to: menu, in: bar)
        appendPersonaMenu(to: menu, in: bar)
        return menu
    }

    /// "Role" submenu: the tab's declared role, persisted with the tab's own
    /// identity prefs and exported to its chat process (COMMANDEM_CHAT_ROLE) so
    /// notes it sends name it. Chat tabs only (a file tab has no sender).
    private func appendRoleMenu(to menu: NSMenu, in bar: ChatTabBarView) {
        guard item.filePath == nil, let identity = bar.tabNameIdentity?(item.id),
              identity.count >= 2 else { return }
        let project = String(decoding: identity[0], as: UTF8.self)
        let key = String(decoding: identity[1], as: UTF8.self)
        let report = bar.nameCopyFeedback
        menu.addItem(.separator())
        ContextMenuPresentation.append([ChatTabRoleMenu.entry(
            current: ChatTabRolePrefs.role(project: project, preferenceKey: key)) { role in
            ChatTabRolePrefs.setRole(role, project: project, preferenceKey: key)
            ChatTabCaptionRevision.shared.generation &+= 1
            report?((role.map { "Role: " + ChatTabRoleMenu.title(for: $0) } ?? "Role cleared")
                    + ". Notes this tab sends from its next chat process carry it.")
        }], to: menu)
    }

    /// "Persona" submenu beside Role: agent definitions that declare persona.role.
    /// Picking one stores it for the tab, sets the tab Role to match, and queues
    /// the next-turn same-session restart (see ChatTabPersona.swift).
    private func appendPersonaMenu(to menu: NSMenu, in bar: ChatTabBarView) {
        guard item.filePath == nil, let identity = bar.tabNameIdentity?(item.id),
              identity.count >= 2 else { return }
        let project = String(decoding: identity[0], as: UTF8.self)
        let key = String(decoding: identity[1], as: UTF8.self)
        let path = identity.count >= 4 && identity[2].first == 1 ? String(data: identity[3], encoding: .utf8) : nil
        let report = bar.nameCopyFeedback
        let catalog = ChatPersonaCatalog.shared
        catalog.refreshIfStale(path: path, project: project)
        ContextMenuPresentation.append([ChatTabPersonaMenu.entry(
            current: ChatTabPersonaPrefs.slug(project: project, preferenceKey: key),
            options: catalog.options) { option in
            ChatTabPersonaPrefs.apply(option, project: project, preferenceKey: key)
            let engine = ChatAgentPrefs.agent(for: project, preferenceKey: key)
            // Antigravity applies a persona only at conversation creation: offer
            // the explicit new conversation instead of pretending it applied.
            if let option, ChatTabPersonaMenu.fixesPersonaAtCreation(engine: engine),
               ChatRegistry.shared.hasLiveSession(project: project, preferenceKey: key) {
                let alert = NSAlert()
                alert.messageText = ChatTabPersonaMenu.newConversationTitle
                alert.informativeText = ChatTabPersonaMenu.newConversationDetail(personaTitle: option.title, engine: engine)
                alert.addButton(withTitle: ChatTabPersonaMenu.newConversationStart)
                alert.addButton(withTitle: ChatTabPersonaMenu.newConversationKeep)
                if alert.runModal() == .alertFirstButtonReturn {
                    ChatTabPersonaPrefs.setNewConversation(true, project: project, preferenceKey: key)
                }
            }
            // Claude cannot replace a session's system prompt: the swap is a
            // message. Offer the clean alternative, a new chat.
            if let option, ChatTabPersonaMenu.swapsByMessage(engine: engine),
               ChatRegistry.shared.hasLiveSession(project: project, preferenceKey: key) {
                let alert = NSAlert()
                alert.messageText = ChatTabPersonaMenu.newChatTitle
                alert.informativeText = ChatTabPersonaMenu.newChatDetail(personaTitle: option.title)
                alert.addButton(withTitle: ChatTabPersonaMenu.newChatStart)
                alert.addButton(withTitle: ChatTabPersonaMenu.newChatKeep)
                if alert.runModal() == .alertFirstButtonReturn {
                    ChatTabPersonaPrefs.setNewConversation(true, project: project, preferenceKey: key)
                }
            }
            let queued = ChatRegistry.shared.queuePersonaSwitch(project: project, preferenceKey: key)
            let loadout = option.flatMap {
                ChatTabPersonaLoadout.request(for: $0, project: project, preferenceKey: key)
            }
            report?(ChatTabPersonaMenu.feedback(option, queued: queued, loadout: loadout,
                                                engine: engine))
        }], to: menu)
    }

    private func contextRenameCaptionAction(in bar: ChatTabBarView) -> (() -> Void)? {
        guard item.filePath == nil, !bar.paneKey.isEmpty, let window else { return nil }
        let id = item.id, mount = bar.mountGeneration
        let namespace = ChatTabStore.resolvedNamespace(forLocalID: id, inPane: bar.paneKey)
        let renameRoute = contextRenameNameAction(in: bar)
        return { [weak self, weak bar, weak window] in
            Task { @MainActor in
                guard let self, let bar, let window else { return }
                @MainActor func current() -> Bool {
                    self.window === window && self.bar === bar && bar.mountGeneration == mount
                        && bar.chipView(for: id) === self
                        && Data(ChatTabStore.resolvedNamespace(forLocalID: id, inPane: bar.paneKey).utf8) == Data(namespace.utf8)
                }
                guard current() else { return }
                let names = await bar.tabNameLookup?(id)
                guard current() else { return }
                let alert = NSAlert()
                alert.messageText = "Rename Tab"
                alert.informativeText = "This caption changes only what you see. Leave it empty for the automatic agent label."
                let container = NSView(frame: NSRect(x: 0, y: 0, width: 400, height: 86))
                let field = NSTextField(string: ChatTabCaptionPrefs.storedCaption(for: namespace) ?? "")
                field.frame = NSRect(x: 0, y: 58, width: 400, height: 24)
                container.addSubview(field)
                let routeText: String
                if case .available(let handles)? = names, !handles.isEmpty {
                    routeText = "Notes reach this tab as " + handles.sorted().map { "@" + $0 }.joined(separator: ", ")
                } else { routeText = "Permanent @name unavailable" }
                let route = NSTextField(wrappingLabelWithString: routeText)
                route.frame = NSRect(x: 0, y: 26, width: 400, height: 28)
                container.addSubview(route)
                let link = ChatCaptionRouteButton { [weak alert, weak window] in
                    guard let alert, let window else { return }
                    window.endSheet(alert.window, returnCode: .alertThirdButtonReturn)
                }
                link.frame = NSRect(x: 0, y: 0, width: 150, height: 24)
                link.isEnabled = renameRoute != nil
                container.addSubview(link)
                alert.accessoryView = container
                alert.addButton(withTitle: "Save")
                alert.addButton(withTitle: "Cancel")
                let complete: (NSApplication.ModalResponse) -> Void = { response in
                    guard current() else { return }
                    if response == .alertThirdButtonReturn { renameRoute?(); return }
                    guard response == .alertFirstButtonReturn else { return }
                    let saved = ChatTabCaptionPrefs.set(field.stringValue, for: namespace)
                    bar.nameCopyFeedback?(saved ? "Tab caption saved. Notes still use the same @name." : "Caption is too long; use at most 1024 UTF-8 bytes.")
                }
#if DEBUG
                if let present = bar.nameEditorForTesting { present(alert, window, complete) }
                else { alert.beginSheetModal(for: window, completionHandler: complete) }
#else
                alert.beginSheetModal(for: window, completionHandler: complete)
#endif
            }
        }
    }

    private func contextRenameNameAction(in bar: ChatTabBarView) -> (() -> Void)? {
        guard item.filePath == nil, let lookup = bar.tabNameLookup,
              let identity = bar.tabNameIdentity?(item.id), identity.count == 4,
              let executable = String(data: identity[3], encoding: .utf8), !executable.isEmpty,
              let window else { return nil }
        let id = item.id, mount = bar.mountGeneration, capability = bar.nameLookupGeneration
        let report = bar.nameCopyFeedback
        func admitted(_ chip: ChatTabChipView, _ owner: ChatTabBarView, _ host: NSWindow) -> Bool {
            chip.window === host && chip.bar === owner && owner.mountGeneration == mount
                && owner.nameLookupGeneration == capability && owner.tabNameIdentity?(id) == identity
                && owner.chipView(for: id) === chip && chip.item.filePath == nil
        }
        return { [weak self, weak bar, weak window] in
            Task { @MainActor in
                guard let self, let bar, let window, admitted(self, bar, window),
                      let result = await lookup(id), admitted(self, bar, window) else { return }
                guard case .available(let names) = result else {
                    report?(result.detailText); return
                }
                let old = names.sorted().first
                let target = OpenChatTabName(project: String(decoding: identity[0], as: UTF8.self),
                    preferenceKey: String(decoding: identity[1], as: UTF8.self), agent: self.item.agent,
                    commandemPath: executable)
                let alert = NSAlert()
                alert.messageText = old.map { "Rename @" + $0 } ?? "Name this tab"
                alert.informativeText = "Use lowercase letters, digits and hyphens, starting with a letter. The old name stays reachable for queued notes."
                let field = NSTextField(string: old ?? "")
                field.frame = NSRect(x: 0, y: 0, width: 320, height: 24)
                alert.accessoryView = field
                alert.addButton(withTitle: old == nil ? "Save name" : "Rename")
                alert.addButton(withTitle: "Cancel")
                let complete: (NSApplication.ModalResponse) -> Void = { response in
                    guard response == .alertFirstButtonReturn,
                          admitted(self, bar, window) else { return }
                    let name = field.stringValue.hasPrefix("@") ? String(field.stringValue.dropFirst()) : field.stringValue
                    Task { @MainActor in
                        guard admitted(self, bar, window) else { return }
                        var current = old
                        if current == nil {
                            let assigned = await ChatTabNameRegistrar.shared.ensure(target)
                            guard admitted(self, bar, window) else { return }
                            guard case .available(let names) = assigned, let allocated = names.first else {
                                report?("Could not assign this tab's name. The name directory is unavailable; try Rename @name again.")
                                return
                            }
                            current = allocated
                        }
                        guard let current, admitted(self, bar, window) else { return }
                        let reply = await CommandemExec.capture(commandemPath: executable,
                            ["announce", "name", "rename", current, name], timeout: 8)
                        await ChatTabNameReader.shared.invalidate(commandemPath: executable)
                        guard admitted(self, bar, window) else { return }
                        report?(reply.ok && reply.exitCode == 0 ? "Renamed to @" + name : (reply.output.isEmpty ? (reply.stderr.isEmpty ? "Rename failed; the tab name was not changed." : String(reply.stderr.prefix(512))) : String(reply.output.prefix(512))))
                    }
                }
#if DEBUG
                if let present = bar.nameEditorForTesting { present(alert, window, complete) }
                else { alert.beginSheetModal(for: window, completionHandler: complete) }
#else
                alert.beginSheetModal(for: window, completionHandler: complete)
#endif
            }
        }
    }

    /// "Open in Terminal": the tab's project folder (identity slot 3), chat tabs only.
    private func contextOpenInTerminalAction(in bar: ChatTabBarView) -> (() -> Void)? {
        guard item.filePath == nil, let identity = bar.tabNameIdentity?(item.id), identity.count >= 2
        else { return nil }
        let project = String(decoding: identity[0], as: UTF8.self)
        let namespace = String(decoding: identity[1], as: UTF8.self)
        guard let folder = ChatTabContextMenu.terminalFolder(path: ChatTerminalHandoff.folders[project])
        else { return nil }
        return { ChatTerminalHandoff.openInTerminal(project: project, namespace: namespace, folder: folder) }
    }

    private func contextCopyNameAction(in bar: ChatTabBarView) -> (() -> Void)? {
        guard item.filePath == nil, let lookup = bar.tabNameLookup,
              let identity = bar.tabNameIdentity?(item.id), let window else { return nil }
        let id = item.id, mount = bar.mountGeneration, capability = bar.nameLookupGeneration
        let write = bar.copyNameText, report = bar.nameCopyFeedback
        func admitted(_ chip: ChatTabChipView, _ owner: ChatTabBarView, _ host: NSWindow) -> Bool {
            chip.window === host && chip.bar === owner && owner.mountGeneration == mount
                && owner.nameLookupGeneration == capability && owner.tabNameLookup != nil
                && owner.tabNameIdentity?(id) == identity
                && owner.chipView(for: id) === chip && chip.item.filePath == nil
        }
        return { [weak self, weak bar, weak window] in
            guard let self, let bar, let window, admitted(self, bar, window) else { return }
            self.nameCopyGeneration &+= 1
            let generation = self.nameCopyGeneration
            self.nameCopyTask?.cancel()
            self.nameCopyTask = Task { @MainActor [weak self, weak bar, weak window] in
                let result = await lookup(id)
                guard !Task.isCancelled, let self, let bar, let window,
                      self.nameCopyGeneration == generation, admitted(self, bar, window), let result else { return }
                if let text = result.copyText {
                    write(text)
                    report?("Copied " + (text.contains("\n") ? "tab @names" : text))
                } else {
                    report?(result.detailText)
                }
            }
        }
    }

    private func contextCloseAction(in bar: ChatTabBarView) -> (() -> Void)? {
        guard let close = bar.closeAction(for: self) else { return nil }
        return { [weak self] in
            self?.cancelHover()
            close()
        }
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
    override func accessibilityHelp() -> String? { hasHoverCard && item.localModelDetail == nil ? nil : item.helpText }
    override func accessibilityPerformPress() -> Bool {
        bar?.selectChip(item.id)
        return true
    }

    override func accessibilityCustomActions() -> [NSAccessibilityCustomAction]? {
        guard let bar else { return nil }
        let left = bar.moveAction(for: item.id, offset: -1)
        let right = bar.moveAction(for: item.id, offset: 1)
        let other: (() -> Void)?
        if bar.hasMoveToOtherPane {
            let id = item.id
            other = { [weak bar] in bar?.moveToOtherPane(id) }
        } else {
            other = nil
        }
        // Resolve fresh exactly as before; AX must not replace pending native
        // callbacks captured when an already-open menu was constructed.
        let choices = ChatTabContextMenu.actions(
            moveLeft: left, moveRight: right,
            moveToOtherPane: other, close: contextCloseAction(in: bar),
            copyName: contextCopyNameAction(in: bar), renameName: contextRenameNameAction(in: bar),
            renameCaption: contextRenameCaptionAction(in: bar),
            openInTerminal: contextOpenInTerminalAction(in: bar))
        let actions = choices.map { choice in
            NSAccessibilityCustomAction(name: choice.title) {
                choice.perform()
                return true
            }
        }
        return actions.isEmpty ? nil : actions
    }
}

/// Retains the route-link action with this dialog, never a shared menu slot.
private final class ChatCaptionRouteButton: NSButton {
    private let onPress: () -> Void
    init(_ onPress: @escaping () -> Void) {
        self.onPress = onPress
        super.init(frame: .zero)
        title = "Rename @name…"; bezelStyle = .inline
        target = self; action = #selector(pressRoute)
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is not supported") }
    @objc private func pressRoute() { onPress() }
}
