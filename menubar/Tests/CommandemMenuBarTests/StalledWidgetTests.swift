import XCTest
@testable import CommandemMenuBar

final class StalledWidgetTests: XCTestCase {
    func testDocumentAndOwnershipActions() {
        let rows = HomeFleetFixture().stalled
        let doc = StalledWidgetDocument.render(rows)
        let text = String(doc.characters)
        for row in rows {
            for key in [row.project, row.idle, row.model!, row.suggestion, row.owned ? "owned" : "external"] {
                XCTAssertTrue(text.contains(key), key)
            }
        }
        XCTAssertTrue(text.contains("Nudge"))
        XCTAssertTrue(text.contains("Adopt"))
        XCTAssertEqual(doc.runs.compactMap(\.link), [
            HomeWidgetLink.url("stalled", 0, "nudge"), HomeWidgetLink.url("stalled", 1, "adopt")
        ])
        XCTAssertEqual(rows[0].nudgeArguments, ["nudge", "API Server", "--yes"])
    }

    func testWireAllowsMissingModelAndNullList() throws {
        let data = Data(#"{"stalled":[{"project":"Library","owned":false,"idle":"15m","suggestion":"Resume work"}]}"#.utf8)
        let rows = try XCTUnwrap(JSONDecoder().decode(StalledWidgetEnvelope.self, from: data).stalled)
        XCTAssertTrue(String(StalledWidgetDocument.render(rows).characters).contains("model unknown"))
        XCTAssertNil(try JSONDecoder().decode(StalledWidgetEnvelope.self, from: Data(#"{"stalled":null}"#.utf8)).stalled)
        XCTAssertFalse(StalledWidgetDocument.render([]).characters.isEmpty)
    }
}
