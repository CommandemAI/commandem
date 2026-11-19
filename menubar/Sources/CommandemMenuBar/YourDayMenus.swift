#if DEBUG
import AppKit
import Foundation

/// Flow F1 (menus) actions for the `make your-day` hook (YourDayHook.swift).
/// Registered by `YourDayHook.registerBuiltins()` through `YourDayMenus.register()`.
/// Inert unless the hook is enabled (the hook only starts then).
///
///   openMenu {target: pill | row | tab, index}   open the real menu
///   chooseMenuItem {title}                       pick an item of the tracked menu
///   showHoverCard                                show a tab hover card first
///   menuState                                    toast, pill label, tab order
///
/// Opening a menu enters AppKit's modal tracking loop, so `openMenu` schedules
/// the open and returns at once; the suite asserts on the MENU-TRACK lines in
/// chat_events.log. Rows and tabs get a synthesized right-mouse-down sent to
/// the window (the production hit-test path); the pill is clicked.
@MainActor
enum YourDayMenus {
    private static weak var trackedMenu: NSMenu?
    private static var observing = false

    static func register() {
        YourDayHook.register("openMenu") { params, model in
            observeTracking()
            let target = params["target"] as? String ?? ""
            let index = params["index"] as? Int ?? 0
            guard let window = mainWindow, let root = window.contentView else { return .fail("no window") }
            switch target {
            case "pill":
                guard let pill = buttons(root).first(where: { ($0.accessibilityLabel() ?? "").hasPrefix("Agent, model") })
                else { return .fail("agent pill not found") }
                onRunLoop { pill.performClick(nil) }
            case "tab":
                let chips = tabChips(root)
                guard chips.indices.contains(index) else { return .fail("tab \(index) of \(chips.count)") }
                let c = chips[index]
                let p = c.convert(NSPoint(x: c.bounds.midX, y: c.bounds.midY), to: nil)
                onRunLoop { rightClick(window, at: p) }
            case "row":
                let names = Set(model.projects.map(\.name))
                let rows = rowElements(root, names: names)
                guard rows.indices.contains(index) else { return .fail("row \(index) of \(rows.count)") }
                let f = rows[index].accessibilityFrame()
                let p = window.convertPoint(fromScreen: NSPoint(x: f.midX, y: f.midY))
                onRunLoop { rightClick(window, at: p) }
            default:
                return .fail("unknown target \(target)")
            }
            return Outcome(ok: true, detail: "scheduled \(target) \(index)")
        }
        YourDayHook.register("chooseMenuItem") { params, _ in
            let title = params["title"] as? String ?? ""
            guard let menu = trackedMenu, let (owner, idx) = find(title, in: menu) else {
                let titles = trackedMenu.map { allTitles($0) } ?? []
                return .fail("no tracked menu or no enabled item '\(title)'; titles: \(titles)")
            }
            ChatTrace.note("YOUR-DAY chooseMenuItem title=\(title)")
            menu.cancelTracking()
            // Tracking unwinds on the next turn; the item then fires as a click would.
            DispatchQueue.main.async { owner.performActionForItem(at: idx) }
            return Outcome(ok: true, detail: title)
        }
        YourDayHook.register("showHoverCard") { _, _ in
            guard let window = mainWindow else { return .fail("no window") }
            ChatTabHoverCardController.shared.show(
                ChatTabHoverSnapshot(project: "Fixture", agentLabel: "Claude", modelLabel: "Fixture model",
                                     effortLabel: "medium", stateLabel: "idle"),
                owner: UUID(), near: NSPoint(x: window.frame.minX + 140, y: window.frame.maxY - 160))
            return Outcome(ok: true, data: ["visible": ChatTabHoverCardController.shared.debugPanel?.isVisible ?? false])
        }
        YourDayHook.register("menuState") { _, model in
            guard let root = mainWindow?.contentView else { return .fail("no window") }
            let pill = buttons(root).first { ($0.accessibilityLabel() ?? "").hasPrefix("Agent, model") }?
                .accessibilityLabel() ?? ""
            return Outcome(ok: true, data: ["toast": model.toast ?? "", "pill": pill, "showThinking": ChatAppearancePrefs.showThinking,
                                            "tabs": tabChips(root).map { $0.item.displayTitle }])
        }
    }

    /// Runs `body` from a run-loop timer (common modes), NOT a dispatch block: a
    /// menu's modal tracking loop inside a main-queue block starves the main
    /// queue, so the +250ms MENU-TRACK breadcrumb and the hook's own tasks would
    /// never run (found by the first F1 run: menu tracking began, main wedged).
    private static func onRunLoop(_ body: @escaping () -> Void) {
        let t = Timer(timeInterval: 0.05, repeats: false) { _ in MainActor.assumeIsolated { body() } }
        RunLoop.main.add(t, forMode: .common)
    }

    private static func observeTracking() {
        guard !observing else { return }
        observing = true
        NotificationCenter.default.addObserver(forName: NSMenu.didBeginTrackingNotification, object: nil, queue: .main) { note in
            MainActor.assumeIsolated { trackedMenu = note.object as? NSMenu }
        }
    }

    private typealias Outcome = YourDayHook.Outcome

    private static var mainWindow: NSWindow? {
        NSApp.windows.first { $0.isVisible && $0.contentView != nil && !($0 is NSPanel) && $0.canBecomeMain }
    }

    private static func rightClick(_ window: NSWindow, at p: NSPoint) {
        guard let ev = NSEvent.mouseEvent(with: .rightMouseDown, location: p, modifierFlags: [],
                                          timestamp: ProcessInfo.processInfo.systemUptime,
                                          windowNumber: window.windowNumber, context: nil,
                                          eventNumber: 0, clickCount: 1, pressure: 1) else { return }
        window.sendEvent(ev)
    }

    private static func descendants(of v: NSView) -> [NSView] { v.subviews.flatMap { [$0] + descendants(of: $0) } }
    private static func buttons(_ root: NSView) -> [NSButton] { descendants(of: root).compactMap { $0 as? NSButton } }
    private static func tabChips(_ root: NSView) -> [ChatTabChipView] {
        descendants(of: root).compactMap { $0 as? ChatTabChipView }
            .sorted { $0.convert($0.bounds, to: nil).minX < $1.convert($1.bounds, to: nil).minX }
    }

    /// Sidebar project rows through the in-process accessibility tree (no TCC
    /// grant): each row is a button labeled with the project name.
    private static func rowElements(_ root: NSView, names: Set<String>) -> [AnyObject] {
        var out: [AnyObject] = []
        func walk(_ e: AnyObject, depth: Int) {
            guard depth < 40 else { return }
            if let label = e.accessibilityLabel?(), names.contains(label), e.accessibilityRole?() == .button {
                out.append(e)
            }
            for c in e.accessibilityChildren?() ?? [] { walk(c as AnyObject, depth: depth + 1) }
        }
        walk(root, depth: 0)
        return out.sorted { $0.accessibilityFrame().maxY > $1.accessibilityFrame().maxY }
    }

    private static func allTitles(_ menu: NSMenu) -> [String] {
        menu.items.flatMap { [$0.title] + ($0.submenu.map(allTitles) ?? []) }.filter { !$0.isEmpty }
    }

    private static func find(_ title: String, in menu: NSMenu) -> (NSMenu, Int)? {
        for (i, item) in menu.items.enumerated() {
            if item.title == title, item.isEnabled { return (menu, i) }
            if let sub = item.submenu, let hit = find(title, in: sub) { return hit }
        }
        return nil
    }
}
#endif
