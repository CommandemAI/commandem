import AppKit
import SwiftUI

// Pop out (owner request 2026-12-09, Mission m-f94b0e58 "Independent windows").
// A view can live in its own resizable window. The window hosts the SAME live
// model objects the docked view uses (the caller builds the content from the
// existing objects; nothing is copied). While it is out, the docked spot shows
// a small placeholder with a Dock back button; closing the window docks it
// back. Only the window frame is remembered: one defaults key per view,
// written when a resize ends, when a move settles, and when the window closes,
// never per frame. No general pane-layout system: two kinds, one window each.

enum PopOutKind: String, CaseIterable {
    case admiral, allProjects

    var title: String {
        switch self {
        case .admiral: return "Admiral"
        case .allProjects: return "All projects"
        }
    }
    var defaultSize: NSSize {
        switch self {
        case .admiral: return NSSize(width: 520, height: 720)
        case .allProjects: return NSSize(width: 980, height: 720)
        }
    }
}

@MainActor
final class PopOutController: ObservableObject {
    static let shared = PopOutController()

    /// Views currently shown in their own window; the docked spots read this.
    @Published private(set) var poppedOut: Set<PopOutKind> = []
    /// Frame writes per view since launch (a test seam: close writes exactly once).
    private(set) var frameWriteCount: [PopOutKind: Int] = [:]

    private let defaults: UserDefaults
    private let show: (NSWindow) -> Void
    private var windows: [PopOutKind: NSWindow] = [:]
    private var delegates: [PopOutKind: PopOutWindowDelegate] = [:]
    private var moveSettle: [PopOutKind: DispatchWorkItem] = [:]

    /// `show` is injectable: the app orders the window front and keys it (the
    /// owner just clicked); tests order it front without activating the app.
    init(defaults: UserDefaults = TestPrefsOverride.defaults,
         show: @escaping (NSWindow) -> Void = { $0.requestFocus(.makeKeyAndOrderFront, because: "popout.show") }) {
        self.defaults = defaults
        self.show = show
    }

    static func frameKey(_ kind: PopOutKind) -> String { "commandem.popout.frame.\(kind.rawValue)" }

    func isPoppedOut(_ kind: PopOutKind) -> Bool { poppedOut.contains(kind) }
    func window(for kind: PopOutKind) -> NSWindow? { windows[kind] }

    /// Opens `content` in the view's own window, or brings the open one front.
    @discardableResult
    func popOut<Content: View>(_ kind: PopOutKind, content: Content) -> NSWindow? {
        if let existing = windows[kind] { show(existing); return existing }
        let host = NSHostingController(rootView: content)
        let window = NSWindow(contentViewController: host)
        window.title = kind.title
        window.styleMask = [.titled, .closable, .miniaturizable, .resizable]
        window.isReleasedWhenClosed = false
        window.setContentSize(kind.defaultSize)
        if let saved = defaults.string(forKey: Self.frameKey(kind)) {
            let frame = NSRectFromString(saved)
            if frame.width >= 240, frame.height >= 160 { window.setFrame(frame, display: false) }
        } else {
            window.center()
        }
        let delegate = PopOutWindowDelegate(controller: self, kind: kind)
        window.delegate = delegate
        delegates[kind] = delegate
        windows[kind] = window
        poppedOut.insert(kind)
        show(window)
        return window
    }

    /// Brings the view back to its docked spot by closing its window.
    func dock(_ kind: PopOutKind) { windows[kind]?.close() }

    // MARK: window events (called by the delegate)

    fileprivate func writeFrame(_ kind: PopOutKind) {
        guard let window = windows[kind] else { return }
        defaults.set(NSStringFromRect(window.frame), forKey: Self.frameKey(kind))
        frameWriteCount[kind, default: 0] += 1
    }

    /// A drag sends a move per frame; write once after it has been still.
    fileprivate func moved(_ kind: PopOutKind) {
        moveSettle[kind]?.cancel()
        let item = DispatchWorkItem { [weak self] in self?.writeFrame(kind) }
        moveSettle[kind] = item
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.5, execute: item)
    }

    fileprivate func willClose(_ kind: PopOutKind) {
        moveSettle[kind]?.cancel()
        moveSettle[kind] = nil
        writeFrame(kind)
        let window = windows[kind]
        windows[kind] = nil
        delegates[kind] = nil
        poppedOut.remove(kind)
        // Drop the hosted view so the window no longer retains the live model.
        window?.delegate = nil
        window?.contentViewController = nil
    }
}

@MainActor
final class PopOutWindowDelegate: NSObject, NSWindowDelegate {
    private weak var controller: PopOutController?
    private let kind: PopOutKind
    init(controller: PopOutController, kind: PopOutKind) { self.controller = controller; self.kind = kind }

    func windowDidEndLiveResize(_ notification: Notification) { controller?.writeFrame(kind) }
    func windowDidMove(_ notification: Notification) { controller?.moved(kind) }
    func windowWillClose(_ notification: Notification) { controller?.willClose(kind) }
}

/// The docked spot: the real view, or a small placeholder while it is out.
struct PopOutDockSlot<Docked: View>: View {
    let kind: PopOutKind
    @ObservedObject var controller: PopOutController = .shared
    @ViewBuilder let docked: () -> Docked

    var body: some View {
        if controller.isPoppedOut(kind) {
            PopOutPlaceholder(kind: kind) { controller.dock(kind) }
        } else {
            docked()
        }
    }
}

struct PopOutPlaceholder: View {
    let kind: PopOutKind
    let dockBack: () -> Void

    var body: some View {
        VStack(spacing: Space.sm) {
            Image(systemName: "macwindow.on.rectangle").font(.system(size: 28, weight: .light)).foregroundStyle(.tertiary)
            Text("Shown in its own window").font(.callout).foregroundStyle(.secondary)
            Button("Dock back", action: dockBack)
                .accessibilityIdentifier("popout.dock.\(kind.rawValue)")
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .accessibilityIdentifier("popout.placeholder.\(kind.rawValue)")
    }
}

/// A header button that pops a view out.
struct PopOutButton: View {
    let kind: PopOutKind
    let action: () -> Void
    var body: some View {
        Button(action: action) { Image(systemName: "arrow.up.forward.app") }
            .buttonStyle(.borderless).foregroundStyle(.secondary)
            .accessibilityLabel("Pop out")
            .accessibilityIdentifier("popout.button.\(kind.rawValue)")
            .help(kind == .admiral ? "Pop out the Admiral into its own window" : "Pop out \(kind.title) into its own window")
    }
}

/// The window root's theme modifiers, re-applied inside a popped-out window
/// (the SwiftUI environment does not cross into a separate NSWindow).
struct PopOutThemed<Content: View>: View {
    let content: Content
    var body: some View {
        content
            .tint(ThemeStore.current.map { Color(hex: $0.accent) })
            .themedForeground()
    }
}
