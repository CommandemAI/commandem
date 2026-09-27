import XCTest
@testable import Commandem

final class MobileLayoutPolicyTests: XCTestCase {
    func testCompactWidthUsesTabs() {
        XCTAssertEqual(
            MobileLayoutPolicy.navigationMode(hasRegularHorizontalSizeClass: false),
            .tabs)
    }

    func testRegularWidthUsesSidebar() {
        XCTAssertEqual(
            MobileLayoutPolicy.navigationMode(hasRegularHorizontalSizeClass: true),
            .sidebar)
    }
}
