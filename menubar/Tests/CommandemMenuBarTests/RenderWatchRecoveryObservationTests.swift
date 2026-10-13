import XCTest
@testable import CommandemMenuBar

final class RenderWatchRecoveryObservationTests: XCTestCase {
    func testLowCPUDoesNotMisrepresentActualRestartPolicy() {
        let wall: Double = 121
        let cpu: Double = 1
        let heuristic = RenderWatch.isStarved(cpuDelta: cpu, wallDelta: wall, saturated: true)
        let restart = RenderWatch.shouldRecover(since: wall, threshold: 30,
                                                alreadyRecovering: false, saturated: true)
        XCTAssertTrue(heuristic)
        XCTAssertTrue(restart, "the production overload applies bounded deferral")
        let note = RenderWatch.RecoveryObservation(
            wallSeconds: wall, cpuSeconds: cpu, liveSaturated: true,
            episodeSaturated: true, lowCPUHeuristic: heuristic, threshold: 30,
            enabled: true, alreadyRecovering: false, restart: restart).note
        for field in ["policy=saturation-deferral", "starvationSuppression=0",
                      "restart=1", "lowCPUHeuristic=1", "bar=120.0s",
                      "cpuScope=process", "cpuWindow=episode", "cpu=1.000s",
                      "wall=121.000s", "ratio=0.008"] {
            XCTAssertTrue(note.contains(field), "missing decision context: \(field)")
        }
    }

    func testLiveAndEpisodeSaturationRemainDistinguishable() {
        let episode = RenderWatch.foldEpisodeSaturation(
            current: true, armingNow: false, beatOutstanding: true, tickSaturated: false)
        let restart = RenderWatch.shouldRecover(since: 31, threshold: 30,
                                                alreadyRecovering: false, saturated: episode)
        let note = RenderWatch.RecoveryObservation(
            wallSeconds: 31, cpuSeconds: 31, liveSaturated: false,
            episodeSaturated: episode, lowCPUHeuristic: false, threshold: 30,
            enabled: true, alreadyRecovering: false, restart: restart).note
        for field in ["restart=0", "liveSaturated=0", "episodeSaturated=1",
                      "threshold=30.0s", "bar=120.0s", "ratio=1.000"] {
            XCTAssertTrue(note.contains(field), "missing deferral context: \(field)")
        }
    }

    func testUnavailableCPUIsNotReportedAsMeasuredZero() {
        for cpu in [nil, -1.0, Double.nan, Double.infinity] as [Double?] {
            let note = RenderWatch.RecoveryObservation(
                wallSeconds: 5, cpuSeconds: cpu, liveSaturated: false,
                episodeSaturated: false, lowCPUHeuristic: false, threshold: 30,
                enabled: true, alreadyRecovering: false, restart: false).note
            XCTAssertTrue(note.contains("cpu=unavailable"))
            XCTAssertTrue(note.contains("ratio=unavailable"))
            XCTAssertFalse(note.contains("cpu=0.000s"))
        }
    }

    func testDisabledAndAlreadyRecoveringGuardsAreDisclosed() {
        let disabled = RenderWatch.RecoveryObservation(
            wallSeconds: 121, cpuSeconds: 121, liveSaturated: true,
            episodeSaturated: true, lowCPUHeuristic: false, threshold: 30,
            enabled: false, alreadyRecovering: false, restart: false).note
        XCTAssertTrue(disabled.contains("enabled=0 alreadyRecovering=0 restart=0"))
        let inProgress = RenderWatch.RecoveryObservation(
            wallSeconds: 121, cpuSeconds: 121, liveSaturated: true,
            episodeSaturated: true, lowCPUHeuristic: false, threshold: 30,
            enabled: true, alreadyRecovering: true, restart: false).note
        XCTAssertTrue(inProgress.contains("enabled=1 alreadyRecovering=1 restart=0"))
    }
}
