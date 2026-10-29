import AppKit
import SwiftUI

/// Content-free counter for the companion-flicker hypothesis (owner report
/// 2026-10-29, "project news ... snaps back"; coordinator request, same
/// day: "convict or refute it" rather than rest on a plausible-but-
/// unreproduced mechanism). Counts only -- no project/scope identity, no
/// section id. A fresh mount with its default fraction is NORMAL on a
/// genuine first visit or project switch; what the hypothesis predicts is
/// this firing again for the SAME pane shortly after
/// `CompanionResolutionDiagnostics.retainedFallback` increments in
/// PaneLiveValue.swift -- the two together are the convicting correlation,
/// not either count alone. Lock-guarded like HostReassignLog
/// (IsolatedHost.swift); cheap enough to run unconditionally.
enum ResizableSectionsFreshMountDiagnostics {
    private static let lock = NSLock()
    private static var freshMountsWithDefaultFraction = 0

    static func noteFreshMountWithDefaultFraction() { lock.lock(); freshMountsWithDefaultFraction += 1; lock.unlock() }

    /// "freshMounts=N" -- read by the soak summary (LiveSoak.swift).
    static func describe() -> String {
        lock.lock(); defer { lock.unlock() }
        return "freshMounts=\(freshMountsWithDefaultFraction)"
    }

    #if DEBUG
    static func resetForTesting() { lock.lock(); freshMountsWithDefaultFraction = 0; lock.unlock() }
    static var countForTesting: Int {
        lock.lock(); defer { lock.unlock() }
        return freshMountsWithDefaultFraction
    }
    #endif
}

/// Finite stacked viewports. AppKit changes section frames during a drag;
/// SwiftUI roots receive a new height budget only when that interaction ends.
@MainActor
struct ResizableSections: NSViewRepresentable {
    typealias Tier = ProjectNewsAllocation.Tier
    enum Policy: Equatable { case standard, projectNews }
    struct CommittedLayout: Equatable {
        let height: CGFloat
        let collapsed: Bool
        let tier: Tier
    }
    struct Section {
        let id: String
        let title: String
        let minHeight: CGFloat
        let collapsedHeight: CGFloat
        let defaultFraction: Double
        let collapsible: Bool
        /// nil refreshes content on each genuine parent updateNSView. A caller
        /// supplying a revision must change it whenever captured content changes.
        let revision: AnyHashable?
        let content: (CommittedLayout) -> AnyView
        let collapsedContent: ((CommittedLayout) -> AnyView)?

        init(id: String, title: String, minHeight: CGFloat, collapsedHeight: CGFloat = 28,
             defaultFraction: Double, collapsible: Bool, revision: AnyHashable? = nil,
             content: @escaping (CommittedLayout) -> AnyView,
             collapsedContent: ((CommittedLayout) -> AnyView)? = nil) {
            self.id = id; self.title = title; self.minHeight = minHeight
            self.collapsedHeight = collapsedHeight; self.defaultFraction = defaultFraction
            self.collapsible = collapsible; self.revision = revision
            self.content = content; self.collapsedContent = collapsedContent
        }
        var spec: ResizableSectionSpec {
            .init(id: id, minHeight: minHeight, collapsedHeight: collapsedHeight,
                  defaultFraction: defaultFraction, collapsible: collapsible)
        }
    }

    let id: String
    let project: String?
    let sections: [Section]
    let store: ResizableSectionsStore
    let policy: Policy

