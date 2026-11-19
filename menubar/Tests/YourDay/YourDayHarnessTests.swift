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
            let state = try app.waitForState(timeout: 45) { st in
                guard let chats = st["chats"] as? [[String: Any]],
                      let c = chats.first(where: { ($0["project"] as? String) == "soak-alpha" }) else { return false }
                let texts = (c["messages"] as? [[String: Any]] ?? []).map { ($0["text"] as? String) ?? "" }
                return texts.contains { $0.contains("FAKE-claude reply to: hello from your day") } && (c["busy"] as? Bool) == false
            }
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
}
