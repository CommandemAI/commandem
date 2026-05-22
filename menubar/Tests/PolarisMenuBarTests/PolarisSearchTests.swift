import XCTest
@testable import PolarisMenuBar

@MainActor
final class PolarisSearchTests: XCTestCase {

    func testProjectGroupIdentity() {
        let m1 = PolarisSearch.SearchResult(
            project: "polaris", workingDir: "/tmp/p",
            file: "main.go", line: 10, text: "func main()")
        let m2 = PolarisSearch.SearchResult(
            project: "polaris", workingDir: "/tmp/p",
            file: "main.go", line: 20, text: "func run()")
        let g = PolarisSearch.ProjectGroup(
            project: "polaris", workingDir: "/tmp/p",
            matches: [m1, m2], truncated: false)
        XCTAssertEqual(g.id, "polaris")
        XCTAssertEqual(g.matches.count, 2)
    }

    func testSearchResultIDsAreUnique() {
        let a = PolarisSearch.SearchResult(
            project: "p", workingDir: "/tmp",
            file: "f.go", line: 1, text: "same")
        let b = PolarisSearch.SearchResult(
            project: "p", workingDir: "/tmp",
            file: "f.go", line: 1, text: "same")
        XCTAssertNotEqual(a.id, b.id)
    }

    func testSearchResultHashable() {
        let a = PolarisSearch.SearchResult(
            project: "p", workingDir: "/tmp",
            file: "f.go", line: 1, text: "x")
        var set: Set<PolarisSearch.SearchResult> = []
        set.insert(a)
        XCTAssertEqual(set.count, 1)
        set.insert(a)
        XCTAssertEqual(set.count, 1, "same instance hashes identically")
    }

    func testTruncatedFlag() {
        let g = PolarisSearch.ProjectGroup(
            project: "big", workingDir: "/tmp/big",
            matches: [], truncated: true)
        XCTAssertTrue(g.truncated)
    }

    func testClearResetsState() {
        let s = PolarisSearch()
        s.results = [PolarisSearch.ProjectGroup(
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
