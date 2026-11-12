import XCTest
@testable import CommandemMenuBar

final class PlanScenarioTests: XCTestCase {
    private func mission(title: String = "Ship", priority: Int? = nil) -> CommandemRoadmapBoard.Mission {
        .init(project: "App", workingDir: "/tmp/App", missionID: "m-12345678",
              index: 4, title: title, status: "next", note: nil, issue: nil,
              tasksDone: nil, tasksTotal: nil, due: nil, priority: priority)
    }

    func testRestagingPreservesBaselineAndProjectionDoesNotMutateCanonical() throws {
        let canonical = mission(priority: 2)
        var doc = PlanScenarioDocument()
        doc.stage(.priority(1), for: canonical)
        let projected = try XCTUnwrap(doc.projecting([canonical]).first)
        doc.stage(.priority(3), for: projected)

        XCTAssertEqual(doc.changes.count, 1)
        XCTAssertEqual(doc.changes[0].before, .integer(2))
        XCTAssertEqual(doc.changes[0].after, .integer(3))
        XCTAssertEqual(doc.projecting([canonical]).first?.priority, 3)
        XCTAssertEqual(canonical.priority, 2)
    }

    func testReturningToBaselineRemovesStagedChange() {
        let canonical = mission(priority: 2)
        var doc = PlanScenarioDocument()
        doc.stage(.priority(1), for: canonical)
        doc.stage(.priority(2), for: doc.projecting([canonical])[0])
        XCTAssertTrue(doc.changes.isEmpty)
    }

    func testMissionWithoutDurableIDCannotClaimAChangeWasStaged() {
        let legacy = CommandemRoadmapBoard.Mission(
            project: "App", workingDir: "/tmp/App", index: 4,
            title: "Ship", status: "next", note: nil, issue: nil,
            tasksDone: nil, tasksTotal: nil, due: nil)
        var doc = PlanScenarioDocument()

        XCTAssertEqual(doc.stage(.priority(1), for: legacy), .unsupported)
        XCTAssertTrue(doc.changes.isEmpty)
    }

    func testReviewDistinguishesReadyAppliedConflictAndMissing() {
        let canonical = mission(title: "Ship")
        var doc = PlanScenarioDocument()
        doc.stage(.title("Release"), for: canonical)

        XCTAssertEqual(doc.reviews(against: [canonical]).first?.state, .ready)
        XCTAssertEqual(doc.reviews(against: [mission(title: "Release")]).first?.state, .alreadyApplied)
        XCTAssertEqual(doc.reviews(against: [mission(title: "Renamed elsewhere")]).first?.state, .conflict)
        XCTAssertEqual(doc.reviews(against: []).first?.state, .missing)
    }

    func testStoreRoundTripsAtMode0600() throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("plan-scenario-tests-\(UUID().uuidString)")
        let url = root.appendingPathComponent("plan-scenario.json")
        defer { try? FileManager.default.removeItem(at: root) }
        var doc = PlanScenarioDocument()
        doc.stage(.dependencies(["Core@m-abcdef12"]), for: mission())

        try PlanScenarioStore.save(doc, to: url)

        XCTAssertEqual(try PlanScenarioStore.load(from: url), doc)
        let attrs = try FileManager.default.attributesOfItem(atPath: url.path)
        XCTAssertEqual((attrs[.posixPermissions] as? NSNumber)?.intValue, 0o600)
    }

    func testMissingStoreIsEmptyButCorruptStoreIsReported() throws {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("plan-scenario-tests-\(UUID().uuidString)")
        let url = root.appendingPathComponent("plan-scenario.json")
        defer { try? FileManager.default.removeItem(at: root) }

        XCTAssertEqual(try PlanScenarioStore.load(from: url), PlanScenarioDocument())
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        try Data("not-json".utf8).write(to: url)
        XCTAssertThrowsError(try PlanScenarioStore.load(from: url))
    }

    func testApplyLedgerKeepsBlockedDraftAndBuildsExactUndo() {
        let canonical = mission(title: "Ship", priority: 2)
        var doc = PlanScenarioDocument()
        doc.stage(.title("Release"), for: canonical)
        doc.stage(.priority(1), for: canonical)
        let title = doc.changes.first { $0.field == .title }!
        let priorityID = doc.changes.first { $0.field == .priority }!.id

        doc.recordApply(applied: [title], alreadyAppliedIDs: [])

        XCTAssertEqual(doc.changes.map(\.id), [priorityID])
        XCTAssertEqual(doc.undo, [title.reversed()])
        doc.recordUndo(restoredIDs: [title.id])
        XCTAssertTrue(doc.undo.isEmpty)
    }
    func testPartialSourceBannerUsesPlainSeparatorAndPreservesEveryFailure() {
        let errors = ["usage": "unavailable", "inbox": "timed out"]
        let text = RoadmapBoardView.partialSourceMessage(errors)
        XCTAssertEqual(text, "Plan is partial: inbox: timed out · usage: unavailable")
        XCTAssertFalse(text.contains("—"))
        XCTAssertEqual(RoadmapBoardView.partialSourceMessage(["inbox": "timed out"]),
                       "Plan is partial: inbox: timed out")
    }

}
