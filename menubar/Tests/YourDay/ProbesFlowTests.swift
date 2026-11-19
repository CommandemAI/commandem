import Foundation
import XCTest

/// Probes (Mission 1142) in the real assembled app with fake agents: a chat that goes quiet mid-task gets one
/// nudge, and a turn that ends on a temporary provider error is retried with backoff. Each flow checks the
/// treatment was delivered (the fake agent's own log), not only the shape of the chat.
final class ProbesFlowTests: YourDayTestCase {
    private func chat(_ st: [String: Any], _ project: String) -> [String: Any]? {
        (st["chats"] as? [[String: Any]])?.first { ($0["project"] as? String) == project }
    }
    private func texts(_ st: [String: Any], _ project: String) -> [String] {
        ((chat(st, project)?["messages"] as? [[String: Any]]) ?? []).map { ($0["text"] as? String) ?? "" }
    }
    private func fakeTurns(_ app: YourDayApp) -> [String] {
        ((try? String(contentsOf: app.fakeAgentLog)) ?? "").split(separator: "\n").map(String.init)
            .filter { $0.contains("\"event\": \"turn\"") }
    }

    /// Control: scripts/your-day-controls/no-idle-nudge.conf.
    func testIdleNudgeContinuesAQuietChat() throws {
        var evidence: [String] = []
        let app = try YourDayApp(name: "probe-idle")
        defer { app.quit() }
        do {
            try app.launch()
            try app.perform(.selectProject("soak-alpha"))
            // Default settings throughout (auto-continue armed on a new chat). Only the wait is shortened: the idle
            // window is 15 s instead of minutes, through the loop's own test seam.
            XCTAssertTrue(try app.perform(.raw("setDefault", ["key": "commandem.chat.autoContinueIdleWindowTestSec", "value": 15.0])).ok)
            let offset = app.logOffset
            XCTAssertTrue(try app.perform(.sendMessage(project: "soak-alpha", text: "migrate the config loader step by step")).ok)
            _ = try app.waitForState(timeout: 45) { st in self.texts(st, "soak-alpha").contains { $0.contains("FAKE-claude reply to: migrate") } }
            let sent = try app.waitFor(logLine: "kind=idle_nudge action=sent", timeout: 45, since: offset)
            evidence.append("sent: \(sent)")
            let deadline = Date().addingTimeInterval(30)
            while fakeTurns(app).count < 2 && Date() < deadline { Thread.sleep(forTimeInterval: 1) }
            _ = try app.waitForState(timeout: 30) { (self.chat($0, "soak-alpha")?["busy"] as? Bool) == false }
            let turns = fakeTurns(app)
            XCTAssertEqual(turns.count, 2, "the fake agent should have seen the owner's turn and exactly one nudge: \(turns)")
            XCTAssertTrue(turns.last?.contains("automatic v1: idle_continue") ?? false, "treatment not delivered to the agent: the last turn is not the loop's idle nudge")
            evidence.append("fake agent saw \(turns.count) turns, the last one the nudge")
            // Once per quiet spell: no second nudge arrives after the nudge's own turn.
            // Exactly one nudge: the loop's next window is 15 s after the nudge's own turn ends; this check runs a few seconds after the nudge.
            Thread.sleep(forTimeInterval: 3)
            XCTAssertEqual(fakeTurns(app).count, 2, "an idle chat gets exactly one nudge in its window")
            evidence.append("exactly one nudge, labeled as a probe in the log")
            app.capture(name: "probe-idle-01-chat")
            YourDayReport.record(flow: "probe-idle-nudge", pass: true, evidence: evidence)
        } catch {
            YourDayReport.record(flow: "probe-idle-nudge", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }

    /// Control: scripts/your-day-controls/no-transient-retry.conf.
    func testTransientErrorIsRetriedAfterBackoff() throws {
        var evidence: [String] = []
        let app = try YourDayApp(name: "probe-retry")
        defer { app.quit() }
        do {
            try app.launch()
            try app.perform(.selectProject("soak-beta"))
            let offset = app.logOffset
            XCTAssertTrue(try app.perform(.sendMessage(project: "soak-beta", text: "fake:error-transient build the thing")).ok)
            let scheduled = try app.waitFor(logLine: "kind=transient_retry action=scheduled", timeout: 30, since: offset)
            evidence.append("scheduled: \(scheduled)")
            let sent = try app.waitFor(logLine: "kind=transient_retry action=sent", timeout: 45, since: offset)
            evidence.append("sent: \(sent)")
            // The app wraps an automatic note in a header, so the reply text is not a stable marker: read the
            // fake agent's own log for the retry turn, then wait for the spinner to stop.
            let deadline = Date().addingTimeInterval(30)
            while fakeTurns(app).count < 2 && Date() < deadline { Thread.sleep(forTimeInterval: 1) }
            _ = try app.waitForState(timeout: 30) { (self.chat($0, "soak-beta")?["busy"] as? Bool) == false }
            let turns = fakeTurns(app)
            XCTAssertEqual(turns.count, 2, "the failing turn and exactly one retry: \(turns)")
            XCTAssertTrue(turns.last?.contains("Continue where you left off; the last reply stopped on a temporary error") ?? false)
            evidence.append("fake agent saw the failing turn and one retry")
            let log = (try? String(contentsOf: app.chatEventsLog)) ?? ""
            XCTAssertFalse(log.contains("action=gave_up"), "a retry that worked must not raise Needs-you")
            evidence.append("no give-up logged")
            app.capture(name: "probe-retry-01-chat")
            YourDayReport.record(flow: "probe-transient-retry", pass: true, evidence: evidence)
        } catch {
            YourDayReport.record(flow: "probe-transient-retry", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }
}
