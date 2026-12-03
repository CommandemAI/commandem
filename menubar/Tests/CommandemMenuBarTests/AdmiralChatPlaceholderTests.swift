import XCTest
@testable import CommandemMenuBar

/// UI audit 2026-12-02 (Mission m-10ee9e67): the Admiral drawer read
/// "Starting Admiral..." forever when no project could host its chat.
final class AdmiralChatPlaceholderTests: XCTestCase {
    func testAdmiralDrawerNamesTheMissingProjectInsteadOfStartingForever() {
        let none = AdmiralChatPlaceholder.text(projectCount: 0)
        XCTAssertFalse(none.hasPrefix("Starting"), "nothing is starting without a project")
        XCTAssertTrue(none.contains("Add a project"))
        XCTAssertFalse(none.contains("\u{2014}"))
        XCTAssertEqual(AdmiralChatPlaceholder.text(projectCount: 2), "Starting Admiral...")
    }
}
