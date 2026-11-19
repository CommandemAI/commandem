import AppKit
import SwiftUI
import UniformTypeIdentifiers

/// AppKit-hosted project detail toolbar (docs/design-tab-strip-appkit-drag.md,
/// Phase 2): group-level drag-to-reorder, porting the SAME Pathem-style
/// NSDraggingSource/drop-target mechanism Phase 1 built for the chat-tab
/// strip. Tab-LEVEL drag (moving an individual tab within or across groups,
/// or off the bar to hide it) is deliberately NOT included this phase -- see
/// the design doc's "Phase 2" section for the full reasoning (it needs every
/// tab individually rendered, which conflicts with today's pulldown-collapse
/// for a multi-tab group, and this phase's budget covers the group-level win
/// plus its OWN test/snapshot investment, not a toolbar visual rewrite with
/// none).
extension UTType {
    static let commandemProjectTabGroup = UTType(exportedAs: "com.scarcrux.commandem.project-tab-group",
                                                 conformingTo: .data)
}

/// The group-reorder drag payload: just a title, since a group's identity on
/// the bar IS its title (`ProjectTabBar.Group.title`, unique by construction
/// -- the static `groups` table never repeats one). Never leaves this
/// process (always a same-bar reorder, no cross-pane/cross-window target the
/// way a chat tab has), but declared as a real exported UTType in Info.plist
/// anyway, matching `ChatTabDragPasteboard`'s own precedent.
struct ProjectGroupDragPayload: Equatable {
    let title: String
}

enum ProjectGroupDragPasteboard {
    static let type = NSPasteboard.PasteboardType(UTType.commandemProjectTabGroup.identifier)

    static func item(title: String) -> NSPasteboardItem {
        let item = NSPasteboardItem()
        item.setPropertyList(["title": title], forType: type)
        return item
    }

    static func payload(_ pasteboard: NSPasteboard) -> ProjectGroupDragPayload? {
        guard let plist = pasteboard.propertyList(forType: type) as? [String: Any],
              let title = plist["title"] as? String else { return nil }
        return ProjectGroupDragPayload(title: title)
    }
}

/// SwiftUI entry point, mirroring `ChatTabBarHost`'s role exactly: owns the
/// layout @AppStorage (hidden tabs, group order, icons-only, icon size) and
/// the theme @AppStorage, wraps the actual `NSViewRepresentable` in a
/// horizontal `ScrollView` (the SAME overflow-handling precedent
/// `ProjectTabBar`'s own pre-Phase-2 body already used), and turns every
/// user action into a write through the pure `TabLayoutPrefs` functions --
/// one path for a menu action and a drag to share, never two.
struct ProjectGroupBarHost: View {
    let chat: CommandemChat
    var project: String? = nil
    var roadmapSubOverride: RoadmapTab? = nil
    @Binding var tab: ProjectDetailView.Tab

    @AppStorage(TabLayoutPrefs.hiddenKey) private var hiddenRaw = ""
    // The Roadmap tab's remembered sub-tab decides WHICH section button is lit
    // while Roadmap is selected (Missions and Campaigns light Plan, News lights
    // Review). RoadmapView's strip writes this key, so the bar follows a change
    // made from the strip. Pre-existing subscription; none was added for the
    // section memory, which is read once at click time.
    @AppStorage(RoadmapTabPrefs.perProjectKey) private var roadmapMapRaw = ""
    @AppStorage(RoadmapTabPrefs.defaultTabKey) private var roadmapDefaultRaw = RoadmapTab.missions.rawValue
    @AppStorage(TabLayoutPrefs.orderKey) private var orderRaw = ""
    @AppStorage("commandem.tabBarIconsOnly") private var tabBarIconsOnly = false
    @AppStorage("commandem.tabIconSize") private var tabIconSizeRaw = "medium"
    @AppStorage(ThemePrefs.accentKey) private var accentName = "system"
    @AppStorage(ThemePrefs.modeKey) private var appearanceMode = "system"
    @ThemeGeneration private var themeGen
    // Toolbar chrome style (ToolbarChrome.swift) -- SAME key the chat-tab
    // strip reads, so the two bars always agree.
    @AppStorage(ThemePrefs.toolbarStyleKey) private var toolbarStyleRaw = ""

    private var accent: NSColor {
        if let theme = ThemeStore.current, let color = NSColor(hex: theme.accent) { return color }
        if let c = AccentChoice(rawValue: accentName)?.color { return NSColor(c) }
        return .controlAccentColor
    }

    /// Point-size mapping for the AppKit chip's SF Symbol, replacing the old
    /// SwiftUI `.imageScale(.small/.medium/.large)` (which scales relative
    /// to the font's own point size -- AppKit's `NSImage.SymbolConfiguration`
    /// wants an absolute point size instead).
    private var iconPointSize: CGFloat {
        switch tabIconSizeRaw {
        case "small": return 11
        case "large": return 15
        default: return 13
        }
    }

    private var visibleGroups: [ProjectTabBar.Group] {
        TabLayoutPrefs.visibleGroups(ProjectTabBar.groups, hiddenRaw: hiddenRaw, orderRaw: orderRaw)
    }

    private var roadmapSub: RoadmapTab {
        if let roadmapSubOverride { return roadmapSubOverride }
        guard let project else { return .missions }
        return RoadmapTabPrefs.resolve(project: project, mapRaw: roadmapMapRaw, defaultRaw: roadmapDefaultRaw)
    }

