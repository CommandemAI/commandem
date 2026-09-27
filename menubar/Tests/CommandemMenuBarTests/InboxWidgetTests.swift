import XCTest
@testable import CommandemMenuBar

final class InboxWidgetTests: XCTestCase {
    func testDocumentAndActionLinks() throws {
        let rows = HomeFleetFixture().inbox
        let doc = InboxWidgetDocument.render(rows)
        let text = String(doc.characters)
        for row in rows {
            for key in [row.project, row.title, row.detail!, "[\(row.urgency)]"] {
                XCTAssertTrue(text.contains(key), key)
            }
        }
        XCTAssertEqual(doc.runs.compactMap(\.link), [
            HomeWidgetLink.url("inbox", 0, "act"), HomeWidgetLink.url("inbox", 0, "deny"),
            HomeWidgetLink.url("inbox", 1, "act")
        ])
        XCTAssertEqual(InboxWidgetDocument.arguments(rows[0]),
                       ["approve-tool", "--allow", "--source", "macos_app", "approval-1"])
        XCTAssertEqual(InboxWidgetDocument.arguments(rows[0], deny: true),
                       ["approve-tool", "--deny", "--source", "macos_app", "approval-1"])
        XCTAssertEqual(InboxWidgetDocument.arguments(rows[1]), ["approve", "--run", "run-1"])
        XCTAssertLessThan(try XCTUnwrap(text.range(of: rows[0].title)?.lowerBound),
                          try XCTUnwrap(text.range(of: rows[1].title)?.lowerBound))
    }

    func testHumanActionLabelsPreserveArguments() throws {
        for (kind, label) in [("approval", "Allow"), ("plan", "Approve plan"),
                              ("run", "Review run"), ("killed", "Review run"),
                              ("failed", "Review run"), ("finished", "Review run"),
                              ("review", "Review PR"), ("unknown", "Open")] {
            let data = Data("""
                {"items":[{"kind":"\(kind)","urgency":40,"project":"API","title":"Title","ref":"r1","action":"approve --run run-1"}]}
                """.utf8)
            let row = try XCTUnwrap(JSONDecoder().decode(InboxWidgetEnvelope.self, from: data).items?.first)
            let doc = InboxWidgetDocument.render([row])
            let text = String(doc.characters)
            XCTAssertTrue(text.contains(label))
            XCTAssertFalse(text.contains(row.action))
            XCTAssertEqual(doc.runs.compactMap(\.link).first, HomeWidgetLink.url("inbox", 0, "act"))
            if kind == "approval" { XCTAssertTrue(text.contains("Deny")) }
            else { XCTAssertEqual(InboxWidgetDocument.arguments(row), ["approve", "--run", "run-1"]) }
        }
    }

    func testWireAndLinkValidation() throws {
        let data = Data(#"{"items":[{"kind":"run","urgency":40,"project":"API Server","title":"Finished","ref":"r1","action":"open API Server"}]}"#.utf8)
        let row = try XCTUnwrap(JSONDecoder().decode(InboxWidgetEnvelope.self, from: data).items?.first)
        XCTAssertEqual(InboxWidgetDocument.arguments(row), ["open", "API Server"])
        XCTAssertNil(row.detail)
        XCTAssertNil(HomeWidgetLink.index(HomeWidgetLink.url("inbox", 2, "act"), widget: "inbox", action: "act", count: 2))
        XCTAssertNil(HomeWidgetLink.index(HomeWidgetLink.url("stalled", 0, "act"), widget: "inbox", action: "act", count: 2))
        XCTAssertEqual(HomeWidgetLink.index(HomeWidgetLink.url("inbox", 0, "act"), widget: "inbox", action: "act", count: 2), 0)
        XCTAssertFalse(InboxWidgetDocument.render([]).characters.isEmpty)
    }
}