    init(id: String, project: String? = nil, sections: [Section],
         store: ResizableSectionsStore? = nil, policy: Policy = .standard) {
        self.id = id; self.project = project; self.sections = sections
        self.store = store ?? .shared; self.policy = policy
    }
    func makeNSView(context: Context) -> ResizableSectionsNativeView { .init() }
    func updateNSView(_ view: ResizableSectionsNativeView, context: Context) {
        view.configure(id: id, project: project, sections: sections,
                       store: store, policy: policy, environment: context.environment)
    }
    static func dismantleNSView(_ view: ResizableSectionsNativeView, coordinator: ()) { view.retire() }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ResizableSectionsNativeView,
                      context: Context) -> CGSize? {
        guard let width = proposal.width, let height = proposal.height,
              width.isFinite, height.isFinite else { return nil }
        return CGSize(width: max(0, width), height: max(0, height))
    }
}

@MainActor
final class ResizableSectionsNativeView: NSSplitView {
    private struct Signature: Equatable {
        let id: String
        let title: String
        let spec: ResizableSectionSpec
        let revision: AnyHashable?
    }
    private struct Interaction {
        let divider: Int
        let original: [ResizableSectionState]
    }
    private var sections: [ResizableSections.Section] = []
    private var signatures: [Signature] = []
    private var containers: [ResizableSectionContainer] = []
    private var handles: [ResizableSectionDividerHandle] = []
    private var committed: [String: ResizableSections.CommittedLayout] = [:]
    private var store: ResizableSectionsStore?
    private var scope: ResizableSectionsStore.Scope?
    private var resetObserver: UUID?
    private var deactivateObserver: NSObjectProtocol?
    private var generation: UInt64 = 0
    private var userGeneration: UInt64 = 0
    private var interaction: Interaction?
    private var pendingResizeCommit: DispatchWorkItem?
    private var policy: ResizableSections.Policy = .standard
    private var environment = EnvironmentValues()
    private var layingOut = false
    private var lastSize: NSSize = .zero
    // Instrument, not behavior (coordinator, 2026-10-29): names the moment a
    // BRAND NEW instance's first configure() seeds the built-in default
    // fraction, before loadSavedState()'s async reload has a chance to
    // replace it. See ResizableSectionsFreshMountDiagnostics for why.
    private var everConfigured = false
    private(set) var states: [ResizableSectionState] = []
    private(set) var currentTier: ProjectNewsAllocation.Tier = .expanded
    private(set) var isLoading = false
    var sectionFrames: [NSRect] { containers.map(\.frame) }
    fileprivate var acceptsHandleEvents: Bool { scope != nil }
    private var specs: [ResizableSectionSpec] { sections.map(\.spec) }
    override var isFlipped: Bool { true }
    override var dividerThickness: CGFloat { currentTier == .expanded ? 10 : 0 }
    override var intrinsicContentSize: NSSize {
        NSSize(width: NSView.noIntrinsicMetric, height: NSView.noIntrinsicMetric)
    }

    override init(frame: NSRect) {
        super.init(frame: frame)
        isVertical = false
        arrangesAllSubviews = false
        autosaveName = nil // Only the shared drag-end store owns persistence.
        setAccessibilityIdentifier("resizable.sections")
        deactivateObserver = NotificationCenter.default.addObserver(
            forName: NSApplication.didResignActiveNotification, object: nil, queue: .main
        ) { [weak self] _ in MainActor.assumeIsolated { self?.cancelInteraction() } }
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }
    deinit {
        pendingResizeCommit?.cancel()
        if let deactivateObserver { NotificationCenter.default.removeObserver(deactivateObserver) }
    }

