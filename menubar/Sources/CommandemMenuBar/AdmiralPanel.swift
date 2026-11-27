import SwiftUI

// The Admiral side panel (Mission m-dba62cfd). The Admiral left the Commandem
// project's tab strip: it is a toolbar button on every screen that opens this
// drawer over the right edge of the window, above whatever is there (the
// content does not reflow). The panel shows the Lookout header, the open
// escalations by level and then the Admiral's own chat, reusing the ordinary
// chat view on the namespace the tab used, so history carries over. Shells
// render: every number comes from `commandem admiral status --json`.

/// Per-window panel state (open, pinned, width). Written only on a discrete
/// user action, never per message or per frame.
@MainActor
final class AdmiralPanelState: ObservableObject {
    static let minWidth: Double = 320
    static let maxWidth: Double = 720
    static let defaultWidth: Double = 400

    static func clamp(_ w: Double) -> Double { min(maxWidth, max(minWidth, w)) }

    @Published private(set) var isOpen = false
    @Published private(set) var isPinned = false
    @Published private(set) var width: Double = AdmiralPanelState.defaultWidth
    @Published private(set) var size: AdmiralPanelSize = .pane

    private let defaults: UserDefaults
    private var windowID: String?

    init(defaults: UserDefaults = TestPrefsOverride.defaults) { self.defaults = defaults }

    private func key(_ name: String) -> String? {
        windowID.map { "commandem.admiralPanel.\($0).\(name)" }
    }

    /// Loads this window's remembered state. Called once the scene's id is known.
    func bind(windowID id: String) {
        guard windowID != id else { return }
        windowID = id
        if let k = key("open"), defaults.object(forKey: k) != nil { isOpen = defaults.bool(forKey: k) }
        if let k = key("pinned"), defaults.object(forKey: k) != nil { isPinned = defaults.bool(forKey: k) }
        if let k = key("width"), defaults.object(forKey: k) != nil { width = Self.clamp(defaults.double(forKey: k)) }
        if let k = key("size"), let raw = defaults.string(forKey: k), let sz = AdmiralPanelSize(rawValue: raw) { size = sz }
    }

    /// The size control and shortcut. A closed panel opens at its current size
    /// first; an open one moves to the next size. Written on the discrete action.
    func cycleSize() {
        guard isOpen else { open(); return }
        setSize(size.next)
    }

    /// Window command prefix for the live-snapshot driver: "admiralSize:mini",
    /// "admiralSize:pane", "admiralSize:wide" or "admiralSize:closed".
    static let sizeCommandPrefix = "admiralSize:"

    /// Applies a size command; false when the text is not one.
    @discardableResult
    func apply(sizeCommand c: String) -> Bool {
        guard c.hasPrefix(Self.sizeCommandPrefix) else { return false }
        let arg = String(c.dropFirst(Self.sizeCommandPrefix.count))
        if arg == "closed" { close(); return true }
        guard let sz = AdmiralPanelSize(rawValue: arg) else { return false }
        open(); setSize(sz)
        return true
    }

    func setSize(_ new: AdmiralPanelSize) {
        guard size != new else { return }
        size = new
        if let k = key("size") { defaults.set(new.rawValue, forKey: k) }
    }

    func open() { set(open: true) }
    func close() { set(open: false) }
    func toggle() { set(open: !isOpen) }

    func setPinned(_ on: Bool) {
        isPinned = on
        if let k = key("pinned") { defaults.set(on, forKey: k) }
    }

    /// Commit a resize (end of a drag), not every frame.
    func commitWidth(_ w: Double) {
        width = Self.clamp(w)
        if let k = key("width") { defaults.set(width, forKey: k) }
    }

    /// Escape steps an unpinned open panel down one size (whole area, side
    /// pane, strip) and closes it from the strip. A pinned panel ignores it.
    /// Returns whether it handled the key.
    @discardableResult
    func escape() -> Bool {
        guard isOpen, !isPinned else { return false }
        if let smaller = size.smaller { setSize(smaller) } else { close() }
        return true
    }

    private func set(open on: Bool) {
        guard isOpen != on else { return }
        isOpen = on
        if let k = key("open") { defaults.set(on, forKey: k) }
    }
}

enum AdmiralToolbarBadge {
    /// "" for none, the count up to 9, then "9+".
    static func text(_ count: Int) -> String {
        count <= 0 ? "" : (count > 9 ? "9+" : String(count))
    }
}

