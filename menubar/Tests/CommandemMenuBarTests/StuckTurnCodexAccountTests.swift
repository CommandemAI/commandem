import XCTest
@testable import CommandemMenuBar

// The stuck-turn probe had the same home-only Codex lookup as the unplanned-resume probe (fixed in 4e0d6adf0): a
// lane on a NAMED account keeps its rollouts under that account's CODEX_HOME, so the probe read "unknown" for it.
// Controls: (1) one session id in a default and a named fixture with DIFFERENT terminal states, the named one must
// be read for a named-account session; (2) an unavailable named root reads unknown, never the default file.
final class StuckTurnCodexAccountTests: XCTestCase {
    private var root: URL!
    private var home: URL { root.appendingPathComponent("home") }
    private var support: URL { root.appendingPathComponent("support") }
    private var named: URL { root.appendingPathComponent("named-codex-home") }
    private let session = "01a13284-3ab4-7392-93ee-eee2a1774aa9"
    private let started = #"{"type":"event_msg","payload":{"type":"task_started"}}"#
    private let complete = #"{"type":"event_msg","payload":{"type":"task_complete"}}"#

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent("stuck-codex-account-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: home, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
    }
    override func tearDown() { try? FileManager.default.removeItem(at: root) }

    private func writeRollout(under parent: URL, lines: [String]) throws {
        let dir = parent.appendingPathComponent("sessions/2026/11/19")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try (lines.joined(separator: "\n") + "\n").write(to: dir.appendingPathComponent("rollout-2026-11-19T15-00-00-\(session).jsonl"),
                                                         atomically: true, encoding: .utf8)
    }
    private func registerNamed(_ name: String, home path: URL) throws {
        try #"{"profiles":[{"name":"\#(name)","home":"\#(path.path)","managed":true}]}"#
            .write(to: support.appendingPathComponent("codex_accounts.json"), atomically: true, encoding: .utf8)
    }
    private func verdict(account: String?) -> StuckTurnVerdict {
        StuckTurnProbe.verdict(agent: "codex", sessionID: session, home: home, account: account, support: support, environment: [:])
    }
    private func isEnded(_ v: StuckTurnVerdict) -> Bool { if case .ended = v { return true }; return false }

    func testNamedAccountSessionReadsTheNamedRootNotTheDefaultOne() throws {
        try writeRollout(under: home.appendingPathComponent(".codex"), lines: [started, complete])   // default: ended
        try writeRollout(under: named, lines: [started])                                              // named: still running
        try registerNamed("reg-at-example", home: named)
        XCTAssertEqual(verdict(account: "reg-at-example"), .running, "must read the named account's rollout")
        XCTAssertTrue(isEnded(verdict(account: "default")), "the default account still reads ~/.codex")
        XCTAssertTrue(isEnded(verdict(account: nil)))
    }

    func testUnavailableNamedRootIsUnknownNeverTheDefaultFile() throws {
        try writeRollout(under: home.appendingPathComponent(".codex"), lines: [started, complete])
        try registerNamed("reg-at-example", home: root.appendingPathComponent("missing-home"))
        XCTAssertEqual(verdict(account: "reg-at-example"), .unknown, "an unavailable named root must not fall back to ~/.codex")
        XCTAssertEqual(verdict(account: "never-registered"), .unknown)
    }
}
