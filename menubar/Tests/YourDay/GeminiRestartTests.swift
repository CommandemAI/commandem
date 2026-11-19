import Foundation
import XCTest

/// A Gemini turn that was cut off by a hard kill continues by itself after the app is reopened, and a
/// Gemini turn that had already finished is never sent again. The treatment is Gemini's own saved session
/// (test/fakeagents/gemini writes the user record at turn start and the model record only at turn end), so
/// the app's restart probe reads exactly what the real CLI would leave behind.
final class GeminiRestartTests: YourDayTestCase {
    private func fakeTurns(_ app: YourDayApp) -> [[String: Any]] {
        ((try? String(contentsOf: app.fakeAgentLog)) ?? "").split(separator: "\n").compactMap {
            try? JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any]
        }.filter { ($0["agent"] as? String) == "gemini" && ($0["event"] as? String) == "turn" }
    }

    private func waitForTurns(_ app: YourDayApp, count: Int, timeout: TimeInterval) throws -> [[String: Any]] {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            let turns = fakeTurns(app)
            if turns.count >= count { return turns }
            Thread.sleep(forTimeInterval: 0.5)
        }
        throw YourDayError.setup("fake gemini recorded \(fakeTurns(app).count) turns, wanted \(count)")
    }

    /// Orphaned fake processes outlive a killed app; end only the ones this run started.
    private func endFakes(_ turns: [[String: Any]]) {
        for pid in turns.compactMap({ $0["pid"] as? Int }) where pid > 1 { kill(pid_t(pid), SIGTERM) }
    }

    func testCutOffGeminiTurnContinuesAfterHardKill() throws {
        var evidence: [String] = []
        let app = try YourDayApp(name: "gemini-restart")
        app.extraEnvironment["FAKE_AGENT_SLOW_SECONDS"] = "300"
        defer { app.quit() }
        var turns: [[String: Any]] = []
        defer { endFakes(turns) }
        do {
            try app.launch()
            // The pane reopens on the project's chosen agent, so a restart brings the Gemini lane back.
            XCTAssertTrue(try app.perform(.raw("setDefault", ["key": "commandem.chatAgent.soak-alpha", "value": "gemini"])).ok)
            try app.perform(.selectProject("soak-alpha"))
            let offset = app.logOffset
            XCTAssertTrue(try app.perform(.sendMessage(project: "soak-alpha", agent: "gemini",
                                                       text: "fake:slow-reply keep working")).ok)
            let first = try waitForTurns(app, count: 1, timeout: 30)
            let session = try XCTUnwrap(first[0]["session"] as? String)
            // The app learns the session ID a moment after the CLI starts the turn. Killing before that proves
            // nothing about restart (there is no ID to continue), so wait until the app holds it.
            _ = try app.waitForState(timeout: 30) { st in
                ((st["chats"] as? [[String: Any]]) ?? []).contains {
                    ($0["project"] as? String) == "soak-alpha" && ($0["session"] as? String) == session
                }
            }
            evidence.append("first turn running, session \(session) (treatment delivered)")
            try app.killHard()
            let line = try app.waitFor(logLine: "UNPLANNED-RESUME", timeout: 60, since: offset)
            XCTAssertTrue(line.contains("agent=gemini") && line.contains("state=cutOff"), "wrong verdict: \(line)")
            evidence.append("restart verdict: \(line)")
            turns = try waitForTurns(app, count: 2, timeout: 90)
            XCTAssertEqual(turns[1]["session"] as? String, session, "the continuation must resume the same session")
            XCTAssertEqual(turns[1]["resumed"] as? Bool, true)
            evidence.append("continuation resumed session \(session) once")
            YourDayReport.record(flow: "gemini-restart-continues", pass: true, evidence: evidence)
        } catch {
            YourDayReport.record(flow: "gemini-restart-continues", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }

    /// The opposite case, so the flow can fail: a turn that finished must not be sent again.
    func testFinishedGeminiTurnIsNotResentAfterHardKill() throws {
        var evidence: [String] = []
        let app = try YourDayApp(name: "gemini-finished")
        defer { app.quit() }
        do {
            try app.launch()
            XCTAssertTrue(try app.perform(.raw("setDefault", ["key": "commandem.chatAgent.soak-alpha", "value": "gemini"])).ok)
            try app.perform(.selectProject("soak-alpha"))
            XCTAssertTrue(try app.perform(.sendMessage(project: "soak-alpha", agent: "gemini", text: "all done please")).ok)
            _ = try app.waitForState(timeout: 45) { st in
                ((st["chats"] as? [[String: Any]]) ?? []).contains {
                    ($0["project"] as? String) == "soak-alpha"
                        && (($0["messages"] as? [[String: Any]]) ?? []).contains { (($0["text"] as? String) ?? "").contains("FAKE-gemini reply") }
                }
            }
            XCTAssertEqual(fakeTurns(app).count, 1)
            evidence.append("one finished turn recorded")
            try app.killHard()
            // Past the undo window plus margin; a wrongly resent turn would show here.
            Thread.sleep(forTimeInterval: 25)
            let turns = fakeTurns(app)
            XCTAssertEqual(turns.count, 1, "a finished turn was sent again after the restart")
            evidence.append("still one turn 25 s after the restart")
            YourDayReport.record(flow: "gemini-restart-finished-not-resent", pass: true, evidence: evidence)
        } catch {
            YourDayReport.record(flow: "gemini-restart-finished-not-resent", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }
}
