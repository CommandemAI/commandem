import XCTest
@testable import CommandemMenuBar

final class FuzzyMatchTests: XCTestCase {
    func testSubsequenceMatchesAcrossSeparators() {
        // "usrhlp" should match "user_helpers.swift" (the substring filter's
        // failure case).
        XCTAssertNotNil(Fuzzy.score("usrhlp", "user_helpers.swift"))
        XCTAssertNil(Fuzzy.score("zzz", "user_helpers.swift"))
    }

    func testRanksClosestFirst() {
        let files = ["user.swift", "utils.swift", "user_helpers.swift", "username.swift", "readme.md"]
        let ranked = Fuzzy.rank("user", files)
        XCTAssertEqual(ranked.first, "user.swift", "exact prefix should rank first: \(ranked)")
        XCTAssertFalse(ranked.contains("readme.md"), "non-match excluded")
    }

    func testBoundaryBonusBeatsMidword() {
        // "ph" should prefer "PageHeader" (P and H at word boundaries) over
        // "graph" (the p-h is mid-word).
        let ranked = Fuzzy.rank("ph", ["graph.swift", "PageHeader.swift"])
        XCTAssertEqual(ranked.first, "PageHeader.swift", "\(ranked)")
    }

    func testEmptyQueryReturnsHead() {
        let files = ["a", "b", "c"]
        XCTAssertEqual(Fuzzy.rank("", files, limit: 2), ["a", "b"])
    }

    func testLimitCap() {
        let files = (0..<100).map { "file\($0).swift" }
        XCTAssertLessThanOrEqual(Fuzzy.rank("file", files, limit: 10).count, 10)
    }
}
