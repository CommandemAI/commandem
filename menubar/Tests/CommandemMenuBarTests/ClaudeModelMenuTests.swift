import XCTest
@testable import CommandemMenuBar

final class ClaudeModelMenuTests: XCTestCase {
    private func models(_ rows: [ClaudeModelMenu.Row]) -> [(id: String, title: String, checked: Bool)] {
        rows.compactMap { row in
            if case let .model(id, title, checked) = row { return (id, title, checked) }
            return nil
        }
    }

    func testRollingAliasesKeepFamilyAndObservedResolutionWithoutInventingVersions() {
        let rows = models(ClaudeModelMenu.rows(choices: [], selected: "sonnet", aliasLabels: ["sonnet": "Sonnet 4.5"]))
        XCTAssertEqual(rows.map { $0.id }, ["default", "fable", "opus", "sonnet", "haiku"])
        XCTAssertEqual(rows.first { $0.id == "sonnet" }?.title, "Sonnet (latest: 4.5)")
        XCTAssertEqual(rows.first { $0.id == "fable" }?.title, "Fable (latest)")
        XCTAssertEqual(rows.filter { $0.checked }.map { $0.id }, ["sonnet"])
    }

    func testCurrentAndLegacyFamiliesParseWhileMalformedShapesStayLiteral() {
        let ids = ["claude-fable-5", "claude-sonnet-4-10", "claude-3-7-sonnet-20250219",
                   "claude-3-opus-20240229", "claude-sonnet-4-5-20250230",
                   "claude-sonnet-fixture", "claude-sonnet-4-5-extra", "unrecognized-shape"]
        let rows = models(ClaudeModelMenu.rows(choices: ids, selected: "default", aliasLabels: [:]))
        let titles = Dictionary(uniqueKeysWithValues: rows.map { ($0.id, $0.title) })
        XCTAssertEqual(titles["claude-fable-5"], "Fable 5 (pinned)")
        XCTAssertEqual(titles["claude-sonnet-4-10"], "Sonnet 4.10 (pinned)")
        XCTAssertEqual(titles["claude-3-7-sonnet-20250219"], "Sonnet 3.7 (pinned)")
        XCTAssertEqual(titles["claude-3-opus-20240229"], "Opus 3 (pinned)")
        for id in ids.suffix(4) { XCTAssertEqual(titles[id], id) }
    }

    func testDateAndExactIDQualifiersResolveCollisionsWithoutChangingUnknownLiterals() {
        let ids = ["claude-sonnet-4-5", "claude-sonnet-4-5-20250929", "claude-sonnet-4-5-20251001",
                   "claude-4-5-sonnet-20251001", "Sonnet 4.5 (pinned)"]
        let rows = models(ClaudeModelMenu.rows(choices: ids + ids, selected: "claude-sonnet-4-5", aliasLabels: [:]))
        XCTAssertEqual(Set(rows.map { $0.id }).count, rows.count)
        XCTAssertEqual(Set(rows.map { $0.title }).count, rows.count)
        XCTAssertEqual(rows.filter { $0.checked }.map { $0.id }, ["claude-sonnet-4-5"])
        XCTAssertEqual(rows.first { $0.id == "Sonnet 4.5 (pinned)" }?.title, "Sonnet 4.5 (pinned)")
        XCTAssertTrue(rows.first { $0.id == "claude-sonnet-4-5-20250929" }?.title.contains("2025-09-29") == true)
        XCTAssertTrue(rows.first { $0.id == "claude-sonnet-4-5-20251001" }?.title.contains("2025-10-01") == true)
    }

    func testVersionsSortNumericallyAndSelectedUnknownValueIsPreservedExactly() {
        let literal = " owned-custom-model:verbatim "
        let rows = models(ClaudeModelMenu.rows(choices: ["claude-sonnet-4-9", "claude-sonnet-4-10"],
                                              selected: literal, aliasLabels: [:]))
        XCTAssertEqual(rows.filter { $0.id.hasPrefix("claude-") }.map { $0.id }, ["claude-sonnet-4-10", "claude-sonnet-4-9"])
        XCTAssertEqual(rows.last?.id, literal)
        XCTAssertEqual(rows.last?.title, literal)
        XCTAssertEqual(rows.filter { $0.checked }.map { $0.id }, [literal])
    }
}