    var body: some View {
        let _ = themeGen  // re-applies the bar's chip colors on a theme change
        // WIDTH (FINAL v4): the bar renders once per open pane, so it can be
        // narrow in a split. It no longer scrolls: `sizeThatFits` answers the
        // proposed width with the widest of full labels, the selected label
        // only, or icons only that fits (ProjectBarFit), so nothing clips or
        // overlaps. Tooltips and accessibility labels stay on every mode.
        ProjectGroupBarRepresentable(
                allGroups: ProjectTabBar.groups, visibleGroups: visibleGroups, activeTab: tab,
                hiddenRaw: hiddenRaw, orderRaw: orderRaw, iconsOnly: tabBarIconsOnly,
                iconPointSize: iconPointSize, iconSizeRaw: tabIconSizeRaw, accent: accent,
                roadmapSub: roadmapSub,
                newsUnread: project.map { ProjectNewsUnreadStore.count(for: $0) } ?? 0,
                style: ToolbarChromeStyle.current(prefRaw: toolbarStyleRaw),
                dark: ToolbarChromeAppearance.isDark(appearanceModeRaw: appearanceMode), chat: chat,
                onSelectTab: { tab = $0 },
                onSelectSection: { section in
                    // One click: the last pane used in this section for this
                    // project (falling back to its first visible entry). The
                    // memory is read and written here, on the user's click,
                    // never from a render path.
                    guard let entry = ProjectSectionNav.target(for: section, project: project,
                                                               hiddenRaw: hiddenRaw) else { return }
                    tab = ProjectSectionNav.navigate(to: entry, project: project)
                },
                onReorder: { title, before in
                    orderRaw = TabLayoutPrefs.reorderingGroup(title, before: before, in: orderRaw,
                                                              groups: ProjectTabBar.groups)
                },
                onToggleHidden: { hiddenRaw = TabLayoutPrefs.togglingHidden($0, in: hiddenRaw) },
                onMoveGroup: { title, delta in
                    orderRaw = TabLayoutPrefs.movingGroup(title, by: delta, in: orderRaw,
                                                          groups: ProjectTabBar.groups)
                },
                onSetIconsOnly: { tabBarIconsOnly = $0 },
                onSetIconSizeRaw: { tabIconSizeRaw = $0 },
                onReset: { hiddenRaw = ""; orderRaw = "" })
        .fixedSize(horizontal: false, vertical: true)
    }
}

private struct ProjectGroupBarRepresentable: NSViewRepresentable {
    let allGroups: [ProjectTabBar.Group]
    let visibleGroups: [ProjectTabBar.Group]
    let activeTab: ProjectDetailView.Tab
    let hiddenRaw: String
    let orderRaw: String
    let iconsOnly: Bool
    let iconPointSize: CGFloat
    let iconSizeRaw: String
    let accent: NSColor
    let roadmapSub: RoadmapTab
    let newsUnread: Int
    let style: ToolbarChromeStyle
    let dark: Bool
    let chat: CommandemChat
    let onSelectTab: (ProjectDetailView.Tab) -> Void
    let onSelectSection: (ProjectNavStrip.Section) -> Void
    let onReorder: (_ title: String, _ beforeTitle: String?) -> Void
    let onToggleHidden: (ProjectTabBar.Tab) -> Void
    let onMoveGroup: (_ title: String, _ delta: Int) -> Void
    let onSetIconsOnly: (Bool) -> Void
    let onSetIconSizeRaw: (String) -> Void
    let onReset: () -> Void

    func makeNSView(context: Context) -> ProjectGroupChipBarView { ProjectGroupChipBarView() }

    func updateNSView(_ bar: ProjectGroupChipBarView, context: Context) {
        bar.onSelectSectionCallback = onSelectSection
        bar.roadmapSub = roadmapSub
        bar.newsUnread = newsUnread
        bar.apply(allGroups: allGroups, visibleGroups: visibleGroups, activeTab: activeTab,
                  hiddenRaw: hiddenRaw, iconsOnly: iconsOnly, iconPointSize: iconPointSize,
                  iconSizeRaw: iconSizeRaw, accent: accent, style: style, dark: dark, chat: chat,
                  onSelectTab: onSelectTab, onReorder: onReorder, onToggleHidden: onToggleHidden,
                  onMoveGroup: onMoveGroup, onSetIconsOnly: onSetIconsOnly,
                  onSetIconSizeRaw: onSetIconSizeRaw, onReset: onReset)
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ProjectGroupChipBarView,
                      context: Context) -> CGSize? {
        // A nil or infinite proposal asks for the ideal (fully labelled) width;
        // zero asks for the minimum (icons only); a finite one gets the widest
        // mode that fits. Pure with respect to the view: the mode itself is
        // applied from the frame SwiftUI finally assigns (setFrameSize).
        let width = nsView.fittingWidth(proposed: proposal.width)
        // Height keeps the bar's own insets (glass track padding), as before.
        return CGSize(width: width, height: max(ProjectGroupChipBarView.barHeight, nsView.fittingSize.height))
    }
}

