import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Offscreen instrument for the Plan-pane mount (Mission m-aa38f554). It hosts the Plan board in
/// an NSHostingView that is NEVER put in a window (no activation, no focus) on the 1,522-Mission
/// fixture, lays it out once, and reports how many times each suspect ran. COUNTS are the result;
/// ContinuousClock wall time is secondary. The host is not in a window, so this proves what the
/// view graph evaluates, not what a window composites.
@MainActor
final class PlanMountCountsTests: XCTestCase {
    private typealias Board = CommandemRoadmapBoard

    struct Result {
        var counts: [String: (n: Int, total: Double)]
        var wall: Double
        var mounted: Bool
        /// Secondary wall times (ContinuousClock), after the first layout pass: full TextKit layout of
        /// the document, then an offscreen bitmap draw of the host (still no window).
        var textLayout: Double = 0
        var draw: Double = 0
        var textLength = 0
    }

    private func mount(mode: String, missionsView: Bool = false, cards: [Board.Mission], width: CGFloat = 1160, height: CGFloat = 620,
                       settle: TimeInterval = 0.6) throws -> Result {
        let suite = "commandem-plan-mount-counts-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defaults.set(mode, forKey: "commandem.plan.view")
        defaults.set("all", forKey: "commandem.plan.scope")
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in XCTFail("INSTRUMENT_INVALID: manifest write") })
        var refreshes = 0
        let refused = Board.RefreshFixture(makePorts: {
            refreshes += 1
            return Board.RefreshPorts(board: { _ in nil }, plan: { _ in nil },
                                      tasks: { _, _ in [:] }, counts: { _, _ in nil })
        }, run: { _ in refreshes += 1 }, initialMode: mode, initialScope: "all")
        HarnessPhase.forced = true
        HarnessRunLoopSpans.startIfHarness()
        HarnessPhase.reset()
        defer {
            HarnessPhase.forced = false
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suite)
        }
        let root = RoadmapBoardView(model: model, previewCards: cards, previewPlanMode: missionsView ? nil : mode, refreshFixture: refused)
            .defaultAppStorage(defaults)
            .frame(width: width, height: height)
        let host = NSHostingView(rootView: AnyView(root))
        host.frame = CGRect(x: 0, y: 0, width: width, height: height)
        XCTAssertNil(host.window, "INSTRUMENT_INVALID: the host must never be in a window")
        let t0 = ContinuousClock.now
        HarnessPhase.time("test.layoutSubtreeIfNeeded#1") { host.layoutSubtreeIfNeeded() }
        // Let .task / .onAppear (if they run without a window) and the state they set re-render.
        HarnessPhase.time("test.runloop.settle") { RunLoop.current.run(until: Date().addingTimeInterval(settle)) }
        HarnessPhase.time("test.layoutSubtreeIfNeeded#2") { host.layoutSubtreeIfNeeded() }
        let dt = ContinuousClock.now - t0
        let wall = Double(dt.components.seconds) + Double(dt.components.attoseconds) / 1e18
        XCTAssertNil(host.window)
        func seconds(_ d: Duration) -> Double { Double(d.components.seconds) + Double(d.components.attoseconds) / 1e18 }
        func findText(_ v: NSView) -> NSTextView? {
            if let t = v as? NSTextView { return t }
            for sub in v.subviews { if let t = findText(sub) { return t } }
            return nil
        }
        var result = Result(counts: [:], wall: wall, mounted: false)
        if let tv = findText(host), let lm = tv.layoutManager, let tc = tv.textContainer {
            result.textLength = tv.textStorage?.length ?? 0
            let c0 = ContinuousClock.now
            lm.ensureLayout(for: tc)
            result.textLayout = seconds(ContinuousClock.now - c0)
        }
        let d0 = ContinuousClock.now
        if let rep = host.bitmapImageRepForCachingDisplay(in: host.bounds) { host.cacheDisplay(in: host.bounds, to: rep) }
        result.draw = seconds(ContinuousClock.now - d0)
        XCTAssertNil(host.window)
        let snap = HarnessPhase.snapshot()
        host.removeFromSuperview()
        result.counts = snap
        result.mounted = (snap["cards(in:matching:)"]?.n ?? 0) > 0
        return result
    }

    private func report(_ title: String, _ r: Result) {
        let rows = r.counts.sorted { $0.value.n == $1.value.n ? $0.key < $1.key : $0.value.n > $1.value.n }
            .map { String(format: "  %-48@ n=%-5d total=%.4fs", $0.key as NSString, $0.value.n, $0.value.total) }
        print("PLAN-MOUNT-COUNTS \(title) wall(secondary, incl 0.6s settle)=\(String(format: "%.3f", r.wall))s textLayout(secondary)=\(String(format: "%.3f", r.textLayout))s textLen=\(r.textLength) draw(secondary)=\(String(format: "%.3f", r.draw))s mounted=\(r.mounted)\n" + rows.joined(separator: "\n"))
    }

    func testTableMountCountsOnTheFullFixture() throws {
        let r = try mount(mode: "Table", cards: PlanLoadFixture.missions())
        report("Table/1522", r)
        // The instrument can fail: if the 1,522 Missions never reached the board (the host did not
        // run its load without a window), nothing below was measured.
        XCTAssertTrue(r.mounted, "INSTRUMENT_INVALID: cards(in:matching:) never ran, so the fixture did not reach the board")
        XCTAssertGreaterThan(r.counts["body.RoadmapBoardView"]?.n ?? 0, 0)
    }

    /// What the live harness actually mounts: the pane passes no plan mode, so the board opens in
    /// Missions with the dashboard strip (the Table test above never builds the strip).
    func testMissionsMountCountsOnTheFullFixture() throws {
        let r = try mount(mode: "Missions", missionsView: true, cards: PlanLoadFixture.missions())
        report("Missions/1522", r)
        XCTAssertTrue(r.mounted, "INSTRUMENT_INVALID: the fixture did not reach the board")
        XCTAssertGreaterThan(r.counts["body.DashCompactTileCard"]?.n ?? 0, 0, "the Missions view mounts the strip")
    }

    func testControlEmptyFixtureNeverBuildsColumns() throws {
        // Control whose correct result differs: no Missions, so no column or table build happens.
        let r = try mount(mode: "Table", cards: [])
        report("Table/0 (control)", r)
        XCTAssertEqual(r.counts["PlanTableDoc.build(miss)"]?.n ?? 0, 0)
        XCTAssertEqual(r.counts["PlanMissionsDocView.setAttributedString"]?.n ?? 0, 0)
    }

    /// The run-loop span instrument can fail: a planted 150 ms block on main must land in the
    /// dispatch half, and a quiet loop must record no long span.
    func testRunLoopSpansSeeAPlantedBlock() {
        HarnessPhase.forced = true
        defer { HarnessPhase.forced = false }
        HarnessRunLoopSpans.startIfHarness()
        // Let any turn left open by an earlier test close (a nested run(until:) can return before sleeping).
        RunLoop.current.run(until: Date().addingTimeInterval(0.1))
        HarnessPhase.reset()
        RunLoop.current.run(until: Date().addingTimeInterval(0.2))
        XCTAssertNil(HarnessPhase.snapshot()["rl.dispatch.long(turns>=100ms)"], "a quiet loop must record no long dispatch")
        DispatchQueue.main.async { Thread.sleep(forTimeInterval: 0.15) }
        RunLoop.current.run(until: Date().addingTimeInterval(0.5))
        let long = HarnessPhase.snapshot()["rl.dispatch.long(turns>=100ms)"]
        XCTAssertNotNil(long, "INSTRUMENT_INVALID: the planted 150 ms block was not attributed to dispatch")
        XCTAssertGreaterThanOrEqual(long?.total ?? 0, 0.14)
    }
}
