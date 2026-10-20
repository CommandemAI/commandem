import AppKit

/// Option+Tab / Option+Shift+Tab: previous/next chat tab in the selected
/// project's primary pane (owner request, 2026-10-10). Converted to a raw
/// `NSEvent` local monitor 2026-10-13 after the owner reported that pressing
/// Option+Tab CREATED A NEW chat tab instead of cycling -- as if Cmd+T's
/// "New Chat Tab" had fired.
///
/// ROOT CAUSE, verified live (not by reasoning alone) against two
/// independent, standalone harnesses reproducing the exact shipped
/// `CommandGroup(replacing: .newItem)` structure (CommandemApp.swift):
///
/// 1. The SwiftUI-generated `NSMenuItem`s for "New Chat Tab" (keyEquivalent
///    "t", mask=Command) and "Next/Previous Chat Tab" (keyEquivalent Tab
///    [U+0009], mask=Option/Option+Shift) are DISTINCT and do not collide --
///    confirmed by dumping the live `NSApp.mainMenu` built from that exact
///    CommandGroup. So this was never a key-equivalent string collision
///    between the two buttons.
/// 2. When that menu match does not intercept the keyDown (the same
///    unreliability this app has already hit four times for a CommandGroup
///    `.keyboardShortcut` with a non-trivial modifier/key combination --
///    DesktopGestures, FindShortcut, ProjectSwitcher, QuickOpenSheet all
///    converted to this exact monitor pattern for that reason; see
///    FindShortcutController's doc comment: "A local monitor sees the keyDown
///    before any key-equivalent or menu dispatch"), the key falls through to
///    the chat composer's NSTextView. There, AppKit's OWN standard key
///    binding table resolves Option+Tab (and Option+Shift+Tab) to
///    `insertTabIgnoringFieldEditor:` -- a TEXT-EDITING command -- verified
///    by driving a real NSEvent through `NSApp.sendEvent` against the actual
///    composer text view and reading back which selector AppKit invoked.
///    The comment that shipped with the original binding ("Option+Tab has no
///    such claim") was therefore wrong: AppKit DOES have a standing claim on
///    Option+Tab inside any text view, and depending on exactly which
///    responder ends up with it, the net effect an owner sees can look like
///    "nothing cycled" or an odd composer edit -- never a reliable cycle.
///
/// The fix matches the other four: install a local monitor that sees the
/// keyDown BEFORE any key-equivalent or menu dispatch, so neither the
/// unreliable CommandGroup match nor the composer's competing AppKit binding
/// ever gets a chance to run.
///
/// SCOPE DECISION (documented per the owner's request -- this changes
/// Option+Tab's reach, not just its wiring): Option+Tab/Option+Shift+Tab
/// become GLOBAL, always-captured chat-tab-cycle shortcuts in this app's own
/// windows, mirroring the existing `ProjectSwitcherController` precedent for
/// Ctrl+Tab (which ALSO unconditionally swallows its bound key regardless of
/// whether there is anything to cycle -- see its `handle(_:)`). This
/// supersedes AppKit's obscure `insertTabIgnoringFieldEditor:` binding
/// everywhere in this app: nothing in Commandem's own UI exposes or
/// documents that binding, so nothing relies on it, and claiming Option+Tab
/// app-wide is the same trade the project already made for Cmd+F and
/// Ctrl+Tab. Pressing Option+Tab with nothing to cycle (no project selected,
/// or the pane has only one tab) is a silent no-op via `cycleChatTab`'s own
/// existing guards -- swallowed, never falling through to insert a tab
/// character -- exactly like Ctrl+Tab with an empty MRU list. A modal sheet
/// (Settings, Add Project, the shortcuts editor...) may want its own Tab
/// handling, so the monitor defers to it rather than swallowing underneath.
@MainActor
final class ChatTabCycleController {
    static let shared = ChatTabCycleController()
    private weak var model: CommandemModel?
    private var monitor: Any?
    private init() {}

    /// Install the monitor once (idempotent). Skipped under the snapshot
    /// harness, which must never grab keys during an off-screen render.
    func start(model: CommandemModel) {
        self.model = model
        guard monitor == nil else { return }
        guard ProcessInfo.processInfo.commandemEnv("SNAPSHOT") == nil else { return }
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            MainActor.assumeIsolated { ChatTabCycleController.shared.handle(event) }
        }
    }

    /// The monitor's own entry point: resolves the actual key window itself.
    func handle(_ event: NSEvent) -> NSEvent? {
        guard let window = NSApp.keyWindow else { return event }
        return handle(event, in: window)
    }

    /// Returns nil to SWALLOW the event, or the event to pass it through.
    /// Takes the window explicitly so it is directly testable without
    /// installing the monitor or needing a real OS-level key window (mirrors
    /// FindShortcutController's split between the monitor's closure and this
    /// `handle(_:in:)`; CloseTabShortcutTests/FindShortcutTests already rely
    /// on exactly this pattern to drive a real NSEvent through an off-screen
    /// mounted window).
    func handle(_ event: NSEvent, in window: NSWindow) -> NSEvent? {
        guard let direction = Self.direction(for: event) else { return event }
        // A modal sheet may host its own text editing; defer to it rather
        // than swallowing Option+Tab app-wide underneath it.
        guard window.attachedSheet == nil else { return event }
        model?.pendingWindowCommand = direction > 0 ? "chatTab:next" : "chatTab:prev"
        return nil
    }

    /// +1 for Option+Tab (next), -1 for Option+Shift+Tab (previous), nil for
    /// anything else. Pure, so the matching logic is unit-testable without
    /// AppKit's event-monitor machinery or a live window.
    static func direction(for event: NSEvent) -> Int? {
        guard event.type == .keyDown,
              event.keyCode == 48,
              event.charactersIgnoringModifiers == "\t"
                || (event.modifierFlags.contains(.shift)
                    && event.charactersIgnoringModifiers == "\u{19}") else { return nil }
        switch event.modifierFlags.intersection(.deviceIndependentFlagsMask) {
        case [.option]: return 1
        case [.option, .shift]: return -1
        default: return nil
        }
    }
}
