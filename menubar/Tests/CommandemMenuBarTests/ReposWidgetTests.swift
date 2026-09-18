import XCTest
@testable import CommandemMenuBar

final class ReposWidgetTests: XCTestCase {
    func testSummaryFilteringCapAndLinks() {
        var rows = HomeFleetFixture().repos
        let doc = ReposWidgetDocument.render(rows)
        XCTAssertTrue(String(doc.characters).hasPrefix("8 repos · 8 git"))
        XCTAssertTrue(String(doc.characters).contains("API Server · 3 dirty · ↑2 ↓0"))
        XCTAssertEqual(doc.runs.compactMap(\.link), [HomeWidgetLink.url("repos", 0, "open"), HomeWidgetLink.url("repos", 1, "open")])
        rows.repos = [ReposWidgetRow(project: "Clean", dirty: 0, ahead: 0, behind: 0)] + (0..<25).map { ReposWidgetRow(project: "Repo \($0)", dirty: 1, ahead: 0, behind: 0) }
        XCTAssertEqual(rows.visible.count, 20)
        let capped = ReposWidgetDocument.render(rows)
        XCTAssertFalse(String(capped.characters).contains("Clean"))
        XCTAssertFalse(String(capped.characters).contains("Repo 20"))
        XCTAssertEqual(capped.runs.compactMap(\.link).count, 20)
    }
    func testWireNullRepos() throws {
        let raw = #"{"repos":null,"summary":{"total":0,"git":0,"dirty":0,"ahead":0,"behind":0,"extra_branches":0}}"#
        let rows = try JSONDecoder().decode(ReposWidgetEnvelope.self, from: Data(raw.utf8))
        XCTAssertTrue(String(ReposWidgetDocument.render(rows).characters).contains("No repository changes"))
    }
}
