import Foundation
import XCTest

// F3 restart and crash (your-day suite). A turn is mid-run (fake agent "slow-reply"), the app goes away, and the
// owner reopens it. Per agent (Claude, Codex) it asserts: the SAME session resumes (the fake agent's own log
// records the resumed spawn/turn and its session id), the transcript returns, the cut-off turn continues on its
// own after the 10-second Undo window (ChatUnplannedResume.swift, 656f51516), a turn that had finished is never
// resent, and an approval-pending turn is not continued.
//
// redControl: scripts/your-day-controls/restart-unplanned-resume.conf reverts 656f51516 in the working tree and
// runs testHardKill*; they must FAIL (without the commit a killed app only offers a manual banner).
final class F3RestartTests: YourDayTestCase {
    private let project = "soak-alpha"
    private let prompt = "please do the long thing"
    private let undoWindow: TimeInterval = 10
    private var app: YourDayApp!

    override func tearDown() {
        // Fake agents outlive a killed app by design. Kill only the pids THIS run's fake agent logged.
        if let app {
            for e in events() { if let pid = e["pid"] as? Int32 ?? (e["pid"] as? Int).map(Int32.init), pid > 1 { kill(pid, SIGKILL) } }
            app.quit()
        }
        super.tearDown()
    }

    // MARK: helpers

    private func events() -> [[String: Any]] {
        ((try? String(contentsOf: app.fakeAgentLog, encoding: .utf8)) ?? "").split(separator: "\n").compactMap {
            (try? JSONSerialization.jsonObject(with: Data($0.utf8))) as? [String: Any]
        }
    }
    private func turns() -> [[String: Any]] { events().filter { $0["event"] as? String == "turn" } }

    private func transcriptText(agent: String) -> String {
        let root = app.home.appendingPathComponent(agent == "claude" ? ".claude/projects" : ".codex/sessions")
        guard let en = FileManager.default.enumerator(at: root, includingPropertiesForKeys: nil) else { return "" }
        for case let u as URL in en where u.pathExtension == "jsonl" { return (try? String(contentsOf: u, encoding: .utf8)) ?? "" }
        return ""
    }

    private func wait(_ seconds: TimeInterval, _ what: String, _ cond: () -> Bool) {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline { if cond() { return }; Thread.sleep(forTimeInterval: 0.3) }
        XCTFail("timed out waiting for \(what)\n--- app state ---\n\((try? app.state()) ?? [:])\n--- fake agent log ---\n\(events())\n--- chat_events ---\n\((try? String(contentsOf: app.chatEventsLog, encoding: .utf8)) ?? "")")
    }

    /// Launch, send one message and wait until the fake agent is mid-turn (transcript has the prompt, no answer).
    private func startTurn(agent: String, script: String, name: String) throws -> String {
        app = try YourDayApp(name: name)
        app.extraEnvironment["FAKE_AGENT_SLOW_SECONDS"] = "150"   // far beyond any assertion window
        try app.launch()
        // The owner picks the agent in the pane's picker; that per-project choice persists, which is what makes the
        // relaunched app reopen THIS agent's lane (a lane created only through the registry is not reopened).
        try app.perform(.raw("setDefault", ["key": "commandem.chatAgent.\(project)", "value": agent]))
        try app.perform(.selectProject(project))
        let sent = try app.perform(.sendMessage(project: project, agent: agent, text: "fake:\(script) \(prompt)"), timeout: 90)
        XCTAssertTrue(sent.ok, "send failed: \(sent.detail)")
        wait(60, "the first turn to reach the fake \(agent)") { !turns().isEmpty }
        wait(20, "the fake \(agent) transcript to hold the prompt") { transcriptText(agent: agent).contains(prompt) }
        // The app must know the session (it persists the lane's session id on the `session` event) before the
        // app goes away; a kill inside that gap is a different, rarer failure than the one F3 guards.
        _ = try app.waitForState(timeout: 30) { st in
            ((st["chats"] as? [[String: Any]]) ?? []).contains { !(($0["session"] as? String) ?? "").isEmpty && ($0["session"] as? String) != "none" }
        }
        Thread.sleep(forTimeInterval: 3)   // let the lane's prefs and process ledger reach disk
        let sid = turns().first?["session"] as? String ?? ""
        XCTAssertFalse(sid.isEmpty)
        return sid
    }

    private func restart(hard: Bool) throws {
        if hard { try app.killHard(); return }
        // The planned relaunch first stops the running chat (bounded wait), so the app exits later than the 60 s
        // YourDayApp.relaunchPlanned allows; the same hook action, a longer wait for the exit.
        let r = try app.perform(.raw("relaunchPlanned"), timeout: 15)
        guard r.ok else { throw YourDayError.setup("relaunch refused: \(r.detail)") }
        let deadline = Date().addingTimeInterval(240)
        while app.process?.isRunning == true, Date() < deadline { Thread.sleep(forTimeInterval: 0.5) }
        guard app.process?.isRunning != true else { throw YourDayError.timeout("app did not exit for the planned relaunch") }
        try app.launch()
    }

