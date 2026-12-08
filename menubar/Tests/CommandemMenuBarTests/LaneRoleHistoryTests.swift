import XCTest
@testable import CommandemMenuBar

/// The app tells a resumed chat process which lane role its session last ran
/// under, so the Go proxy can restart with a brief after a role handoff. Host
/// test: no window, a throwaway defaults suite.
final class LaneRoleHistoryTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!

    override func setUp() {
        suite = "LaneRoleHistoryTests-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suite)
    }

    private func prior(resume: String?, current: String) -> String? {
        var env = [LaneRoleHistory.priorEnvKey: "stale"]
        LaneRoleHistory.exportPrior(into: &env, resume: resume, currentRole: current, defaults: defaults)
        return env[LaneRoleHistory.priorEnvKey]
    }

    func testSessionThatRanAsCoordinatorResumedAsAdmiralGetsCoordinator() {
        LaneRoleHistory.record(sessionID: "s1", role: "coordinator", defaults: defaults)
        XCTAssertEqual(prior(resume: "s1", current: "admiral"), "coordinator")
    }

    func testUnchangedRoleStillExportsTheSameValue() {
        LaneRoleHistory.record(sessionID: "s1", role: "coordinator", defaults: defaults)
        XCTAssertEqual(prior(resume: "s1", current: "coordinator"), "coordinator")
    }

    func testFreshOrUnknownSessionGetsNoneAndStaleValueIsRemoved() {
        LaneRoleHistory.record(sessionID: "s1", role: "coordinator", defaults: defaults)
        XCTAssertNil(prior(resume: nil, current: "admiral"), "a fresh session exports none")
        XCTAssertNil(prior(resume: "", current: "admiral"))
        XCTAssertNil(prior(resume: "never-seen", current: "admiral"), "an unrecorded session has no prior")
    }

    func testOrdinaryLaneHistory() {
        LaneRoleHistory.record(sessionID: "s2", role: "", defaults: defaults)
        XCTAssertNil(prior(resume: "s2", current: ""), "an ordinary lane resumed as ordinary exports none")
        XCTAssertEqual(prior(resume: "s2", current: "coordinator"), "worker", "an ordinary lane given a role was a worker")
        LaneRoleHistory.record(sessionID: "s3", role: "coordinator", defaults: defaults)
        XCTAssertEqual(prior(resume: "s3", current: ""), "coordinator", "a dropped role is a change")
    }

    func testRecordingTheLatestRoleOverwrites() {
        LaneRoleHistory.record(sessionID: "s1", role: "coordinator", defaults: defaults)
        LaneRoleHistory.record(sessionID: "s1", role: "admiral", defaults: defaults)
        XCTAssertEqual(prior(resume: "s1", current: "admiral"), "admiral")
    }

    @MainActor
    func testCurrentRoleOfAnOrdinaryChatIsEmpty() {
        XCTAssertEqual(LaneRoleHistory.currentRole(namespace: "OrdinaryChat-\(UUID().uuidString)"), "")
    }
}
