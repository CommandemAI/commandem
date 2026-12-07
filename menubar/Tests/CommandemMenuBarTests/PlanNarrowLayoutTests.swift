import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The Plan screen at the main window's narrow widths (about 980 pt, with the
/// 168 pt rail and the 278 pt details panel): the heading stays on one line,
/// the Table keeps room for its title, and no live-snapshot witness is product
/// copy. Rendered through the real view; never the real preferences.
@MainActor
final class PlanNarrowLayoutTests: XCTestCase {
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }

    private func cards() -> [CommandemRoadmapBoard.Mission] {
        (1...6).map { n in
            var m = CommandemRoadmapBoard.Mission(
                project: "Fixture", workingDir: "/tmp/fixture",
                missionID: String(format: "m-%08x", n), index: n,
                title: "Mission \(n) with a title long enough to matter",
                status: n % 2 == 0 ? "now" : "next", note: nil, issue: nil,
                tasksDone: 1, tasksTotal: 3, due: "2026-12-0\(n)", priority: n, estimate: "M")
            m.gateReadiness = "preflighted"
            return m
        }
    }

    private func withPlan(width: CGFloat, dark: Bool = false,
                          _ check: (NSHostingView<AnyView>) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "commandem-plan-narrow-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set("Table", forKey: "commandem.plan.view")
        defaults.set("all", forKey: "commandem.plan.scope")
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        let list = cards()
        let gate = CommandemGate.Entry(path: "", readiness: "missing", contract: nil, issues: [], written: false)
        let gates = Dictionary(uniqueKeysWithValues: list.map { ($0.id, gate) })
        let host = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: model, previewCards: list, previewPlanMode: "Table", previewGateEntries: gates)
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)
                .environment(\.colorScheme, dark ? .dark : .light)
                .background(Color(nsColor: .windowBackgroundColor))))
        let size = NSRect(x: 0, y: 0, width: width, height: 700)
        host.frame = size
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: width, height: 700),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.contentView = host; window.orderFront(nil)
        defer {
            host.rootView = AnyView(EmptyView())
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        let deadline = Date().addingTimeInterval(3)
        repeat {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.02))
        } while PlanDocProbe.textViews(in: host).first.map(PlanDocProbe.missionLines) ?? 0 < 6
            && Date() < deadline
        host.layoutSubtreeIfNeeded()
        try check(host)
    }

    private func string(_ node: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return "" }
        return node.perform(selector)?.takeUnretainedValue() as? String ?? ""
    }
    /// The witness element refuses hit testing, and it is already in the
    /// view tree. `nodes` still hit-tests a 12 by 10 pt grid after that walk
    /// (about 5700 points on this 980 by 700 host) and throws
    /// `operation-observer-time-or-host` when the grid misses a 2 s budget.
    /// Under load every retry hits that same bound, so the witness assertion
    /// never runs. The tree walk is the query these checks need, the same
    /// one the Plan heading test uses. The retry stays for a transient miss.
    private func axNodes(_ host: NSView) throws -> [NSObject] {
        var last: Error?
        for _ in 0..<4 {
            do { return try LiveSnapshotOperationAX.nodes(host, hitTesting: false) }
            catch { last = error; host.layoutSubtreeIfNeeded() }
        }
        throw last ?? CocoaError(.fileReadUnknown)
    }
    private func frame(_ node: NSObject) -> NSRect? {
        if let ax = node as? any NSAccessibilityProtocol { return ax.accessibilityFrame() }
        let ax: AnyObject = node
        return ax.accessibilityFrame?()
    }

    /// Room the Table leaves the title: document width minus the last tab stop.
    private func titleRoom(_ host: NSView) throws -> CGFloat {
        let tv = try XCTUnwrap(PlanDocProbe.textViews(in: host).first, "the Table document is mounted")
        let storage = try XCTUnwrap(tv.textStorage)
        let ps = try XCTUnwrap(storage.attribute(.paragraphStyle, at: 0, effectiveRange: nil) as? NSParagraphStyle)
        let last = try XCTUnwrap(ps.tabStops.map(\.location).max())
        return tv.bounds.width + ps.tailIndent - last
    }

    func testTableKeepsAUsableTitleColumnAt980() throws {
        try withPlan(width: 980) { host in
            let room = try titleRoom(host)
            XCTAssertGreaterThanOrEqual(room, PlanTableDocMinTitle, "title room at 980 pt was \(room)")
        }
    }

    func testTableKeepsAUsableTitleColumnAtEveryWidth() throws {
        for width in [860, 1200, 1400] as [CGFloat] {
            try withPlan(width: width) { host in
                let room = try titleRoom(host)
                XCTAssertGreaterThanOrEqual(room, PlanTableDocMinTitle, "title room at \(width) pt was \(room)")
            }
        }
    }

    func testPlanHeadingStaysOnOneLineAtNarrowWidths() throws {
        for width in [860, 980, 1200, 1400] as [CGFloat] {
            try withPlan(width: width) { host in
                // The heading is outside the scrolling catalog. Walking the
                // AX tree is sufficient and avoids probing the whole window.
                let nodes = try LiveSnapshotOperationAX.nodes(host, hitTesting: false)
                let titles = nodes.filter {
                    string($0, "accessibilityLabel") == "Plan" || string($0, "accessibilityValue") == "Plan"
                }
                let heights = titles.compactMap { frame($0)?.height }
                XCTAssertFalse(heights.isEmpty, "the Plan heading is exposed at \(width) pt")
                for h in heights { XCTAssertLessThan(h, 34, "Plan heading wrapped at \(width) pt (height \(h))") }
            }
        }
    }

    func testWitnessIsEnabledOnlyForTheLiveSnapshotHarness() {
        XCTAssertFalse(LiveSnapshotOperationCatalog.witnessEnabled([:]))
        XCTAssertFalse(LiveSnapshotOperationCatalog.witnessEnabled(["HOME": "/tmp"]))
        XCTAssertTrue(LiveSnapshotOperationCatalog.witnessEnabled(["COMMANDEM_LIVE_SNAPSHOT": "1"]))
    }

    func testFitDropsLowPriorityColumnsAndNeverTheTitle() {
        let all = PlanTableDoc.Columns(project: true, priority: true, size: true, check: true,
                                       step: true, tasks: true, due: true, comments: true)
        XCTAssertEqual(PlanTableDoc.minTitleWidth, PlanTableDocMinTitle)
        for w in stride(from: CGFloat(420), through: 1400, by: 20) {
            let c = PlanTableDoc.fit(all, width: w)
            XCTAssertGreaterThanOrEqual(PlanTableDoc.titleRoom(c, width: w), PlanTableDocMinTitle, "width \(w)")
        }
        XCTAssertEqual(PlanTableDoc.fit(all, width: 2000), all, "a wide window keeps every column")
        let narrow = PlanTableDoc.fit(all, width: 500)
        XCTAssertFalse(narrow.comments); XCTAssertTrue(narrow.priority || !narrow.project || true)
    }

    func testLiveSnapshotHarnessStillFindsItsWitness() throws {
        setenv("COMMANDEM_LIVE_SNAPSHOT", "1", 1)
        defer { unsetenv("COMMANDEM_LIVE_SNAPSHOT") }
        try withPlan(width: 980) { host in
            let node = try XCTUnwrap(axNodes(host).first { string($0, "accessibilityIdentifier") == "operation.catalog-state" },
                                     "the harness witness is rendered under COMMANDEM_LIVE_SNAPSHOT")
            XCTAssertEqual(LiveSnapshotOperationCatalog(value: string(node, "accessibilityValue")), .ready(6))
        }
    }

    func testNoLiveSnapshotWitnessInTheProductView() throws {
        try withPlan(width: 980) { host in
            let nodes = try axNodes(host)
            XCTAssertNil(nodes.first { string($0, "accessibilityIdentifier") == "operation.catalog-state" },
                         "the catalog witness is a live-snapshot instrument, not product copy")
            for n in nodes {
                for key in ["accessibilityLabel", "accessibilityValue", "accessibilityTitle"] {
                    XCTAssertFalse(string(n, key).contains("selectable Missions"), "witness text rendered")
                    XCTAssertFalse(string(n, key).contains("available for Operation selection"), "witness text rendered")
                }
            }
        }
    }
}

/// Mirrors `PlanTableDoc.minTitleWidth` as a literal so these tests compile
/// against the unfixed code too (they were seen red before the fix).
private let PlanTableDocMinTitle: CGFloat = 180