/// One scrolled document of the open escalations, highest level first.
enum AdmiralEscalationText {
    static func document(_ escalations: [AdmiralEscalation]) -> AttributedString {
        var out = AttributedString()
        let levels = Dictionary(grouping: escalations.prefix(AdmiralWakePacket.maxListed)) { min(3, max(0, $0.level)) }
        for level in levels.keys.sorted(by: >) {
            let rows = levels[level] ?? []
            var head = AttributedString("Level \(level) (\(rows.count))\n")
            head.font = .caption.bold()
            out += head
            for e in rows {
                var line = AttributedString("\(e.project): \(e.subject)\n")
                line.font = .callout
                out += line
                if !e.evidence.isEmpty {
                    var ev = AttributedString(e.evidence + "\n")
                    ev.font = .caption
                    ev.foregroundColor = .secondary
                    out += ev
                }
            }
        }
        let extra = escalations.count - AdmiralWakePacket.maxListed
        if extra > 0 { out += AttributedString("and \(extra) more\n") }
        return out
    }
}

/// The titlebar button: icon plus a badge with the open escalation count.
struct AdmiralToolbarButton: View {
    @ObservedObject var store: AdmiralStatusStore = .shared
    @ObservedObject var panel: AdmiralPanelState

    var body: some View {
        let badge = AdmiralToolbarBadge.text(store.openEscalationCount)
        Button { panel.toggle() } label: {
            ZStack(alignment: .topTrailing) {
                AdmiralBadgeView(size: 18)
                if !badge.isEmpty {
                    Text(badge).font(.system(size: 9, weight: .bold)).foregroundStyle(.white)
                        .padding(.horizontal, 4).background(Capsule().fill(Color.red))
                        .offset(x: 8, y: -6)
                        .accessibilityIdentifier("commandcenter.toolbar.admiral.badge")
                }
            }
        }
        .buttonStyle(.borderless)
        .foregroundStyle(panel.isOpen ? Color.accentColor : .secondary)
        .accessibilityIdentifier("commandcenter.toolbar.admiral")
        .help("\(AdmiralBranding.name): the master orchestrator. Cmd-Shift-.")
    }
}

/// The drawer's content. The chat is injected so snapshots can stand in for it.
struct AdmiralPanelSurface<Chat: View>: View {
    @ObservedObject var store: AdmiralStatusStore
    @ObservedObject var deliverer: AdmiralWakeDeliverer
    @ObservedObject var steps: AdmiralStepsStore = .shared
    /// Both lists start collapsed to one line so the chat keeps the room.
    @StateObject private var sections = AdmiralSectionsState()
    /// Snapshot seam: render the sections already expanded. Production leaves it false.
    var startExpanded = false
    var startEscalationsExpanded = false
    var size: AdmiralPanelSize = .pane
    var containerWidth: Double = 1000
    var setSize: (AdmiralPanelSize) -> Void = { _ in }
    var sendFromStrip: (String) -> Void = { _ in }
    let commandemPath: String?
    let deliver: @MainActor (String) -> Void
    let isPinned: Bool
    let setPinned: (Bool) -> Void
    let close: () -> Void
    @ViewBuilder let chat: () -> Chat

    var body: some View {
        let layout = AdmiralPanelLayout.make(size: size, paneWidth: 400, containerWidth: containerWidth)
        VStack(spacing: 0) {
            controls
            if layout.showsMiniStrip {
                AdmiralMiniStrip(store: store, steps: steps, grow: { setSize(.pane) }, send: sendFromStrip)
            } else {
                AdmiralTabHeader(store: store, deliverer: deliverer, commandemPath: commandemPath,
                                 deliver: deliver, compact: true)
                if layout.sideBySide {
                    HStack(spacing: 0) {
                        chat().frame(maxWidth: .infinity, maxHeight: .infinity)
                        Divider()
                        VStack(spacing: 0) {
                            AdmiralStepsSection(store: steps, expanded: Binding(get: { sections.stepsExpanded }, set: { sections.setSteps($0) }), maxListHeight: 320)
                            AdmiralEscalationsSection(store: store, expanded: Binding(get: { sections.escalationsExpanded }, set: { sections.setEscalations($0) }), maxListHeight: 280)
                            Spacer(minLength: 0)
                        }
                        .frame(width: AdmiralPanelLayout.wideSideWidth)
                    }
                } else {
                    AdmiralStepsSection(store: steps, expanded: Binding(get: { sections.stepsExpanded }, set: { sections.setSteps($0) }))
                    AdmiralEscalationsSection(store: store, expanded: Binding(get: { sections.escalationsExpanded }, set: { sections.setEscalations($0) }))
                    Divider()
                    chat().frame(maxWidth: .infinity, maxHeight: .infinity)
                }
            }
        }
        .accessibilityIdentifier("admiral.panel")
        .onAppear {
            if startExpanded { sections.setSteps(true) }
            if startEscalationsExpanded { sections.setEscalations(true) }
        }
    }

    private var controls: some View {
        HStack(spacing: Space.sm) {
            AdmiralSizeControl(size: size, setSize: setSize)
            Spacer(minLength: 0)
            Button { setPinned(!isPinned) } label: {
                Image(systemName: isPinned ? "pin.fill" : "pin")
            }
            .buttonStyle(.borderless)
            .foregroundStyle(isPinned ? Color.accentColor : .secondary)
            .accessibilityIdentifier("admiral.panel.pin")
            .help(isPinned ? "Unpin: Escape steps the panel down again" : "Pin: keep the panel open while you work")
            Button(action: close) { Image(systemName: "xmark") }
                .buttonStyle(.borderless).foregroundStyle(.secondary)
                .accessibilityIdentifier("admiral.panel.close")
                .help("Close (Cmd-Shift-.)")
        }
        .padding(.horizontal, Space.md).padding(.top, Space.sm)
    }
}

