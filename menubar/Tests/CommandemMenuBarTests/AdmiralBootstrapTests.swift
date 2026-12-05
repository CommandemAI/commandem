import Foundation
import XCTest
@testable import CommandemMenuBar

final class AdmiralBootstrapTests: XCTestCase {
    private let launch = Date(timeIntervalSince1970: 1_000)

    func testExitedFakeAdmiralRestartsWithBackoffAndRejectsOldExit() {
        var bootstrap = AdmiralBootstrap()
        XCTAssertEqual(bootstrap.start(at: launch), [.start(attempt: 1)])
        bootstrap.processReady(attempt: 1, at: launch)
        let firstRetry = launch.addingTimeInterval(1)
        XCTAssertEqual(bootstrap.processFailed(attempt: 1, reason: .exited, at: launch),
                       [.showUnavailable(.exited), .restoreFallback, .retry(at: firstRetry)])
        XCTAssertEqual(bootstrap.advance(to: launch), [])
        XCTAssertEqual(bootstrap.advance(to: firstRetry), [.start(attempt: 2)])
        XCTAssertEqual(bootstrap.processFailed(attempt: 1, reason: .exited, at: firstRetry), [])
        bootstrap.processReady(attempt: 2, at: firstRetry)
        let secondRetry = firstRetry.addingTimeInterval(2)
        XCTAssertEqual(bootstrap.processFailed(attempt: 2, reason: .exited, at: firstRetry),
                       [.showUnavailable(.exited), .retry(at: secondRetry)])
        XCTAssertEqual(bootstrap.advance(to: secondRetry), [.start(attempt: 3)])
        XCTAssertEqual(bootstrap.processFailed(attempt: 3, reason: .exited, at: secondRetry),
                       [.showUnavailable(.crashLoop)])
        XCTAssertEqual(bootstrap.advance(to: launch.addingTimeInterval(3600)), [])
    }

    func testUnavailableFakeAdmiralTriggersFallbackExactlyOnce() {
        var bootstrap = AdmiralBootstrap()
        XCTAssertEqual(bootstrap.start(at: launch), [.start(attempt: 1)])
        XCTAssertEqual(bootstrap.processFailed(attempt: 1, reason: .signInRequired, at: launch),
                       [.showUnavailable(.signInRequired), .restoreFallback])
        XCTAssertEqual(bootstrap.processFailed(attempt: 1, reason: .signInRequired, at: launch), [])
        XCTAssertEqual(bootstrap.advance(to: launch.addingTimeInterval(3600)), [])
    }

    func testQuotaWaitRestartsOnlyAtResetAndStopCancelsIt() {
        var bootstrap = AdmiralBootstrap()
        let reset = launch.addingTimeInterval(172_800)
        let quota = AdmiralBootstrap.Unavailability.quota(reset: reset)
        XCTAssertEqual(bootstrap.start(at: launch), [.start(attempt: 1)])
        XCTAssertEqual(bootstrap.processFailed(attempt: 1, reason: quota, at: launch),
                       [.showUnavailable(quota), .restoreFallback, .retry(at: reset)])
        XCTAssertEqual(bootstrap.advance(to: reset.addingTimeInterval(-1)), [])
        XCTAssertEqual(bootstrap.advance(to: reset), [.start(attempt: 2)])
        XCTAssertEqual(bootstrap.processFailed(attempt: 2, reason: .exited, at: reset),
                       [.showUnavailable(.exited), .retry(at: reset.addingTimeInterval(1))])
        bootstrap.stop()
        XCTAssertEqual(bootstrap.advance(to: reset.addingTimeInterval(1)), [])
        XCTAssertEqual(bootstrap.start(at: reset), [])
    }

    func testStableReadyPeriodResetsBackoff() {
        var bootstrap = AdmiralBootstrap()
        XCTAssertEqual(bootstrap.start(at: launch), [.start(attempt: 1)])
        _ = bootstrap.processFailed(attempt: 1, reason: .exited, at: launch)
        let firstRetry = launch.addingTimeInterval(1)
        XCTAssertEqual(bootstrap.advance(to: firstRetry), [.start(attempt: 2)])
        bootstrap.processReady(attempt: 2, at: firstRetry)
        let stableExit = firstRetry.addingTimeInterval(60)
        XCTAssertEqual(bootstrap.processFailed(attempt: 2, reason: .exited, at: stableExit),
                       [.showUnavailable(.exited), .retry(at: stableExit.addingTimeInterval(1))])
    }
}
