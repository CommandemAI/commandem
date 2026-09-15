import XCTest
@testable import CommandemMenuBar

final class BuildChangelogTests: XCTestCase {
    private let ledger = BuildChangeLedger(
        schema: 1, baseTag: "v1.1.0", targetCommit: "target", targetBuild: 13,
        changes: [
            .init(build: 10, commit: "a", kind: "feat", scope: "chat",
                  breaking: false, summary: "add the old behavior"),
            .init(build: 11, commit: "b", kind: "fix", scope: "update-banner",
                  breaking: false, summary: "show the right build"),
            .init(build: 12, commit: "c", kind: "perf", scope: nil,
                  breaking: false, summary: "render fewer rows"),
            .init(build: 13, commit: "d", kind: "feat", scope: "mobile",
                  breaking: true, summary: "add remote review"),
        ])

    func testUpdateShowsOnlyCommitsAfterTheRunningBuild() {
        let p = ChangelogPresentation.make(
            ledger: ledger, runningVersion: "1.1.0", runningBuild: 10,
            targetVersion: "1.1.0", targetBuild: 13, installedAt: nil)

        XCTAssertEqual(p.contextLine, "3 notable changes in the installed update.")
        XCTAssertTrue(p.buildLine.contains("build 10 →"))
        XCTAssertTrue(p.buildLine.contains("build 13"))
        XCTAssertFalse(p.markdown.contains("old behavior"))
        XCTAssertTrue(p.markdown.contains("show the right build"))
        XCTAssertTrue(p.markdown.contains("render fewer rows"))
        XCTAssertTrue(p.markdown.contains("**Breaking:** **Mobile:** add remote review"))
    }

    func testCurrentBuildShowsOnlyItsOwnChanges() {
        let p = ChangelogPresentation.make(
            ledger: ledger, runningVersion: "1.1.0", runningBuild: 13,
            targetVersion: "1.1.0", targetBuild: 13, installedAt: nil)

        XCTAssertEqual(p.contextLine, "1 notable change in this build.")
        XCTAssertEqual(p.markdown.components(separatedBy: "\n-").count, 2)
        XCTAssertTrue(p.markdown.contains("add remote review"))
        XCTAssertFalse(p.markdown.contains("show the right build"))
    }

    func testInternalOnlyRangeSaysSoPlainly() {
        let p = ChangelogPresentation.make(
            ledger: ledger, runningVersion: "1.1.0", runningBuild: 13,
            targetVersion: "1.1.0", targetBuild: 14, installedAt: nil)

        XCTAssertTrue(p.contextLine.contains("documentation or internal maintenance"))
        XCTAssertEqual(p.markdown, "_No behavior changes to list._")
    }

    func testLongUpdateIsCappedAndDisclosesTheTotal() {
        let p = ChangelogPresentation.make(
            ledger: ledger, runningVersion: nil, runningBuild: 10,
            targetVersion: "1.2.0", targetBuild: 13, installedAt: nil, limit: 2)

        XCTAssertEqual(p.contextLine, "Showing 2 of 3 notable changes in the installed update.")
        XCTAssertFalse(p.markdown.contains("show the right build"),
                       "the oldest change beyond the display cap stays out")
    }

    func testLedgerDecodesTheBuildScriptWireFormat() throws {
        let data = Data(#"""
        {"schema":1,"base_tag":"v1.1.0","target_commit":"abc","target_build":2,
         "changes":[{"build":2,"commit":"abc","kind":"fix","scope":null,
                     "breaking":false,"summary":"be accurate"}]}
        """#.utf8)
        let decoded = try JSONDecoder().decode(BuildChangeLedger.self, from: data)

        XCTAssertEqual(decoded.targetBuild, 2)
        XCTAssertEqual(decoded.changes.first?.summary, "be accurate")
    }
}