/// Wraps the detail column: draws the drawer over its right edge.
struct AdmiralPanelHost<Content: View>: View {
    @ObservedObject var panel: AdmiralPanelState
    let model: CommandemModel
    let registry: ChatRegistry
    @ViewBuilder let content: () -> Content
    @SceneStorage("commandem.admiralPanel.windowID") private var windowID = ""
    @State private var dragStart: Double?
    @State private var liveWidth: Double?

    var body: some View {
        content()
            .overlay {
                if panel.isOpen {
                    GeometryReader { geo in
                        drawer(containerWidth: geo.size.width)
                            .frame(width: geo.size.width, height: geo.size.height, alignment: .trailing)
                    }
                    .transition(.move(edge: .trailing))
                }
            }
            .background(sizeShortcut)
            .animation(Motion.animation(.easeInOut(duration: 0.18)), value: panel.isOpen)
            .animation(Motion.animation(.easeInOut(duration: 0.18)), value: panel.size)
            .onAppear {
                if windowID.isEmpty { windowID = UUID().uuidString }
                panel.bind(windowID: windowID)
                AdmiralTab.removeFromStrips(paneKeys: model.projects.map { ChatRegistry.storageKey(for: $0.name) })
            }
    }

    /// Cmd-Option-. cycles the size (Cmd-Shift-. toggles the panel). Kept in
    /// this type, not in CommandemWindow, whose body is at the type-check ceiling.
    private var sizeShortcut: some View {
        Button("") { panel.cycleSize() }.keyboardShortcut(".", modifiers: [.command, .option])
            .opacity(0).frame(width: 0, height: 0).accessibilityHidden(true)
    }

    private func drawer(containerWidth: Double) -> some View {
        let names = model.projects.map(\.name)
        let host = AdmiralTab.hostProject(in: names)
        let layout = AdmiralPanelLayout.make(size: panel.size, paneWidth: liveWidth ?? panel.width, containerWidth: containerWidth)
        return HStack(spacing: 0) {
            if layout.resizable {
            Rectangle().fill(Color.clear).frame(width: 6)
                .contentShape(Rectangle())
                .onHover { inside in if inside { NSCursor.resizeLeftRight.push() } else { NSCursor.pop() } }
                .gesture(DragGesture(minimumDistance: 1, coordinateSpace: .global)
                    .onChanged { g in
                        let base = dragStart ?? panel.width
                        dragStart = base
                        liveWidth = AdmiralPanelState.clamp(base - g.translation.width)
                    }
                    .onEnded { _ in
                        if let w = liveWidth { panel.commitWidth(w) }
                        dragStart = nil; liveWidth = nil
                    })
                .accessibilityIdentifier("admiral.panel.resize")
            }
            AdmiralPanelSurface(
                store: .shared, deliverer: .shared, size: panel.size, containerWidth: containerWidth,
                setSize: { panel.setSize($0) },
                sendFromStrip: { text in Task { _ = await AdmiralWakeWiring.sendHandoff("@\(AdmiralBranding.name) " + text) } },
                commandemPath: model.commandemPath,
                deliver: { text in
                    if let h = host, let ns = AdmiralTab.storedNamespace {
                        registry.chat(project: h, key: ns, agent: registry.viewState(project: h, key: ns).chatAgent).pendingDraft = text
                    }
                },
                isPinned: panel.isPinned, setPinned: { panel.setPinned($0) }, close: { panel.close() }) {
                if let h = host, let ns = AdmiralTab.storedNamespace {
                    ChatTabHost(project: h, model: model, paneChat: nil,
                                chatState: registry.viewState(project: h, key: ns),
                                chatRegistry: registry, namespace: ns,
                                openRoadmapRef: nil, onOpenCrossSearchResult: nil)
                } else {
                    Text("Starting \(AdmiralBranding.name)...").foregroundStyle(.secondary)
                }
            }
            .frame(width: layout.width.map { CGFloat($0) }, alignment: .trailing)
            .frame(maxWidth: layout.width == nil ? .infinity : nil)
            .background(.regularMaterial)
            .overlay(alignment: .leading) { AdmiralEdgeLine() }
            .shadow(color: .black.opacity(0.18), radius: 8, x: -2)
        }
        .background(escapeKey)
    }

    @ViewBuilder private var escapeKey: some View {
        if !panel.isPinned {
            Button("") { panel.escape() }.keyboardShortcut(.cancelAction)
                .opacity(0).frame(width: 0, height: 0).accessibilityHidden(true)
        }
    }
}
