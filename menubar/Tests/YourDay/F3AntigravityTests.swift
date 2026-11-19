import Foundation
import XCTest

// Antigravity: auto-continue after an unplanned restart is NOT supported today (ChatUnplannedResume covers Claude
// and Codex; another lane is adding Antigravity). This pins the documented current behavior against the app's own
// decision log, so the day the lane lands this test fails and says to update F3. KNOWN GAP, not a pass: a cut-off
// Antigravity turn gets no auto-continue.
final class F3AntigravityTests: YourDayTestCase {
    func testAntigravityUnplannedResumeIsAKnownGap() throws {
        let app = try YourDayApp(name: "f3-agy")
        defer { app.quit() }
        app.extraEnvironment["FAKE_AGENT_SLOW_SECONDS"] = "150"
        try app.launch()
        try app.perform(.raw("setDefault", ["key": "commandem.chatAgent.soak-alpha", "value": "antigravity"]))
        try app.perform(.selectProject("soak-alpha"))
        let sent = try app.perform(.sendMessage(project: "soak-alpha", agent: "antigravity", text: "fake:slow-reply long thing"), timeout: 90)
        XCTAssertTrue(sent.ok, "send failed: \(sent.detail)")
        try app.killHard()
        _ = try app.perform(.selectProject("soak-alpha"))
        Thread.sleep(forTimeInterval: 25)
        let log = (try? String(contentsOf: app.chatEventsLog, encoding: .utf8)) ?? ""
        let turns = ((try? String(contentsOf: app.fakeAgentLog, encoding: .utf8)) ?? "").components(separatedBy: "\"event\": \"turn\"").count - 1
        XCTAssertEqual(turns, 1, "KNOWN GAP changed: an Antigravity turn was auto-continued; update F3")
        XCTAssertFalse(log.contains("outcome=policy(autoSend)"), "KNOWN GAP changed; update F3")
    }
}
