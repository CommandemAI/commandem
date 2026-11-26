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

    /// Escape closes an unpinned open panel. Returns whether it handled the key.
    @discardableResult
    func escape() -> Bool {
        guard isOpen, !isPinned else { return false }
        close()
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
    let commandemPath: String?
    let deliver: @MainActor (String) -> Void
    let isPinned: Bool
    let setPinned: (Bool) -> Void
    let close: () -> Void
    @ViewBuilder let chat: () -> Chat

    var body: some View {
        VStack(spacing: 0) {
            HStack(spacing: Space.sm) {
                Spacer(minLength: 0)
                Button { setPinned(!isPinned) } label: {
                    Image(systemName: isPinned ? "pin.fill" : "pin")
                }
                .buttonStyle(.borderless)
                .foregroundStyle(isPinned ? Color.accentColor : .secondary)
                .accessibilityIdentifier("admiral.panel.pin")
                .help(isPinned ? "Unpin: Escape closes the panel again" : "Pin: keep the panel open while you work")
                Button(action: close) { Image(systemName: "xmark") }
                    .buttonStyle(.borderless).foregroundStyle(.secondary)
                    .accessibilityIdentifier("admiral.panel.close")
                    .help("Close (Escape, or Cmd-Shift-.)")
            }
            .padding(.horizontal, Space.md).padding(.top, Space.sm)
            AdmiralTabHeader(store: store, deliverer: deliverer, commandemPath: commandemPath,
                             deliver: deliver, compact: true)
            AdmiralStepsSection(store: steps)
            escalations
            Divider()
            chat().frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .accessibilityIdentifier("admiral.panel")
    }

    @ViewBuilder private var escalations: some View {
        if case .loaded(let s) = store.phase, !s.escalations.isEmpty {
            Divider()
            ScrollView {
                Text(AdmiralEscalationText.document(s.escalations))
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(Space.md)
            }
            .frame(maxHeight: 150)
            .accessibilityIdentifier("admiral.panel.escalations")
        }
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
            .overlay(alignment: .trailing) {
                if panel.isOpen { drawer.transition(.move(edge: .trailing)) }
            }
            .animation(Motion.animation(.easeInOut(duration: 0.18)), value: panel.isOpen)
            .onAppear {
                if windowID.isEmpty { windowID = UUID().uuidString }
                panel.bind(windowID: windowID)
                AdmiralTab.removeFromStrips(paneKeys: model.projects.map { ChatRegistry.storageKey(for: $0.name) })
            }
    }

    private var drawer: some View {
        let names = model.projects.map(\.name)
        let host = AdmiralTab.hostProject(in: names)
        return HStack(spacing: 0) {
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
            AdmiralPanelSurface(
                store: .shared, deliverer: .shared, commandemPath: model.commandemPath,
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
            .frame(width: liveWidth ?? panel.width)
            .background(.regularMaterial)
            .overlay(alignment: .leading) { Divider() }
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