    func configure(id: String, project: String?, sections incoming: [ResizableSections.Section],
                   store: ResizableSectionsStore, policy: ResizableSections.Policy,
                   environment: EnvironmentValues = EnvironmentValues()) {
        var seen: Set<String> = []
        let next = Array(incoming.filter { !$0.id.isEmpty && seen.insert($0.id).inserted }.prefix(32))
        let nextSignatures = next.map { Signature(id: $0.id, title: $0.title, spec: $0.spec, revision: $0.revision) }
        let nextScope = ResizableSectionsStore.Scope(component: id, project: project)
        let scopeChanged = self.scope != nextScope || self.store !== store
        let structureChanged = sections.map(\.id) != next.map(\.id)
        let specificationChanged = sections.map(\.spec) != next.map(\.spec)
        let changedIDs = Set(nextSignatures.enumerated().compactMap { index, signature -> String? in
            if signature.revision == nil || !signatures.indices.contains(index) || signatures[index] != signature {
                return signature.id
            }
            return nil
        })
        let policyChanged = self.policy != policy
        self.environment = environment
        self.policy = policy
        self.sections = next
        signatures = nextSignatures
        setAccessibilityIdentifier("resizable.sections." + id)
        if scopeChanged {
            cancelInteraction()
            if let resetObserver { self.store?.removeResetObserver(resetObserver) }
            self.store = store; scope = nextScope
            resetObserver = store.observeReset { [weak self] in self?.resetFromStore() }
        }
        if scopeChanged || specificationChanged || structureChanged {
            generation &+= 1
            cancelInteraction()
            // Content-free: fires once per fresh NSView instance, never per
            // tick or per project -- a counter only, no scope/project identity.
            if !everConfigured, scopeChanged {
                ResizableSectionsFreshMountDiagnostics.noteFreshMountWithDefaultFraction()
            }
            states = ResizableSectionLayout.normalized(specs: specs, saved: scopeChanged ? [] : states)
        }
        everConfigured = true
        if structureChanged { rebuildContainers() }
        else {
            for (index, container) in containers.enumerated() { container.title = next[index].title }
        }
        layoutSections()
        refreshContent(force: scopeChanged || policyChanged, changedIDs: changedIDs, refreshEnvironment: true)
        if scopeChanged || specificationChanged || structureChanged { loadSavedState() }
    }

    private func rebuildContainers() {
        let existing = Dictionary(uniqueKeysWithValues: containers.map { ($0.id, $0) })
        let retainedIDs = Set(sections.map(\.id))
        for view in containers {
            removeArrangedSubview(view)
            if !retainedIDs.contains(view.id) { view.removeFromSuperview() }
        }
        handles.forEach { $0.removeFromSuperview() }
        committed = committed.filter { retainedIDs.contains($0.key) }
        containers = sections.enumerated().map { index, section in
            let container = existing[section.id] ?? ResizableSectionContainer(id: section.id, title: section.title)
            container.title = section.title
            container.restore = { [weak self] in _ = self?.toggleSection(at: index) }
            addArrangedSubview(container)
            return container
        }
        handles = (0..<max(0, sections.count - 1)).map { index in
            let handle = ResizableSectionDividerHandle(index: index, owner: self)
            addSubview(handle)
            return handle
        }
    }

    private func loadSavedState() {
        guard let store, let scope else { return }
        isLoading = true
        let ticket = generation, userTicket = userGeneration
        store.load(scope: scope) { [weak self] saved in
            guard let self, self.generation == ticket, self.scope == scope else { return }
            self.isLoading = false
            guard self.userGeneration == userTicket else { return }
            self.states = ResizableSectionLayout.normalized(specs: self.specs, saved: saved ?? [])
            self.layoutSections()
            self.refreshContent()
        }
    }

    private func resetFromStore() {
        generation &+= 1; userGeneration &+= 1
        cancelInteraction()
        isLoading = false
        states = ResizableSectionLayout.normalized(specs: specs, saved: [])
        layoutSections()
        refreshContent()
    }

