import AppKit

/// Hover cards are click-through informational panels. They must never share a
/// window level with, or be ordered over, a menu being tracked.
///
/// Level choice: `.floating` (3) still draws above the normal main window
/// (level 0) so a card shows over the app, but sits far below `.popUpMenu`
/// (101), the level AppKit gives menu windows. `.statusBar` (25) would also
/// work; `.floating` is the smallest step that clears the main window.
@MainActor
enum HoverCardPolicy {
    static let level: NSWindow.Level = .floating

    /// True while any menu tracks, and until the mouse moves after it ends:
    /// a card re-shown under a just-closed menu (or a churning hover) would
    /// cover or dismiss the menu the owner is choosing from.
    static var suppressed = false
    static var trackingDepth = 0
    private static var moveMonitor: Any?

    static func menuBegan() {
        trackingDepth += 1
        suppressed = true
        if let m = moveMonitor { NSEvent.removeMonitor(m); moveMonitor = nil }
        hideAll()
    }

    static func menuEnded() {
        trackingDepth = max(0, trackingDepth - 1)
        guard trackingDepth == 0, moveMonitor == nil else { return }
        moveMonitor = NSEvent.addLocalMonitorForEvents(matching: [.mouseMoved]) { event in
            MainActor.assumeIsolated { clearSuppression() }
            return event
        }
    }

    static func clearSuppression() {
        suppressed = false
        trackingDepth = 0
        if let m = moveMonitor { NSEvent.removeMonitor(m); moveMonitor = nil }
    }

    /// Dismisses every hover card now, without fade.
    static func hideAll() {
        SidebarHoverCardController.shared.hideAllNow()
        ChatTabHoverCardController.shared.hideAll()
    }
}

/// Field instrument for "menu tracking ran but nothing was drawn": logs the
/// window picture at begin and 250 ms later, and hides hover cards at begin.
/// Metadata only (no titles beyond the menu's own, no content).
@MainActor
enum MenuTrackingObserver {
    private static var tokens: [NSObjectProtocol] = []

    /// Idempotent. Hiding the cards is behavior and is also covered by tests
    /// that call `install(logging: false)`.
    static func install(logging: Bool = true) {
        guard tokens.isEmpty else { return }
        let nc = NotificationCenter.default
        tokens.append(nc.addObserver(forName: NSMenu.didBeginTrackingNotification, object: nil, queue: .main) { note in
            MainActor.assumeIsolated {
                HoverCardPolicy.menuBegan()
                guard logging else { return }
                let menu = note.object as? NSMenu
                ChatTrace.note("MENU-TRACK begin title=\"\(menu?.title ?? "")\" items=\(menu?.items.count ?? 0) \(dump())")
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.25) {
                    MainActor.assumeIsolated { ChatTrace.note("MENU-TRACK +250ms \(dump())") }
                }
            }
        })
        tokens.append(nc.addObserver(forName: NSMenu.didEndTrackingNotification, object: nil, queue: .main) { note in
            MainActor.assumeIsolated {
                HoverCardPolicy.menuEnded()
                guard logging else { return }
                let menu = note.object as? NSMenu
                ChatTrace.note("MENU-TRACK end title=\"\(menu?.title ?? "")\" items=\(menu?.items.count ?? 0) \(dump())")
            }
        })
    }

    private static func fmt(_ w: NSWindow) -> String {
        let vis = w.occlusionState.contains(.visible)
        return "\(String(describing: type(of: w)))(num=\(w.windowNumber) frame=\(NSStringFromRect(w.frame)) "
            + "screen=\(w.screen.map { NSStringFromRect($0.frame) } ?? "none") lvl=\(w.level.rawValue) "
            + "visible=\(w.isVisible) occ=\(vis) a=\(String(format: "%.2f", w.alphaValue)))"
    }

    private static func dump() -> String {
        let menus = NSApp.windows.filter { String(describing: type(of: $0)).contains("Menu") }.map(fmt)
        var cards: [String] = []
        if let p = SidebarHoverCardController.shared.debugPanel { cards.append("sidebar" + fmt(p)) }
        if let p = ChatTabHoverCardController.shared.debugPanel { cards.append("tab" + fmt(p)) }
        return "menuWindows=[\(menus.joined(separator: ","))] cards=[\(cards.joined(separator: ","))]"
    }
}
