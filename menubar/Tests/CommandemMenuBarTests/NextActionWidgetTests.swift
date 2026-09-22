import XCTest
@testable import CommandemMenuBar

final class NextActionWidgetTests: XCTestCase {
    func testDraftPreservesExistingComposerText() {
        XCTAssertEqual(ChatDraftPrefs.appendingDraft("Work on tracing", to: "  "), "Work on tracing")
        XCTAssertEqual(ChatDraftPrefs.appendingDraft("Work on tracing", to: "Existing draft"), "Existing draft\nWork on tracing")
    }

    func testDocumentAndDraft() {
        let rows = HomeFleetFixture().nextaction
        let doc = NextActionWidgetDocument.render(rows)
        let text = String(doc.characters)
        for row in rows {
            for key in [row.project, row.now!, "\(row.missions_done)/\(row.missions_total)"] {
                XCTAssertTrue(text.contains(key), key)
            }
            XCTAssertTrue(row.draft.contains(row.now!))
        }
        XCTAssertEqual(doc.runs.compactMap(\.link), [
            HomeWidgetLink.url("nextaction", 0, "work"), HomeWidgetLink.url("nextaction", 1, "work")
        ])
    }

    func testWireAllowsNoCurrentMission() throws {
        let data = Data(#"{"projects":[{"project":"Library","missions_done":2,"missions_total":3}]}"#.utf8)
        let rows = try XCTUnwrap(JSONDecoder().decode(NextActionWidgetEnvelope.self, from: data).projects)
        let doc = NextActionWidgetDocument.render(rows)
        XCTAssertTrue(String(doc.characters).contains("No current mission"))
        XCTAssertTrue(doc.runs.compactMap(\.link).isEmpty)
        XCTAssertFalse(NextActionWidgetDocument.render([]).characters.isEmpty)
    }
}