    override func adjustSubviews() { layoutSections(); scheduleResizeCommit() }
    override func resizeSubviews(withOldSize oldSize: NSSize) {
        layoutSections()
        scheduleResizeCommit()
    }
    override func layout() {
        let changed = lastSize != bounds.size
        super.layout()
        layoutSections()
        if changed { scheduleResizeCommit() }
    }
    override func viewDidEndLiveResize() {
        super.viewDidEndLiveResize()
        pendingResizeCommit?.cancel(); pendingResizeCommit = nil
        layoutSections(); refreshContent()
    }
    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil { cancelInteraction() }
        super.viewWillMove(toWindow: newWindow)
    }
    private func scheduleResizeCommit() {
        guard interaction == nil, !inLiveResize, pendingResizeCommit == nil else { return }
        let ticket = generation
        let work = DispatchWorkItem { [weak self] in
            guard let self else { return }
            self.pendingResizeCommit = nil
            guard self.generation == ticket, self.interaction == nil, !self.inLiveResize else { return }
            self.refreshContent()
        }
        pendingResizeCommit = work
        DispatchQueue.main.async(execute: work)
    }

    private func layoutSections() {
        guard !layingOut, containers.count == sections.count else { return }
        layingOut = true
        defer { layingOut = false }
        lastSize = bounds.size
        let available = bounds.height.isFinite ? max(0, bounds.height) : 0
        let tier = policy == .projectNews && sections.count > 1
            ? ProjectNewsAllocation.tier(available: available) : .expanded
        let tierChanged = tier != currentTier
        let priorPositions = handles.map { $0.frame.minY }
        let priorVisibility = containers.map { $0.isHidden || $0.contentIsCollapsed }
        currentTier = tier
        let heights: [CGFloat]
        if tier == .hidden {
            heights = [0] + ResizableSectionLayout.sizes(available: available, divider: 0,
                specs: Array(specs.dropFirst()), states: Array(states.dropFirst()))
        } else if tier == .compact {
            let compact = min(available, ProjectNewsAllocation.compactHeight)
            heights = [compact] + ResizableSectionLayout.sizes(available: available - compact, divider: 0,
                specs: Array(specs.dropFirst()), states: Array(states.dropFirst()))
        } else {
            heights = ResizableSectionLayout.sizes(available: available, divider: dividerThickness,
                                                  specs: specs, states: states)
        }
        var y: CGFloat = 0
        for index in containers.indices {
            let container = containers[index]
            container.frame = NSRect(x: 0, y: y, width: max(0, bounds.width), height: heights[index])
            container.isHidden = tier == .hidden && index == 0
            let collapsed = tier == .expanded && states.indices.contains(index) && states[index].collapsed
            container.setCollapsed(collapsed, customContent: sections[index].collapsedContent != nil)
            y += heights[index]
            if handles.indices.contains(index) {
                handles[index].frame = NSRect(x: 0, y: y, width: max(0, bounds.width), height: dividerThickness)
                handles[index].isHidden = tier != .expanded
                y += dividerThickness
            }
        }
        needsDisplay = true
        if window != nil {
            for index in handles.indices where priorPositions[index] != handles[index].frame.minY {
                NSAccessibility.post(element: handles[index], notification: .valueChanged)
            }
            if tierChanged || priorVisibility != containers.map({ $0.isHidden || $0.contentIsCollapsed }) {
                NSAccessibility.post(element: self, notification: .layoutChanged)
            }
        }
        if tierChanged { refreshContent() }
    }

    private func refreshContent(force: Bool = false, changedIDs: Set<String> = [], refreshEnvironment: Bool = false) {
        guard bounds.height > 0, bounds.width > 0, containers.count == sections.count else { return }
        for (index, section) in sections.enumerated() {
            let collapsed = currentTier == .expanded && states.indices.contains(index) && states[index].collapsed
            let measured = ResizableSections.CommittedLayout(height: containers[index].bounds.height,
                collapsed: collapsed, tier: currentTier)
            // A real parent update may change text mid-drag. Give that text
            // the last committed budget, not the transient divider position.
            let layout = interaction != nil && committed[section.id]?.tier == currentTier
                ? committed[section.id]! : measured
            if force || changedIDs.contains(section.id) || committed[section.id] != layout {
                committed[section.id] = layout
                containers[index].update(section: section, layout: layout, environment: environment, scope: scope)
            } else if refreshEnvironment {
                // Independent hosting views do not inherit defaultAppStorage,
                // disabled state, or custom environment values by themselves.
                containers[index].refreshEnvironment(environment, scope: scope)
            }
        }
    }

    func dividerHandle(at index: Int) -> ResizableSectionDividerHandle? {
        handles.indices.contains(index) ? handles[index] : nil
    }
    func restoreButton(at index: Int) -> NSButton? {
        containers.indices.contains(index) ? containers[index].restoreButton : nil
    }
    func dividerPosition(at index: Int) -> CGFloat { handles.indices.contains(index) ? handles[index].frame.minY : 0 }
    func dividerTitle(at index: Int) -> String {
        guard sections.indices.contains(index), sections.indices.contains(index + 1) else { return "Resize sections" }
        return "Resize \(sections[index].title) and \(sections[index + 1].title)"
    }
    var canAdjustDividers: Bool {
        environment.isEnabled && currentTier == .expanded && sections.count > 1 && bounds.height > 0
    }
    func dividerRange(at index: Int) -> ClosedRange<CGFloat> {
        guard containers.indices.contains(index), containers.indices.contains(index + 1) else { return 0...0 }
        let start = containers[index].frame.minY
        let pairHeight = containers[index].frame.height + containers[index + 1].frame.height
        let first = sections[index].collapsible ? sections[index].collapsedHeight : sections[index].minHeight
        let second = sections[index + 1].collapsible ? sections[index + 1].collapsedHeight : sections[index + 1].minHeight
        let low = start + max(0, first), high = start + max(0, pairHeight - max(0, second))
        guard low <= high else { let current = dividerPosition(at: index); return current...current }
        return low...high
    }
    @discardableResult
    func setDivider(at index: Int, percentage: Double) -> Bool {
        guard percentage.isFinite, beginDividerInteraction(at: index) else { return false }
        moveDivider(at: index, to: bounds.height * CGFloat(min(100, max(0, percentage)) / 100))
        endDividerInteraction(at: index)
        return true
    }

    @discardableResult
    func beginDividerInteraction(at index: Int) -> Bool {
        guard canAdjustDividers, handles.indices.contains(index) else { return false }
        cancelInteraction()
        userGeneration &+= 1
        pendingResizeCommit?.cancel(); pendingResizeCommit = nil
        interaction = .init(divider: index, original: states)
        return true
    }
    func moveDivider(at index: Int, to position: CGFloat) {
        guard let interaction, interaction.divider == index, canAdjustDividers else { return }
        states = ResizableSectionLayout.movingDivider(index: index, to: position, available: bounds.height,
            divider: dividerThickness, specs: specs, states: interaction.original)
        layoutSections() // Native frames only. No content builder or store call.
    }
    func endDividerInteraction(at index: Int) {
        guard let interaction, interaction.divider == index else { return }
        self.interaction = nil
        persistIfChanged(from: interaction.original)
        refreshContent()
    }
    func cancelInteraction() {
        handles.forEach { $0.cancelTracking() }
        guard let interaction else { return }
        self.interaction = nil
        states = interaction.original
        layoutSections()
    }
    @discardableResult
    func adjustDivider(at index: Int, by delta: CGFloat) -> Bool {
        guard canAdjustDividers else { return false }
        let position = dividerPosition(at: index)
        guard beginDividerInteraction(at: index) else { return false }
        moveDivider(at: index, to: position + delta)
        endDividerInteraction(at: index)
        return true
    }
    @discardableResult
    func resetDivider(at index: Int) -> Bool {
        guard canAdjustDividers, handles.indices.contains(index) else { return false }
        cancelInteraction(); userGeneration &+= 1
        let before = states
        states = ResizableSectionLayout.resetDivider(index: index, available: bounds.height,
            divider: dividerThickness, specs: specs, states: states)
        layoutSections(); refreshContent(); persistIfChanged(from: before)
        return true
    }
    @discardableResult
    func toggleSection(at index: Int) -> Bool {
        guard environment.isEnabled, currentTier == .expanded,
              sections.indices.contains(index), sections[index].collapsible else { return false }
        cancelInteraction(); userGeneration &+= 1
        let before = states
        states = ResizableSectionLayout.togglingCollapse(index: index, available: bounds.height,
            divider: dividerThickness, specs: specs, states: states)
        guard states != before else { return false }
        layoutSections(); refreshContent(); persistIfChanged(from: before)
        return true
    }
    private func persistIfChanged(from before: [ResizableSectionState]) {
        guard states != before, let scope else { return }
        store?.commit(scope: scope, states: states)
    }
    override func drawDivider(in rect: NSRect) {
        NSColor.separatorColor.setFill()
        NSRect(x: rect.minX, y: rect.midY, width: rect.width, height: 1).fill()
    }
    override func accessibilityChildren() -> [Any]? {
        // Expose our real adjustable handles exactly once, rather than also
        // inheriting NSSplitView's synthesized zero-height collapse splitters.
        var children: [Any] = []
        for index in containers.indices {
            if !containers[index].isHidden { children.append(containers[index]) }
            if handles.indices.contains(index), !handles[index].isHidden { children.append(handles[index]) }
        }
        return children
    }
    func retire() {
        generation &+= 1; userGeneration &+= 1
        scope = nil // Retained accessibility nodes become inert immediately.
        pendingResizeCommit?.cancel(); pendingResizeCommit = nil
        cancelInteraction()
        if let resetObserver { store?.removeResetObserver(resetObserver) }
        resetObserver = nil
        if let deactivateObserver { NotificationCenter.default.removeObserver(deactivateObserver) }
        deactivateObserver = nil
        isLoading = false
    }
}

