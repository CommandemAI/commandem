import XCTest
@testable import CommandemMenuBar

/// The Review action drafts /code-review into a Claude chat and must never
/// draft the cloud-billed `ultra` / `ultrareview` forms.
@MainActor
final class ReviewActionTests: XCTestCase {
    func testDraftWithoutTargetIsBareCommand() {
        XCTAssertEqual(ReviewAction.draft(), "/code-review")
        XCTAssertEqual(ReviewAction.draft(target: "  "), "/code-review")
    }

    func testDraftCarriesBranchOrPRTarget() {
        XCTAssertEqual(ReviewAction.draft(target: "feature/login"), "/code-review feature/login")
        XCTAssertEqual(ReviewAction.draft(target: " 123 "), "/code-review 123")
    }

    func testUltraIsRefusedInEveryForm() {
        for bad in ["ultra", "ULTRA", "ultra 123", "123 ultra", "ultrareview", "/ultrareview",
                    "feature/ultra-fix", "--ultra"] {
            XCTAssertNil(ReviewAction.draft(target: bad), bad)
        }
    }

    func testControlCharactersAreRefused() {
        XCTAssertNil(ReviewAction.draft(target: "main\n/ultrareview"))
    }

    func testNonClaudeFallsBackToClaude() {
        for current in ["codex", "gemini", "local", "claude"] {
            XCTAssertEqual(ReviewAction.targetAgent(current: current), "claude")
        }
    }

    func testChatOptionsMenuOffersReviewForClaude() {
        var c = ComposerProviderPill.MenuContext(agent: "claude", model: "default", account: "default", preferencesRaw: "")
        c.chat = CommandemChat()
        c.project = "Synthetic"
        XCTAssertTrue(ComposerMenuInventoryTests.leaves(ComposerProviderPill.menuItems(c)).contains(ReviewAction.menuTitle))
    }

    func testDiffContextMenuOffersReviewAndDispatchesOnlyOnSelection() throws {
        var reviews = 0
        let entries = DiffMenuActions.entries(mode: .worktree, display: .unified,
            setMode: { _ in }, setDisplay: { _ in }, filterPaths: {}, review: { reviews += 1 })
        guard case .action(let last)? = entries.last else { return XCTFail("review row missing") }
        XCTAssertEqual(last.id, .review)
        XCTAssertEqual(last.title, ReviewAction.menuTitle)
        XCTAssertEqual(reviews, 0)
        last.perform()
        XCTAssertEqual(reviews, 1)
        let without = DiffMenuActions.entries(mode: .worktree, display: .unified,
            setMode: { _ in }, setDisplay: { _ in }, filterPaths: {})
        XCTAssertEqual(without.count, entries.count - 1)
    }
}
