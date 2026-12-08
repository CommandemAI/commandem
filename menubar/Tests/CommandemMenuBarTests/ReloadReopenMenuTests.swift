import XCTest
@testable import CommandemMenuBar

/// Mission m-09da4bf0 t-c903f44a. Pure checks, nothing is shown on screen.
final class ReloadReopenMenuTests: XCTestCase {
    @MainActor
    func testRealMenuOffersReopenAndOnlyTheDeclaredItemIsPending() {
        let verdict = ReloadReopenMenu.evaluate(present: ReloadReopenMenu.presentTitles())
        XCTAssertEqual(verdict.missing, [], "an expected menu item is missing or renamed")
        XCTAssertEqual(verdict.pending, [ReloadReopenMenu.reloadTitle])
    }

    /// Planted controls: the check must be able to fail.
    func testRenamedOrMissingItemsAreReported() {
        let tab = ["Move Left", "Close"]
        XCTAssertEqual(ReloadReopenMenu.evaluate(present: ["Undo Close Tab"] + tab).missing,
                       [ReloadReopenMenu.reopenTitle], "a renamed Reopen item must fail")
        XCTAssertEqual(ReloadReopenMenu.evaluate(present: tab).missing,
                       [ReloadReopenMenu.reopenTitle], "a missing Reopen item must fail")
        XCTAssertEqual(ReloadReopenMenu.evaluate(present: ["Reopen Closed Tab"] + tab).missing, [])
    }

    /// When Reload Tab ships, its notBuiltYet entry has to go.
    @MainActor
    func testNotBuiltYetListsNothingThatShipped() {
        let present = Set(ReloadReopenMenu.presentTitles())
        XCTAssertTrue(ReloadReopenMenu.notBuiltYet.isDisjoint(with: present),
                      "remove shipped items from ReloadReopenMenu.notBuiltYet")
    }
}
