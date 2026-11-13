import XCTest
@testable import CommandemMenuBar

final class RunFailureNavigationTests: XCTestCase {
    private func item(file: String? = "commandem.toml", node: String? = nil) throws -> NextWaitingItem {
        var row: [String: Any] = ["id": "run:P:r", "kind": "run", "project": "P", "reason": "Syntax error on line 43", "ref": "r"]
        if let file { row["failure"] = ["kind": "manifest-syntax", "file": file, "line": 43, "action": "open-file"] }
        if let node { row["node"] = node }
        return try JSONDecoder().decode(NextWaitingItem.self, from: JSONSerialization.data(withJSONObject: row))
    }
    func testReportedManifestTargetFocusesItsProject() throws {
        XCTAssertEqual(NextWaitingDestination.for(try item()).project, "P")
        XCTAssertEqual(NextWaitingDestination.for(try item()), .projectFile(project: "P", relativePath: "commandem.toml"))
    }
    func testRemoteTraversalAndLegacyOppositesStayOnReviewRoute() throws {
        XCTAssertEqual(NextWaitingDestination.for(try item(node: "outpost")), .reviewTab)
        XCTAssertEqual(NextWaitingDestination.for(try item(file: "../private.txt")), .finishedRun("r"))
        XCTAssertEqual(NextWaitingDestination.for(try item(file: nil)), .finishedRun("r"))
    }
}
