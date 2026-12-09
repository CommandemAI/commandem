import Foundation
import XCTest
@testable import CommandemMenuBar

final class CLIChatOpenRouteTests: XCTestCase {
    @MainActor
    func testOnlyCanonicalOpaqueRequestLinksAreAccepted() {
        let base = "commandem://chat/new?request="
        XCTAssertEqual(CLIChatOpenRoute.requestID(URL(string: base + "request-1234")!), "request-1234")
        for link in [base + "../request-1234", base + "request-1234&send=true",
                     base + "request-1234#extra", "commandem://chat/open?request=request-1234"] {
            XCTAssertNil(CLIChatOpenRoute.requestID(URL(string: link)!))
        }
    }
}
