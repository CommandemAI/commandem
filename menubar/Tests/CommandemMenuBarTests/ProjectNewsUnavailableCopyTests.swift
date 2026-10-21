import XCTest
@testable import CommandemMenuBar

/// The project-news region's top-level fallback copy (ProjectNewsRegion.swift's
/// `fallbackCopy`). Audit 2026-10-20 found an em dash in this string ("Busy —
/// try again") and only one of three `ProjectNewsSessions.Unavailable` cases
/// named at all (missingExecutable/invalidRequest both fell through to a
/// generic "Not available yet"). Pinned here: no em dash, no raw case name,
/// and every case gets its own plain-language sentence.
final class ProjectNewsUnavailableCopyTests: XCTestCase {
    func testNoCaseLeaksAnEmDashOrARawCaseName() {
        let cases: [ProjectNewsSessions.Unavailable] = [.missingExecutable, .invalidRequest, .busy]
        for c in cases {
            let text = c.copy
            XCTAssertFalse(text.contains("—"), "\(c): em dash is banned in user-facing copy")
            XCTAssertFalse(text.lowercased().contains("missingexecutable"))
            XCTAssertFalse(text.lowercased().contains("invalidrequest"))
            XCTAssertFalse(text.isEmpty)
        }
    }

    func testEachCaseHasItsOwnDistinctCopy() {
        let texts = Set([ProjectNewsSessions.Unavailable.missingExecutable,
                         .invalidRequest, .busy].map(\.copy))
        XCTAssertEqual(texts.count, 3, "collapsing two reasons into one sentence hides which one actually happened")
    }
}
