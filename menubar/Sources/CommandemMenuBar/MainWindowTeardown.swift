import AppKit

// Last-window teardown decision for the main window's onDisappear.
//
// Incident m-1c612ea2 (2026-11-25 19:31Z): a click in Needs you made the main
// window's view disappear for a moment; one main-queue tick later no window
// was visible, so every live chat was stopped mid-turn. A view disappearing is
// not a window closing. The decision is therefore taken after a grace period,
// and only when no main window is registered at all (NSWindow's
// willClose removes a really closed window from the registry; a hidden,
// miniaturized or replaced-then-reopened window is still there or is back).
@MainActor
enum MainWindowTeardown {
    /// Time a disappearing main view waits before the last-window check.
    static let grace: TimeInterval = 2.0

    static func shouldTearDown(registry: MainWindowRegistry) -> Bool {
        !registry.trayMinimized
            && registry.liveWindows().isEmpty
            && !registry.hasRegisteredWindows
    }

    /// `schedule` is injectable so tests run without waiting.
    static func windowViewDisappeared(
        registry: MainWindowRegistry = .shared,
        grace: TimeInterval = MainWindowTeardown.grace,
        schedule: (TimeInterval, @escaping @MainActor () -> Void) -> Void = { delay, work in
            DispatchQueue.main.asyncAfter(deadline: .now() + delay) {
                MainActor.assumeIsolated { work() }
            }
        },
        stop: @escaping @MainActor () -> Void
    ) {
        schedule(grace) {
            if shouldTearDown(registry: registry) { stop() }
        }
    }
}
