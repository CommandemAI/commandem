import XCTest
@testable import CommandemMenuBar

/// The change card's blast-radius line is the fleet-shaped risk signal a
/// single-repo reviewer cannot have: which OTHER projects depend on this one.
/// The decode is where it can silently be wrong, so it is pinned.
final class BlastRadiusTests: XCTestCase {

    private func graph(_ nodes: [[String: Any]]) -> [String: Any] { ["graph": nodes] }

    func testNamesDependentsAndCounts() {
        let g = graph([
            ["name": "core", "used_by": ["web", "cli", "worker"]],
            ["name": "web", "used_by": NSNull()],
        ])
        let line = ChangeCardData.blastRadiusLine(json: g, project: "core")
        XCTAssertTrue(line.contains("3 projects depend on this"), line)
        XCTAssertTrue(line.contains("web, cli, worker"), line)
    }

    func testSingularGrammarForOneDependent() {
        let g = graph([["name": "core", "used_by": ["web"]]])
        let line = ChangeCardData.blastRadiusLine(json: g, project: "core")
        XCTAssertTrue(line.contains("1 project depend"), line) // "project", not "projects"
        XCTAssertFalse(line.contains("projects depend"), line)
    }

    func testOverflowShowsFirstFourPlusMore() {
        let g = graph([["name": "core", "used_by": ["a", "b", "c", "d", "e", "f"]]])
        let line = ChangeCardData.blastRadiusLine(json: g, project: "core")
        XCTAssertTrue(line.contains("a, b, c, d"), line)
        XCTAssertTrue(line.contains("(+2 more)"), line)
    }

    /// A LEAF repo (nothing depends on it) must add NO line -- the card stays
    /// quiet rather than saying "0 projects".
    func testLeafProjectIsSilent() {
        let g = graph([["name": "core", "used_by": ["web"]], ["name": "web", "used_by": []]])
        XCTAssertEqual(ChangeCardData.blastRadiusLine(json: g, project: "web"), "")
    }

    /// Unknown project / malformed graph -> "", never a crash or a false line.
    func testMissingProjectAndGarbageAreSilent() {
        let g = graph([["name": "core", "used_by": ["web"]]])
        XCTAssertEqual(ChangeCardData.blastRadiusLine(json: g, project: "nope"), "")
        XCTAssertEqual(ChangeCardData.blastRadiusLine(json: ["nonsense": 1], project: "core"), "")
        XCTAssertEqual(ChangeCardData.blastRadiusLine(json: nil, project: "core"), "")
    }
}
