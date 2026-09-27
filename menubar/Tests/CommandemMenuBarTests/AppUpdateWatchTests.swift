import XCTest
@testable import CommandemMenuBar

// Stale-build detection policy.
//
// Incident (2026-07-22): the app binary was rebuilt at 13:11 while the running
// process had started at 03:47. For nine hours the window on screen executed
// pre-fix code, and the only symptom was "commandem is not responding". The
// post-commit hook deliberately does NOT kill the app (parallel agent sessions
// were shooting it down mid-session), so detection has to live in the app.
final class AppUpdateWatchTests: XCTestCase {

    private let launched = Date(timeIntervalSince1970: 1_000_000)

    func testNewerInstalledBuildIsStale() {
        let installed = launched.addingTimeInterval(3600)  // rebuilt an hour in
        XCTAssertTrue(AppUpdateWatch.isStale(installed: installed, launched: launched))
    }

    func testOwnBuildIsNotStale() {
        // The bundle we launched FROM is written moments before launch; that
        // must not read as "a newer build is available" forever.
        XCTAssertFalse(AppUpdateWatch.isStale(installed: launched, launched: launched))
        XCTAssertFalse(AppUpdateWatch.isStale(installed: launched.addingTimeInterval(-30),
                                              launched: launched),
                       "a bundle older than our launch is the one we are running")
        XCTAssertFalse(AppUpdateWatch.isStale(installed: launched.addingTimeInterval(4),
                                              launched: launched),
                       "within the grace margin is our own build, not a new one")
    }

    func testUnreadableBundleIsNeverStale() {
        // Fail quiet: if the executable can't be stat'd we must not nag.
        XCTAssertFalse(AppUpdateWatch.isStale(installed: nil, launched: launched))
    }
}


// 2026-09-27: the hook's durable build-failure record, surfaced in the app.
final class HookBuildFailureParseTests: XCTestCase {
    func testParsesHeaderAndStopsAtSeparator() {
        let f = AppUpdateWatch.parseHookBuildFailure(
            "sha=c823d83d65ab\nat=2026-09-27T07:31:00Z\nreason=build.sh failed (exit 1)\nlog=/x/build.log\n---\nsha=NOT-THIS\n")
        XCTAssertEqual(f?.shortSHA, "c823d83d")
        XCTAssertEqual(f?.reason, "build.sh failed (exit 1)")
        XCTAssertEqual(f?.log, "/x/build.log")
        XCTAssertEqual(f?.at, "2026-09-27T07:31:00Z")
    }

    func testNoSHAMeansNoFailure() {
        XCTAssertNil(AppUpdateWatch.parseHookBuildFailure(""))
        XCTAssertNil(AppUpdateWatch.parseHookBuildFailure("reason=x\n"))
    }
}
