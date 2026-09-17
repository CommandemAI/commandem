import XCTest
@testable import CommandemMenuBar

@MainActor
final class CommandemSearchTests: XCTestCase {

    func testProjectGroupIdentity() {
        let m1 = CommandemSearch.SearchResult(
            project: "commandem", workingDir: "/tmp/p",
            file: "main.go", line: 10, text: "func main()")
        let m2 = CommandemSearch.SearchResult(
            project: "commandem", workingDir: "/tmp/p",
            file: "main.go", line: 20, text: "func run()")
        let g = CommandemSearch.ProjectGroup(
            project: "commandem", workingDir: "/tmp/p",
            matches: [m1, m2], truncated: false)
        XCTAssertEqual(g.id, "commandem")
        XCTAssertEqual(g.matches.count, 2)
    }

    func testSearchResultIDsAreUnique() {
        let a = CommandemSearch.SearchResult(
            project: "p", workingDir: "/tmp",
            file: "f.go", line: 1, text: "same")
        let b = CommandemSearch.SearchResult(
            project: "p", workingDir: "/tmp",
            file: "f.go", line: 1, text: "same")
        XCTAssertNotEqual(a.id, b.id)
    }

    func testSearchResultHashable() {
        let a = CommandemSearch.SearchResult(
            project: "p", workingDir: "/tmp",
            file: "f.go", line: 1, text: "x")
        var set: Set<CommandemSearch.SearchResult> = []
        set.insert(a)
        XCTAssertEqual(set.count, 1)
        set.insert(a)
        XCTAssertEqual(set.count, 1, "same instance hashes identically")
    }

    func testTruncatedFlag() {
        let g = CommandemSearch.ProjectGroup(
            project: "big", workingDir: "/tmp/big",
            matches: [], truncated: true)
        XCTAssertTrue(g.truncated)
    }

    func testClearResetsState() {
        let s = CommandemSearch()
        s.results = [CommandemSearch.ProjectGroup(
            project: "x", workingDir: "/tmp",
            matches: [], truncated: false)]
        s.totalMatches = 5
        s.lastError = "boom"
        s.clear()
        XCTAssertTrue(s.results.isEmpty)
        XCTAssertEqual(s.totalMatches, 0)
        XCTAssertNil(s.lastError)
    }

    func testReplacementPlanDecodesAndDefaultsOptionalWarnings() throws {
        let data = Data(#"{"project":"Commandem","find":"old","replacement":"new","files":2,"replacements":3,"plan_hash":"abc","diff":"--- a/x\n+++ b/x\n","applied":false}"#.utf8)
        let plan = try JSONDecoder().decode(CommandemSearch.ReplacePlan.self, from: data)
        XCTAssertEqual(plan.project, "Commandem")
        XCTAssertEqual(plan.files, 2)
        XCTAssertEqual(plan.replacements, 3)
        XCTAssertEqual(plan.id, "abc")
        XCTAssertFalse(plan.diffTruncated)
        XCTAssertTrue(plan.skippedBinary.isEmpty)
        XCTAssertTrue(plan.skippedLarge.isEmpty)
    }

    func testReplacementArgsPreserveEmptyReplacement() {
        let args = CommandemSearch.replacementArgs(
            project: "Commandem", find: "old", replacement: "",
            ext: ".swift", caseInsensitive: true)
        XCTAssertTrue(args.contains("--replace="), "empty replacement must still mark the flag changed")
        XCTAssertTrue(args.contains("--in"))
        XCTAssertTrue(args.contains("Commandem"))
        XCTAssertTrue(args.contains(".swift"))
        XCTAssertTrue(args.contains("-i"))
        XCTAssertEqual(args.last, "old")
    }
}
