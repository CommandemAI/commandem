import XCTest
@testable import CommandemMenuBar

// A Codex lane on a NAMED account keeps its rollouts under that account's CODEX_HOME, not under ~/.codex.
// Trigger (2026-11-19 15:59Z): the unplanned-resume probe looked only in ~/.codex, found nothing, and read
// "transcriptUnknown" for a cut-off turn. Controls: (1) the same session id exists in both a default and a named
// fixture with DIFFERENT terminal states, and the named one must win for a named-account session;
// (2) a named account whose root is unavailable reads unknown, never the default account's file.
final class CodexRolloutAccountTests: XCTestCase {
    private var root: URL!
    private var home: URL { root.appendingPathComponent("home") }
    private var support: URL { root.appendingPathComponent("support") }
    private var named: URL { root.appendingPathComponent("named-codex-home") }
    private let session = "01a13284-3ab4-7392-93ee-eee2a1774aa9"
    private let started = #"{"type":"event_msg","payload":{"type":"task_started"}}"#
    private let complete = #"{"type":"event_msg","payload":{"type":"task_complete"}}"#

    override func setUpWithError() throws {
        root = FileManager.default.temporaryDirectory.appendingPathComponent("codex-account-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: home, withIntermediateDirectories: true)
        try FileManager.default.createDirectory(at: support, withIntermediateDirectories: true)
    }
    override func tearDown() { try? FileManager.default.removeItem(at: root) }

    private func writeRollout(under sessionsParent: URL, lines: [String]) throws {
        let dir = sessionsParent.appendingPathComponent("sessions/2026/11/19")
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        try (lines.joined(separator: "\n") + "\n").write(to: dir.appendingPathComponent("rollout-2026-11-19T15-00-00-\(session).jsonl"),
                                                         atomically: true, encoding: .utf8)
    }
    private func registerNamed(_ name: String, home path: URL) throws {
        let json = #"{"profiles":[{"name":"\#(name)","home":"\#(path.path)","managed":true}]}"#
        try json.write(to: support.appendingPathComponent("codex_accounts.json"), atomically: true, encoding: .utf8)
    }
    private func state(account: String?) -> UnplannedTurnState {
        UnplannedTurnLocator.state(agent: "codex", account: account, session: session, support: support, home: home, environment: [:])
    }

    func testNamedAccountSessionReadsTheNamedRootNotTheDefaultOne() throws {
        try writeRollout(under: home.appendingPathComponent(".codex"), lines: [started, complete])   // default: finished
        try writeRollout(under: named, lines: [started])                                              // named: cut off
        try registerNamed("reg-at-example", home: named)
        XCTAssertEqual(state(account: "reg-at-example"), .cutOff, "must read the named account's rollout")
        XCTAssertEqual(state(account: "default"), .finished, "the default account still reads ~/.codex")
        XCTAssertEqual(state(account: nil), .finished)
    }

    func testUnavailableNamedRootIsUnknownNeverTheDefaultFile() throws {
        try writeRollout(under: home.appendingPathComponent(".codex"), lines: [started])              // a default file exists
        try registerNamed("reg-at-example", home: root.appendingPathComponent("missing-home"))        // named root absent
        XCTAssertEqual(state(account: "reg-at-example"), .unknown, "an unavailable named root must not fall back to ~/.codex")
        // An account the registry does not know is unavailable too, not "default".
        XCTAssertEqual(state(account: "never-registered"), .unknown)
    }

    func testDefaultAccountHonorsCodexHomeEnvironment() throws {
        let custom = root.appendingPathComponent("env-codex-home")
        try writeRollout(under: custom, lines: [started])
        let s = UnplannedTurnLocator.state(agent: "codex", account: "default", session: session, support: support,
                                           home: home, environment: ["CODEX_HOME": custom.path])
        XCTAssertEqual(s, .cutOff)
    }
}
