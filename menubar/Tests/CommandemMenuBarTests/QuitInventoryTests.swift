import Foundation
import XCTest
@testable import CommandemMenuBar

/// Mission m-9c2df512 (instrument only): the quit inventory and the LANE-INVARIANT diff.
@MainActor
final class QuitInventoryTests: XCTestCase {
    private func scratch() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("quit-inventory-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        addTeardownBlock { try? FileManager.default.removeItem(at: dir) }
        return dir
    }

    private func obs(_ ns: String, session: String? = "s-\u{0}", midTurn: Bool = false, awaiting: Bool? = nil,
                     quota: Bool? = nil) -> LiveChatRelaunchPlan.Observed {
        .init(project: "Harbor", namespace: ns, agent: "codex", account: "default",
              sessionID: session, live: true, midTurn: midTurn, privacy: "standard",
              awaitingDecision: awaiting, quotaBlocked: quota)
    }

    private let inventory: [QuitInventory.Lane] = [
        .init(key: "gone", project: "Harbor", agent: "codex", sessionID: "s-gone", state: "mid_turn"),
        .init(key: "skipped", project: "Harbor", agent: "grok", sessionID: "s-skip", state: "idle"),
        .init(key: "dupA", project: "Harbor", agent: "codex", sessionID: "s-dup", state: "idle"),
        .init(key: "dupB", project: "Harbor", agent: "codex", sessionID: "s-dup", state: "awaiting_decision"),
        .init(key: "fine", project: "Harbor", agent: "codex", sessionID: "s-fine", state: "idle"),
        .init(key: "fresh", project: "Harbor", agent: "codex", sessionID: nil, state: "never_started"),
        .init(key: "held", project: "Harbor", agent: "codex", sessionID: "s-held", state: "quota_held"),
        .init(key: "off", project: "Harbor", agent: "codex", sessionID: "s-off", state: "stopped"),
    ]

    private var outcome: LaneInvariant.Outcome {
        var o = LaneInvariant.Outcome()
        o.openAfter = ["skipped", "dupA", "dupB", "fine", "fresh", "held", "off"]
        o.hasChat = o.openAfter
        o.resumed = ["dupA", "dupB", "fine"]
        o.skipReasons = ["skipped": "readiness_timeout"]
        o.sessions = ["dupA": "s-dup", "dupB": "s-dup", "fine": "s-fine"]
        return o
    }

    func testClassifyNamesEveryState() {
        func c(_ o: LiveChatRelaunchPlan.Observed?, exists: Bool = true, stopped: Bool = false, priv: Bool = false) -> QuitInventory.State {
            QuitInventory.classify(observed: o, chatExists: exists, stopped: stopped, privateLane: priv)
        }
        XCTAssertEqual(c(nil, exists: false), .neverStarted)
        XCTAssertEqual(c(nil), .unjournaled)
        XCTAssertEqual(c(obs("a")), .idle)
        XCTAssertEqual(c(obs("a", midTurn: true)), .midTurn)
        XCTAssertEqual(c(obs("a", midTurn: true, awaiting: true)), .awaitingDecision)
        XCTAssertEqual(c(obs("a", quota: true)), .quotaHeld)
        XCTAssertEqual(c(obs("a"), stopped: true), .stopped)
        XCTAssertEqual(c(obs("a"), stopped: true, priv: true), .private)
    }

    func testBuildCoversOpenLanesAndObservedWithoutDuplicates() {
        let open = [InterruptedLaneSweep.Lane(project: "Harbor", namespace: "n1", agent: "codex"),
                    .init(project: "Harbor", namespace: "n2", agent: "codex")]
        let lanes = QuitInventory.build(open: open, observed: [obs("n1", session: "s1", midTurn: true), obs("n3", session: "s3")],
                                        facts: { $0.namespace == "n2" ? .init() : .init(chatExists: true) },
                                        isAdmiral: { _ in false })
        XCTAssertEqual(lanes.map(\.key), ["n1", "n2", "n3"])
        XCTAssertEqual(lanes.map(\.state), ["mid_turn", "never_started", "idle"])
        XCTAssertEqual(lanes.first?.sessionID, "s1")
    }

    func testOneOfEachViolationKindIsLoggedWithReasons() {
        let violations = LaneInvariant.diff(inventory: inventory, outcome: outcome)
        let lines = violations.map(LaneInvariant.line)
        XCTAssertEqual(violations.count, 4, lines.joined(separator: "\n"))
        XCTAssertTrue(lines.contains("LANE-INVARIANT kind=tab_missing lane=\"gone\" project=\"Harbor\" agent=codex state=mid_turn reason=no_tab_after_launch"), "\(lines)")
        XCTAssertTrue(lines.contains("LANE-INVARIANT kind=lane_not_resumed lane=\"skipped\" project=\"Harbor\" agent=grok state=idle reason=readiness_timeout"), "\(lines)")
        XCTAssertTrue(lines.contains("LANE-INVARIANT kind=session_attached_twice lane=\"dupA\" project=\"Harbor\" agent=codex state=idle reason=session=s-dup also_on=dupB"), "\(lines)")
        XCTAssertTrue(lines.contains { $0.contains("lane=\"dupB\"") && $0.contains("state=awaiting_decision") })
        // never started, quota held and stopped lanes are not expected back, so they are not violations.
        XCTAssertFalse(lines.contains { $0.contains("\"fresh\"") || $0.contains("\"held\"") || $0.contains("\"off\"") })
    }

