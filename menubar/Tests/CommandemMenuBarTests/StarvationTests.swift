import XCTest
@testable import CommandemMenuBar

/// Telling a WEDGED app from a STARVED one.
///
/// On 2026-08-21 the watchdog fired four times on pane=detail:Chat at machine
/// loads of 22-67 on 16 cores, and every one of the four auto-captured stacks
/// showed main parked in `mach_msg2_trap` with ZERO busy frames -- the process
/// was not stuck, it was descheduled. Each capture wrote ~225KB of nothing and
/// spawned `/usr/bin/sample`, spending CPU on a machine already 4x
/// oversubscribed: the diagnostic was making the problem it was diagnosing
/// worse.
///
/// loadavg could only ever infer this. Our own CPU consumption measures it:
/// a wedged main burns ~a core-second per wall second, a starved one burns
/// almost nothing.
final class StarvationTests: XCTestCase {

    func testSpinningIsNotStarved() {
        // A real wedge: one core fully busy for the whole window.
        XCTAssertFalse(RenderWatch.isStarved(cpuDelta: 5.4, wallDelta: 5.5))
        // Even a partly-busy wedge stays a wedge: the bar is deliberately
        // generous because missing a real freeze capture costs more than
        // taking an unnecessary one.
        XCTAssertFalse(RenderWatch.isStarved(cpuDelta: 2.0, wallDelta: 5.5))
    }

    func testDescheduledIsStarved() {
        // The field shape: 5.5s of wall time, almost no CPU consumed.
        XCTAssertTrue(RenderWatch.isStarved(cpuDelta: 0.05, wallDelta: 5.5))
        XCTAssertTrue(RenderWatch.isStarved(cpuDelta: 0.0, wallDelta: 31.0))
    }

    func testTooShortAWindowIsNeverJudged() {
        // Below half a second the ratio is noise; refuse to classify rather
        // than risk suppressing a real recovery on a bad sample.
        XCTAssertFalse(RenderWatch.isStarved(cpuDelta: 0.0, wallDelta: 0.2))
    }

    /// Starvation SUPPRESSES the restart; saturation only DEFERS it.
    func testStarvedNeverRestarts() {
        // Well past even the saturation-deferred bar (30 * 4 = 120s).
        XCTAssertFalse(RenderWatch.shouldRecover(since: 300, threshold: 30,
                                                 alreadyRecovering: false,
                                                 saturated: true, starved: true),
                       "a process consuming no CPU is descheduled, not wedged: restarting cannot "
                       + "fix the machine, costs CPU it does not have, and destroys the session")
    }

    func testSuppressionIsSelfLimiting() {
        // The same episode, once the app actually starts burning CPU again:
        // the ordinary policy resumes, so a genuine wedge under load still
        // recovers. This is what makes suppression safe rather than a hole.
        XCTAssertTrue(RenderWatch.shouldRecover(since: 300, threshold: 30,
                                                alreadyRecovering: false,
                                                saturated: true, starved: false))
        XCTAssertTrue(RenderWatch.shouldRecover(since: 31, threshold: 30,
                                                alreadyRecovering: false,
                                                saturated: false, starved: false))
    }

    func testSaturationStillOnlyDefers() {
        // Unchanged behaviour, pinned so the new suppressor cannot be mistaken
        // for a change to the deferral it sits beside.
        XCTAssertFalse(RenderWatch.shouldRecover(since: 60, threshold: 30,
                                                 alreadyRecovering: false,
                                                 saturated: true, starved: false),
                       "saturated: the bar is 4x, so 60s is not yet enough")
        XCTAssertTrue(RenderWatch.shouldRecover(since: 121, threshold: 30,
                                                alreadyRecovering: false,
                                                saturated: true, starved: false),
                      "saturated: past 4x the bar, a real wedge still recovers")
    }

    /// The reading itself must be live, or every window looks starved.
    func testProcessCPUSecondsAdvances() {
        let a = RenderWatch.processCPUSeconds()
        XCTAssertGreaterThan(a, 0, "getrusage returned nothing; the discriminator would classify "
                             + "every wedge as starvation and suppress all recovery")
        var sink = 0.0
        for i in 0..<2_000_000 { sink += Double(i).squareRoot() }
        XCTAssertGreaterThan(sink, 0)
        XCTAssertGreaterThan(RenderWatch.processCPUSeconds(), a,
                             "CPU seconds must advance while burning CPU")
    }
}
