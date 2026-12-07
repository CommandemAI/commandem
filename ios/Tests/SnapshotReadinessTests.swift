import XCTest
@testable import Commandem

/// The snapshot harness waits on a per-route readiness signal instead of a fixed
/// sleep (task t-54e8f456). These tests use a fake clock, so none of them sleeps.
final class SnapshotReadinessTests: XCTestCase {
    private final class FakeClock {
        var t = Date(timeIntervalSince1970: 1_800_000_000)
        func now() -> Date { t }
        func advance(_ s: TimeInterval) { t = t.addingTimeInterval(s) }
    }

    private let screens = ["needs_you", "chats", "fleet", "bridge", "bots",
                           "project", "project_plan", "project_queue", "project_review", "project_diff"]

    func testEveryScreenHasADistinctLoadedIdentifier() {
        XCTAssertEqual(Set(SnapshotReadiness.identifiers.keys), Set(screens))
        let ids = screens.compactMap(SnapshotReadiness.identifier(for:))
        XCTAssertEqual(ids.count, screens.count)
        XCTAssertEqual(Set(ids).count, ids.count, "identifiers are unique")
        XCTAssertTrue(ids.allSatisfy { $0.hasSuffix(".loaded") })
        XCTAssertEqual(SnapshotReadiness.identifier(for: "needs_you"), "needsYou.loaded")
        XCTAssertEqual(SnapshotReadiness.identifier(for: "bridge"), "bridge.loaded")
        XCTAssertNil(SnapshotReadiness.identifier(for: "no_such_screen"))
    }

    func testWaitReturnsReadyWithTheElapsedTimeWhenTheMarkerAppears() {
        let reg = SnapshotReadiness.Registry(), clock = FakeClock()
        var pumped = 0.0
        let out = SnapshotReadiness.wait(for: "bridge.loaded", in: reg, timeout: 10, now: clock.now) { dt in
            pumped += dt; clock.advance(dt)
            if pumped >= 0.3 { reg.mark("bridge.loaded") }
        }
        guard case .ready(let elapsed) = out else { return XCTFail("expected ready, got \(out)") }
        XCTAssertEqual(elapsed, 0.3, accuracy: 0.06)
    }

    func testWaitAlreadyReadyReturnsAtOnce() {
        let reg = SnapshotReadiness.Registry(), clock = FakeClock()
        reg.mark("fleet.loaded")
        let out = SnapshotReadiness.wait(for: "fleet.loaded", in: reg, timeout: 10, now: clock.now) { _ in XCTFail("must not pump") }
        XCTAssertEqual(out, .ready(elapsed: 0))
    }

    /// The planted-bad control: a signal that never appears must time out, not pass.
    func testWaitTimesOutWhenTheSignalNeverAppears() {
        let reg = SnapshotReadiness.Registry(), clock = FakeClock()
        let out = SnapshotReadiness.wait(for: "needsYou.loaded", in: reg, timeout: 2, now: clock.now) { clock.advance($0) }
        XCTAssertFalse(out.isReady)
        XCTAssertEqual(out.elapsed, 2, accuracy: 0.06)
    }

    /// Another screen's marker must not satisfy this screen's wait.
    func testAnotherRoutesMarkerDoesNotCount() {
        let reg = SnapshotReadiness.Registry(), clock = FakeClock()
        reg.mark("chats.loaded")
        let out = SnapshotReadiness.wait(for: "fleet.loaded", in: reg, timeout: 1, now: clock.now) { clock.advance($0) }
        XCTAssertFalse(out.isReady)
    }

    func testResetClearsEarlierMarks() {
        let reg = SnapshotReadiness.Registry(), clock = FakeClock()
        reg.mark("bots.loaded")
        reg.reset()
        XCTAssertFalse(SnapshotReadiness.wait(for: "bots.loaded", in: reg, timeout: 0.5, now: clock.now) { clock.advance($0) }.isReady)
    }
}