    /// The cut-off turn continues by itself: a second turn on the SAME session, claude via --resume, codex via
    /// `exec resume`; the transcript still holds the first turn; the chat shows it again.
    private func assertContinuedOnItsOwn(agent: String, session sid: String) throws {
        wait(undoWindow + 90, "a second turn (auto-continue)") { turns().count >= 2 }
        let second = turns().dropFirst().first ?? [:]
        XCTAssertEqual(second["session"] as? String, sid, "continued on a different session")
        // Claude: a resumed spawn on the session. Codex (app-server transport): the second turn runs on the same
        // thread id, which only a thread/resume can produce (the fake logs resumed=false for that transport).
        let resumed = agent == "claude"
            ? events().contains { ($0["event"] as? String) == "spawn" && ($0["resumed"] as? Bool) == true && ($0["session"] as? String) == sid }
            : turns().count >= 2 && (turns()[1]["session"] as? String) == sid
        XCTAssertTrue(resumed, "no resumption of session \(sid): \(events())")
        XCTAssertTrue(transcriptText(agent: agent).contains(prompt), "transcript lost the first turn")
        // The continuation is visible in the chat (its reply arrives and the spinner stops). KNOWN GAP, recorded
        // not hidden: the replayed first turn is NOT asserted in the pane, because the harness's history reader
        // fails here (HISTORY-INITIAL-FAILED source_scope_unavailable under the private HOME); that is F5's flow.
        // "The transcript returns" is therefore asserted on the provider transcript the resume reads.
        _ = try app.waitForState(timeout: 60) { st in
            ((st["chats"] as? [[String: Any]]) ?? []).contains { c in
                (c["busy"] as? Bool) == false && ((c["messages"] as? [[String: Any]]) ?? []).contains {
                    (($0["text"] as? String) ?? "").contains("FAKE-\(agent) reply")
                }
            }
        }
    }

    private func record(_ flow: String, _ body: () throws -> Void) throws {
        do { try body(); YourDayReport.record(flow: flow, pass: true, evidence: ["fake agent turns: \(turns().count)"]) }
        catch { YourDayReport.record(flow: flow, pass: false, evidence: [], failure: "\(error)"); throw error }
    }

    // MARK: (a) planned relaunch (the real Relaunch-to-update path)

    func testPlannedRelaunchContinuesClaude() throws {
        try record("f3-planned-claude") {
            let sid = try startTurn(agent: "claude", script: "slow-reply", name: "f3-pc")
            try restart(hard: false)
            try assertContinuedOnItsOwn(agent: "claude", session: sid)
        }
    }
    func testPlannedRelaunchContinuesCodex() throws {
        try record("f3-planned-codex") {
            let sid = try startTurn(agent: "codex", script: "slow-reply", name: "f3-px")
            try restart(hard: false)
            try assertContinuedOnItsOwn(agent: "codex", session: sid)
        }
    }

    // MARK: (b) kill -9 of the app under test (the harness kills only the pid it launched)

    func testHardKillContinuesClaude() throws {
        try record("f3-hardkill-claude") {
            let sid = try startTurn(agent: "claude", script: "slow-reply", name: "f3-hc")
            try restart(hard: true)
            try assertContinuedOnItsOwn(agent: "claude", session: sid)
            XCTAssertTrue(((try? String(contentsOf: app.chatEventsLog, encoding: .utf8)) ?? "").contains("UNPLANNED-RESUME"),
                          "the unplanned path never decided")
        }
    }
    func testHardKillContinuesCodex() throws {
        try record("f3-hardkill-codex") {
            let sid = try startTurn(agent: "codex", script: "slow-reply", name: "f3-hx")
            try restart(hard: true)
            try assertContinuedOnItsOwn(agent: "codex", session: sid)
        }
    }

    // MARK: a finished turn is never resent

    private func finishedTurnNotResent(agent: String, hard: Bool) throws {
        let sid = try startTurn(agent: agent, script: "reply", name: "f3-fin-\(agent)-\(hard)")
        _ = sid
        _ = try app.waitForState(timeout: 45) { st in
            ((st["chats"] as? [[String: Any]]) ?? []).contains { c in
                (c["busy"] as? Bool) == false && ((c["messages"] as? [[String: Any]]) ?? []).contains { (($0["text"] as? String) ?? "").contains("FAKE-\(agent) reply") }
            }
        }
        try restart(hard: hard)
        Thread.sleep(forTimeInterval: undoWindow + 20)
        XCTAssertEqual(turns().count, 1, "\(agent) hard=\(hard): a finished turn was resent: \(turns())")
        app.quit()
    }
    func testFinishedTurnIsNeverResent() throws {
        try record("f3-finished-not-resent") {
            for agent in ["claude", "codex"] { for hard in [false, true] { try finishedTurnNotResent(agent: agent, hard: hard) } }
        }
    }

    // MARK: an approval-pending turn is not continued
    // The durable mark the app writes when an approval card opens is unit-tested (UnplannedResumeTests
    // .testChatWritesApprovalAndStopMarks). Here it is set through the hook into the run's throwaway prefs while
    // the turn is mid-run, so the restart sees exactly what an open card would have left; real card production
    // belongs to F4's tool-calls script.
    func testApprovalPendingTurnIsNotContinued() throws {
        try record("f3-approval-not-continued") {
            _ = try startTurn(agent: "claude", script: "slow-reply", name: "f3-appr")
            try app.perform(.raw("setDefault", ["key": "commandem.chatTurnGuard.\(project)\u{1}agent:claude", "value": "approval"]))
            try restart(hard: true)
            Thread.sleep(forTimeInterval: undoWindow + 25)
            XCTAssertEqual(turns().count, 1, "an approval-pending turn was continued: \(turns())")
            let log = (try? String(contentsOf: app.chatEventsLog, encoding: .utf8)) ?? ""
            XCTAssertTrue(log.contains("approvalPending"), "the decision was not the approval skip:\n\(log)")
        }
    }
}
