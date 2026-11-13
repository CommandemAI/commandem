import AppKit
import SwiftUI

// WindowPlacement: the ONE place an auxiliary window decides where it opens.
//
// Trigger (owner report 2026-11-13): (owner request) opened at the screen centre while the app
// was drawn on the right third. Mechanism: FullTableWindow and FleetWindow called
// NSWindow.center(), which centres on the main screen and ignores where the window that opened
// them is. Rule, for every auxiliary window opened from a main window:
// 1. Same screen as the parent (the screen holding most of the parent's frame).
// 2. Centred over the parent when it fits inside the parent's frame, otherwise cascaded from the
//    parent's top-left, then clamped inside that screen's visible frame.
// 3. A frame the user left behind last time is restored only if it is still on a connected
//    screen AND that is the parent's screen; otherwise rule 2.
// The pure function takes screens as values so tests need no displays.

struct WindowPlacementScreen: Equatable {
    var frame: CGRect
    var visibleFrame: CGRect
}

enum WindowPlacementRule {
    static let cascade: CGFloat = 30

    /// Screen holding the largest part of `rect`; the first screen when none intersects.
    static func screen(containing rect: CGRect, in screens: [WindowPlacementScreen]) -> WindowPlacementScreen? {
        var best: (WindowPlacementScreen, CGFloat)?
        for s in screens {
            let i = s.frame.intersection(rect)
            let area = i.isNull ? 0 : i.width * i.height
            if best == nil || area > best!.1 { best = (s, area) }
        }
        return best?.0
    }

    static func clamp(_ frame: CGRect, to visible: CGRect) -> CGRect {
        var f = frame
        f.origin.x = f.width >= visible.width ? visible.minX : max(visible.minX, min(f.origin.x, visible.maxX - f.width))
        f.origin.y = f.height >= visible.height ? visible.minY : max(visible.minY, min(f.origin.y, visible.maxY - f.height))
        return f
    }

    /// A frame is remembered only when the user moved the window away from where it was placed.
    /// Remembering the placement itself would pin the window to a stale spot (the old parent's).
    static func shouldRemember(placed: CGRect, final: CGRect) -> Bool {
        abs(placed.origin.x - final.origin.x) > 1 || abs(placed.origin.y - final.origin.y) > 1
    }

    static func frame(size: CGSize, parent: CGRect?, screens: [WindowPlacementScreen], saved: CGRect?) -> CGRect {
        guard let parent, let screen = screen(containing: parent, in: screens) else {
            // No parent: the first screen, centred. Never a guess about another display.
            let vis = screens.first?.visibleFrame ?? CGRect(x: 0, y: 0, width: 1440, height: 900)
            return clamp(CGRect(x: vis.midX - size.width / 2, y: vis.midY - size.height / 2,
                                width: size.width, height: size.height), to: vis)
        }
        let visible = screen.visibleFrame
        // Restore a remembered frame only on a connected screen that is the parent's screen.
        if let saved, let savedScreen = self.screen(containing: saved, in: screens),
           savedScreen == screen, savedScreen.frame.intersects(saved),
           visible.contains(CGPoint(x: saved.midX, y: saved.midY)) {
            return clamp(saved, to: visible)
        }
        let fits = size.width <= parent.width && size.height <= parent.height
        let origin: CGPoint = fits
            ? CGPoint(x: parent.midX - size.width / 2, y: parent.midY - size.height / 2)
            : CGPoint(x: parent.minX + cascade, y: parent.maxY - cascade - size.height)
        return clamp(CGRect(origin: origin, size: size), to: visible)
    }
}

@MainActor
enum WindowPlacement {
    private static func key(_ name: String) -> String { "commandem.auxWindowFrame.\(name)" }
    private static var observed = NSHashTable<NSWindow>.weakObjects()

    /// The window an auxiliary window was opened from: the key or main window that is not itself
    /// the window being placed.
    static func parentWindow(excluding w: NSWindow? = nil) -> NSWindow? {
        if let main = MainWindowRegistry.shared.activationWindow(), main !== w, main.isVisible { return main }
        return [NSApp.keyWindow, NSApp.mainWindow].compactMap { $0 }.first { $0 !== w && $0.isVisible && !($0 is NSPanel) }
    }

    static func screens() -> [WindowPlacementScreen] {
        NSScreen.screens.map { WindowPlacementScreen(frame: $0.frame, visibleFrame: $0.visibleFrame) }
    }

    /// Place `window` per the rule and remember its frame when it closes. `name` keys the remembered
    /// frame (never written per move or per keystroke, only on close).
    static func place(_ window: NSWindow, name: String, relativeTo parent: NSWindow? = nil,
                      defaults: UserDefaults = TestPrefsOverride.defaults) {
        let p = parent ?? parentWindow(excluding: window)
        var saved: CGRect?
        if let s = defaults.string(forKey: key(name)) {
            let r = NSRectFromString(s)
            if r.width > 0, r.height > 0 { saved = r }
        }
        let f = WindowPlacementRule.frame(size: window.frame.size, parent: p?.frame, screens: screens(), saved: saved)
        window.setFrame(f, display: false)
        let placed = window.frame
        if !observed.contains(window) {
            observed.add(window)
            NotificationCenter.default.addObserver(forName: NSWindow.willCloseNotification, object: window, queue: .main) { [weak window] _ in
                MainActor.assumeIsolated {
                    if let window, WindowPlacementRule.shouldRemember(placed: placed, final: window.frame) {
                        defaults.set(NSStringFromRect(window.frame), forKey: key(name))
                    }
                }
            }
        }
    }
}

/// Places the window hosting this view once, when it first appears (SwiftUI scenes such as Settings
/// create their own NSWindow). Subsequent opens of the same window keep the system's frame.
struct WindowPlacementHook: NSViewRepresentable {
    let name: String
    func makeNSView(context: Context) -> NSView { HookView(name: name) }
    func updateNSView(_ nsView: NSView, context: Context) {}
    private final class HookView: NSView {
        let name: String
        private var placed = false
        init(name: String) { self.name = name; super.init(frame: .zero) }
        required init?(coder: NSCoder) { fatalError() }
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            guard !placed, let w = window else { return }
            placed = true
            DispatchQueue.main.async { MainActor.assumeIsolated { WindowPlacement.place(w, name: self.name) } }
        }
    }
}
