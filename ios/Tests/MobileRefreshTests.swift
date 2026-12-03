import XCTest
@testable import Commandem

/// Mobile audit items 3 and 4: a failed refresh keeps the previous good data and reports why.
final class MobileRefreshTests: XCTestCase {
    private struct Boom: Error {}

    func testFailedRefreshKeepsThePreviousValueAndReportsTheFailure() {
        let out = MobileRefresh.apply(current: [1, 2, 3], result: .failure(URLError(.notConnectedToInternet)))
        XCTAssertEqual(out.value, [1, 2, 3], "the last good value must survive a failed refresh")
        XCTAssertEqual(out.staleReason, MobileReadFailure.words["offline"])
        XCTAssertNil(out.blockingReason, "data is on screen, so the failure is a notice, not a blocking error")
    }

    func testFailureWithNothingOnScreenIsBlocking() {
        let out: MobileRefreshOutcome<[Int]> = MobileRefresh.apply(current: nil, result: .failure(APIError.status(503)))
        XCTAssertNil(out.value)
        XCTAssertEqual(out.blockingReason, MobileReadFailure.words["server"])
        XCTAssertNil(out.staleReason)
    }

    func testSuccessReplacesTheValueAndClearsEveryFailure() {
        let out = MobileRefresh.apply(current: [1], result: .success([9]))
        XCTAssertEqual(out.value, [9])
        XCTAssertNil(out.staleReason)
        XCTAssertNil(out.blockingReason)
    }

    /// Item 3: the queue read failing on the second poll while status succeeds.
    func testQueueFailureOnSecondPollRetainsTheQueue() {
        var queue: [String]? = nil
        var stale: String?
        let first = MobileRefresh.apply(current: queue, result: .success(["run-a", "run-b"]))
        queue = first.value
        let second = MobileRefresh.apply(current: queue, result: .failure(URLError(.timedOut)))
        queue = second.value; stale = second.staleReason
        XCTAssertEqual(queue, ["run-a", "run-b"], "queued runs must not vanish on a failed poll")
        XCTAssertEqual(stale, MobileReadFailure.words["timeout"])
    }
}
