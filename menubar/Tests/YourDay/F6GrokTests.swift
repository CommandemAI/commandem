import Foundation
import XCTest

/// F6 Grok chat. A Grok tab keeps one conversation: the second message is
/// answered knowing the first, usage from the per-result report shows, and
/// after a planned relaunch the saved conversation resumes with its history
/// shown at the times it was recorded (never the reload time).
///
/// Treatment proof comes from the fake Grok's own log (one peer for both
/// messages, then a session/load of the SAME session after the relaunch), not
/// from the shape of the screen. Red control: `make your-day-control
/// CONTROL=grok-fresh-peer` makes every turn start a new session, which must
/// fail the remembers-the-first-message check.
///
/// Not covered here: Full auto with zero cards for Grok. The app does not
/// offer Full for Grok and the ACP gate only auto-allows `acp:` peers today;
/// both are reserved-file changes proposed separately.
final class F6GrokTests: YourDayTestCase {
    private func chat(_ st: [String: Any], project: String) -> [String: Any]? {
        (st["chats"] as? [[String: Any]])?.first { ($0["project"] as? String) == project && ($0["agent"] as? String) == "grok" }
    }

    private func texts(_ chat: [String: Any]?) -> [String] {
        ((chat?["messages"] as? [[String: Any]]) ?? []).map { ($0["text"] as? String) ?? "" }
    }

    private func fakeEvents(_ app: YourDayApp) -> [[String: Any]] {
        ((try? String(contentsOf: app.fakeAgentLog)) ?? "").split(separator: "\n").compactMap {
            try? JSONSerialization.jsonObject(with: Data($0.utf8)) as? [String: Any]
        }.filter { ($0["agent"] as? String) == "grok" }
    }

    func testGrokKeepsContextShowsUsageAndResumesWithHistory() throws {
        var evidence: [String] = []
        let project = "soak-alpha"
        let app = try YourDayApp(name: "f6-grok")
        var recorded = false
        defer {
            if !recorded {
                YourDayReport.record(flow: "F6-grok", pass: false, evidence: evidence,
                                     failure: "an assertion failed; see swift-test.log")
            }
            app.quit()
        }
        do {
            try app.launch()
            try app.perform(.selectProject(project))

            // 1. Two messages: the second reply remembers the first.
            XCTAssertTrue(try app.perform(.sendMessage(project: project, agent: "grok",
                                                       text: "remember the code word zebra")).ok)
            _ = try app.waitForState(timeout: 45) { st in
                self.texts(self.chat(st, project: project)).contains { $0.contains("FAKE-grok reply to: remember the code word zebra") }
            }
            XCTAssertTrue(try app.perform(.sendMessage(project: project, agent: "grok",
                                                       text: "what was the code word")).ok)
            let second = try app.waitForState(timeout: 45) { st in
                self.texts(self.chat(st, project: project)).contains { $0.contains("I remember: remember the code word zebra") }
            }
            evidence.append("second reply remembered the first message")

            // 2. One peer served both messages (a fresh peer per turn is the old bug).
            let starts = fakeEvents(app).filter { ($0["event"] as? String) == "start" }.count
            let news = fakeEvents(app).filter { ($0["event"] as? String) == "session-new" }.count
            XCTAssertEqual(starts, 1, "one Grok peer for the whole chat, saw \(starts)")
            XCTAssertEqual(news, 1, "one Grok session for the whole chat, saw \(news)")
            evidence.append("fake log: \(starts) peer start, \(news) session/new for two messages")

            // 3. Usage from the per-result report (two user turns: 11 * 2 in, 5 out).
            let settled = try app.waitForState(timeout: 15) { st in
                (self.chat(st, project: project)?["busy"] as? Bool) == false
            }
            let live = chat(settled, project: project) ?? chat(second, project: project)
            XCTAssertEqual(live?["tokenUsageReported"] as? Bool, true, "usage was reported by the fake and must show")
            XCTAssertEqual(live?["promptTokens"] as? Int, 22)
            XCTAssertEqual(live?["outputTokens"] as? Int, 5)
            evidence.append("usage shown: \(live?["promptTokens"] ?? "?") in, \(live?["outputTokens"] ?? "?") out")
            let session = live?["session"] as? String ?? ""
            XCTAssertTrue(session.hasPrefix("fake-grok-"), "session id was not surfaced: \(session)")

            // 4. Planned relaunch resumes the same session with timestamped history.
            let beforeRelaunch = Date()
            try app.relaunchPlanned()
            try app.perform(.selectProject(project))
            XCTAssertTrue(try app.perform(.sendMessage(project: project, agent: "grok",
                                                       text: "and what did I first say")).ok)
            let resumed = try app.waitForState(timeout: 60) { st in
                let t = self.texts(self.chat(st, project: project))
                return t.contains { $0.contains("FAKE-grok reply to: and what did I first say") }
            }
            let rows = (chat(resumed, project: project)?["messages"] as? [[String: Any]]) ?? []
            let history = rows.filter { ($0["historical"] as? Bool) == true }
            XCTAssertTrue(history.contains { (($0["text"] as? String) ?? "").contains("zebra") },
                          "history of the saved conversation is not shown after the relaunch")
            let formatter = ISO8601DateFormatter()
            for row in history {
                let stamp = (row["ts"] as? String).flatMap { formatter.date(from: $0) }
                XCTAssertNotNil(stamp, "a replayed message has no recorded time")
                if let stamp { XCTAssertLessThan(stamp, beforeRelaunch, "history shows the reload time, not the recorded time") }
            }
            let events = fakeEvents(app)
            let loads = events.filter { ($0["event"] as? String) == "session-load" && ($0["session"] as? String) == session }
            let newAfter = events.filter { ($0["event"] as? String) == "session-new" }.count
            XCTAssertEqual(loads.count, 1, "the saved session must be loaded exactly once after relaunch")
            XCTAssertEqual(newAfter, 1, "relaunch must not start a new Grok session")
            evidence.append("relaunch: session/load of \(session) replayed \(loads.first?["messages"] ?? "?") messages, \(history.count) shown as history with recorded times")

            app.capture(name: "f6-grok-done")
            recorded = true
            YourDayReport.record(flow: "F6-grok", pass: true, evidence: evidence)
        } catch {
            recorded = true
            YourDayReport.record(flow: "F6-grok", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }
}
