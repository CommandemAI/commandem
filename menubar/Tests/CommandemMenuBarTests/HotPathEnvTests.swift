import XCTest
@testable import CommandemMenuBar

/// No environment reads on hot paths.
///
/// THE INCIDENT (2026-08-21 15:30Z): the constraint-quiet cut shipped its
/// kill switch as a COMPUTED static reading ProcessInfo.environment, and the
/// wedge sample put 248 samples in that getter ->
/// `_NSSwiftProcessInfo.environment.getter`, which materialises the entire
/// environment dictionary -- on every needsUpdateConstraints set, a path
/// measured at ~480/s. A fix for a hot-path storm had put an allocation on
/// the hot path.
///
/// The rule already existed ("a render path must never block... a single
/// stat() is tolerated; anything heavier moves to a cache"). What was missing
/// was anything that NOTICED. This is a cheap behavioural check: read the
/// flag many times and assert it costs about nothing, which a computed
/// environment read cannot do.
final class HotPathEnvTests: XCTestCase {

    func testConstraintQuietFlagIsCachedNotComputed() {
        // Warm (first touch initialises the `let`).
        _ = HostConstraintStats.quiet
        let reps = 200_000
        let t0 = CFAbsoluteTimeGetCurrent()
        var sink = 0
        for _ in 0..<reps where HostConstraintStats.quiet { sink &+= 1 }
        let per = (CFAbsoluteTimeGetCurrent() - t0) / Double(reps)
        XCTAssertGreaterThan(sink, 0)
        // A cached Bool is single-digit NANOseconds. A ProcessInfo.environment
        // read is microseconds -- three orders up. 1us is a deliberately loose
        // bar that still cannot be met by materialising a dictionary.
        XCTAssertLessThan(per, 1e-6,
                          "the flag costs \(Int(per * 1e9))ns per read; an environment lookup on "
                          + "a ~480/s path is what the 15:30Z wedge sample caught")
    }

    /// The companion switch has the same shape and the same exposure (it is
    /// consulted from a view body).
    func testCompanionEnvHalfIsCached() {
        _ = CommandemWindowView.companionUsesFullPane
        let reps = 50_000
        let t0 = CFAbsoluteTimeGetCurrent()
        var sink = 0
        for _ in 0..<reps where CommandemWindowView.companionUsesFullPane { sink &+= 1 }
        let per = (CFAbsoluteTimeGetCurrent() - t0) / Double(reps)
        // Looser than the constraint flag: this one still reads UserDefaults
        // live on purpose, so the Settings toggle works without a relaunch.
        // The bar is only that it is not doing an ENVIRONMENT read.
        XCTAssertLessThan(per, 5e-6,
                          "\(Int(per * 1e9))ns per read -- the env half must be cached even though "
                          + "the defaults half stays live")
        XCTAssertGreaterThanOrEqual(sink, 0)
    }
}
