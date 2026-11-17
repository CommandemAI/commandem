import XCTest
@testable import CommandemMenuBar

/// Existing-API receivers only: real decoded wire timestamp, no missing helper,
/// no provider, subprocess, timer, window, default preference suite, or live state.
@MainActor
final class MascotFailureFreshnessTests: XCTestCase {
    private let now = Date(timeIntervalSince1970: 1_800_000_000)
    private var defaults: UserDefaults!
    private var previousDefaults: UserDefaults?
    private var previousKnownProjects = Set<String>()
    private var suite = ""

    override func setUp() {
        super.setUp()
        suite = "MascotFailureFreshnessTests.\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
        previousDefaults = TestPrefsOverride.active
        previousKnownProjects = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
    }
    override func tearDown() {
        TranscriptDoc.knownProjectNames = previousKnownProjects
        TestPrefsOverride.active = previousDefaults
        defaults.removePersistentDomain(forName: suite)
        defaults = nil
        super.tearDown()
    }
    private func project(_ name: String, bucket: String = "quiet",
                         phase: String? = nil, age: TimeInterval? = nil,
                         literalTimestamp: String? = nil, waiting: Bool = false) throws -> CommandemProject {
        var row: [String: Any] = ["name": name, "working_dir": "/tmp/mascot-owned/\(name)",
                                  "bucket": bucket, "chat_waiting_input": waiting]
        if let phase {
            var agent: [String: Any] = ["phase": phase, "task": "owned fake task", "run_id": "owned-\(name)"]
            if let literalTimestamp { agent["updated_at"] = literalTimestamp }
            else if let age { agent["updated_at"] = ISO8601DateFormatter().string(from: now.addingTimeInterval(-age)) }
            row["agent"] = agent
        }
        return try JSONDecoder().decode(CommandemProject.self,
                                        from: JSONSerialization.data(withJSONObject: row))
    }
    private func model(_ projects: [CommandemProject]) -> CommandemModel {
        let center = NotificationCenterStore(defaults: defaults)
        center.loading = false
        let model = CommandemModel(notificationCenter: center, synchronizeManifestPreferences: false)
        model.streamConnected = true
        model.projects = projects
        return model
    }
    private func working() throws -> CommandemProject { try project("busy", bucket: "active") }

    func testFreshFailureStillOutranksWorking() throws {
        let m = model([try working(), try project("failed", phase: "failed", age: 599)])
        XCTAssertEqual(bearMood(m, now: now), .failed(1))
    }
    func testFailureAgesOutAtStrictTenMinuteBoundaryWithoutChangingCounts() throws {
        let m = model([try working(), try project("failed", phase: "failed", age: 599)])
        let beforeProjects = m.projects
        let beforeCount = m.notificationCount
        let beforeAttention = m.attentionNames
        let beforeNeedsYouCount = m.needsYouBadgeCount
        XCTAssertEqual(bearMood(m, now: now), .failed(1))
        XCTAssertEqual(bearMood(m, now: now.addingTimeInterval(1)), .working)
        XCTAssertEqual(m.projects, beforeProjects)
        XCTAssertEqual(m.notificationCount, beforeCount)
        XCTAssertEqual(m.attentionNames, beforeAttention)
        XCTAssertEqual(m.needsYouBadgeCount, beforeNeedsYouCount)
    }
    func testAncientResearchFailureDoesNotPinWorkingMood() throws {
        let m = model([try working(), try project("research-fixture", phase: "failed", age: 86_400)])
        XCTAssertEqual(bearMood(m, now: now), .working)
    }
    func testUnstampedFailureIsNotEvidenceOfFreshness() throws {
        let m = model([try working(), try project("legacy", phase: "failed")])
        XCTAssertEqual(bearMood(m, now: now), .working)
    }
    func testInvalidZeroAndFutureTimestampsDoNotCountAsFresh() throws {
        for literal in ["not-a-date", "0001-01-01T00:00:00Z", "2035-01-01T00:00:00Z"] {
            let m = model([try working(), try project("untrusted", phase: "failed", literalTimestamp: literal)])
            XCTAssertEqual(bearMood(m, now: now), .working, literal)
        }
    }
    func testFailedCountIncludesOnlyTheFreshSubset() throws {
        let m = model([try project("fresh", phase: "failed", age: 30),
                       try project("stale", phase: "failed", age: 600)])
        XCTAssertEqual(bearMood(m, now: now), .failed(1))
    }
    func testApprovalsOutrankFreshFailureAndWaiting() throws {
        let m = model([try project("fresh", phase: "failed", age: 30),
                       try project("question", waiting: true)])
        m.pendingApprovals = [ApprovalItem(id: "owned-gate", project: "question", tool: "fake", preview: "owned")]
        XCTAssertEqual(bearMood(m, now: now), .approvals(1))
    }
    func testWaitingInputOutranksFreshFailure() throws {
        let m = model([try project("fresh", phase: "failed", age: 30),
                       try project("question", waiting: true)])
        XCTAssertEqual(bearMood(m, now: now), .waitingInput)
    }
    func testWorkingOutranksGenericAttentionWithoutChangingAttentionBadgeInputs() throws {
        let m = model([try working(), try project("review", bucket: "attention")])
        let before = m.notificationCount
        XCTAssertEqual(bearMood(m, now: now), .working)
        XCTAssertEqual(m.attentionProjects.map(\.name), ["review"])
        XCTAssertEqual(m.notificationCount, before)
    }
    func testGenericAttentionOutranksProudAndProudOutranksQuiet() throws {
        let done = try project("done", phase: "done", age: 30)
        XCTAssertEqual(bearMood(model([done, try project("review", bucket: "attention")]), now: now), .attention(1))
        XCTAssertEqual(bearMood(model([done]), now: now), .proud)
        XCTAssertEqual(bearMood(model([]), now: now), .quiet)
    }
    func testEstablishedOfflineDebounceStillOverridesStandingMood() throws {
        let m = model([try project("fresh", phase: "failed", age: 30)])
        m.streamConnected = false
        let disconnected = try XCTUnwrap(m.streamDisconnectedAt)
        XCTAssertEqual(bearMood(m, now: disconnected.addingTimeInterval(16)), .offline)
    }
}
