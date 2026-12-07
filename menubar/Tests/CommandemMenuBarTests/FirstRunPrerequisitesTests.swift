import XCTest
@testable import CommandemMenuBar

final class FirstRunPrerequisitesTests: XCTestCase {
    private let json = """
    {"schema_version":1,"agents":[
     {"id":"claude","installed":false,"prerequisite":"npm","label":"Claude"},
     {"id":"codex","installed":true},
     {"id":"antigravity","installed":false}]}
    """

    func testDecodesTheAdditiveFieldAndIgnoresTheRest() throws {
        let rows = try XCTUnwrap(FirstRunPrerequisites.decode(json))
        XCTAssertEqual(rows.map(\.id), ["claude", "codex", "antigravity"])
        XCTAssertEqual(rows[0].prerequisite, "npm")
        XCTAssertNil(rows[1].prerequisite)
    }

    func testBlocksOnlyForSelectedNotInstalledNotSkippedAgents() throws {
        let rows = try XCTUnwrap(FirstRunPrerequisites.decode(json))
        XCTAssertEqual(FirstRunPrerequisites.firstMissing(selected: ["claude", "codex"], rows: rows), "npm")
        XCTAssertNil(FirstRunPrerequisites.firstMissing(selected: ["codex", "antigravity"], rows: rows))
        XCTAssertNil(FirstRunPrerequisites.firstMissing(selected: ["claude"], skipped: ["claude"], rows: rows))
        XCTAssertNil(FirstRunPrerequisites.firstMissing(selected: [], rows: rows))
    }

    func testMessageNamesNodeInPlainWordsWithoutEmDashes() {
        let text = FirstRunPrerequisites.message(for: "npm")
        XCTAssertTrue(text.contains("Node.js"))
        XCTAssertFalse(text.contains("\u{2014}"))
    }
}