@MainActor
private final class ResizableSectionContainer: NSView {
    let id: String
    let host = NSHostingView(rootView: AnyView(EmptyView()))
    private let collapsedHost = NSHostingView(rootView: AnyView(EmptyView()))
    private var normalContent: AnyView?
    private var collapsedContent: AnyView?
    let restoreButton = NSButton(title: "", target: nil, action: nil)
    var restore: (() -> Void)?
    private(set) var contentIsCollapsed = false
    var title: String { didSet { updateHeader() } }
    override var isFlipped: Bool { true }
    init(id: String, title: String) {
        self.id = id
        self.title = title
        super.init(frame: .zero)
        host.sizingOptions = []; collapsedHost.sizingOptions = []
        for view in [host, collapsedHost, restoreButton] as [NSView] {
            view.frame = bounds; view.autoresizingMask = [.width, .height]; addSubview(view)
        }
        collapsedHost.isHidden = true; restoreButton.isHidden = true
        restoreButton.isBordered = false
        restoreButton.alignment = .left
        restoreButton.target = self; restoreButton.action = #selector(restoreTapped)
        updateHeader()
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }
    private func updateHeader() {
        restoreButton.title = "▸ " + title
        restoreButton.setAccessibilityLabel("Restore " + title)
        setAccessibilityElement(true)
        setAccessibilityRole(.group)
        setAccessibilityLabel(title)
    }
    func setCollapsed(_ collapsed: Bool, customContent: Bool) {
        contentIsCollapsed = collapsed
        host.isHidden = collapsed
        collapsedHost.isHidden = !collapsed || !customContent
        restoreButton.isHidden = !collapsed || customContent
    }
    func update(section: ResizableSections.Section, layout: ResizableSections.CommittedLayout,
                environment: EnvironmentValues, scope: ResizableSectionsStore.Scope?) {
        normalContent = AnyView(section.content(layout).frame(maxWidth: .infinity, maxHeight: .infinity))
        if let collapsedContent = section.collapsedContent {
            self.collapsedContent = AnyView(collapsedContent(layout).frame(maxWidth: .infinity, maxHeight: .infinity))
        } else { collapsedContent = nil }
        refreshEnvironment(environment, scope: scope)
    }
    func refreshEnvironment(_ environment: EnvironmentValues, scope: ResizableSectionsStore.Scope?) {
        restoreButton.isEnabled = environment.isEnabled
        host.rootView = AnyView((normalContent ?? AnyView(EmptyView()))
            .environment(\.self, environment).id(scope))
        collapsedHost.rootView = AnyView((collapsedContent ?? AnyView(EmptyView()))
            .environment(\.self, environment).id(scope))
    }
    @objc private func restoreTapped() { restore?() }
}

