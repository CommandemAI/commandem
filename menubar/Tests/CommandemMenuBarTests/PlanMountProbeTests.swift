import XCTest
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
                       "DASH-STRIP mode=fit columns=auto candidates=8 tiles=8")
        XCTAssertEqual(DashStripDiagnostics.line(tiles: 8, forced: 4),
                       "DASH-STRIP mode=fixed columns=4 candidates=1 tiles=8")
        XCTAssertEqual(DashStripDiagnostics.candidates(tiles: 20, forced: nil), 8)
        XCTAssertEqual(DashStripDiagnostics.candidates(tiles: 0, forced: nil), 1)
    }
}
