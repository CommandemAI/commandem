import AppKit
import SwiftUI

extension Notification.Name {
    /// Posted by FindShortcutController for a Roadmap find; userInfo["pane"]
    /// is the pane storage key whose RoadmapView should open its search.
    static let commandemRoadmapFind = Notification.Name("commandem.roadmapFind")
}

/// Cmd+F, routed to the pane you are working in (owner reports, 2026-10-10:
/// "the command+f shortcut isn't working", then "Chat Cmd+F works, Roadmap
/// doesn't").
///
/// Why a local key monitor, not a view `.keyboardShortcut`: the first
/// binding was a hidden zero-size Button and it never fired in the running
/// app -- most plausibly SwiftUI's default Edit > Find also claims Cmd+F
/// (unconfirmed: the menu could not be read from the agent's process). A
/// local monitor sees the keyDown before any key-equivalent or menu
/// dispatch. The Ctrl+Tab project switcher uses the same seam.
///
/// Which pane: the owner's layout is Chat on the left and the Roadmap as the
/// second pane, and the first version only ever routed to the PRIMARY pane,
/// so Cmd+F over the roadmap went to the chat. Each pane now carries an
/// invisible PaneMarker naming what it shows; Cmd+F goes to the pane holding the
/// first responder, else the pane of the most recent click in that window
/// (VS Code's "last focused group"), else the pane under the pointer.
///
/// A Files pane focuses its filter -- UNLESS its inline source editor is
/// showing, in which case the pane target declines the request (its
/// `canHandle` closure) and Cmd+F passes through to CodeEditSourceEditor's
/// own native find (regression fixed 2026-10-12: the editing carve-out was
/// dropped when Files moved off blanket `.passThrough`, see the removed
/// `testFileTabsAndOtherTabsPassThrough`). Selected file tabs inside Chat,
/// sheets, excluded tabs and unrelated windows retain native fallback.
/// Generic pane routes consume only one eligible mounted endpoint.
/// Command+W uses the same pane focus to reach the mounted tab-close action;
/// non-chat destinations retain ordinary window close (Mission 740).
@MainActor
final class FindShortcutController {
    static let shared = FindShortcutController()
    private var monitor: Any?
    private var lastClick: (window: Int, point: NSPoint)?
    private init() {}

    /// What a pane is showing, parsed from its PaneMarker id.
    enum Pane: Equatable {
        case project(String, secondary: Bool)
        case companion(String)

        init?(markerID: String) {
            let parts = markerID.split(separator: "|", maxSplits: 1).map(String.init)
            guard parts.count == 2, !parts[1].isEmpty else { return nil }
            switch parts[0] {
            case "primary": self = .project(parts[1], secondary: false)
            case "second": self = .project(parts[1], secondary: true)
            case "companion": self = .companion(parts[1])
            default: return nil
            }
        }

        var markerID: String {
            switch self {
            case .project(let p, let secondary): return (secondary ? "second|" : "primary|") + p
            case .companion(let p): return "companion|" + p
            }
        }
    }

    enum Route: Equatable {
        /// Open the find bar of the chat in this namespace.
        case chat(project: String, namespace: String)
        /// Open the mission search of the RoadmapView bound to this pane key.
        case roadmap(paneKey: String)
        case files(paneKey: String), diff(paneKey: String), log(paneKey: String)
        case activity(paneKey: String), history(paneKey: String), board(paneKey: String)
        case notes(paneKey: String), links(paneKey: String)
        /// Not ours: let the key continue to its normal handler.
        case passThrough
    }

    /// Pure routing decision, testable without a window or an event.
    static func route(pane: Pane, tab: ProjectDetailView.Tab, tabs: ChatTabState) -> Route {
        switch pane {
        case .companion(let project):
            return .roadmap(paneKey: ChatRegistry.storageKey(for: project, secondary: true))
        case .project(let project, let secondary):
            let paneKey = ChatRegistry.storageKey(for: project, secondary: secondary)
            switch tab {
            case .chat:
                // A selected FILE tab has its own editor; leave Cmd+F to it.
                guard tabs.fileTab(tabs.selected) == nil else { return .passThrough }
                return .chat(project: project, namespace: ChatTabStore.resolvedNamespace(
                    forLocalID: tabs.selected, inPane: paneKey))
            case .roadmap, .overview:
                return .roadmap(paneKey: paneKey)
            case .files: return .files(paneKey: paneKey)
            case .diff: return .diff(paneKey: paneKey)
            case .log: return .log(paneKey: paneKey)
            case .activity: return .activity(paneKey: paneKey)
            case .history: return .history(paneKey: paneKey)
            case .board: return .board(paneKey: paneKey)
            case .notes: return .notes(paneKey: paneKey)
            case .links: return .links(paneKey: paneKey)
            default:
                return .passThrough
            }
        }
    }

    /// The marker whose window-space frame contains `point`; the smallest
    /// wins if regions ever nest. Pure.
    static func marker(at point: NSPoint, in markers: [(id: String, frame: NSRect)]) -> String? {
        markers.filter { $0.frame.contains(point) }
            .min { $0.frame.width * $0.frame.height < $1.frame.width * $1.frame.height }?.id
    }

    static func isCommandF(_ event: NSEvent) -> Bool {
        event.modifierFlags.intersection(.deviceIndependentFlagsMask) == .command
            && event.charactersIgnoringModifiers?.lowercased() == "f"
    }

