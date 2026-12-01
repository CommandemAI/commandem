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
                return present(c, at: c.convert(NSPoint(x: c.bounds.midX, y: c.bounds.midY), from: c), in: window)
            case "row":
                let names = Set(model.projects.map(\.name))
                let rows = projectRows(root, names: names)
                guard rows.indices.contains(index) else {
                    let tables = descendants(of: root).compactMap { $0 as? NSTableView }
                    let dump = tables.map { t -> String in
                        let r0 = t.numberOfRows > 0 ? t.rowView(atRow: 0, makeIfNecessary: true) : nil
                        let sub = r0.map { descendants(of: $0).prefix(6).map { "\(type(of: $0))[\($0.accessibilityLabel() ?? "-")]" } } ?? []
                        return "\(type(of: t)) rows=\(t.numberOfRows) row0=\(sub)"
                    }
                    return .fail("row \(index) of \(rows.count); tables \(dump)")
                }
                let (table, row) = rows[index]
                let r = table.rect(ofRow: row)
                return present(table, at: NSPoint(x: r.midX, y: r.midY), in: window)
            default:
                return .fail("unknown target \(target)")
            }
            return Outcome(ok: true, detail: "scheduled \(target) \(index)")
        }
        // Groups-mode regression flow (2026-11-19): real left clicks through NSWindow.sendEvent.
        YourDayHook.register("setPref") { params, _ in
            guard let k = params["key"] as? String, let v = params["value"] as? String else { return .fail("key and value required") }
            UserDefaults.standard.set(v, forKey: k)
            return Outcome(ok: true, detail: "\(k)=\(v)")
        }
        YourDayHook.register("readPref") { params, _ in
            let k = params["key"] as? String ?? ""
            return Outcome(ok: true, data: ["value": UserDefaults.standard.string(forKey: k) ?? ""])
        }
        YourDayHook.register("clickRow") { params, model in
            observeTracking()
            let index = params["index"] as? Int ?? 0
            guard let window = mainWindow, let root = window.contentView else { return .fail("no window") }
            let rows = projectRows(root, names: Set(model.projects.map(\.name)))
            guard rows.indices.contains(index) else { return .fail("row \(index) of \(rows.count)") }
            let (table, row) = rows[index]
            let r = table.rect(ofRow: row)
            let p = table.convert(NSPoint(x: r.midX, y: r.midY), to: nil)
            let hit = root.hitTest(root.convert(p, from: nil))
            sendClick(at: p, in: window)
            return Outcome(ok: true, data: ["hit": hit.map { String(describing: type(of: $0)) } ?? "nil", "rows": rows.count,
                                            "key": window.isKeyWindow, "active": NSApp.isActive])
        }
        // Clicks the sidebar's overflow (options) menu button, found as a menu-style control in the
        // sidebar column above the project table; success = a menu began tracking.
        YourDayHook.register("clickSidebarOptions") { _, model in
            observeTracking()
            guard let window = mainWindow, let root = window.contentView else { return .fail("no window") }
            let names = Set(model.projects.map(\.name))
            guard let (table, _) = projectRows(root, names: names).first else { return .fail("no sidebar table") }
            let tf = table.convert(table.bounds, to: nil)
            let cands = descendants(of: root).filter { v in
                guard v is NSPopUpButton || v is NSButton else { return false }
                let f = v.convert(v.bounds, to: nil)
                return f.maxX <= tf.maxX + 2 && f.minX >= tf.minX - 2 && f.minY >= tf.maxY - 2 && !v.isHidden
            }
            let pops = cands.compactMap { $0 as? NSPopUpButton }
            guard let target = pops.first ?? cands.first else { return .fail("no options control above the sidebar table (\(cands.count))") }
            let f = target.convert(target.bounds, to: nil)
            let p = NSPoint(x: f.midX, y: f.midY)
            let hit = root.hitTest(root.convert(p, from: nil))
            onRunLoop { sendClick(at: p, in: window) }
            return Outcome(ok: true, data: ["control": String(describing: type(of: target)),
                                            "hit": hit.map { String(describing: type(of: $0)) } ?? "nil"])
        }
        YourDayHook.register("menuTracking") { _, _ in
            Outcome(ok: true, data: ["tracking": trackedMenu != nil])
        }
        YourDayHook.register("chooseMenuItem") { params, _ in
            let title = params["title"] as? String ?? ""
            guard let menu = trackedMenu, let (owner, idx) = find(title, in: menu) else {
                let titles = trackedMenu.map { allTitles($0) } ?? []
                return .fail("no tracked menu or no enabled item '\(title)'; titles: \(titles)")
            }
            ChatTrace.note("YOUR-DAY chooseMenuItem title=\(title)")
            // Fire the item BEFORE ending tracking, as a click does: menuDidClose handlers
            // (the tab chip clears its pending move callbacks there) would otherwise run first.
            owner.performActionForItem(at: idx)
            menu.cancelTracking()
            return Outcome(ok: true, detail: title)
        }
        YourDayHook.register("showHoverCard") { _, _ in
            guard let window = mainWindow else { return .fail("no window") }
            ChatTabHoverCardController.shared.show(
                ChatTabHoverSnapshot(project: "Fixture", agentLabel: ChatAgentPrefs.label("claude"), modelLabel: "Fixture model",
                                     effortLabel: "medium", stateLabel: "idle"),
                owner: UUID(), near: NSPoint(x: window.frame.minX + 140, y: window.frame.maxY - 160))
            return Outcome(ok: true, data: ["visible": ChatTabHoverCardController.shared.debugPanel?.isVisible ?? false])
        }
        YourDayHook.register("menuState") { _, model in
            guard let root = mainWindow?.contentView else { return .fail("no window") }
            let pill = buttons(root).first { ($0.accessibilityLabel() ?? "").hasPrefix("Agent, model") }?
                .accessibilityLabel() ?? ""
            return Outcome(ok: true, data: ["toast": model.toast ?? "", "pill": pill, "showThinking": ChatAppearancePrefs.showThinking,
                                            "tabs": tabChips(root).map { $0.item.displayTitle }, "tabIds": tabChips(root).map { $0.item.id }])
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

    /// A real left click: mouse down and up posted to the application queue, so AppKit tracking loops see the matching mouse-up.
    private static func sendClick(at p: NSPoint, in window: NSWindow) {
        NSApp.requestActivation(because: "menu-test-driver")
        window.requestFocus(.makeKeyAndOrderFront, because: "menu-test-driver")
        let t = ProcessInfo.processInfo.systemUptime
        for (type, dt) in [(NSEvent.EventType.leftMouseDown, 0.0), (.leftMouseUp, 0.05)] {
            if let ev = NSEvent.mouseEvent(with: type, location: p, modifierFlags: [], timestamp: t + dt,
                                           windowNumber: window.windowNumber, context: nil,
                                           eventNumber: 0, clickCount: 1, pressure: type == .leftMouseDown ? 1 : 0) {
                NSApp.postEvent(ev, atStart: false)
            }
        }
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

    private static func descendants(of v: NSView) -> [NSView] { v.subviews.flatMap { [$0] + descendants(of: $0) } }
    private static func buttons(_ root: NSView) -> [NSButton] { descendants(of: root).compactMap { $0 as? NSButton } }
    private static func tabChips(_ root: NSView) -> [ChatTabChipView] {
        descendants(of: root).compactMap { $0 as? ChatTabChipView }
            .sorted { $0.convert($0.bounds, to: nil).minX < $1.convert($1.bounds, to: nil).minX }
    }

    /// Sidebar project rows: (table, row) pairs for rows whose subtree carries a project name as an
    /// accessibility label, top to bottom. The sidebar is a SwiftUI List (an NSTableView subclass).
    private static func projectRows(_ root: NSView, names: Set<String>) -> [(NSTableView, Int)] {
        func labels(_ e: AnyObject, depth: Int) -> Bool {
            guard depth < 12 else { return false }
            for l in [e.accessibilityLabel?(), e.accessibilityTitle?(), (e as? NSTextField)?.stringValue] {
                if let l, names.contains(where: { l == $0 || l.hasPrefix($0 + ",") || l.hasPrefix($0 + " ") }) { return true }
            }
            if let v = e as? NSView, v.subviews.contains(where: { labels($0, depth: depth + 1) }) { return true }
            return (e.accessibilityChildren?() ?? []).contains { labels($0 as AnyObject, depth: depth + 1) }
        }
        let tables = descendants(of: root).compactMap { $0 as? NSTableView }
            .sorted { $0.convert($0.bounds, to: nil).minX < $1.convert($1.bounds, to: nil).minX }
        guard let table = tables.first(where: { t in (0..<t.numberOfRows).contains { r in
            t.rowView(atRow: r, makeIfNecessary: true).map { labels($0, depth: 0) } ?? false } }) else { return [] }
        return (0..<table.numberOfRows).compactMap { r in
            guard let rv = table.rowView(atRow: r, makeIfNecessary: true), labels(rv, depth: 0) else { return nil }
            return (table, r)
        }
    }

    /// Asks the hit view for the context menu AppKit/SwiftUI would show for a real right-mouse-down
    /// there, then presents it from a run-loop timer. This bypasses SwiftUI's event delivery on
    /// purpose: a synthesized rightMouseDown sent to the window did not reach a List row's context
    /// menu (first run: no menu; roadmap Mission 746 tracks that as a known hard case). The menu
    /// content, tracking, hover-card hiding and item actions are all the real ones.
    private static func present(_ view: NSView, at point: NSPoint, in window: NSWindow) -> Outcome {
        let p = view.convert(point, to: nil)
        guard let ev = NSEvent.mouseEvent(with: .rightMouseDown, location: p, modifierFlags: [],
                                          timestamp: ProcessInfo.processInfo.systemUptime,
                                          windowNumber: window.windowNumber, context: nil,
                                          eventNumber: 0, clickCount: 1, pressure: 1) else { return .fail("no event") }
        guard let menu = view.menu(for: ev), !menu.items.isEmpty else {
            return .fail("\(type(of: view)) returned no context menu at \(NSStringFromPoint(point))")
        }
        ChatTrace.note("YOUR-DAY present context menu from \(type(of: view)) items=\(menu.items.count)")
        onRunLoop { NSMenu.popUpContextMenu(menu, with: ev, for: view) }
        return Outcome(ok: true, detail: "scheduled")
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
