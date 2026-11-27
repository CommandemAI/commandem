import XCTest
@testable import CommandemMenuBar

/// The Admiral panel's steps and escalations lists start collapsed to one line
/// (owner report 2026-11-27: 26 steps and the escalations took half the panel
/// and squeezed the chat) and open into a capped, scrollable document.
@MainActor
final class AdmiralSectionsTests: XCTestCase {
    func testBothSectionsStartCollapsed() {
        let s = AdmiralSectionsState()
        XCTAssertFalse(s.stepsExpanded)
        XCTAssertFalse(s.escalationsExpanded)
    }

    func testOpeningOneListClosesTheOther() {
        let s = AdmiralSectionsState()
        s.setSteps(true)
        XCTAssertTrue(s.stepsExpanded); XCTAssertFalse(s.escalationsExpanded)
        s.setEscalations(true)
        XCTAssertTrue(s.escalationsExpanded); XCTAssertFalse(s.stepsExpanded, "never both open: they would overflow the pane")
        s.setEscalations(false)
        XCTAssertFalse(s.escalationsExpanded); XCTAssertFalse(s.stepsExpanded)
    }

    func testStepsSummaryCountsWaitingAndConfirmable() {
        let q = AdmiralStepsSnapshotFixture.manyQueue
        XCTAssertEqual(q.count, 26)
        XCTAssertEqual(AdmiralSectionSummary.steps(q), "26 steps waiting \u{00B7} 6 to confirm")
        XCTAssertEqual(AdmiralSectionSummary.steps(AdmiralStepQueue(count: 1, awaiting: 0, nextID: "", rows: [])),
                       "1 step waiting")
    }

    func testEscalationSummaryCountsAndNamesTheTopLevel() {
        let f = AdmiralSnapshotCatalog.fixture.escalations
        XCTAssertEqual(AdmiralSectionSummary.escalations(f), "2 escalations \u{00B7} Level 3")
        XCTAssertEqual(AdmiralSectionSummary.escalations([f[1]]), "1 escalation \u{00B7} Level 1")
        let quiet = AdmiralEscalation(id: "e0", trigger: "T1", level: 0, project: "P", subject: "S",
                                      evidence: "", since: "", sourceRef: "")
        XCTAssertEqual(AdmiralSectionSummary.escalations([quiet]), "1 escalation")
    }

    func testSummariesCarryNoEmDash() {
        let all = AdmiralSectionSummary.steps(AdmiralStepsSnapshotFixture.manyQueue)
            + AdmiralSectionSummary.escalations(AdmiralSnapshotCatalog.fixture.escalations)
        XCTAssertFalse(all.contains("\u{2014}"))
    }

    func testTheExpandedListIsOneCappedDocumentWithConfirmLinks() {
        let q = AdmiralStepsSnapshotFixture.manyQueue
        let doc = AdmiralStepsText.document(q, linkConfirm: true)
        let text = String(doc.characters)
        XCTAssertTrue(text.contains("Commandem: Sign in to service 6") || text.contains("Sign in to service 6"))
        let links = doc.runs.compactMap(\.link)
        XCTAssertEqual(links.count, 6, "one Confirm done link per answered task step, in the one document")
        XCTAssertEqual(AdmiralStepsSection.confirmID(from: links[0]), q.rows[0].id)
        XCTAssertNil(AdmiralStepsSection.confirmID(from: URL(string: "https://example.com")!))
        XCTAssertFalse(String(AdmiralStepsText.document(q).characters).contains("Confirm done"),
                       "without linkConfirm the document is unchanged")
        // More rows than the cap are summarized, not stacked.
        let many = AdmiralStepQueue(count: 80, awaiting: 0, nextID: "", rows: (1...80).map {
            AdmiralStepRow(id: "P:m:\($0)", project: "P", taskID: "t\($0)", title: "x\($0)", kind: "decision",
                           status: "pending", age: "", options: [], message: "")
        })
        XCTAssertTrue(String(AdmiralStepsText.document(many).characters)
            .contains("and \(80 - AdmiralStepsText.maxShown) more"))
    }
}