    /// Install once (idempotent). Skipped under the snapshot harness, which
    /// must never grab keys during an off-screen render.
    func start() {
        guard monitor == nil else { return }
        guard ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.keyDown, .leftMouseDown]) { event in
            MainActor.assumeIsolated { FindShortcutController.shared.handle(event) }
        }
    }

    func handle(_ event: NSEvent) -> NSEvent? {
        if event.type == .leftMouseDown {
            lastClick = (event.windowNumber, event.locationInWindow)
            return event
        }
        guard let window = NSApp.keyWindow else { return event }
        return handle(event, in: window)
    }

    /// The monitor supplies the actual key window; XCTest supplies its own
    /// off-screen window without activating a second application.
    func handle(_ event: NSEvent, in key: NSWindow) -> NSEvent? {
        if event.type == .leftMouseDown {
            // Record only; resolving markers per click would walk the view
            // tree on every click. Resolution happens on a routed shortcut.
            lastClick = (event.windowNumber, event.locationInWindow)
            return event
        }
        if event.modifierFlags.intersection(.deviceIndependentFlagsMask) == [.command, .shift],
           event.charactersIgnoringModifiers?.lowercased() == "t", event.windowNumber == key.windowNumber {
            return CloseTabShortcut.undo(in: key) ? nil : event
        }
        if CloseTabShortcut.isCommandW(event) {
            guard event.windowNumber == key.windowNumber else { return event }
            return CloseTabShortcut.perform(in: key) ? nil : event
        }
        guard Self.isCommandF(event),
              MainWindowRegistry.shared.liveWindows().contains(where: { $0 === key }),
              key.attachedSheet == nil,
              key.contentView != nil else { return event }

        guard let marker = activePaneMarker(in: key), let pane = Pane(markerID: marker.paneID) else {
            return event
        }

        let registry = ChatRegistry.shared
        let tab: ProjectDetailView.Tab
        let tabs: ChatTabState
        switch pane {
        case .project(let project, let secondary):
            tab = registry.viewState(for: project, secondary: secondary).tab
            tabs = ChatTabStore.state(for: ChatRegistry.storageKey(for: project, secondary: secondary))
        case .companion:
            tab = .roadmap
            tabs = ChatTabState()
        }
        switch Self.route(pane: pane, tab: tab, tabs: tabs) {
        case .chat(let project, let namespace):
            registry.viewState(project: project, key: namespace).findRequest &+= 1
            return nil
        case .roadmap(let paneKey):
            NotificationCenter.default.post(name: .commandemRoadmapFind, object: nil,
                                            userInfo: ["pane": paneKey])
            return nil
        case .files(let paneKey), .diff(let paneKey), .log(let paneKey),
             .activity(let paneKey), .history(let paneKey), .board(let paneKey),
             .notes(let paneKey), .links(let paneKey):
            return PaneFindRequest.post(in: key, paneKey: paneKey, tab: tab) ? nil : event
        case .passThrough:
            return event
        }
    }

    /// Shared with close routing so both shortcuts use the same pane focus.
    func activePaneMarker(in key: NSWindow) -> PaneMarkerNSView? {
        guard let content = key.contentView else { return nil }
        let markers = PaneMarkerNSView.all(in: content).map { ($0, $0.convert($0.bounds, to: nil)) }
        func marker(at point: NSPoint) -> PaneMarkerNSView? {
            markers.filter { $0.1.contains(point) }
                .min { $0.1.width * $0.1.height < $1.1.width * $1.1.height }?.0
        }
        // Keyboard focus wins (owner report 2026-12-06: focus in the right
        // pane, Cmd-1 acted on the left because an earlier click there
        // outranked it). The last click is the fallback when no pane holds
        // focus, so a toolbar or out-of-pane click never masks valid focus.
        if let responder = key.firstResponder as? NSView, responder.window === key {
            let r = responder.convert(responder.bounds, to: nil)
            if let focusedMarker = marker(at: NSPoint(x: r.midX, y: r.midY)) {
                return focusedMarker
            }
        }
        if let click = lastClick, click.window == key.windowNumber,
           let clickedMarker = marker(at: click.point) {
            return clickedMarker
        }
        return marker(at: key.mouseLocationOutsideOfEventStream)
    }
}

/// An invisible, non-interactive view filling a pane, naming what the pane
/// shows so FindShortcutController can tell which pane a click or the focus
/// is in. hitTest returns nil, so it never intercepts input.
struct PaneMarker: NSViewRepresentable {
    let id: String
    func makeNSView(context: Context) -> PaneMarkerNSView {
        let v = PaneMarkerNSView()
        v.paneID = id
        return v
    }
    func updateNSView(_ nsView: PaneMarkerNSView, context: Context) { nsView.paneID = id }
}

final class PaneMarkerNSView: NSView {
    var paneID = ""
    // Middle-button regions share geometry, never shortcut routing/focus.
    var routesShortcuts = true
    override func hitTest(_ point: NSPoint) -> NSView? { nil }

    static func all(in root: NSView, includingGestureOnly: Bool = false,
                    includingHidden: Bool = false) -> [PaneMarkerNSView] {
        var out: [PaneMarkerNSView] = []
        var stack: [NSView] = [root]
        while let v = stack.popLast() {
            if let m = v as? PaneMarkerNSView, !m.paneID.isEmpty, m.window != nil,
               includingHidden || !m.isHiddenOrHasHiddenAncestor,
               m.routesShortcuts || includingGestureOnly { out.append(m) }
            stack.append(contentsOf: v.subviews)
        }
        return out
    }
}
