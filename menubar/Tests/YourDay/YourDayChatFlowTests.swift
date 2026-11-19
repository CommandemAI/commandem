import Foundation
import XCTest

// F2 (chat) and F5 (history) of the your-day suite, against the real assembled app.
// Every agent runs the same flow. A flow returns its verdict instead of asserting, so a
// red control can run the flow on a broken input and require it to FAIL.

struct YourDayFlowVerdict {
    var pass = true
    var evidence: [String] = []
    var failure: String?
    mutating func check(_ ok: Bool, _ ok_: String, fail: String) {
        if ok { evidence.append(ok_) } else if pass { pass = false; failure = fail }
    }
}

enum YourDayChatSeed {
    // Days old, so a row stamped with the reload time stands out.
    static let askedAt = "2026-11-10T09:15:00.250Z"
    static let answeredAt = "2026-11-10T09:16:30.000Z"
    static let asked = "seeded question from last week"
    static let answered = "seeded answer from last week"
    static let untimed = "seeded record that has no time"
}

final class YourDayChatFlowTests: YourDayTestCase {
    static let agents = ["claude", "codex", "gemini", "antigravity"]
    /// Normal turn bound. Stuck-turn recovery waits 30 s of silence, checked every 5 s.
    static let turnBound: TimeInterval = 30
    static let recoveryBound: TimeInterval = 50
    /// Red control bound: tighter than every recovery path. The app restarts a claude pane whose turn is
    /// silent for ~30 s (CLEARED ... KEPT-ACROSS-RESTART in chat_events.log), so a never-completing turn does
    /// clear by itself inside recoveryBound; inside this bound nothing may clear it and the flow must fail.
    static let controlBound: TimeInterval = 15

    private let project = "soak-alpha"

    private func chat(_ state: [String: Any], agent: String) -> [String: Any]? {
        (state["chats"] as? [[String: Any]])?.first {
            ($0["project"] as? String) == project && ($0["agent"] as? String) == agent
        }
    }
    private func texts(_ c: [String: Any]?, role: String? = nil) -> [String] {
        (c?["messages"] as? [[String: Any]] ?? []).filter { role == nil || ($0["role"] as? String) == role }
            .map { ($0["text"] as? String) ?? "" }
    }
    private func iso(_ s: String) -> Date {
        let plain = ISO8601DateFormatter()
        let frac = ISO8601DateFormatter(); frac.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        // The hook reports times to the second; recorded times may carry fractions.
        let whole = s.replacingOccurrences(of: "\\.[0-9]+", with: "", options: .regularExpression)
        return plain.date(from: whole) ?? frac.date(from: s) ?? Date.distantPast
    }

    // MARK: F2

    func f2(_ agent: String, script: String, bound: TimeInterval) throws -> YourDayFlowVerdict {
        var v = YourDayFlowVerdict()
        let app = try YourDayApp(name: "f2-\(agent)-\(script)")
        app.extraEnvironment["FAKE_AGENT_SCRIPT"] = script
        defer { app.quit() }
        try app.launch()
        try app.perform(.selectProject(project))
        let prompt = "hello from your day, \(agent)"
        let sent = try app.perform(.sendMessage(project: project, agent: agent, text: prompt))
        v.check(sent.ok, "message sent", fail: "send failed: \(sent.detail)")
        guard sent.ok else { return v }
        let marker = "reply to: \(prompt)"
        do {
            _ = try app.waitForState(timeout: bound) { st in self.texts(self.chat(st, agent: agent), role: "assistant").contains { $0.contains(marker) } }
            v.evidence.append("reply appeared")
        } catch { v.check(false, "", fail: "the fake's reply never appeared in the transcript within \(Int(bound))s") }
        do {
            _ = try app.waitForState(timeout: bound) { (self.chat($0, agent: agent)?["busy"] as? Bool) == false }
            v.evidence.append("busy cleared")
        } catch { v.check(false, "", fail: "the turn stayed busy (spinner never cleared) within \(Int(bound))s") }
        Thread.sleep(forTimeInterval: 1.5) // a late event must not re-arm the spinner
        let st = try app.state()
        v.check((chat(st, agent: agent)?["busy"] as? Bool) == false, "still clear after 1.5s", fail: "busy came back after clearing")
        let err = (chat(st, agent: agent)?["lastError"] as? String) ?? ""
        v.check(err.isEmpty, "no error shown", fail: "the chat shows an error: \(err)")
        let mine = texts(chat(st, agent: agent), role: "user").filter { $0.contains(prompt) }
        v.check(mine.count == 1, "your message shown once", fail: "your message appears \(mine.count) times, expected 1")
        var log = (try? String(contentsOf: app.fakeAgentLog)) ?? ""
        var proof = log.contains("\"agent\": \"\(agent)\"") && log.contains("\"script\": \"\(script)\"")
        if agent == "gemini" {
            // Gemini's confined ACP process cannot write the shared fake log; its chat file is the proof.
            let chats = app.home.appendingPathComponent(".gemini/tmp/your-day/chats")
            log = ((try? FileManager.default.contentsOfDirectory(at: chats, includingPropertiesForKeys: nil)) ?? [])
                .compactMap { try? String(contentsOf: $0) }.joined()
            proof = log.contains(prompt)
        }
        v.check(proof, "fake \(agent) saw the turn", fail: "treatment not delivered: no record that fake \(agent) ran this turn (script \(script))")
        return v
    }

