import XCTest
@testable import CommandemMenuBar

final class MissionDoneEvidenceTests: XCTestCase {
    private let ref = "P@m-12345678"
    private func data(state: String, source: String = "outcome_gate", ref: String = "P@m-12345678") -> DebriefData? {
        DebriefDoc.decode(Data("{\"debrief\":{\"mission_ref\":\"\(ref)\",\"gate\":{\"state\":\"\(state)\",\"source\":\"\(source)\"}}}".utf8))
    }
    func testPassedOutcomeGateDoesNotPrompt() {
        XCTAssertFalse(MissionDoneEvidence.verdict(data(state: "passed"), missionRef: ref).needsPrompt)
    }
    func testNoGatePromptsWithReason() {
        let v = MissionDoneEvidence.verdict(data(state: "none"), missionRef: ref)
        XCTAssertEqual(v, .noGate); XCTAssertTrue(v.needsPrompt)
    }
    func testFailedGatePromptsWithReason() {
        let v = MissionDoneEvidence.verdict(data(state: "failed"), missionRef: ref)
        XCTAssertEqual(v, .failed); XCTAssertTrue(v.needsPrompt)
    }
    func testUnknownNeverPasses() {
        for d in [nil, data(state: "unknown"), data(state: "future")] {
            XCTAssertEqual(MissionDoneEvidence.verdict(d, missionRef: ref), .unknown)
            XCTAssertTrue(MissionDoneEvidence.verdict(d, missionRef: ref).needsPrompt)
        }
    }
    func testWrongMissionReceiptNeverCounts() {
        XCTAssertTrue(MissionDoneEvidence.verdict(data(state: "passed", ref: "Other@m-12345678"), missionRef: ref).needsPrompt)
    }
    func testOwnCheckAndVacuousAreUnverified() {
        XCTAssertEqual(MissionDoneEvidence.verdict(data(state: "passed", source: "verify"), missionRef: ref), .unverified)
        XCTAssertEqual(MissionDoneEvidence.verdict(data(state: "vacuous"), missionRef: ref), .unverified)
    }
    @MainActor
    func testDecisionReadsOnceAndOnlyPromptsWithoutPass() async {
        for verdict: MissionDoneEvidence.Verdict in [.passed, .noGate, .failed, .unverified, .unknown] {
            var reads = 0, prompts = 0
            let allowed = await MissionDoneEvidence.allow(readEvidence: {
                reads += 1; return verdict
            }, confirm: { received in
                prompts += 1; XCTAssertEqual(received, verdict); return false
            })
            XCTAssertEqual(reads, 1)
            XCTAssertEqual(prompts, verdict == .passed ? 0 : 1)
            XCTAssertEqual(allowed, verdict == .passed)
        }
        let override = await MissionDoneEvidence.allow(readEvidence: { .unknown }, confirm: { _ in true })
        XCTAssertTrue(override)
    }

    @MainActor
    func testNativeAlertStatesTheEvidenceAndOffersOverrideAndCancel() {
        let alert = MissionDoneEvidence.makeAlert(.unknown)
        XCTAssertEqual(alert.messageText, "No passed check is recorded for this Mission.")
        XCTAssertEqual(alert.informativeText, "The evidence could not be read.")
        XCTAssertEqual(alert.buttons.map(\.title), ["Mark done anyway", "Cancel"])
    }

    func testNewestExactMissionRunWinsOverOlderPassAndWrongMission() throws {
        let runs = try JSONDecoder().decode([MissionDoneEvidence.Run].self, from: Data(#"""
        [
            {"run_id":"old-pass","mission_ref":"P@m-12345678","enqueued_at":"2026-11-01T01:00:00Z"},
            {"run_id":"latest-fail","mission_ref":"P@m-12345678","enqueued_at":"2026-11-02T01:00:00Z"},
            {"run_id":"wrong-pass","mission_ref":"Other@m-12345678","enqueued_at":"2026-11-03T01:00:00Z"}
        ]
        """#.utf8))
        XCTAssertEqual(try MissionDoneEvidence.newestRun(runs, missionRef: ref), "latest-fail")
    }

    func testMissingAndCorruptIndexesStayDistinct() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        XCTAssertNil(try MissionDoneEvidence.newestRun(in: dir, missionRef: ref))
        try Data("bad".utf8).write(to: dir.appendingPathComponent("receipts.jsonl"))
        XCTAssertThrowsError(try MissionDoneEvidence.newestRun(in: dir, missionRef: ref))
    }

    func testArchivedReceiptSegmentsAreReadAndCorruptOnesSkippedUnmodified() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        try Data(#"{"run_id":"archived-run","mission_ref":"P@m-12345678","finished_at":"2026-11-01T01:00:00Z"}"#.utf8 + [10])
            .write(to: dir.appendingPathComponent("receipts.jsonl.archive-20261112T121901.974854000-1"))
        let bad = Data("not json\n".utf8)
        try bad.write(to: dir.appendingPathComponent("receipts.jsonl.archive-20261101T000000.000000000-2"))
        XCTAssertEqual(try MissionDoneEvidence.newestRun(in: dir, missionRef: ref), "archived-run")
        XCTAssertEqual(try Data(contentsOf: dir.appendingPathComponent("receipts.jsonl.archive-20261101T000000.000000000-2")), bad)
    }

    func testDoneWritePinsTheCheckedMission() {
        let args = ["roadmap", "P", "--set", "1", "--status", "done"]
        XCTAssertEqual(MissionDoneEvidence.guarded(args, missionID: "m-12345678"), args + ["--expect-id", "m-12345678"])
    }

    func testReceiptFinishCannotOutrankAFullRunByIncomparableStartTime() throws {
        let runs = try JSONDecoder().decode([MissionDoneEvidence.Run].self, from: Data(#"""
        [
            {"run_id":"new-run","mission_ref":"P@m-12345678","enqueued_at":"2026-11-02T02:00:00Z","ended_at":"2026-11-02T04:00:00Z"},
            {"run_id":"legacy-receipt","mission_ref":"P@m-12345678","finished_at":"2026-11-02T03:00:00Z"}
        ]
        """#.utf8))
        // The receipt may describe a long older run. Start order is unknown.
        XCTAssertThrowsError(try MissionDoneEvidence.newestRun(runs, missionRef: ref))
        var earlier = runs
        earlier[1].finished_at = "2026-11-02T01:00:00Z"
        XCTAssertEqual(try MissionDoneEvidence.newestRun(earlier, missionRef: ref), "new-run")
    }

}