/// Actual native input and accessibility provider. NSSplitView's deprecated
/// double-click-collapse delegate is deliberately unused: double-click resets.
@MainActor
final class ResizableSectionDividerHandle: NSView {
    let index: Int
    private weak var owner: ResizableSectionsNativeView?
    private var dragOffset: CGFloat?
    private var keyboardInteraction = false
    /// An index alone is not identity: a reordered split can have a different
    /// handle at the same index while an accessibility client retains this one.
    private var activeOwner: ResizableSectionsNativeView? {
        guard let owner, owner.acceptsHandleEvents,
              owner.dividerHandle(at: index) === self, superview === owner,
              let window, owner.window === window, !isHidden else { return nil }
        return owner
    }
    init(index: Int, owner: ResizableSectionsNativeView) {
        self.index = index; self.owner = owner
        super.init(frame: .zero)
        setAccessibilityIdentifier("resizable.sections.divider.\(index)")
    }
    required init?(coder: NSCoder) { fatalError("init(coder:) is unsupported") }
    override var acceptsFirstResponder: Bool { activeOwner?.canAdjustDividers == true }
    override var isFlipped: Bool { true }
    override func resetCursorRects() {
        if activeOwner?.canAdjustDividers == true { addCursorRect(bounds, cursor: .resizeUpDown) }
    }
    override func viewWillMove(toSuperview newSuperview: NSView?) {
        if let owner, newSuperview !== owner {
            if superview === owner, owner.dividerHandle(at: index) === self { owner.cancelInteraction() }
            cancelTracking()
            self.owner = nil
        }
        super.viewWillMove(toSuperview: newSuperview)
    }
    override func viewWillMove(toWindow newWindow: NSWindow?) {
        if newWindow == nil {
            activeOwner?.cancelInteraction()
            cancelTracking()
        }
        super.viewWillMove(toWindow: newWindow)
    }
    override func draw(_ dirtyRect: NSRect) {
        NSColor.separatorColor.setFill()
        NSRect(x: 0, y: bounds.midY, width: bounds.width, height: 1).fill()
        NSColor.secondaryLabelColor.setFill()
        NSRect(x: max(0, bounds.midX - 12), y: bounds.midY - 1, width: 24, height: 2).fill()
    }
    override func mouseDown(with event: NSEvent) {
        guard let owner = activeOwner, owner.canAdjustDividers else { return }
        if keyboardInteraction { owner.cancelInteraction() }
        window?.makeFirstResponder(self)
        if event.clickCount == 2 { dragOffset = nil; _ = owner.resetDivider(at: index); return }
        guard owner.beginDividerInteraction(at: index) else { return }
        dragOffset = owner.convert(event.locationInWindow, from: nil).y - owner.dividerPosition(at: index)
    }
    override func mouseDragged(with event: NSEvent) {
        guard let owner = activeOwner, let dragOffset else { cancelTracking(); return }
        owner.moveDivider(at: index, to: owner.convert(event.locationInWindow, from: nil).y - dragOffset)
    }
    override func mouseUp(with event: NSEvent) {
        guard let owner = activeOwner, dragOffset != nil else { cancelTracking(); return }
        dragOffset = nil; owner.endDividerInteraction(at: index)
    }
    override func keyDown(with event: NSEvent) {
        guard let owner = activeOwner, owner.canAdjustDividers else { cancelTracking(); return }
        switch event.keyCode {
        case 125, 126:
            if !keyboardInteraction {
                guard owner.beginDividerInteraction(at: index) else { return }
                keyboardInteraction = true
            }
            let step: CGFloat = event.modifierFlags.contains(.shift) ? 40 : 16
            owner.moveDivider(at: index, to: owner.dividerPosition(at: index) + (event.keyCode == 125 ? step : -step))
        case 115:
            if !event.isARepeat { _ = owner.resetDivider(at: index) }
        case 49, 36:
            if !event.isARepeat { _ = owner.toggleSection(at: index) }
        case 53: owner.cancelInteraction()
        default: super.keyDown(with: event)
        }
    }
    override func keyUp(with event: NSEvent) {
        guard let owner = activeOwner else { cancelTracking(); return }
        if keyboardInteraction, event.keyCode == 125 || event.keyCode == 126 {
            keyboardInteraction = false
            owner.endDividerInteraction(at: index)
        } else { super.keyUp(with: event) }
    }
    override func resignFirstResponder() -> Bool {
        let resigned = super.resignFirstResponder()
        if resigned, keyboardInteraction {
            // Focus may move within the same window before keyUp arrives.
            // Complete the already-previewed resize once at that boundary.
            keyboardInteraction = false
            activeOwner?.endDividerInteraction(at: index)
        }
        return resigned
    }
    fileprivate func cancelTracking() { dragOffset = nil; keyboardInteraction = false }
    override func accessibilityRole() -> NSAccessibility.Role? { .splitter }
    override func isAccessibilityElement() -> Bool { activeOwner != nil }
    override func isAccessibilityEnabled() -> Bool { activeOwner?.canAdjustDividers == true }
    override func accessibilityLabel() -> String? { activeOwner?.dividerTitle(at: index) }
    override func accessibilityOrientation() -> NSAccessibilityOrientation { .horizontal }
    override func accessibilityValue() -> Any? {
        guard let owner = activeOwner, owner.bounds.height > 0 else { return nil }
        return Double(owner.dividerPosition(at: index) / owner.bounds.height) * 100
    }
    override func accessibilityMinValue() -> Any? {
        guard let owner = activeOwner, owner.bounds.height > 0 else { return nil }
        return Double(owner.dividerRange(at: index).lowerBound / owner.bounds.height) * 100
    }
    override func accessibilityMaxValue() -> Any? {
        guard let owner = activeOwner, owner.bounds.height > 0 else { return nil }
        return Double(owner.dividerRange(at: index).upperBound / owner.bounds.height) * 100
    }
    override func setAccessibilityValue(_ value: Any?) {
        guard let owner = activeOwner, let number = value as? NSNumber else { return }
        _ = owner.setDivider(at: index, percentage: number.doubleValue)
    }
    override func accessibilityPerformIncrement() -> Bool { activeOwner?.adjustDivider(at: index, by: 16) ?? false }
    override func accessibilityPerformDecrement() -> Bool { activeOwner?.adjustDivider(at: index, by: -16) ?? false }
    override func accessibilityCustomActions() -> [NSAccessibilityCustomAction]? {
        guard activeOwner != nil else { return nil }
        return [
            .init(name: "Reset divider") { [weak self] in
                guard let self, let owner = self.activeOwner else { return false }
                return owner.resetDivider(at: self.index)
            },
            .init(name: "Collapse or restore section above") { [weak self] in
                guard let self, let owner = self.activeOwner else { return false }
                return owner.toggleSection(at: self.index)
            },
            .init(name: "Collapse or restore section below") { [weak self] in
                guard let self, let owner = self.activeOwner else { return false }
                return owner.toggleSection(at: self.index + 1)
            },
        ]
    }
}
