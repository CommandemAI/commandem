import AppKit

/// Which main window acts on a one-shot window command, and which seeds from
/// the last project.
///
/// Trigger: owner test 2026-11-28, Cmd+N opened a second window that mirrored
/// the first. Mechanism: `CommandemModel.pendingWindowCommand` is one value on
/// the one app model and every open window's observer ran it, so a screen
/// switch in window A also ran in window B; a new window also seeded its
/// project from the shared last-selection key. The command stays one bus, but
/// only the window the user is working in (the key window, else the last
/// active one) runs it.
enum WindowCommandRoute {
    /// True when this window should run a command addressed to `target`.
    /// An unknown window or an unknown target runs it, so a harness that never
    /// registers windows (and a window not yet attached) behaves as before.
    static func handles(window: AnyObject?, target: AnyObject?) -> Bool {
        guard let window, let target else { return true }
        return window === target
    }

    /// A new window opens neutral when another main window is already open;
    /// only the first window of a launch restores the last project.
    static func seedsFromLastSelection(otherOpenWindows: Int) -> Bool {
        otherOpenWindows == 0
    }
}

/// A window's weak link to its own NSWindow, set when its drag area (always in
/// the window's top bar) joins the window.
@MainActor
final class WindowHandle {
    weak var window: NSWindow?
}

extension MainWindowRegistry {
    /// Whether the window behind `handle` should run a pending window command.
    func handlesCommand(_ handle: WindowHandle) -> Bool {
        guard let window = handle.window, isRegistered(window) else { return true }
        return WindowCommandRoute.handles(window: window, target: activationWindow())
    }

    /// Other visible main windows, not counting `handle`'s own.
    func otherOpenWindows(besides handle: WindowHandle) -> Int {
        liveWindows().filter { $0 !== handle.window }.count
    }
}
