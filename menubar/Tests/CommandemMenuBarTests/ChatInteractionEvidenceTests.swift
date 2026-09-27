import XCTest
@testable import CommandemMenuBar

/// Mission 602 chat family: the emit calls in CommandemChat.swift write
/// content-free lifecycle stages through InteractionEventJournal. These
/// tests drive real seams (a limit error, sends, reconcile) against a temp
/// journal -- never the real support-dir file -- and read the rows back.
@MainActor
final class ChatInteractionEvidenceTests: XCTestCase {
    private var journal: URL!

    override func setUp() {
        super.setUp()
        journal = FileManager.default.temporaryDirectory
            .appendingPathComponent("evidence-\(UUID().uuidString).jsonl")
        InteractionEventJournal.pathOverride = journal
        InteractionEventJournal.resetForTesting()
    }
    override func tearDown() {
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = nil
        try? FileManager.default.removeItem(at: journal)
        super.tearDown()
    }

    private func rows() -> [[String: Any]] {
        InteractionEventJournal.flushForTesting()
        let text = (try? String(contentsOf: journal, encoding: .utf8)) ?? ""
        return text.split(separator: "\n").compactMap {
            (try? JSONSerialization.jsonObject(with: Data($0.utf8))) as? [String: Any]
        }
    }
    private func limitError() -> Data {
        Data(#"{"event":"error","message":"You've hit your session limit · resets 1am (America/New_York)"}"#.utf8)
    }
    private func chat(project: String = "evidence-proj") -> CommandemChat {
        let c = CommandemChat()
        c.registryProject = project
        c.registryPreferenceKey = project
        c.setLastStartArgsForTesting(commandemPath: nil, project: project, agent: "claude")
        return c
    }

    func testAHeldSendRecordsEligibleThenHeldWithOneStableTurnID() {
        let c = chat()
        c.handle(limitError())
        c.send("first while held")
        let r = rows()
        let stages = r.map { $0["stage"] as? String ?? "" }
        XCTAssertEqual(stages, ["eligible", "held"], "\(r)")
        let ids = Set(r.compactMap { $0["event_id"] as? String })
        XCTAssertEqual(ids.count, 1, "one stable id per turn")
        XCTAssertEqual(r.first?["turn_id"] as? String, r.first?["event_id"] as? String)
        XCTAssertEqual(r.last?["outcome"] as? String, "limit")
        XCTAssertEqual(r.first?["source"] as? String, "composer")
        XCTAssertEqual(r.first?["surface"] as? String, "chat")
        XCTAssertEqual(r.first?["project_id"] as? String, "evidence-proj")
        XCTAssertEqual(r.first?["redaction"] as? String, "content-free")
        for row in r { XCTAssertNil(row["text"]); XCTAssertNil(row["message"]) }
    }

    func testProjectNamesWithSpacesBecomeTokens() {
        let c = chat(project: "My Project Name")
        c.handle(limitError())
        c.send("x")
        XCTAssertEqual(rows().first?["project_id"] as? String, "My_Project_Name",
                       "a name with spaces would be rejected by the token validator; it must be tokenized, not dropped")
    }

    func testRetryOfAHeldTurnKeepsTheIDAndIncrementsAttempt() throws {
        let c = chat()
        // A known launch path lets the re-send take the respawn branch (as a
        // real pane would) instead of dying at the no-stdin guard.
        c.setLastStartArgsForTesting(commandemPath: "/usr/bin/false", project: "evidence-proj", agent: "claude")
        c.handle(limitError())
        c.send("held one")
        // Release with dispatch: with no live proxy the release re-spawns the
        // session and the `ready` drain delivers the held sends (the real
        // path), each re-entering send() as attempt 2 with the same turn id.
        c.setSessionIDForTesting("sess-1")
        c.releaseQuotaHold(dispatch: true)
        c.handle(Data(#"{"event":"ready"}"#.utf8))
        // The re-send passes through the (async) tier-routing decision before
        // it re-queues; wait for that row rather than reading too early.
        var r = rows()
        let deadline = Date().addingTimeInterval(5)
        while !r.contains(where: { ($0["stage"] as? String) == "queued" && ($0["attempt"] as? Int) == 2 }),
              Date() < deadline {
            RunLoop.main.run(until: Date().addingTimeInterval(0.05))
            r = rows()
        }
        let byStage = r.map { ($0["stage"] as? String ?? "", $0["attempt"] as? Int ?? 0) }
        XCTAssertTrue(byStage.contains { $0 == ("retried", 2) }, "\(byStage)")
        let turnRows = r.filter { $0["turn_id"] != nil }
        let ids = Set(turnRows.compactMap { $0["event_id"] as? String })
        XCTAssertEqual(ids.count, 1, "the retry keeps the turn's id: \(ids)")
        let retried = try XCTUnwrap(r.first { ($0["stage"] as? String) == "retried" })
        XCTAssertEqual(retried["parent_event_id"] as? String, retried["event_id"] as? String)
        XCTAssertTrue(byStage.contains { $0 == ("queued", 2) }, "the re-sent turn re-enters as attempt 2: \(byStage)")
        XCTAssertTrue(r.contains { ($0["stage"] as? String) == "provider_ready" })
    }

    func testHistoryReconcileRecordsCountsOnly() {
        let c = chat()
        c.testSetMessages((0..<5).map { CommandemChat.ChatMessage(role: $0 % 2 == 0 ? "user" : "assistant", text: "m\($0)") })
        c.setSessionIDForTesting("sess-live")
        c.testPrepareForStart(resume: "sess-live", fork: false)
        c.setSessionIDForTesting("sess-new")
        c.setHistoryBufferForTesting([CommandemChat.ChatMessage(role: "user", text: "tail")])
        c.reconcileHistoryForTesting()
        let h = rows().filter { ($0["stage"] as? String) == "history" }
        XCTAssertEqual(h.count, 1)
        XCTAssertEqual(h.first?["outcome"] as? String, "kept_continue")
        XCTAssertEqual(h.first?["preload_count"] as? Int, 5)
        XCTAssertEqual(h.first?["replay_count"] as? Int, 1)
        XCTAssertEqual(h.first?["kept_count"] as? Int, 5)
        XCTAssertNil(h.first?["turn_id"])
    }

    func testIncognitoWritesNothing() {
        let c = chat()
        c.incognitoActive = true
        c.handle(limitError())
        c.send("private")
        XCTAssertTrue(rows().isEmpty)
        XCTAssertFalse(FileManager.default.fileExists(atPath: journal.path))
    }

    func testDuplicateStagesAreNotDoubleCounted() {
        let c = chat()
        c.handle(limitError())
        c.send("once")
        c.send("twice")  // a second turn: its own id
        let r = rows()
        XCTAssertEqual(r.filter { ($0["stage"] as? String) == "eligible" }.count, 2)
        XCTAssertEqual(Set(r.compactMap { $0["event_id"] as? String }).count, 2)
    }
}
