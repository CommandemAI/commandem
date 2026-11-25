import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Incident 2026-11-25 (app hang), fix 6: every sidebar row's `.contextMenu`
// builder ran on each sidebar update (~3,200 "Hand off to" Buttons per pass
// with 57 projects). These tests count construction with ~60 fixture projects
// and no menu open. The control host uses the OLD shape (SwiftUI
// `.contextMenu`) so the instrument is shown able to see eager builds.
@MainActor
final class SidebarRowMenuLazinessTests: XCTestCase {
    private let names = (0..<60).map { String(format: "proj-%02d", $0) }

    private func input(_ name: String, selected: Bool = false) -> SidebarRowMenu.Input {
        SidebarRowMenu.Input(
            name: name, lanes: nil, agentLabel: "Claude", pathemInstalled: false,
            secondPaneShowsThisProject: false, handoffNames: names, isSelected: selected,
            savedViews: [], defaultSavedView: nil, defaultTab: nil, groups: ["Alpha", "Beta"],
            currentGroup: "Alpha", workspaces: [], isPinned: false, isHidden: false,
            perform: { _ in })
    }

    final class Driver: ObservableObject { @Published var tick = 0 }

    /// Old shape: SwiftUI contextMenu whose builder constructs the same
    /// hand-off Buttons the old rowMenu did.
    struct OldSidebar: View {
        @ObservedObject var driver: Driver
        let names: [String]
        let count: (Int) -> Void
        var body: some View {
            VStack(spacing: 0) {
                Text("t\(driver.tick)")
                ForEach(names, id: \.self) { n in
                    Text(n).contextMenu {
                        let others = names.filter { $0 != n }.sorted()
                        let _ = count(others.count)
                        Menu("Hand off to") { ForEach(others, id: \.self) { t in Button(t) {} } }
                    }
                }
            }
        }
    }

    struct NewSidebar: View {
        @ObservedObject var driver: Driver
        let names: [String]
        let make: (String) -> [DeferredMenu.Item]
        var body: some View {
            VStack(spacing: 0) {
                Text("t\(driver.tick)")
                ForEach(names, id: \.self) { n in
                    Text(n).deferredContextMenu { make(n) }
                }
            }
        }
    }

