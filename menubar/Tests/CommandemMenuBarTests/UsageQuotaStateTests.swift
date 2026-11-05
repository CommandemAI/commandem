import XCTest
@testable import CommandemMenuBar

final class UsageQuotaStateTests: XCTestCase {
    private func report(_ sessions: Int) throws -> CommandemUsage.Report {
        try JSONDecoder().decode(CommandemUsage.Report.self,
            from: Data("{\"total\":{\"sessions\":\(sessions)},\"projects\":[]}".utf8))
    }
    func testChangingProfileCannotRelabelOldQuotaDuringOrAfterFailure() throws {
        var state = UsageQuotaState(account: "old", report: try report(7))
        XCTAssertNil(state.report(for: "new"), "selection changes before its task starts")
        let id = state.begin(account: "new")
        XCTAssertNil(state.report(for: "new")); XCTAssertTrue(state.isLoading(for: "new"))
        state.finish(nil, request: id)
        XCTAssertNil(state.report(for: "new")); XCTAssertTrue(state.didFail(for: "new"))
        XCTAssertFalse(state.isLoading(for: "new"))
    }
    func testLateCancelledSelectionCannotOverwriteCurrentProfile() throws {
        var state = UsageQuotaState(account: "a")
        let old = state.begin(account: "a"), current = state.begin(account: "b")
        state.finish(try report(2), request: current)
        state.finish(try report(99), request: old)
        XCTAssertEqual(state.report(for: "b")?.total.sessions, 2)
    }
    func testCurrentHealthyAndKnownZeroReportsStillDisplay() throws {
        var state = UsageQuotaState(account: "a")
        let id = state.begin(account: "a"); state.finish(try report(0), request: id)
        XCTAssertEqual(state.report(for: "a")?.total.sessions, 0)
        XCTAssertFalse(state.isLoading(for: "a")); XCTAssertFalse(state.didFail(for: "a"))
    }
}