    func testCleanLaunchHasNoViolations() {
        var o = outcome
        o.openAfter.insert("gone"); o.hasChat.insert("gone"); o.resumed.formUnion(["gone", "skipped"])
        o.sessions = ["gone": "a", "skipped": "b", "dupA": "c", "dupB": "d"]
        XCTAssertEqual(LaneInvariant.diff(inventory: inventory, outcome: o), [])
    }

    func testUnexplainedNonResumeSaysSo() {
        var o = outcome
        o.skipReasons = [:]
        let reasons = LaneInvariant.diff(inventory: inventory, outcome: o).filter { $0.kind == .laneNotResumed }.map(\.reason)
        XCTAssertEqual(reasons, ["no_recovery_outcome"])
    }

    func testReportFileIsAtomicAdditiveAndRoundTrips() throws {
        let dir = try scratch().appendingPathComponent("diagnostics")
        let frame = QuitInventory.Frame(schema: 1, recordedAt: Date(timeIntervalSince1970: 1_000), lanes: inventory)
        let violations = LaneInvariant.diff(inventory: inventory, outcome: outcome)
        XCTAssertTrue(LaneInvariant.writeReport(violations: violations, inventory: frame, directory: dir))
        let url = dir.appendingPathComponent("lane-invariant-latest.json")
        let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
        XCTAssertEqual(json["schema"] as? Int, 1)
        XCTAssertEqual(json["inventoryLanes"] as? Int, 8)
        let rows = try XCTUnwrap(json["violations"] as? [[String: Any]])
        XCTAssertEqual(Set(rows.compactMap { $0["kind"] as? String }), ["tab_missing", "lane_not_resumed", "session_attached_twice"])
        for row in rows { XCTAssertEqual(Set(row.keys), ["key", "project", "agent", "kind", "reason", "state"]) }
        XCTAssertEqual(LaneInvariant.readReport(directory: dir)?.violations, violations)
        XCTAssertEqual(try FileManager.default.contentsOfDirectory(atPath: dir.path), ["lane-invariant-latest.json"],
                       "no temp file left behind")
        let mode = try FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? Int
        XCTAssertEqual(mode, 0o600)
    }

    func testInventoryFileRoundTripsAndRefusesNewerSchemaAndCorruption() throws {
        let dir = try scratch()
        let now = Date()
        XCTAssertEqual(QuitInventory.read(directory: dir, now: now), .missing)
        XCTAssertTrue(QuitInventory.write(inventory, directory: dir, now: now))
        guard case .valid(let frame) = QuitInventory.read(directory: dir, now: now) else { return XCTFail("not valid") }
        XCTAssertEqual(frame.lanes, inventory)
        XCTAssertEqual(QuitInventory.read(directory: dir, now: now.addingTimeInterval(8 * 24 * 3600)), .expired)
        let url = QuitInventory.url(directory: dir)
        try Data(#"{"schema":2,"recordedAt":"2026-12-10T00:00:00Z","lanes":[],"future":1}"#.utf8).write(to: url)
        XCTAssertEqual(QuitInventory.read(directory: dir, now: now), .refused("newer_schema"))
        XCTAssertTrue(FileManager.default.fileExists(atPath: url.path), "a refused file is left in place")
        try Data("not json".utf8).write(to: url)
        XCTAssertEqual(QuitInventory.read(directory: dir, now: now), .refused("corrupt"))
        QuitInventory.consume(directory: dir)
        XCTAssertEqual(QuitInventory.read(directory: dir, now: now), .missing)
    }

    func testReconnectNoteNamesEachLaneAndKeepsTheCountSentence() {
        let violations = LaneInvariant.diff(inventory: inventory, outcome: outcome)
        let report = AdmiralLaunchReport(outcome: .online(restored: 3, expected: 5), pendingWakes: 0, ownerSteps: 1,
                                         laneProblems: violations)
        let wake = report.wake(interrupted: false)
        XCTAssertTrue(wake.contains("Admiral online. 3 of 5 lanes back, 2 need you."), wake)
        XCTAssertTrue(wake.contains("Lanes that need you: Harbor (codex) tab is missing;"), wake)
        XCTAssertTrue(wake.contains("Harbor (grok) did not resume: readiness_timeout"), wake)
        XCTAssertTrue(wake.contains("shares a session with another tab"), wake)
        let plain = AdmiralLaunchReport(outcome: .online(restored: 3, expected: 5), pendingWakes: 0, ownerSteps: 1)
        XCTAssertFalse(plain.wake(interrupted: false).contains("Lanes that need you"))
    }

    func testNamedListIsCapped() {
        let many = (0..<11).map { LaneInvariant.Violation(key: "k\($0)", project: "P\($0)", agent: "codex",
                                                          kind: .tabMissing, reason: "r", state: "idle") }
        let text = LaneInvariant.namedList(many)
        XCTAssertTrue(text.contains("P7 (codex) tab is missing"))
        XCTAssertFalse(text.contains("P8"))
        XCTAssertTrue(text.hasSuffix("and 3 more."), text)
    }
}
