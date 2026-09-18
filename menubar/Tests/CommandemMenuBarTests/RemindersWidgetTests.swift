import XCTest
@testable import CommandemMenuBar

final class RemindersWidgetTests: XCTestCase {
    func testFixtureAndCancelLinks() {
        let rows = HomeFleetFixture().reminders.reversed().map { $0 }
        let doc = RemindersWidgetDocument.render(rows)
        let text = String(doc.characters)
        XCTAssertTrue(text.hasPrefix("Focus session"))
        for row in rows { XCTAssertTrue(text.contains(row.project!)); XCTAssertTrue(text.contains(row.remaining)) }
        XCTAssertEqual(doc.runs.compactMap(\.link), [HomeWidgetLink.url("reminders", 0, "cancel"), HomeWidgetLink.url("reminders", 1, "cancel")])
        XCTAssertEqual(RemindersWidgetDocument.ordered(rows)[0].cancelArguments, ["reminders", "--disable", "focus"])
    }
    func testWireAndTimestampOrdering() throws {
        let raw = #"{"reminders":[{"id":"later","label":"Later","fires_at":"2026-09-18T10:00:00-04:00","remaining":"1h"},{"id":"first","label":"First","fires_at":"2026-09-18T13:30:00.123Z","remaining":"30m"}]}"#
        let rows = try XCTUnwrap(JSONDecoder().decode(RemindersWidgetEnvelope.self, from: Data(raw.utf8)).reminders)
        XCTAssertEqual(RemindersWidgetDocument.ordered(rows).map(\.id), ["first", "later"])
        XCTAssertFalse(RemindersWidgetDocument.render([]).characters.isEmpty)
    }
}
