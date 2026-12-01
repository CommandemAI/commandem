import AppKit

/// A Dock click on a running app sends the reopen event. Commandem is a
/// window-plus-menu-bar app: its main window can be closed, ordered out,
/// miniaturized, on another Space or left off-screen by a display change, and a
/// click on the Dock icon must always end with a visible main window in front.
/// The decision is a pure function of the window's state so it is testable
/// without AppKit; the executor below applies the steps.
enum DockReopen {
    struct WindowState: Equatable {
        var isMiniaturized: Bool
        var isVisible: Bool
        var isOnActiveSpace: Bool
        /// The frame meaningfully overlaps some screen's visible area.
        var isOnAnyScreen: Bool
    }

    enum Step: Equatable { case deminiaturize, moveToActiveSpace, recenterOnScreen, orderFront }

    /// Steps that bring the window to the front, or [] when there is no window
    /// (the caller then opens a new one).
    static func steps(for window: WindowState?) -> [Step] {
        guard let window else { return [] }
        var steps: [Step] = []
        if window.isMiniaturized { steps.append(.deminiaturize) }
        if !window.isOnActiveSpace { steps.append(.moveToActiveSpace) }
        if !window.isOnAnyScreen { steps.append(.recenterOnScreen) }
        steps.append(.orderFront)
        return steps
    }

    /// Whether the app delegate takes over the reopen event (returning false to
    /// AppKit) rather than leaving SwiftUI's default. Never under the snapshot
    /// harness, and not before the launch opener is mounted (nothing could
    /// open a window yet).
    static func takesOverReopen(isSnapshotHarness: Bool, launchOpenerReady: Bool) -> Bool {
        !isSnapshotHarness && launchOpenerReady
    }

    /// Smallest overlap with a screen that still counts as reachable.
    private static let reachable = CGSize(width: 120, height: 48)

    @MainActor static func state(of window: NSWindow) -> WindowState {
        let onScreen = NSScreen.screens.contains { screen in
            let overlap = screen.visibleFrame.intersection(window.frame)
            return !overlap.isNull && overlap.width >= reachable.width && overlap.height >= reachable.height
        }
        return WindowState(isMiniaturized: window.isMiniaturized, isVisible: window.isVisible,
                           isOnActiveSpace: window.isOnActiveSpace, isOnAnyScreen: onScreen)
    }

    /// Applies the steps to a real window and activates the app.
    @MainActor static func bringForward(_ window: NSWindow) {
        for step in steps(for: state(of: window)) {
            switch step {
            case .deminiaturize:
                window.requestFocus(.deminiaturize, because: "restore-main-window")
            case .moveToActiveSpace:
                // Borrow the flag for this one ordering so the window follows
                // the user to the current Space, then restore the original.
                let original = window.collectionBehavior
                window.collectionBehavior.insert(.moveToActiveSpace)
                window.requestFocus(.orderFront, because: "restore-main-window")
                DispatchQueue.main.async { window.collectionBehavior = original }
            case .recenterOnScreen:
                let area = (NSScreen.main ?? NSScreen.screens.first)?.visibleFrame ?? window.frame
                var frame = window.frame
                frame.size.width = min(frame.width, area.width)
                frame.size.height = min(frame.height, area.height)
                frame.origin = CGPoint(x: area.midX - frame.width / 2, y: area.midY - frame.height / 2)
                window.setFrame(frame, display: true)
            case .orderFront:
                window.requestFocus(.makeKeyAndOrderFront, because: "restore-main-window")
            }
        }
    }
}
