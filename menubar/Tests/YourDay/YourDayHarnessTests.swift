import Foundation
import XCTest

/// The trivial flow that proves the core harness end to end: the real app
/// launches isolated with fake agents, answers the hook, shows the fixture
/// projects, and a message to a fake Claude produces a reply and a stopped
/// spinner. Flow lanes (F1..F5) add their own files next to this one.
final class YourDayHarnessTests: YourDayTestCase {
    func testHarnessSmoke() throws {
        var evidence: [String] = []
        let app = try YourDayApp(name: "smoke")
        defer { app.quit() }
        do {
            try app.launch()
            let projects = try app.state()["projects"] as? [String] ?? []
            evidence.append("projects: \(projects)")
            XCTAssertTrue(projects.contains("soak-alpha"), "fixture registry not loaded: \(projects)")

            try app.perform(.selectProject("soak-alpha"))
            let sent = try app.perform(.sendMessage(project: "soak-alpha", text: "hello from your day"), timeout: 60)
            XCTAssertTrue(sent.ok, "send failed: \(sent.detail)")
            func chat(_ st: [String: Any]) -> [String: Any]? {
                (st["chats"] as? [[String: Any]])?.first { ($0["project"] as? String) == "soak-alpha" }
            }
            _ = try app.waitForState(timeout: 45) { st in
                let texts = ((chat(st)?["messages"] as? [[String: Any]]) ?? []).map { ($0["text"] as? String) ?? "" }
                return texts.contains { $0.contains("FAKE-claude reply to: hello from your day") }
            }
            // The spinner must stop promptly once the terminal event arrives. The
            // app's own stuck-turn recovery fires around 30 s, so a short bound is
            // what lets the never-result control discriminate.
            let state = try app.waitForState(timeout: 10) { (chat($0)?["busy"] as? Bool) == false }
            let chats = state["chats"] as? [[String: Any]] ?? []
            evidence.append("chat: session \(chats.first?["session"] ?? "") busy=\(chats.first?["busy"] ?? "")")
            let log = (try? String(contentsOf: app.fakeAgentLog)) ?? ""
            XCTAssertTrue(log.contains("\"event\": \"turn\""), "the fake agent never recorded a turn (treatment not delivered)")
            evidence.append("fake agent saw the turn")
            app.capture(name: "smoke-01-chat")
            YourDayReport.recordMeta(["screen_recording": state["screenRecording"] as? Bool ?? false])
            YourDayReport.record(flow: "harness-smoke", pass: true, evidence: evidence)
        } catch {
            YourDayReport.record(flow: "harness-smoke", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }

    /// The safety net: a turn whose terminal event never arrives must still be
    /// cleared by the app's stuck-turn recovery (30 s of silence, StuckTurnPolicy)
    /// and the recovery must say so in chat_events.log. Pairs with testHarnessSmoke,
    /// which pins the prompt stop. Control: a build whose recovery never fires
    /// (scripts/your-day-controls/no-stuck-recovery.conf) must fail this.
    func testStuckTurnRecoveryClearsSpinner() throws {
        var evidence: [String] = []
        let app = try YourDayApp(name: "stuck")
        defer { app.quit() }
        do {
            try app.launch()
            try app.perform(.selectProject("soak-beta"))
            let offset = app.logOffset
            XCTAssertTrue(try app.perform(.sendMessage(project: "soak-beta", text: "fake:never-result hold the turn open")).ok)
            func chat(_ st: [String: Any]) -> [String: Any]? {
                (st["chats"] as? [[String: Any]])?.first { ($0["project"] as? String) == "soak-beta" }
            }
            _ = try app.waitForState(timeout: 30) { st in
                ((chat(st)?["messages"] as? [[String: Any]]) ?? []).contains { (($0["text"] as? String) ?? "").contains("FAKE-claude reply") }
            }
            // Treatment check: the turn really is stuck right after the reply.
            Thread.sleep(forTimeInterval: 3)
            XCTAssertEqual(chat(try app.state())?["busy"] as? Bool, true, "the never-result fake should leave the turn busy")
            evidence.append("turn stuck busy after the reply (treatment delivered)")
            // Documented bound: 30 s of silence plus the watchdog tick; allow margin.
            _ = try app.waitForState(timeout: 60) { (chat($0)?["busy"] as? Bool) == false }
            let line = try app.waitFor(logLine: "STUCK-TURN-RECOVERED", timeout: 5, since: offset)
            evidence.append("recovered: \(line)")
            YourDayReport.record(flow: "stuck-turn-recovery", pass: true, evidence: evidence)
        } catch {
            YourDayReport.record(flow: "stuck-turn-recovery", pass: false, evidence: evidence, failure: "\(error)")
            throw error
        }
    }
}
