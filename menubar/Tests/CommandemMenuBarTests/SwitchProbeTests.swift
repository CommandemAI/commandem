import XCTest
@testable import CommandemMenuBar

// The one-shot + staleness contract of the per-switch latency probe.
// A wrong probe is worse than none (it would misdirect a perf round),
// so the consume semantics are pinned: exactly one measurement per
// begin, and a stamp that outlived the stale window dies silently.
final class SwitchProbeTests: XCTestCase {

    func testConsumeReturnsStartOnceThenNil() {
        SwitchProbe.begin("alpha", at: 1000)
        XCTAssertEqual(SwitchProbe.consumeStart("alpha", at: 1000.5), 1000)
        // One-shot: the same switch never measures twice.
        XCTAssertNil(SwitchProbe.consumeStart("alpha", at: 1000.6))
    }

    func testStaleStampDiscarded() {
        // A switch that landed on a non-chat tab: the transcript evals
        // minutes later and must NOT log an absurd latency.
        SwitchProbe.begin("beta", at: 2000)
        XCTAssertNil(SwitchProbe.consumeStart("beta", at: 2000 + SwitchProbe.staleWindow + 1))
        // And the stale stamp was removed, not left to haunt the next check.
        XCTAssertNil(SwitchProbe.consumeStart("beta", at: 2000 + SwitchProbe.staleWindow + 2))
    }

    func testRebeginOverwritesOlderStamp() {
        // Rapid A -> B -> A switching: the newest stamp wins, so the
        // measurement is for the switch the user actually sees.
        SwitchProbe.begin("gamma", at: 3000)
        SwitchProbe.begin("gamma", at: 3005)
        XCTAssertEqual(SwitchProbe.consumeStart("gamma", at: 3005.2), 3005)
    }

    func testProjectsIndependent() {
        SwitchProbe.begin("delta", at: 4000)
        XCTAssertNil(SwitchProbe.consumeStart("epsilon", at: 4000.1))
        XCTAssertEqual(SwitchProbe.consumeStart("delta", at: 4000.2), 4000)
    }
}