    func record(_ name: String, _ v: YourDayFlowVerdict) {
        YourDayReport.record(flow: name, pass: v.pass, evidence: v.evidence, failure: v.failure)
    }

    func testF2ChatEveryAgent() throws {
        for agent in Self.agents {
            let v = try f2(agent, script: "reply", bound: Self.turnBound)
            record("f2-chat-\(agent)", v)
            XCTAssertTrue(v.pass, "F2 \(agent): \(v.failure ?? "") \(v.evidence)")
        }
    }

    func testF2SlowTurnClearsEveryAgent() throws {
        for agent in Self.agents {
            let v = try f2(agent, script: "slow-reply", bound: Self.turnBound)
            record("f2-slow-\(agent)", v)
            XCTAssertTrue(v.pass, "F2 slow \(agent): \(v.failure ?? "") \(v.evidence)")
        }
    }

    /// Red control (F2): a fake that never sends its turn-complete event and records no ended turn.
    /// The flow must FAIL for every agent inside controlBound; if it passes, it cannot see a stuck spinner.
    func testF2RedControlNeverCompleteFails() throws {
        for agent in Self.agents {
            let script = agent == "claude" ? "never-result" : "never-result-hang"
            let v = try f2(agent, script: script, bound: Self.controlBound)
            record("f2-redcontrol-\(agent)", YourDayFlowVerdict(pass: !v.pass, evidence: v.evidence,
                failure: v.pass ? "red control did not fail: the flow passed with a turn that never completes" : nil))
            XCTAssertFalse(v.pass, "red control \(agent): the flow passed although the turn never completed")
        }
    }

    /// The other arm: no turn-complete event, but the provider's own transcript shows the turn ended.
    /// Stuck-turn recovery must clear the spinner inside its bound (claude and codex have it).
    func testF2StuckTurnRecoversClaudeAndCodex() throws {
        for agent in ["claude", "codex"] {
            let v = try f2(agent, script: "never-result-ended", bound: Self.recoveryBound)
            record("f2-recovery-\(agent)", v)
            XCTAssertTrue(v.pass, "stuck-turn recovery \(agent): \(v.failure ?? "") \(v.evidence)")
        }
    }

    // MARK: F5

    func f5(_ agent: String) throws -> YourDayFlowVerdict {
        var v = YourDayFlowVerdict()
        let app = try YourDayApp(name: "f5-\(agent)")
        defer { app.quit() }
        try app.launch()
        try app.perform(.selectProject(project))
        let cwd = app.support.appendingPathComponent("fixture-repos/\(project)").path
        let session = "yd-\(agent)-session"
        var rows: [[String: String]] = [
            ["role": "user", "text": YourDayChatSeed.asked, "ts": YourDayChatSeed.askedAt],
            ["role": "assistant", "text": YourDayChatSeed.answered, "ts": YourDayChatSeed.answeredAt]]
        let withUntimed = agent == "codex" // a rollout record can have no time
        if withUntimed { rows.append(["role": "assistant", "text": YourDayChatSeed.untimed, "ts": ""]) }
        try seed(agent: agent, home: app.home.path, cwd: cwd, session: session, rows: rows)
        let first = try app.perform(.raw("reloadHistory", ["project": project, "agent": agent, "resume": session]))
        v.check(first.ok, "opened the saved chat", fail: "open failed: \(first.detail)")
        let again = try app.perform(.raw("reloadHistory", ["project": project, "agent": agent, "resume": session])) // the reload under test
        v.check(again.ok, "reloaded", fail: "reload failed: \(again.detail)")
        guard first.ok, again.ok else { return v }
        let reloadedAt = Date()
        Thread.sleep(forTimeInterval: 1.5) // history lands in a batch before ready
        let st = try app.state()
        let messages = (chat(st, agent: agent)?["messages"] as? [[String: Any]] ?? []).filter { ($0["historical"] as? Bool) == true }
        let got = messages.map { ($0["text"] as? String) ?? "" }
        v.check(got.contains(YourDayChatSeed.asked) && got.contains(YourDayChatSeed.answered),
                "both seeded messages present", fail: "seeded messages missing after reload; historical rows: \(got)")
        for m in messages {
            let ts = iso((m["ts"] as? String) ?? "")
            v.check(abs(ts.timeIntervalSince(reloadedAt)) > 600, "\"\(m["text"] ?? "")\" is not stamped with the reload time",
                    fail: "row \"\(m["text"] ?? "")\" is stamped with the reload time (\(m["ts"] ?? ""))")
        }
        func time(of text: String) -> Date? { messages.first { ($0["text"] as? String) == text }.map { iso(($0["ts"] as? String) ?? "") } }
        if let q = time(of: YourDayChatSeed.asked) {
            v.check(q == iso(YourDayChatSeed.askedAt), "question keeps its recorded time", fail: "question time \(q), recorded \(YourDayChatSeed.askedAt)")
        }
        if let a = time(of: YourDayChatSeed.answered) {
            v.check(a == iso(YourDayChatSeed.answeredAt), "answer keeps its recorded time", fail: "answer time \(a), recorded \(YourDayChatSeed.answeredAt)")
        }
        if withUntimed, let u = time(of: YourDayChatSeed.untimed) {
            v.check(u.timeIntervalSince1970 < 1, "untimed record shows no time", fail: "untimed record is stamped \(u), expected no time")
        }
        return v
    }

