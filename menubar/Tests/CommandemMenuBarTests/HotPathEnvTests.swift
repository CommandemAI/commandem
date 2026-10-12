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

    /// LOAD-INDEPENDENT BY DESIGN (2026-10-12): this used to assert an
    /// absolute nanosecond ceiling (1us), which is a wall-clock claim about
    /// a specific machine at a specific moment -- exactly the kind of thing a
    /// concurrent `swift build -c release` can blow past on a loaded CI/dev
    /// box without the cache itself regressing at all. (A sibling absolute
    /// threshold, testCompanionEnvHalfIsCached below, measured 6023ns against
    /// a 5000ns ceiling under load 14-38/16 and failed for exactly this
    /// reason; a quieter retry passed.)
    ///
    /// The fix measures a RATIO instead: the cached read against a genuinely
    /// UNCACHED read of the *same* env var in the *same* run, so whatever the
    /// ambient machine load is right now, it hits both arms identically.
    /// `ProcessInfo.commandemEnv` materialises the whole environment
    /// dictionary on every call (see EnvCompat.swift) -- that is the exact
    /// expensive operation `HostConstraintStats.quiet`'s `static let` exists
    /// to pay only once. Empirically (envbench, both idle and under a
    /// concurrent `swift build -c release`) the cached arm costs ~0.1-0.2% of
    /// the uncached baseline; the 50% bound below is a deliberately generous
    /// margin that survives real jitter while still catching a regression:
    /// if `quiet` regressed from a `let` to a computed `var` re-reading the
    /// environment, the "cached" arm would redo the SAME expensive work on
    /// every iteration and its cost would converge toward the baseline, not
    /// stay a small fraction of it.
    ///
    /// Verified both ways by hand while writing this fix: reverting `quiet`
    /// to `ProcessInfo.processInfo.commandemEnv("HOST_CONSTRAINT_QUIET") !=
    /// "0"` as a computed `static var` turns this assertion red (cached
    /// elapsed lands at ~100% of uncached, not under 50%); restoring the
    /// `static let` turns it green again.
    func testConstraintQuietFlagIsCachedNotComputed() {
        // Warm (first touch initialises the `let`).
        _ = HostConstraintStats.quiet
        let reps = 20_000

        let tUncached = CFAbsoluteTimeGetCurrent()
        var uncachedSink = 0
        for _ in 0..<reps {
            if ProcessInfo.processInfo.commandemEnv("HOST_CONSTRAINT_QUIET") != nil { uncachedSink &+= 1 }
        }
        let uncachedElapsed = CFAbsoluteTimeGetCurrent() - tUncached

        let tCached = CFAbsoluteTimeGetCurrent()
        var sink = 0
        for _ in 0..<reps where HostConstraintStats.quiet { sink &+= 1 }
        let cachedElapsed = CFAbsoluteTimeGetCurrent() - tCached

        XCTAssertGreaterThan(sink, 0)
        XCTAssertGreaterThanOrEqual(uncachedSink, 0)
        XCTAssertLessThan(cachedElapsed, uncachedElapsed * 0.5,
                          "cached=\(cachedElapsed)s uncached=\(uncachedElapsed)s (ratio "
                          + "\(cachedElapsed / max(uncachedElapsed, 1e-12))) -- a cached Bool must cost "
                          + "well under half of materialising the whole environment dictionary per "
                          + "read, on this run's own machine load, which is the 15:30Z wedge shape")
    }

    /// The companion switch has the same shape and the same exposure (it is
    /// consulted from a view body), but it is NOT a pure cache: the ENV half
    /// is a `static let` (read once), the DEFAULTS half stays LIVE on
    /// purpose so the Settings toggle takes effect without a relaunch. So the
    /// baseline here is an uncached read of the SAME env var
    /// (`companionUsesFullPane` consults), and the margin is looser than the
    /// pure-cache test above because the cached arm does genuinely more work
    /// per call (a UserDefaults read on top). See the doc comment on
    /// testConstraintQuietFlagIsCachedNotComputed for why a ratio replaces an
    /// absolute-nanosecond ceiling (that ceiling is what measured 6023ns vs a
    /// 5000ns bound under concurrent `swift build` load and triggered this
    /// fix).
    ///
    /// Verified by hand: reverting the private `companionFullEnv` `static
    /// let` to a computed property that re-reads
    /// `ProcessInfo.processInfo.commandemEnv("COMPANION_FULL")` on every
    /// access turns this red (the cached arm's cost rises to roughly the
    /// uncached baseline, since it now repeats that exact work on top of the
    /// live defaults read); restoring the `static let` turns it green.
    func testCompanionEnvHalfIsCached() {
        _ = CommandemWindowView.companionUsesFullPane
        let reps = 20_000

        let tUncached = CFAbsoluteTimeGetCurrent()
        var uncachedSink = 0
        for _ in 0..<reps {
            if ProcessInfo.processInfo.commandemEnv("COMPANION_FULL") != nil { uncachedSink &+= 1 }
        }
        let uncachedElapsed = CFAbsoluteTimeGetCurrent() - tUncached

        let tCached = CFAbsoluteTimeGetCurrent()
        var sink = 0
        for _ in 0..<reps where CommandemWindowView.companionUsesFullPane { sink &+= 1 }
        let cachedElapsed = CFAbsoluteTimeGetCurrent() - tCached

        XCTAssertGreaterThanOrEqual(sink, 0)
        XCTAssertGreaterThanOrEqual(uncachedSink, 0)
        XCTAssertLessThan(cachedElapsed, uncachedElapsed * 0.5,
                          "cached+live-defaults=\(cachedElapsed)s uncached-env-only=\(uncachedElapsed)s "
                          + "(ratio \(cachedElapsed / max(uncachedElapsed, 1e-12))) -- the env half must "
                          + "stay cheap relative to a raw environment read even though the defaults half "
                          + "reads live; a regression to a computed env property would add that cost on "
                          + "top of the defaults read, not replace it")
    }
}