    private func mount<V: View>(_ v: V, ticks driver: Driver, times: Int) -> NSHostingView<V> {
        let host = NSHostingView(rootView: v)
        host.frame = NSRect(x: 0, y: 0, width: 300, height: 1500)
        let w = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        w.contentView = host
        for _ in 0...times {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            if let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds) {
                host.cacheDisplay(in: host.bounds, to: rep)
            }
            driver.tick += 1
        }
        withExtendedLifetime(w) {}
        return host
    }

    func testClosedSidebarBuildsNoMenuItemsAcrossUpdates() throws {
        // Control: the old shape builds eagerly (instrument can see it).
        var oldItems = 0
        let od = Driver()
        _ = mount(OldSidebar(driver: od, names: names, count: { oldItems += $0 }), ticks: od, times: 4)
        guard oldItems > 0 else { throw XCTSkip("off-screen host did not evaluate contextMenu builders; probe blind") }
        print("SidebarRowMenu laziness: OLD shape hand-off targets built over 5 passes = \(oldItems)")

        SidebarRowMenu.buildCount = 0
        SidebarRowMenu.itemCount = 0
        let nd = Driver()
        let host = mount(NewSidebar(driver: nd, names: names, make: { SidebarRowMenu.build(self.input($0)) }),
                         ticks: nd, times: 4)
        XCTAssertEqual(SidebarRowMenu.buildCount, 0, "no row menu may be built while closed")
        XCTAssertEqual(SidebarRowMenu.itemCount, 0)
        print("SidebarRowMenu laziness: NEW shape items built over 5 passes = \(SidebarRowMenu.itemCount)")
        XCTAssertGreaterThan(oldItems, 3000, "control should show thousands of eager builds")

        // Opening one row's menu builds exactly that row's items.
        func find(_ v: NSView) -> [RowContextMenuView] {
            (v as? RowContextMenuView).map { [$0] } ?? v.subviews.flatMap(find)
        }
        let views = find(host)
        XCTAssertEqual(views.count, 60)
        let menu = views[3].menu(for: NSEvent())
        XCTAssertEqual(SidebarRowMenu.buildCount, 1)
        XCTAssertNotNil(menu)
        XCTAssertGreaterThan(SidebarRowMenu.itemCount, 59)
    }

    // The ordered titles the pre-change rowMenu produced for this fixture.
    func testOpenedMenuHasTheSameItemsInTheSameOrder() {
        let items = SidebarRowMenu.build(input("proj-07"))
        let top = items.map { $0.isSeparator ? "-" : $0.title }
        XCTAssertEqual(top, [
            "Dispatch cloud session…", "-", "Open in second pane", "-",
            "Open in Claude", "Open in VS Code", "Open Terminal", "-",
            "Edit files side-by-side", "Hand off to", "-", "Dismiss", "Snooze", "-",
            "Saved Views", "Default view", "Group", "Workspaces", "Tags…", "-",
            "Pin to top", "Hide from list", "-",
            "Rename…", "Change icon…", "Properties…", "Remove from commandem…",
        ])
        let hand = items.first { $0.title == "Hand off to" }?.submenu?.map(\.title)
        XCTAssertEqual(hand, names.filter { $0 != "proj-07" })
        XCTAssertEqual(items.first { $0.title == "Snooze" }?.submenu?.map(\.title), ["1h", "4h", "24h", "3d"])
        XCTAssertEqual(items.first { $0.title == "Group" }?.submenu?.map { $0.isSeparator ? "-" : $0.title },
                       ["Alpha", "Beta", "-", "New group…", "Manage groups…", "Remove from Alpha"])
        XCTAssertEqual(items.first { $0.title == "Group" }?.submenu?.first?.checked, true)
        XCTAssertEqual(items.first { $0.title == "Default view" }?.submenu?.map { $0.isSeparator ? "-" : $0.title },
                       ["Last used", "-"] + ProjectDetailView.Tab.allCases.map(\.displayName))
    }

    func testSelectedRowAddsSaveViewItemsAndLanesLeadTheMenu() {
        var i = input("proj-01", selected: true)
        i.lanes = [("proj-01-codex (uncommitted)", "proj-01-codex")]
        let items = SidebarRowMenu.build(i)
        XCTAssertEqual(items.first?.title, "Workbenches")
        XCTAssertEqual(items.first?.submenu?.map(\.title), ["proj-01-codex (uncommitted)"])
        let saved = items.first { $0.title == "Saved Views" }?.submenu?.map { $0.isSeparator ? "-" : $0.title }
        XCTAssertEqual(saved, ["Save current view…", "Manage Saved Views…", "-", "No Saved Views for this project"])
        i.lanes = []
        XCTAssertEqual(SidebarRowMenu.build(i).first?.submenu?.map(\.title), ["Loading…"])
    }

    func testDestructiveVerbsAreMarkedAndRedInTheNativeMenu() {
        var i = input("proj-01")
        i.savedViews = [ProjectSavedView(name: "V", primary: SavedProjectPane(project: "proj-01", tab: "chat", chat: nil), secondary: nil,
                                         secondaryFile: nil, vertical: false, fraction: 0.5, followsSelection: false)]
        let items = SidebarRowMenu.build(i)
        XCTAssertEqual(items.last?.title, "Remove from commandem…")
        XCTAssertEqual(items.last?.isDestructive, true)
        let del = items.first { $0.title == "Saved Views" }?.submenu?.first { $0.title == "V" }?.submenu?.last
        XCTAssertEqual(del?.title, "Delete")
        XCTAssertEqual(del?.isDestructive, true)
        let rm = items.first { $0.title == "Group" }?.submenu?.last
        XCTAssertEqual(rm?.isDestructive, true)
        XCTAssertEqual(items.filter(\.isDestructive).count, 1)
        let menu = DeferredMenu.Coordinator(items: { items }, contextItems: nil).makePrimaryMenu()
        let native = menu.items.last
        XCTAssertEqual(native?.attributedTitle?.attribute(.foregroundColor, at: 0, effectiveRange: nil) as? NSColor,
                       NSColor.systemRed)
    }

    func testOnlySecondaryClicksHitTheOverlay() {
        let v = RowContextMenuView()
        v.frame = NSRect(x: 0, y: 0, width: 100, height: 20)
        let host = NSView(frame: v.frame); host.addSubview(v)
        let saved = RowContextMenuView.eventProvider
        defer { RowContextMenuView.eventProvider = saved }
        func ev(_ t: NSEvent.EventType, _ f: NSEvent.ModifierFlags = []) -> NSEvent? {
            NSEvent.mouseEvent(with: t, location: .zero, modifierFlags: f, timestamp: 0,
                               windowNumber: 0, context: nil, eventNumber: 0, clickCount: 1, pressure: 1)
        }
        let p = NSPoint(x: 10, y: 10)
        RowContextMenuView.eventProvider = { ev(.leftMouseDown) }
        XCTAssertNil(v.hitTest(p))
        RowContextMenuView.eventProvider = { ev(.mouseMoved) }
        XCTAssertNil(v.hitTest(p))
        RowContextMenuView.eventProvider = { ev(.rightMouseDown) }
        XCTAssertTrue(v.hitTest(p) === v)
        RowContextMenuView.eventProvider = { ev(.leftMouseDown, .control) }
        XCTAssertTrue(v.hitTest(p) === v)
    }
}
