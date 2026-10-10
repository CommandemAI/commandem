import AppKit

/// Cmd+F, routed by what the primary pane is showing (owner report,
/// 2026-10-10: "the command+f shortcut isn't working").
///
/// Why a local key monitor, not a view `.keyboardShortcut`: the previous
/// binding was a hidden zero-size Button inside the chat header, and it
/// never fired in the running app. The likely cause is SwiftUI's default
/// Edit > Find menu item, which also claims Cmd+F and, with the composer's
/// NSTextView as first responder, swallowed the key while showing nothing
/// (that text view has no find bar). The menu itself could not be
/// inspected from the agent's process (no Accessibility grant), so this is
/// the most plausible mechanism, not a confirmed one. A local monitor sees
/// the keyDown before any key-equivalent or menu dispatch, which removes
/// the race regardless of who else claims the chord. The Ctrl+Tab project
/// switcher uses the same seam.
///
/// It swallows Cmd+F ONLY when it has somewhere to send it; everything else
/// (the Files editor's own find, a selected file tab, sheets, other
/// windows) passes through untouched.
@MainActor
final class FindShortcutController {
    static let shared = FindShortcutController()
    private var monitor: Any?
    private init() {}

    enum Route: Equatable {
        /// Open the find bar of the chat in this namespace.
        case chat(namespace: String)
        /// Focus the primary Roadmap tab's mission search.
        case roadmap
        /// Not ours: let the key continue to its normal handler.
        case passThrough
    }

    /// Pure routing decision, testable without a window or an event.
    static func route(primaryTab: ProjectDetailView.Tab, project: String,
                      tabs: ChatTabState) -> Route {
        switch primaryTab {
        case .chat:
            // A selected FILE tab has its own editor; leave Cmd+F to it.
            guard tabs.fileTab(tabs.selected) == nil else { return .passThrough }
            let pane = ChatRegistry.storageKey(for: project, secondary: false)
            return .chat(namespace: ChatTabStore.resolvedNamespace(
                forLocalID: tabs.selected, inPane: pane))
        case .roadmap:
            return .roadmap
        default:
            return .passThrough
        }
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
        monitor = NSEvent.addLocalMonitorForEvents(matching: .keyDown) { event in
            MainActor.assumeIsolated { FindShortcutController.shared.handle(event) }
        }
    }

    private func handle(_ event: NSEvent) -> NSEvent? {
        guard Self.isCommandF(event),
              let key = NSApp.keyWindow,
              MainWindowRegistry.shared.liveWindows().contains(where: { $0 === key }),
              key.attachedSheet == nil,
              let project = ProjectMRU.shared.snapshot().first else { return event }
        let registry = ChatRegistry.shared
        let primary = registry.viewState(for: project)
        let pane = ChatRegistry.storageKey(for: project, secondary: false)
        switch Self.route(primaryTab: primary.tab, project: project,
                          tabs: ChatTabStore.state(for: pane)) {
        case .chat(let namespace):
            registry.viewState(project: project, key: namespace).findRequest &+= 1
            return nil
        case .roadmap:
            primary.roadmapFindRequest &+= 1
            return nil
        case .passThrough:
            return event
        }
    }
}
