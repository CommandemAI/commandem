import XCTest
@testable import CommandemMenuBar

final class SharedPermissionCardTests: XCTestCase {
    func testRestrictedCardsDoNotOfferStandingSaves() {
        XCTAssertFalse(ConfirmCard.offersStandingScopes(floor: true, elevated: false))
        XCTAssertFalse(ConfirmCard.offersStandingScopes(floor: false, elevated: true))
        XCTAssertTrue(ConfirmCard.offersStandingScopes(floor: false, elevated: false))
    }

    func testPlainAllowDoesNotSilentlyRemember() {
        var once = 0
        var scopes: [String] = []
        ConfirmCard.allow(scope: "", once: { once += 1 }, remember: { scopes.append($0) })
        XCTAssertEqual(once, 1)
        XCTAssertTrue(scopes.isEmpty)
        for scope in ["session", "project", "global"] {
            ConfirmCard.allow(scope: scope, once: { once += 1 }, remember: { scopes.append($0) })
        }
        XCTAssertEqual(once, 1)
        XCTAssertEqual(scopes, ["session", "project", "global"])
    }
}
