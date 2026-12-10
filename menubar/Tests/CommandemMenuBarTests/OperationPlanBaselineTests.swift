import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// R5 corrects only the invalid observer: Plan's scrolled contents need not be
/// published as an AX row tree. Render counters plus the REAL native mode picker
/// admit fixture delivery; only outside-scroll Operation footer is queried.
@MainActor
final class OperationPlanBaselineTests: XCTestCase {
    private enum InvalidObserver: Error { case unavailable(String) }
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -10000, y: -10000), size: frameRect.size)
        }
    }
    @MainActor private struct Fixture {
        let host: NSHostingView<AnyView>
        let window: OwnedWindow
        let model: CommandemModel
        let renderBefore: [String: Int]
        let expectedCount: Int
        func settle() {
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
            host.layoutSubtreeIfNeeded()
        }
    }
    private func counters() -> [String: Int] {
        ["RoadmapBoardView": RenderWatch.evaluationCount(for: "RoadmapBoardView"),
         "PlanTableRow": RenderWatch.evaluationCount(for: "PlanTableRow"),
         "PlanPlanningEditor": RenderWatch.evaluationCount(for: "PlanPlanningEditor")]
    }
    private func nativeViews(_ root: NSView) throws -> [NSView] {
        var pending = [root], result: [NSView] = []
        while !pending.isEmpty, result.count < 4096 {
            let view = pending.removeFirst()
            result.append(view); pending.append(contentsOf: view.subviews)
        }
        guard pending.isEmpty else { throw InvalidObserver.unavailable("native view traversal exceeded4096") }
        return result
    }
    private func actualMode(_ fixture: Fixture) throws -> String? {
        // The persisted mode value "Board" is displayed as "Kanban"; that slot
        // must show "Kanban" and the PERSISTED name is reported so callers
        // compare raw modes.
        // Missions (the default list, Mission m-8ec6871c) leads the toggle.
        let choices = ["Missions", "Table", "Board", "Timeline", "Dependencies"]
        func matchesSlot(_ label: String?, _ index: Int) -> Bool {
            index == 2 ? label == "Kanban" : label == choices[index]
        }
        let matches = try nativeViews(fixture.host).compactMap { $0 as? NSSegmentedControl }.filter { control in
            control.segmentCount == choices.count && choices.indices.allSatisfy { matchesSlot(control.label(forSegment: $0), $0) }
        }
        guard matches.count <= 1 else { throw InvalidObserver.unavailable("ambiguous native Plan mode control") }
        guard let control = matches.first, control.selectedSegment >= 0,
              control.selectedSegment < control.segmentCount else { return nil }
        return choices[control.selectedSegment]
    }
    private func string(_ node: NSObject, _ name: String) -> String {
        let selector = NSSelectorFromString(name)
        guard node.responds(to: selector) else { return "" }
        return node.perform(selector)?.takeUnretainedValue() as? String ?? ""
    }
    /// Load flake (RC dry run 2026-12-06, row 25): under load this threw
    /// operation-observer-time-or-host because the hit-test grid over the
    /// 1480 by 800 host (about 9900 points) outlasted the walk's 2 s budget.
    /// The same mechanism was convicted in PlanNarrowLayoutTests. Hit testing
    /// stays on (the footer controls are looked up through it); the budget is
    /// the codebase's load allowance, and a healthy run still returns at once.
    static let observerBudget: TimeInterval = 15
    private func nodes(_ root: NSView) throws -> [NSObject] {
        try LiveSnapshotOperationAX.nodes(root, budget: Self.observerBudget)
    }
    private func identified(_ id: String, fixture: Fixture) throws -> NSObject? {
        let matches = try nodes(fixture.host).filter { string($0, "accessibilityIdentifier") == id }
        guard matches.count <= 1 else { throw InvalidObserver.unavailable("duplicate outside-scroll identifier: \(id)") }
        return matches.first
    }
    private func enabled(_ node: NSObject) throws -> Bool {
        if let ax = node as? any NSAccessibilityProtocol { return ax.isAccessibilityEnabled() }
        guard let value = (node as AnyObject).isAccessibilityEnabled?() else {
            throw InvalidObserver.unavailable("outside-scroll control lacks enabled getter")
        }
        return value
    }
    private func wait(_ fixture: Fixture, _ predicate: () throws -> Bool) rethrows -> Bool {
        let deadline = ProcessInfo.processInfo.systemUptime + 2
        repeat {
            fixture.settle()
            if try predicate() { return true }
        } while ProcessInfo.processInfo.systemUptime < deadline
        return try predicate()
    }
    private func admitted(_ fixture: Fixture, mode: String) throws -> Bool {
        let after = counters()
        let board = (after["RoadmapBoardView"] ?? 0) - (fixture.renderBefore["RoadmapBoardView"] ?? 0)
        let rows = (after["PlanTableRow"] ?? 0) - (fixture.renderBefore["PlanTableRow"] ?? 0)
        let editor = (after["PlanPlanningEditor"] ?? 0) - (fixture.renderBefore["PlanPlanningEditor"] ?? 0)
        // No BoardCard counter exists. The actual native mode plus the real
        // inspector witness confirms installed Board state without inventing one.
        guard board > 0 else { return false }
        if fixture.expectedCount > 0 {
            // The Table is one document (slice P4): its witness is the painted
            // Mission lines, and no composed Table row may exist.
            guard editor >= 1, rows == 0 else { return false }
            if mode == "Table" {
                let painted = PlanDocProbe.textViews(in: fixture.host).first.map(PlanDocProbe.missionLines) ?? 0
                guard painted >= fixture.expectedCount else { return false }
            }
        } else if rows != 0 { return false }
        return try actualMode(fixture) == mode
    }
    private func withBoard(mode: String, count: Int = 2, _ check: (Fixture) throws -> Void) throws {
        _ = NSApplication.shared
        let suite = "commandem-operation-plan-baseline-r5-\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let ownedRoot = FileManager.default.temporaryDirectory.appendingPathComponent(suite, isDirectory: true)
        try FileManager.default.createDirectory(at: ownedRoot, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite)
            try? FileManager.default.removeItem(at: ownedRoot)
        }
        var cards: [CommandemRoadmapBoard.Mission] = []
        for (index, entry) in [("BirchFixture", "Inspect cobalt routing", "m-0000000a"),
                               ("LarchFixture", "Review amber results", "m-0000000b")].prefix(count).enumerated() {
            let root = ownedRoot.appendingPathComponent(entry.0, isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
            let wire: [String: Any] = ["project": entry.0, "working_dir": root.path,
                "id": entry.2, "index": index + 1, "title": entry.1, "status": "now",
                "depends_on": [], "dependency_issues": []]
            cards.append(try JSONDecoder().decode(CommandemRoadmapBoard.Mission.self,
                                                  from: JSONSerialization.data(withJSONObject: wire)))
        }
        let before = counters()
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: PrivateDemoMemoryPreferences()),
                                   synchronizeManifestPreferences: false, manifestMirrorSync: { _ in })
        model.commandemPath = nil
        guard model.projects.isEmpty else { throw InvalidObserver.unavailable("unexpected fixture projects") }
        let gate = CommandemGate.Entry(path: "", readiness: "missing", contract: nil, issues: [], written: false)
        let gates = Dictionary(uniqueKeysWithValues: cards.map { ($0.id, gate) })
        let host = NSHostingView(rootView: AnyView(
            RoadmapBoardView(model: model, previewCards: cards, previewPlanMode: mode, previewGateEntries: gates)
                .defaultAppStorage(defaults).environment(\.accessibilityEnabled, true)
                .environment(\.colorScheme, .light)
                .background(Color(nsColor: .windowBackgroundColor))))
        host.frame = NSRect(x: 0, y: 0, width: 1480, height: 800)
        let window = OwnedWindow(contentRect: NSRect(x: -10000, y: -10000, width: 1480, height: 800),
                                 styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: .aqua)
        window.animationBehavior = .none
        window.contentView = host; window.orderFront(nil)
        let fixture = Fixture(host: host, window: window, model: model, renderBefore: before, expectedCount: count)
        defer {
            host.rootView = AnyView(EmptyView()); fixture.settle()
            window.makeFirstResponder(nil); window.orderOut(nil); window.contentView = nil; window.close(); fixture.settle()
            XCTAssertNil(model.commandemPath); XCTAssertTrue(model.projects.isEmpty)
        }
        guard try wait(fixture, { try admitted(fixture, mode: mode) }) else {
            print("operation-r5 INVALID mode=\(mode) before=\(before) after=\(counters()) actualMode=\(String(describing: try actualMode(fixture)))")
            throw InvalidObserver.unavailable("production render/native-mode admission failed")
        }
        print("operation-r5 admitted mode=\(mode) before=\(before) after=\(counters()) actualMode=\(String(describing: try actualMode(fixture)))")
        try check(fixture)
    }
    private func inspectFooter(_ fixture: Fixture) throws {
        let preview = try identified("operation.preview", fixture: fixture)
        XCTAssertNotNil(preview, "OPERATION_PREVIEW_FOOTER_MISSING: Operation preview must be discoverable outside the scrolled Plan document")
        guard let preview else { return }
        XCTAssertFalse(try enabled(preview), "nil CLI must leave actual Preview control disabled")
        let summary = try XCTUnwrap(identified("operation.selection-summary", fixture: fixture), "Operation footer must show actual initial selection count")
        let values = ["accessibilityLabel", "accessibilityTitle", "accessibilityValue"].map { string(summary, $0) }
        XCTAssertTrue(values.contains { $0.hasPrefix("0 Missions selected") }, "OPERATION_INITIAL_SELECTION_SUMMARY: no Missions start selected")
    }
    func testTableOperationSelectionAndPreviewAreReachable() throws {
        try withBoard(mode: "Table", inspectFooter)
    }
    func testBoardOperationSelectionAndPreviewAreReachable() throws {
        try withBoard(mode: "Board", inspectFooter)
    }
    func testExistingProductionTableRowsAndInspectorMount() throws {
        try withBoard(mode: "Table") { fixture in
            XCTAssertTrue(try admitted(fixture, mode: "Table"), "existing production rows and single inspector must mount")
        }
    }
    /// The Table's per-row Operation tick was a SwiftUI control with an AX route.
    /// As a document (slice P4) selection is a ballot glyph at the start of the
    /// line plus the right-click item "Add to Operation preview"; the Mission
    /// panel keeps its own tick. So the live probe now finds the two Missions as
    /// selectable LINES of the one document.
    func testLoadedTableExposesTwoSelectableMissionLinesInOneDocument() throws {
        try withBoard(mode: "Table") { fixture in
            let views = PlanDocProbe.textViews(in: fixture.host)
            XCTAssertEqual(views.count, 1)
            XCTAssertEqual(views.first.map(PlanDocProbe.missionLines), 2)
            let summary = try XCTUnwrap(identified("operation.selection-summary", fixture: fixture))
            XCTAssertTrue(["accessibilityLabel", "accessibilityTitle", "accessibilityValue"]
                .contains { string(summary, $0).hasPrefix("0 Missions selected") })
            try capture(fixture, count: 2)
        }
    }

    func testLoadedEmptyAndSingleMissionHaveExplicitCatalogWitness() throws {
        // This method observes the live-snapshot instrument explicitly; the
        // ordinary product-view tests keep the marker absent.
        let priorHarnessMarker = ProcessInfo.processInfo.environment["COMMANDEM_LIVE_SNAPSHOT"]
        defer {
            if let priorHarnessMarker { XCTAssertEqual(setenv("COMMANDEM_LIVE_SNAPSHOT", priorHarnessMarker, 1), 0) }
            else { XCTAssertEqual(unsetenv("COMMANDEM_LIVE_SNAPSHOT"), 0) }
        }
        XCTAssertEqual(setenv("COMMANDEM_LIVE_SNAPSHOT", "1", 1), 0)
        for count in [0, 1] {
            try withBoard(mode: "Table", count: count) { fixture in
                let witness = try XCTUnwrap(identified("operation.catalog-state", fixture: fixture))
                XCTAssertEqual(string(witness, "accessibilityValue"), "ready:\(count)")
                if count == 0 {
                    XCTAssertNil(try identified("operation.preview", fixture: fixture),
                        "An empty Plan has no preview footer; cleanup must use the catalog witness instead")
                }
                XCTAssertEqual(string(witness, "accessibilityLabel"), LiveSnapshotOperationCatalog.ready(count).label)
                // Selectable Missions are lines of the one Table document (slice P4),
                // no longer per-row AX controls.
                let painted = PlanDocProbe.textViews(in: fixture.host).first.map(PlanDocProbe.missionLines) ?? 0
                XCTAssertEqual(painted, count)
                try capture(fixture, count: count)
            }
        }
    }

    private func capture(_ fixture: Fixture, count: Int) throws {
        guard let path = ProcessInfo.processInfo.environment["COMMANDEM_OPERATION_CATALOG_CAPTURES"] else { return }
        fixture.settle()
        let rep = try XCTUnwrap(fixture.host.bitmapImageRepForCachingDisplay(in: fixture.host.bounds))
        cacheDisplayCorrectly(fixture.host, in: fixture.host.bounds, to: rep, window: fixture.window)
        let png = try XCTUnwrap(rep.representation(using: .png, properties: [:]))
        XCTAssertGreaterThan(png.count, 4000)
        try png.write(to: URL(fileURLWithPath: path).appendingPathComponent("catalog-\(count).png"), options: .atomic)
    }

    func testTwoRealCheckboxesRemainAmbiguous() {
        let a = NSButton(checkboxWithTitle: "Synthetic A", target: nil, action: nil)
        let b = NSButton(checkboxWithTitle: "Synthetic B", target: nil, action: nil)
        XCTAssertThrowsError(try LiveSnapshotOperationAX.uniqueControl([a, b]))
    }

}