    /// Antigravity keeps no transcript Commandem can read, so its history can only come from what the
    /// app itself recorded: take a live turn, reload, and require the rows back with their original times.
    func f5Live(_ agent: String) throws -> YourDayFlowVerdict {
        var v = YourDayFlowVerdict()
        let app = try YourDayApp(name: "f5live-\(agent)")
        defer { app.quit() }
        try app.launch()
        try app.perform(.selectProject(project))
        let prompt = "a turn before the reload, \(agent)"
        _ = try app.perform(.sendMessage(project: project, agent: agent, text: prompt))
        do {
            _ = try app.waitForState(timeout: Self.turnBound) { st in
                self.texts(self.chat(st, agent: agent), role: "assistant").contains { $0.contains("reply to: \(prompt)") }
                    && (self.chat(st, agent: agent)?["busy"] as? Bool) == false
            }
        } catch { v.check(false, "", fail: "the live turn did not finish"); return v }
        let session = (chat(try app.state(), agent: agent)?["session"] as? String) ?? ""
        Thread.sleep(forTimeInterval: 3)
        let before = Date()
        let r = try app.perform(.raw("reloadHistory", ["project": project, "agent": agent, "resume": session]))
        v.check(r.ok, "reloaded", fail: "reload failed: \(r.detail)")
        guard r.ok else { return v }
        Thread.sleep(forTimeInterval: 1.5)
        let rows = (chat(try app.state(), agent: agent)?["messages"] as? [[String: Any]] ?? [])
        let got = rows.map { ($0["text"] as? String) ?? "" }
        v.check(got.contains { $0.contains(prompt) } && got.contains { $0.contains("reply to: \(prompt)") },
                "both turn messages present after reload", fail: "messages missing after reload; rows: \(got)")
        for m in rows {
            let ts = iso((m["ts"] as? String) ?? "")
            v.check(ts <= before.addingTimeInterval(-2), "\"\(m["text"] ?? "")\" keeps its original time",
                    fail: "row \"\(m["text"] ?? "")\" is stamped with the reload time (\(m["ts"] ?? ""))")
        }
        return v
    }

    private func seed(agent: String, home: String, cwd: String, session: String, rows: [[String: String]]) throws {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: try yourDayEnv("YOUR_DAY_FAKEAGENTS") + "/seed-history")
        p.arguments = [agent, home, cwd, session]
        let input = Pipe(), err = Pipe()
        p.standardInput = input; p.standardError = err
        try p.run()
        input.fileHandleForWriting.write(try JSONSerialization.data(withJSONObject: rows))
        try input.fileHandleForWriting.close()
        p.waitUntilExit()
        guard p.terminationStatus == 0 else {
            throw YourDayError.setup("seed-history: " + String(decoding: err.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self))
        }
    }
    private func yourDayEnv(_ n: String) throws -> String {
        guard let v = ProcessInfo.processInfo.environment[n], !v.isEmpty else { throw YourDayError.setup("\(n) not set") }
        return v
    }

    private func assertF5(_ agent: String) throws {
        let v = try f5(agent)
        record("f5-history-\(agent)", v)
        XCTAssertTrue(v.pass, "F5 \(agent): \(v.failure ?? "") \(v.evidence)")
    }
    func testF5HistoryClaude() throws { try assertF5("claude") }
    func testF5HistoryCodex() throws { try assertF5("codex") }
    func testF5HistoryGemini() throws { try assertF5("gemini") }
    func testF5HistoryAntigravity() throws {
        let v = try f5Live("antigravity")
        record("f5-history-antigravity", v)
        XCTAssertTrue(v.pass, "F5 antigravity: \(v.failure ?? "") \(v.evidence)")
    }
}
