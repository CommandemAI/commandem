import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

/// Offscreen logic for the Plan-mount experiment (Mission m-aa38f554): gap math,
/// the plant parser and the arm-D flag parser. No window, no activation.
final class PlanMountProbeTests: XCTestCase {
    func testGapSumCountsOnlyGapsOverFiftyMilliseconds() {
        var s = PlanMountGapStats()
        // elapsed = interval + gap. Gaps: 0, 0.03 (under), 0.06, 0.5, 0.05 (not over).
        for gap in [0.0, 0.03, 0.06, 0.5, 0.05] { s.record(elapsed: 0.020 + gap) }
        XCTAssertEqual(s.ticks, 5)
        XCTAssertEqual(s.maxGap, 0.5, accuracy: 1e-9)
        XCTAssertEqual(s.sumOver, 0.56, accuracy: 1e-9, "0.06 + 0.5; the 0.03 and exactly-0.05 gaps are excluded")
    }

    func testSplitStallShowsInSumEvenWhenMaxIsSmall() {
        var one = PlanMountGapStats(), split = PlanMountGapStats()
        one.record(elapsed: 0.020 + 1.0)
        for _ in 0..<10 { split.record(elapsed: 0.020 + 0.1) }
        XCTAssertEqual(one.sumOver, split.sumOver, accuracy: 1e-9)
        XCTAssertGreaterThan(one.maxGap, split.maxGap * 5)
    }

    func testEarlyTickNeverGoesNegative() {
        var s = PlanMountGapStats()
        s.record(elapsed: 0.001)
        XCTAssertEqual(s.maxGap, 0)
        XCTAssertEqual(s.sumOver, 0)
    }

    func testPlantParsing() {
        XCTAssertEqual(PlanMountProbe.plantSeconds("plan-mount-block:1.5"), 1.5)
        XCTAssertEqual(PlanMountProbe.plantSeconds("blank:live-07,plan-mount-block:2"), 2)
        XCTAssertNil(PlanMountProbe.plantSeconds(nil))
        XCTAssertNil(PlanMountProbe.plantSeconds("blank:live-07"))
        XCTAssertNil(PlanMountProbe.plantSeconds("plan-mount-block:abc"))
        XCTAssertNil(PlanMountProbe.plantSeconds("plan-mount-block:-1"))
        XCTAssertNil(PlanMountProbe.plantSeconds("plan-mount-block:600"))
    }

    @MainActor func testArmedBlockFiresOnceAndReportsActualDuration() {
        PlanMountProbe.firedBlock = nil
        PlanMountProbe.fireArmedBlock()
        XCTAssertNil(PlanMountProbe.firedBlock, "unarmed: nothing blocks")
        PlanMountProbe.armedBlock = 0.05
        PlanMountProbe.fireArmedBlock()
        XCTAssertNil(PlanMountProbe.armedBlock)
        XCTAssertGreaterThanOrEqual(PlanMountProbe.firedBlock?.actual ?? 0, 0.049)
        PlanMountProbe.firedBlock = nil
        PlanMountProbe.fireArmedBlock()
        XCTAssertNil(PlanMountProbe.firedBlock, "one shot")
    }

    func testDashStripColumnParsingClampsAndRejects() {
        XCTAssertEqual(DashStripDiagnostics.parseColumns("4"), 4)
        XCTAssertEqual(DashStripDiagnostics.parseColumns(" 3 "), 3)
        XCTAssertEqual(DashStripDiagnostics.parseColumns("0"), 1)
        XCTAssertEqual(DashStripDiagnostics.parseColumns("99"), 8)
        XCTAssertNil(DashStripDiagnostics.parseColumns(nil))
        XCTAssertNil(DashStripDiagnostics.parseColumns("many"))
    }

    func testDashStripLineDescribesBothModes() {
        XCTAssertEqual(DashStripDiagnostics.line(tiles: 8, forced: nil),
                       "DASH-STRIP mode=fit columns=auto candidates=1 tiles=8")
        XCTAssertEqual(DashStripDiagnostics.line(tiles: 8, forced: 4),
                       "DASH-STRIP mode=fixed columns=4 candidates=1 tiles=8")
        XCTAssertEqual(DashStripDiagnostics.candidates(tiles: 20, forced: nil), 1)
        XCTAssertEqual(DashStripDiagnostics.candidates(tiles: 0, forced: nil), 1)
    }
}

/// One layout per pass, and the column count the old outer `ViewThatFits`
/// would have chosen (Mission m-aa38f554).
@MainActor
final class DashStripColumnsTests: XCTestCase {
    private func tiles(_ n: Int) -> [OverviewTile] {
        (0..<n).map { OverviewTile(id: "t\($0)", label: "Tile \($0)", value: "\($0)", detail: nil, systemImage: "circle") }
    }

    /// What the old strip chose: an 8..1 `ViewThatFits` of candidates whose
    /// minimum width is `c` cells of `minimumTileWidth` plus the gaps. Each
    /// candidate is `c` points tall, so the fitted height names the choice.
    private func oldChoice(width: CGFloat, candidates: Int) -> Int {
        let root = ViewThatFits(in: .horizontal) {
            ForEach((1...max(1, candidates)).reversed(), id: \.self) { c in
                HStack(spacing: Space.sm) {
                    ForEach(0..<c, id: \.self) { _ in
                        Color.clear.frame(minWidth: DashCompactStrip<Text>.minimumTileWidth,
                                          idealWidth: DashCompactStrip<Text>.minimumTileWidth,
                                          maxWidth: .infinity, minHeight: CGFloat(c), maxHeight: CGFloat(c))
                    }
                }
            }
        }.frame(width: width)
        let host = NSHostingView(rootView: root)
        host.frame = NSRect(x: 0, y: 0, width: width, height: 100)
        host.layoutSubtreeIfNeeded()
        return Int(host.fittingSize.height.rounded())
    }

    func testChosenColumnsMatchTheOldViewThatFitsAtEveryWidth() {
        for tileCount in [8, 5, 2, 0] {
            let candidates = max(1, min(tileCount + 1, 8))
            for w in stride(from: CGFloat(60), through: 1600, by: 7) + [139, 140, 147, 148, 295, 296, 900, 1100, 1400] {
                XCTAssertEqual(DashCompactStrip<Text>.columns(width: w, tiles: tileCount),
                               oldChoice(width: w, candidates: candidates),
                               "tiles \(tileCount) width \(w)")
            }
        }
    }

    func testStripBuildsOneLayoutPerPass() {
        DashStripDiagnostics.resetCounts()
        let strip = DashCompactStrip(tiles: tiles(8), expanded: .constant(false)) { t in Text(t.label) }
            .frame(width: 1100)
        let host = NSHostingView(rootView: strip)
        host.frame = NSRect(x: 0, y: 0, width: 1100, height: 300)
        host.layoutSubtreeIfNeeded()
        let c = DashStripDiagnostics.counts
        XCTAssertGreaterThan(c.passes, 0)
        XCTAssertEqual(c.builds, c.passes, "one row layout per body pass, never one per candidate column count")
    }
}
