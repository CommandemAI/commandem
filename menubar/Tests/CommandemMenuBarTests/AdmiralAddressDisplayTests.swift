import XCTest
@testable import CommandemMenuBar

/// 2026-11-29 owner report: "it still says @Admiral in chats that i sent".
/// AdmiralTab.addressed puts "@Admiral " in front of every turn typed in the
/// Admiral tab so the agent sees who is addressed. That routing mention must
/// not show in the owner's own bubble; the stored text keeps it.
final class AdmiralAddressDisplayTests: XCTestCase {
    private func body(_ text: String) -> String {
        ChatAutomaticReason.presentation(role: "user", known: nil, historical: false, text: text).body
    }

    func testAutoAddressedOwnerTurnShowsWithoutTheMention() {
        XCTAssertEqual(body("@Admiral i relaunched"), "i relaunched")
    }

    func testInjectedAdmiralPostsKeepTheirBracketedForm() {
        let step = "@Admiral [commandem owner step t-0a1b2c3d] Owner step from Pathem: Pick"
        XCTAssertEqual(body(step), step, "owner-step posts and handoffs are matched on this prefix")
        XCTAssertEqual(body("@Admiral [from project Pathem] ship it"), "@Admiral [from project Pathem] ship it")
    }

    func testOtherTextAndRolesAreUnchanged() {
        XCTAssertEqual(body("@Admiralty is a word"), "@Admiralty is a word")
        XCTAssertEqual(body("plain"), "plain")
        XCTAssertEqual(body("@Admiral "), "@Admiral ", "an empty remainder keeps the original text")
        XCTAssertEqual(ChatAutomaticReason.presentation(role: "assistant", known: nil, historical: false,
                                                        text: "@Admiral hi").body, "@Admiral hi")
    }
}