/// The ONE drop target for a group-reorder drag (Pathem's `TabBarStack`,
/// the SAME pattern `ChatTabBarView` already ports). Also hosts the
/// right-click context menu (Icons only / Icon size / per-group tab
/// visibility + Move left/right / Reset) -- ported to a plain `NSMenu` here,
/// not a SwiftUI `.contextMenu`, because the bar's content is AppKit now;
/// same items, same actions as the pre-Phase-2 body.
final class ProjectGroupChipBarView: NSStackView {
    /// A toolbar row is shorter than the chat strip's pill row.
    static let barHeight: CGFloat = 28

    private(set) var visibleGroups: [ProjectTabBar.Group] = []
    private var allGroups: [ProjectTabBar.Group] = []
    private var activeTab: ProjectDetailView.Tab = .chat
    private var hiddenRaw = ""
    private var iconsOnly = false
    private var iconSizeRaw = "medium"
    private var accent: NSColor = .controlAccentColor
    private var style: ToolbarChromeStyle = .glass
    private var dark = false
    private weak var chatForDot: CommandemChat?

    private var onSelectTabCallback: ((ProjectDetailView.Tab) -> Void)?
    /// A Plan / Monitor / Review button was clicked.
    var onSelectSectionCallback: ((ProjectNavStrip.Section) -> Void)?
    /// The remembered Roadmap sub-tab (it decides which of Plan and Review is
    /// lit while Roadmap is selected) and the unread News count, set by the
    /// representable before each `apply` so both signature and chips see them.
    var roadmapSub: RoadmapTab = .missions
    var newsUnread = 0
    private var onReorderCallback: ((String, String?) -> Void)?
    private var onToggleHiddenCallback: ((ProjectTabBar.Tab) -> Void)?
    private var onMoveGroupCallback: ((String, Int) -> Void)?
    private var onSetIconsOnlyCallback: ((Bool) -> Void)?
    private var onSetIconSizeRawCallback: ((String) -> Void)?
    private var onResetCallback: (() -> Void)?

    private let dropIndicator = ProjectGroupDropIndicatorView()
    // Both exist from init (never conditionally allocated/deallocated on a
    // style toggle); `isHidden` alone switches which one draws -- see
    // ToolbarChrome.swift's doctrine comment. SAME helper types the chat-tab
    // strip uses, so the two bars can never visually diverge.
    private let glassTrack = ToolbarGlassTrackView()
    private let hairline = ToolbarHairlineView()
    private var lastStyle: ToolbarChromeStyle?
    // PRESS-IN-FLIGHT TRACKING -- mirrors ChatTabBarView's doctrine (see its
    // comment): a STYLE change needs a real rebuild (track/hairline
    // visibility, per-chip fill/border), which would detach a chip mid
    // group-reorder drag the same way a chat-tab rebuild would. Deferred
    // while any chip reports a press in flight; replayed the instant the
    // last one ends.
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

    /// Only data that affects what gets DRAWN -- same "closures excluded"
    /// rebuild-gate discipline `ChatTabBarView.Signature` already uses.
    /// `style` is tracked separately (`lastStyle`) so a style-only change
    /// can be identified and deferred independently of everything else.
    private struct Signature: Equatable {
        let titles: [String]
        let tabRawsPerGroup: [[String]]
        let activeTab: String
        let iconsOnly: Bool
        let iconSizeRaw: String
        let accent: NSColor
        let dark: Bool
        let roadmapSub: String
        let newsUnread: Int
    }
    private var lastSignature: Signature?

