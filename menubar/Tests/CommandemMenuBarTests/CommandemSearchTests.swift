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
}
