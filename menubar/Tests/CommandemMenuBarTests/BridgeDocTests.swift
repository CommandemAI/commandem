import XCTest
@testable import CommandemMenuBar

final class BridgeDocTests: XCTestCase {
    private let now = BridgeFixtures.now

    private func doc(_ input: BridgeInput, scope: BridgeScope = .all, expanded: Set<BridgeSectionID> = []) -> BridgeDoc.Document {
        BridgeDoc.build(plan: BridgePlan.plan(input: input, scope: scope), now: now, expanded: expanded)
    }
    private func string(_ d: BridgeDoc.Document) -> String { String(d.text.characters) }

    func testBusyDocumentHeadersAndRows() {
        let s = string(doc(BridgeFixtures.busy))
        XCTAssertTrue(s.contains("Waiting on you (3)"))
        XCTAssertTrue(s.contains("Running (1)"), "run-r1 belongs to a squadron member and folds out of Running")
        XCTAssertTrue(s.contains("Queued (3)"))
        XCTAssertTrue(s.contains("on studio"), "node shown only because the run carries one")
        XCTAssertTrue(s.contains(NeedsYouSummary.windowNote), "the 48-hour window is stated on screen")
    }

    func testNoNodeMeansNoOnTextAtAll() {
        var input = BridgeFixtures.busy
        input.runs = input.runs.filter { $0.node == nil }
        XCTAssertFalse(string(doc(input)).contains(" on studio"))
    }

    func testStaleCLISentenceIsRendered() {
        XCTAssertTrue(string(doc(BridgeFixtures.staleCLI)).contains(BridgePlan.staleCLINote))
    }

    func testActionsAreLinkRunsAndRoundTrip() throws {
        let d = doc(BridgeFixtures.busy)
        var seen = Set<String>()
        for run in d.text.runs {
            if let url = run.link, let (verb, id) = BridgeDoc.action(from: url) { seen.insert("\(verb.rawValue)/\(id)") }
        }
        XCTAssertTrue(seen.contains("approve/run-plan-1"))
        // A tool approval hands off to the Inbox record; no inline decision (Fable, 2026-11-19).
        XCTAssertTrue(seen.contains("reviewApproval/appr-1"))
        XCTAssertFalse(seen.contains("allow/appr-1"))
        XCTAssertTrue(seen.contains("retry/run-fail-1"))
        // Awkward ids survive the URL.
        for id in ["Pathem#3", "a b/c:d", "run:with:colons", "unicode-é"] {
            let url = BridgeDoc.url(for: BridgeAction(verb: .stop, targetID: id, label: "Stop"))!
            XCTAssertEqual(BridgeDoc.action(from: url)?.id, id)
        }
        XCTAssertNil(BridgeDoc.action(from: URL(string: "https://example.com/x")!))
        XCTAssertNil(BridgeDoc.action(from: URL(string: "commandem-bridge://nonsense/x")!))
    }

    func testMoreLinkExpandsInPlaceAndCapsAtEighty() {
        let input = BridgeFixtures.scaled(runs: 300)
        let collapsed = doc(input)
        XCTAssertTrue(string(collapsed).contains(" more\n"), "collapsed sections say how many are hidden")
        let more = collapsed.text.runs.compactMap { $0.link }.compactMap(BridgeDoc.moreSection)
        XCTAssertFalse(more.isEmpty)
        let expanded = doc(input, expanded: [.running, .queued])
        XCTAssertGreaterThan(expanded.rowsShown, collapsed.rowsShown)
        XCTAssertLessThanOrEqual(expanded.rowsShown, BridgeDoc.expandedRowCap * 2 + 8)
    }

    /// The cap test the spec names: a 50 KB task string stays capped.
    func testAFiftyKilobyteTaskStaysCapped() {
        var input = BridgeFixtures.busy
        let huge = String(repeating: "x", count: 50 * 1024)
        input.runs = input.runs.map {
            BridgeFixtures.run(id: $0.id, project: $0.project, task: huge, phase: $0.phase)!
        }
        let d = doc(input)
        XCTAssertLessThan(d.bytes, 8 * 1024, "one unbounded string must not reach the document")
        XCTAssertFalse(string(d).contains(String(repeating: "x", count: BridgeDoc.taskCap + 2)))
        XCTAssertTrue(string(d).contains("…"))
    }

    func testAHugeDetailAndFieldsAreClipped() {
        let huge = String(repeating: "y", count: 40_000)
        let s = BridgeFixtures.signal(id: "service:big", kind: "service", state: "down", severity: "critical",
                                      summary: huge, evidence: huge, project: "P", tier: 1)!
        var input = BridgeFixtures.idle
        input.signals = [s]
        let d = doc(input)
        XCTAssertLessThan(d.bytes, 2 * 1024)
    }

    func testWholeDocumentByteBudgetHolds() {
        let d = doc(BridgeFixtures.scaled(runs: 5000), expanded: Set(BridgeSectionID.allCases))
        XCTAssertLessThanOrEqual(d.bytes, BridgeDoc.maxBytes)
    }

    func testMissingAgeReadsUnknownNotZero() {
        var input = BridgeFixtures.busy
        input.runs = [BridgeFixtures.run(id: "r", project: "Pathem", task: "t", phase: "queued")!]
        let row = BridgePlan.plan(input: input, scope: .all).sections.first { $0.section == .queued }!.rows[0]
        var noStamp = row; noStamp.stamp = nil
        XCTAssertTrue(String(BridgeDoc.rowText(noStamp, now: now, columns: 80).characters).contains("age unknown"))
    }

    /// Go sends a queued run's started_at as the zero time, not as an absent field. It must read
    /// "age unknown", never a thousand-day age.
    func testZeroStartedAtOnAQueuedRunReadsAgeUnknown() throws {
        let json = #"{"run_id":"q","project":"P","task":"t","phase":"queued","model":null,"out_tokens":null,"started_at":"0001-01-01T00:00:00Z","live":null}"#
        var input = BridgeFixtures.idle
        input.runs = [try JSONDecoder().decode(AgentRunJSON.self, from: Data(json.utf8))]
        let s = string(doc(input))
        XCTAssertTrue(s.contains("queued · age unknown"), s)
        XCTAssertFalse(s.contains("d ago"))
    }

    func testSquadronRowPrintsNoInventedAge() {
        var input = BridgeFixtures.busy
        input.squadrons = nil          // the legacy count source, used only while squadron ls was not read
        input.activeSquadrons = 1
        let s = string(doc(input))
        XCTAssertTrue(s.contains("1 squadron under way\n"))
        XCTAssertFalse(s.contains("1 squadron under way\n  age unknown"))
    }

    func testSnapshotFixturesBuild() {
        for input in [BridgeFixtures.idle, BridgeFixtures.busy, BridgeFixtures.trouble, BridgeFixtures.staleCLI] {
            let d = doc(input)
            XCTAssertFalse(d.text.characters.isEmpty)
            XCTAssertFalse(d.truncated)
        }
    }
}