    override init(frame: NSRect) {
        super.init(frame: frame)
        orientation = .horizontal
        spacing = 6
        alignment = .centerY
        translatesAutoresizingMaskIntoConstraints = false
        setHuggingPriority(.required, for: .vertical)
        registerForDraggedTypes([ProjectGroupDragPasteboard.type])
        glassTrack.isHidden = true
        addSubview(glassTrack)
        hairline.isHidden = true
        addSubview(hairline)
        dropIndicator.isHidden = true
        addSubview(dropIndicator)
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    func apply(allGroups: [ProjectTabBar.Group], visibleGroups: [ProjectTabBar.Group],
               activeTab: ProjectDetailView.Tab, hiddenRaw: String, iconsOnly: Bool,
               iconPointSize: CGFloat, iconSizeRaw: String, accent: NSColor, style: ToolbarChromeStyle,
               dark: Bool, chat: CommandemChat,
               onSelectTab: @escaping (ProjectDetailView.Tab) -> Void,
               onReorder: @escaping (String, String?) -> Void,
               onToggleHidden: @escaping (ProjectTabBar.Tab) -> Void,
               onMoveGroup: @escaping (String, Int) -> Void,
               onSetIconsOnly: @escaping (Bool) -> Void,
               onSetIconSizeRaw: @escaping (String) -> Void,
               onReset: @escaping () -> Void) {
        self.allGroups = allGroups
        self.hiddenRaw = hiddenRaw
        self.iconSizeRaw = iconSizeRaw
        self.chatForDot = chat
        onSelectTabCallback = onSelectTab
        onReorderCallback = onReorder
        onToggleHiddenCallback = onToggleHidden
        onMoveGroupCallback = onMoveGroup
        onSetIconsOnlyCallback = onSetIconsOnly
        onSetIconSizeRawCallback = onSetIconSizeRaw
        onResetCallback = onReset

        let signature = Signature(titles: visibleGroups.map(\.title),
            tabRawsPerGroup: visibleGroups.map { $0.tabs.map(\.rawValue) }, activeTab: activeTab.rawValue,
            iconsOnly: iconsOnly, iconSizeRaw: iconSizeRaw, accent: accent, dark: dark,
            roadmapSub: roadmapSub.rawValue, newsUnread: newsUnread)
        let structuralChanged = signature != lastSignature
        let styleChanged = style != lastStyle
        self.visibleGroups = visibleGroups
        self.activeTab = activeTab
        self.iconsOnly = iconsOnly
        self.accent = accent
        self.dark = dark

        glassTrack.update(accent: accent, dark: dark)

        // Returning to the rendered style cancels an obsolete request
        // deferred during this press; release must apply the latest request.
        if !styleChanged { deferredStyleRebuild = nil }
        guard structuralChanged || styleChanged else { return }
        if structuralChanged {
            lastSignature = signature
            self.style = style
            lastStyle = style
            deferredStyleRebuild = nil // superseded by this immediate rebuild
            rebuild(iconPointSize: iconPointSize)
        } else {
            // ONLY the style changed -- defer while a group is mid-drag (the
            // same risk ChatTabBarView guards against), replay on release.
            lastSignature = signature
            if pressedChipCount == 0 {
                self.style = style
                lastStyle = style
                rebuild(iconPointSize: iconPointSize)
            } else {
                deferredStyleRebuild = { [weak self] in
                    guard let self else { return }
                    self.style = style
                    self.lastStyle = style
                    self.rebuild(iconPointSize: iconPointSize)
                }
            }
        }
    }

    /// Diagnostics for the live resize pass: how many times the chips were
    /// rebuilt, and how many times the fit mode changed. A stable layout under a
    /// resize shows zero rebuilds and one fit change per threshold crossed.
    private(set) var rebuildCount = 0
    private(set) var fitChangeCount = 0

    private func rebuild(iconPointSize: CGFloat) {
        rebuildCount += 1
        for view in arrangedSubviews {
            removeArrangedSubview(view)
            view.removeFromSuperview()
        }
        // Style reconfiguration happens HERE -- gated behind the same
        // Signature equality check as everything else (see ChatTabBarView's
        // matching comment): no per-frame work on an unrelated re-render.
        edgeInsets = ToolbarChromeChip.edgeInsets(style: style)
        glassTrack.isHidden = style != .glass
        if style == .glass { glassTrack.update(accent: accent, dark: dark) }
        hairline.isHidden = style != .underline
        for group in visibleGroups {
            let chip = ProjectGroupChipView(group: group, activeTab: activeTab, iconsOnly: iconsOnly,
                iconPointSize: iconPointSize, accent: accent, style: style,
                liveDotChat: group.tabs.contains(.chat) ? chatForDot : nil,
                roadmapSub: roadmapSub, newsUnread: group.section == .review ? newsUnread : 0)
            chip.bar = self
            addArrangedSubview(chip)
            chip.heightAnchor.constraint(equalToConstant: Self.barHeight).isActive = true
            // Chips keep their natural width. A chip has no intrinsic width,
            // so hugging alone did nothing and a wider bar stretched the first
            // chip (220 pt for an 88 pt bar, owner report 2026-11-18). A
            // "narrowest" constraint below label compression resistance makes
            // it hug its content; the spare width trails the chips.
            let hug = chip.widthAnchor.constraint(equalToConstant: 0)
            hug.priority = NSLayoutConstraint.Priority(749)
            hug.isActive = true
        }
        dropIndicator.removeFromSuperview()
        addSubview(dropIndicator)
        appliedFit = nil
        applyFit(forWidth: bounds.width)
        invalidateIntrinsicContentSize()
        needsLayout = true
    }

    // MARK: width fit (FINAL v4)

    /// The mode the chips are currently drawn in; nil until the first apply.
    private(set) var appliedFit: ProjectBarFit.Mode?
    var fitMode: ProjectBarFit.Mode { appliedFit ?? .full }

    private var edgeInsetsTotal: CGFloat { edgeInsets.left + edgeInsets.right }

    private var fitChips: [ProjectBarFit.Chip] {
        chipViews.map { ProjectBarFit.Chip(labelled: $0.labelledWidth, iconOnly: $0.iconOnlyWidth,
                                           selected: $0.isSelected) }
    }

    /// The width this bar asks for given a proposal (nil / infinite = ideal).
    func fittingWidth(proposed: CGFloat?) -> CGFloat {
        let chips = fitChips
        guard !chips.isEmpty else { return 0 }
        let mode = ProjectBarFit.mode(chips: chips, spacing: spacing, insets: edgeInsetsTotal,
                                      available: proposed)
        return ProjectBarFit.width(chips, mode: mode, spacing: spacing, insets: edgeInsetsTotal)
    }

    /// Draws every chip in the widest mode that fits `width`. Toggling a label's
    /// visibility is a plain property change on an arranged subview (the stack
    /// collapses it), so no chip is rebuilt and nothing is mid-drag-detached.
    func applyFit(forWidth width: CGFloat) {
        let chips = fitChips
        guard !chips.isEmpty else { return }
        let mode = ProjectBarFit.mode(chips: chips, spacing: spacing, insets: edgeInsetsTotal,
                                      available: width > 0 ? width : nil)
        guard mode != appliedFit else { return }
        fitChangeCount += 1
        appliedFit = mode
        for chip in chipViews {
            chip.setLabelVisible(mode == .full || (mode == .selectedLabel && chip.isSelected))
        }
        invalidateIntrinsicContentSize()
    }

    override func setFrameSize(_ newSize: NSSize) {
        super.setFrameSize(newSize)
        applyFit(forWidth: newSize.width)
    }

    /// Positions the shared track/hairline to the bar's current bounds --
    /// raw frame math, matching `ChatTabBarView.layout()`.
    override func layout() {
        super.layout()
        // The capsule hugs the chips, not the bar: when the parent hands the
        // bar more width than it asked for, a track spanning `bounds` grew past
        // the last chip and read as uneven gaps with the selection pinned at
        // one end (owner report 2026-11-18). The edge insets stay inside it.
        let hug = trackRect()
        glassTrack.layoutTrack(in: hug)
        hairline.layoutHairline(in: hug)
    }

    /// The chips' union frame plus the edge insets, clamped to `bounds`;
    /// `bounds` itself when there are no visible chips.
    func trackRect() -> NSRect {
        let visible = chipViews.filter { !$0.isHidden }
        guard let first = visible.first else { return bounds }
        var union = first.frame
        for chip in visible.dropFirst() { union = union.union(chip.frame) }
        let padded = NSRect(x: union.minX - edgeInsets.left, y: bounds.minY,
                            width: union.width + edgeInsets.left + edgeInsets.right,
                            height: bounds.height)
        return padded.intersection(bounds).isEmpty ? bounds : padded.intersection(bounds)
    }

    private var chipViews: [ProjectGroupChipView] { arrangedSubviews.compactMap { $0 as? ProjectGroupChipView } }

    // MARK: actions chips call into

    func selectTab(_ t: ProjectDetailView.Tab) { onSelectTabCallback?(t) }

    /// A click on a group that is a single destination: a section button opens
    /// its remembered entry, a one-tab group (Chat, Overview, Terminal) its tab.
    func activate(_ group: ProjectTabBar.Group) {
        if let section = group.section { onSelectSectionCallback?(section) }
        else if group.tabs.count == 1 { onSelectTabCallback?(group.tabs[0]) }
        else if let chip = chipViews.first(where: { $0.group.title == group.title }) { openGroupMenu(for: group, in: chip) }
    }

    /// Harness entry (LiveSnapshot): press the button titled `title`, exactly as
    /// a click would. Returns false when no such chip exists.
    @discardableResult
    func pressForHarness(titled title: String) -> Bool {
        guard let chip = chipViews.first(where: { $0.group.title == title }) else { return false }
        activate(chip.group)
        return true
    }

    /// A multi-tab group's left-click-without-drag menu -- the same content
    /// (each member, a checkmark on the active one) the old SwiftUI `Menu`
    /// showed.
    /// The menu currently tracking, kept only so the live-snapshot harness can
    /// dismiss it after photographing it (an NSMenu blocks its caller).
    weak var presentedMenu: NSMenu?

    /// Harness entry (LiveSnapshot): open the pull-down of the group with this
    /// title, exactly as a click would. Returns false when no such chip exists.
    @discardableResult
    func openGroupMenuForHarness(titled title: String) -> Bool {
        guard let chip = chipViews.first(where: { $0.group.title == title }),
              chip.group.tabs.count > 1 else { return false }
        openGroupMenu(for: chip.group, in: chip)
        return true
    }

    func openGroupMenu(for group: ProjectTabBar.Group, in view: NSView) {
        let menu = NSMenu()
        presentedMenu = menu
        for entry in group.menuEntries {
            let item = menu.addItem(withTitle: entry.title, action: #selector(pickTabFromMenu(_:)),
                                    keyEquivalent: "")
            item.target = self
            item.representedObject = entry.tab.rawValue
            item.state = (entry.tab == activeTab) ? .on : .off
        }
        menu.popUp(positioning: nil, at: NSPoint(x: 0, y: view.bounds.height), in: view)
    }

    @objc private func pickTabFromMenu(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String,
              let t = ProjectDetailView.Tab(rawValue: raw) else { return }
        onSelectTabCallback?(t)
    }

    // MARK: drag / drop (group reorder)

    func insertionSlot(at point: NSPoint) -> Int {
        var slot = 0
        for (i, chip) in chipViews.enumerated() where point.x > chip.frame.midX { slot = i + 1 }
        return slot
    }

    private func beforeTitle(atSlot slot: Int) -> String? {
        slot < visibleGroups.count ? visibleGroups[slot].title : nil
    }

    private func showIndicator(atSlot slot: Int?) {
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
        // In glass the capsule's round ends clip a full-height bar at the very
        // edge, so keep it inside the straight run and inset vertically.
        let glass = style == .glass
        let ix = glass ? min(max(x, bounds.minX + 5), bounds.maxX - 7) : x
        let iy: CGFloat = glass ? 5 : 2
        dropIndicator.frame = NSRect(x: ix, y: iy, width: 2, height: max(0, bounds.height - 2 * iy))
        dropIndicator.isHidden = false
    }

    override func draggingEntered(_ sender: NSDraggingInfo) -> NSDragOperation { update(sender) }
    override func draggingUpdated(_ sender: NSDraggingInfo) -> NSDragOperation { update(sender) }
    override func draggingExited(_ sender: NSDraggingInfo?) { showIndicator(atSlot: nil) }

    override func performDragOperation(_ sender: NSDraggingInfo) -> Bool {
        showIndicator(atSlot: nil)
        guard let payload = ProjectGroupDragPasteboard.payload(sender.draggingPasteboard) else { return false }
        let slot = insertionSlot(at: convert(sender.draggingLocation, from: nil))
        onReorderCallback?(payload.title, beforeTitle(atSlot: slot))
        return true
    }

    private func update(_ sender: NSDraggingInfo) -> NSDragOperation {
        guard ProjectGroupDragPasteboard.payload(sender.draggingPasteboard) != nil else { return [] }
        showIndicator(atSlot: insertionSlot(at: convert(sender.draggingLocation, from: nil)))
        return .move
    }

    // MARK: right-click context menu (unchanged content from the pre-
    // Phase-2 SwiftUI `.contextMenu`: Icons only, Icon size, per-group tab
    // visibility + Move group left/right, Reset)

    override func menu(for event: NSEvent) -> NSMenu? {
        let menu = NSMenu()
        let iconsItem = menu.addItem(withTitle: "Icons only", action: #selector(toggleIconsOnly),
                                     keyEquivalent: "")
        iconsItem.target = self
        iconsItem.state = iconsOnly ? .on : .off

        let sizeMenu = NSMenu()
        for (label, tag) in [("Small", "small"), ("Medium", "medium"), ("Large", "large")] {
            let item = sizeMenu.addItem(withTitle: label, action: #selector(setIconSize(_:)), keyEquivalent: "")
            item.target = self
            item.representedObject = tag
            item.state = (iconSizeRaw == tag) ? .on : .off
        }
        let sizeItem = menu.addItem(withTitle: "Icon size", action: nil, keyEquivalent: "")
        menu.setSubmenu(sizeMenu, for: sizeItem)

        menu.addItem(.separator())
        let hidden = Set(TabLayoutPrefs.list(hiddenRaw))
        for group in allGroups {
            let groupMenu = NSMenu()
            for t in group.tabs {
                // Hiding is by tab, so the Roadmap tab is ONE row that covers
                // Missions, Campaigns and News (in Plan and in Review alike).
                let item = groupMenu.addItem(withTitle: t == .roadmap ? "Roadmap (Missions, Campaigns, News)" : t.displayName,
                    action: #selector(toggleHiddenFromMenu(_:)), keyEquivalent: "")
                item.target = self
                item.representedObject = t.rawValue
                item.state = hidden.contains(t.rawValue) ? .off : .on
            }
            groupMenu.addItem(.separator())
            let left = groupMenu.addItem(withTitle: "Move group left", action: #selector(moveGroupLeft(_:)),
                                         keyEquivalent: "")
            left.target = self
            left.representedObject = group.title
            let right = groupMenu.addItem(withTitle: "Move group right", action: #selector(moveGroupRight(_:)),
                                          keyEquivalent: "")
            right.target = self
            right.representedObject = group.title
            let groupItem = menu.addItem(withTitle: group.label, action: nil, keyEquivalent: "")
            menu.setSubmenu(groupMenu, for: groupItem)
        }

        menu.addItem(.separator())
        let resetItem = menu.addItem(withTitle: "Reset tab layout", action: #selector(resetTapped),
                                     keyEquivalent: "")
        resetItem.target = self
        return menu
    }

    @objc private func toggleIconsOnly() { onSetIconsOnlyCallback?(!iconsOnly) }

    @objc private func setIconSize(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String else { return }
        onSetIconSizeRawCallback?(raw)
    }

    @objc private func toggleHiddenFromMenu(_ sender: NSMenuItem) {
        guard let raw = sender.representedObject as? String,
              let t = ProjectTabBar.Tab(rawValue: raw) else { return }
        onToggleHiddenCallback?(t)
    }

    @objc private func moveGroupLeft(_ sender: NSMenuItem) {
        guard let title = sender.representedObject as? String else { return }
        onMoveGroupCallback?(title, -1)
    }

    @objc private func moveGroupRight(_ sender: NSMenuItem) {
        guard let title = sender.representedObject as? String else { return }
        onMoveGroupCallback?(title, 1)
    }

    @objc private func resetTapped() { onResetCallback?() }
}

/// A thin vertical line showing where a dragged group would land. Same
/// raw-frame-math positioning as `ChatTabDropIndicatorView` (duplicated
/// rather than shared -- small, and keeps the two bars independent).
private final class ProjectGroupDropIndicatorView: NSView {
    override init(frame: NSRect) {
        super.init(frame: frame)
        wantsLayer = true
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }
    override var isFlipped: Bool { false }
}

/// One AppKit group chip. A single-tab group IS the tab; a section group
/// (Plan, Monitor, Review) is a DIRECT button that opens its remembered entry;
/// only Code is still a pull-down of its members. Deliberately acts on `mouseUp`
/// WITHOUT a drag, not on `mouseDown` immediately like `ChatTabChipView` -- see
/// the design doc's Phase 2 section for why the two can't share that choice.
///
/// The icon, label and live dot sit in one inner horizontal stack, so hiding
/// the label (the width fallback, `setLabelVisible`) collapses it with no
/// constraint churn and the chip shrinks to its icon.
final class ProjectGroupChipView: NSView, NSDraggingSource {
    weak var bar: ProjectGroupChipBarView?
    let group: ProjectTabBar.Group
    private let activeTab: ProjectDetailView.Tab
    private var pressStart: NSPoint?
    private var dragging = false
    private var pressCounted = false

    private let roadmapSub: RoadmapTab
    private let newsUnread: Int
    /// Whether this is the one lit button (decided by entry, see `Group.isActive`).
    let isSelected: Bool
    private var displayTitle: String {
        Self.title(group: group, activeTab: activeTab, roadmapSub: roadmapSub, newsUnread: newsUnread)
    }

    // Measured widths for the fit decision (ProjectBarFit). Fixed at build.
    private(set) var labelledWidth: CGFloat = 0
    private(set) var iconOnlyWidth: CGFloat = 0
    private var labelField: NSTextField?
    private var iconView: NSImageView?
    private var content: NSStackView?
    private(set) var labelVisible = true

    /// The chip's visible text. A section button always shows its own name (the
    /// strip, not the button, names the pane inside it); Review carries the
    /// unread News count. A pull-down (Code) shows its selected member's name.
    static func title(group: ProjectTabBar.Group, activeTab: ProjectDetailView.Tab,
                      roadmapSub: RoadmapTab, newsUnread: Int) -> String {
        if group.section != nil {
            return ProjectNewsBadge.chipLabel(group.label, count: newsUnread, isNews: false)
        }
        if group.tabs.count > 1, group.isActive(activeTab, roadmapSub: roadmapSub) {
            return activeTab.displayName
        }
        return group.label
    }

    init(group: ProjectTabBar.Group, activeTab: ProjectDetailView.Tab, iconsOnly: Bool,
         iconPointSize: CGFloat, accent: NSColor, style: ToolbarChromeStyle, liveDotChat: CommandemChat?,
         roadmapSub: RoadmapTab = .missions, newsUnread: Int = 0) {
        self.group = group
        self.activeTab = activeTab
        self.roadmapSub = roadmapSub
        self.newsUnread = newsUnread
        self.isSelected = group.isActive(activeTab, roadmapSub: roadmapSub)
        super.init(frame: .zero)
        translatesAutoresizingMaskIntoConstraints = false
        wantsLayer = true
        let active = isSelected
        layer?.cornerRadius = ToolbarChromeChip.cornerRadius(style: style, height: ProjectGroupChipBarView.barHeight)
        layer?.cornerCurve = .continuous
        layer?.backgroundColor = ToolbarChromeChip.fill(selected: active, style: style, accent: accent).cgColor
        if let border = ToolbarChromeChip.border(selected: active, style: style, accent: accent) {
            layer?.borderWidth = 1
            layer?.borderColor = border.cgColor
        }
        toolTip = group.help ?? displayTitle
        build(iconsOnly: iconsOnly, iconPointSize: iconPointSize, accent: accent, active: active,
              liveDotChat: liveDotChat)
        if style == .underline && active {
            let bar = ToolbarUnderlineAccentBar()
            bar.update(accent: accent)
            bar.translatesAutoresizingMaskIntoConstraints = false
            addSubview(bar)
            NSLayoutConstraint.activate([
                bar.leadingAnchor.constraint(equalTo: leadingAnchor, constant: 6),
                bar.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -6),
                bar.bottomAnchor.constraint(equalTo: bottomAnchor),
                bar.heightAnchor.constraint(equalToConstant: 2),
            ])
        }
    }

    required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

    /// Width reserved for the chat busy dot (the hosted leaf is 0 wide when idle).
    private static let liveDotReserve: CGFloat = 14
    private static let chipPadding: CGFloat = 8
    private static let iconLabelGap: CGFloat = 4
    private static let maxWidth: CGFloat = 220

    private func build(iconsOnly: Bool, iconPointSize: CGFloat, accent: NSColor, active: Bool,
                       liveDotChat: CommandemChat?) {
        let iconView = NSImageView()
        iconView.image = NSImage(systemSymbolName: group.icon, accessibilityDescription: nil)
        iconView.symbolConfiguration = NSImage.SymbolConfiguration(pointSize: iconPointSize,
                                                                    weight: active ? .semibold : .regular)
        iconView.contentTintColor = active ? accent : .secondaryLabelColor
        iconView.translatesAutoresizingMaskIntoConstraints = false
        iconView.setContentHuggingPriority(.required, for: .horizontal)
        iconView.setContentCompressionResistancePriority(.required, for: .horizontal)
        self.iconView = iconView
        heightAnchor.constraint(equalToConstant: ProjectGroupChipBarView.barHeight).isActive = true
        widthAnchor.constraint(lessThanOrEqualToConstant: Self.maxWidth).isActive = true
        NSLayoutConstraint.activate([
            iconView.widthAnchor.constraint(equalToConstant: iconPointSize + 2),
            iconView.heightAnchor.constraint(equalToConstant: iconPointSize + 2),
        ])

        var members: [NSView] = [iconView]
        var labelWidth: CGFloat = 0
        if !iconsOnly {
            let field = NSTextField(labelWithString: displayTitle)
            field.font = .systemFont(ofSize: 12, weight: active ? .medium : .regular)
            field.textColor = active ? .labelColor : .secondaryLabelColor
            field.lineBreakMode = .byTruncatingTail
            field.translatesAutoresizingMaskIntoConstraints = false
            field.setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
            labelField = field
            labelWidth = ceil(field.intrinsicContentSize.width)
            members.append(field)
        }

        // Mission 662's StreamingTail discipline, ported: `ChatTabLiveDot`
        // reads `chat.busy`/`chat.streaming`/`chat.thinking` live, so it must
        // stay a NARROW, isolated leaf -- never a property this chip itself
        // reads (that would re-create the 2026-08-09 popup-resync storm this
        // file's own history warns about). A tiny, non-interactive
        // NSHostingView carries exactly that one leaf; it never participates
        // in this chip's drag/click handling.
        var reserve: CGFloat = 0
        if let liveDotChat {
            let host = NSHostingView(rootView: ChatTabLiveDot(chat: liveDotChat))
            host.translatesAutoresizingMaskIntoConstraints = false
            host.widthAnchor.constraint(lessThanOrEqualToConstant: Self.liveDotReserve).isActive = true
            members.append(host)
            reserve = Self.liveDotReserve
        }

        let stack = NSStackView(views: members)
        stack.orientation = .horizontal
        stack.alignment = .centerY
        stack.spacing = 0
        stack.translatesAutoresizingMaskIntoConstraints = false
        content = stack
        addSubview(stack)
        NSLayoutConstraint.activate([
            stack.leadingAnchor.constraint(equalTo: leadingAnchor, constant: Self.chipPadding),
            stack.trailingAnchor.constraint(equalTo: trailingAnchor, constant: -Self.chipPadding),
            stack.topAnchor.constraint(equalTo: topAnchor),
            stack.bottomAnchor.constraint(equalTo: bottomAnchor),
        ])

        let iconWidth = iconPointSize + 2
        iconOnlyWidth = Self.chipPadding * 2 + iconWidth + reserve
        labelledWidth = labelField == nil ? iconOnlyWidth
            : min(Self.maxWidth, Self.chipPadding * 2 + iconWidth + Self.iconLabelGap + labelWidth + reserve)
        labelVisible = true
        updateGaps()
    }

    /// Spacing after the icon is the icon/label gap only while the label shows.
    private func updateGaps() {
        guard let content, let iconView else { return }
        content.setCustomSpacing(labelField != nil && labelVisible ? Self.iconLabelGap : 0, after: iconView)
    }

    /// The width fallback: hide or show the label without rebuilding the chip.
    /// Tooltip and accessibility label do not depend on this.
    func setLabelVisible(_ visible: Bool) {
        guard let labelField, visible != labelVisible else { return }
        labelVisible = visible
        labelField.isHidden = !visible
        updateGaps()
        invalidateIntrinsicContentSize()
    }

    override func hitTest(_ point: NSPoint) -> NSView? {
        let local = convert(point, from: superview)
        return bounds.contains(local) ? self : nil
    }

    /// Deliberately does NOT act here (contrast `ChatTabChipView.mouseDown`,
    /// which selects immediately) -- this press might still become a drag,
    /// and "open the group's menu" vs. "start reordering this group" are
    /// mutually exclusive outcomes of the SAME gesture start, so resolution
    /// has to wait for `mouseUp`/the threshold. See the design doc.
    override func mouseDown(with event: NSEvent) {
        pressStart = event.locationInWindow
        dragging = false
        pressCounted = true
        bar?.chipPressBegan()  // defers a concurrent style rebuild until this ends
    }

    override func mouseDragged(with event: NSEvent) {
        guard let start = pressStart, !dragging else { return }
        let point = event.locationInWindow
        guard abs(point.x - start.x) > 6 || abs(point.y - start.y) > 6 else { return }
        dragging = true
        let pasteboardItem = ProjectGroupDragPasteboard.item(title: group.title)
        let draggingItem = NSDraggingItem(pasteboardWriter: pasteboardItem)
        draggingItem.setDraggingFrame(bounds, contents: snapshot())
        beginDraggingSession(with: [draggingItem], event: event, source: self)
    }

    override func mouseUp(with event: NSEvent) {
        defer { pressStart = nil; dragging = false; endPressIfCounted() }
        guard !dragging else { return }  // a completed drag already acted via the bar's drop handler
        bar?.activate(group)
    }

    func draggingSession(_ session: NSDraggingSession,
                          sourceOperationMaskFor context: NSDraggingContext) -> NSDragOperation {
        .move
    }

    func draggingSession(_ session: NSDraggingSession, endedAt screenPoint: NSPoint,
                          operation: NSDragOperation) {
        // A drop outside the bar is a no-op, same as Phase 1's chat chip --
        // no tear-off; a group only moves on a successful bar drop.
        pressStart = nil
        dragging = false
        endPressIfCounted()
    }

    /// Pairs with `bar?.chipPressBegan()` in `mouseDown` exactly once,
    /// regardless of whether the gesture ends via `mouseUp` (a click) or
    /// `draggingSession(endedAt:)` (a completed drag) -- see
    /// `ChatTabChipView.endPressIfCounted`'s matching comment.
    private func endPressIfCounted() {
        guard pressCounted else { return }
        pressCounted = false
        bar?.chipPressEnded()
    }

    private func snapshot() -> NSImage {
        guard let rep = bitmapImageRepForCachingDisplay(in: bounds) else { return NSImage(size: bounds.size) }
        cacheDisplay(in: bounds, to: rep)
        let image = NSImage(size: bounds.size)
        image.addRepresentation(rep)
        return image
    }

    // MARK: accessibility

    override func accessibilityRole() -> NSAccessibility.Role? { .button }
    override func isAccessibilityElement() -> Bool { true }
    override func accessibilityLabel() -> String? { displayTitle }
    override func accessibilityHelp() -> String? { group.help }
    override func isAccessibilitySelected() -> Bool { isSelected }
    override func accessibilityPerformPress() -> Bool {
        bar?.activate(group)
        return true
    }
}
